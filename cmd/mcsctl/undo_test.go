package main

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Three releases, the oldest first. The game runs the last.
const (
	oldest = "1.21.9-20261001-1200"
	older  = "1.21.10-20261101-1200"
	latest = "1.21.11-20261201-1200"
)

// newUndo is the ID of an undo made at the time that newOwner's clock says.
const newUndo = "undo-20261222-164500"

// undoing is an owner's machine whose game runs the last of three releases, with a
// protected backup of each of the others, and whose next undo job is done for the
// undo with that ID.
func undoing(t *testing.T, id string) owner {
	t.Helper()
	o := releasing(t, wire.OutcomeDone, "")
	o.server.history = nil
	for _, is := range []struct{ id, minecraft string }{{oldest, "1.21.9"}, {older, "1.21.10"}, {latest, "1.21.11"}} {
		was := o.server.pins
		was.ID, was.Minecraft.Name = is.id, is.minecraft
		o.server.history = append(o.server.history, was)
	}
	o.server.pins = o.server.history[2]
	o.server.Status.Snapshots = []wire.Snapshot{
		{ID: "a", Time: at(1, 17), Release: older, Protected: true},
		{ID: "b", Time: at(1, 3), Release: oldest, Protected: true},
		{ID: "c", Time: at(22, 3), Release: latest},
	}
	o.server.jobs.Ended.Status.LastRun = map[wire.RunKind]wire.Run{wire.RunUndo: {For: id, At: after, Outcome: wire.OutcomeDone}}
	return o
}

// undo runs `mcsctl undo` with args, and gives it that answer.
func (o owner) undo(answer string, args ...string) (code int, stdout, stderr string) {
	o.t.Helper()
	o.server.answer = answer
	return o.run(append([]string{"undo"}, args...)...)
}

// undid checks that one undo with that ID was held, run and committed, and that it
// put back the release to, of that Minecraft. Its commits name that release, also
// when the owner didn't.
func (o owner) undid(id, to, minecraft string) {
	o.t.Helper()
	command := "mcsctl undo " + to
	if want := []string{command + ": hold the game for " + id, command + ": done, with the hold lifted"}; !slices.Equal(o.messages(), want) {
		o.t.Errorf("pushed %q, want %q", o.messages(), want)
	}
	if got, want := o.server.repo.Asked, map[string]string{"MCS_UNDO_ID": id, "MCS_UNDO_TO": to}; !maps.Equal(got, want) {
		o.t.Errorf("asked %q of the job, want %q", got, want)
	}
	if ran := o.server.jobs.Ran; !slices.Equal(ran, []wire.RunKind{wire.RunUndo}) {
		o.t.Errorf("ran the jobs %v, want one undo", ran)
	}
	// Each release of undoing has the same Fabric and mods.
	for _, pin := range []string{`MCS_RELEASE: "` + to + `"`, `VERSION: "` + minecraft + `"`, `MOTD: "Welcome to our world\nmcs1:0.18.4:dhOld001.stNew001"`} {
		if !strings.Contains(o.server.pinned, " "+pin+"\n") {
			o.t.Errorf("the undo commits no %s in:\n%s", pin, o.server.pinned)
		}
	}
}

// changedNothing checks that nothing was committed, and no job was run.
func (o owner) changedNothing(name string) {
	o.t.Helper()
	if o.server.repo.Commits != nil || o.server.jobs.Ran != nil {
		o.t.Errorf("%s: pushed %q, and ran the jobs %v, want neither", name, o.messages(), o.server.jobs.Ran)
	}
}

func TestUndoOnTheOwnersYes(t *testing.T) {
	o := undoing(t, newUndo)
	code, stdout, stderr := o.undo("y\n")
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "undo.txt", stdout)
	o.undid(newUndo, older, "1.21.10")
}

func TestUndoToTheReleaseThatIsNamed(t *testing.T) {
	o := undoing(t, newUndo)
	o.server.Status.Snapshots = o.server.Status.Snapshots[1:] // none of the one in between
	code, stdout, stderr := o.undo("y\n", oldest)
	if want := "It goes back past these, which have no protected backup: " + older + ".\n\nGo ahead"; code != 0 || stderr != "" || !strings.Contains(stdout, want) {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q before the question", code, stdout, stderr, want)
	}
	o.undid(newUndo, oldest, "1.21.9")
}

func TestUndoOnAnythingButAYesChangesNothing(t *testing.T) {
	for _, answer := range []string{"n\n", "\n", ""} {
		o := undoing(t, newUndo)
		code, stdout, stderr := o.undo(answer)
		if code != 0 || stderr != "" || !strings.HasSuffix(stdout, "Nothing was changed.\n") {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", answer, code, stdout, stderr)
		}
		o.changedNothing(answer)
	}
}

func TestAnUnfinishedUndoIsFinishedWithoutAskingAgain(t *testing.T) {
	for _, args := range [][]string{nil, {oldest}} {
		o := undoing(t, "undo-1")
		o.server.held, o.server.asked = true, anUndo("undo-1", oldest)
		o.server.Status.Snapshots = nil // the undo may be done, so its backup isn't needed
		code, stdout, stderr := o.undo("", args...)
		if want := "\nFinishing the undo to the release " + oldest; code != 0 || stderr != "" || !strings.Contains(stdout, want) || strings.Contains(stdout, "[y/N]") {
			t.Errorf("%q: exit %d, stdout %q, stderr %q, want %q and no question", args, code, stdout, stderr, want)
		}
		o.undid("undo-1", oldest, "1.21.9")
	}
}

// As after a release: the owner's edit of the mods went up with the hold.
func TestUndoThatDoesNotGoThroughTakesBackAnEditOfTheMods(t *testing.T) {
	for name, unfinished := range map[string]bool{"a new undo": false, "finishing one": true} {
		t.Run(name, func(t *testing.T) {
			o := undoing(t, newUndo)
			if unfinished { // which reads the current release at another place
				o.server.held, o.server.asked = true, anUndo(newUndo, older)
			}
			o.server.pins.Mods = o.server.pins.Mods[:1] // one was removed
			o.server.jobs.Ended.Succeeded = false
			o.server.jobs.Ended.Status.LastRun[wire.RunUndo] = wire.Run{For: newUndo, At: after, Outcome: wire.OutcomeRefused, Failure: wire.FailureNoStore}
			code, _, stderr := o.undo("y\n")
			want := "Your edit of the mods was taken back with the hold: make it again in the infra repo, and commit it, before you run a release for it\n"
			if code != 1 || !strings.HasSuffix(stderr, want) {
				t.Errorf("exit %d, stderr %q, want %q", code, stderr, want)
			}
			if pin := ` MODRINTH_PROJECTS: "distanthorizons:dhOld001,stairs:stNew001"` + "\n"; !strings.Contains(o.server.pinned, pin) {
				t.Errorf("the lift commits no %s in:\n%s", pin, o.server.pinned)
			}
		})
	}
}

// A push can arrive though git says that it failed. Then the command that mcsctl says
// to run again must not go back one release more.
func TestAnUndoRunAgainAfterItsLastPushGoesNoFurtherBack(t *testing.T) {
	o := undoing(t, newUndo)
	o.server.repo.Errs = []error{hold.PushError{Err: errors.New("the connection was lost")}}
	code, _, stderr := o.undo("y\n")
	if want := "The game stays held. Run `mcsctl undo " + older + "` again to finish it. Before you lift the hold by hand"; code != 1 || !strings.Contains(stderr, want) {
		t.Errorf("exit %d, stderr %q, want %q", code, stderr, want)
	}
	o.server.pins = o.server.history[1] // as after a git pull
	o.server.history = append(o.server.history, o.server.pins)
	o.server.repo.Commits, o.server.jobs.Ran = nil, nil
	code, stdout, stderr := o.undo("y\n", older)
	if want := older + " is the current release already, so there is nothing to undo\n"; code != 1 || stdout != "" || !strings.Contains(stderr, want) {
		t.Errorf("again: exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	o.changedNothing("again")
}

func TestUndoRefuses(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*server)
		args   []string
		want   string
	}{
		"its release is lost": {
			func(s *server) { s.held, s.asked = true, anUndo("undo-1", "gone") }, nil,
			"`git pull` in the repo's clone may bring them\nThe game stays held. Once they are in that history, run `mcsctl undo gone` again to finish it\n",
		},
		"its current release can't be read": {
			func(s *server) {
				s.held, s.asked, s.pinsErr = true, anUndo("undo-1", older), errors.New("TYPE isn't set")
			}, nil,
			"TYPE isn't set\nThe game stays held. Once that is put right, run `mcsctl undo " + older + "` again to finish it\n",
		},
		"no protected backup": {
			func(s *server) { s.Status.Snapshots = s.Status.Snapshots[2:] }, nil,
			"nothing was changed: there is no protected backup from an earlier release, so there is nothing to go back to\n`mcsctl release <minecraft-version>` changes what runs without going back\n",
		},
		"none of the one named": {
			func(s *server) { s.Status.Snapshots = s.Status.Snapshots[:1] }, []string{oldest},
			"nothing was changed: the release " + oldest + " has no protected backup, so an undo can't go back to it; these have one: " + older + "\n",
		},
		"no pins": {
			func(s *server) { s.history = s.history[2:] }, nil,
			"nothing was changed: the pins of the release " + older + " aren't in the infra repo's history, so mcsctl can't go back to it: `git pull` in the repo's clone may bring them\n",
		},
		"there was never a report": {
			func(s *server) { s.Job = "backup" }, nil,
			"it isn't known which backups there are, so nothing was changed: run it again once Block Party gives a new report\n",
		},
		"the current release can't be read": {
			func(s *server) { s.pinsErr = errors.New("TYPE isn't set") }, nil, "TYPE isn't set\n",
		},
	} {
		o := undoing(t, newUndo)
		tt.change(o.server)
		code, stdout, stderr := o.undo("y\n", tt.args...)
		if code != 1 || strings.Contains(stdout, "[y/N]") || !strings.Contains(stderr, tt.want) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want %q", name, code, stdout, stderr, tt.want)
		}
		o.changedNothing(name)
	}
}

func TestUndoByAnOldReportSaysSo(t *testing.T) {
	o := undoing(t, newUndo)
	o.status(0)
	o.server.Err = errors.New("Doco-CD may be busy")
	_, stdout, _ := o.undo("n\n")
	for _, want := range []string{"There is no new report from Block Party: Doco-CD may be busy\nThis undo takes", "That is as of the last report, from Dec 22, 2026 16:30.\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("got %q, want %q", stdout, want)
		}
	}
}
