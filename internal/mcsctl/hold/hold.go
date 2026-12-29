// Package hold does a release or an undo that the owner has agreed to: it holds the
// game and has the job run on the host, and from how that went it decides what is
// committed, and whether the game stays held.
//
// Before that, it plans the release or the undo that the owner is asked about, and decides
// what the work asks of its job, what it pins and what it puts back when it isn't done, and
// whether an undo finishes an earlier one or is a new one.
// It says what the owner does next when a release can't go ahead, and warns of packs with
// no set, in other words while the game is held. It also decides whether a command may
// act on the host now, a backup and the hourly watch included.
package hold

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Repo is the infra repo, as whoever holds the game asks it.
type Repo interface {
	// Held says whether the game is held, as last committed.
	Held(ctx context.Context) (bool, error)
	// Hold commits and pushes a hold of the game, with its job asked for ask, in one
	// commit with that message. The game may be held already, for an earlier
	// attempt. After an error nothing has changed, unless the error is
	// ErrCommitLeft. A PushError and an ErrBehind are as Lift's.
	Hold(ctx context.Context, message string, ask Ask) error
	// Lift commits and pushes the lifting of the hold, in one commit with that
	// message. The same commit pins the release pin; nil leaves the current
	// release. After an error the game is still
	// held. It is ErrCommitLeft when the commit may be there still, for the next
	// commit's push to take along, and has a PushError in it when the commit may
	// have been pushed all the same. ErrBehind in it says that the push was
	// refused, so nothing was pushed.
	Lift(ctx context.Context, message string, pin *release.Release) error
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

// Ask is what a hold asks of the job that it holds the game for.
type Ask struct {
	Job           wire.RunKind     // RunProtect for a release, RunUndo for an undo
	For           string           // the new release's ID, or the undo's
	Minecraft     wire.GameVersion // of the new release; zero for an undo
	AcceptCutStop bool             // whether a release goes ahead though the game's stop is cut short
	To            string           // the ID of the release that an undo goes back to
}

// Work is a release or an undo that has the game held.
type Work struct {
	Ask                      // what the hold asks of the job
	Command string           // what the owner ran, such as "mcsctl release 1.21.11"
	Resumed bool             // whether the job may have been started for it already, as by an earlier run of the command
	Pin     *release.Release // the release to pin, once the job succeeded
	World   WorldBefore      // what is known of the world before the work; WorldDue for an undo
	// Back is the current release with the mods that it was made with, to pin when
	// the current release comes back. It is nil when the mods weren't edited.
	Back *release.Release
}

// WorldBefore is what is known, before a release, of whether the server has a world.
type WorldBefore int

const (
	WorldDue     WorldBefore = iota // there should be one, and no report says otherwise
	WorldNotDue                     // it is the server's first release, so having none is right
	WorldNotSeen                    // there should be one, but the newest report has none that can be read
)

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

// Error leaves out what to do about a world that is missing or can't be read, since
// heldOver says that.
func (e JobError) Error() string {
	if e.Failure == wire.FailureUnknown || e.Failure == wire.FailureNoWorld {
		return e.how + ": " + job.What(e.Failure)
	}
	return e.how + ": " + job.Why(e.Failure)
}

// StillHeldError is Finish's error, and Do's, when the game stays held. Until the hold
// is lifted, only the same command goes ahead. When a release found the world
// missing, or couldn't read it, or the host's report has none, it says what to do about
// the world before that.
type StillHeldError struct {
	why     error
	command string // what the owner ran
	first   string // what to do, in words that lead up to the command; empty when running it is all
}

func (e StillHeldError) Error() string {
	if e.first != "" { // it names the runbook
		return fmt.Sprintf("%v\nThe game stays held. %s `%s` again to finish it", e.why, e.first, e.command)
	}
	return fmt.Sprintf("%v\nThe game stays held. Run `%s` again to finish it. Before you lift the hold by hand, see %s", e.why, e.command, runbook.StuckHold)
}

// Unwrap returns why the game stays held.
func (e StillHeldError) Unwrap() error { return e.why }

// applyLimit is how long to wait, between tries, for the host to apply the hold.
// It is longer than the game's whole stop can take.
const applyLimit = 30 * time.Minute

// lostTries is how many tries in a row may end with nobody able to say how the job
// went. A job can run again for the same work, so one lost connection ends nothing.
const lostTries = 3

// progress is how far one run of the job got the work.
type progress int

const (
	succeeded progress = iota // the job did this work
	notYet                    // the host hasn't applied the hold yet, so it has to run again
	lost                      // nobody can say how it went, but it can run again
	over                      // it can't do the work
)

// world is what is known of the world after a run of the job, for whether the current
// release may start on it.
type world int

const (
	fit        world = iota // nothing is known against it
	unseen                  // the report has no version of a world, and the job didn't say why
	unreadable              // a release couldn't tell which Minecraft saved it
	missing                 // a release found none
	changed                 // an earlier undo has put another in its place
	inDoubt                 // it may not be as it was, or nobody can know
)

// first is what the owner does about the world before the same command goes ahead, in
// words that lead up to it, or "" when running the command is all.
func (is world) first() string {
	switch is {
	case unreadable:
		return "Look at the world before the game starts on it, as " + runbook.StuckHold + " says. Once it can be read, run"
	case missing:
		return "Put the world back before the game starts, or it makes a new one in its place: " + runbook.StuckHold + " says how. Then run"
	case unseen:
		return "Put the world back, or look at it, before the game starts on it or makes a new one: " + runbook.StuckHold + " says how. Then run"
	}
	return ""
}

// finding is what one run of the job says of the work and of the world. What that means
// for the game is giveUp's to decide.
type finding struct {
	work     progress
	world    world
	answered bool  // the job left a record of this run
	why      error // what kept it from succeeding, or nil
}

// remember returns the finding against the world that still counts after next, or the zero
// one. A job can refuse before it looks at the world, so only an answer with a report that
// has a world takes an earlier refusal back. Nothing takes back that an undo has changed
// the world.
func (f finding) remember(next finding) finding {
	switch {
	case next.world == unreadable || next.world == missing || next.world == changed:
		return next
	case f.world == changed:
		return f
	case next.world == unseen && f.world == fit:
		return next
	case next.answered && next.world == fit:
		return finding{}
	}
	return f
}

// Finish runs the job until it has done w, then commits w's pins with the hold
// lifted. When the job can't do it, giveUp says whether the current release comes
// back or the game stays held. The game also stays held when ctx ends. The same
// command then finishes the work. Unless w is committed, Finish returns an error that
// says why, and whether the game is held.
func (f Finisher) Finish(ctx context.Context, w Work) error {
	inARow := 0        // how many tries were lost
	var before finding // against the world, from this run of the job or an earlier one
	if w.World == WorldNotSeen {
		before = finding{world: unseen, why: errors.New("the host said that there is no world, or that it can't be read")}
	}
	// Only the waits count, so an earlier attempt's long backup uses up none of
	// the limit, nor does a machine that slept.
	for waited := time.Duration(0); ; waited += f.Poll {
		found := f.try(ctx, w)
		before = before.remember(found)
		if found.work == lost {
			inARow++
			w.Resumed = true // the lost job may have started
		} else {
			inARow = 0
		}
		late := found.work == notYet && waited >= applyLimit
		if late {
			found.why = fmt.Errorf("the hold wasn't applied in time: %w", found.why)
		}
		switch {
		case found.work == succeeded:
			return f.commit(ctx, w)
		case found.work == over || late || inARow == lostTries:
			return f.giveUp(ctx, w, found, before)
		}
		select {
		case <-ctx.Done():
			return stillHeld(w, errStopped)
		case <-time.After(f.Poll):
		}
	}
}

// giveUp ends work that the job can't do. The current release comes back, unless
// something is known against the world it would start on: then the game stays held. last
// is what the last run of the job found, and before is what still counts against the
// world. What last knows of the world comes first, but a job that left no record knows
// less than an earlier refusal.
func (f Finisher) giveUp(ctx context.Context, w Work, last, before finding) error {
	switch last.world {
	case inDoubt:
		return stillHeld(w, last.why)
	case unreadable, missing:
		return heldOver(w, last.world, last.why)
	}
	switch before.world {
	case changed:
		return stillHeld(w, fmt.Errorf("%w\nAn earlier undo has already changed the world, so the current release must not start on it", last.why))
	case unreadable, missing, unseen:
		if last.world == unseen && before.world == unseen { // last says it itself
			return heldOver(w, unseen, last.why)
		}
		return heldOver(w, before.world, fmt.Errorf("%w\nBefore that, %w", last.why, before.why))
	}
	return f.bringBack(ctx, w, last.why)
}

// errStopped is why the game stays held when ctx ends.
var errStopped = errors.New("mcsctl was stopped before the job was done")

// try runs the job once.
func (f Finisher) try(ctx context.Context, w Work) finding {
	name := "the protected backup"
	if w.Job == wire.RunUndo {
		name = "the undo"
	}
	name += " on " + f.HostName

	ended, err := f.Host.RunJob(ctx, w.Job)
	switch {
	case ctx.Err() != nil:
		return finding{work: over, world: inDoubt, why: errStopped}
	case errors.Is(err, job.ErrUnknown):
		return finding{work: lost, world: inDoubt, why: fmt.Errorf("it isn't known how %s went: %w", name, err)}
	case err != nil && w.Job == wire.RunUndo && w.Resumed: // an earlier run of the job may have stopped part way
		return finding{work: over, world: inDoubt, why: fmt.Errorf("%s didn't start again: %w", name, err)}
	case err != nil:
		return finding{work: over, why: fmt.Errorf("%s didn't start: %w", name, err)}
	}
	found := w.judge(ended)
	// The job checks its store before the world, so it can refuse over a missing world
	// without a word of it. The report is from after the job.
	if w.Job == wire.RunProtect && w.World != WorldNotDue && found.work != succeeded && found.world == fit && ended.Status.World.Version == nil {
		found.world = unseen
		found.why = fmt.Errorf("%w\nThe host also says that there is no world, or that it can't be read", found.why)
	}
	if found.why != nil {
		found.why = fmt.Errorf("%s %w", name, found.why)
	}
	return found
}

// judge says what a job that is over found. Its why is to follow the job's name. Only an
// undo changes the world, so nothing that a release's job does leaves it in doubt.
func (w Work) judge(ended job.Ended) finding {
	run, answered := ended.Run(w.Job)
	found := func(work progress, is world, why error) finding { return finding{work, is, answered, why} }
	left, earlier := fit, fit // the world after a job that didn't end well, and after one that did an earlier attempt's work
	if w.Job == wire.RunUndo {
		left, earlier = inDoubt, changed
	}
	refusedOver := w.refusedOver(run)
	switch {
	case !answered && w.Job == wire.RunProtect && ended.Status.World.Version == nil:
		return found(over, unseen, errors.New("left no record of how it went, and there is no world, or it can't be read: Doco-CD's log may say why, and `sudo docker compose -p doco-cd logs` there shows it"))
	case !answered:
		return found(over, left, errors.New("left no record of how it went: Doco-CD's log may say why, and `sudo docker compose -p doco-cd logs` there shows it"))
	case run.Outcome == wire.OutcomeFailed && w.Job == wire.RunUndo: // whichever undo it was for
		return found(over, inDoubt, JobError{run.Failure, "failed part way"})
	case run.Failure == wire.FailureNotAsked || run.Failure == wire.FailureRunning:
		return found(notYet, fit, JobError{run.Failure, "refused"})
	case run.For != w.For && run.Outcome == wire.OutcomeDone:
		return found(notYet, earlier, errors.New("ran for an earlier attempt"))
	case run.For != w.For && run.For != "" && refusedOver != fit:
		return found(notYet, refusedOver, JobError{run.Failure, "ran for an earlier attempt, and refused"})
	case run.For != w.For && run.For != "":
		return found(notYet, fit, errors.New("ran for an earlier attempt"))
	case run.Outcome == wire.OutcomeRefused:
		return found(over, refusedOver, JobError{run.Failure, "refused"})
	case run.Outcome != wire.OutcomeDone:
		return found(over, left, JobError{run.Failure, "failed"})
	case !ended.Succeeded:
		return found(over, left, errors.New("is done, but Doco-CD there says that the job failed: Doco-CD's log says why, and `sudo docker compose -p doco-cd logs` there shows it"))
	}
	return found(succeeded, fit, nil)
}

// refusedOver returns what a release's job found wrong with the world when it refused for
// that, or fit when run is anything else.
func (w Work) refusedOver(run wire.Run) world {
	if w.Job != wire.RunProtect || run.Outcome != wire.OutcomeRefused {
		return fit
	}
	switch run.Failure {
	case wire.FailureUnknown:
		return unreadable
	case wire.FailureNoWorld:
		return missing
	}
	return fit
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

// bringBack lifts the hold on the current release, with w.Back's edit in the same
// commit, and returns why with what came of that.
func (f Finisher) bringBack(ctx context.Context, w Work, why error) error {
	if ctx.Err() != nil {
		return stillHeld(w, why)
	}
	if err := f.Repo.Lift(ctx, w.Command+": not done, so the current release comes back", w.Back); err != nil {
		return stillHeld(w, fmt.Errorf("%w\nThe current release couldn't be brought back: %w", why, err))
	}
	back := fmt.Errorf("%w\nThe hold is lifted, so the current release comes back by itself", why)
	if w.Back != nil {
		return fmt.Errorf("%w\nYour edit of the mods was taken back with the hold: make it again in the infra repo, and commit it, before you run a release for it", back)
	}
	return back
}

func stillHeld(w Work, why error) error { return StillHeldError{why: why, command: w.Command} }

// heldOver is the error for a game that stays held, with what the owner does about the
// world first.
func heldOver(w Work, is world, why error) error {
	return StillHeldError{why: why, command: w.Command, first: is.first()}
}
