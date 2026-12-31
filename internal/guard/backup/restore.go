package backup

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/andycondon/mc-managed/internal/wire"
)

// ErrFolderThere is in the error of a Beside whose folder for a backup is already there.
var ErrFolderThere = errors.New("the folder for this backup is already there")

// Beside is the folders beside the world that backups are restored into by hand.
type Beside interface {
	// Make makes the new, empty folder for the backup with this ID and returns its
	// path. When it is there already, it returns an ErrFolderThere and leaves the
	// folder alone.
	Make(id string) (folder string, err error)
	// Remove removes a folder that Make made.
	Remove(folder string) error
}

// Restore is the restore job: it puts the files of one backup in a new folder beside the
// world, and changes nothing else. It neither takes nor asks about the game's lock, so
// it can run while people play.
type Restore struct {
	Store       Store
	StoreID     string                // the ID the store must have
	FreeDisk    func() (int64, error) // the room left on the world's disk, in bytes
	MinFreeDisk int64                 // the room the restored copy must leave, in bytes
	Beside      Beside
	Backup      string // the ID of the backup, or the start of it
}

// Run restores, and returns the folder that holds the backup's files. A restore that
// fails leaves no folder, so that a part of a backup never passes for a whole one.
func (r Restore) Run(ctx context.Context) (folder string, err error) {
	if err := CheckStore(ctx, r.Store, r.StoreID, WorldStoreSetting); err != nil {
		return "", err
	}
	id, err := r.find(ctx)
	if err != nil {
		return "", err
	}
	free, err := r.FreeDisk()
	if err != nil {
		return "", err
	}
	needs, err := r.Store.Size(ctx, id)
	if err != nil {
		return "", err
	}
	if err := checkRoom(free, needs, r.MinFreeDisk); err != nil {
		return "", err
	}
	folder, err = r.Beside.Make(id)
	if errors.Is(err, ErrFolderThere) {
		return "", refuse("", "%w", err)
	}
	if err != nil {
		return "", err
	}
	if err := r.Store.Restore(ctx, id, folder); err != nil {
		return "", errors.Join(err, r.Beside.Remove(folder))
	}
	return folder, nil
}

// find returns the whole ID of the one backup whose ID starts with r.Backup.
func (r Restore) find(ctx context.Context) (string, error) {
	all, err := r.Store.Snapshots(ctx)
	if err != nil {
		return "", err
	}
	matches := slices.DeleteFunc(all, func(b wire.Snapshot) bool { return !strings.HasPrefix(b.ID, r.Backup) })
	switch {
	case r.Backup == "":
		return "", refuse("", "no backup was named: give its ID, or the start of it")
	case len(matches) == 0:
		return "", refuse("", "the store has no backup %s: `restic snapshots` lists the ones it has", r.Backup)
	case len(matches) > 1:
		return "", refuse("", "more than one backup starts with %s: give more of its ID", r.Backup)
	}
	return matches[0].ID, nil
}
