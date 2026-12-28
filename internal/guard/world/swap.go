package world

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// Swap holds the folders of one undo, which puts a restored copy in the world's place.
// Both are beside the world's folder, so that moving them there is only a rename.
type Swap struct {
	World World
	Undo  string // the undo's ID
}

// Copy returns the folder that the backup is restored into.
func (s Swap) Copy() string { return s.World.Folder() + "-for-" + s.Undo }

// Aside returns the folder that the world is moved to.
func (s Swap) Aside() string { return s.World.Folder() + "-before-" + s.Undo }

// Discard removes the copy. It is no error when there is none.
func (s Swap) Discard() error {
	if err := os.RemoveAll(s.Copy()); err != nil {
		return fmt.Errorf("the unfinished copy of the world can't be removed: %w", err)
	}
	return nil
}

// Swap moves the world aside and the copy into its place. With no world in place it
// only moves the copy. It never replaces a folder: os.Rename refuses to.
//
// It first has everything written to the disk, so that a power cut can't leave the
// restored files half written. Finish relies on this.
func (s Swap) Swap() error {
	syscall.Sync()
	if err := os.Rename(s.World.Folder(), s.Aside()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the world can't be moved aside: %w", err)
	}
	return s.place()
}

// Finish ends a swap that was cut off, going only by which folders are there. It says
// whether the copy is now in place, and is false when the swap never began.
//
// The folder from Aside is enough to show that the copy is whole: the world is moved
// only once the restore has finished and is on the disk.
func (s Swap) Finish() (done bool, err error) {
	var there [3]bool
	for i, folder := range []string{s.Aside(), s.World.Folder(), s.Copy()} {
		_, err := os.Lstat(folder)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("the folders of the undo can't be read: %w", err)
		}
		there[i] = err == nil
	}
	aside, world, copied := there[0], there[1], there[2]
	switch {
	case !aside:
		return false, nil
	case world && copied:
		return false, fmt.Errorf("the undo can't be finished: %s is in the way of %s. Rename the first, without deleting it, then run the undo again", s.World.Folder(), s.Copy())
	case world:
		return true, nil
	case copied:
		if err := s.place(); err != nil {
			return false, err
		}
		return true, nil
	default:
		return false, fmt.Errorf("the undo can't be finished: %s is missing, and so is %s. Rename %s to the second, then run the undo again", s.Copy(), s.World.Folder(), s.Aside())
	}
}

// place moves the copy to where the world goes.
func (s Swap) place() error {
	if err := os.Rename(s.Copy(), s.World.Folder()); err != nil {
		return fmt.Errorf("the restored world can't be put in place: %w", err)
	}
	return nil
}
