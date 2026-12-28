// Package packfiles keeps each pack's sets as files on a Mac: the set of a pack
// for one Minecraft version is <folder>/<pack>/<version>.json. The packs are
// mcplay's, which adds to them and plays by them; mcsctl only reads them, for a
// release's warning. What a set may be is for package pack to say.
package packfiles

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/pack"
)

// Folder is the folder that holds the packs.
type Folder string

// Under returns mcplay's folder of packs below settings, the folder where a
// machine keeps programs' settings, as os.UserConfigDir returns it. It touches no
// file.
func Under(settings string) Folder { return Folder(filepath.Join(settings, "mcplay", "packs")) }

const extension = ".json"

// Packs returns the Minecraft versions each pack has a set for. No folder is no
// packs.
func (f Folder) Packs() (pack.Packs, error) {
	packs := pack.Packs{}
	names, err := visible(string(f), fs.FileMode.IsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return packs, nil
	}
	for _, name := range names {
		var sets []string
		if sets, err = visible(filepath.Join(string(f), name), fs.FileMode.IsRegular); err != nil {
			break
		}
		for _, set := range sets {
			if version, ok := strings.CutSuffix(set, extension); ok {
				packs[name] = append(packs[name], version)
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("the packs on this Mac can't be read: %w", err)
	}
	return packs, nil
}

// visible returns the names in a folder of what isn't hidden and is of the wanted
// kind, where a link is of the kind it leads to.
func visible(folder string, wanted func(fs.FileMode) bool) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		info, err := os.Stat(filepath.Join(folder, entry.Name()))
		if errors.Is(err, fs.ErrNotExist) {
			continue // a link that leads to nothing
		}
		if err != nil {
			return nil, err
		}
		if wanted(info.Mode()) {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// Set reads the set of a pack for one Minecraft version.
func (f Folder) Set(name, minecraft string) (pack.Set, error) {
	var set pack.Set
	data, err := os.ReadFile(f.file(name, minecraft))
	if err == nil {
		set, err = pack.DecodeSet(data, minecraft)
	}
	if err != nil {
		return pack.Set{}, fmt.Errorf("the set of %s for Minecraft %s on this Mac can't be used, so get a corrected file and add it with `mcplay add`: %w", name, minecraft, err)
	}
	return set, nil
}

func (f Folder) file(name, minecraft string) string {
	return filepath.Join(string(f), name, minecraft+extension)
}

// Read reads a set's file to try for the named pack, and adds nothing. The file
// can have any name.
func Read(name, file string) (pack.Set, error) {
	if err := checkName(name); err != nil {
		return pack.Set{}, err
	}
	_, set, err := readFile(file)
	if err != nil {
		return pack.Set{}, fmt.Errorf("%s can't be tried, so nothing was changed: %w", file, err)
	}
	return set, nil
}

func checkName(name string) error {
	if !pack.IsName(name) {
		return fmt.Errorf("%q isn't a pack's name: use a name with no / in it, no space at either end, and no - or . at its start", name)
	}
	return nil
}

// readFile returns the set in a file, and the file's bytes.
func readFile(file string) ([]byte, pack.Set, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, pack.Set{}, err
	}
	set, err := pack.ReadSet(data)
	if err != nil {
		return nil, pack.Set{}, err
	}
	return data, set, nil
}

// Add keeps a copy of a set's file as the named pack's set for the version written
// in it, and replaced reports whether the pack had a file for that version. A set
// that can't be used changes nothing.
func (f Folder) Add(name, file string) (set pack.Set, replaced bool, err error) {
	if err := checkName(name); err != nil {
		return pack.Set{}, false, err
	}
	set, replaced, err = f.add(name, file)
	if err != nil {
		return pack.Set{}, false, fmt.Errorf("%s can't be added to the pack %q, so nothing was changed: %w", file, name, err)
	}
	return set, replaced, nil
}

func (f Folder) add(name, file string) (pack.Set, bool, error) {
	data, set, err := readFile(file)
	if err != nil {
		return pack.Set{}, false, err
	}
	if err := f.checkCapitals(name); err != nil {
		return pack.Set{}, false, err
	}
	target := f.file(name, set.Minecraft)
	if err := checkVersionCapitals(target, set.Minecraft); err != nil {
		return pack.Set{}, false, err
	}
	_, err = os.Lstat(target)
	replaced := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return pack.Set{}, false, err
	}
	if err := atomicfile.Replace(target, data); err != nil {
		return pack.Set{}, false, err
	}
	return set, replaced, nil
}

// checkCapitals refuses a name that differs from a pack's only in capitals: a
// Mac's disk takes both as one folder, which keeps the name it has.
func (f Folder) checkCapitals(name string) error {
	there, err := otherCapitals(string(f), name)
	if err == nil && there != "" {
		err = fmt.Errorf("there is already a pack called %q, and a Mac's disk takes %q as the same folder: use the name it has", there, name)
	}
	return err
}

// checkVersionCapitals refuses the file of a set when one is there whose name
// differs only in capitals: a Mac's disk takes both as one file, which keeps the
// name it has, and so its version.
func checkVersionCapitals(target, minecraft string) error {
	folder := filepath.Dir(target)
	there, err := otherCapitals(folder, filepath.Base(target))
	if err == nil && there != "" {
		err = fmt.Errorf("there is already a file %s for a version that differs from %s only in capitals: when %s is the right one, remove that file and add this one again", filepath.Join(folder, there), minecraft, minecraft)
	}
	return err
}

// otherCapitals returns a name in a folder that differs from the given one only
// in capitals, or "" when there is none or there is no folder.
func otherCapitals(folder, name string) (string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	for _, entry := range entries {
		if there := entry.Name(); there != name && strings.EqualFold(there, name) {
			return there, nil
		}
	}
	return "", nil
}
