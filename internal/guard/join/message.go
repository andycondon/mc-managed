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
}

// AfterBackup writes what the message says once a backup has ended as run. last is
// the runs from before it, or nil when they couldn't be read, and is not changed.
// The store is asked only when the run itself doesn't say how it stands. When the
// record of the copy can't be read, the backup's part is still written and the
// copy's stays as it was.
func (m Message) AfterBackup(ctx context.Context, run wire.Run, last map[wire.RunKind]wire.Run, store backup.Store, storeID string) error {
	copied, copyErr := m.Copies.Copied()
	now := map[wire.RunKind]wire.Run{}
	maps.Copy(now, last)
	now[wire.RunBackup] = run
	facts := status.Facts{At: m.At, LastRun: now, OffsiteCopy: copied}
	switch {
	case run.Outcome == wire.OutcomeDone:
		// A good backup may add none to an unchanged world, and has just proved the store.
		facts.Snapshots = []wire.Snapshot{{ID: run.Backup, Time: run.At}}
	case run.Failure == wire.FailureNoStore || run.Failure == wire.FailureWrongStore:
		facts.StoreErr = status.ErrStoreNotAsked // why the run failed says it already
	default:
		facts.Snapshots, facts.StoreErr = status.Backups(ctx, store, storeID)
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
