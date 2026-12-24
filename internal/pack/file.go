package pack

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"slices"
)

// modrinthFiles is the site Modrinth serves its files from.
const modrinthFiles = "cdn.modrinth.com"

// File is one file of a version on Modrinth.
type File struct {
	Name, Address, SHA512 string
}

// ModVersion says which mod a version on Modrinth is of.
type ModVersion struct {
	Version  string // the version's ID
	ID, Name string // the mod's ID on Modrinth, and its name in Modrinth's addresses
}

// Modrinth is where the files of a set's items come from, and what says which mod
// a version is of.
type Modrinth interface {
	// Files returns the files of the version with that ID, the main one first.
	Files(ctx context.Context, version string) ([]File, error)
	// Download writes what is at file's Address to w. It doesn't check its hash.
	Download(ctx context.Context, file File, w io.Writer) error
	// Mods says which mod each of those versions is of, in any order. A version
	// that Modrinth doesn't know is left out.
	Mods(ctx context.Context, versions []string) ([]ModVersion, error)
}

// Pick returns the file of files, those of the item's version, that is the item's.
// An item with a SHA512 has the file with that hash, under the item's FileName.
// One without has the main file.
func (i Item) Pick(files []File) (File, error) {
	var file File
	if i.SHA512 != "" {
		n := slices.IndexFunc(files, func(f File) bool { return f.SHA512 == i.SHA512 })
		if n < 0 {
			return File{}, fmt.Errorf("%s: version %s of %s has no file on Modrinth with the set's sha512", i.FileName, i.Version, i.Project)
		}
		file = files[n]
		file.Name = i.FileName
	} else {
		if len(files) == 0 {
			return File{}, fmt.Errorf("version %s of %s has no file on Modrinth", i.Version, i.Project)
		}
		file = files[0]
		if !plainFileName(file.Name) {
			return File{}, fmt.Errorf("%s has the file %q on Modrinth, which isn't a plain file name", i.Project, file.Name)
		}
		if !sha512Shape.MatchString(file.SHA512) {
			return File{}, fmt.Errorf("%s has no sha512 on Modrinth", file.Name)
		}
	}
	address, err := url.Parse(file.Address)
	if err != nil || address.Host == "" {
		return File{}, notModrinths(file.Name, "another site")
	}
	if address.Scheme != "https" || address.Host != modrinthFiles {
		return File{}, notModrinths(file.Name, address.Host)
	}
	return file, nil
}

// notModrinths says that the named file would come from site.
func notModrinths(name, site string) error {
	return fmt.Errorf("%s would come from %s, which isn't Modrinth's site for files", name, site)
}
