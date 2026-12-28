package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/wire"
)

// warned is what every command shows first when the host's report has two warnings.
const warned = "Needs attention:\n  - the newest backup is too old\n    Run `mcsctl backup`, for which the game stops, and put right what it reports.\n  - there is no offsite copy\n    Run `mcsctl watch` on the Mac that makes the copies: it makes one if it is due, or says why it can't.\n\n"

// acting lists the commands that change something, each with what it says right after
// the warnings.
var acting = map[string]string{
	"release 26.4.1": "This release changes on Block Party:\n",
	"undo":           "This undo takes Block Party back from ",
	"backup":         "Backing up the world on Block Party.",
}

// act runs mcsctl with that line of arguments and a yes, on a machine where a release,
// an undo and a backup can all go ahead.
func act(t *testing.T, line string, change func(*server)) (o owner, code int, stdout, stderr string) {
	t.Helper()
	o = undoing(t, newUndo)
	o.server.jobs.Ended.Status.LastRun[wire.RunProtect] = wire.Run{For: newID, At: after, Outcome: wire.OutcomeDone}
	o.server.jobs.Ended.Status.LastRun[wire.RunBackup] = wire.Run{At: after, Outcome: wire.OutcomeDone, Backup: "b"}
	o.server.answer = "y\n"
	change(o.server)
	code, stdout, stderr = o.run(strings.Fields(line)...)
	return o, code, stdout, stderr
}

// Which problems raise a warning is package report's to test.
func TestWarningsComeBeforeAnythingElseAndStopNothing(t *testing.T) {
	for line, next := range acting {
		o, code, stdout, stderr := act(t, line, func(s *server) {
			s.Status.Warnings = []wire.Warning{{ID: wire.WarningBackupOld, Text: "the newest backup is too old"}, {ID: wire.WarningCopyOld, Text: "there is no offsite copy"}}
		})
		if code != 0 || stderr != "" || !strings.HasPrefix(stdout, warned+next) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want it to go ahead after %q", line, code, stdout, stderr, warned+next)
		}
		if len(o.server.jobs.Ran) != 1 {
			t.Errorf("%s: ran the jobs %v, want one", line, o.server.jobs.Ran)
		}
	}
}

func TestWarningsFromAnOldReportSayHowOldTheyAre(t *testing.T) {
	o := undoing(t, newUndo)
	o.server.Status.Warnings = []wire.Warning{{ID: wire.WarningBackupOld, Text: "the newest backup is too old"}}
	o.status(1)
	o.server.Job = "backup"
	want := "The backup job is running on Block Party, so there is no new report until it ends.\n" +
		"The last report is from Dec 22, 2026 16:30.\nNeeds attention:\n  - the newest backup is too old\n    Run `mcsctl backup`, for which the game stops, and put right what it reports.\n\nThis undo takes "
	if _, stdout, _ := o.undo("n\n"); !strings.HasPrefix(stdout, want) {
		t.Errorf("got %q, want %q", stdout, want)
	}
}

func TestAHoldIsNotDatedToAnOldReport(t *testing.T) {
	o := undoing(t, newUndo)
	o.status(0)
	o.server.held, o.server.Err = true, errors.New("Doco-CD may be busy")
	want := "There is no new report from Block Party: Doco-CD may be busy\nNeeds attention:\n  - the game is held: "
	if _, stdout, _ := o.undo("n\n"); !strings.HasPrefix(stdout, want) {
		t.Errorf("got %q, want %q", stdout, want)
	}
}

func TestNothingIsDoneWhenTheHostCannotBeReached(t *testing.T) {
	for line := range acting {
		o, code, stdout, stderr := act(t, line, func(s *server) { s.Err = unreached })
		// What to check is in the host's own error, and package host's to test.
		if want := "mcsctl: mcsctl can't reach Block Party, so nothing was changed: ssh can't connect\n"; code != 1 || stdout != "" || stderr != want {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want %q", line, code, stdout, stderr, want)
		}
		o.changedNothing(line)
	}
}

// Which command finishes which is package hold's to test.
func TestNothingIsDoneWhenAnotherReleaseOrUndoIsUnfinished(t *testing.T) {
	const warning, running = "Needs attention:\n  - the game is held", "The protect job is running on Block Party"
	byRelease := func(s *server) { s.held, s.asked = true, aRelease("1.21.11", false) }
	byAccepting := func(s *server) { s.held, s.asked = true, aRelease("26.4.1", true) }
	byRunning := func(s *server) { byRelease(s); s.Job = "protect" } // as after mcsctl lost contact
	byUndo := func(s *server) { s.held, s.asked = true, anUndo("undo-1", older) }
	for _, tt := range []struct {
		line   string
		held   func(*server)
		finish string
		shows  string // how stdout starts
	}{
		{"release 26.3", byRelease, "mcsctl release 1.21.11", warning},
		{"release 26.4.1", byAccepting, "mcsctl release 26.4.1 --accept-cut-stop", warning},
		{"undo", byRunning, "mcsctl release 1.21.11", running},
		{"undo", byRelease, "mcsctl release 1.21.11", warning},
		{"backup", byRelease, "mcsctl release 1.21.11", warning},
		{"backup", byRunning, "mcsctl release 1.21.11", running},
		{"release 1.21.11", byUndo, "mcsctl undo " + older, warning},
		{"backup", byUndo, "mcsctl undo " + older, warning},
		{"undo " + oldest, byUndo, "mcsctl undo " + older, warning},
	} {
		o, code, stdout, stderr := act(t, tt.line, tt.held)
		want := "mcsctl: `" + tt.finish + "` is unfinished and has the game held, so nothing was changed: run it again to finish it\n"
		if code != 1 || stderr != want || !strings.HasPrefix(stdout, tt.shows) || strings.Contains(stdout, "[y/N]") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want %q, then %q", tt.line, code, stdout, stderr, tt.shows, want)
		}
		o.changedNothing(tt.line)
	}
}

// Finishing an undo is TestAnUnfinishedUndoIsFinishedWithoutAskingAgain's to test.
func TestTheSameReleaseAgainGoesAhead(t *testing.T) {
	for line, held := range map[string]func(*server){
		"release 26.4.1":                   func(s *server) { s.held, s.asked = true, aRelease("26.4.1", false) },
		"release 26.4.1 --accept-cut-stop": func(s *server) { s.held, s.asked = true, aRelease("26.4.1", true) },
	} {
		if o, code, stdout, stderr := act(t, line, held); code != 0 || stderr != "" || len(o.messages()) != 2 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, pushed %q, want it done", line, code, stdout, stderr, o.messages())
		}
	}
}

// There is no command to finish, so none is refused.
func TestAHoldMadeByHandOnlyWarns(t *testing.T) {
	for line := range acting {
		_, code, stdout, stderr := act(t, line, func(s *server) { s.held = true })
		if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "Needs attention:\n  - the game is held") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want the warning, then for it to go ahead", line, code, stdout, stderr)
		}
	}
}

func TestNothingIsDoneWhenTheInfraRepoCannotBeRead(t *testing.T) {
	failure := errors.New("git can't be run")
	for name, change := range map[string]func(*server){
		"whether the game is held": func(s *server) { s.heldErr = failure },
		"what has the game held":   func(s *server) { s.held, s.askErr = true, failure },
	} {
		for line := range acting {
			o, code, _, stderr := act(t, line, change)
			if want := "mcsctl can't tell whether a release or undo is unfinished, so nothing was changed: git can't be run\n"; code != 1 || !strings.Contains(stderr, want) {
				t.Errorf("%s, %s: exit %d, stderr %q, want %q", name, line, code, stderr, want)
			}
			o.changedNothing(name + ", " + line)
		}
	}
}

func TestAnUnfinishedReleaseThatCannotGoAheadSaysHowToLiftTheHold(t *testing.T) {
	o, code, _, stderr := act(t, "release 1.99", func(s *server) { s.held, s.asked = true, aRelease("1.99", false) })
	if want := "there is no Minecraft release 1.99\nThe game stays held. If this release can't go ahead any more, lift the hold by hand, as docs/runbooks/stuck-hold.md in the mc-managed repo says"; code != 1 || !strings.Contains(stderr, want) {
		t.Errorf("exit %d, stderr %q, want %q", code, stderr, want)
	}
	o.changedNothing("release 1.99")
}

func TestAnUndoWithNothingToGoBackToWarnsThenRefuses(t *testing.T) {
	o, code, stdout, stderr := act(t, "undo", func(s *server) {
		s.Status.Snapshots = nil
		s.Status.Warnings = []wire.Warning{{ID: wire.WarningBackupOld, Text: "there is no backup"}}
	})
	if want := "nothing was changed: there is no protected backup from an earlier release"; code != 1 || stdout != "Needs attention:\n  - there is no backup\n    Run `mcsctl backup`, for which the game stops, and put right what it reports.\n\n" || !strings.Contains(stderr, want) {
		t.Errorf("exit %d, stdout %q, stderr %q, want the warning, then %q", code, stdout, stderr, want)
	}
	o.changedNothing("undo")
}
