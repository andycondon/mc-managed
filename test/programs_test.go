package test

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// root is the repo's root, from this package's folder.
const root = ".."

// ./... stops at another module's folder, so a program in one would be missed.
// Two places may hold a go.mod all the same: tools/, whose go.mod only pins
// development tools, and folders named with a leading dot, which hold no code of
// the repo's.
func TestTheRepoIsOneModule(t *testing.T) {
	var modules []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && path != root &&
			(strings.HasPrefix(entry.Name(), ".") || path == filepath.Join(root, "tools")) {
			return fs.SkipDir
		}
		if entry.Name() == "go.mod" {
			modules = append(modules, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(root, "go.mod")}; !slices.Equal(modules, want) {
		t.Errorf("the repo has the modules %v, want only %v", modules, want)
	}
}
