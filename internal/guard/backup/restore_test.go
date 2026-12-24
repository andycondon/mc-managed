package backup_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/backup/backuptest"
	guardworld "github.com/andycondon/mc-managed/internal/guard/world"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// restoring is a restore of the backup 9a8b beside a world on disk, from the expected
// store and with room for it. The world's level.dat holds "now", and a restored one
// holds the backup's ID.
func restoring(t *testing.T) (backup.Restore, *backuptest.Store, guardworld.World) {
	t.Helper()
	world := guardworld.World{Data: t.TempDir(), Name: "worlds/main"}
	worldtest.Write(t, "now", world.Folder(), "level.dat")
	_, _, store := night()
	store.Backups, store.Holds = []wire.Snapshot{kept("0d1e", lastPlayed, false), kept("9a8b", lastPlayed, true)}, gib
	return backup.Restore{
		Store: store, StoreID: "4f1c", FreeDisk: func() (int64, error) { return 21 * gib, nil },
		MinFreeDisk: 20 * gib, Beside: guardworld.Beside{World: world}, Backup: "9a8b",
	}, store, world
}

// wantNoFolder checks that no folder was made beside the world, and that the world is
// as it was.
func wantNoFolder(t *testing.T, world guardworld.World) {
	t.Helper()
	made, err := filepath.Glob(world.Folder() + "-*")
	if err != nil || len(made) != 0 {
		t.Errorf("got %v, %v, want no folder beside the world", made, err)
	}
	wantFile(t, world.Folder(), "level.dat", "now")
}

func TestRestoreRefusesAndMakesNoFolder(t *testing.T) {
	type given = func(*backup.Restore, *backuptest.Store)
	for name, tt := range map[string]struct {
		given given
		says  string
	}{
		"the store is missing":     {func(_ *backup.Restore, s *backuptest.Store) { s.StoreID = "" }, "the store is missing"},
		"the store has another ID": {func(_ *backup.Restore, s *backuptest.Store) { s.StoreID = "9e04" }, "the store isn't the expected one"},
		"the store has no such backup": {func(r *backup.Restore, _ *backuptest.Store) { r.Backup = "77aa" },
			"the store has no backup 77aa"},
		"no backup is named": {func(r *backup.Restore, s *backuptest.Store) { r.Backup, s.Backups = "", s.Backups[:1] },
			"no backup was named: give its ID, or the start of it"},
		"two backups start alike": {func(r *backup.Restore, s *backuptest.Store) {
			r.Backup, s.Backups = "9a", append(s.Backups, kept("9aff", lastPlayed, false))
		}, "more than one backup starts with 9a: give more of its ID"},
		"there isn't room": {func(_ *backup.Restore, s *backuptest.Store) { s.Holds = gib + 1 }, "there isn't enough room"},
	} {
		t.Run(name, func(t *testing.T) {
			job, store, world := restoring(t)
			tt.given(&job, store)
			folder, err := job.Run(t.Context())
			var problem *backup.Problem
			if !errors.As(err, &problem) || !strings.HasPrefix(err.Error(), tt.says) || folder != "" {
				t.Errorf("got %q, %v, want a refusal that starts %q", folder, err, tt.says)
			}
			wantNoFolder(t, world)
		})
	}
}

func TestRestoreLeavesAFolderThatIsThere(t *testing.T) {
	job, _, world := restoring(t)
	there := world.Folder() + "-restored-9a8b"
	worldtest.Write(t, "built", there, "level.dat")
	folder, err := job.Run(t.Context())
	var problem *backup.Problem
	if !errors.As(err, &problem) || !errors.Is(err, backup.ErrFolderThere) || folder != "" {
		t.Errorf("got %q, %v, want a refusal, ErrFolderThere", folder, err)
	}
	wantFile(t, there, "level.dat", "built")
	wantFile(t, world.Folder(), "level.dat", "now")
}

func TestRestoreTakesTheStartOfAnID(t *testing.T) {
	job, _, world := restoring(t)
	job.Backup = "0d"
	folder, err := job.Run(t.Context())
	if want := world.Folder() + "-restored-0d1e"; err != nil || folder != want {
		t.Fatalf("got %q, %v, want %s", folder, err, want)
	}
	wantFile(t, folder, "level.dat", "0d1e")
	wantFile(t, world.Folder(), "level.dat", "now")
}

func TestARestoreThatFailsLeavesNoFolder(t *testing.T) {
	job, store, world := restoring(t)
	store.RestoreErr = errors.New("restic restore: exit 1")
	folder, err := job.Run(t.Context())
	var problem *backup.Problem
	if !errors.Is(err, store.RestoreErr) || errors.As(err, &problem) || folder != "" {
		t.Errorf("got %q, %v, want the restore's error", folder, err)
	}
	wantNoFolder(t, world)

	store.RestoreErr = nil
	folder, err = job.Run(t.Context())
	if err != nil {
		t.Fatalf("run again: %v", err)
	}
	wantFile(t, folder, "level.dat", "9a8b")
}
