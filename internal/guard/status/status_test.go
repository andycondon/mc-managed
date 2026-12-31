package status

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/wire"
)

var (
	noon   = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	limits = Limits{
		Backup: 36 * time.Hour, Copy: 72 * time.Hour,
		Terrain: 35 * 24 * time.Hour, TerrainCopy: 72 * time.Hour,
	}
)

// well is what is read when nothing needs attention.
func well() Facts {
	version := wire.GameVersion{Name: "1.21.11", DataVersion: 4671}
	return Facts{
		At:    noon,
		Game:  wire.GameDown,
		World: wire.World{Version: &version, LastStop: wire.StopClean},
		Snapshots: []wire.Snapshot{ // the newest isn't the last, so that a test sees it is looked for
			{ID: "2e3d", Time: noon.Add(-36 * time.Hour), Version: version},
			{ID: "1f0c", Time: noon.Add(-90 * time.Hour), Version: version, Protected: true},
		},
		LastRun:     map[wire.RunKind]wire.Run{wire.RunBackup: {At: noon.Add(-36 * time.Hour), Outcome: wire.OutcomeDone, Backup: "2e3d"}},
		FreeDisk:    125_000_000_000,
		OffsiteCopy: &wire.Copied{At: noon.Add(-72 * time.Hour), BackupAt: noon.Add(-90 * time.Hour)},
	}
}

func TestTheGamesState(t *testing.T) {
	for name, tt := range map[string]struct {
		held  bool
		ping  error
		want  wire.GameState
		pings int
	}{
		"nothing holds the lock":            {false, nil, wire.GameDown, 0},
		"it is held and the game answers":   {true, nil, wire.GameUp, 1},
		"it is held and the game is silent": {true, errors.New("no answer"), wire.GameSilent, 1},
	} {
		t.Run(name, func(t *testing.T) {
			pings := 0
			got := Game(tt.held, func() error { pings++; return tt.ping })
			if got != tt.want || pings != tt.pings {
				t.Errorf("got %q after %d pings, want %q after %d", got, pings, tt.want, tt.pings)
			}
		})
	}
}

func TestAReportHoldsWhatWasRead(t *testing.T) {
	f := well()
	want := wire.Status{At: noon, Game: wire.GameDown, World: f.World, Snapshots: f.Snapshots, LastRun: f.LastRun, FreeDisk: f.FreeDisk, OffsiteCopy: f.OffsiteCopy}
	if got := Report(f, limits); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// The log of a game that is running has no stop in it yet, which reads as a cut-short one.
func TestARunningGameHasNoLastStop(t *testing.T) {
	for _, game := range []wire.GameState{wire.GameUp, wire.GameSilent} {
		f := well()
		f.Game, f.World.LastStop = game, wire.StopCut
		if got := Report(f, limits).World; got.LastStop != "" || got.Version == nil {
			t.Errorf("%s: got %+v, want the version and no last stop", game, got)
		}
	}
}

func TestWarnings(t *testing.T) {
	ended := func(kind wire.RunKind, outcome wire.Outcome, failure wire.Failure) func(*Facts) {
		return func(f *Facts) { f.LastRun[kind] = wire.Run{At: noon, Outcome: outcome, Failure: failure} }
	}
	for name, tt := range map[string]struct {
		problem func(*Facts)
		want    []wire.Warning
	}{
		"the last backup refused after a cut-short stop": {
			ended(wire.RunBackup, wire.OutcomeRefused, wire.FailureCutShort),
			[]wire.Warning{{ID: wire.WarningBackupFailed, Text: "the last backup failed: the game's last stop was cut short"}}},
		"the last backup met a running game": {
			ended(wire.RunBackup, wire.OutcomeRefused, wire.FailureRunning),
			[]wire.Warning{{ID: wire.WarningBackupFailed, Text: "the last backup failed: the game was still running"}}},
		"the last protect refused": {
			ended(wire.RunProtect, wire.OutcomeRefused, wire.FailureNewer),
			[]wire.Warning{{ID: wire.WarningBackupFailed, Text: "the last protect failed: a newer Minecraft saved the world"}}},
		"the last protect found no world": {
			ended(wire.RunProtect, wire.OutcomeRefused, wire.FailureNoWorld),
			[]wire.Warning{{ID: wire.WarningBackupFailed, Text: "the last protect failed: there is no world"}}},
		"the last undo failed part way": {
			ended(wire.RunUndo, wire.OutcomeFailed, wire.FailureUndoFailed),
			[]wire.Warning{{ID: wire.WarningBackupFailed, Text: "the last undo failed: it couldn't finish, so run it again"}}},
		"a job failed for a reason with no name": {
			ended(wire.RunBackup, wire.OutcomeFailed, wire.FailureOther),
			[]wire.Warning{{ID: wire.WarningBackupFailed, Text: "the last backup failed: its log says why"}}},
		"the last backup saved the world, and what follows it failed": {
			func(f *Facts) {
				f.LastRun[wire.RunBackup] = wire.Run{At: noon, Outcome: wire.OutcomeFailed, Failure: wire.FailureOther, Backup: "2e3d"}
			},
			[]wire.Warning{{ID: wire.WarningBackupFailed, Text: "the last backup saved the world, but cleaning up or checking the store after it failed: its log says why"}}},
		"the last backup saved the world in a store that is damaged": {
			func(f *Facts) {
				f.LastRun[wire.RunBackup] = wire.Run{At: noon, Outcome: wire.OutcomeFailed, Failure: wire.FailureDamaged, Backup: "2e3d"}
			},
			[]wire.Warning{{ID: wire.WarningBackupFailed, Text: "the last backup failed: the backup store is damaged"}}},
		"the last protect made a backup and couldn't protect it": {
			func(f *Facts) {
				f.LastRun[wire.RunProtect] = wire.Run{At: noon, Outcome: wire.OutcomeFailed, Failure: wire.FailureOther, Backup: "2e3d"}
			},
			[]wire.Warning{{ID: wire.WarningBackupFailed, Text: "the last protect failed: its log says why"}}},
		"a failed backup, protect and undo are warned of in that order": {
			func(f *Facts) {
				ended(wire.RunUndo, wire.OutcomeFailed, wire.FailureUndoFailed)(f)
				ended(wire.RunProtect, wire.OutcomeRefused, wire.FailureNewer)(f)
				ended(wire.RunBackup, wire.OutcomeRefused, wire.FailureNoStore)(f)
			},
			[]wire.Warning{
				{ID: wire.WarningBackupFailed, Text: "the last backup failed: the backup store is missing"},
				{ID: wire.WarningBackupFailed, Text: "the last protect failed: a newer Minecraft saved the world"},
				{ID: wire.WarningBackupFailed, Text: "the last undo failed: it couldn't finish, so run it again"}}},
		"the last protect wasn't asked for": {ended(wire.RunProtect, wire.OutcomeRefused, wire.FailureNotAsked), nil},
		"the last protect came too early":   {ended(wire.RunProtect, wire.OutcomeRefused, wire.FailureRunning), nil},
		"the last undo wasn't asked for":    {ended(wire.RunUndo, wire.OutcomeRefused, wire.FailureNotAsked), nil},
		"the last undo came too early":      {ended(wire.RunUndo, wire.OutcomeRefused, wire.FailureRunning), nil},
		"the store is missing": {
			func(f *Facts) { f.Snapshots, f.StoreErr = nil, &backup.Problem{Failure: wire.FailureNoStore} },
			[]wire.Warning{{ID: wire.WarningStoreMissing, Text: "the backup store is missing"}}},
		"the store has another ID": {
			func(f *Facts) { f.Snapshots, f.StoreErr = nil, &backup.Problem{Failure: wire.FailureWrongStore} },
			[]wire.Warning{{ID: wire.WarningStoreMissing, Text: "the backup store isn't the expected one"}}},
		"the store can't be read": {
			func(f *Facts) { f.Snapshots, f.StoreErr = nil, errors.New("restic: permission denied") },
			[]wire.Warning{{ID: wire.WarningStoreMissing, Text: "the backup store can't be read"}}},
		"the store wasn't asked": {
			func(f *Facts) { f.Snapshots, f.StoreErr = nil, ErrStoreNotAsked }, nil},
		"the newest backup is a second too old": {
			func(f *Facts) { f.Snapshots[0].Time = f.Snapshots[0].Time.Add(-time.Second) },
			[]wire.Warning{{ID: wire.WarningBackupOld, Text: "the newest backup is too old"}}},
		"there is no backup": {
			func(f *Facts) { f.Snapshots = nil },
			[]wire.Warning{{ID: wire.WarningBackupOld, Text: "there is no backup"}}},
		"the newest offsite copy is a second too old": {
			func(f *Facts) { f.OffsiteCopy.At = f.OffsiteCopy.At.Add(-time.Second) },
			[]wire.Warning{{ID: wire.WarningCopyOld, Text: "the newest offsite copy is too old"}}},
		"there has never been an offsite copy": {
			func(f *Facts) { f.OffsiteCopy = nil },
			[]wire.Warning{{ID: wire.WarningCopyOld, Text: "there is no offsite copy"}}},
		"several": {
			func(f *Facts) {
				ended(wire.RunUndo, wire.OutcomeRefused, wire.FailureNoStore)(f)
				f.Snapshots, f.StoreErr, f.OffsiteCopy = nil, &backup.Problem{Failure: wire.FailureNoStore}, nil
			},
			[]wire.Warning{
				{ID: wire.WarningBackupFailed, Text: "the last undo failed: the backup store is missing"},
				{ID: wire.WarningStoreMissing, Text: "the backup store is missing"},
				{ID: wire.WarningCopyOld, Text: "there is no offsite copy"}}},
	} {
		t.Run(name, func(t *testing.T) {
			f := well()
			tt.problem(&f)
			if got := Report(f, limits).Warnings; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
