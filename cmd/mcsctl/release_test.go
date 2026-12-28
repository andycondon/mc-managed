package main

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// newID is the ID of a release made at the time that newOwner's clock says.
const newID = "26.4.1-20261222-1645"

// protectedAt is when the protect job of releasing makes its report. It is newer
// than the one before the release.
var protectedAt = at(22, 22)

// releasing is an owner's machine whose game runs an older release, and whose next
// protect job ends as outcome and failure say.
func releasing(t *testing.T, outcome wire.Outcome, failure wire.Failure) owner {
	t.Helper()
	o := ready(t)
	o.edit("MIT,LGPL-3.0-only", "MIT,LGPL-3.0-only,Apache-2.0")
	o.server.pins = release.Release{
		ID:             "1.21.11-20261201-1200",
		Minecraft:      wire.GameVersion{Name: "1.21.11", DataVersion: 4671},
		Image:          release.Image{Tag: "itzg/minecraft-server:2026.12.0-java21", Digest: "sha256:1111111111111111111111111111111111111111111111111111111111111111"},
		FabricLoader:   "0.18.4",
		FabricLauncher: "1.1.0",
		Mods:           []release.ModPin{{Project: "distanthorizons", Version: "dhOld001"}, {Project: "stairs", Version: "stNew001"}},
	}
	before := o.server.pins
	before.ID, before.Minecraft.Name = "1.21.10-20261001-1200", "1.21.10"
	o.server.history = []release.Release{before, o.server.pins}
	o.server.Status.Snapshots = []wire.Snapshot{
		{ID: "a", Time: at(1, 17), Release: before.ID, Protected: true},
		{ID: "b", Time: at(22, 3), Release: "1.21.11-20261201-1200"},
	}
	status := well()
	status.At = protectedAt
	status.LastRun = map[wire.RunKind]wire.Run{wire.RunProtect: {For: newID, At: after, Outcome: outcome, Failure: failure}}
	o.server.jobs.Ended = job.Ended{Succeeded: outcome == wire.OutcomeDone, Started: at(22, 21), Status: status}
	return o
}

// release runs `mcsctl release` with args, and gives it that answer.
func (o owner) release(answer string, args ...string) (code int, stdout, stderr string) {
	o.t.Helper()
	o.server.answer = answer
	return o.run(append([]string{"release"}, args...)...)
}

// kept checks when the report that is kept for next time was made.
func (o owner) kept(want time.Time) {
	o.t.Helper()
	if kept, err := readLastReport(o.places.LastReport); err != nil || kept == nil || !kept.At.Equal(want) {
		o.t.Errorf("the report kept for next time is %+v, %v, want the one made at %s", kept, err, want)
	}
}

// messages lists the messages of the commits that were pushed.
func (o owner) messages() []string {
	var all []string
	for _, commit := range o.server.repo.Commits {
		all = append(all, commit.Message)
	}
	return all
}

const (
	held        = "mcsctl release 26.4.1: hold the game for " + newID
	releaseDone = "mcsctl release 26.4.1: done, with the hold lifted"
	notDone     = "mcsctl release 26.4.1: not done, so the current release comes back"
)

// released checks that one release of 26.4.1 was shown, held, run and committed:
// what was said, its commits and pins, what was asked of the job, and the report
// that is kept.
func (o owner) released(stdout string) {
	o.t.Helper()
	golden(o.t, "release.txt", stdout)
	if want := []string{held, releaseDone}; !slices.Equal(o.messages(), want) {
		o.t.Errorf("pushed %q, want %q", o.messages(), want)
	}
	for _, pin := range []string{
		`MCS_RELEASE: "` + newID + `"`, `VERSION: "26.4.1"`, `MCS_DATA_VERSION: "5012"`,
		`image: "itzg/minecraft-server:2026.12.1-java25@sha256:2222222222222222222222222222222222222222222222222222222222222222"`,
		`FABRIC_LOADER_VERSION: "0.20.1"`, `FABRIC_LAUNCHER_VERSION: "2.0.1"`,
		`MODRINTH_PROJECTS: "distanthorizons:dhNew001,stairs:stNew001,fabric-api:apiNew01"`,
		`MOTD: "Welcome to our world\nmcs1:0.20.1:dhNew001.stNew001.apiNew01"`,
	} {
		if !strings.Contains(o.server.pinned, " "+pin+"\n") {
			o.t.Errorf("the release commits no %s in:\n%s", pin, o.server.pinned)
		}
	}
	want := map[string]string{"MCS_NEXT_RELEASE": newID, "MCS_NEXT_VERSION": "26.4.1", "MCS_NEXT_DATA_VERSION": "5012", "MCS_ACCEPT_CUT_STOP": ""}
	if got := o.server.repo.Asked; !maps.Equal(got, want) {
		o.t.Errorf("asked %q of the job, want %q", got, want)
	}
	if ran := o.server.jobs.Ran; !slices.Equal(ran, []wire.RunKind{wire.RunProtect}) {
		o.t.Errorf("ran the jobs %v, want one protect", ran)
	}
	o.kept(protectedAt.Add(time.Minute)) // from the wait for the game to be up
}

func TestReleaseOnTheOwnersYes(t *testing.T) {
	o := releasing(t, wire.OutcomeDone, "")
	code, stdout, stderr := o.release("y\n", "26.4.1")
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	o.released(stdout)
}

func TestReleaseOnAnythingButAYesChangesNothing(t *testing.T) {
	for _, answer := range []string{"n\n", "\n", "", "yeah no\n"} {
		o := releasing(t, wire.OutcomeDone, "")
		code, stdout, stderr := o.release(answer, "26.4.1")
		if code != 0 || stderr != "" || !strings.HasSuffix(stdout, "Nothing was changed.\n") {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", answer, code, stdout, stderr)
		}
		if o.server.repo.Commits != nil || o.server.jobs.Ran != nil {
			t.Errorf("%q: pushed %q, and ran the jobs %v, want neither", answer, o.messages(), o.server.jobs.Ran)
		}
	}
}

func TestReleaseWithAModThatCannotBeReleasedAsksNothing(t *testing.T) {
	o := releasing(t, wire.OutcomeDone, "")
	o.edit(",Apache-2.0", "")
	code, stdout, stderr := o.release("y\n", "26.4.1")
	if want := "fabric-api, which stairs needs, has the licence Apache-2.0"; code != 1 || stdout != "" || !strings.Contains(stderr, want) {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	if o.server.repo.Commits != nil {
		t.Errorf("pushed %q, want nothing", o.messages())
	}
}

func TestReleaseThatDoesNotGoThrough(t *testing.T) {
	for name, tt := range map[string]struct {
		failure wire.Failure
		want    []string
	}{
		"the world is newer":          {wire.FailureNewer, []string{"the protected backup on Block Party refused: a newer Minecraft saved the world. Release that version or a newer one"}},
		"there is too little room":    {wire.FailureOutOfRoom, []string{"refused: there isn't enough free disk. Free room on the host's disk"}},
		"the last stop was cut short": {wire.FailureCutShort, []string{"the game's last stop was cut short", "by itself\n`mcsctl release 26.4.1 --accept-cut-stop` goes ahead without a backup\n"}},
	} {
		o := releasing(t, wire.OutcomeRefused, tt.failure)
		code, _, stderr := o.release("yes\n", "26.4.1")
		for _, want := range append(tt.want, "the current release comes back by itself") {
			if code != 1 || !strings.Contains(stderr, want) {
				t.Errorf("%s: exit %d, stderr %q, want %q", name, code, stderr, want)
			}
		}
		if only := tt.failure != wire.FailureCutShort; only == strings.Contains(stderr, "--accept-cut-stop") {
			t.Errorf("%s: stderr %q", name, stderr)
		}
		if strings.Contains(stderr, "taken back") {
			t.Errorf("%s: stderr %q says that an edit was taken back", name, stderr)
		}
		if strings.Contains(stderr, "Look at the world") {
			t.Errorf("%s: stderr %q says to look at the world", name, stderr)
		}
		if o.server.pinned != "" {
			t.Errorf("%s: the new release was pinned", name)
		}
		if want := []string{held, notDone}; !slices.Equal(o.messages(), want) {
			t.Errorf("%s: pushed %q, want %q", name, o.messages(), want)
		}
		o.kept(protectedAt)
	}
}

// The owner's edit of the mods went up with the hold, so lifting that alone would
// start the game on it, with no backup.
func TestReleaseThatDoesNotGoThroughTakesBackAnEditOfTheMods(t *testing.T) {
	distant, stairs := release.ModPin{Project: "distanthorizons", Version: "dhOld001"}, release.ModPin{Project: "stairs", Version: "stNew001"}
	for name, tt := range map[string]struct {
		mods    []release.ModPin // as the owner left them
		written string           // the same, in the compose file
	}{
		"a mod was removed": {[]release.ModPin{distant}, "distanthorizons:dhOld001"},
		"a mod was added":   {[]release.ModPin{distant, stairs, {Project: "fabric-api"}}, "distanthorizons:dhOld001,stairs:stNew001,fabric-api"},
	} {
		t.Run(name, func(t *testing.T) {
			o := releasing(t, wire.OutcomeRefused, wire.FailureCutShort)
			// An earlier commit of the same release, which the last one stands over.
			earlier := o.server.pins
			earlier.Mods = []release.ModPin{stairs}
			o.server.history = slices.Insert(o.server.history, 1, earlier)
			o.server.pins.Mods = tt.mods
			o.server.pins.FabricLoader = "0.18.9" // changed by hand too
			o.server.compose = []byte(strings.NewReplacer(
				`"distanthorizons:dhOld001,stairs:stOld001"`, `"`+tt.written+`"`,
				"FABRIC_LOADER_VERSION: 0.18.4", "FABRIC_LOADER_VERSION: 0.18.9",
			).Replace(string(sample)))
			code, _, stderr := o.release("y\n", "26.4.1")
			want := "The hold is lifted, so the current release comes back by itself\n" +
				"Your edit of the mods was taken back with the hold: make it again in the infra repo, and commit it, before you run a release for it\n" +
				"`mcsctl release 26.4.1 --accept-cut-stop` goes ahead without a backup\n"
			if code != 1 || !strings.HasSuffix(stderr, want) {
				t.Errorf("exit %d, stderr %q, want %q", code, stderr, want)
			}
			if want := []string{held, notDone}; !slices.Equal(o.messages(), want) {
				t.Errorf("pushed %q, want %q", o.messages(), want)
			}
			for _, pin := range []string{
				`MCS_RELEASE: "1.21.11-20261201-1200"`, `VERSION: "1.21.11"`, "FABRIC_LOADER_VERSION: 0.18.9",
				`MODRINTH_PROJECTS: "distanthorizons:dhOld001,stairs:stNew001"`,
				`MOTD: "Welcome to our world\nmcs1:0.18.9:dhOld001.stNew001"`,
			} {
				if !strings.Contains(o.server.pinned, " "+pin+"\n") {
					t.Errorf("the lift commits no %s in:\n%s", pin, o.server.pinned)
				}
			}
		})
	}
}

func TestReleaseOverAWorldThatCannotBeReadKeepsTheGameHeld(t *testing.T) {
	keepsTheGameHeld(t, wire.FailureUnknown, "refused: it can't tell which Minecraft saved the world\n",
		"Look at the world before the game starts on it, as docs/runbooks/stuck-hold.md in the mc-managed repo says. Once it can be read, run `", "` again to finish it\n")
}

func TestReleaseOverAMissingWorldKeepsTheGameHeld(t *testing.T) {
	keepsTheGameHeld(t, wire.FailureNoWorld, "refused: there is no world\n",
		"Put the world back before the game starts, or it makes a new one in its place: docs/runbooks/stuck-hold.md in the mc-managed repo says how. Then run `", "` again to finish it\n")
}

// The job looks for its store before the world, so a second run can be refused for the
// store alone while the world is still missing.
func TestReleaseThatIsRunAgainOverAMissingWorldKeepsTheGameHeld(t *testing.T) {
	const putBack = "The game stays held. Put the world back, or look at it, before the game starts on it or makes a new one: docs/runbooks/stuck-hold.md in the mc-managed repo says how. Then run `mcsctl release 26.4.1` again to finish it\n"
	for name, tt := range map[string]struct {
		err  error // why the job doesn't start, or nil
		want string
	}{
		"the store is missing too": {nil, "refused: the backup store is missing"},
		"the job doesn't start":    {errors.New("no such job"), "didn't start: no such job\nBefore that, the host said that there is no world"},
	} {
		t.Run(name, func(t *testing.T) {
			o := releasing(t, wire.OutcomeRefused, wire.FailureNoStore)
			o.server.held, o.server.asked = true, aRelease("26.4.1", false)
			o.server.Status.World, o.server.jobs.Ended.Status.World = wire.World{}, wire.World{}
			o.server.jobs.Err = tt.err
			code, _, stderr := o.release("y\n", "26.4.1")
			if code != 1 || !strings.Contains(stderr, tt.want) || !strings.HasSuffix(stderr, putBack) {
				t.Errorf("exit %d, stderr %q, want %q and %q", code, stderr, tt.want, putBack)
			}
			if want := []string{held}; !slices.Equal(o.messages(), want) {
				t.Errorf("pushed %q, want %q", o.messages(), want)
			}
		})
	}
}

// keepsTheGameHeld checks that a release whose protect job refuses with failure,
// with and without --accept-cut-stop, says the refusal and keeps the game held.
// before and after are what it says around the command to run again.
func keepsTheGameHeld(t *testing.T, failure wire.Failure, refusal, before, after string) {
	t.Helper()
	for _, args := range [][]string{{"26.4.1"}, {"26.4.1", "--accept-cut-stop"}} {
		o := releasing(t, wire.OutcomeRefused, failure)
		code, _, stderr := o.release("y\n", args...)
		command := "mcsctl release " + strings.Join(args, " ")
		for _, want := range []string{refusal, "The game stays held. " + before + command + after} {
			if code != 1 || !strings.Contains(stderr, want) {
				t.Errorf("%s: exit %d, stderr %q, want %q", command, code, stderr, want)
			}
		}
		if strings.Contains(stderr, "without a backup") {
			t.Errorf("%s: stderr %q offers to go ahead without a backup", command, stderr)
		}
		if want := []string{command + ": hold the game for " + newID}; !slices.Equal(o.messages(), want) {
			t.Errorf("%s: pushed %q, want %q", command, o.messages(), want)
		}
		if o.server.pinned != "" {
			t.Errorf("%s: the new release was pinned", command)
		}
	}
}

// A new server's game is held until its first release, its pins are empty, and it
// has no world, so the protect job is done without a backup.
func TestTheFirstReleaseOfANewServer(t *testing.T) {
	for name, asked := range map[string]hold.Unfinished{
		"nothing is asked of a job":         {},
		"a first try was cut off unwritten": aRelease("26.4.1", false),
	} {
		t.Run(name, func(t *testing.T) {
			o := releasing(t, wire.OutcomeDone, "")
			o.server.held, o.server.asked = true, asked
			o.server.pins = release.Release{Mods: []release.ModPin{{Project: "fabric-api"}}}
			o.server.history = nil
			o.server.Status.Snapshots, o.server.Status.World = nil, wire.World{}
			o.server.jobs.Ended.Status.Snapshots, o.server.jobs.Ended.Status.World = nil, wire.World{}
			code, stdout, stderr := o.release("y\n", "26.4.1")
			if want := "The release " + newID + " is done, and the game is up.\n"; code != 0 || stderr != "" || !strings.HasSuffix(stdout, want) {
				t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
			}
			if want := []string{held, releaseDone}; !slices.Equal(o.messages(), want) {
				t.Errorf("pushed %q, want %q", o.messages(), want)
			}
			for _, pin := range []string{`MCS_RELEASE: "` + newID + `"`, `VERSION: "26.4.1"`, `MCS_DATA_VERSION: "5012"`, `MODRINTH_PROJECTS: "fabric-api:apiNew01"`} {
				if !strings.Contains(o.server.pinned, " "+pin+"\n") {
					t.Errorf("the release commits no %s in:\n%s", pin, o.server.pinned)
				}
			}
			if ran := o.server.jobs.Ran; !slices.Equal(ran, []wire.RunKind{wire.RunProtect}) {
				t.Errorf("ran the jobs %v, want one protect", ran)
			}
		})
	}
}

// Nothing but a release can start a new server's game, so what it says of a first one that
// doesn't go through mustn't have the owner lift the hold.
func TestAFirstReleaseThatDoesNotGoThroughSaysToLeaveTheGameHeld(t *testing.T) {
	const another = "Before you run it with another version or flag, set MCS_NEXT_VERSION back to \"\" in the infra repo, and commit and push that\n"
	for name, tt := range map[string]struct {
		version, want string
	}{
		"it can't be worked out":      {"1.99", "The game stays held until the server's first release, so leave its replicas at 0. " + another},
		"the last stop was cut short": {"26.4.1", "To go ahead without a backup instead, add --accept-cut-stop. " + another},
	} {
		o := releasing(t, wire.OutcomeRefused, wire.FailureCutShort)
		o.server.held, o.server.asked = true, hold.Unfinished{}
		o.server.pins, o.server.history = release.Release{Mods: []release.ModPin{{Project: "fabric-api"}}}, nil
		o.server.repo.Errs = []error{errors.New("the infra repo's own check refused the commit")}
		code, _, stderr := o.release("y\n", tt.version)
		if code != 1 || !strings.HasSuffix(stderr, tt.want) || strings.Contains(stderr, "Once that has lifted the hold") {
			t.Errorf("%s: exit %d, stderr %q, want %q", name, code, stderr, tt.want)
		}
	}
}

// While the game is held, only the same command goes ahead.
func TestACutShortStopWithTheGameStillHeldSaysWhatToRunFirst(t *testing.T) {
	o := releasing(t, wire.OutcomeRefused, wire.FailureCutShort)
	o.server.repo.Errs = []error{errors.New("git push failed")}
	code, _, stderr := o.release("y\n", "26.4.1")
	want := "The game stays held. Run `mcsctl release 26.4.1` again to finish it. Before you lift the hold by hand, see docs/runbooks/stuck-hold.md in the mc-managed repo\n" +
		"Once that has lifted the hold, `mcsctl release 26.4.1 --accept-cut-stop` goes ahead without a backup\n"
	if code != 1 || !strings.HasSuffix(stderr, want) {
		t.Errorf("exit %d, stderr %q, want %q", code, stderr, want)
	}
}

func TestReleaseThatAcceptsACutShortStop(t *testing.T) {
	o := releasing(t, wire.OutcomeDone, "")
	code, stdout, stderr := o.release("y\n", "26.4.1", "--accept-cut-stop")
	if code != 0 || stderr != "" || o.server.repo.Asked["MCS_ACCEPT_CUT_STOP"] != "true" || len(o.messages()) != 2 {
		t.Errorf("exit %d, stderr %q, asked %q, pushed %q", code, stderr, o.server.repo.Asked, o.messages())
	}
	golden(t, "release-accept-cut-stop.txt", stdout)
	busy := errors.New("Doco-CD may be busy")
	const old = "`mcsctl undo` would go back to the backup made at Dec 1, 2026 12:30, of the release 1.21.10-20261001-1200.\nThat is as of the last report, from Dec 22, 2026 16:30.\n"
	for name, tt := range map[string]struct {
		change func(*server)
		kept   bool // whether there is a report from before
		want   string
	}{
		"no protected backup": {func(s *server) { s.Status.Snapshots = s.Status.Snapshots[1:] }, false, "`mcsctl undo` couldn't take it back: there is no protected backup from an earlier release, so there is nothing to go back to.\n"},
		"no report":           {func(s *server) { s.Err = busy }, false, "\nIt isn't known which backup `mcsctl undo` would go back to.\n"},
		"an old report":       {func(s *server) { s.Err = busy }, true, old},
		"a job is running":    {func(s *server) { s.Job = "backup" }, true, old},
	} {
		o := releasing(t, wire.OutcomeDone, "")
		if tt.kept {
			o.status(0)
		}
		tt.change(o.server)
		if _, stdout, _ := o.release("n\n", "26.4.1", "--accept-cut-stop"); !strings.Contains(stdout, tt.want) {
			t.Errorf("%s: got %q, want %q", name, stdout, tt.want)
		}
	}
}

// After an undo of two releases, the newest protected backup is of one that was gone
// back past, and an undo doesn't go forward to it.
func TestReleaseWithoutABackupNamesTheOneThatAnUndoWouldUse(t *testing.T) {
	o := undoing(t, newUndo)
	o.server.pins = o.server.history[0]
	o.server.history = append(o.server.history, o.server.pins)
	want := "`mcsctl undo` would go back to the backup made at Nov 30, 2026 22:30, of the release " + oldest + ".\n"
	if _, stdout, stderr := o.release("n\n", "26.4.1", "--accept-cut-stop"); stderr != "" || !strings.Contains(stdout, want) {
		t.Errorf("got %q, stderr %q, want %q", stdout, stderr, want)
	}
}

func TestReleaseWhenTheInfraReposCheckRefusesShowsWhatItSaid(t *testing.T) {
	o := releasing(t, wire.OutcomeDone, "")
	o.server.repo.HoldErr = errors.New("the infra repo's own check, `make check`, refused the commit: stop_grace_period is too short")
	code, _, stderr := o.release("y\n", "26.4.1")
	if code != 1 || !strings.Contains(stderr, "nothing was committed") || !strings.Contains(stderr, "stop_grace_period is too short") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if o.server.repo.Commits != nil || o.server.jobs.Ran != nil {
		t.Errorf("pushed %q, and ran the jobs %v, want neither", o.messages(), o.server.jobs.Ran)
	}
}

func TestReleaseNeedsTheInfraRepoAndAKnownMinecraft(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*server)
		want   string
	}{
		"no pins can be read": {func(s *server) { s.pinsErr = errors.New("TYPE isn't set") }, "TYPE isn't set\n"},
		"no such Minecraft":   {func(s *server) {}, "there is no Minecraft release 1.99\n"},
	} {
		o := releasing(t, wire.OutcomeDone, "")
		tt.change(o.server)
		version := "26.4.1"
		if name == "no such Minecraft" {
			version = "1.99"
		}
		code, stdout, stderr := o.release("y\n", version)
		if code != 1 || stdout != "" || !strings.HasSuffix(stderr, tt.want) || o.server.repo.Commits != nil {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want %q", name, code, stdout, stderr, tt.want)
		}
	}
}

// withoutSets is releasing, with the packs "shaders" and "light" that have no set
// for the new version, and "plain" that has one.
func withoutSets(t *testing.T) owner {
	t.Helper()
	o := releasing(t, wire.OutcomeDone, "")
	o.keep("shaders", pack.Set{Minecraft: "1.21.11"})
	o.keep("light", pack.Set{Minecraft: "1.21.11"})
	o.keep("plain", pack.Set{Minecraft: "1.21.11"})
	o.keep("plain", pack.Set{Minecraft: "26.4.1"})
	return o
}

// packsWarning is the warning that names those packs.
func packsWarning(names string) string {
	return "packs with no set for Minecraft 26.4.1: " + names + ". Nobody can play with a pack named here after the release until its set is made. To make it first, answer no and follow " + pack.Runbook
}

func TestReleaseWarnsOfEachPackWithoutASet(t *testing.T) {
	o := withoutSets(t)
	_, _, stderr := o.release("n\n", "26.4.1")
	if want := packsWarning("light, shaders"); !strings.Contains(stderr, want) || strings.Contains(stderr, "plain") {
		t.Errorf("stderr %q, want %q", stderr, want)
	}
	if o.server.warnedByAnswer != stderr {
		t.Errorf("stderr held %q when the answer was read, want %q", o.server.warnedByAnswer, stderr)
	}
}

func TestReleaseGoesOnAfterTheWarningOfPacks(t *testing.T) {
	o := withoutSets(t)
	code, stdout, stderr := o.release("y\n", "26.4.1")
	if code != 0 || !strings.Contains(stderr, packsWarning("light, shaders")) {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "release.txt", stdout)
	if want := []string{held, releaseDone}; !slices.Equal(o.messages(), want) {
		t.Errorf("pushed %q, want %q", o.messages(), want)
	}
	if ran := o.server.jobs.Ran; !slices.Equal(ran, []wire.RunKind{wire.RunProtect}) {
		t.Errorf("ran the jobs %v, want one protect", ran)
	}
}

func TestReleaseAnsweredNoAfterTheWarningOfPacksChangesNothing(t *testing.T) {
	o := withoutSets(t)
	code, stdout, stderr := o.release("n\n", "26.4.1")
	if code != 0 || !strings.Contains(stderr, packsWarning("light, shaders")) || !strings.HasSuffix(stdout, "Nothing was changed.\n") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if o.server.repo.Commits != nil || o.server.jobs.Ran != nil {
		t.Errorf("pushed %q, and ran the jobs %v, want neither", o.messages(), o.server.jobs.Ran)
	}
}

// A no would leave a held game down: while the server gives no answer, `mcplay`
// only starts the game as the last launch left it, so nobody can join.
func TestReleaseOfAHeldGameAdvisesNoNoOfTheWarningOfPacks(t *testing.T) {
	o := withoutSets(t)
	o.server.held, o.server.asked = true, aRelease("26.4.1", false)
	code, _, stderr := o.release("y\n", "26.4.1")
	want := "packs with no set for Minecraft 26.4.1: light, shaders. "
	if code != 0 || !strings.Contains(stderr, want) || !strings.Contains(stderr, pack.Runbook) || strings.Contains(stderr, "answer no") {
		t.Errorf("exit %d, stderr %q, want %q and %q, with no advice to answer no", code, stderr, want, pack.Runbook)
	}
	if want := []string{held, releaseDone}; !slices.Equal(o.messages(), want) {
		t.Errorf("pushed %q, want %q", o.messages(), want)
	}
}

func TestReleaseWithNoPackLackingASetWarnsOfNone(t *testing.T) {
	for name, onTheMac := range map[string]func(owner){
		"every pack has a set for 1.21.12": func(o owner) {
			o.keep("shaders", pack.Set{Minecraft: "26.4.1"})
			o.keep("plain", pack.Set{Minecraft: "1.21.11"})
			o.keep("plain", pack.Set{Minecraft: "26.4.1"})
		},
		"mcplay is on the Mac and has no packs": func(o owner) {
			if err := os.MkdirAll(string(o.mcplay), 0o700); err != nil {
				o.t.Fatal(err)
			}
			config := filepath.Join(filepath.Dir(string(o.mcplay)), "config.json")
			if err := os.WriteFile(config, []byte("{}"), 0o600); err != nil {
				o.t.Fatal(err)
			}
		},
		"mcplay was never on the Mac": func(owner) {},
	} {
		t.Run(name, func(t *testing.T) {
			o := releasing(t, wire.OutcomeDone, "")
			onTheMac(o)
			if code, _, stderr := o.release("n\n", "26.4.1"); code != 0 || stderr != "" {
				t.Errorf("exit %d, stderr %q", code, stderr)
			}
		})
	}
}

func TestReleaseDoesNotWarnOfASetPutThereSince(t *testing.T) {
	o := releasing(t, wire.OutcomeDone, "")
	o.keep("shaders", pack.Set{Minecraft: "1.21.11"})
	if _, _, stderr := o.release("n\n", "26.4.1"); !strings.Contains(stderr, packsWarning("shaders")) {
		t.Errorf("stderr %q, want a warning of shaders", stderr)
	}
	// What `mcplay add shaders <file>` does.
	data, err := versioned.Encode(pack.SetFormat, pack.Set{Minecraft: "26.4.1", PickedAgainst: pack.PickedAgainst{FabricLoader: "0.18.0"}})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "shaders.json")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := o.mcplay.Add("shaders", file); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := o.release("n\n", "26.4.1"); code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestReleaseGoesOnWhenThePacksCannotBeRead(t *testing.T) {
	o := releasing(t, wire.OutcomeDone, "")
	// A file where the folder is can't be read as one, whoever runs the test.
	if err := os.MkdirAll(filepath.Dir(string(o.mcplay)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(string(o.mcplay), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := o.release("y\n", "26.4.1")
	want := "it can't be told which packs have no set for Minecraft 26.4.1, which doesn't stop the release: the packs on this Mac can't be read: "
	if code != 0 || !strings.Contains(stderr, want) || !strings.Contains(stdout, "Go ahead?") {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q and the question", code, stdout, stderr, want)
	}
	if want := []string{held, releaseDone}; !slices.Equal(o.messages(), want) {
		t.Errorf("pushed %q, want %q", o.messages(), want)
	}
}

// What a release's commit holds is package infra's to test, on the sample file.
func TestReleaseChangesTheInfraRepoByTheConfig(t *testing.T) {
	runner := &fakeRunner{}
	out := realOutside(runner)
	got, ok := out.infra(config.Config{InfraClone: "/home/sam/infra", ComposeFile: "compose.yaml"}).(infra.Repo)
	if want := (infra.Repo{Runner: runner, Clone: "/home/sam/infra", ComposeFile: "compose.yaml"}); !ok || got != want {
		t.Errorf("the infra repo is %+v, want %+v", got, want)
	}
	if out.catalog == nil || out.stdin == nil || time.Since(out.now()) > time.Hour {
		t.Errorf("realOutside leaves something out: %+v", out)
	}
	if work := releaseWork(release.Release{ID: "new"}, "26.4.1", true); work.Command != "mcsctl release 26.4.1 --accept-cut-stop" || work.For != "new" || work.Pin == nil {
		t.Errorf("the work is %+v", work)
	}
}

// keep puts set among mcplay's packs, as the set of the pack called name.
func (o owner) keep(name string, set pack.Set) {
	o.t.Helper()
	folder := filepath.Join(string(o.mcplay), name)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		o.t.Fatal(err)
	}
	if set.PickedAgainst.FabricLoader == "" {
		set.PickedAgainst.FabricLoader = "0.18.0"
	}
	data, err := versioned.Encode(pack.SetFormat, set)
	if err != nil {
		o.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, set.Minecraft+".json"), data, 0o600); err != nil {
		o.t.Fatal(err)
	}
}
