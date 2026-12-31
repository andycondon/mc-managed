package backup_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/backup/backuptest"
	"github.com/andycondon/mc-managed/internal/wire"
)

var terrainFiles = []string{"DIM-1/data/DistantHorizons.sqlite", "data/DistantHorizons.sqlite"}

// month is a terrain job as night is a backup job, on a world with terrain and a
// store that holds one older terrain backup. Every call that writes to the store is
// checked for the world's lock.
func month(t *testing.T) (backup.Terrain, *backuptest.World, *backuptest.Store) {
	routine, world, store := night()
	world.Terrain = slices.Clone(terrainFiles)
	store.Backups, store.TerrainIDs = []wire.Snapshot{{ID: "01d0"}}, []string{"01d0"}
	routine.Maker.Store = lockedStore{Store: store, t: t, world: world}
	return backup.Terrain{Maker: routine.Maker}, world, store
}

// holds checks which backups the store has, the oldest first.
func holds(t *testing.T, store *backuptest.Store, ids ...string) {
	t.Helper()
	var got []string
	for _, b := range store.Backups {
		got = append(got, b.ID)
	}
	if !slices.Equal(got, ids) {
		t.Errorf("the store holds %q, want %q", got, ids)
	}
}

func TestAGoodTerrainBackupTakesThePlaceOfTheLast(t *testing.T) {
	job, world, store := month(t)
	saved, err := job.Run(t.Context())
	if err != nil || saved != (backup.Saved{ID: backuptest.NewID, New: true}) {
		t.Errorf("got %+v, %v, want a new backup", saved, err)
	}
	// The paths to leave out, which night sets, don't count for this job.
	want := []backup.Backup{{Folder: "/data/world", Version: version, Release: "1.21.11-20261201-1200", Terrain: terrainFiles}}
	if !reflect.DeepEqual(store.Saved, want) {
		t.Errorf("the store was given %+v, want %+v", store.Saved, want)
	}
	holds(t, store, backuptest.NewID)
	if calls := []string{"Prune", "Save", "Check", "Remove", "Prune"}; !slices.Equal(store.Calls, calls) {
		t.Errorf("got the calls %q, want %q", store.Calls, calls)
	}
	if world.Locked {
		t.Error("the world's lock is still taken")
	}
}

func TestAnUnchangedTerrainLeavesOnlyItsBackup(t *testing.T) {
	job, _, store := month(t)
	store.Backups = append(store.Backups, wire.Snapshot{ID: "1f0c"})
	store.TerrainIDs = append(store.TerrainIDs, "1f0c")
	store.Newest = "1f0c"
	saved, err := job.Run(t.Context())
	if err != nil || saved != (backup.Saved{ID: "1f0c"}) || len(store.Saved) != 0 {
		t.Errorf("got %+v, %v and the new backups %+v, want only the earlier backup 1f0c", saved, err, store.Saved)
	}
	holds(t, store, "1f0c")
}

func TestATerrainBackupThatCannotBeMadeChangesNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		given   func(*backuptest.World, *backuptest.Store)
		failure wire.Failure
		says    string
		calls   []string
	}{
		"the game is running": {func(w *backuptest.World, _ *backuptest.Store) { w.Running = true },
			wire.FailureRunning, "the game is still running", nil},
		"the last stop was cut short": {func(w *backuptest.World, _ *backuptest.Store) { w.Stop = wire.StopCut },
			wire.FailureCutShort, "the game's log doesn't show the whole world saved", nil},
		"the world is missing": {func(w *backuptest.World, _ *backuptest.Store) { w.Missing, w.Terrain = true, nil },
			wire.FailureUnknown, "it can't tell which Minecraft saved the world: there is no world", nil},
		"it has no terrain files": {func(w *backuptest.World, _ *backuptest.Store) { w.Terrain = nil },
			wire.FailureNoTerrain, "the world has no terrain files, which are named DistantHorizons.sqlite*, so there is nothing to back up. Distant Horizons makes them: without it, take the backup-terrain service out of the compose file and clear MCS_TERRAIN_STORE_ID", nil},
		"there is too little room": {func(_ *backuptest.World, s *backuptest.Store) { s.Needs = gib + 1 },
			wire.FailureOutOfRoom, "there isn't enough room", []string{"Prune"}},
	} {
		t.Run(name, func(t *testing.T) {
			job, world, store := month(t)
			tt.given(world, store)
			saved, err := job.Run(t.Context())
			var problem *backup.Problem
			if !errors.As(err, &problem) || problem.Failure != tt.failure || !strings.HasPrefix(err.Error(), tt.says) {
				t.Errorf("got %v (%+v), want a refusal, %q, that starts %q", err, problem, tt.failure, tt.says)
			}
			if saved != (backup.Saved{}) || !slices.Equal(store.Calls, tt.calls) {
				t.Errorf("got %+v and the calls %q, want the calls %q", saved, store.Calls, tt.calls)
			}
			holds(t, store, "01d0")
			if world.Locked {
				t.Error("the world's lock is still taken")
			}
		})
	}
}

func TestATerrainBackupInTheWrongStoreChangesNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		given   func(*backuptest.Store)
		failure wire.Failure
		says    string
	}{
		"there is no store": {func(s *backuptest.Store) { s.StoreID = "" },
			wire.FailureNoStore, "the store is missing"},
		"it has another ID": {func(s *backuptest.Store) { s.StoreID = "9e04" },
			wire.FailureWrongStore, "the store isn't the expected one: its ID is 9e04, and MCS_TERRAIN_STORE_ID, which the terrain job's MCS_STORE_ID repeats, is 4f1c. "},
		"it is the store with the world's backups, and its ID is set": {func(s *backuptest.Store) { s.TerrainIDs = nil },
			wire.FailureWrongStore, "the store holds backups of the world, and this job would remove them. It needs the terrain's own store: give it that one, and set its ID as MCS_TERRAIN_STORE_ID"},
	} {
		t.Run(name, func(t *testing.T) {
			job, _, store := month(t)
			tt.given(store)
			saved, err := job.Run(t.Context())
			var problem *backup.Problem
			if !errors.As(err, &problem) || problem.Failure != tt.failure || !strings.HasPrefix(err.Error(), tt.says) {
				t.Errorf("got %v (%+v), want a refusal, %s, that starts %q", err, problem, tt.failure, tt.says)
			}
			if saved != (backup.Saved{}) || len(store.Calls) != 0 {
				t.Errorf("got %+v and the calls %q, want none", saved, store.Calls)
			}
			holds(t, store, "01d0")
		})
	}
}

func TestAFailedTerrainBackupKeepsTheLast(t *testing.T) {
	odd := errors.New("restic: exit 1")
	const saved = "the terrain is saved, in backup " + backuptest.NewID + ", but "
	for name, tt := range map[string]struct {
		given func(*backuptest.Store)
		says  string
		holds []string
	}{
		"the first prune failed": {func(s *backuptest.Store) { s.PruneErr = odd },
			"restic: exit 1", []string{"01d0"}},
		"the save failed": {func(s *backuptest.Store) { s.SaveErr = odd },
			"restic: exit 1", []string{"01d0"}},
		"the check failed": {func(s *backuptest.Store) { s.CheckErr = odd },
			saved + "no earlier backup was removed, since the store couldn't be checked: restic: exit 1", []string{"01d0", backuptest.NewID}},
		"the backups can't be listed": {func(s *backuptest.Store) { s.SnapshotsErr = odd },
			saved + "no earlier backup was removed: restic: exit 1", []string{"01d0", backuptest.NewID}},
		"the removal failed": {func(s *backuptest.Store) { s.RemoveErr = odd },
			saved + "the one before it wasn't removed: restic: exit 1", []string{"01d0", backuptest.NewID}},
	} {
		t.Run(name, func(t *testing.T) {
			job, _, store := month(t)
			tt.given(store)
			got, err := job.Run(t.Context())
			if !errors.Is(err, odd) || err.Error() != tt.says {
				t.Errorf("got %v, want %q", err, tt.says)
			}
			if want := len(tt.holds) > 1; (got.ID != "") != want {
				t.Errorf("got the backup %+v, want one: %t", got, want)
			}
			holds(t, store, tt.holds...)
		})
	}
}

// dated is a Store that lists every backup as made at at.
type dated struct {
	backup.Store
	at time.Time
}

func (s dated) Snapshots(ctx context.Context) ([]wire.Snapshot, error) {
	all, err := s.Store.Snapshots(ctx)
	for i := range all {
		all[i].Time = s.at
	}
	return all, err
}

func TestATerrainBackupSaysWhenItWasMade(t *testing.T) {
	for name, given := range map[string]func(*backuptest.Store){
		"all went well":      func(*backuptest.Store) {},
		"the removal failed": func(s *backuptest.Store) { s.RemoveErr = errors.New("restic: exit 1") },
	} {
		t.Run(name, func(t *testing.T) {
			job, _, store := month(t)
			given(store)
			job.Maker.Store = dated{Store: job.Maker.Store, at: listed}
			if saved, _ := job.Run(t.Context()); saved.MadeAt != listed {
				t.Errorf("got %+v, want it made at %v", saved, listed)
			}
		})
	}
}

// prunesOnce is a Store whose every prune but the first fails.
type prunesOnce struct {
	backup.Store
	fake *backuptest.Store
	err  error
}

func (s prunesOnce) Save(ctx context.Context, b backup.Backup) (backup.Saved, error) {
	s.fake.PruneErr = s.err
	return s.Store.Save(ctx, b)
}

func TestARoomNotFreedIsSaid(t *testing.T) {
	odd := errors.New("restic prune: exit 1")
	for name, tt := range map[string]struct {
		given func(*backuptest.Store)
		says  string
	}{
		"of the last backup": {func(*backuptest.Store) {}, "the room of the one before it wasn't freed"},
		"with none before":   {func(s *backuptest.Store) { s.Backups, s.TerrainIDs = nil, nil }, "the store's unused room wasn't freed"},
	} {
		t.Run(name, func(t *testing.T) {
			job, _, store := month(t)
			tt.given(store)
			job.Maker.Store = prunesOnce{Store: job.Maker.Store, fake: store, err: odd}
			saved, err := job.Run(t.Context())
			want := "the terrain is saved, in backup " + backuptest.NewID + ", but " + tt.says + ": restic prune: exit 1"
			if !errors.Is(err, odd) || err.Error() != want || saved.ID != backuptest.NewID {
				t.Errorf("got %+v, %v, want %q", saved, err, want)
			}
			holds(t, store, backuptest.NewID)
		})
	}
}

func TestADamagedTerrainStoreKeepsTheLast(t *testing.T) {
	odd := errors.New("restic: exit 1")
	for name, tt := range map[string]struct {
		given func(*backuptest.Store)
		holds []string
	}{
		"the first prune failed":          {func(s *backuptest.Store) { s.PruneErr = odd }, []string{"01d0"}},
		"the save failed":                 {func(s *backuptest.Store) { s.SaveErr = odd }, []string{"01d0"}},
		"only the check finds it":         {func(*backuptest.Store) {}, []string{"01d0", backuptest.NewID}},
		"only the save finds it":          {func(s *backuptest.Store) { s.Damaged, s.SaveErr = false, backup.ErrDamaged }, []string{"01d0"}},
		"its backups can't be told apart": {func(s *backuptest.Store) { s.OnlyTerrainErr = backup.ErrDamaged }, []string{"01d0"}},
	} {
		t.Run(name, func(t *testing.T) {
			job, _, store := month(t)
			store.Damaged = true
			tt.given(store)
			saved, err := job.Run(t.Context())
			if !errors.Is(err, backup.ErrDamaged) {
				t.Errorf("got %v, want a failure that says the store is damaged", err)
			}
			if saved.ID != "" && !strings.HasPrefix(err.Error(), "the terrain is saved, in backup "+saved.ID) {
				t.Errorf("got %v, want it to say that the terrain is saved", err)
			}
			holds(t, store, tt.holds...)
		})
	}
}
