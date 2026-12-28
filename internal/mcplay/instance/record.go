package instance

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/versioned"
)

const (
	recordFile   = "mcplay.json" // in the instance's folder, not the game's
	recordFormat = 1
)

// record is what a launch installed in an instance.
type record struct {
	Pack     string `json:"pack"`
	JavaArgs string `json:"javaArgs"` // the ones a launch set last
	Files    []file `json:"files"`
	// Minecraft is the version that a launch set last. It is "" in a record from before
	// mcplay kept it, so an instance that was moved then still gets its Java chosen again.
	Minecraft string `json:"minecraft,omitempty"`
}

// file is one that a launch installed.
type file struct {
	Path    string `json:"path"` // in the game's folder, such as mods/sodium.jar
	Project string `json:"project"`
	Version string `json:"version"`
	SHA512  string `json:"sha512"`
}

// load reads the record of the instance in folder. An error from reading the file
// comes as it is, so that a missing record is fs.ErrNotExist.
func load(folder string) (record, error) {
	path := filepath.Join(folder, recordFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return record{}, err
	}
	var r record
	if err := versioned.Decode(data, recordFormat, &r); err != nil {
		return record{}, fmt.Errorf("mcplay's record of the instance, %s, can't be read. If it is damaged, rename the instance's folder and launch again, which makes a new one: %w", path, err)
	}
	return r, nil
}

// save writes the record of the instance in folder.
func (r record) save(folder string) error {
	data, err := versioned.Encode(recordFormat, r)
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(folder, recordFile), data)
}
