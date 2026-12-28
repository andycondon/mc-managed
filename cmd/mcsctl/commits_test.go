package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/wire"
)

// clone stands in for git and `make check` in a clone of the infra repo, whose
// compose file is at path. It keeps each commit's message and whole file.
type clone struct {
	path    string
	commits []cloneCommit
	staged  string
}

type cloneCommit struct{ message, file string }

var releaseLine = regexp.MustCompile(`(?m)^.*MCS_RELEASE:.*$`)

func (c *clone) Run(_ context.Context, command run.Command) (run.Result, error) {
	if command.Name == "make" && command.Args[len(command.Args)-1] == "check" {
		return run.Result{}, nil
	}
	unknown := fmt.Errorf("the clone doesn't know %s %q", command.Name, command.Args)
	if command.Name != "git" || len(command.Args) < 3 {
		return run.Result{}, unknown
	}
	out := ""
	switch args := command.Args[2:]; args[0] {
	case "show":
		rev, _, _ := strings.Cut(args[1], ":")
		n := len(c.commits) - 1
		if rev != "HEAD" {
			var err error
			if n, err = strconv.Atoi(rev); err != nil || n < 0 || n >= len(c.commits) {
				return run.Result{}, unknown
			}
		}
		out = c.commits[n].file
	case "rev-parse":
		out = strconv.Itoa(len(c.commits)-1) + "\n"
	case "log":
		if !slices.Contains(args, "--reverse") || !slices.Contains(args, "-GMCS_RELEASE") {
			return run.Result{}, unknown
		}
		before := ""
		for n, commit := range c.commits {
			if line := releaseLine.FindString(commit.file); line != before {
				out, before = out+strconv.Itoa(n)+"\n", line
			}
		}
	case "add":
		file, err := os.ReadFile(c.path)
		if err != nil {
			return run.Result{}, err
		}
		c.staged = string(file)
	case "commit":
		at := slices.Index(args, "--message")
		if at < 0 || c.staged == "" {
			return run.Result{}, unknown
		}
		c.commits, c.staged = append(c.commits, cloneCommit{args[at+1], c.staged}), ""
	case "push":
	default:
		return run.Result{}, unknown
	}
	return run.Result{Stdout: []byte(out)}, nil
}

// replaced is file with each old text, which it must have, changed to the new.
func replaced(t *testing.T, file string, oldNew ...string) string {
	t.Helper()
	for i := 0; i < len(oldNew); i += 2 {
		if !strings.Contains(file, oldNew[i]) {
			t.Fatalf("the compose file has no %q:\n%s", oldNew[i], file)
		}
		file = strings.Replace(file, oldNew[i], oldNew[i+1], 1)
	}
	return file
}

// cloned gives o a real infra repo over a clone that holds the older release
// and then the current one. With editedMods, the owner has since changed the
// mods by hand.
func cloned(t *testing.T, o *owner, editedMods bool) *clone {
	t.Helper()
	if errSample != nil {
		t.Fatal(errSample)
	}
	// The sample, with some of an owner's own ways in it.
	current := replaced(t, string(sample),
		`VERSION: "1.21.11"`, `VERSION: "1.21.11" # my friends have this one`,
		"      FABRIC_LOADER_VERSION: 0.18.4\n      FABRIC_LAUNCHER_VERSION: 1.1.0\n",
		"      FABRIC_LAUNCHER_VERSION: 1.1.0\n      FABRIC_LOADER_VERSION: 0.18.4\n")
	older := replaced(t, current,
		"1.21.11-20261201-1200", "1.21.10-20261101-1200",
		`VERSION: "1.21.11"`, `VERSION: "1.21.10"`,
		`"4671"`, `"4556"`,
		"stairs:stOld001", "stairs:stOlder01",
		"mcs1:0.18.4:dhOld001.stOld001", "mcs1:0.18.4:dhOld001.stOlder01")
	folder := t.TempDir()
	o.edit("/home/sam/infra", folder)
	c := &clone{
		path:    filepath.Join(folder, "hosts/block/minecraft/compose.yaml"),
		commits: []cloneCommit{{"the older release", older}, {"the current release", current}},
	}
	file := current
	if editedMods {
		file = replaced(t, current, "distanthorizons:dhOld001,stairs:stOld001", "distanthorizons:dhOld001,stairs:stHand01")
		c.commits = append(c.commits, cloneCommit{"mods by hand", file})
	}
	if err := errors.Join(os.MkdirAll(filepath.Dir(c.path), 0o700), os.WriteFile(c.path, []byte(file), 0o600)); err != nil {
		t.Fatal(err)
	}
	o.clone = c
	return c
}

// since shows each commit after the first n: its message, and each line that
// differs from the file before it.
func (c *clone) since(n int) string {
	var all strings.Builder
	for ; n < len(c.commits); n++ {
		fmt.Fprintf(&all, "commit: %s\n", c.commits[n].message)
		before := strings.SplitAfter(c.commits[n-1].file, "\n")
		after := strings.SplitAfter(c.commits[n].file, "\n")
		for i := range max(len(before), len(after)) {
			var from, to string
			if i < len(before) {
				from = before[i]
			}
			if i < len(after) {
				to = after[i]
			}
			if from != to {
				fmt.Fprintf(&all, "line %d\n-%s+%s", i+1, from, to)
			}
		}
	}
	return all.String()
}

// TestEachCommitIsWhatItWas keeps, to the byte, what a release and an undo
// commit.
func TestEachCommitIsWhatItWas(t *testing.T) {
	released := func(outcome wire.Outcome, failure wire.Failure) func(*testing.T) owner {
		return func(t *testing.T) owner { return releasing(t, outcome, failure) }
	}
	done := released(wire.OutcomeDone, "")
	refused := released(wire.OutcomeRefused, wire.FailureCutShort)
	undone := func(t *testing.T) owner { return undoing(t, newUndo) }
	undoRefused := func(t *testing.T) owner {
		o := undone(t)
		o.server.jobs.Ended.Succeeded = false
		o.server.jobs.Ended.Status.LastRun[wire.RunUndo] = wire.Run{For: newUndo, At: after, Outcome: wire.OutcomeRefused, Failure: wire.FailureNoStore}
		return o
	}
	release := []string{"release", "26.4.1"}
	for _, row := range []struct {
		name       string
		owner      func(*testing.T) owner
		args       []string
		editedMods bool
		code       int
		golden     string
	}{
		{"release 26.4.1, done", done, release, false, 0, "release.txt"},
		{"release 26.4.1 --accept-cut-stop, done", done, []string{"release", "26.4.1", "--accept-cut-stop"}, false, 0, "release-accept-cut-stop.txt"},
		{"undo, done", undone, []string{"undo"}, false, 0, "undo.txt"},
		{"release 26.4.1, refused by its job", refused, release, false, 1, "release-refused.txt"},
		{"release 26.4.1, refused after an edit of the mods", refused, release, true, 1, "release-refused-edited-mods.txt"},
		{"undo, refused after an edit of the mods", undoRefused, []string{"undo"}, true, 1, "undo-refused-edited-mods.txt"},
	} {
		t.Run(row.name, func(t *testing.T) {
			o := row.owner(t)
			c := cloned(t, &o, row.editedMods)
			seeded := len(c.commits)
			o.server.answer = "y\n"
			code, stdout, stderr := o.run(row.args...)
			if code != row.code {
				t.Errorf("exit %d, want %d, stdout %q, stderr %q", code, row.code, stdout, stderr)
			}
			golden(t, "commits/"+row.golden, c.since(seeded))
		})
	}
}
