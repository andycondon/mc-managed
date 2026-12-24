// Package packtest has what tests need in place of Modrinth: a fake
// pack.Modrinth, and the contract that the fake and the real one both keep.
package packtest

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"slices"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
)

// Modrinth is a fake pack.Modrinth, set to what Modrinth has.
type Modrinth struct {
	Versions   map[string][]pack.File // by the version's ID
	Contents   map[string]string      // by address
	Errs       map[string]error       // what Files or Download fails with, by version or by address
	Downloaded []string               // each address asked for
	Down       error                  // what every question and download fails with, when set
	of         map[string]pack.ModVersion
}

// AddMod says that those versions are of the mod with that ID and name.
func (m *Modrinth) AddMod(id, name string, versions ...string) {
	if m.of == nil {
		m.of = map[string]pack.ModVersion{}
	}
	for _, version := range versions {
		m.of[version] = pack.ModVersion{Version: version, ID: id, Name: name}
	}
}

// Add adds a file with that content to the version, and returns it.
func (m *Modrinth) Add(version, name, content string) pack.File {
	if m.Versions == nil {
		m.Versions = map[string][]pack.File{}
	}
	if m.Contents == nil {
		m.Contents = map[string]string{}
	}
	sum := sha512.Sum512([]byte(content))
	file := pack.File{
		Name:    name,
		Address: "https://cdn.modrinth.com/data/made-up/versions/" + version + "/" + url.PathEscape(name),
		SHA512:  hex.EncodeToString(sum[:]),
	}
	m.Versions[version] = append(m.Versions[version], file)
	m.Contents[file.Address] = content
	return file
}

// Known is a Modrinth with one version, of one mod and two files.
func Known() *Modrinth {
	m := &Modrinth{}
	m.AddMod("P7dR8mSH", "fabric-api", "apiNew01")
	m.Add("apiNew01", "fabric-api-0.150.0+26.4.1.jar", "the mod")
	m.Add("apiNew01", "fabric-api-0.150.0+26.4.1-sources.jar", "its sources")
	return m
}

// Files is pack.Modrinth's.
func (m *Modrinth) Files(_ context.Context, version string) ([]pack.File, error) {
	if err := cmp.Or(m.Down, m.Errs[version]); err != nil {
		return nil, err
	}
	files, ok := m.Versions[version]
	if !ok {
		return nil, fmt.Errorf("there is no version %s", version)
	}
	return slices.Clone(files), nil
}

// Download is pack.Modrinth's.
func (m *Modrinth) Download(_ context.Context, file pack.File, w io.Writer) error {
	m.Downloaded = append(m.Downloaded, file.Address)
	if err := cmp.Or(m.Down, m.Errs[file.Address]); err != nil {
		return err
	}
	content, ok := m.Contents[file.Address]
	if !ok {
		return fmt.Errorf("there is nothing at %s", file.Address)
	}
	_, err := io.WriteString(w, content)
	return err
}

// Mods is pack.Modrinth's.
func (m *Modrinth) Mods(_ context.Context, versions []string) ([]pack.ModVersion, error) {
	if m.Down != nil {
		return nil, m.Down
	}
	var mods []pack.ModVersion
	for _, version := range versions {
		if mod, ok := m.of[version]; ok {
			mods = append(mods, mod)
		}
	}
	return mods, nil
}

// TestModrinth checks that a pack.Modrinth keeps its contract. is returns one
// that has what known does.
func TestModrinth(t *testing.T, is func(known *Modrinth) pack.Modrinth) {
	known := Known()
	modrinth := is(Known())
	want := known.Versions["apiNew01"]
	t.Run("the files of a version", func(t *testing.T) {
		got, err := modrinth.Files(t.Context(), "apiNew01")
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("got %+v, %v, want %+v", got, err, want)
		}
		if _, err := modrinth.Files(t.Context(), "nothing1"); err == nil {
			t.Error("got no error for a version that doesn't exist")
		}
	})
	t.Run("the mods of versions", func(t *testing.T) {
		got, err := modrinth.Mods(t.Context(), []string{"nothing1", "apiNew01"})
		is := []pack.ModVersion{{Version: "apiNew01", ID: "P7dR8mSH", Name: "fabric-api"}}
		if err != nil || !slices.Equal(got, is) {
			t.Errorf("got %+v, %v, want %+v", got, err, is)
		}
		if got, err := modrinth.Mods(t.Context(), nil); err != nil || len(got) != 0 {
			t.Errorf("got %+v, %v for no versions", got, err)
		}
	})
	t.Run("a download", func(t *testing.T) {
		var got bytes.Buffer
		err := modrinth.Download(t.Context(), want[0], &got)
		if content := known.Contents[want[0].Address]; err != nil || got.String() != content {
			t.Errorf("got %q, %v, want %q", got.String(), err, content)
		}
		nothing := pack.File{Name: "nothing.jar", Address: "https://cdn.modrinth.com/data/made-up/versions/apiNew01/nothing.jar"}
		if err := modrinth.Download(t.Context(), nothing, io.Discard); err == nil {
			t.Error("got no error for an address with nothing there")
		}
	})
}
