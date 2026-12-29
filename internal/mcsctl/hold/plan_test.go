package hold_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold/holdtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/job/jobtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/wire"
)

// madeRelease is a release with every pin, each of them its own.
func madeRelease(id, minecraft string, dataVersion int, n string) release.Release {
	return release.Release{
		ID:             id,
		Minecraft:      wire.GameVersion{Name: minecraft, DataVersion: dataVersion},
		Image:          release.Image{Tag: "itzg/minecraft-server:2026.12." + n, Digest: "sha256:" + strings.Repeat(n, 64)},
		FabricLoader:   "0.19." + n,
		FabricLauncher: "1.1." + n,
		Mods:           []release.ModPin{{Project: "stairs", Version: "st" + n}},
	}
}

var (
	olderMade = madeRelease("1.21.10-20261101-0900", "1.21.10", 4556, "1")
	nowMade   = madeRelease("1.21.11-20261201-0900", "1.21.11", 4671, "2")
	newMade   = madeRelease("26.4.1-20261223-0905", "26.4.1", 5012, "3")
	releases  = []release.Release{olderMade, nowMade}
)

const newUndo = "undo-20261223-090500"

var releaseCmd = hold.Command{Job: wire.RunProtect, To: "26.4.1"}

// lastWith is a last report with that version of a world, or with none.
func lastWith(world *wire.GameVersion) report.Report {
	return report.Report{Guard: &wire.Status{World: wire.World{Version: world}}}
}

var seen = lastWith(&wire.GameVersion{Name: "1.21.11"})

func TestWhatTheJobIsAskedAndWhatIsPinned(t *testing.T) {
	accepting := releaseCmd
	accepting.AcceptCutStop = true
	for name, tt := range map[string]struct {
		work    hold.Work
		ask     hold.Ask
		command string
		pins    release.Release
	}{
		"a release": {
			hold.ReleaseWork(releaseCmd, newMade, nowMade, releases, seen),
			hold.Ask{Job: wire.RunProtect, For: newMade.ID, Minecraft: newMade.Minecraft},
			"mcsctl release 26.4.1", newMade,
		},
		"a release that accepts a cut stop": {
			hold.ReleaseWork(accepting, newMade, nowMade, releases, seen),
			hold.Ask{Job: wire.RunProtect, For: newMade.ID, Minecraft: newMade.Minecraft, AcceptCutStop: true},
			"mcsctl release 26.4.1 --accept-cut-stop", newMade,
		},
		"an undo": {
			hold.UndoWork(newUndo, olderMade, nowMade, releases),
			hold.Ask{Job: wire.RunUndo, For: newUndo, To: olderMade.ID},
			"mcsctl undo " + olderMade.ID, olderMade,
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &holdtest.Repo{Current: nowMade, Free: true}
				if _, _, err := do(t.Context(), &game{up: -1}, r, tt.work, done(tt.ask.Job, tt.ask.For)); err != nil {
					t.Errorf("got %v, want it done", err)
				}
				if r.Asked != tt.ask {
					t.Errorf("asked %+v, want %+v", r.Asked, tt.ask)
				}
				want := []holdtest.Commit{
					{Message: tt.command + ": hold the game for " + tt.ask.For, Held: true, Pins: nowMade},
					{Message: tt.command + ": done, with the hold lifted", Pins: tt.pins},
				}
				if !reflect.DeepEqual(r.Commits, want) {
					t.Errorf("pushed %+v, want %+v", r.Commits, want)
				}
			})
		})
	}
}

func TestAnUndoNamesItsRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &holdtest.Repo{Current: nowMade, Free: true}
		work := hold.UndoWork(newUndo, olderMade, nowMade, releases)
		_, _, err := do(t.Context(), &game{up: -1}, r, work, failed(wire.RunUndo, newUndo, wire.FailureUndoFailed))
		if want := "Run `mcsctl undo " + olderMade.ID + "` again"; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	})
}

func TestModsEditedByHandComeBackAsTheyWereMade(t *testing.T) {
	edited := nowMade
	edited.Mods = []release.ModPin{{Project: "stairs", Version: "stByHand"}}
	releaseRefused := refused(wire.RunProtect, newMade.ID, wire.FailureNewer)
	undoRefused := refused(wire.RunUndo, newUndo, wire.FailureOutOfRoom)
	for name, tt := range map[string]struct {
		work    hold.Work
		pinned  release.Release // what the repo pins before
		refusal jobtest.Host
		pins    release.Release // what it pins after
		said    bool            // whether the edit is said to be taken back
	}{
		"a release":            {hold.ReleaseWork(releaseCmd, newMade, edited, releases, seen), edited, releaseRefused, nowMade, true},
		"an undo":              {hold.UndoWork(newUndo, olderMade, edited, releases), edited, undoRefused, nowMade, true},
		"a release, no edit":   {hold.ReleaseWork(releaseCmd, newMade, nowMade, releases, seen), nowMade, releaseRefused, nowMade, false},
		"an undo with no edit": {hold.UndoWork(newUndo, olderMade, nowMade, releases), nowMade, undoRefused, nowMade, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &holdtest.Repo{Current: tt.pinned, Free: true}
				_, _, err := do(t.Context(), &game{up: -1}, r, tt.work, tt.refusal)
				if err == nil || strings.Contains(err.Error(), "Your edit of the mods was taken back") != tt.said {
					t.Errorf("got %v, want it to say that the edit was taken back: %v", err, tt.said)
				}
				if len(r.Commits) != 2 || !reflect.DeepEqual(r.Commits[1].Pins, tt.pins) {
					t.Errorf("pushed %+v, want the last to pin %+v", r.Commits, tt.pins)
				}
			})
		})
	}
}

func TestTheFirstReleaseNeedsNoWorld(t *testing.T) {
	unmade := nowMade // what the infra repo pins before the first release, which has no ID
	unmade.ID = ""
	noStore := noWorld(refused(wire.RunProtect, newMade.ID, wire.FailureNoStore))
	for name, tt := range map[string]struct {
		current release.Release
		ends    jobtest.Host
		held    bool
		pins    release.Release // what the last commit pins
	}{
		"it is done":                        {unmade, noWorld(done(wire.RunProtect, newMade.ID)), false, newMade},
		"its job refuses":                   {unmade, noStore, false, unmade},
		"a later release's job refuses too": {nowMade, noStore, true, nowMade},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &holdtest.Repo{Current: tt.current, Free: true}
				work := hold.ReleaseWork(releaseCmd, newMade, tt.current, nil, lastWith(nil))
				_, _, err := do(t.Context(), &game{up: -1}, r, work, tt.ends)
				if held := errors.As(err, new(hold.StillHeldError)); held != tt.held {
					t.Errorf("got %v, held %v, want %v", err, held, tt.held)
				}
				if last := r.Commits[len(r.Commits)-1]; last.Held != tt.held || !reflect.DeepEqual(last.Pins, tt.pins) {
					t.Errorf("pushed %+v, want the last to pin %+v", r.Commits, tt.pins)
				}
			})
		})
	}
}

func TestALastReportWithNoWorldKeepsTheGameHeld(t *testing.T) {
	unmade := nowMade
	unmade.ID = ""
	for name, tt := range map[string]struct {
		current release.Release
		last    report.Report
		held    bool
	}{
		"no world":            {nowMade, lastWith(nil), true},
		"a world":             {nowMade, seen, false},
		"no report":           {nowMade, report.Report{}, false},
		"the first, no world": {unmade, lastWith(nil), false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &holdtest.Repo{Current: tt.current, Free: true}
				work := hold.ReleaseWork(releaseCmd, newMade, tt.current, releases, tt.last)
				_, _, err := do(t.Context(), &game{up: -1}, r, work, jobtest.Host{Err: errors.New("no such job")})
				if err == nil || strings.Contains(err.Error(), "Put the world back, or look at it, before the game starts on it") != tt.held {
					t.Errorf("got %v, want it to say to see to the world: %v", err, tt.held)
				}
				if last := r.Commits[len(r.Commits)-1]; last.Held != tt.held || !reflect.DeepEqual(last.Pins, tt.current) {
					t.Errorf("pushed %+v, held at the end: want %v, with the current release", r.Commits, tt.held)
				}
			})
		})
	}
}
