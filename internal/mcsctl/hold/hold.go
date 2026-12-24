// Package hold does a release or an undo that the owner has agreed to: it holds the
// game and has the job run on the host, and from how that went it decides what is
// committed, and whether the game stays held.
package hold

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Repo is the infra repo, as whoever holds the game asks it.
type Repo interface {
	// Held says whether the game is held, as last committed.
	Held(ctx context.Context) (bool, error)
	// Hold commits and pushes the game's compose file with the game held and each
	// setting in ask set for the job, in one commit with that message. The game may
	// be held already, for an earlier attempt. After an error the file is as it was,
	// unless the error is ErrCommitLeft. A PushError and an ErrBehind are as Lift's.
	Hold(ctx context.Context, message string, job wire.RunKind, ask map[string]string) error
	// Lift commits and pushes the game's compose file with the hold lifted, in
	// one commit with that message. pin puts another release's pins in the file,
	// in the same commit; nil leaves the current release. After an error the
	// game is still held. It is ErrCommitLeft when the commit may be there still,
	// for the next commit's push to take along, and has a PushError in it when the
	// commit may have been pushed all the same. ErrBehind in it says that the push
	// was refused, so nothing was pushed.
	Lift(ctx context.Context, message string, pin func(compose []byte) ([]byte, error)) error
}

// ErrCommitLeft is in a Repo's error when it couldn't take its commit back.
var ErrCommitLeft = errors.New("the commit may still be in the infra repo's clone, not pushed")

// ErrBehind is in a Repo's error when its push was refused, because the infra repo
// has commits that the clone lacks. Every push is refused until the owner pulls.
var ErrBehind = errors.New("nothing was pushed, because the infra repo has commits that its clone here doesn't: run `git pull` in the clone first")

// PushError is in a Repo's error when the commit was made and its push failed in
// any way but ErrBehind's. A push that lost contact may have arrived all the same.
type PushError struct{ Err error }

func (e PushError) Error() string { return e.Err.Error() }

// Unwrap returns why the push failed.
func (e PushError) Unwrap() error { return e.Err }

// Work is a release or an undo that has the game held.
type Work struct {
	Job     wire.RunKind                         // RunProtect for a release, RunUndo for an undo
	For     string                               // the new release's ID, or the undo's: what the hold tells the job
	Ask     map[string]string                    // the job's settings that the hold sets, For among them
	Command string                               // what the owner ran, such as "mcsctl release 1.21.11"
	Resumed bool                                 // whether the job may have been started for it already, as by an earlier run of the command
	Pin     func(compose []byte) ([]byte, error) // puts the pins to commit in the game's compose file, once the job succeeded
}

// Finisher finishes what has the game held. Finish gives no report back, so a
// caller that keeps the last one gives it a Host that keeps each as it comes.
type Finisher struct {
	Host     job.Host
	HostName string // what messages call the host
	Repo     Repo
	Poll     time.Duration // how often Doco-CD looks for new commits; more than 0
}

// JobError is in Finish's error when mcs-guard itself said why the job refused or
// failed.
type JobError struct {
	Failure wire.Failure
	how     string // such as "refused"
}

func (e JobError) Error() string { return e.how + ": " + job.Why(e.Failure) }

// StillHeldError is Finish's error, and Do's, when the game stays held. Until the hold
// is lifted, only the same command goes ahead.
type StillHeldError struct {
	why     error
	command string // what the owner ran
}

func (e StillHeldError) Error() string {
	return fmt.Sprintf("%v\nThe game stays held. Run `%s` again to finish it", e.why, e.command)
}

// Unwrap returns why the game stays held.
func (e StillHeldError) Unwrap() error { return e.why }

// applyLimit is how long to wait, between tries, for the host to apply the hold.
// It is longer than the game's whole stop can take.
const applyLimit = 30 * time.Minute

// lostTries is how many tries in a row may end with nobody able to say how the job
// went. A job can run again for the same work, so one lost connection ends nothing.
const lostTries = 3

// verdict is what one run of the job means for the work.
type verdict int

const (
	succeeded   verdict = iota // it did this work
	tooEarly                   // the host hasn't applied the hold yet
	earlierUndo                // the same, and the job did an earlier undo, so the world has changed
	lost                       // nobody can say how it went, but it can run again
	untouched                  // it can't do the work, and it left the world as it was
	unsure                     // the world may not be as it was, or mcsctl was stopped
)

// Finish runs the job until it has done w, then commits w's pins with the hold
// lifted. When the job can't do it and the world is untouched, the current
// release comes back. When nobody can know that the world is safe, or ctx ends,
// the game stays held, and the same command finishes the work. Unless w is
// committed, it returns an error that says why, and which of the two happened.
func (f Finisher) Finish(ctx context.Context, w Work) error {
	inARow, changed := 0, false // how many tries were lost, and whether an earlier undo changed the world
	// Only the waits count, so an earlier attempt's long backup uses up none of
	// the limit, nor does a machine that slept.
	for waited := time.Duration(0); ; waited += f.Poll {
		got, why := f.try(ctx, w)
		if got == lost {
			inARow++
			w.Resumed = true // the lost job may have started
		} else {
			inARow = 0
		}
		changed = changed || got == earlierUndo
		late := waited >= applyLimit && (got == tooEarly || got == earlierUndo)
		if late {
			why = fmt.Errorf("the hold wasn't applied in time: %w", why)
		}
		switch {
		case got == succeeded:
			return f.commit(ctx, w)
		case got == unsure || inARow == lostTries:
			return stillHeld(w, why)
		case (got == untouched || late) && changed:
			return stillHeld(w, fmt.Errorf("%w\nAn earlier undo has already changed the world, so the current release must not start on it", why))
		case got == untouched || late:
			return f.bringBack(ctx, w, why)
		}
		select {
		case <-ctx.Done():
			return stillHeld(w, errStopped)
		case <-time.After(f.Poll):
		}
	}
}

// errStopped is why the game stays held when ctx ends.
var errStopped = errors.New("mcsctl was stopped before the job was done")

// try runs the job once. why says what kept it from succeeding.
func (f Finisher) try(ctx context.Context, w Work) (got verdict, why error) {
	name := "the protected backup"
	if w.Job == wire.RunUndo {
		name = "the undo"
	}
	name += " on " + f.HostName

	ended, err := f.Host.RunJob(ctx, w.Job)
	switch {
	case ctx.Err() != nil:
		return unsure, errStopped
	case errors.Is(err, job.ErrUnknown):
		return lost, fmt.Errorf("it isn't known how %s went: %w", name, err)
	case err != nil && w.Job == wire.RunUndo && w.Resumed: // an earlier run of the job may have stopped part way
		return unsure, fmt.Errorf("%s didn't start again: %w", name, err)
	case err != nil:
		return untouched, fmt.Errorf("%s didn't start: %w", name, err)
	}
	if got, why = w.judge(ended); why != nil {
		why = fmt.Errorf("%s %w", name, why)
	}
	return got, why
}

// judge says what a job that is over means for w. why, to follow the job's name,
// is how it went when it didn't succeed. Only an undo changes the world, so nothing
// that a protect does leaves it in doubt.
func (w Work) judge(ended job.Ended) (got verdict, why error) {
	inDoubt, earlier := untouched, tooEarly
	if w.Job == wire.RunUndo {
		inDoubt, earlier = unsure, earlierUndo
	}
	run, ok := ended.Run(w.Job)
	switch {
	case !ok:
		return inDoubt, errors.New("left no record of how it went: Doco-CD's log there may say why")
	case run.Outcome == wire.OutcomeFailed && w.Job == wire.RunUndo: // whichever undo it was for
		return unsure, JobError{run.Failure, "failed part way"}
	case run.Failure == wire.FailureNotAsked || run.Failure == wire.FailureRunning:
		return tooEarly, JobError{run.Failure, "refused"}
	case run.For != w.For && run.Outcome == wire.OutcomeDone:
		return earlier, errors.New("ran for an earlier attempt")
	case run.For != w.For && run.For != "":
		return tooEarly, errors.New("ran for an earlier attempt")
	case run.Outcome == wire.OutcomeRefused:
		return untouched, JobError{run.Failure, "refused"}
	case run.Outcome != wire.OutcomeDone:
		return inDoubt, JobError{run.Failure, "failed"}
	case !ended.Succeeded:
		return inDoubt, errors.New("is done, but Doco-CD there says that the job failed: its log says why")
	}
	return succeeded, nil
}

// commit commits w's pins with the hold lifted.
func (f Finisher) commit(ctx context.Context, w Work) error {
	err := f.Repo.Lift(ctx, w.Command+": done, with the hold lifted", w.Pin)
	switch {
	case err == nil:
		return nil
	case w.Job == wire.RunUndo: // the world is the old release's now, so the current one must not start on it
		return stillHeld(w, fmt.Errorf("the undo on %s is done, but it couldn't be committed: %w", f.HostName, err))
	}
	why := fmt.Errorf("the protected backup on %s is done, but the release couldn't be committed: %w", f.HostName, err)
	if errors.Is(err, ErrCommitLeft) { // a second Lift would push the new release, not the current one
		return stillHeld(w, why)
	}
	return f.bringBack(ctx, w, why)
}

// bringBack lifts the hold on the current release, and returns why with what
// came of that.
func (f Finisher) bringBack(ctx context.Context, w Work, why error) error {
	if ctx.Err() != nil {
		return stillHeld(w, why)
	}
	if err := f.Repo.Lift(ctx, w.Command+": not done, so the current release comes back", nil); err != nil {
		return stillHeld(w, fmt.Errorf("%w\nThe current release couldn't be brought back: %w", why, err))
	}
	return fmt.Errorf("%w\nThe hold is lifted, so the current release comes back by itself", why)
}

func stillHeld(w Work, why error) error { return StillHeldError{why, w.Command} }
