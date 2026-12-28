package instance_test

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcplay/instance"
	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/pack/packtest"
	"github.com/andycondon/mc-managed/internal/run"
)

// mac is a Mac with Prism Launcher on it, and the Modrinth it downloads from.
type mac struct {
	t        *testing.T
	launcher prism.Launcher
	modrinth *packtest.Modrinth
	said     []string
	ps       []string // the answers ps gives in turn, the last one again and again; none means no programs
	onTell   func()   // called when the player is told something, when set
	memory   int      // what every launch is told to give the game, in MiB
}

func newMac(t *testing.T) *mac {
	t.Helper()
	m := &mac{t: t, modrinth: &packtest.Modrinth{}}
	folder := filepath.Join(t.TempDir(), "PrismLauncher")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	m.launcher = prism.Launcher{Folder: folder, Runner: m}
	return m
}

// Run answers ps.
func (m *mac) Run(context.Context, run.Command) (run.Result, error) {
	if len(m.ps) == 0 {
		return run.Result{}, nil
	}
	answer := m.ps[0]
	if len(m.ps) > 1 {
		m.ps = m.ps[1:]
	}
	return run.Result{Stdout: []byte(answer)}, nil
}

func (m *mac) launch(want pack.Want) (prism.Instance, error) {
	return m.updater().Update(m.t.Context(), "shaders", want)
}

func (m *mac) updater() instance.Updater {
	return instance.Updater{
		Prism:    m.launcher,
		Modrinth: m.modrinth,
		Tell: func(format string, args ...any) {
			m.said = append(m.said, format)
			if m.onTell != nil {
				m.onTell()
			}
		},
		Pause:  time.Millisecond,
		Memory: m.memory,
	}
}

// add puts a file on Modrinth and returns the item of a set that has it.
func (m *mac) add(kind pack.Kind, project, name, content string) pack.Item {
	return m.addVersion(kind, project, project+"-1", name, content)
}

// addVersion is add, for a version of the project's other than its first.
func (m *mac) addVersion(kind pack.Kind, project, version, name, content string) pack.Item {
	file := m.modrinth.Add(version, name, content)
	return pack.Item{Kind: kind, Project: project, Version: version, SHA512: file.SHA512, FileName: name}
}

// want is a game with a shared mod, a mod, a shader and a resource pack.
func (m *mac) want() pack.Want {
	shared := m.add(pack.Mod, "fabric-api", "fabric-api.jar", "the api")
	shared.SHA512, shared.FileName = "", ""
	return pack.Want{
		Minecraft:    "26.4",
		FabricLoader: "0.19.0",
		JavaArgs:     []string{"-XX:+UseZGC"},
		Items: []pack.Item{
			shared,
			m.add(pack.Mod, "sodium", "sodium.jar", "a mod"),
			m.add(pack.Shader, "bsl", "bsl.zip", "a shader"),
			m.add(pack.ResourcePack, "faithful", "faithful.zip", "textures"),
		},
	}
}

// files returns the content of every file under folder by its path in it.
func files(t *testing.T, folder string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(folder, path)
		got[filepath.ToSlash(name)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// entries returns the names of what is in the instances folder.
func (m *mac) entries() []string {
	m.t.Helper()
	found, err := os.ReadDir(filepath.Join(m.launcher.Folder, "instances"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		m.t.Fatal(err)
	}
	var names []string
	for _, entry := range found {
		names = append(names, entry.Name())
	}
	return names
}

func TestTheFirstLaunchMakesTheInstance(t *testing.T) {
	m := newMac(t)
	inst, err := m.launch(m.want())
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(m.launcher.Folder, "instances", "mcplay-shaders"); inst.Folder != want {
		t.Errorf("the instance is %s, want %s", inst.Folder, want)
	}
	if cfg := files(t, inst.Folder)["instance.cfg"]; !strings.Contains(cfg, "\nname=shaders\n") {
		t.Errorf("instance.cfg doesn't name it shaders:\n%s", cfg)
	}
	wantGame := prism.Game{Minecraft: "26.4", FabricLoader: "0.19.0", JavaArgs: "-XX:+UseZGC"}
	if got, err := inst.Game(); err != nil || got != wantGame {
		t.Errorf("got %+v, %v, want %+v", got, err, wantGame)
	}
	wantFiles := map[string]string{
		"mods/fabric-api.jar":        "the api",
		"mods/sodium.jar":            "a mod",
		"shaderpacks/bsl.zip":        "a shader",
		"resourcepacks/faithful.zip": "textures",
	}
	if got := files(t, inst.GameFolder()); !maps.Equal(got, wantFiles) {
		t.Errorf("the game has %v, want %v", got, wantFiles)
	}
	if got := m.entries(); !slices.Equal(got, []string{"mcplay-shaders"}) {
		t.Errorf("instances holds %v, want only the instance", got)
	}
	record := files(t, inst.Folder)["mcplay.json"]
	for name := range wantFiles {
		if !strings.Contains(record, name) {
			t.Errorf("the record doesn't have %s:\n%s", name, record)
		}
	}
	if _, err := m.launch(m.want()); err != nil {
		t.Errorf("launching the instance again: %v", err)
	}
}

func TestAFileModrinthDoesNotGiveLeavesNoInstance(t *testing.T) {
	m := newMac(t)
	want := m.want()
	down := errors.New("Modrinth is down")
	m.modrinth.Errs = map[string]error{m.modrinth.Versions[want.Items[2].Version][0].Address: down}
	_, err := m.launch(want)
	if !errors.Is(err, down) || !strings.HasPrefix(err.Error(), "bsl.zip can't be had from Modrinth") {
		t.Errorf("got %v", err)
	}
	if got := m.entries(); got != nil {
		t.Errorf("instances holds %v, want nothing", got)
	}
}

func TestAFileThatDoesNotMatchItsHashLeavesNoInstance(t *testing.T) {
	m := newMac(t)
	want := m.want()
	m.modrinth.Contents[m.modrinth.Versions[want.Items[1].Version][0].Address] = "something else"
	_, err := m.launch(want)
	if err == nil || err.Error() != "sodium.jar doesn't match its hash, so nothing in the game was changed. Launch again, and if that fails too, ask whoever made the set for a corrected file" {
		t.Errorf("got %v", err)
	}
	if got := m.entries(); got != nil {
		t.Errorf("instances holds %v, want nothing", got)
	}
}

func TestTwoItemsWithOneFileNameAreRefused(t *testing.T) {
	m := newMac(t)
	want := m.want()
	want.Items = append(want.Items, m.add(pack.Mod, "other", "Sodium.jar", "another mod"))
	_, err := m.launch(want)
	if err == nil || err.Error() != "sodium and other would both be the file mods/Sodium.jar, so nothing in the game was changed: ask whoever made the set for a file without one of them" {
		t.Errorf("got %v", err)
	}
	if len(m.modrinth.Downloaded) != 0 || m.entries() != nil {
		t.Errorf("downloaded %v, and instances holds %v, want nothing of either", m.modrinth.Downloaded, m.entries())
	}
}

func TestAnInstanceWithoutARecordIsLeftAlone(t *testing.T) {
	m := newMac(t)
	folder := filepath.Join(m.launcher.Folder, "instances", "mcplay-shaders")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "instance.cfg"), []byte("the player's"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := m.launch(m.want())
	if err == nil || !strings.HasPrefix(err.Error(), folder+" is in the way: mcplay didn't make that instance") {
		t.Errorf("got %v", err)
	}
	if got, want := files(t, folder), map[string]string{"instance.cfg": "the player's"}; !maps.Equal(got, want) {
		t.Errorf("the folder holds %v, want %v", got, want)
	}
}

func TestAStagingFolderLeftOverIsCleared(t *testing.T) {
	m := newMac(t)
	left := filepath.Join(m.launcher.Folder, "instances", ".mcplay-shaders", "instance", "minecraft", "mods")
	if err := os.MkdirAll(left, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(left, "old.jar"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	inst, err := m.launch(m.want())
	if err != nil {
		t.Fatal(err)
	}
	if _, found := files(t, inst.GameFolder())["mods/old.jar"]; found {
		t.Error("the instance has a file from the staging folder that was left over")
	}
	if got := m.entries(); !slices.Equal(got, []string{"mcplay-shaders"}) {
		t.Errorf("instances holds %v, want only the instance", got)
	}
}
