package hold

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Worker does a whole release or undo that the owner has agreed to, from the hold
// until the game is up again.
type Worker struct {
	Finisher
	Game report.Host       // says whether the game is up
	Say  func(line string) // tells the owner what is happening
}

// How long to wait for the game to be up.
const (
	startLimit  = 15 * time.Minute // before a hold: a stop that comes while the game starts can be lost. A game that keeps crashing is never up, and a fix has to reach it.
	returnLimit = 40 * time.Minute // after a release: longer than a deploy may take on the host
)

// Do holds the game for w, has w's job run and commits w, as Finish does, then
// waits until the game is up. It waits for a game that is still starting before it
// holds it. When the game is held already, by an earlier run of the same command,
// it takes over that hold. It returns nil once w is committed and the game is up.
func (k Worker) Do(ctx context.Context, w Work) error {
	held, err := k.Repo.Held(ctx)
	if err != nil {
		return fmt.Errorf("nothing was committed: %w", err)
	}
	if !held {
		// Not up in time is no error: the hold goes ahead all the same.
		if _, err := k.waitUp(ctx, startLimit, "Waiting for the game to be up before it is held, for up to 15 minutes."); ctx.Err() != nil || errors.Is(err, report.ErrUnreached) {
			return fmt.Errorf("nothing was committed, and the game isn't held: %w", err)
		}
	}
	w.Resumed = w.Resumed || held
	k.Say("Holding the game. If anyone is on, it warns them before it stops, so this can take a while.")
	if err := k.Repo.Hold(ctx, w.Command+": hold the game for "+w.For, w.Job, w.Ask); err != nil {
		return notHeld(w, err, held)
	}
	if err := k.Finish(ctx, w); err != nil {
		return err
	}
	if up, err := k.waitUp(ctx, returnLimit, "Committed. Waiting for the game to be up."); !up {
		return fmt.Errorf("`%s` is committed, but the game isn't known to be up: %w\n`mcsctl status` shows how it is. If it stays down, see %s", w.Command, err, runbook.CrashingGame)
	}
	return nil
}

// notHeld returns the error for a hold that failed with why. held says whether the
// game was held before it.
func notHeld(w Work, why error, held bool) error {
	pushed := errors.As(why, new(PushError)) // perhaps
	switch {
	case held && pushed: // or the next push is refused, when this one arrived
		return stillHeld(w, fmt.Errorf("%w\nIt may have been pushed all the same, so run `git pull` in the infra repo's clone first", why))
	case held:
		return stillHeld(w, why)
	case errors.Is(why, ErrCommitLeft):
		return fmt.Errorf("%w\nThe hold may be in that commit, so the game may stop later. Run `%s` again: it pushes the hold, and goes on from there", why, w.Command)
	case pushed:
		return fmt.Errorf("it isn't known whether the game is held: %w\nThe hold may have reached the host all the same. If the game stops, run `git pull` in the infra repo's clone, then `%s` again", why, w.Command)
	}
	return fmt.Errorf("nothing was committed, and the game isn't held: %w", why)
}

// errNotUp is waitUp's error for a game that didn't come up in time.
var errNotUp = errors.New("it wasn't up in time")

// waitUp waits until the game is up. It says waiting when the game isn't up at
// once. When it gives up, the error is why the host gave no answer the last time,
// if it gave none. A job or a deploy can keep the host from answering for a while,
// so that alone doesn't end the wait.
func (k Worker) waitUp(ctx context.Context, limit time.Duration, waiting string) (up bool, err error) {
	for began := time.Now(); ; {
		job, status, err := k.Game.Ask(ctx)
		switch {
		case ctx.Err() != nil:
			return false, errors.New("mcsctl was stopped")
		case err == nil && job == "" && status.Game == wire.GameUp:
			return true, nil
		case time.Since(began) >= limit && err != nil:
			return false, err
		case time.Since(began) >= limit:
			return false, errNotUp
		}
		if waiting != "" {
			k.Say(waiting)
			waiting = ""
		}
		select {
		case <-ctx.Done():
		case <-time.After(k.Poll):
		}
	}
}
