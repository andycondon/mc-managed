package join_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/backup/backuptest"
	"github.com/andycondon/mc-managed/internal/guard/exchange"
	"github.com/andycondon/mc-managed/internal/guard/join"
	"github.com/andycondon/mc-managed/internal/guard/join/jointest"
	"github.com/andycondon/mc-managed/internal/guard/status"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

const storeID = "the store"

// messageOn returns the message of a world whose last good backup and whose copy
// were made on Dec 20, written on Dec 22, with the copy's record in the folder.
func messageOn(t *testing.T, world, folder string) (join.Message, map[wire.RunKind]wire.Run) {
	t.Helper()
	data, err := versioned.Encode(wire.CopiedFormat, wire.Copied{At: december(20), BackupAt: december(20)})
	if err != nil {
		t.Fatal(err)
	}
	worldtest.Write(t, string(data), folder, "copied")
	m := join.Message{
		Pack:   join.In(world),
		Copies: exchange.In(folder),
		At:     december(22),
		Limits: status.Limits{Backup: 72 * time.Hour, Copy: 72 * time.Hour},
	}
	last := map[wire.RunKind]wire.Run{wire.RunBackup: backup.Ended(december(20), backup.Saved{ID: "earlier"}, nil)}
	return m, last
}

func TestTheJoinMessageAfterABackup(t *testing.T) {
	stopped, stop := context.WithCancel(context.Background())
	stop()
	earlier := []wire.Snapshot{{ID: "earlier", Time: december(20)}}
	// A store that would add a warning to the message if it were asked.
	unasked := backuptest.Store{StoreID: storeID, IDErr: errors.New("asked")}
	noStore := &backup.Problem{Failure: wire.FailureNoStore, Err: backup.ErrNoStore}
	wrongStore := &backup.Problem{Failure: wire.FailureWrongStore, Err: errors.New("another store")}
	noRoom := &backup.Problem{Failure: wire.FailureOutOfRoom, Err: errors.New("no room")}

	for _, c := range []struct {
		name   string
		ctx    context.Context
		ends   error
		store  backuptest.Store
		noLast bool
		adds   bool // the backup adds one to the store
		want   string
	}{
		{name: "is made", adds: true, store: unasked,
			want: "Last backup: Dec 22. Offsite copy: Dec 20."},
		{name: "finds the world unchanged", store: unasked,
			want: "Last backup: Dec 22. Offsite copy: Dec 20."},
		{name: "fails, with the store damaged", ends: backup.ErrDamaged,
			store: backuptest.Store{StoreID: storeID, Backups: earlier},
			want:  "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: the backup store is damaged."},
		{name: "refuses, with the store missing", ends: noStore, store: unasked,
			want: "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: the backup store is missing."},
		{name: "refuses, with the store another one", ends: wrongStore, store: unasked,
			want: "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: the backup store isn't the expected one."},
		{name: "is refused for too little room, and the store can't be read", ends: noRoom,
			store: backuptest.Store{StoreID: storeID, SnapshotsErr: errors.New("unreadable")},
			want:  "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: there isn't enough free disk. The backup store can't be read."},
		{name: "is stopped with its container", ctx: stopped, ends: context.Canceled,
			store: backuptest.Store{StoreID: storeID, IDErr: context.Canceled},
			want:  "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: its log says why."},
		{name: "fails when the last runs couldn't be read", ends: backup.ErrDamaged, noLast: true,
			store: backuptest.Store{StoreID: storeID, Backups: earlier},
			want:  "Last backup: not known. Offsite copy: Dec 20. The last backup failed: the backup store is damaged."},
	} {
		t.Run(c.name, func(t *testing.T) {
			world := t.TempDir()
			m, last := messageOn(t, world, t.TempDir())
			if c.noLast {
				last = nil
			}
			ctx := c.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			run := backup.Ended(december(22), backup.Saved{ID: "tonight", New: c.adds}, c.ends)

			if err := m.AfterBackup(ctx, run, last, &c.store, storeID); err != nil {
				t.Fatal(err)
			}

			wantJoined(t, jointest.Start(t, world), c.want)
			if last != nil && last[wire.RunBackup].Backup != "earlier" {
				t.Errorf("the runs from before were changed to %v", last)
			}
		})
	}
}

func TestABackupKeepsTheCopysDateWhenItsRecordCannotBeRead(t *testing.T) {
	world, folder := t.TempDir(), t.TempDir()
	m, last := messageOn(t, world, folder)
	made := backup.Ended(december(21), backup.Saved{ID: "yesterday"}, nil)
	if err := m.AfterBackup(context.Background(), made, last, &backuptest.Store{}, storeID); err != nil {
		t.Fatal(err)
	}
	worldtest.Write(t, `{"format": 99}`, folder, "copied")

	run := backup.Ended(december(22), backup.Saved{ID: "tonight"}, nil)
	if err := m.AfterBackup(context.Background(), run, last, &backuptest.Store{}, storeID); err == nil {
		t.Error("no error for a record of the copy that can't be read")
	}

	wantJoined(t, jointest.Start(t, world), "Last backup: Dec 22. Offsite copy: Dec 20.")
}
