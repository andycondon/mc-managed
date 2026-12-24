package world_test

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/world"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
)

const (
	inWorld = "worlds/main"
	inCopy  = "worlds/main-for-undo-20261222-100000"
	inAside = "worlds/main-before-undo-20261222-100000"
)

// swapOf makes the folders of an undo that are named, each with a level.dat that says
// which folder it started as.
func swapOf(t *testing.T, folders ...string) world.Swap {
	t.Helper()
	s := world.Swap{World: world.World{Data: t.TempDir(), Name: inWorld}, Undo: "undo-20261222-100000"}
	for _, folder := range folders {
		worldtest.Write(t, folder, s.World.Data, folder, "level.dat")
	}
	return s
}

// holds returns every file in the data folder, with its text.
func holds(t *testing.T, s world.Swap) map[string]string {
	t.Helper()
	files := map[string]string{}
	data := os.DirFS(s.World.Data)
	err := fs.WalkDir(data, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		text, err := fs.ReadFile(data, path)
		files[path] = string(text)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// levels is what holds returns when each folder has only the level.dat of the folder
// it started as.
func levels(startedAs map[string]string) map[string]string {
	files := map[string]string{}
	for folder, was := range startedAs {
		files[folder+"/level.dat"] = was
	}
	return files
}

func TestTheFoldersOfAnUndoAreBesideTheWorld(t *testing.T) {
	s := swapOf(t)
	if got, want := s.Copy(), filepath.Join(s.World.Data, inCopy); got != want {
		t.Errorf("Copy: got %s, want %s", got, want)
	}
	if got, want := s.Aside(), filepath.Join(s.World.Data, inAside); got != want {
		t.Errorf("Aside: got %s, want %s", got, want)
	}
}

func TestSwap(t *testing.T) {
	for name, tt := range map[string]struct {
		folders []string
		fails   bool
		want    map[string]string // the folder each one started as
	}{
		"with a world":             {[]string{inWorld, inCopy}, false, map[string]string{inWorld: inCopy, inAside: inWorld}},
		"with no world":            {[]string{inCopy}, false, map[string]string{inWorld: inCopy}},
		"with Aside there already": {[]string{inWorld, inCopy, inAside}, true, map[string]string{inWorld: inWorld, inCopy: inCopy, inAside: inAside}},
	} {
		t.Run(name, func(t *testing.T) {
			s := swapOf(t, tt.folders...)
			if err := s.Swap(); (err != nil) != tt.fails {
				t.Errorf("got %v, want an error: %t", err, tt.fails)
			}
			if got, want := holds(t, s), levels(tt.want); !maps.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

func TestSwapDoesNotReplaceAnEmptyFolder(t *testing.T) {
	s := swapOf(t, inWorld, inCopy)
	if err := os.Mkdir(s.Aside(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.Swap(); err == nil {
		t.Error("got no error")
	}
	if got, want := holds(t, s), levels(map[string]string{inWorld: inWorld, inCopy: inCopy}); !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestFinish(t *testing.T) {
	for name, tt := range map[string]struct {
		folders []string
		done    bool
		wantErr string
		want    map[string]string // the folder each one started as
	}{
		"nothing begun":           {[]string{inWorld}, false, "", map[string]string{inWorld: inWorld}},
		"cut off in the restore":  {[]string{inWorld, inCopy}, false, "", map[string]string{inWorld: inWorld, inCopy: inCopy}},
		"restored, with no world": {[]string{inCopy}, false, "", map[string]string{inCopy: inCopy}},
		"cut off in the swap":     {[]string{inCopy, inAside}, true, "", map[string]string{inWorld: inCopy, inAside: inAside}},
		"done already":            {[]string{inWorld, inAside}, true, "", map[string]string{inWorld: inWorld, inAside: inAside}},
		"a world in the way": {[]string{inWorld, inCopy, inAside}, false, "main is in the way",
			map[string]string{inWorld: inWorld, inCopy: inCopy, inAside: inAside}},
		"the copy is missing": {[]string{inAside}, false, "undo-20261222-100000 is missing", map[string]string{inAside: inAside}},
	} {
		t.Run(name, func(t *testing.T) {
			s := swapOf(t, tt.folders...)
			done, err := s.Finish()
			if done != tt.done || (err == nil) != (tt.wantErr == "") || (err != nil && !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("got %t, %v, want %t and an error with %q", done, err, tt.done, tt.wantErr)
			}
			if got, want := holds(t, s), levels(tt.want); !maps.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

func TestDiscardRemovesOnlyTheCopy(t *testing.T) {
	s := swapOf(t, inWorld, inCopy, inAside)
	for _, when := range []string{"with a copy", "with none"} {
		if err := s.Discard(); err != nil {
			t.Errorf("%s: %v", when, err)
		}
		if got, want := holds(t, s), levels(map[string]string{inWorld: inWorld, inAside: inAside}); !maps.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", when, got, want)
		}
	}
}
