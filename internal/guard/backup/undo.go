package backup

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/andycondon/mc-managed/internal/wire"
)

// Swap is the folders of one undo, which puts a restored copy in the world's place.
type Swap interface {
	// Copy returns the folder that the backup is restored into.
	Copy() string
	// Finish ends a swap that was cut off. done is false when the swap never began.
	Finish() (done bool, err error)
	// Discard removes the copy. It is no error when there is none.
	Discard() error
	// Swap moves the world aside and the copy into its place.
	Swap() error
}

// Undo is the undo job: it puts the protected backup of a release in the world's place
// and keeps the world it replaces.
type Undo struct {
	World       World
	Store       Store
	StoreID     string                // the ID the store must have
	FreeDisk    func() (int64, error) // the room left on the world's disk, in bytes
	MinFreeDisk int64                 // the room the restored copy must leave, in bytes
	Swap        Swap
	ID          string   // this undo's ID, or "" when none is asked for
	To          string   // the release to go back to
	Last        wire.Run // how the last undo ended
}

// Undone is what the undo job did.
type Undone struct {
	Backup  string // the ID of the backup it chose, or "" when it chose none
	Already bool   // the last run had done this undo, so nothing was changed
}

// Run undoes. A swap that was cut off is finished before anything that can refuse,
// since until then there may be no world in place. It doesn't ask how the last stop
// ended: the world it replaces is kept as it is. The backup it returns is there even
// when what came after choosing it failed.
func (u Undo) Run(ctx context.Context) (Undone, error) {
	if u.ID == "" {
		return Undone{}, refuse(wire.FailureNotAsked, "nothing was asked for: no undo is set, which `mcsctl undo` does")
	}
	if u.Last.For == u.ID && u.Last.Outcome == wire.OutcomeDone {
		return Undone{Backup: u.Last.Backup, Already: true}, nil
	}
	done, err := u.Swap.Finish()
	if err != nil {
		return Undone{}, undoFailed(err)
	}
	if done {
		return Undone{}, nil
	}
	unlock, err := lockWorld(ctx, u.Store, u.StoreID, WorldStoreSetting, u.World)
	if err != nil {
		return Undone{}, err
	}
	defer unlock()
	id, err := u.choose(ctx)
	if err != nil {
		return Undone{}, err
	}
	return Undone{Backup: id}, u.putBack(ctx, id)
}

// choose returns the ID of the newest protected backup of the release to go back to.
func (u Undo) choose(ctx context.Context) (string, error) {
	all, err := u.Store.Snapshots(ctx)
	if err != nil {
		return "", err
	}
	for _, b := range slices.Backward(all) {
		if b.Protected && b.Release == u.To {
			return b.ID, nil
		}
	}
	return "", refuse(wire.FailureNothingToUndo, "there is nothing to undo: the store has no protected backup of the release %s. Name another release to `mcsctl undo`, or restore a backup", u.To)
}

// putBack restores the backup beside the world, when there is room, and then swaps the
// two.
func (u Undo) putBack(ctx context.Context, id string) error {
	// An unfinished copy goes first, so that it doesn't count against the room.
	if err := u.Swap.Discard(); err != nil {
		return undoFailed(err)
	}
	free, err := u.FreeDisk()
	if err != nil {
		return err
	}
	needs, err := u.Store.Size(ctx, id)
	if err != nil {
		return u.damaged(ctx, err)
	}
	if err := checkRoom(free, needs, u.MinFreeDisk); err != nil {
		return err
	}
	if err := u.Store.Restore(ctx, id, u.Swap.Copy()); err != nil {
		// Running it again doesn't help a damaged store.
		if err = u.damaged(ctx, err); errors.Is(err, ErrDamaged) {
			return err
		}
		return undoFailed(err)
	}
	if err := u.Swap.Swap(); err != nil {
		return undoFailed(err)
	}
	return nil
}

// damaged returns the error of a size or a restore, with an ErrDamaged in it when
// damage is why: either can fail from damage without saying so.
func (u Undo) damaged(ctx context.Context, err error) error {
	if errors.Is(err, ErrDamaged) {
		return err
	}
	if checked := u.Store.Check(ctx); errors.Is(checked, ErrDamaged) {
		return fmt.Errorf("%w; %w", checked, err)
	}
	return err
}

// undoFailed is the error of an undo that err stopped part way.
func undoFailed(err error) error { return fmt.Errorf("%w: %w", ErrUndoFailed, err) }
