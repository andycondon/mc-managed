package backup_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/backup/backuptest"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/wire"
)

const gib = 1 << 30

var version = wire.GameVersion{Name: "1.21.11", DataVersion: 4671}

// night is a backup job on a stopped, well-saved world, with the expected store and
// room for a backup.
func night() (backup.Routine, *backuptest.World, *backuptest.Store) {
	world := &backuptest.World{Stop: wire.StopClean, SavedBy: version}
	store := &backuptest.Store{StoreID: "4f1c", Needs: gib}
	return backup.Routine{
		Maker: backup.Maker{
			World: world, Store: store, FreeDisk: func() (int64, error) { return 21 * gib, nil },
			StoreID: "4f1c", Folder: "/data/world", Skip: []string{"/data/world/maps"}, Release: "1.21.11-20261201-1200", MinFreeDisk: 20 * gib,
		},
		Retention: settings.Retention{Daily: 7, Weekly: 4, Monthly: 6, KeepReleases: 3, ProtectFor: 30 * 24 * time.Hour},
		Today:     time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC),
	}, world, store
}

func TestTheFakesKeepTheContracts(t *testing.T) {
	backuptest.TestWorld(t, func(_ *testing.T, is backuptest.World) backup.World { return &is })
	backuptest.TestStore(t, func(_ *testing.T, is backuptest.Store) (backup.Store, string, backup.Backup) {
		return &is, is.StoreID, backup.Backup{}
	})
}

// lockedStore is a Store that a job may use only while the world's lock is taken,
// or the game could start in the middle of it.
type lockedStore struct {
	*backuptest.Store
	t     *testing.T
	world *backuptest.World
}

func (s lockedStore) Growth(ctx context.Context, b backup.Backup) (int64, error) {
	s.wantLocked("Growth")
	return s.Store.Growth(ctx, b)
}

func (s lockedStore) Save(ctx context.Context, b backup.Backup) (backup.Saved, error) {
	s.wantLocked("Save")
	return s.Store.Save(ctx, b)
}

func (s lockedStore) Protect(ctx context.Context, b wire.Snapshot) (string, error) {
	s.wantLocked("Protect")
	return s.Store.Protect(ctx, b)
}

func (s lockedStore) Unprotect(ctx context.Context, backups ...wire.Snapshot) error {
	s.wantLocked("Unprotect")
	return s.Store.Unprotect(ctx, backups...)
}

func (s lockedStore) Restore(ctx context.Context, id, folder string) error {
	s.wantLocked("Restore")
	return s.Store.Restore(ctx, id, folder)
}

func (s lockedStore) Remove(ctx context.Context, backups ...wire.Snapshot) error {
	s.wantLocked("Remove")
	return s.Store.Remove(ctx, backups...)
}

func (s lockedStore) Prune(ctx context.Context) error {
	s.wantLocked("Prune")
	return s.Store.Prune(ctx)
}

func (s lockedStore) wantLocked(call string) {
	if !s.world.Locked {
		s.t.Errorf("%s was called without the world's lock", call)
	}
}

func TestAGoodNightBacksUpTrimsAndChecks(t *testing.T) {
	routine, world, store := night()
	routine.Maker.Store = lockedStore{Store: store, t: t, world: world}
	saved, err := routine.Run(t.Context())
	if err != nil || saved != (backup.Saved{ID: backuptest.NewID, New: true}) {
		t.Errorf("got %+v, %v, want a new backup", saved, err)
	}
	want := []backup.Backup{{Folder: "/data/world", Skip: []string{"/data/world/maps"}, Version: version, Release: "1.21.11-20261201-1200"}}
	if !reflect.DeepEqual(store.Saved, want) {
		t.Errorf("the store was given %+v, want %+v", store.Saved, want)
	}
	if !reflect.DeepEqual(store.Trims, []settings.Retention{routine.Retention}) || store.Checked != 1 {
		t.Errorf("trimmed to %+v and checked %d times, want one of each", store.Trims, store.Checked)
	}
	if world.Locked {
		t.Error("the world's lock is still taken")
	}
}

func TestAnUnchangedWorldAddsNoBackup(t *testing.T) {
	routine, _, store := night()
	store.Newest = "1f0c"
	saved, err := routine.Run(t.Context())
	if err != nil || saved != (backup.Saved{ID: "1f0c"}) || len(store.Saved) != 0 {
		t.Errorf("got %+v, %v and the new backups %+v, want only the earlier backup 1f0c", saved, err, store.Saved)
	}
	if len(store.Trims) != 1 || store.Checked != 1 {
		t.Errorf("trimmed %d times and checked %d, want one of each", len(store.Trims), store.Checked)
	}
}

func TestARefusalSaysWhyAndChangesNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		given   func(*backup.Routine, *backuptest.World, *backuptest.Store)
		failure wire.Failure
		says    string
	}{
		"the store is missing": {func(_ *backup.Routine, _ *backuptest.World, s *backuptest.Store) { s.StoreID = "" },
			wire.FailureNoStore, "the store is missing"},
		"the store has another ID": {func(_ *backup.Routine, _ *backuptest.World, s *backuptest.Store) { s.StoreID = "9e04" },
			wire.FailureWrongStore, "the store isn't the expected one: its ID is 9e04, and MCS_STORE_ID is 4f1c"},
		"the game is running": {func(_ *backup.Routine, w *backuptest.World, _ *backuptest.Store) { w.Running = true },
			wire.FailureRunning, "the game is still running"},
		"the last stop was cut short": {func(_ *backup.Routine, w *backuptest.World, _ *backuptest.Store) { w.Stop = wire.StopCut },
			wire.FailureCutShort, "the game's log doesn't show the whole world saved"},
		"the game never ran": {func(_ *backup.Routine, w *backuptest.World, _ *backuptest.Store) { w.Stop = "" },
			wire.FailureCutShort, "the game's log doesn't show the whole world saved"},
		"the world's version can't be read": {func(_ *backup.Routine, w *backuptest.World, _ *backuptest.Store) { w.SavedBy = wire.GameVersion{} },
			wire.FailureUnknown, "it can't tell which Minecraft saved the world: its level.dat is damaged"},
		"one byte too little room": {func(_ *backup.Routine, _ *backuptest.World, s *backuptest.Store) { s.Needs = gib + 1 },
			wire.FailureOutOfRoom, "there isn't enough room: the disk has 21.0G free, the backup needs 1.0G, and MCS_MIN_FREE_DISK keeps 20.0G"},
	} {
		t.Run(name, func(t *testing.T) {
			routine, world, store := night()
			tt.given(&routine, world, store)
			saved, err := routine.Run(t.Context())
			var problem *backup.Problem
			if !errors.As(err, &problem) || problem.Failure != tt.failure || !strings.HasPrefix(err.Error(), tt.says) {
				t.Errorf("got %v (%+v), want a refusal, %s, that starts %q", err, problem, tt.failure, tt.says)
			}
			if saved != (backup.Saved{}) || len(store.Saved)+len(store.Trims)+store.Checked != 0 {
				t.Errorf("it went on: got %+v, and the store %+v", saved, store)
			}
			if world.Locked {
				t.Error("the world's lock is still taken")
			}
		})
	}
}

func TestADamagedStoreIsAFailureWhateverFailedFirst(t *testing.T) {
	odd := errors.New("restic backup: exit 1")
	for name, given := range map[string]func(*backuptest.Store){
		"only the check finds it":  func(s *backuptest.Store) { s.Damaged = true },
		"the backup failed":        func(s *backuptest.Store) { s.Damaged, s.SaveErr = true, odd },
		"the trim failed":          func(s *backuptest.Store) { s.Damaged, s.TrimErr = true, odd },
		"its ID can't be read":     func(s *backuptest.Store) { s.IDErr = backup.ErrDamaged },
		"only the backup finds it": func(s *backuptest.Store) { s.SaveErr = backup.ErrDamaged },
	} {
		t.Run(name, func(t *testing.T) {
			routine, _, store := night()
			given(store)
			saved, err := routine.Run(t.Context())
			if !errors.Is(err, backup.ErrDamaged) {
				t.Errorf("got %v, want a failure that says the store is damaged", err)
			}
			if run := backup.Ended(time.Time{}, saved, err); run.Outcome != wire.OutcomeFailed || run.Failure != wire.FailureDamaged {
				t.Errorf("recorded as %+v, want failed, damaged", run)
			}
		})
	}
}

func TestAFailureAfterTheWorldIsSavedSaysThatItIs(t *testing.T) {
	inUse := errors.New("restic: the store was still in use")
	for name, tt := range map[string]struct {
		given func(*backuptest.Store)
		says  string
	}{
		"the trim failed": {
			func(s *backuptest.Store) { s.TrimErr = inUse },
			"the world is saved, in backup " + backuptest.NewID + ", but the old backups weren't all cleaned up this time: restic: the store was still in use"},
		"the trim failed, and the check too": {
			func(s *backuptest.Store) { s.TrimErr, s.CheckErr = inUse, errors.New("restic check: exit 1") },
			"the world is saved, in backup " + backuptest.NewID + ", but the old backups weren't all cleaned up this time: restic: the store was still in use"},
		"only the check failed": {
			func(s *backuptest.Store) { s.CheckErr = inUse },
			"the world is saved, in backup " + backuptest.NewID + ", but the store couldn't be checked: restic: the store was still in use"},
	} {
		t.Run(name, func(t *testing.T) {
			routine, _, store := night()
			tt.given(store)
			saved, err := routine.Run(t.Context())
			if !errors.Is(err, inUse) || err.Error() != tt.says || saved.ID != backuptest.NewID {
				t.Errorf("got %+v, %v, want the backup, and %q", saved, err, tt.says)
			}
		})
	}
}

func TestATrimWaitsUntilProtectionsAreEnded(t *testing.T) {
	for name, given := range map[string]func(*backuptest.Store, error){
		"the backups can't be listed": func(s *backuptest.Store, err error) { s.SnapshotsErr = err },
		"a protection can't be ended": func(s *backuptest.Store, err error) { s.UnprotectErr = err },
	} {
		t.Run(name, func(t *testing.T) {
			routine, _, store := night()
			failure := errors.New("restic: exit 1")
			given(store, failure)
			saved, err := routine.Run(t.Context())
			if !errors.Is(err, failure) || saved.ID != backuptest.NewID {
				t.Errorf("got %+v, %v, want the backup, and why the trim waited", saved, err)
			}
			if len(store.Trims) != 0 || store.Checked != 1 {
				t.Errorf("trimmed %d times and checked %d, want no trim and one check", len(store.Trims), store.Checked)
			}
		})
	}
}

func TestEndedIsTheRecordOfARun(t *testing.T) {
	at := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	refused := &backup.Problem{Failure: wire.FailureCutShort, Err: errors.New("cut short")}
	for name, tt := range map[string]struct {
		saved backup.Saved
		err   error
		want  wire.Run
	}{
		"it is done": {backup.Saved{ID: "1f0c"}, nil, wire.Run{At: at, Outcome: wire.OutcomeDone, Backup: "1f0c"}},
		"it refused": {backup.Saved{}, refused, wire.Run{At: at, Outcome: wire.OutcomeRefused, Failure: wire.FailureCutShort}},
		"it found damage": {backup.Saved{ID: "1f0c"}, fmt.Errorf("%w: exit 1", backup.ErrDamaged),
			wire.Run{At: at, Outcome: wire.OutcomeFailed, Failure: wire.FailureDamaged, Backup: "1f0c"}},
		"it failed": {backup.Saved{ID: "1f0c"}, errors.New("exit 1"), wire.Run{At: at, Outcome: wire.OutcomeFailed, Failure: wire.FailureOther, Backup: "1f0c"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := backup.Ended(at, tt.saved, tt.err); got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
