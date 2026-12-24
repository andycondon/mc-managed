// Package hourly sets up the job by which macOS's launchd runs "mcsctl watch" on
// the owner's machine, when the owner logs in and about every hour after, and
// takes it away again. The job is the owner's own, so neither needs admin rights.
package hourly

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/run"
)

const (
	label          = "mcsctl.watch"
	noSuchProcess  = 3 // bootout's exit code for a job that isn't loaded
	interval       = time.Hour
	launchctlLimit = time.Minute // for each launchctl call
)

var plist = template.Must(template.New("job").Funcs(template.FuncMap{"x": escape}).Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>{{x .Label}}</string>
	<key>ProgramArguments</key>
	<array>
		<string>{{x .Program}}</string>
		<string>watch</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>{{x .Path}}</string>
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>StartInterval</key>
	<integer>{{.Interval}}</integer>
	<key>StandardOutPath</key>
	<string>{{x .Log}}</string>
	<key>StandardErrorPath</key>
	<string>{{x .Log}}</string>
</dict>
</plist>
`))

func escape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s)) // a Buffer takes every write
	return b.String()
}

// Job is the hourly job of one owner.
type Job struct {
	Runner  run.Runner
	Folder  string // the owner's LaunchAgents folder
	UID     int    // the owner's user ID
	Program string // mcsctl's full path
	Path    string // the PATH the job gets: launchd's own lacks Homebrew's restic
	Log     string // the file the job's output goes to
}

// SetUp writes the job's file and loads it, in place of the job that was there.
func (j Job) SetUp(ctx context.Context) error {
	var data bytes.Buffer
	err := plist.Execute(&data, map[string]any{
		"Label": label, "Program": j.Program, "Path": j.Path,
		"Interval": int(interval.Seconds()), "Log": j.Log,
	})
	if err != nil {
		return err
	}
	file := j.file()
	if err := atomicfile.Write(file, data.Bytes()); err != nil {
		return fmt.Errorf("the hourly job's file can't be written: %w", err)
	}
	// A non-zero exit is no failure here: there may be no job to take out yet.
	if _, err := j.launchctl(ctx, "bootout", j.service()); err != nil {
		return fmt.Errorf("the hourly job can't be loaded: %w", err)
	}
	got, err := j.launchctl(ctx, "bootstrap", j.domain(), file)
	if err != nil {
		return fmt.Errorf("the hourly job can't be loaded: %w", err)
	}
	if got.ExitCode != 0 {
		return fmt.Errorf("the hourly job can't be loaded: launchctl bootstrap failed with exit code %d: %s", got.ExitCode, firstLine(got.Stderr))
	}
	return nil
}

// TakeDown unloads the job and removes its file, so that it doesn't come back at
// the next login. No job and no file is no failure. Each half is tried even when
// the other fails. It needs only Runner, Folder and UID.
func (j Job) TakeDown(ctx context.Context) error {
	return errors.Join(j.unload(ctx), j.remove())
}

func (j Job) unload(ctx context.Context) error {
	got, err := j.launchctl(ctx, "bootout", j.service())
	if err != nil {
		return fmt.Errorf("the hourly job can't be taken away: %w", err)
	}
	if got.ExitCode != 0 && got.ExitCode != noSuchProcess {
		return fmt.Errorf("the hourly job can't be taken away: launchctl bootout failed with exit code %d: %s", got.ExitCode, firstLine(got.Stderr))
	}
	return nil
}

func (j Job) remove() error {
	if err := os.Remove(j.file()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the hourly job's file can't be removed: %w", err)
	}
	return nil
}

func (j Job) file() string { return filepath.Join(j.Folder, label+".plist") }

// domain is where launchd keeps the owner's jobs, and service the job there.
func (j Job) domain() string  { return "gui/" + strconv.Itoa(j.UID) }
func (j Job) service() string { return j.domain() + "/" + label }

func firstLine(output []byte) string {
	line, _, _ := strings.Cut(strings.TrimSpace(string(output)), "\n")
	return line
}

func (j Job) launchctl(ctx context.Context, args ...string) (run.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, launchctlLimit)
	defer cancel()
	return j.Runner.Run(ctx, run.Command{Name: "launchctl", Args: args})
}
