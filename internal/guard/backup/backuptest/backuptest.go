// Package backuptest has what tests need in place of a real world and a real backup
// store: a fake of each, and the contracts that a fake and the real one both keep.
package backuptest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/wire"
)

// World is a fake backup.World.
type World struct {
	Running bool             // the game holds its lock
	Stop    wire.StopKind    // how the last stop ended
	SavedBy wire.GameVersion // the zero GameVersion for a world whose version can't be read
	Missing bool             // there is no world
	Locked  bool             // the lock is taken now, and not by the game
	Terrain []string         // its terrain files, as paths inside its folder, in order
}

// Lock is backup.World's.
func (w *World) Lock() (func(), error) {
	if w.Running {
		return nil, backup.ErrRunning
	}
	w.Locked = true
	return func() { w.Locked = false }, nil
}

// LastStop is backup.World's.
func (w *World) LastStop() (wire.StopKind, error) { return w.Stop, nil }

// Version is backup.World's.
func (w *World) Version() (wire.GameVersion, error) {
	if w.Missing {
		return wire.GameVersion{}, backup.ErrNoWorld
	}
	if w.SavedBy == (wire.GameVersion{}) {
		return wire.GameVersion{}, errors.New("its level.dat is damaged")
	}
	return w.SavedBy, nil
}

// TerrainFiles is backup.World's.
func (w *World) TerrainFiles() ([]string, error) { return slices.Clone(w.Terrain), nil }

// TestWorld checks that a backup.World keeps its contract. in returns the World to
// check, in the state of the fake.
func TestWorld(t *testing.T, in func(t *testing.T, is World) backup.World) {
	version := wire.GameVersion{Name: "1.21.11", DataVersion: 4671}
	t.Run("the game is stopped", func(t *testing.T) {
		world := in(t, World{Stop: wire.StopClean, SavedBy: version})
		for range 2 { // the second time shows that unlock lets the lock go
			unlock, err := world.Lock()
			if err != nil {
				t.Fatalf("taking the lock: %v", err)
			}
			unlock()
		}
		if got, err := world.Version(); err != nil || got != version {
			t.Errorf("got the version %+v, %v, want %+v", got, err, version)
		}
	})
	t.Run("the game is running", func(t *testing.T) {
		if _, err := in(t, World{Running: true, Stop: wire.StopClean, SavedBy: version}).Lock(); !errors.Is(err, backup.ErrRunning) {
			t.Errorf("got %v, want ErrRunning", err)
		}
	})
	for _, stop := range []wire.StopKind{wire.StopClean, wire.StopCut, ""} {
		t.Run("the last stop was "+string(stop), func(t *testing.T) {
			if got, err := in(t, World{Stop: stop, SavedBy: version}).LastStop(); err != nil || got != stop {
				t.Errorf("got %q, %v, want %q", got, err, stop)
			}
		})
	}
	t.Run("the version can't be read", func(t *testing.T) {
		if got, err := in(t, World{Stop: wire.StopClean}).Version(); err == nil || errors.Is(err, backup.ErrNoWorld) {
			t.Errorf("got %+v, %v, want an error that isn't ErrNoWorld", got, err)
		}
	})
	t.Run("it has terrain files", func(t *testing.T) {
		files := []string{
			filepath.Join("DIM-1", "data", "DistantHorizons.sqlite"),
			filepath.Join("data", "DistantHorizons.sqlite"),
			filepath.Join("data", "DistantHorizons.sqlite-shm"),
			filepath.Join("data", "DistantHorizons.sqlite-wal"),
		}
		if got, err := in(t, World{Stop: wire.StopClean, SavedBy: version, Terrain: files}).TerrainFiles(); err != nil || !slices.Equal(got, files) {
			t.Errorf("got %q, %v, want %q", got, err, files)
		}
	})
	t.Run("it has no terrain files", func(t *testing.T) {
		if got, err := in(t, World{Stop: wire.StopClean, SavedBy: version}).TerrainFiles(); err != nil || len(got) != 0 {
			t.Errorf("got %q, %v, want none", got, err)
		}
	})
	t.Run("there is no world", func(t *testing.T) {
		if got, err := in(t, World{Stop: wire.StopClean, Missing: true}).Version(); !errors.Is(err, backup.ErrNoWorld) {
			t.Errorf("got %+v, %v, want ErrNoWorld", got, err)
		}
	})
}

// Store is a fake backup.Store, of a world and terrain that stay as they are.
type Store struct {
	StoreID  string // "" when the store is missing
	Newest   string // the ID of a backup that holds the world, or its terrain, as it is now, or ""
	Needs    int64  // what a backup would add to it
	Damaged  bool   // Check finds damage
	CheckErr error  // why Check can't look, when it finds no damage
	IDErr    error  // what ID fails with, or nil
	SaveErr  error  // what Save fails with, or nil
	TrimErr  error  // what Trim fails with, or nil

	ProtectErr   error           // what Protect fails with, or nil
	SnapshotsErr error           // what Snapshots fails with, or nil
	UnprotectErr error           // what Unprotect fails with, or nil
	Backups      []wire.Snapshot // every backup in it, the oldest first

	Holds      int64 // what Size returns
	SizeErr    error // what Size fails with, or nil
	RestoreErr error // what Restore fails with once it has written, or nil

	TerrainIDs     []string // the IDs of the Backups marked as terrain; the others are of the world
	OnlyTerrainErr error    // what OnlyTerrain fails with, or nil
	RemoveErr      error    // what Remove fails with, or nil
	PruneErr       error    // what Prune fails with, or nil

	Removed []wire.Snapshot // the backups that Remove took out
	Calls   []string        // "Prune", "Save", "Check" and "Remove", as they were called

	Saved   []backup.Backup      // the new backups it was given
	Trims   []settings.Retention // what each trim was to keep
	Checked int                  // how often it was checked
}

// NewID is the ID of the first backup that a Store makes.
const NewID = "5ab1e0ff"

// ID is backup.Store's.
func (s *Store) ID(context.Context) (string, error) {
	if s.StoreID == "" {
		return "", backup.ErrNoStore
	}
	return s.StoreID, s.IDErr
}

// Growth is backup.Store's.
func (s *Store) Growth(context.Context, backup.Backup) (int64, error) { return s.Needs, nil }

// Save is backup.Store's.
func (s *Store) Save(_ context.Context, b backup.Backup) (backup.Saved, error) {
	s.Calls = append(s.Calls, "Save")
	if s.SaveErr != nil {
		return backup.Saved{}, s.SaveErr
	}
	terrain := len(b.Terrain) > 0
	if s.Newest != "" && slices.Contains(s.TerrainIDs, s.Newest) == terrain {
		return backup.Saved{ID: s.Newest}, nil
	}
	id := NewID
	for slices.ContainsFunc(s.Backups, func(kept wire.Snapshot) bool { return kept.ID == id }) {
		id += "0"
	}
	s.Newest, s.Saved = id, append(s.Saved, b)
	s.Backups = append(s.Backups, wire.Snapshot{ID: id, Version: b.Version, Release: b.Release})
	if terrain {
		s.TerrainIDs = append(s.TerrainIDs, id)
	}
	return backup.Saved{ID: id, New: true}, nil
}

// Snapshots is backup.Store's.
func (s *Store) Snapshots(context.Context) ([]wire.Snapshot, error) {
	if s.SnapshotsErr != nil {
		return nil, s.SnapshotsErr
	}
	return slices.Clone(s.Backups), nil
}

// OnlyTerrain is backup.Store's.
func (s *Store) OnlyTerrain(context.Context) (bool, error) {
	if s.StoreID == "" {
		return false, backup.ErrNoStore
	}
	if s.OnlyTerrainErr != nil {
		return false, s.OnlyTerrainErr
	}
	other := func(b wire.Snapshot) bool { return !slices.Contains(s.TerrainIDs, b.ID) }
	return !slices.ContainsFunc(s.Backups, other), nil
}

// Remove is backup.Store's.
func (s *Store) Remove(_ context.Context, backups ...wire.Snapshot) error {
	if len(backups) == 0 {
		return nil
	}
	s.Calls = append(s.Calls, "Remove")
	if s.RemoveErr != nil {
		return s.RemoveErr
	}
	for _, b := range backups {
		i := slices.IndexFunc(s.Backups, func(kept wire.Snapshot) bool { return kept.ID == b.ID })
		if i < 0 {
			return fmt.Errorf("there is no backup %s", b.ID)
		}
		s.Removed = append(s.Removed, s.Backups[i])
		s.Backups = slices.Delete(s.Backups, i, i+1)
		s.TerrainIDs = slices.DeleteFunc(s.TerrainIDs, func(id string) bool { return id == b.ID })
		if s.Newest == b.ID {
			s.Newest = ""
		}
	}
	return nil
}

// Prune is backup.Store's.
func (s *Store) Prune(context.Context) error {
	s.Calls = append(s.Calls, "Prune")
	return s.PruneErr
}

// Protect is backup.Store's.
func (s *Store) Protect(_ context.Context, b wire.Snapshot) (string, error) {
	if s.ProtectErr != nil {
		return "", s.ProtectErr
	}
	return s.retag(b.ID, func(kept *wire.Snapshot) {
		kept.Version, kept.Release, kept.Protected, kept.ProtectedOn = b.Version, b.Release, true, b.ProtectedOn
	})
}

// Unprotect is backup.Store's.
func (s *Store) Unprotect(_ context.Context, backups ...wire.Snapshot) error {
	if s.UnprotectErr != nil {
		return s.UnprotectErr
	}
	for _, b := range backups {
		if _, err := s.retag(b.ID, func(kept *wire.Snapshot) { kept.Protected, kept.ProtectedOn = false, time.Time{} }); err != nil {
			return err
		}
	}
	return nil
}

// Size is backup.Store's.
func (s *Store) Size(context.Context, string) (int64, error) { return s.Holds, s.SizeErr }

// Restore is backup.Store's. The folder it makes has a level.dat that holds the
// backup's ID, also when it then fails with RestoreErr, so a failure leaves a part.
func (s *Store) Restore(_ context.Context, id, folder string) error {
	if !slices.ContainsFunc(s.Backups, func(b wire.Snapshot) bool { return b.ID == id }) {
		return fmt.Errorf("there is no backup %s", id)
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(folder, "level.dat"), []byte(id), 0o600); err != nil {
		return err
	}
	return s.RestoreErr
}

// retag changes the backup with this ID, which gives it a new one, as in restic.
func (s *Store) retag(id string, change func(*wire.Snapshot)) (string, error) {
	i := slices.IndexFunc(s.Backups, func(b wire.Snapshot) bool { return b.ID == id })
	if i < 0 {
		return "", fmt.Errorf("there is no backup %s", id)
	}
	change(&s.Backups[i])
	s.Backups[i].ID += "+"
	if t := slices.Index(s.TerrainIDs, id); t >= 0 {
		s.TerrainIDs[t] = s.Backups[i].ID
	}
	if s.Newest == id {
		s.Newest = s.Backups[i].ID
	}
	return s.Backups[i].ID, nil
}

// Trim is backup.Store's.
func (s *Store) Trim(_ context.Context, keep settings.Retention) error {
	s.Trims = append(s.Trims, keep)
	return s.TrimErr
}

// Check is backup.Store's.
func (s *Store) Check(context.Context) error {
	s.Checked++
	s.Calls = append(s.Calls, "Check")
	if s.Damaged {
		return backup.ErrDamaged
	}
	return s.CheckErr
}

// TestStore checks that a backup.Store keeps its contract. in returns the Store to
// check, missing or damaged as the fake is, with its ID, and a backup to make in it. The
// backup's folder, when it has one, holds a terrain file named DistantHorizons.sqlite.
func TestStore(t *testing.T, in func(t *testing.T, is Store) (store backup.Store, id string, b backup.Backup)) {
	t.Run("it is missing", func(t *testing.T) {
		store, _, _ := in(t, Store{})
		for range 2 { // the second time shows that the first made no store
			if id, err := store.ID(t.Context()); !errors.Is(err, backup.ErrNoStore) {
				t.Errorf("got the ID %q, %v, want ErrNoStore", id, err)
			}
		}
		if only, err := store.OnlyTerrain(t.Context()); !errors.Is(err, backup.ErrNoStore) {
			t.Errorf("got only terrain %t, %v, want ErrNoStore", only, err)
		}
	})
	t.Run("it is well", func(t *testing.T) {
		store, id, b := in(t, Store{StoreID: "4f1c", Needs: 1, Holds: 1})
		if got, err := store.ID(t.Context()); err != nil || got != id {
			t.Errorf("got the ID %q, %v, want %q", got, err, id)
		}
		if growth, err := store.Growth(t.Context(), b); err != nil || growth <= 0 {
			t.Errorf("a first backup would add %d, %v", growth, err)
		}
		first, err := store.Save(t.Context(), b)
		if err != nil || !first.New || first.ID == "" {
			t.Fatalf("the first backup: got %+v, %v, want a new one", first, err)
		}
		if again, err := store.Save(t.Context(), b); err != nil || again.New || again.ID != first.ID {
			t.Errorf("the world hasn't changed: got %+v, %v, want the backup %s", again, err, first.ID)
		}
		if err := store.Trim(t.Context(), settings.Retention{Daily: 1}); err != nil {
			t.Errorf("trimming it: %v", err)
		}
		if err := store.Check(t.Context()); err != nil {
			t.Errorf("checking it: %v", err)
		}
		// only returns the one backup that the store has.
		only := func() wire.Snapshot {
			all, err := store.Snapshots(t.Context())
			if err != nil || len(all) != 1 {
				t.Fatalf("got the backups %+v, %v, want one", all, err)
			}
			return all[0]
		}
		day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
		protected, err := store.Protect(t.Context(), wire.Snapshot{ID: first.ID, Version: b.Version, Release: b.Release, ProtectedOn: day})
		if err != nil || protected == "" {
			t.Fatalf("protecting it: got the ID %q, %v", protected, err)
		}
		if got := only(); got.ID != protected || !got.Protected || got.Version != b.Version || got.Release != b.Release || !got.ProtectedOn.Equal(day) {
			t.Errorf("protected: got %+v, want %s, protected on %s, of %+v and release %q", got, protected, day, b.Version, b.Release)
		}
		if again, err := store.Save(t.Context(), b); err != nil || again.New || again.ID != protected {
			t.Errorf("the world hasn't changed: got %+v, %v, want the backup %s", again, err, protected)
		}
		if err := store.Unprotect(t.Context(), only()); err != nil {
			t.Fatalf("unprotecting it: %v", err)
		}
		if got := only(); got.Protected || !got.ProtectedOn.IsZero() {
			t.Errorf("unprotected: got %+v, want neither protected nor a day", got)
		}
		id = only().ID // protecting and unprotecting have changed it
		if size, err := store.Size(t.Context(), id); err != nil || size <= 0 {
			t.Errorf("it takes %d once restored, %v", size, err)
		}
		folder := filepath.Join(t.TempDir(), "restored")
		if err := store.Restore(t.Context(), id, folder); err != nil {
			t.Errorf("restoring it: %v", err)
		}
		if _, err := os.Stat(filepath.Join(folder, "level.dat")); err != nil {
			t.Errorf("restored: %v", err)
		}
		made := filepath.Join(t.TempDir(), "made")
		if err := os.Mkdir(made, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := store.Restore(t.Context(), id, made); err != nil {
			t.Errorf("restoring it into a folder made already: %v", err)
		}
		if _, err := os.Stat(filepath.Join(made, "level.dat")); err != nil {
			t.Errorf("restored into a folder made already: %v", err)
		}
		none := filepath.Join(t.TempDir(), "none")
		if err := store.Restore(t.Context(), "0badbad0", none); err == nil {
			t.Error("restoring an unknown backup: got no error")
		}
		if _, err := os.Stat(none); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("restoring an unknown backup made the folder: %v", err)
		}
	})
	t.Run("it tells terrain backups apart and removes backups", func(t *testing.T) {
		store, _, world := in(t, Store{StoreID: "4f1c", Needs: 1})
		terrain := world
		terrain.Terrain = []string{"DistantHorizons.sqlite"}
		onlyTerrain := func(when string, want bool) {
			t.Helper()
			if got, err := store.OnlyTerrain(t.Context()); err != nil || got != want {
				t.Errorf("%s: got only terrain %t, %v, want %t", when, got, err, want)
			}
		}
		save := func(b backup.Backup) string {
			t.Helper()
			saved, err := store.Save(t.Context(), b)
			if err != nil || !saved.New {
				t.Fatalf("saving: got %+v, %v, want a new backup", saved, err)
			}
			return saved.ID
		}
		// holds checks which backups the store has, the oldest first, and returns them.
		holds := func(ids ...string) []wire.Snapshot {
			t.Helper()
			all, err := store.Snapshots(t.Context())
			var got []string
			for _, one := range all {
				got = append(got, one.ID)
			}
			if err != nil || !slices.Equal(got, ids) {
				t.Fatalf("got the backups %q, %v, want %q", got, err, ids)
			}
			return all
		}
		onlyTerrain("empty", true)
		if err := store.Prune(t.Context()); err != nil {
			t.Errorf("pruning it while empty: %v", err)
		}
		far := save(terrain)
		onlyTerrain("with a terrain backup", true)
		if again, err := store.Save(t.Context(), terrain); err != nil || again.New || again.ID != far {
			t.Errorf("the terrain hasn't changed: got %+v, %v, want the backup %s", again, err, far)
		}
		near := save(world)
		onlyTerrain("with a backup of the world too", false)
		all := holds(far, near)
		if err := store.Remove(t.Context()); err != nil {
			t.Errorf("removing none: %v", err)
		}
		holds(far, near)
		if err := store.Remove(t.Context(), all[1]); err != nil {
			t.Fatalf("removing the backup of the world: %v", err)
		}
		holds(far)
		onlyTerrain("with the backup of the world removed", true)
		if err := store.Prune(t.Context()); err != nil {
			t.Errorf("pruning it: %v", err)
		}
		if err := store.Check(t.Context()); err != nil {
			t.Errorf("checking it: %v", err)
		}
		holds(far)
	})
	t.Run("it is damaged", func(t *testing.T) {
		store, _, _ := in(t, Store{StoreID: "4f1c", Damaged: true})
		if err := store.Check(t.Context()); !errors.Is(err, backup.ErrDamaged) {
			t.Errorf("got %v, want ErrDamaged", err)
		}
	})
}
