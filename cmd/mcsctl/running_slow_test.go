//go:build slow

package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/release/releasetest"
	"github.com/andycondon/mc-managed/internal/selfupdate"
	"github.com/andycondon/mc-managed/internal/selfupdate/selfupdatetest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// runningEnv names, in the environment of a copy of the test's program, the
// running command that it is to be.
const runningEnv = "MCSCTL_RUNNING_COMMAND"

// runningCommand is a command that waits for the server while mcsctl is updated.
type runningCommand struct {
	setup func(*testing.T) owner
	args  []string
	// check holds the command to what it does without an update.
	check func(t *testing.T, o owner, stdout string)
}

var runningCommands = map[string]runningCommand{
	"release": {
		setup: func(t *testing.T) owner { return releasing(t, wire.OutcomeDone, "") },
		args:  []string{"release", "26.4.1"},
		check: func(_ *testing.T, o owner, stdout string) { o.released(stdout) },
	},
	"undo": {
		setup: func(t *testing.T) owner { return undoing(t, newUndo) },
		args:  []string{"undo"},
		check: func(t *testing.T, o owner, stdout string) {
			golden(t, "undo.txt", stdout)
			o.undid(newUndo, older, "1.21.10")
		},
	},
}

// waitingServer is a server that calls wait when it is asked to run a job, and
// runs the job only once wait returns.
type waitingServer struct {
	*server
	wait func(wire.RunKind) error
}

func (s waitingServer) RunJob(ctx context.Context, kind wire.RunKind) (job.Ended, error) {
	if err := s.wait(kind); err != nil {
		return job.Ended{}, err
	}
	return s.server.RunJob(ctx, kind)
}

// runWaiting is what a copy of the test's program does: it runs the command with
// the answer yes. It says on file 3 which job the server is asked to run, and
// lets the server go on once a line comes on file 4.
func runWaiting(t *testing.T, c runningCommand) {
	o := c.setup(t)
	said, told := os.NewFile(3, "said"), bufio.NewReader(os.NewFile(4, "told"))
	host := waitingServer{o.server, func(kind wire.RunKind) error {
		if _, err := fmt.Fprintf(said, "asked %s\n", kind); err != nil {
			return err
		}
		_, err := told.ReadString('\n')
		return err
	}}
	var stdout, stderr bytes.Buffer
	code := newApp(outside{
		places:  func() (files.Places, error) { return o.places, nil },
		host:    func(config.Config, string) gameHost { return host },
		infra:   func(config.Config) infraRepo { return infraOf{o.server} },
		packs:   o.mcplay.Packs,
		catalog: releasetest.Known(),
		stdin:   strings.NewReader("y\n"),
		now:     func() time.Time { return time.Date(2026, 12, 22, 21, 45, 0, 0, time.UTC) },
		zone:    zone,
	}).Run(c.args, &stdout, &stderr)
	if code != 0 || stderr.Len() > 0 {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
	c.check(t, o, stdout.String())
}

// TestARunningCommandFinishesOnItsVersion replaces the file of a running mcsctl,
// which is a copy of the test's own program, and then lets its command go on.
func TestARunningCommandFinishesOnItsVersion(t *testing.T) {
	if name := os.Getenv(runningEnv); name != "" {
		runWaiting(t, runningCommands[name])
		return
	}
	// The package's folder, where the copy starts, before newOwner leaves it.
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	newer := []byte("#!/bin/sh\necho 'mcsctl v0.2.0'\n")

	for _, row := range []struct{ command, update, asked, says string }{
		{"release", "watch", "asked protect\n", "mcsctl updated itself from v0.1.0 to v0.2.0 at Dec 22, 2026 16:45.\n"},
		{"undo", "watch", "asked undo\n", "mcsctl updated itself from v0.1.0 to v0.2.0 at Dec 22, 2026 16:45.\n"},
		{"release", "update", "asked protect\n", "mcsctl went from v0.1.0 to v0.2.0.\n"},
	} {
		t.Run(row.command+" while "+row.update+" runs", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "mcsctl")
			if err := os.WriteFile(path, program, 0o755); err != nil {
				t.Fatal(err)
			}
			saidHere, saidThere := pipe(t)
			toldThere, toldHere := pipe(t)
			// The deadline guards against a hang, and ends the second process.
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			running := exec.CommandContext(ctx, path, "-test.run=^TestARunningCommandFinishesOnItsVersion$", "-test.count=1", "-test.timeout=1m")
			running.Dir = here
			running.Env = append(os.Environ(), runningEnv+"="+row.command)
			running.ExtraFiles = []*os.File{saidThere, toldThere}
			var out bytes.Buffer
			running.Stdout, running.Stderr = &out, &out
			if err := running.Start(); err != nil {
				cancel()
				t.Fatal(err)
			}
			t.Cleanup(func() {
				cancel()
				if running.ProcessState == nil {
					_ = running.Wait()
				}
			})
			// Only the second process holds these now, so its end is seen here.
			saidThere.Close()
			toldThere.Close()
			if said, err := bufio.NewReader(saidHere).ReadString('\n'); said != row.asked {
				cancel()
				_ = running.Wait()
				t.Fatalf("the running command said %q, %v, want %q:\n%s", said, err, row.asked, out.String())
			}

			o := copying(t)
			o.self = selfupdate.Copy{Program: "mcsctl", Version: "v0.1.0", Released: true, Chip: runtime.GOARCH, Path: path}
			o.releases = selfupdatetest.Release("v0.2.0", map[string][]byte{"mcsctl-darwin-" + runtime.GOARCH: newer})
			code, stdout, stderr := o.run(row.update)
			if code != 0 || stderr != "" || !strings.Contains(stdout, row.says) {
				t.Errorf("%s exited %d, stdout %q, stderr %q, want %q", row.update, code, stdout, stderr, row.says)
			}
			isNewer := func(when string) {
				t.Helper()
				selfupdatetest.Holds(t, path, string(newer))
				if version, err := exec.CommandContext(ctx, path, "--version").CombinedOutput(); err != nil || string(version) != "mcsctl v0.2.0\n" {
					t.Errorf("%s the command ended, --version printed %q, %v", when, version, err)
				}
			}
			isNewer("before")

			if _, err := fmt.Fprintln(toldHere, "go"); err != nil {
				t.Error(err)
			}
			if err := running.Wait(); err != nil {
				t.Errorf("the running command didn't end as it does without an update: %v\n%s", err, out.String())
			}
			isNewer("after")
		})
	}
}

// pipe is an os.Pipe whose ends are closed when the test ends.
func pipe(t *testing.T) (r, w *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		r.Close()
		w.Close()
	})
	return r, w
}
