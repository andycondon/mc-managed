package hold_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/wire"
)

// oldestMade is further back than the release that a new undo of nowMade picks.
var (
	oldestMade = madeRelease("1.21.9-20261001-0900", "1.21.9", 4554, "0")
	allMade    = []release.Release{oldestMade, olderMade, nowMade}
)

// backupOf is a protected backup of r, made that many days into December.
func backupOf(r release.Release, day int) wire.Snapshot {
	return wire.Snapshot{Release: r.ID, Time: time.Date(2026, 12, day, 4, 0, 0, 0, time.UTC), Protected: true}
}

func reportWith(backups ...wire.Snapshot) report.Report {
	return report.Report{Guard: &wire.Status{Snapshots: backups}}
}

func undoingTo(id string) hold.Unfinished {
	return hold.Unfinished{Command: hold.Command{Job: wire.RunUndo, To: id}, UndoID: newUndo}
}

func TestAnUnfinishedUndoIsFinished(t *testing.T) {
	edited := nowMade
	edited.Mods = []release.ModPin{{Project: "stairs", Version: "stByHand"}}
	backups := reportWith(backupOf(oldestMade, 1), backupOf(olderMade, 2))
	for name, tt := range map[string]struct {
		named   string
		current release.Release
		last    report.Report
	}{
		"no release named":    {"", nowMade, backups},
		"its release named":   {oldestMade.ID, nowMade, backups},
		"no report":           {"", nowMade, report.Report{}},
		"done already":        {"", oldestMade, backups},
		"mods edited by hand": {"", edited, backups},
	} {
		t.Run(name, func(t *testing.T) {
			plan, err := hold.UndoFacts{
				Named: tt.named, Unfinished: undoingTo(oldestMade.ID), History: allMade,
				Current: tt.current, Report: tt.last, HostName: "the server",
			}.Plan()
			if err != nil {
				t.Fatal(err)
			}
			if want := (release.Undo{To: oldestMade}); !plan.Finishes || !reflect.DeepEqual(plan.Undo, want) {
				t.Errorf("got %+v, finishing %v, want %+v, finishing", plan.Undo, plan.Finishes, want)
			}
			got := plan.Work(time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC))
			if want := hold.UndoWork(newUndo, oldestMade, tt.current, allMade); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestANewUndoIsPlanned(t *testing.T) {
	backup := backupOf(olderMade, 2)
	plan, err := hold.UndoFacts{
		History: allMade, Current: nowMade, Report: reportWith(backupOf(oldestMade, 1), backup), HostName: "the server",
	}.Plan()
	if err != nil {
		t.Fatal(err)
	}
	if want := (release.Undo{To: olderMade, Backup: backup}); plan.Finishes || !reflect.DeepEqual(plan.Undo, want) {
		t.Errorf("got %+v, finishing %v, want %+v, new", plan.Undo, plan.Finishes, want)
	}
	now := time.Date(2026, 12, 23, 23, 5, 0, 0, time.UTC).In(time.FixedZone("", 2*60*60))
	for id, at := range map[string]time.Time{"undo-20261224-010500": now, "undo-20261224-010501": now.Add(time.Second)} {
		if got, want := plan.Work(at), hold.UndoWork(id, olderMade, nowMade, allMade); !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
}

func TestAnUnfinishedUndoThatCannotGoOn(t *testing.T) {
	unread := errors.New("can't read the compose file")
	noPins := "the pins of the release " + oldestMade.ID + " aren't in the infra repo's history, so mcsctl can't go back to it: `git pull` in the repo's clone may bring them" +
		"\nThe game stays held. Once they are in that history, run `mcsctl undo " + oldestMade.ID + "` again to finish it"
	for name, tt := range map[string]struct {
		history []release.Release
		err     error
		want    string
		cause   error
	}{
		"its release isn't in the history of the infra repo's clone": {releases, nil, noPins, nil},
		"the current release can't be read": {allMade, unread,
			"can't read the compose file\nThe game stays held. Once that is put right, run `mcsctl undo " + oldestMade.ID + "` again to finish it", unread},
		"both": {releases, unread, noPins, nil},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := hold.UndoFacts{
				Unfinished: undoingTo(oldestMade.ID), History: tt.history, Current: nowMade, CurrentErr: tt.err, HostName: "the server",
			}.Plan()
			if err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			if tt.cause != nil && !errors.Is(err, tt.cause) {
				t.Errorf("got %v, want it to wrap %v", err, tt.cause)
			}
		})
	}
}

func TestANewUndoThatCannotBePlanned(t *testing.T) {
	unread := errors.New("can't read the compose file")
	noNewReport := "it isn't known which backups there are, so nothing was changed: run it again once the server gives a new report"
	nothingToGoBackTo := "there is no protected backup from an earlier release, so there is nothing to go back to"
	goOn := "\n`mcsctl release <minecraft-version>` changes what runs without going back"
	for name, tt := range map[string]struct {
		named string
		err   error
		last  report.Report
		want  string
		cause error
	}{
		"the host has never given a report": {last: report.Report{}, want: noNewReport},
		"no earlier release has a protected backup": {
			last: reportWith(backupOf(nowMade, 3)),
			want: "nothing was changed: " + nothingToGoBackTo + goOn, cause: release.ErrNoBackup,
		},
		"the named release has no backup, and others have none either": {
			named: olderMade.ID, last: reportWith(),
			want:  "nothing was changed: the release " + olderMade.ID + " has no protected backup, so an undo can't go back to it: " + nothingToGoBackTo + goOn,
			cause: release.ErrNoBackup,
		},
		"the named release has no backup, and another has": {
			named: olderMade.ID, last: reportWith(backupOf(oldestMade, 1)),
			want: "nothing was changed: the release " + olderMade.ID + " has no protected backup, so an undo can't go back to it; these have one: " + oldestMade.ID,
		},
		"the current release can't be read": {err: unread, last: reportWith(backupOf(olderMade, 2)), want: unread.Error(), cause: unread},
		"nor is there a report":             {err: unread, want: unread.Error(), cause: unread},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := hold.UndoFacts{
				Named: tt.named, History: allMade, Current: nowMade, CurrentErr: tt.err, Report: tt.last, HostName: "the server",
			}.Plan()
			if err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			if tt.cause != nil && !errors.Is(err, tt.cause) {
				t.Errorf("got %v, want it to wrap %v", err, tt.cause)
			}
		})
	}
}

func TestAnUndoRunAgainAfterItWasDone(t *testing.T) {
	facts := hold.UndoFacts{
		History: allMade, Current: nowMade, Report: reportWith(backupOf(oldestMade, 1), backupOf(olderMade, 2)), HostName: "the server",
	}
	first, err := facts.Plan()
	if err != nil {
		t.Fatal(err)
	}
	work := first.Work(time.Date(2026, 12, 23, 9, 5, 0, 0, time.UTC))
	facts.Named, facts.Current = work.Ask.To, *work.Pin
	facts.History = append(slices.Clone(allMade), *work.Pin)
	want := "nothing was changed: " + olderMade.ID + " is the current release already, so there is nothing to undo"
	if _, err := facts.Plan(); err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}
