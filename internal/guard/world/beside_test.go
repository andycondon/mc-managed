package world_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/world"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
)

// besideOf is the folders beside a world on disk.
func besideOf(t *testing.T) world.Beside {
	t.Helper()
	b := world.Beside{World: world.World{Data: t.TempDir(), Name: inWorld}}
	worldtest.Write(t, "now", b.World.Folder(), "level.dat")
	return b
}

func TestTheFolderForABackupIsBesideTheWorld(t *testing.T) {
	for id, name := range map[string]string{"0123456789ab": "main-restored-01234567", "9a8b": "main-restored-9a8b"} {
		b := besideOf(t)
		folder, err := b.Make(id)
		if want := filepath.Join(b.World.Data, "worlds", name); err != nil || folder != want {
			t.Errorf("%s: got %s, %v, want %s", id, folder, err, want)
		}
		if entries, err := os.ReadDir(folder); err != nil || len(entries) != 0 {
			t.Errorf("%s: got %v, %v, want an empty folder", id, entries, err)
		}
	}
}

func TestMakeWorksWithNoWorldYet(t *testing.T) {
	b := world.Beside{World: world.World{Data: t.TempDir(), Name: inWorld}}
	folder, err := b.Make("0123456789ab")
	if want := filepath.Join(b.World.Data, "worlds", "main-restored-01234567"); err != nil || folder != want {
		t.Fatalf("got %s, %v, want %s", folder, err, want)
	}
	if entries, err := os.ReadDir(folder); err != nil || len(entries) != 0 {
		t.Errorf("got %v, %v, want an empty folder", entries, err)
	}
}

func TestMakeLeavesAFolderThatIsThere(t *testing.T) {
	b := besideOf(t)
	folder, err := b.Make("0123456789ab")
	if err != nil {
		t.Fatal(err)
	}
	worldtest.Write(t, "built", folder, "level.dat")
	_, err = b.Make("0123456789ab")
	if !errors.Is(err, backup.ErrFolderThere) || !strings.Contains(err.Error(), ": main-restored-01234567. ") {
		t.Errorf("got %v, want ErrFolderThere, naming the folder", err)
	}
	if got, err := os.ReadFile(filepath.Join(folder, "level.dat")); err != nil || string(got) != "built" {
		t.Errorf("got %q, %v, want the file as it was", got, err)
	}
}

func TestRemoveTakesTheFolderAndLeavesTheWorld(t *testing.T) {
	b := besideOf(t)
	folder, err := b.Make("0123456789ab")
	if err != nil {
		t.Fatal(err)
	}
	worldtest.Write(t, "part", folder, "region", "r.0.0.mca")
	if err := b.Remove(folder); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got %v, want no folder", err)
	}
	if got, err := os.ReadFile(filepath.Join(b.World.Folder(), "level.dat")); err != nil || string(got) != "now" {
		t.Errorf("got %q, %v, want the world as it was", got, err)
	}
}
