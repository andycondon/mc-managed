package instance_test

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
)

const copying = "making a copy of the instance of %s to try the set in, which can take a while"

func (m *mac) try(want pack.Want) (prism.Instance, error) {
	return m.updater().Try(m.t.Context(), "shaders", want)
}

// tried is try, for a try that has to succeed.
func (m *mac) tried(want pack.Want) prism.Instance {
	m.t.Helper()
	inst, err := m.try(want)
	if err != nil {
		m.t.Fatal(err)
	}
	return inst
}

// checkInstances checks what is in the instances folder.
func (m *mac) checkInstances(want ...string) {
	m.t.Helper()
	if got := m.entries(); !slices.Equal(got, want) {
		m.t.Errorf("instances holds %v, want %v", got, want)
	}
}

func symlink(t *testing.T, to, link string) {
	t.Helper()
	if err := os.Symlink(to, link); err != nil {
		t.Fatal(err)
	}
}

// setInCfg replaces old with new in the instance's instance.cfg.
func setInCfg(t *testing.T, inst prism.Instance, old, new string) {
	t.Helper()
	cfg := files(t, inst.Folder)["instance.cfg"]
	if !strings.Contains(cfg, old) {
		t.Fatalf("instance.cfg has no %q:\n%s", old, cfg)
	}
	write(t, inst.Folder, "instance.cfg", strings.Replace(cfg, old, new, 1))
}

func TestATryLeavesTheEverydayInstanceAsItWas(t *testing.T) {
	m, _, everyday := launched(t)
	own := map[string]string{
		"options.txt":                    "key_jump:x",
		"saves/w/level.dat":              "a world",
		"Distant_Horizons_server_data/x": "far terrain",
		"mods/mine.jar":                  "added by hand",
	}
	for name, content := range own {
		write(t, everyday.GameFolder(), name, content)
	}
	// The player has Prism join a server when they launch.
	setInCfg(t, everyday, "[General]\n", "[General]\nJoinServerOnLaunch=true\nJoinServerOnLaunchAddress=mc.example\n")
	before := files(t, everyday.Folder)

	set := without(m.newer("26.5"), "sodium")
	inst := m.tried(set)
	write(t, inst.GameFolder(), "options.txt", "key_jump:z")
	write(t, inst.GameFolder(), "saves/w/level.dat", "a world played in")

	checkFiles(t, everyday.Folder, before)
	if want := filepath.Join(m.launcher.Folder, "instances", "try-mcplay-shaders"); inst.Folder != want {
		t.Errorf("the instance is %s, want %s", inst.Folder, want)
	}
	wantFiles := maps.Clone(own)
	maps.Copy(wantFiles, setFiles("26.5"))
	delete(wantFiles, "mods/sodium-26.5.jar")
	wantFiles["options.txt"] = "key_jump:z"
	wantFiles["saves/w/level.dat"] = "a world played in"
	checkFiles(t, inst.GameFolder(), wantFiles)
	checkGame(t, inst, prism.Game{Minecraft: "26.5", FabricLoader: "0.19.0", JavaArgs: "-XX:+UseZGC"})
	if cfg := files(t, inst.Folder)["instance.cfg"]; !strings.Contains(cfg, "\nname=\"shaders (try)\"\n") {
		t.Errorf("instance.cfg doesn't name it shaders (try):\n%s", cfg)
	}
	if cfg := files(t, inst.Folder)["instance.cfg"]; !strings.Contains(cfg, "\nJoinServerOnLaunch=false\n") {
		t.Errorf("instance.cfg doesn't turn off joining a server:\n%s", cfg)
	}
	if !slices.Contains(m.said, copying) {
		t.Errorf("said %q", m.said)
	}
	m.checkInstances("mcplay-shaders", "try-mcplay-shaders")
}

func TestALaterTryKeepsTheCopy(t *testing.T) {
	m, _, _ := launched(t)
	inst := m.tried(m.newer("26.5"))
	write(t, inst.GameFolder(), "saves/made-in-the-try/level.dat", "a world")
	m.said = nil
	m.tried(m.newer("26.6"))
	wantFiles := setFiles("26.6")
	wantFiles["saves/made-in-the-try/level.dat"] = "a world"
	checkFiles(t, inst.GameFolder(), wantFiles)
	if slices.Contains(m.said, copying) {
		t.Errorf("copied again: said %q", m.said)
	}
}

func TestATryWithoutAnEverydayInstanceMakesOnlyTheTryOne(t *testing.T) {
	m := newMac(t)
	inst := m.tried(m.newer("26.5"))
	checkFiles(t, inst.GameFolder(), setFiles("26.5"))
	if cfg := files(t, inst.Folder)["instance.cfg"]; !strings.Contains(cfg, "\nname=\"shaders (try)\"\n") {
		t.Errorf("instance.cfg doesn't name it shaders (try):\n%s", cfg)
	}
	m.checkInstances("try-mcplay-shaders")
}

func TestAFailedDownloadLeavesTheCopyForTheNextTry(t *testing.T) {
	m, _, everyday := launched(t)
	before := files(t, everyday.Folder)
	set := m.newer("26.5")
	m.modrinth.Errs = map[string]error{m.modrinth.Versions[set.Items[2].Version][0].Address: errors.New("Modrinth is down")}
	if _, err := m.try(set); err == nil {
		t.Fatal("tried a set that can't be had")
	}
	checkFiles(t, everyday.Folder, before)
	m.checkInstances("mcplay-shaders", "try-mcplay-shaders")

	m.modrinth.Errs = nil
	checkFiles(t, m.tried(set).GameFolder(), setFiles("26.5"))
}

func TestAnEverydayInstanceThatCannotBeCopiedIsRefused(t *testing.T) {
	const running = "the game of shaders is already running, so nothing was changed: quit it, then launch again"
	playing := func(inst prism.Instance) string {
		return "java -Djava.library.path=" + inst.Folder + "/natives -cp x\n"
	}
	for name, c := range map[string]struct {
		spoil func(m *mac, everyday prism.Instance)
		says  string // <everyday> stands for the everyday instance's folder
		early bool   // refused before anything is said of copying
	}{
		"its game is running": {func(m *mac, everyday prism.Instance) {
			m.ps = []string{playing(everyday)}
		}, running, true},
		"its game starts while it is copied": {func(m *mac, everyday prism.Instance) {
			m.ps = []string{"", playing(everyday)}
		}, running, false},
		"it has no record": {func(m *mac, everyday prism.Instance) {
			if err := os.Remove(filepath.Join(everyday.Folder, "mcplay.json")); err != nil {
				t.Fatal(err)
			}
		}, "<everyday> is in the way: mcplay didn't make that instance, so it isn't changed. Rename or remove its folder, then launch again", true},
		"Prism's file is in a format that mcplay doesn't know": {func(m *mac, everyday prism.Instance) {
			setInCfg(m.t, everyday, "ConfigVersion=1.3", "ConfigVersion=1.4")
		}, `Prism Launcher's file <everyday>/instance.cfg can't be used: it is in format "1.4", and mcplay knows only 1.2 and 1.3, so run ` + "`mcplay update`", true},
	} {
		t.Run(name, func(t *testing.T) {
			m, want, everyday := launched(t)
			c.spoil(m, everyday)
			before := files(t, everyday.Folder)
			says := strings.ReplaceAll(c.says, "<everyday>", everyday.Folder)
			m.said = nil
			if _, err := m.try(want); err == nil || err.Error() != says {
				t.Errorf("got %v, want %q", err, says)
			}
			if c.early && slices.Contains(m.said, copying) {
				t.Errorf("began to copy: said %q", m.said)
			}
			checkFiles(t, everyday.Folder, before)
			m.checkInstances("mcplay-shaders")
		})
	}
}

func TestATryCopiesWhatALinkPointsTo(t *testing.T) {
	m, want, everyday := launched(t)
	outside := t.TempDir()
	write(t, outside, "options.txt", "key_jump:x")
	write(t, outside, "saves/w/level.dat", "a world")
	symlink(t, filepath.Join(outside, "options.txt"), filepath.Join(everyday.GameFolder(), "options.txt"))
	symlink(t, filepath.Join(outside, "saves"), filepath.Join(everyday.GameFolder(), "saves"))
	before := files(t, outside)

	inst := m.tried(want)
	err := filepath.WalkDir(inst.Folder, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type()&fs.ModeSymlink != 0 {
			t.Errorf("%s is a link", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got := files(t, inst.GameFolder())
	if got["options.txt"] != "key_jump:x" || got["saves/w/level.dat"] != "a world" {
		t.Errorf("the copy has %v", got)
	}
	write(t, inst.GameFolder(), "options.txt", "key_jump:z")
	write(t, inst.GameFolder(), "saves/w/level.dat", "a world played in")
	checkFiles(t, outside, before)
}

func TestALinkBackIntoWhatIsCopiedEndsTheTry(t *testing.T) {
	for name, to := range map[string]func(m *mac, everyday prism.Instance) string{
		"to the instance itself": func(_ *mac, everyday prism.Instance) string { return everyday.Folder },
		"to the instances folder, where the copy is made": func(_ *mac, everyday prism.Instance) string {
			return filepath.Dir(everyday.Folder)
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, want, everyday := launched(t)
			link := filepath.Join(everyday.GameFolder(), "back")
			symlink(t, to(m, everyday), link)
			_, err := m.try(want)
			if err == nil || !strings.Contains(err.Error(), "is a link that leads back into a folder that is being copied") {
				t.Errorf("got %v", err)
			}
			m.checkInstances("mcplay-shaders")
		})
	}
}
