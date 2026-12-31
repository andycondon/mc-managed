// Package runs keeps how the last run of each of mcs-guard's jobs ended, and the
// record of the terrain backup. It is all that mcs-guard keeps on disk, and nothing
// else writes it.
package runs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// format is the format the file is written in, and the newest that is read. Raise it
// with any change to wire.Run, backup.TerrainRecord or a word that either uses, or an
// older mcs-guard would misread the file instead of refusing it.
const format = 3

// terrainKey is where the terrain's record is in the file, beside the last run of each
// kind, which is under the kind's name.
const terrainKey = "terrain"

// File is the file that holds the last runs and the terrain's record.
type File struct{ path string }

// In returns the file in the folder that holds the world. It touches no file.
func In(data string) File { return File{path: filepath.Join(data, "mcs", "runs")} }

// Last returns the last run of each kind. A kind that never ran is left out, and so
// is the terrain backup, whose record Terrain returns.
func (f File) Last() (map[wire.RunKind]wire.Run, error) {
	last, _, err := f.read()
	return last, err
}

// Record makes run the last one of its kind, and keeps the last run of each other
// kind and the terrain's record. It leaves a file that it can't read as it is.
func (f File) Record(kind wire.RunKind, run wire.Run) error {
	last, terrain, err := f.read()
	if err != nil {
		return err
	}
	last[kind] = run
	return f.write(last, terrain)
}

// Terrain returns the terrain's record, which is empty before the first run.
func (f File) Terrain() (backup.TerrainRecord, error) {
	_, terrain, err := f.read()
	return terrain, err
}

// RecordTerrain puts record in the place of the terrain's record, and keeps the last
// run of each kind. It leaves a file that it can't read as it is.
func (f File) RecordTerrain(record backup.TerrainRecord) error {
	last, _, err := f.read()
	if err != nil {
		return err
	}
	return f.write(last, record)
}

// read returns all that the file holds. A file that isn't there holds nothing.
func (f File) read() (map[wire.RunKind]wire.Run, backup.TerrainRecord, error) {
	last := map[wire.RunKind]wire.Run{}
	var terrain backup.TerrainRecord
	data, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return last, terrain, nil
	}
	body := map[string]json.RawMessage{}
	if err == nil {
		err = versioned.Decode(data, format, &body)
	}
	for key, raw := range body {
		if err != nil {
			break
		}
		if key == terrainKey {
			err = json.Unmarshal(raw, &terrain)
			continue
		}
		var run wire.Run
		err = json.Unmarshal(raw, &run)
		last[wire.RunKind(key)] = run
	}
	if err != nil {
		return nil, backup.TerrainRecord{}, fmt.Errorf("the record of the last runs, %s, can't be read: %w", f.path, err)
	}
	return last, terrain, nil
}

// write replaces the file with one that holds last and terrain.
func (f File) write(last map[wire.RunKind]wire.Run, terrain backup.TerrainRecord) error {
	body := map[string]any{}
	for kind, run := range last {
		body[string(kind)] = run
	}
	if terrain != (backup.TerrainRecord{}) {
		body[terrainKey] = terrain
	}
	data, err := versioned.Encode(format, body)
	if err != nil {
		return err
	}
	return atomicfile.Write(f.path, data)
}
