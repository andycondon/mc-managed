package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/run"
)

// olderGuardFault starts every fault in holding mcsctl to the older mcs-guard.
const olderGuardFault = "the mcs-guard on the server wouldn't work with this mcsctl"

// olderGuard stands in for ssh to a server whose mcs-guard is the one before the
// first version tag. What it knows is written out here, and it and its files in
// testdata/older-guard change only when the server's mcs-guard does:
// docs/development.md says when.
type olderGuard struct {
	report    []byte // what the exchange file `status` holds
	after     []byte // what it holds once a job has been started
	outcome   string // how that job's run went: "succeeded" or "failed"
	snapshots []byte // what restic lists
	// asked gives the settings that are committed for the job that is started.
	// Only protect and undo have any.
	asked  func() map[string]string
	copied []byte // the text that was left in the exchange folder as `copied`
	shown  string // the date of the offsite copy that players would see, once it is read
}

// Run goes by what each script asks, not by the order of the scripts.
func (g *olderGuard) Run(_ context.Context, command run.Command) (run.Result, error) {
	if command.Name == "restic" && slices.Contains(command.Args, "snapshots") {
		return run.Result{Stdout: g.snapshots}, nil
	}
	if command.Name != "ssh" || len(command.Args) == 0 {
		return run.Result{}, olderGuardAsked(command.Name)
	}
	script := command.Args[len(command.Args)-1]
	answer := func(stdout string) (run.Result, error) {
		return run.Result{Stdout: []byte(stdout)}, nil
	}
	switch {
	case strings.HasPrefix(script, "cat ") && strings.HasSuffix(script, "/status'"):
		return run.Result{Stdout: g.report}, nil
	case strings.HasPrefix(script, "umask ") && strings.Contains(script, "/copied.new' && mv ") && strings.HasSuffix(script, "/copied'"):
		var err error
		if g.copied, err = olderGuardCopied(script); err != nil {
			return run.Result{}, err
		}
		return answer("")
	case strings.Contains(script, "/v1/api/jobs?stack="):
		return answer(`{"content":[{"name":"minecraft-status-1","stack":"minecraft","status":"created"}],"job_id":"1"}` + "\n200")
	case strings.Contains(script, "/v1/api/run/run-7'"):
		return answer(`{"content":{"job_id":"run-7","trigger":"scheduled_job","status":"` + g.outcome +
			`","message":"","created_at":"2026-12-22T21:30:00Z"},"job_id":"look-1"}` + "\n200")
	}
	if strings.Contains(script, "/v1/api/job/minecraft-status-1/run?wait=true'") {
		return answer("{}\n200")
	}
	if strings.Contains(script, "/v1/api/job/minecraft-record-copy-1/run?wait=true'") {
		shown, err := olderGuardReadsCopy(g.copied)
		if err != nil {
			return run.Result{}, err
		}
		g.shown = shown
		return answer("{}\n200")
	}
	for _, job := range []string{"backup", "protect", "undo"} {
		if g.after != nil && strings.Contains(script, "/v1/api/job/minecraft-"+job+"-1/run?wait=false'") {
			report := g.after
			if job != "backup" {
				ask, err := olderGuardReadsAsk(job, g.asked())
				if err != nil {
					return run.Result{}, err
				}
				// It records as `for` the ID that it was asked for.
				report = bytes.ReplaceAll(report, []byte("<asked>"), []byte(ask.id))
			}
			g.report = report
			return answer(`{"content":"scheduled job trigger accepted","job_id":"run-7"}` + "\n202")
		}
	}
	return run.Result{}, olderGuardAsked(script)
}

func olderGuardAsked(what string) error {
	return fmt.Errorf("%s: it was asked %q, which it doesn't know", olderGuardFault, what)
}

// olderGuardCopied returns the text that the script leaves in the exchange folder
// as `copied`, which has to be moved into place whole.
func olderGuardCopied(script string) ([]byte, error) {
	_, rest, printed := strings.Cut(script, "printf %s '")
	text, rest, written := strings.Cut(rest, "' > '")
	file, _, moved := strings.Cut(rest, "' && mv ")
	whole := strings.TrimSuffix(file, ".new")
	if !printed || !written || !moved || path.Base(whole) != "copied" || rest != file+"' && mv '"+file+"' '"+whole+"'" {
		return nil, olderGuardAsked(script)
	}
	return []byte(strings.ReplaceAll(text, `'\''`, `'`)), nil
}

// olderGuardReadsCopy reads the record of an offsite copy as the older mcs-guard
// does, and returns the date of the copy that players would see. Keys that it
// doesn't know are ignored.
func olderGuardReadsCopy(data []byte) (string, error) {
	const record = olderGuardFault + ": the record of the offsite copy"
	var copied struct {
		Format int `json:"format"`
		Body   struct {
			At       *time.Time `json:"at"`
			BackupAt *time.Time `json:"backupAt"`
		} `json:"body"`
	}
	if err := json.Unmarshal(data, &copied); err != nil {
		return "", fmt.Errorf("%s can't be read: %w", record, err)
	}
	switch {
	case copied.Format != 1:
		return "", fmt.Errorf("%s is in format %d, not 1", record, copied.Format)
	case copied.Body.At == nil:
		return "", errors.New(record + " has no time `at`")
	case copied.Body.BackupAt == nil:
		return "", errors.New(record + " has no time `backupAt`")
	}
	return copied.Body.At.Format("Jan 2"), nil
}

// olderAsk is what the older mcs-guard is asked of a protect or an undo job.
type olderAsk struct {
	id string // what it records its run as being for

	version       string // of a protect
	dataVersion   int    // of a protect
	acceptCutStop bool   // of a protect

	to string // of an undo
}

var olderIDShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// olderGuardReadsAsk reads the settings of a protect or an undo job by the older
// mcs-guard's names and shapes. A name that it doesn't know is a fault here, since
// it would ignore that without a word.
func olderGuardReadsAsk(job string, settings map[string]string) (olderAsk, error) {
	var ask olderAsk
	id := func(field *string) func(string) bool {
		return func(value string) bool {
			*field = value
			return olderIDShape.MatchString(value)
		}
	}
	var known map[string]func(string) bool
	switch job {
	case "protect":
		known = map[string]func(string) bool{
			"MCS_NEXT_RELEASE":      id(&ask.id),
			"MCS_NEXT_VERSION":      id(&ask.version),
			"MCS_NEXT_DATA_VERSION": olderDataVersion(&ask.dataVersion),
			"MCS_ACCEPT_CUT_STOP": func(value string) bool {
				ask.acceptCutStop = value == "true"
				return value == "true" || value == ""
			},
		}
	case "undo":
		known = map[string]func(string) bool{"MCS_UNDO_ID": id(&ask.id), "MCS_UNDO_TO": id(&ask.to)}
	}
	for _, name := range slices.Sorted(maps.Keys(settings)) {
		if known[name] == nil {
			return olderAsk{}, fmt.Errorf("%s: it doesn't know the %s setting %s", olderGuardFault, job, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(known)) {
		value, set := settings[name]
		if !set {
			return olderAsk{}, fmt.Errorf("%s: the %s setting %s is missing", olderGuardFault, job, name)
		}
		if !known[name](value) {
			return olderAsk{}, fmt.Errorf("%s: it can't read the %s setting %s, which is %q", olderGuardFault, job, name, value)
		}
	}
	return ask, nil
}

func olderDataVersion(field *int) func(string) bool {
	return func(value string) bool {
		n, err := strconv.ParseInt(value, 10, 32)
		*field = int(n)
		return err == nil && n >= 1
	}
}

// olderGuardReadsPins reads MCS_RELEASE and MCS_DATA_VERSION from the compose
// file that a release commits.
func olderGuardReadsPins(compose string) (id string, dataVersion int, err error) {
	read := map[string]func(string) bool{
		"MCS_RELEASE": func(value string) bool {
			id = value
			return olderIDShape.MatchString(value)
		},
		"MCS_DATA_VERSION": olderDataVersion(&dataVersion),
	}
	for _, name := range slices.Sorted(maps.Keys(read)) {
		_, rest, found := strings.Cut(compose, " "+name+": ")
		value, _, _ := strings.Cut(rest, "\n")
		if unquoted, err := strconv.Unquote(value); err == nil {
			value = unquoted
		}
		if !found || !read[name](value) {
			return "", 0, fmt.Errorf("%s: it can't read %s in the game's compose file, which is %q", olderGuardFault, name, value)
		}
	}
	return id, dataVersion, nil
}
