package instance_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/mcsctl/prism"
)

// withSettings is want with two starting settings, one of them in a folder.
func withSettings(want pack.Want) pack.Want {
	want.StartingSettings = []pack.Setting{
		{Path: "top.properties", Text: "shader=on\n"},
		{Path: "made-up/mod.toml", Text: "[a.b]\nc = false\n"},
	}
	return want
}

// config returns the settings files of inst, by their paths in its config folder.
func config(t *testing.T, inst prism.Instance) map[string]string {
	t.Helper()
	found := map[string]string{}
	for path, content := range files(t, inst.GameFolder()) {
		if name, ok := strings.CutPrefix(path, "config/"); ok {
			found[name] = content
		}
	}
	return found
}

var asSet = map[string]string{"top.properties": "shader=on\n", "made-up/mod.toml": "[a.b]\nc = false\n"}

func TestANewInstanceStartsWithTheStartingSettings(t *testing.T) {
	m := newMac(t)
	want := withSettings(m.want())
	inst, err := m.launch(want)
	if err != nil {
		t.Fatal(err)
	}
	checkFiles(t, filepath.Join(inst.GameFolder(), "config"), asSet)
	record := files(t, inst.Folder)["mcsctl.json"]
	for name := range asSet {
		if strings.Contains(record, name) {
			t.Errorf("the record lists %s: %s", name, record)
		}
	}
}

func TestLaterLaunchesLeaveTheStartingSettingsToThePlayer(t *testing.T) {
	m := newMac(t)
	want := withSettings(m.want())
	inst, err := m.launch(want)
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(inst.GameFolder(), "config")
	write(t, folder, "top.properties", "the player's")
	if err := os.Remove(filepath.Join(folder, "made-up", "mod.toml")); err != nil {
		t.Fatal(err)
	}

	later := without(want, "sodium")
	later.StartingSettings = []pack.Setting{{Path: "top.properties", Text: "new"}, {Path: "added.toml", Text: "new"}}
	m.again(later)
	checkFiles(t, folder, map[string]string{"top.properties": "the player's"})
	later.StartingSettings = nil
	m.again(without(later, "bsl"))
	checkFiles(t, folder, map[string]string{"top.properties": "the player's"})
}

func TestAnInstanceThatIsThereGetsNoStartingSettings(t *testing.T) {
	m, want, inst := launched(t)
	m.again(without(withSettings(want), "sodium"))
	if got := config(t, inst); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestAFirstLaunchThatStopsLeavesTheStartingSettingsToTheNext(t *testing.T) {
	m := newMac(t)
	want := withSettings(m.want())
	// Something takes the instance's place while the launch is under way, so that
	// it fails at its last step, after the settings are written.
	inTheWay := filepath.Join(m.launcher.Folder, "instances", "mcsctl-shaders")
	m.onTell = func() { write(t, inTheWay, "x", "x") }
	if _, err := m.launch(want); err == nil {
		t.Fatal("launched over what is in the way")
	}
	checkFiles(t, inTheWay, map[string]string{"x": "x"})
	m.onTell = nil
	if err := os.RemoveAll(inTheWay); err != nil {
		t.Fatal(err)
	}

	inst, err := m.launch(want)
	if err != nil {
		t.Fatal(err)
	}
	checkFiles(t, filepath.Join(inst.GameFolder(), "config"), asSet)
}

func TestATryWithoutAnEverydayInstanceStartsWithTheStartingSettings(t *testing.T) {
	m := newMac(t)
	inst := m.tried(withSettings(m.newer("26.5")))
	checkFiles(t, filepath.Join(inst.GameFolder(), "config"), asSet)
}

func TestATryThatCopiesTheEverydayInstanceKeepsItsSettings(t *testing.T) {
	m, _, everyday := launched(t)
	write(t, everyday.GameFolder(), "config/top.properties", "the player's")
	inst := m.tried(withSettings(m.newer("26.5")))
	checkFiles(t, filepath.Join(inst.GameFolder(), "config"), map[string]string{"top.properties": "the player's"})
}
