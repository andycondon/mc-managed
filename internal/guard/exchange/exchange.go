// Package exchange is the folder on the host through which mcs-guard and mcsctl pass
// each other small files. Each file has one writer.
package exchange

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/exchangefile"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Folder is the exchange folder.
type Folder struct{ path string }

// In returns the exchange folder at path. It touches no file.
func In(path string) Folder { return Folder{path: path} }

// Report puts a new Status in the place of the one before, in one step. mcsctl logs in
// to the host as somebody else, so every login may read it.
func (f Folder) Report(s wire.Status) error {
	data, err := versioned.Encode(wire.StatusFormat, s)
	if err != nil {
		return err
	}
	if err := atomicfile.WriteShared(filepath.Join(f.path, exchangefile.Status), data); err != nil {
		return fmt.Errorf("the report can't be written: %w", err)
	}
	return nil
}

// Copied returns the newest offsite copy, or nil when there has never been one.
func (f Folder) Copied() (*wire.Copied, error) {
	return f.readCopied(exchangefile.Copied, "the newest offsite copy")
}

// TerrainCopied returns the newest offsite copy of the terrain, or nil when there has
// never been one.
func (f Folder) TerrainCopied() (*wire.Copied, error) {
	return f.readCopied(exchangefile.TerrainCopied, "the newest offsite copy of the terrain")
}

// readCopied reads the record that file holds, of the copy that of names.
func (f Folder) readCopied(file, of string) (*wire.Copied, error) {
	path := filepath.Join(f.path, file)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var copied wire.Copied
	if err == nil {
		err = versioned.Decode(data, wire.CopiedFormat, &copied)
	}
	if err != nil {
		return nil, fmt.Errorf("the record of %s, %s, can't be read: %w", of, path, err)
	}
	return &copied, nil
}
