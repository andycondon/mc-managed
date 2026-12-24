package backup_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/backup/backuptest"
	guardworld "github.com/andycondon/mc-managed/internal/guard/world"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

const undoID = "undo-20261222-100000"

// undoing is an undo of a stopped world on disk, with the expected store, a protected
// backup of the release to go back to and room for it. The world's level.dat holds
// "now", and a restored one holds the backup's ID.
func undoing(t *testing.T) (backup.Undo, *backuptest.World, *backuptest.Store, guardworld.Swap) {
	t.Helper()
	folders := guardworld.Swap{World: guardworld.World{Data: t.TempDir(), Name: "worlds/main"}, Undo: undoID}
	worldtest.Write(t, "now", folders.World.Folder(), "level.dat")
	_, world, store := night()
	store.Backups, store.Holds = []wire.Snapshot{kept("9a8b", lastPlayed, true)}, gib
	return backup.Undo{
		World: world, Store: store, StoreID: "4f1c", FreeDisk: func() (int64, error) { return 21 * gib, nil },
		MinFreeDisk: 20 * gib, Swap: folders, ID: undoID, To: lastPlayed,
	}, world, store, folders
}

// wantFile checks that the file name in folder holds want, or isn't there when want
// is "".
func wantFile(t *testing.T, folder, name, want string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(folder, name))
	if errors.Is(err, fs.ErrNotExist) && want == "" {
		return
	}
	if err != nil || string(got) != want {
		t.Errorf("%s in %s: got %q, %v, want %q", name, folder, got, err, want)
	}
}

// wantUntouched checks that the world is as it was, with nothing set aside.
func wantUntouched(t *testing.T, folders guardworld.Swap) {
	t.Helper()
	wantFile(t, folders.World.Folder(), "level.dat", "now")
	wantFile(t, folders.Aside(), "level.dat", "")
}

func TestUndoRefusesAndTheWorldStays(t *testing.T) {
	type given = func(*backup.Undo, *backuptest.World, *backuptest.Store)
	for name, tt := range map[string]struct {
		given   given
		failure wire.Failure
		says    string
	}{
		"no undo is asked for": {func(u *backup.Undo, _ *backuptest.World, _ *backuptest.Store) { u.ID = "" },
			wire.FailureNotAsked, "nothing was asked for"},
		"the release has no protected backup": {func(_ *backup.Undo, _ *backuptest.World, s *backuptest.Store) {
			s.Backups = []wire.Snapshot{kept("0d1e", lastPlayed, false), kept("77aa", "1.21.10-20261101-1200", true)}
		}, wire.FailureNothingToUndo, "there is nothing to undo: the store has no protected backup of the release " + lastPlayed},
		"the store is missing": {func(_ *backup.Undo, _ *backuptest.World, s *backuptest.Store) { s.StoreID = "" },
			wire.FailureNoStore, "the store is missing"},
		"the store has another ID": {func(_ *backup.Undo, _ *backuptest.World, s *backuptest.Store) { s.StoreID = "9e04" },
			wire.FailureWrongStore, "the store isn't the expected one"},
		"the game is running": {func(_ *backup.Undo, w *backuptest.World, _ *backuptest.Store) { w.Running = true },
			wire.FailureRunning, "the game is still running"},
		"there isn't room for both worlds": {func(_ *backup.Undo, _ *backuptest.World, s *backuptest.Store) { s.Holds = gib + 1 },
			wire.FailureOutOfRoom, "there isn't enough room: the disk has 21.0G free, the backup needs 1.0G, and MCS_MIN_FREE_DISK keeps 20.0G"},
	} {
		t.Run(name, func(t *testing.T) {
			job, world, store, folders := undoing(t)
			tt.given(&job, world, store)
			done, err := job.Run(t.Context())
			var problem *backup.Problem
			if !errors.As(err, &problem) || problem.Failure != tt.failure || !strings.HasPrefix(err.Error(), tt.says) {
				t.Errorf("got %v (%+v), want a refusal, %s, that starts %q", err, problem, tt.failure, tt.says)
			}
			if done.Already {
				t.Errorf("got %+v, want an undo that isn't done", done)
			}
			wantUntouched(t, folders)
			wantFile(t, folders.Copy(), "level.dat", "")
			if world.Locked {
				t.Error("the world's lock is still taken")
			}
		})
	}
}

func TestUndoGoesAheadAfterACutShortStop(t *testing.T) {
	job, world, store, folders := undoing(t)
	world.Stop = wire.StopCut
	store.Backups = []wire.Snapshot{kept("1111", lastPlayed, true), kept("9a8b", lastPlayed, true), kept("0d1e", lastPlayed, false)}
	job.Store = lockedStore{Store: store, t: t, world: world}
	done, err := job.Run(t.Context())
	if err != nil || done != (backup.Undone{Backup: "9a8b"}) {
		t.Errorf("got %+v, %v, want the newest protected backup, 9a8b", done, err)
	}
	wantFile(t, folders.World.Folder(), "level.dat", "9a8b")
	wantFile(t, folders.Aside(), "level.dat", "now")
	if world.Locked {
		t.Error("the world's lock is still taken")
	}
}

func TestAnUndoCutOffInTheRestoreStartsItAgain(t *testing.T) {
	job, world, store, folders := undoing(t)
	store.RestoreErr = errors.New("restic restore: exit 1")
	done, err := job.Run(t.Context())
	if !errors.Is(err, backup.ErrUndoFailed) || !errors.Is(err, store.RestoreErr) || done.Backup != "9a8b" {
		t.Errorf("got %+v, %v, want an undo of 9a8b that couldn't finish, and why", done, err)
	}
	if run := backup.Ended(time.Time{}, backup.Saved{ID: done.Backup}, err); run.Outcome != wire.OutcomeFailed || run.Failure != wire.FailureUndoFailed {
		t.Errorf("recorded as %+v, want failed, undo-failed", run)
	}
	wantUntouched(t, folders)
	if world.Locked {
		t.Error("the world's lock is still taken")
	}

	worldtest.Write(t, "part", folders.Copy(), "stray")
	store.RestoreErr = nil
	if done, err := job.Run(t.Context()); err != nil || done != (backup.Undone{Backup: "9a8b"}) {
		t.Errorf("run again: got %+v, %v, want it done", done, err)
	}
	wantFile(t, folders.World.Folder(), "level.dat", "9a8b")
	wantFile(t, folders.World.Folder(), "stray", "")
	wantFile(t, folders.Aside(), "level.dat", "now")
}

func TestAnUndoCutOffInTheSwapFinishesWithNoStore(t *testing.T) {
	job, _, store, folders := undoing(t)
	store.StoreID = ""
	if err := os.Rename(folders.World.Folder(), folders.Aside()); err != nil {
		t.Fatal(err)
	}
	worldtest.Write(t, "9a8b", folders.Copy(), "level.dat")
	if done, err := job.Run(t.Context()); err != nil || done != (backup.Undone{}) {
		t.Errorf("got %+v, %v, want it done, with no backup chosen", done, err)
	}
	wantFile(t, folders.World.Folder(), "level.dat", "9a8b")
	wantFile(t, folders.Aside(), "level.dat", "now")
}

func TestAnUndoThatIsDoneChangesNothing(t *testing.T) {
	t.Run("the last run says so", func(t *testing.T) {
		job, _, _, folders := undoing(t)
		job.Last = wire.Run{For: undoID, Outcome: wire.OutcomeDone, Backup: "9a8b"}
		worldtest.Write(t, "built", folders.World.Folder(), "new")
		if done, err := job.Run(t.Context()); err != nil || done != (backup.Undone{Backup: "9a8b", Already: true}) {
			t.Errorf("got %+v, %v, want it done already", done, err)
		}
		wantUntouched(t, folders)
		wantFile(t, folders.World.Folder(), "new", "built")
	})
	t.Run("only the folders say so", func(t *testing.T) {
		job, _, _, folders := undoing(t)
		if _, err := job.Run(t.Context()); err != nil {
			t.Fatal(err)
		}
		worldtest.Write(t, "built", folders.World.Folder(), "new")
		if done, err := job.Run(t.Context()); err != nil || done != (backup.Undone{}) {
			t.Errorf("got %+v, %v, want it done", done, err)
		}
		wantFile(t, folders.World.Folder(), "level.dat", "9a8b")
		wantFile(t, folders.World.Folder(), "new", "built")
		wantFile(t, folders.Aside(), "level.dat", "now")
		wantFile(t, folders.Copy(), "level.dat", "")
	})
}

func TestAnUndoFromADamagedStoreSaysSo(t *testing.T) {
	failed := errors.New("restic: exit 1")
	for name, tt := range map[string]struct {
		given func(*backuptest.Store)
		cause error
	}{
		"the size fails and a check finds why":    {func(s *backuptest.Store) { s.SizeErr, s.Damaged = failed, true }, failed},
		"the restore fails and a check finds why": {func(s *backuptest.Store) { s.RestoreErr, s.Damaged = failed, true }, failed},
		"the restore says so itself":              {func(s *backuptest.Store) { s.RestoreErr = fmt.Errorf("%w: %w", backup.ErrDamaged, failed) }, failed},
	} {
		t.Run(name, func(t *testing.T) {
			job, _, store, folders := undoing(t)
			tt.given(store)
			done, err := job.Run(t.Context())
			if !errors.Is(err, tt.cause) || errors.Is(err, backup.ErrUndoFailed) {
				t.Errorf("got %v, want why it failed, and not that running it again does", err)
			}
			run := backup.Ended(time.Time{}, backup.Saved{ID: done.Backup}, err)
			if run.Outcome != wire.OutcomeFailed || run.Failure != wire.FailureDamaged || run.Backup != "9a8b" {
				t.Errorf("recorded as %+v, want failed, damaged, with 9a8b", run)
			}
			wantUntouched(t, folders)
		})
	}
}
