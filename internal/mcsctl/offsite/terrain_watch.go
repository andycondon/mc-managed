package offsite

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// FailedCopy is a try at an offsite copy that failed.
type FailedCopy struct {
	At  time.Time
	Why string // the whole sentence on one line, which says which copy failed
}

// FailedCopies keeps the last try at the terrain's offsite copy, when that failed.
type FailedCopies interface {
	// Last returns the failed try, or nil when there is none.
	Last() (*FailedCopy, error)
	// Keep puts failed in the place of the one kept.
	Keep(failed FailedCopy) error
	// Forget removes the failed try. There need not be one.
	Forget() error
}

// TerrainJob asks the infra repo about the job that backs up the terrain.
type TerrainJob interface {
	// TerrainStore returns what the job is told of its store, when there is a job.
	TerrainStore(ctx context.Context) (TerrainStore, bool, error)
}

// TerrainWatch is the terrain's part of the hourly run: a TerrainRun when the server
// backs up its terrain, and what is remembered of a try that failed.
type TerrainWatch struct {
	Job      TerrainJob
	Unset    error                      // why the settings of the terrain's offsite store won't do, or nil
	StoresAt func(folder string) Stores // the stores, where the host's is in folder there
	Failed   FailedCopies
	Warn     func(text string)
	Run      TerrainRun // all but its Stores, From and LastFailed, which Do sets
}

// Do does the run. Without a job for the terrain there is nothing to copy, and Unset
// doesn't matter.
//
// A failure is kept until a run is well or the job is gone. A run that waits leaves an
// earlier one as it is, also when it couldn't leave the date of a copy on the server,
// which is no failure of the copy. A kept failure that can't be read counts as one, since
// it may be of damage.
func (w TerrainWatch) Do(ctx context.Context) error {
	from, found, err := w.Job.TerrainStore(ctx)
	if err == nil && !found {
		w.forget()
		return nil
	}
	if err == nil {
		err = w.Unset
	}
	well := false
	if err != nil {
		err = fmt.Errorf("the offsite copy of the terrain failed: %w", err)
	} else {
		last, readErr := w.Failed.Last()
		run := w.Run
		run.Stores, run.From, run.LastFailed = w.StoresAt(from.Folder), from, last != nil || readErr != nil
		well, err = run.Do(ctx)
	}
	switch {
	case well:
		w.forget()
	case errors.As(err, new(*DateNotLeft)):
	case err != nil:
		failed := FailedCopy{At: w.Run.Now(), Why: strings.Join(strings.Fields(err.Error()), " ")}
		if keepErr := w.Failed.Keep(failed); keepErr != nil {
			w.Warn(fmt.Sprintf("the failed offsite copy of the terrain wasn't kept for mcsctl status: %v", keepErr))
		}
	}
	return err
}

// forget forgets the failed try, and only warns when it can't.
func (w TerrainWatch) forget() {
	if err := w.Failed.Forget(); err != nil {
		w.Warn(fmt.Sprintf("the failed offsite copy of the terrain is over, but its record couldn't be removed: %v", err))
	}
}
