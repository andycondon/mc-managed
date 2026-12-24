// Package runs keeps how the last run of each of mcs-guard's jobs ended. It is all
// that mcs-guard keeps on disk, and nothing else writes it.
package runs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// format is the format the file is written in, and the newest that is read. Raise it
// with any change to wire.Run or to a word it uses, or an older mcs-guard would
// misread the file instead of refusing it.
const format = 1

// File is the file that holds the last runs.
type File struct{ path string }

// In returns the file in the folder that holds the world. It touches no file.
func In(data string) File { return File{path: filepath.Join(data, "mcs", "runs")} }

// Last returns the last run of each kind. A kind that never ran is left out.
func (f File) Last() (map[wire.RunKind]wire.Run, error) {
	last := map[wire.RunKind]wire.Run{}
	data, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return last, nil
	}
	if err == nil {
		err = versioned.Decode(data, format, &last)
	}
	if err != nil {
		return nil, fmt.Errorf("the record of the last runs, %s, can't be read: %w", f.path, err)
	}
	return last, nil
}

// Record makes run the last one of its kind, and keeps the last run of each other
// kind. It leaves a file that it can't read as it is.
func (f File) Record(kind wire.RunKind, run wire.Run) error {
	last, err := f.Last()
	if err != nil {
		return err
	}
	last[kind] = run
	data, err := versioned.Encode(format, last)
	if err != nil {
		return err
	}
	return atomicfile.Write(f.path, data)
}
