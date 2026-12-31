package join_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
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
		none   bool // it ends before the world is saved
		at     int  // the day of December the message is written, when not the 22nd
		want   string
	}{
		{name: "is made", adds: true, store: unasked,
			want: "Last backup: Dec 22. Offsite copy: Dec 20."},
		{name: "finds the world unchanged", store: unasked,
			want: "Last backup: Dec 22. Offsite copy: Dec 20."},
		{name: "fails, with the store damaged", ends: backup.ErrDamaged,
			store: backuptest.Store{StoreID: storeID, Backups: earlier},
			want:  "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: the backup store is damaged."},
		{name: "fails, with the backup and the copy both too old", ends: backup.ErrDamaged, at: 24,
			store: backuptest.Store{StoreID: storeID, Backups: earlier},
			want:  "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: the backup store is damaged. The newest backup is too old. The newest offsite copy is too old."},
		{name: "refuses, with the store missing", ends: noStore, store: unasked,
			want: "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: the backup store is missing."},
		{name: "refuses, with the store another one", ends: wrongStore, store: unasked,
			want: "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: the backup store isn't the expected one."},
		{name: "is refused for too little room, and the store can't be read", ends: noRoom,
			store: backuptest.Store{StoreID: storeID, SnapshotsErr: errors.New("unreadable")},
			want:  "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: there isn't enough free disk. The backup store can't be read."},
		{name: "is stopped with its container before the world is saved", ctx: stopped, ends: context.Canceled, none: true,
			store: backuptest.Store{StoreID: storeID, IDErr: context.Canceled},
			want:  "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: its log says why."},
		{name: "saves the world, and the store can't be trimmed", ends: errors.New("in use"), adds: true,
			store: backuptest.Store{StoreID: storeID, Backups: []wire.Snapshot{{ID: "tonight", Time: december(22)}}},
			want:  "Last backup: Dec 22. Offsite copy: Dec 20. The last backup saved the world, but cleaning up or checking the store after it failed: its log says why."},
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
			if c.at != 0 {
				m.At = december(c.at)
			}
			ctx := c.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			saved := backup.Saved{ID: "tonight", New: c.adds}
			if c.none {
				saved = backup.Saved{}
			}
			run := backup.Ended(december(22), saved, c.ends)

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

// gameOn returns the game, already started, on a world whose message has the backup
// of Dec 22 and the copy of Dec 18.
func gameOn(t *testing.T, world string) *jointest.Game {
	t.Helper()
	pack := join.In(world)
	warnings := warningsAt(22, 22, copyOf(18), done)
	writeBackup(t, pack, december(22), warnings)
	writeCopy(t, pack, copyOf(18), warnings)
	return jointest.Start(t, world)
}

const (
	oldCopy = "Last backup: Dec 22. Offsite copy: Dec 18. The newest offsite copy is too old."
	newCopy = "Last backup: Dec 22. Offsite copy: Dec 20."
	// newCopyTooOld is newCopy once it is past its limit too.
	newCopyTooOld = newCopy + " The newest offsite copy is too old."
)

func TestWhenPlayersSeeANewOffsiteCopy(t *testing.T) {
	for _, c := range []struct {
		name   string
		held   bool
		answer error  // what a ping gets
		at     int    // the day of December the message is written, when not the 22nd
		wrote  string // what the pack then has
		atJoin string
		says   string
		pings  int
		asks   bool
	}{
		{name: "up", held: true, wrote: newCopy, atJoin: newCopy,
			says:  "The join message has the offsite copy's new date.",
			pings: 1, asks: true},
		{name: "up, with the new copy already too old", held: true, at: 24, wrote: newCopyTooOld, atJoin: newCopyTooOld,
			says:  "The join message has the offsite copy's new date.",
			pings: 1, asks: true},
		{name: "down", wrote: newCopy, atJoin: oldCopy,
			says: "The join message has the offsite copy's new date from the game's next start."},
		{name: "holding its world, without an answer", held: true, answer: errors.New("no answer"), wrote: newCopy, atJoin: oldCopy,
			says:  "The game holds its world's lock but doesn't answer, so the join message has the offsite copy's new date from its next start.",
			pings: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			world := t.TempDir()
			m, _ := messageOn(t, world, t.TempDir())
			game := gameOn(t, world)
			if c.at != 0 {
				m.At = december(c.at)
			}
			pings, asked := 0, false

			says, err := m.AfterCopy(t.Context(), join.Game{
				Held: func() (bool, error) {
					wantJoined(t, jointest.Start(t, world), c.wrote) // the pack has the date already
					return c.held, nil
				},
				Ping: func(context.Context) error { pings++; return c.answer },
				Ask: func(ctx context.Context, command string) (string, error) {
					asked = true
					return game.Ask(ctx, command)
				},
			})

			if err != nil || says != c.says {
				t.Errorf("got %q, %v, want %q", says, err, c.says)
			}
			if pings != c.pings || asked != c.asks {
				t.Errorf("got %d pings and asked %v, want %d and %v", pings, asked, c.pings, c.asks)
			}
			wantJoined(t, game, c.atJoin)
			game.Restart(t)
			wantJoined(t, game, c.wrote)
		})
	}

	t.Run("up, and can't be told", func(t *testing.T) {
		world := t.TempDir()
		m, _ := messageOn(t, world, t.TempDir())
		game := gameOn(t, world)
		gone := errors.New("the console is gone")

		says, err := m.AfterCopy(t.Context(), join.Game{
			Held: func() (bool, error) { return true, nil },
			Ping: func(context.Context) error { return nil },
			Ask:  func(context.Context, string) (string, error) { return "", gone },
		})

		want := "the running game couldn't be told, so its join message has the offsite copy's new date from its next start: the console is gone"
		if says != "" || !errors.Is(err, gone) || err.Error() != want {
			t.Errorf("got %q, %v, want %q", says, err, want)
		}
		game.Restart(t)
		wantJoined(t, game, newCopy)
	})
}

// unaskedGame fails the test when the game is asked about.
func unaskedGame(t *testing.T) join.Game {
	t.Helper()
	return join.Game{
		Held: func() (bool, error) {
			t.Error("the game was asked about")
			return false, nil
		},
	}
}

func wantNoPack(t *testing.T, pack join.Pack) {
	t.Helper()
	if _, err := os.Stat(pack.Folder()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the pack's folder: got %v, want none", err)
	}
}

func TestWithNoRecordOfACopyNothingIsWritten(t *testing.T) {
	m := join.Message{Pack: join.In(t.TempDir()), Copies: exchange.In(t.TempDir()), At: december(22)}

	says, err := m.AfterCopy(t.Context(), unaskedGame(t))

	want := "there is no record of an offsite copy in the exchange folder: the next one that `mcsctl watch` makes leaves it"
	if says != "" || err == nil || err.Error() != want {
		t.Errorf("got %q, %v, want %q", says, err, want)
	}
	wantNoPack(t, m.Pack)
}

func TestACopyBeforeTheFirstBackupLeavesTheMessageToIt(t *testing.T) {
	m, _ := messageOn(t, t.TempDir(), t.TempDir())

	says, err := m.AfterCopy(t.Context(), unaskedGame(t))

	want := "There is no join message in the world yet. The next backup writes it, with the offsite copy's date."
	if err != nil || says != want {
		t.Errorf("got %q, %v, want %q", says, err, want)
	}
	wantNoPack(t, m.Pack)
}

func TestTheJoinMessageTellsOfTheTerrain(t *testing.T) {
	november := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	// terrain returns the record of a terrain backup made at made, whose last run
	// ended as last, with the copy of it when copied.
	terrain := func(made time.Time, last wire.Run, copied bool) *status.Terrain {
		of := &status.Terrain{
			Record:   backup.TerrainRecord{LastRun: &last, Good: &backup.GoodTerrain{RunAt: made, Backup: "hills", MadeAt: made}},
			StoreErr: status.ErrStoreNotAsked,
		}
		if copied {
			of.Copy = &wire.Copied{At: made, BackupAt: made}
		}
		return of
	}
	good := func(at time.Time) wire.Run { return wire.Run{At: at, Outcome: wire.OutcomeDone, Backup: "hills"} }
	damaged := wire.Run{At: december(22), Outcome: wire.OutcomeFailed, Failure: wire.FailureDamaged}
	failed := terrain(december(20), damaged, true)

	const (
		world        = "Last backup: Dec 22. Offsite copy: Dec 20."
		failedText   = " The last terrain backup failed: the terrain store is damaged."
		copyOverdue  = " The terrain's offsite copy is overdue."
		backupFailed = "Last backup: Dec 20. Offsite copy: Dec 20. The last backup failed: the backup store is damaged."
	)
	// afterBackup writes the message of a server with that terrain, once a backup of
	// the world has ended as ends.
	afterBackup := func(t *testing.T, of *status.Terrain, ends error) (join.Message, string, string) {
		t.Helper()
		world, folder := t.TempDir(), t.TempDir()
		m, last := messageOn(t, world, folder)
		m.Limits.Terrain, m.Limits.TerrainCopy = 35*24*time.Hour, 72*time.Hour
		m.Terrain = of
		run := backup.Ended(december(22), backup.Saved{ID: "tonight"}, ends)
		store := &backuptest.Store{StoreID: storeID, Backups: []wire.Snapshot{{ID: "earlier", Time: december(20)}}}
		if err := m.AfterBackup(context.Background(), run, last, store, storeID); err != nil {
			t.Fatal(err)
		}
		return m, world, folder
	}

	for _, c := range []struct {
		name    string
		terrain *status.Terrain
		ends    error
		want    string
	}{
		{name: "the last terrain backup failed", terrain: failed, want: world + failedText},
		{name: "the terrain backup is overdue", terrain: terrain(november, good(november), true),
			want: world + " The terrain backup is overdue."},
		{name: "the terrain's offsite copy is overdue", terrain: terrain(december(10), good(december(10)), false),
			want: world + copyOverdue},
		{name: "no terrain backups", want: world},
		{name: "all well", terrain: terrain(december(20), good(december(20)), true), want: world},
		{name: "the backup of the world failed as well", terrain: failed, ends: backup.ErrDamaged,
			want: backupFailed + failedText},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, world, _ := afterBackup(t, c.terrain, c.ends)

			wantJoined(t, jointest.Start(t, world), c.want)
		})
	}

	t.Run("an offsite copy of the world is recorded afterwards", func(t *testing.T) {
		m, world, folder := afterBackup(t, terrain(december(10), good(december(10)), false), nil)
		data, err := versioned.Encode(wire.CopiedFormat, wire.Copied{At: december(22), BackupAt: december(22)})
		if err != nil {
			t.Fatal(err)
		}
		worldtest.Write(t, string(data), folder, "copied")

		if _, err := m.AfterCopy(t.Context(), join.Game{Held: func() (bool, error) { return false, nil }}); err != nil {
			t.Fatal(err)
		}

		wantJoined(t, jointest.Start(t, world), "Last backup: Dec 22. Offsite copy: Dec 22."+copyOverdue)
	})
}
