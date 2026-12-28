package world

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/andycondon/mc-managed/internal/guard/backup"
)

// Beside makes the folders beside the world's that backups are restored into by hand.
// It is a backup.Beside.
type Beside struct {
	World World
}

// Make is backup.Beside's. The folder is named for the first 8 characters of the ID, as
// restic shortens IDs. Finding a folder and making one are a single step, so that one
// which is there is never written into. It makes the folders above it when they are
// missing, as on a rebuilt host.
func (b Beside) Make(id string) (folder string, err error) {
	folder = b.World.Folder() + "-restored-" + id[:min(len(id), 8)]
	if err := os.MkdirAll(filepath.Dir(folder), 0o755); err != nil {
		return "", fmt.Errorf("the folder for the backup can't be made: %w", err)
	}
	err = os.Mkdir(folder, 0o700)
	if errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("%w: %s. Unless an earlier restore said that the backup is in it, it may hold only part: once no restore is running, delete that folder and run this again", backup.ErrFolderThere, filepath.Base(folder))
	}
	if err != nil {
		return "", fmt.Errorf("the folder for the backup can't be made: %w", err)
	}
	return folder, nil
}

// Remove is backup.Beside's.
func (b Beside) Remove(folder string) error {
	if err := os.RemoveAll(folder); err != nil {
		return fmt.Errorf("the unfinished copy of the backup can't be removed: %w", err)
	}
	return nil
}
