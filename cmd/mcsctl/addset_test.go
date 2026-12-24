package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/versioned"
)

// setFile is the file of a set, picked against a made up loader.
func setFile(t *testing.T, set pack.Set) string {
	t.Helper()
	if set.PickedAgainst.FabricLoader == "" {
		set.PickedAgainst.FabricLoader = "0.18.0"
	}
	data, err := versioned.Encode(pack.SetFormat, set)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// sentFile is a set's file for Minecraft 1.21.11, as it was sent to the player.
func sentFile(t *testing.T) (path, text string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "1.21.11 (2).json")
	text = setFile(t, pack.Set{Minecraft: "1.21.11"})
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, text
}

func TestAddSetAddsTheFileAndSaysSo(t *testing.T) {
	o := playing(t)
	file, text := sentFile(t)
	for _, want := range []string{"add-set.txt", "add-set-replaced.txt"} {
		code, stdout, stderr := o.run("add-set", "shaders", file)
		if code != 0 || stderr != "" {
			t.Fatalf("exit %d, stderr %q", code, stderr)
		}
		golden(t, want, stdout)
	}
	if got := o.read(filepath.Join(o.places.Packs, "shaders", "1.21.11.json")); got != text {
		t.Errorf("the set is %q, want %q", got, text)
	}
}

func TestAddSetNeedsNoConfigAndReachesNothing(t *testing.T) {
	o := newOwner(t)
	o.withPrism()
	infraAsked := false
	o.server.realInfra = func(config.Config) infraRepo {
		infraAsked = true
		return infraOf{o.server}
	}
	file, _ := sentFile(t)
	code, _, stderr := o.run("add-set", "shaders", file)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if o.server.hostAsked || o.server.storesAsked || infraAsked || len(o.server.ran) != 0 {
		t.Errorf("asked for the host %t, its stores %t and the infra repo %t; ran %v",
			o.server.hostAsked, o.server.storesAsked, infraAsked, o.server.ran)
	}
}

func TestAddSetSaysWhyAFileCannotBeAdded(t *testing.T) {
	o := newOwner(t)
	file := filepath.Join(t.TempDir(), "gone.json")
	code, stdout, stderr := o.run("add-set", "shaders", file)
	if code != 1 || stdout != "" || !strings.Contains(stderr, file+` can't be added to the pack "shaders"`) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if _, err := os.Stat(o.places.Packs); !os.IsNotExist(err) {
		t.Errorf("the packs folder: %v, want none", err)
	}
}
