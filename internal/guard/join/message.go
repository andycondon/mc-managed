package join

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/status"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Copies says what was last copied offsite, which is nil when there is no copy.
type Copies interface {
	Copied() (*wire.Copied, error)
}

// Message is what the join message is made from.
type Message struct {
	Pack   Pack
	Copies Copies
	At     time.Time // when the message is written
	Limits status.Limits
	// Terrain is what is on record of the terrain's backups, or nil on a server that
	// makes none. Only AfterBackup says anything of it.
	Terrain *status.Terrain
}

// AfterBackup writes what the message says once a backup has ended as run. last is
// the runs from before it, or nil when they couldn't be read, and is not changed.
// The store isn't asked after a good run, nor after one that found it missing or
// found another one, since the run says that already. After any other run it is asked
// for its backups, and a failure to answer while ctx has ended isn't held against it.
// When the record of the copy can't be read, the backup's part is still written and
// the copy's stays as it was. The terrain's warnings are in the backup's part.
func (m Message) AfterBackup(ctx context.Context, run wire.Run, last map[wire.RunKind]wire.Run, store backup.Store, storeID string) error {
	copied, copyErr := m.Copies.Copied()
	now := map[wire.RunKind]wire.Run{}
	maps.Copy(now, last)
	now[wire.RunBackup] = run
	facts := status.Facts{At: m.At, LastRun: now, OffsiteCopy: copied, Terrain: m.Terrain}
	switch {
	case run.Outcome == wire.OutcomeDone:
		// A good backup may add none to an unchanged world, and has just proved the store.
		facts.Snapshots = []wire.Snapshot{{ID: run.Backup, Time: run.At}}
	case run.Failure == wire.FailureNoStore || run.Failure == wire.FailureWrongStore:
		facts.StoreErr = status.ErrStoreNotAsked // why the run failed says it already
	default:
		facts.Snapshots, facts.StoreErr = status.Backups(ctx, store, storeID, backup.WorldStoreSetting)
		if facts.StoreErr != nil && ctx.Err() != nil {
			facts.StoreErr = status.ErrStoreNotAsked // the job is being stopped, which is no fault of the store
		}
	}
	warnings := status.Report(facts, m.Limits).Warnings

	err := m.Pack.WriteBackup(LastGood(run, last[wire.RunBackup]), warnings)
	if copyErr != nil {
		err = errors.Join(err, copyErr) // the copy's date stays as it was
	} else {
		err = errors.Join(err, m.Pack.WriteCopy(copied, warnings))
	}
	if err != nil {
		return fmt.Errorf("the join message couldn't be written, so players see older dates until the next good backup: %w", err)
	}
	return nil
}

// Game is the game as AfterCopy asks about it.
type Game struct {
	Held func() (bool, error)            // whether something holds the world's lock
	Ping func(ctx context.Context) error // asks the game for an answer
	Ask  func(ctx context.Context, command string) (string, error)
}

// AfterCopy writes what the message says once the newest offsite copy has been
// recorded, and tells a running game of it. says is the line for the job's log. With
// no message in the world, nothing is written: the next backup makes it.
func (m Message) AfterCopy(ctx context.Context, game Game) (says string, err error) {
	copied, err := m.Copies.Copied()
	if err != nil {
		return "", err
	}
	if copied == nil {
		return "", errors.New("there is no record of an offsite copy in the exchange folder: the next one that `mcsctl watch` makes leaves it")
	}
	// Only the warning about the copy is used, since this doesn't look at the backups.
	warnings := status.Report(status.Facts{At: m.At, OffsiteCopy: copied}, m.Limits).Warnings

	written, err := m.Pack.Written()
	if err != nil {
		return "", err
	}
	if !written {
		// The backup job reads the copy's date itself.
		return "There is no join message in the world yet. The next backup writes it, with the offsite copy's date.", nil
	}
	// Written before the game is asked about, so a game that starts in between has it.
	if err := m.Pack.WriteCopy(copied, warnings); err != nil {
		return "", err
	}

	held, err := game.Held()
	if err != nil {
		return "", err
	}
	switch status.Game(held, func() error { return game.Ping(ctx) }) {
	case wire.GameDown:
		return "The join message has the offsite copy's new date from the game's next start.", nil
	case wire.GameSilent:
		return "The game holds its world's lock but doesn't answer, so the join message has the offsite copy's new date from its next start.", nil
	case wire.GameUp:
		if err := Tell(ctx, game.Ask, copied, warnings); err != nil {
			return "", fmt.Errorf("the running game couldn't be told, so its join message has the offsite copy's new date from its next start: %w", err)
		}
		return "The join message has the offsite copy's new date.", nil
	}
	return "", nil
}
