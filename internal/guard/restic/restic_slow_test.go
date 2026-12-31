//go:build slow

package restic_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/backup/backuptest"
	"github.com/andycondon/mc-managed/internal/guard/restic"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/resticcli"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/slowtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestMain(m *testing.M) {
	if err := slowtest.ResticOnPath(); err != nil {
		log.Fatal(err)
	}
	m.Run()
}

// real is a real store, and a small world to back up in it.
type real struct {
	restic.Store
	id    string
	world backup.Backup
}

func newReal(t *testing.T) real {
	t.Helper()
	folder := t.TempDir()
	r := real{
		Store: restic.Store{Runner: run.Exec{}, Folder: filepath.Join(folder, "backups")},
		world: backup.Backup{Folder: filepath.Join(folder, "data", "world"), Version: wire.GameVersion{Name: "1.21.11", DataVersion: 4671}, Release: "1.21.11-20261201-1200"},
	}
	worldtest.Write(t, "level", r.world.Folder, "level.dat")
	worldtest.Write(t, "region", r.world.Folder, "region", "r.0.0.mca")
	var made struct{ ID string }
	if err := json.Unmarshal([]byte(r.run(t, "init")), &made); err != nil {
		t.Fatal(err)
	}
	r.id = made.ID
	return r
}

// run runs restic on the store, in the world's folder, and returns what it printed.
func (r real) run(t *testing.T, args ...string) string {
	t.Helper()
	out, err := slowtest.Run(t, r.world.Folder, "restic", append([]string{"--repo=" + r.Folder, "--insecure-no-password", "--no-cache", "--json"}, args...)...)
	if err != nil {
		t.Fatalf("restic %s: %v\n%s", args[0], err, out)
	}
	return out
}

// snapshot is a backup, as restic itself shows it.
type snapshot struct {
	ID, Time, Hostname string
	Tags               []string
}

// snapshots returns every backup in the store, the oldest first.
func (r real) snapshots(t *testing.T) []snapshot {
	t.Helper()
	var all []snapshot
	if err := json.Unmarshal([]byte(r.run(t, "snapshots")), &all); err != nil {
		t.Fatal(err)
	}
	return all
}

// damage takes a file of the backups' data out of the store.
func (r real) damage(t *testing.T) {
	t.Helper()
	var pack string
	err := filepath.WalkDir(filepath.Join(r.Folder, "data"), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			pack = path
		}
		return err
	})
	if err != nil || pack == "" {
		t.Fatalf("the store has no data to damage: %v", err)
	}
	if err := os.Remove(pack); err != nil {
		t.Fatal(err)
	}
}

func TestAResticStoreKeepsTheContract(t *testing.T) {
	t.Parallel()
	backuptest.TestStore(t, func(t *testing.T, is backuptest.Store) (backup.Store, string, backup.Backup) {
		r := newReal(t)
		if is.StoreID == "" {
			r.Folder = filepath.Join(t.TempDir(), "missing")
		}
		if is.Damaged {
			r.run(t, "backup", ".")
			r.damage(t)
		}
		worldtest.Write(t, "far", r.world.Folder, "DistantHorizons.sqlite")
		return r.Store, r.id, r.world
	})
}

func TestADamagedConfigIsDamage(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{"empty": "", "cut short": "x", "overwritten": strings.Repeat("x", 155)} {
		t.Run(name, func(t *testing.T) {
			r := newReal(t)
			if err := os.Remove(filepath.Join(r.Folder, "config")); err != nil { // it is read-only
				t.Fatal(err)
			}
			worldtest.Write(t, text, r.Folder, "config")
			if id, err := r.ID(t.Context()); !errors.Is(err, backup.ErrDamaged) {
				t.Errorf("got the ID %q, %v, want ErrDamaged", id, err)
			}
		})
	}
}

// restic check counts an error for any failure, so the count can't tell damage from a
// store that it couldn't look at.
func TestAStoreItCannotUseIsNotDamaged(t *testing.T) {
	t.Parallel()
	t.Run("it has a password", func(t *testing.T) {
		store := restic.Store{Runner: run.Exec{}, Folder: filepath.Join(t.TempDir(), "backups")}
		if out, err := slowtest.Run(t, t.TempDir(), "restic", "--repo="+store.Folder, "--password-command=echo secret", "--no-cache", "init"); err != nil {
			t.Fatalf("restic init: %v\n%s", err, out)
		}
		if id, err := store.ID(t.Context()); err == nil || errors.Is(err, backup.ErrDamaged) || !strings.Contains(err.Error(), "wrong password or no key found") {
			t.Errorf("got the ID %q, %v, want an error about the password", id, err)
		}
	})
	t.Run("it can't be written to", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root can write to every folder")
		}
		r := newReal(t)
		if err := os.Chmod(filepath.Join(r.Folder, "locks"), 0o500); err != nil {
			t.Fatal(err)
		}
		if err := r.Check(t.Context()); err == nil || errors.Is(err, backup.ErrDamaged) || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("got %v, want an error that says permission denied", err)
		}
	})
}

func TestABackupHasItsTagsAndNothingThatIsSkipped(t *testing.T) {
	t.Parallel()
	r := newReal(t)
	worldtest.Write(t, "skipped", r.world.Folder, "maps [old]", "1.png")
	worldtest.Write(t, "kept", r.world.Folder, "maps o", "1.png")
	r.world.Skip = []string{filepath.Join(r.world.Folder, "maps [old]")}
	saved, err := r.Save(t.Context(), r.world)
	if err != nil {
		t.Fatal(err)
	}
	got := r.snapshots(t)
	want := []string{"version=1.21.11", "data-version=4671", "release=1.21.11-20261201-1200"}
	if len(got) != 1 || got[0].ID != saved.ID || got[0].Hostname != "minecraft" || !slices.Equal(got[0].Tags, want) {
		t.Errorf("got %+v, want %s of the host minecraft, with the tags %q", got, saved.ID, want)
	}
	held := r.run(t, "ls", saved.ID)
	for path, want := range map[string]bool{"/level.dat": true, "/region/r.0.0.mca": true, "/maps o/1.png": true, "/maps [old]": false} {
		if strings.Contains(held, `"path":"`+path+`"`) != want {
			t.Errorf("the backup holds %s: %t, want %t", path, !want, want)
		}
	}
}

func TestATerrainBackupHoldsOnlyItsFilesAndGivesUpTheirRoom(t *testing.T) {
	t.Parallel()
	r := newReal(t)
	// noise is data that doesn't compress.
	noise := func() string {
		data := make([]byte, 1<<20)
		_, _ = rand.Read(data) // it never fails
		return string(data)
	}
	// One name starts as a flag does.
	files := []string{"-DistantHorizons.sqlite", "DIM-1/data/DistantHorizons.sqlite"}
	held := map[string]string{}
	write := func() {
		for _, file := range files {
			held[file] = noise()
			worldtest.Write(t, held[file], r.world.Folder, filepath.FromSlash(file))
		}
	}
	write()
	worldtest.Write(t, "beside", r.world.Folder, "DIM-1", "data", "raids.dat")
	terrain := r.world
	terrain.Terrain = files
	first, err := r.Save(t.Context(), terrain)
	if err != nil {
		t.Fatal(err)
	}
	got := r.snapshots(t)
	want := []string{"version=1.21.11", "data-version=4671", "release=1.21.11-20261201-1200", "terrain"}
	if len(got) != 1 || got[0].ID != first.ID || !slices.Equal(got[0].Tags, want) {
		t.Errorf("got %+v, want %s with the tags %q", got, first.ID, want)
	}
	folder := filepath.Join(t.TempDir(), "restored")
	if err := r.Restore(t.Context(), first.ID, folder); err != nil {
		t.Fatal(err)
	}
	restored := map[string]string{}
	if err := fs.WalkDir(os.DirFS(folder), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(filepath.Join(folder, path))
		restored[path] = string(data)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(restored, held) {
		t.Errorf("restored the files %q, want %q as they were", slices.Collect(maps.Keys(restored)), files)
	}

	write()
	if _, err := r.Save(t.Context(), terrain); err != nil {
		t.Fatal(err)
	}
	size := func() (total int64) {
		if err := filepath.WalkDir(r.Folder, func(_ string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			info, err := entry.Info()
			if err == nil {
				total += info.Size()
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return total
	}
	both := size()
	all, err := r.Snapshots(t.Context())
	if err != nil || len(all) != 2 {
		t.Fatalf("got %+v, %v, want 2 backups", all, err)
	}
	if err := r.Remove(t.Context(), all[0]); err != nil {
		t.Fatal(err)
	}
	if err := r.Prune(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := size(); left > both*3/5 {
		t.Errorf("the store takes %d bytes, and took %d with both backups", left, both)
	}
}

// The status job is given the store to read only.
func TestSnapshotsReadsAStoreItCannotWriteTo(t *testing.T) {
	t.Parallel()
	r := newReal(t)
	if got, err := r.Snapshots(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("an empty store: got %+v, %v, want no backup", got, err)
	}
	r.run(t, "backup", "--time=2026-12-20 04:00:00", "--tag="+resticcli.Protected, "--tag=protected-on=2026-12-20", ".")
	saved, err := r.Save(t.Context(), backup.Backup{Folder: filepath.Join(r.world.Folder, "region"), Version: r.world.Version, Release: r.world.Release})
	if err != nil {
		t.Fatal(err)
	}
	readOnly(t, r.Folder)
	got, err := r.Snapshots(t.Context())
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v, want 2 backups", got, err)
	}
	if old := got[0]; !old.Protected || !old.ProtectedOn.Equal(time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)) || old.Release != "" {
		t.Errorf("the protected one is %+v", old)
	}
	if newest := got[1]; newest.ID != saved.ID || newest.Protected || newest.Version != r.world.Version || newest.Release != r.world.Release || !newest.Time.After(got[0].Time) {
		t.Errorf("the newest is %+v, want %s with its version and release", newest, saved.ID)
	}
}

// readOnly takes away the right to write in folder and all that is in it, until the test
// ends.
func readOnly(t *testing.T, folder string) {
	t.Helper()
	change := func(folders fs.FileMode) {
		err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && entry.IsDir() {
				return os.Chmod(path, folders)
			}
			return err
		})
		if err != nil {
			t.Error(err)
		}
	}
	change(0o500)
	t.Cleanup(func() { change(0o700) })
}

// Each run writes its record beside the world, and the game writes its own files
// there, so the folder above changes though the world doesn't.
func TestAChangeBesideTheWorldAddsNoBackup(t *testing.T) {
	t.Parallel()
	r := newReal(t)
	first, err := r.Save(t.Context(), r.world)
	if err != nil {
		t.Fatal(err)
	}
	worldtest.Write(t, "{}", filepath.Dir(r.world.Folder), "mcs", "runs")
	if again, err := r.Save(t.Context(), r.world); err != nil || again.New || again.ID != first.ID {
		t.Errorf("got %+v, %v, want the backup %s", again, err, first.ID)
	}
	worldtest.Write(t, "level, played on", r.world.Folder, "level.dat")
	if next, err := r.Save(t.Context(), r.world); err != nil || !next.New {
		t.Errorf("once the world has changed: got %+v, %v, want a new backup", next, err)
	}
}

func TestATrimKeepsTheCountsAndTheProtected(t *testing.T) {
	t.Parallel()
	r := newReal(t)
	for _, backup := range [][]string{
		{"--time=2026-08-01 04:00:00", "--tag=" + resticcli.Protected},
		{"--time=2026-09-01 04:00:00"},
		{"--time=2026-11-29 04:00:00"},
		{"--time=2026-12-13 04:00:00", "--host=old"}, // the counts are for all hosts together
		{"--time=2026-12-20 04:00:00"},
		{"--time=2026-12-21 04:00:00"},
		{"--time=2026-12-22 04:00:00"},
		{"--time=2026-12-22 16:00:00"},
	} {
		r.run(t, append(append([]string{"backup"}, backup...), ".")...)
	}
	if err := r.Trim(t.Context(), settings.Retention{Daily: 2, Weekly: 2, Monthly: 2}); err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, s := range r.snapshots(t) {
		kept = append(kept, s.Time[:len("2026-12-22T16")])
	}
	want := []string{"2026-08-01T04", "2026-11-29T04", "2026-12-20T04", "2026-12-21T04", "2026-12-22T16"}
	if !slices.Equal(kept, want) {
		t.Errorf("kept %q, want %q", kept, want)
	}
}

func TestALockLeftByAKilledRunIsCleared(t *testing.T) {
	t.Parallel()
	r := newReal(t)
	locks := func() int {
		t.Helper()
		left, err := os.ReadDir(filepath.Join(r.Folder, "locks"))
		if err != nil {
			t.Fatal(err)
		}
		return len(left)
	}
	// restic runs this command once it has the lock, and the command kills restic.
	out, err := slowtest.Run(t, r.world.Folder, "restic", "--repo="+r.Folder, "--insecure-no-password", "--no-cache", "backup", "--stdin-from-command", "--", "sh", "-c", "kill -9 $PPID")
	if err == nil || locks() != 1 {
		t.Fatalf("the killed run left %d locks, %v, want 1\n%s", locks(), err, out)
	}
	// Far less than a call waits for a lock, so one that is still there fails the test.
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if saved, err := r.Save(ctx, r.world); err != nil || !saved.New {
		t.Errorf("the next backup: got %+v, %v, want a new one", saved, err)
	}
	if err := r.Trim(ctx, settings.Retention{Daily: 1}); err != nil {
		t.Errorf("the next trim: %v", err)
	}
	if err := r.Check(ctx); err != nil {
		t.Errorf("the next check: %v", err)
	}
	if locks() != 0 {
		t.Errorf("the store still has %d locks, want none", locks())
	}
}

func TestAFileThatCannotBeReadStopsTheBackup(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root can read every file")
	}
	r := newReal(t)
	locked := filepath.Join(r.world.Folder, "locked.dat")
	worldtest.Write(t, "secret", locked)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	says := func(err error) bool {
		return err != nil && strings.Contains(err.Error(), locked) && strings.Contains(err.Error(), "permission denied")
	}
	if growth, err := r.Growth(t.Context(), r.world); !says(err) {
		t.Errorf("trying the backup: got %d, %v, want an error that names %s and says why", growth, err, locked)
	}
	if saved, err := r.Save(t.Context(), r.world); !says(err) {
		t.Errorf("got %+v, %v, want an error that names %s and says why", saved, err, locked)
	}
	if got := r.snapshots(t); len(got) != 0 {
		t.Errorf("the store keeps %+v, want no backup that lacks a file", got)
	}
}

func TestATrimMayDropWhatIsNoLongerProtected(t *testing.T) {
	t.Parallel()
	r := newReal(t)
	for _, day := range []string{"2026-01-01", "2026-02-01", "2026-03-01"} {
		r.run(t, "backup", "--time="+day+" 04:00:00",
			"--tag="+resticcli.Protected+","+resticcli.ProtectedOn+day, ".")
	}
	r.run(t, "backup", "--time=2026-12-22 04:00:00", ".")
	all, err := r.Snapshots(t.Context())
	if err != nil || len(all) != 4 {
		t.Fatalf("Snapshots: %d backups, %v, want 4", len(all), err)
	}
	if err := r.Unprotect(t.Context(), all[0], all[1]); err != nil {
		t.Fatal(err)
	}
	if err := r.Trim(t.Context(), settings.Retention{Daily: 1}); err != nil {
		t.Fatal(err)
	}
	left, err := r.Snapshots(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var days []string
	for _, one := range left {
		days = append(days, one.Time.UTC().Format(time.DateOnly))
	}
	if want := []string{"2026-03-01", "2026-12-22"}; !slices.Equal(days, want) {
		t.Fatalf("the backups left are of %q, want %q", days, want)
	}
	if !left[0].Protected || !left[0].ProtectedOn.Equal(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("the backup from 2026-03-01: got %+v, want it still protected, on 2026-03-01", left[0])
	}
}
