package backup

import (
	"errors"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/wire"
)

// Runs keeps how the last run of each job ended.
type Runs interface {
	// Record makes run the last one of its kind.
	Record(kind wire.RunKind, run wire.Run) error
}

// Attempt is one run of a job that keeps a record.
type Attempt struct {
	Kind  wire.RunKind
	For   string // the release or the undo it is for, or ""
	Began time.Time
}

// Record has runs keep how the work ended: with err, or well when err is nil, and with
// saved as the backup it made or used. It returns that run, and err joined with why the
// run couldn't be recorded. The run says how the work ended even when only the
// recording failed.
func (a Attempt) Record(runs Runs, saved Saved, err error) (wire.Run, error) {
	run := Ended(a.Began, saved, err)
	run.For = a.For
	if recordErr := runs.Record(a.Kind, run); recordErr != nil {
		what := "backup" // protect takes a backup too
		if a.Kind == wire.RunUndo {
			what = "undo"
		}
		err = errors.Join(err, fmt.Errorf("how this %s ended couldn't be recorded: %w", what, recordErr))
	}
	return run, err
}

// SavedWorld says whether run, of the backup job, saved the world, though what the job
// does for the store after that may have failed. A backup in a store that was found
// damaged isn't counted on.
func SavedWorld(run wire.Run) bool {
	return run.Outcome == wire.OutcomeDone || run.Failure == wire.FailureOther && run.Backup != ""
}

// Failed is what the job fails with, or nil when err is nil: a refusal when run was
// refused, and a failure otherwise. It is apart from Record because the backup job
// writes the join message between them, and a failure to do that is joined to err.
func (a Attempt) Failed(run wire.Run, err error) error {
	if err == nil {
		return nil
	}
	job := string(a.Kind)
	if a.Kind == wire.RunBackup {
		job = "the backup"
		if run.Outcome == wire.OutcomeFailed && SavedWorld(run) {
			job = "what follows the backup"
		}
	}
	if run.Outcome == wire.OutcomeRefused {
		return fmt.Errorf("%s refused: %w", job, err)
	}
	return fmt.Errorf("%s failed: %w", job, err)
}
