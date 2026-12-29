package join_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/join"
	"github.com/andycondon/mc-managed/internal/guard/join/jointest"
	"github.com/andycondon/mc-managed/internal/guard/status"
	"github.com/andycondon/mc-managed/internal/wire"
)

// december returns noon UTC on a day of December 2026.
func december(day int) time.Time { return time.Date(2026, 12, day, 12, 0, 0, 0, time.UTC) }

// copyOf returns an offsite copy made on a day of December.
func copyOf(day int) *wire.Copied { return &wire.Copied{At: december(day)} }

// warningsAt returns the report's warnings on a day of December, with the last good
// backup and the newest offsite copy, and how the last backup ended.
func warningsAt(day, good int, copied *wire.Copied, last wire.Run) []wire.Warning {
	facts := status.Facts{At: december(day), OffsiteCopy: copied, LastRun: map[wire.RunKind]wire.Run{wire.RunBackup: last}}
	if good != 0 {
		facts.Snapshots = []wire.Snapshot{{Time: december(good)}}
	}
	return status.Report(facts, status.Limits{Backup: 36 * time.Hour, Copy: 72 * time.Hour}).Warnings
}

var (
	done    = wire.Run{Outcome: wire.OutcomeDone}
	damaged = wire.Run{Outcome: wire.OutcomeFailed, Failure: wire.FailureDamaged}
)

func writeBackup(t *testing.T, pack join.Pack, good time.Time, warnings []wire.Warning) {
	t.Helper()
	if err := pack.WriteBackup(good, warnings); err != nil {
		t.Fatal(err)
	}
}

func writeCopy(t *testing.T, pack join.Pack, copied *wire.Copied, warnings []wire.Warning) {
	t.Helper()
	if err := pack.WriteCopy(copied, warnings); err != nil {
		t.Fatal(err)
	}
}

func wantJoined(t *testing.T, game *jointest.Game, want string) {
	t.Helper()
	if got := game.Joined(t); got != want {
		t.Errorf("a player who joins is shown %q, want %q", got, want)
	}
}

func TestAPlayerSeesTheDatesAndEachWarning(t *testing.T) {
	for _, test := range []struct {
		name   string
		copied *wire.Copied
		want   string
	}{
		{"after a good backup", copyOf(21), "Last backup: Dec 22. Offsite copy: Dec 21."},
		{"the newest offsite copy is too old", copyOf(18), "Last backup: Dec 22. Offsite copy: Dec 18. The newest offsite copy is too old."},
		{"there has never been an offsite copy", nil, "Last backup: Dec 22. Offsite copy: none."},
	} {
		t.Run(test.name, func(t *testing.T) {
			world := t.TempDir()
			pack := join.In(world)
			warnings := warningsAt(22, 22, test.copied, done)
			writeBackup(t, pack, december(22), warnings)
			writeCopy(t, pack, test.copied, warnings)
			wantJoined(t, jointest.Start(t, world), test.want)
		})
	}
}

func TestSeveralWarningsFollowTheDatesAsSentences(t *testing.T) {
	world := t.TempDir()
	pack := join.In(world)
	warnings := warningsAt(26, 20, copyOf(18), damaged)
	writeBackup(t, pack, december(20), warnings)
	writeCopy(t, pack, copyOf(18), warnings)
	wantJoined(t, jointest.Start(t, world), "Last backup: Dec 20. Offsite copy: Dec 18. The last backup failed: the backup store is damaged. The newest backup is too old. The newest offsite copy is too old.")
}

func TestTheLastGoodBackupIsThisOneOrTheOneBefore(t *testing.T) {
	ended := func(day int, outcome wire.Outcome) wire.Run { return wire.Run{At: december(day), Outcome: outcome} }
	for _, test := range []struct {
		name        string
		run, before wire.Run
		want        time.Time
	}{
		{"both are good", ended(22, wire.OutcomeDone), ended(21, wire.OutcomeDone), december(22)},
		{"this one failed", ended(22, wire.OutcomeFailed), ended(21, wire.OutcomeDone), december(21)},
		{"this one saved the world, and what follows it failed", wire.Run{At: december(22), Outcome: wire.OutcomeFailed, Failure: wire.FailureOther, Backup: "tonight"}, ended(21, wire.OutcomeDone), december(22)},
		{"the one before did", ended(22, wire.OutcomeFailed), wire.Run{At: december(21), Outcome: wire.OutcomeFailed, Failure: wire.FailureOther, Backup: "earlier"}, december(21)},
		{"this one found damage", wire.Run{At: december(22), Outcome: wire.OutcomeFailed, Failure: wire.FailureDamaged, Backup: "tonight"}, ended(21, wire.OutcomeDone), december(21)},
		{"this one refused", ended(22, wire.OutcomeRefused), ended(21, wire.OutcomeDone), december(21)},
		{"neither is good", ended(22, wire.OutcomeFailed), ended(21, wire.OutcomeRefused), time.Time{}},
		{"this one failed and is the first", ended(22, wire.OutcomeFailed), wire.Run{}, time.Time{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := join.LastGood(test.run, test.before); !got.Equal(test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestAFailedBackupKeepsTheDateOfTheLastGoodOne(t *testing.T) {
	t.Run("after a good one", func(t *testing.T) {
		world := t.TempDir()
		pack := join.In(world)
		writeBackup(t, pack, december(20), warningsAt(20, 20, copyOf(21), done))
		writeCopy(t, pack, copyOf(21), nil)
		for range 2 { // the second reads what the first kept
			writeBackup(t, pack, time.Time{}, warningsAt(21, 20, copyOf(21), damaged))
		}
		wantJoined(t, jointest.Start(t, world), "Last backup: Dec 20. Offsite copy: Dec 21. The last backup failed: the backup store is damaged.")
	})
	t.Run("with no earlier message", func(t *testing.T) {
		world := t.TempDir()
		pack := join.In(world)
		writeBackup(t, pack, time.Time{}, warningsAt(21, 20, copyOf(21), damaged))
		writeCopy(t, pack, copyOf(21), nil)
		wantJoined(t, jointest.Start(t, world), "Last backup: not known. Offsite copy: Dec 21. The last backup failed: the backup store is damaged.")
	})
}

func TestAnOffsiteCopyShowsWithoutARestartAndAfterOne(t *testing.T) {
	world := t.TempDir()
	pack := join.In(world)
	old := warningsAt(22, 22, copyOf(18), done)
	writeBackup(t, pack, december(22), old)
	writeCopy(t, pack, copyOf(18), old)
	game := jointest.Start(t, world)
	wantJoined(t, game, "Last backup: Dec 22. Offsite copy: Dec 18. The newest offsite copy is too old.")

	fresh := warningsAt(22, 22, copyOf(22), done)
	writeCopy(t, pack, copyOf(22), fresh)
	if err := join.Tell(t.Context(), game.Ask, copyOf(22), fresh); err != nil {
		t.Fatal(err)
	}
	wantJoined(t, game, "Last backup: Dec 22. Offsite copy: Dec 22.")
	game.Restart(t)
	wantJoined(t, game, "Last backup: Dec 22. Offsite copy: Dec 22.")
}

func TestAnOffsiteCopyWhileTheGameIsDownShowsOnceItStarts(t *testing.T) {
	world := t.TempDir()
	pack := join.In(world)
	writeBackup(t, pack, december(22), warningsAt(22, 22, copyOf(21), done))
	writeCopy(t, pack, copyOf(21), nil)
	writeCopy(t, pack, copyOf(22), nil)
	wantJoined(t, jointest.Start(t, world), "Last backup: Dec 22. Offsite copy: Dec 22.")
}

func TestTellFailsWhenTheGameDoesNotTakeTheDate(t *testing.T) {
	gone := errors.New("the console is gone")
	for _, test := range []struct {
		name  string
		reply string
		err   error
		want  string
	}{
		{"it answers something else", "Unknown command", nil, `the game's console answered "Unknown command"`},
		{"it can't be asked", "", gone, gone.Error()},
	} {
		t.Run(test.name, func(t *testing.T) {
			ask := func(context.Context, string) (string, error) { return test.reply, test.err }
			err := join.Tell(t.Context(), ask, copyOf(22), nil)
			if err == nil || err.Error() != test.want {
				t.Errorf("got %v, want %q", err, test.want)
			}
			if test.err != nil && !errors.Is(err, test.err) {
				t.Errorf("got %v, want the error of asking", err)
			}
		})
	}
}

func TestNoWorldIsMadeForTheMessage(t *testing.T) {
	world := filepath.Join(t.TempDir(), "world")
	pack := join.In(world)
	want := "there is no world in " + world + " to put the join message in"
	if err := pack.WriteBackup(december(22), nil); err == nil || err.Error() != want {
		t.Errorf("writing a backup: got %v, want %q", err, want)
	}
	if err := pack.WriteCopy(copyOf(21), nil); err == nil || err.Error() != want {
		t.Errorf("writing a copy: got %v, want %q", err, want)
	}
	if _, err := os.Stat(world); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the world's folder: got %v, want none", err)
	}
}

func TestTheGameMayReadTheMessage(t *testing.T) {
	pack := join.In(t.TempDir())
	writeBackup(t, pack, december(22), nil)
	writeCopy(t, pack, copyOf(21), nil)
	files := 0
	err := filepath.WalkDir(pack.Folder(), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files++
		info, err := entry.Info()
		if err == nil && info.Mode().Perm() != 0o644 {
			t.Errorf("%s has the permissions %o, want 644", path, info.Mode().Perm())
		}
		return err
	})
	if err != nil || files != 5 {
		t.Errorf("got %d files, %v, want 5", files, err)
	}
}

func TestOnlyABackupMakesTheMessage(t *testing.T) {
	world := t.TempDir()
	pack := join.In(world)
	wantWritten := func(want bool) {
		t.Helper()
		if got, err := pack.Written(); err != nil || got != want {
			t.Errorf("Written: got %v, %v, want %v", got, err, want)
		}
	}
	wantWritten(false)
	writeCopy(t, pack, copyOf(21), nil)
	wantWritten(false)
	wantJoined(t, jointest.Start(t, world), "")
	writeBackup(t, pack, december(22), nil)
	wantWritten(true)
}
