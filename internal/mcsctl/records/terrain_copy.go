// Package records reads and writes records that mcsctl keeps on the owner's machine as
// it works. Where each one is, internal/mcsctl/files says.
package records

import (
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/versioned"
)

const terrainCopyFormat = 1

// terrainCopy is the form on disk of an offsite.FailedCopy.
type terrainCopy struct {
	At  time.Time `json:"at"`
	Why string    `json:"why"`
}

// TerrainCopy is offsite.FailedCopies in the file at this path.
type TerrainCopy string

// Last is offsite.FailedCopies'.
func (path TerrainCopy) Last() (*offsite.FailedCopy, error) {
	data, err := os.ReadFile(string(path))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var failed terrainCopy
	if err := versioned.Decode(data, terrainCopyFormat, &failed); err != nil {
		return nil, err
	}
	return (*offsite.FailedCopy)(&failed), nil
}

// Keep is offsite.FailedCopies'.
func (path TerrainCopy) Keep(failed offsite.FailedCopy) error {
	data, err := versioned.Encode(terrainCopyFormat, terrainCopy(failed))
	if err != nil {
		return err
	}
	return atomicfile.Replace(string(path), data)
}

// Forget is offsite.FailedCopies'.
func (path TerrainCopy) Forget() error {
	if err := os.Remove(string(path)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
