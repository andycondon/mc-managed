package atomicfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteReplacesTheWholeFileAndLeavesNothingElse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcsctl", "config.json")
	for _, data := range []string{"the first, longer contents", "the second"} {
		if err := Write(path, []byte(data)); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != data {
			t.Errorf("got %q, %v, want %q", got, err, data)
		}
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("got %v, %v, want a file only its owner can read", info, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Errorf("got %v, %v, want only config.json", entries, err)
	}
}

func TestAWriteThatFailsLeavesWhatWasThere(t *testing.T) {
	path := filepath.Join(t.TempDir(), "taken")
	if err := os.MkdirAll(filepath.Join(path, "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, []byte("new")); err == nil {
		t.Error("replaced a folder with a file")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Errorf("got %v, %v, want only the folder that was there", entries, err)
	}
}

func TestWriteSharedLetsEveryLoginRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "exchange", "status")
	if err := WriteShared(path, []byte("well")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("got %v, %v, want the permissions 0644", info, err)
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("got %v, %v, want a new folder with the permissions 0755", info, err)
	}
}

func TestReplaceKeepsALinkAndReplacesTheFileItPointsAt(t *testing.T) {
	folder := t.TempDir()
	link, linked := filepath.Join(folder, "config.json"), filepath.Join(folder, "dotfiles", "mcsctl.json")
	if err := Replace(linked, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(linked, link); err != nil {
		t.Fatal(err)
	}
	if err := Replace(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(linked); err != nil || string(got) != "new" {
		t.Errorf("the linked file has %q, %v, want %q", got, err, "new")
	}
	if to, err := os.Readlink(link); err != nil || to != linked {
		t.Errorf("the link points at %q, %v, want %q", to, err, linked)
	}
}

func TestReplaceRefusesALinkThatLeadsToNoFile(t *testing.T) {
	folder := t.TempDir()
	link, missing := filepath.Join(folder, "config.json"), filepath.Join(folder, "dotfiles.json")
	if err := os.Symlink(missing, link); err != nil {
		t.Fatal(err)
	}
	if err := Replace(link, []byte("new")); err == nil || !strings.HasPrefix(err.Error(), link+" is a link that leads to no file") {
		t.Errorf("got error %v, want one that names the link", err)
	}
	if to, err := os.Readlink(link); err != nil || to != missing {
		t.Errorf("the link points at %q, %v, want %q", to, err, missing)
	}
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != 1 {
		t.Errorf("got %v, %v, want only the link", entries, err)
	}
}

func TestReplaceProgramKeepsALinkAndLetsEveryLoginRunTheFile(t *testing.T) {
	folder := t.TempDir()
	link, linked := filepath.Join(folder, "mcplay"), filepath.Join(folder, "mcplay-real")
	if err := Write(linked, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(linked, link); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceProgram(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(linked); err != nil || string(got) != "new" {
		t.Errorf("the linked file has %q, %v, want %q", got, err, "new")
	}
	if info, err := os.Stat(linked); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("got %v, %v, want the permissions 0755", info, err)
	}
	if to, err := os.Readlink(link); err != nil || to != linked {
		t.Errorf("the link points at %q, %v, want %q", to, err, linked)
	}
}
