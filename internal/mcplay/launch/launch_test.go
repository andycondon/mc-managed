package launch_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcplay/instance"
	"github.com/andycondon/mc-managed/internal/mcplay/launch"
	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/pack/packtest"
	"github.com/andycondon/mc-managed/internal/packfiles"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/versioned"
)

const address = "play.example.com"

// mac is a Mac in a temp folder, with a server to ask and stand-ins for
// Modrinth and the programs that are run.
type mac struct {
	t        *testing.T
	folder   string
	modrinth packtest.Modrinth
	running  pack.Running
	silent   error // why the server doesn't answer, or nil
	asked    int
	ps       string
	noOpen   bool          // Prism Launcher can't be opened
	ran      []run.Command // every open that was run
	log      []string      // what the player is told, in order
}

// newMac has the pack shaders, with sets for Minecraft 1.21.10 and 1.21.11, and
// a server on 1.21.11 whose versions differ from those the sets were picked
// against.
func newMac(t *testing.T) *mac {
	t.Helper()
	m := &mac{t: t, folder: t.TempDir()}
	if err := os.Mkdir(m.prismFolder(), 0o755); err != nil {
		t.Fatal(err)
	}
	m.modrinth.Add("dhOld001", "DistantHorizons.jar", "made up")
	m.modrinth.Add("dhNew001", "DistantHorizons-new.jar", "made up, newer")
	m.modrinth.AddMod("made-up-dh", "distanthorizons", "dhOld001", "dhNew001")
	m.running = pack.Running{Minecraft: "1.21.11", FabricLoader: "0.18.4", Mods: []string{"dhOld001"}}
	for _, minecraft := range []string{"1.21.10", "1.21.11"} {
		if _, _, err := m.packs().Add("shaders", m.setFile(set(minecraft))); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func set(minecraft string) pack.Set {
	return pack.Set{
		Minecraft:     minecraft,
		PickedAgainst: pack.PickedAgainst{FabricLoader: "0.19.0", Mods: map[string]string{"distanthorizons": "dhNew001"}},
		Items:         []pack.Item{{Kind: pack.Mod, Project: "distanthorizons", Version: pack.ServerVersion}},
		LeftOut:       []pack.LeftOut{{Project: "made-up-menu", Why: "it isn't out yet"}},
	}
}

func (m *mac) setFile(s pack.Set) string {
	m.t.Helper()
	data, err := versioned.Encode(pack.SetFormat, s)
	if err != nil {
		m.t.Fatal(err)
	}
	file := filepath.Join(m.t.TempDir(), "set.json")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		m.t.Fatal(err)
	}
	return file
}

func (m *mac) packs() packfiles.Folder { return packfiles.Folder(filepath.Join(m.folder, "packs")) }

func (m *mac) prismFolder() string { return filepath.Join(m.folder, "prism") }

func (m *mac) launcher() prism.Launcher {
	return prism.Launcher{Folder: m.prismFolder(), Runner: m, Pause: time.Millisecond, StartLimit: 50 * time.Millisecond}
}

// Run stands in for ps and open.
func (m *mac) Run(_ context.Context, c run.Command) (run.Result, error) {
	switch c.Name {
	case "ps":
		return run.Result{Stdout: []byte(m.ps)}, nil
	case "open":
		if m.noOpen {
			return run.Result{}, errors.New("made up refusal")
		}
		m.ran = append(m.ran, c)
		at := slices.Index(c.Args, "--launch")
		if at < 0 || at+1 == len(c.Args) {
			return run.Result{}, fmt.Errorf("open names no instance to launch: %v", c.Args)
		}
		m.ps += "\n/usr/bin/java -Djava.library.path=" + filepath.Join(m.prismFolder(), "instances", c.Args[at+1], "natives")
		return run.Result{}, nil
	}
	return run.Result{}, fmt.Errorf("%s isn't run in this test", c.Name)
}

func (m *mac) starter() launch.Starter {
	note := func(text string) { m.log = append(m.log, "note: "+text) }
	return launch.Starter{
		Packs: m.packs(),
		Games: instance.Updater{
			Prism: m.launcher(), Modrinth: &m.modrinth, Pause: time.Millisecond,
			Tell: func(format string, args ...any) { note(fmt.Sprintf(format, args...)) },
		},
		Address: address,
		Ask: func(_ context.Context, at string) (pack.Running, error) {
			if at != address {
				m.t.Errorf("asked %q, want %q", at, address)
			}
			m.asked++
			return m.running, m.silent
		},
		Say:  func(line string) { m.log = append(m.log, line) },
		Note: note,
		Warn: func(text string) { m.log = append(m.log, "warning: "+text) },
	}
}

// close ends the games, and forgets what was run and told.
func (m *mac) close() {
	m.ps, m.ran, m.log = "", nil, nil
}

// game is the Fabric loader and the mods of the instance that find returns for
// the named pack.
func (m *mac) game(find func(string) (prism.Instance, error), name string) (loader string, mods []string) {
	m.t.Helper()
	inst, err := find(name)
	if err != nil {
		m.t.Fatal(err)
	}
	game, err := inst.Game()
	if err != nil {
		m.t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(inst.GameFolder(), "mods"))
	if err != nil {
		m.t.Fatal(err)
	}
	for _, entry := range entries {
		mods = append(mods, entry.Name())
	}
	return game.FabricLoader, mods
}

// files is every file under the everyday instance, with its contents.
func (m *mac) files() map[string]string {
	m.t.Helper()
	inst, err := m.launcher().Instance("shaders")
	if err != nil {
		m.t.Fatal(err)
	}
	found := map[string]string{}
	err = filepath.WalkDir(filepath.Dir(inst.GameFolder()), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		found[path] = string(data)
		return err
	})
	if err != nil {
		m.t.Fatal(err)
	}
	return found
}

// opened checks that Prism Launcher was asked for that instance alone, with the
// server's address or none.
func (m *mac) opened(name, server string) {
	m.t.Helper()
	want := []string{"-n", "-b", "org.prismlauncher.PrismLauncher", "--args", "--launch", name}
	if server != "" {
		want = append(want, "--server", server)
	}
	if len(m.ran) != 1 || !slices.Equal(m.ran[0].Args, want) {
		m.t.Errorf("opened %v, want %v", m.ran, want)
	}
}

func (m *mac) told(want []string) {
	m.t.Helper()
	if !slices.Equal(m.log, want) {
		m.t.Errorf("told\n%s\nwant\n%s", strings.Join(m.log, "\n"), strings.Join(want, "\n"))
	}
}

func (m *mac) has(find func(string) (prism.Instance, error), name, loader string, mods ...string) {
	m.t.Helper()
	gotLoader, gotMods := m.game(find, name)
	if gotLoader != loader || !slices.Equal(gotMods, mods) {
		m.t.Errorf("the instance has Fabric %s and mods %v, want %s and %v", gotLoader, gotMods, loader, mods)
	}
}

const (
	using      = "Using the set of shaders for Minecraft 1.21.11."
	leavesOut  = "It leaves out:"
	menu       = "  - made-up-menu: it isn't out yet"
	oneFile    = "note: files to get from Modrinth: 1"
	starting   = "note: Prism Launcher is starting the game. The first start can take some minutes, since Prism downloads the game then"
	started    = "The game of shaders has started."
	joined     = "The game of shaders has started, and is joining the server."
	instead    = ", so this uses the ones the set was picked against. If the game can't join, "
	serverGame = "The game of shaders in Prism Launcher has Minecraft 1.21.11 and Fabric 0.18.4."
	pickedGame = "The game of shaders in Prism Launcher has Minecraft 1.21.11 and Fabric 0.19.0."
)

func TestAStart(t *testing.T) {
	silence := errors.New("made up silence")
	noVersions := func(why pack.NoVersions) func(*mac) {
		return func(m *mac) { m.running = pack.Running{Minecraft: "1.21.11", Why: why} }
	}
	pickedWith := func(warning string) []string {
		return []string{using, leavesOut, menu, "warning: " + warning, oneFile, pickedGame, starting, joined}
	}
	fromServer := []string{using, leavesOut, menu, oneFile, serverGame, starting, joined}
	for _, row := range []struct {
		name   string
		before bool // the pack was started here before
		change func(*mac)
		log    []string
		loader string
		mod    string
	}{
		{
			name: "the server answers with its versions", change: func(*mac) {},
			log: fromServer, loader: "0.18.4", mod: "DistantHorizons.jar",
		},
		{
			name: "the server answers without versions that can be read: it says none", change: noVersions(pack.NoVersionsLine),
			log: pickedWith("the server doesn't say which versions of Fabric and its mods it runs" + instead +
				"tell the server's owner, whose next `mcsctl release` adds them to its description"),
			loader: "0.19.0", mod: "DistantHorizons-new.jar",
		},
		{
			name: "the server answers without versions that can be read: they are in another form", change: noVersions(pack.VersionsInOtherForm),
			log: pickedWith("the server gives its versions in a form this mcplay doesn't know" + instead +
				"run `mcplay update` and launch again"),
			loader: "0.19.0", mod: "DistantHorizons-new.jar",
		},
		{
			name: "the server answers without versions that can be read: they are damaged", change: noVersions(pack.VersionsDamaged),
			log: pickedWith("the versions in the server's description can't be read" + instead +
				"tell the server's owner, whose next `mcsctl release` writes them again"),
			loader: "0.19.0", mod: "DistantHorizons-new.jar",
		},
		{
			name: "the server doesn't answer, and the pack was started here before", before: true,
			change: func(m *mac) { m.silent = silence },
			log: []string{
				"warning: the server doesn't answer, so the game starts as the last launch left it: made up silence",
				starting, started,
			},
			loader: "0.18.4", mod: "DistantHorizons.jar",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			m := newMac(t)
			if row.before {
				if err := m.starter().Play(t.Context(), "shaders"); err != nil {
					t.Fatal(err)
				}
				m.close()
			}
			row.change(m)
			if err := m.starter().Play(t.Context(), "shaders"); err != nil {
				t.Fatal(err)
			}
			m.told(row.log)
			m.opened("mcplay-shaders", address)
			m.has(m.launcher().Instance, "shaders", row.loader, row.mod)
		})
	}

	for _, row := range []struct {
		name   string
		change func(*mac)
		err    string
	}{
		{
			name:   "the pack has no set for the server's Minecraft version",
			change: func(m *mac) { m.running.Minecraft = "1.21.12" },
			err:    "shaders has no set for Minecraft 1.21.12, which the server runs",
		},
		{
			name:   "the server doesn't answer, and the pack was never started here",
			change: func(m *mac) { m.silent = silence },
			err:    "the server doesn't answer, and shaders was never launched here: launch it once while the server answers: made up silence",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			m := newMac(t)
			row.change(m)
			err := m.starter().Play(t.Context(), "shaders")
			if err == nil || !strings.Contains(err.Error(), row.err) {
				t.Errorf("error %v, want %q", err, row.err)
			}
			m.told(nil)
			if len(m.ran) != 0 {
				t.Errorf("opened %v, want nothing", m.ran)
			}
			if entries, err := os.ReadDir(m.prismFolder()); err != nil || len(entries) != 0 {
				t.Errorf("Prism Launcher's folder holds %v, %v, want nothing", entries, err)
			}
		})
	}

	t.Run("a second start with nothing new works while Modrinth is down", func(t *testing.T) {
		m := newMac(t)
		if err := m.starter().Play(t.Context(), "shaders"); err != nil {
			t.Fatal(err)
		}
		m.close()
		m.modrinth.Down = errors.New("made up outage")
		if err := m.starter().Play(t.Context(), "shaders"); err != nil {
			t.Fatal(err)
		}
		m.told([]string{using, leavesOut, menu, serverGame, starting, joined})
		m.opened("mcplay-shaders", address)
		m.has(m.launcher().Instance, "shaders", "0.18.4", "DistantHorizons.jar")
	})
}

func TestATry(t *testing.T) {
	trying := func(file string) []string {
		return []string{"Trying the set of shaders for Minecraft 1.21.11, from " + file + ".", leavesOut, menu}
	}
	const copying = "note: making a copy of the instance of shaders to try the set in, which can take a while"
	for _, row := range []struct {
		name   string
		change func(*mac)
		log    []string // after the set's own lines
		server string   // the address the game is given
		loader string
		mod    string
	}{
		{
			name: "the server runs the set's Minecraft version", change: func(*mac) {},
			log:    []string{copying, serverGame, starting, joined},
			server: address, loader: "0.18.4", mod: "DistantHorizons.jar",
		},
		{
			name:   "the server runs another Minecraft version",
			change: func(m *mac) { m.running.Minecraft = "1.21.12" },
			log: []string{
				copying, oneFile, pickedGame, starting,
				"The game of shaders has started. It doesn't join the server, which runs Minecraft 1.21.12, and the set is for Minecraft 1.21.11: try the set in a single-player world.",
			},
			loader: "0.19.0", mod: "DistantHorizons-new.jar",
		},
		{
			name:   "the server doesn't answer",
			change: func(m *mac) { m.silent = errors.New("made up silence") },
			log: []string{
				"warning: the server doesn't answer, so this uses the versions that are the set's own: made up silence",
				copying, oneFile, pickedGame, starting, started,
			},
			loader: "0.19.0", mod: "DistantHorizons-new.jar",
		},
		{
			name:   "the server runs the set's Minecraft version and gives no versions",
			change: func(m *mac) { m.running = pack.Running{Minecraft: "1.21.11", Why: pack.VersionsDamaged} },
			log: []string{
				"warning: the versions in the server's description can't be read" + instead +
					"tell the server's owner, whose next `mcsctl release` writes them again",
				copying, oneFile, pickedGame, starting, joined,
			},
			server: address, loader: "0.19.0", mod: "DistantHorizons-new.jar",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			m := newMac(t)
			if err := m.starter().Play(t.Context(), "shaders"); err != nil {
				t.Fatal(err)
			}
			m.close()
			before := m.files()
			row.change(m)
			file := m.setFile(set("1.21.11"))
			if err := m.starter().Try(t.Context(), "shaders", file); err != nil {
				t.Fatal(err)
			}
			m.told(append(trying(file), row.log...))
			m.opened("try-mcplay-shaders", row.server)
			m.has(m.launcher().TryInstance, "shaders", row.loader, row.mod)
			if after := m.files(); !maps.Equal(after, before) {
				t.Errorf("the everyday instance changed from %v to %v", before, after)
			}
		})
	}

	t.Run("a set that leaves nothing out", func(t *testing.T) {
		m := newMac(t)
		whole := set("1.21.11")
		whole.LeftOut = nil
		file := m.setFile(whole)
		if err := m.starter().Try(t.Context(), "shaders", file); err != nil {
			t.Fatal(err)
		}
		m.told([]string{
			"Trying the set of shaders for Minecraft 1.21.11, from " + file + ".",
			oneFile, serverGame, starting, joined,
		})
	})

	t.Run("a pack this Mac lacks", func(t *testing.T) {
		m := newMac(t)
		if err := m.starter().Try(t.Context(), "light", m.setFile(set("1.21.11"))); err != nil {
			t.Fatal(err)
		}
		m.opened("try-mcplay-light", address)
		m.has(m.launcher().TryInstance, "light", "0.18.4", "DistantHorizons.jar")
		if _, err := os.Stat(filepath.Join(string(m.packs()), "light")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("light among the packs on this Mac: %v, want no folder", err)
		}
	})
}

func TestAStartThatFailsStartsNoGame(t *testing.T) {
	play := func(name string) func(*mac) error {
		return func(m *mac) error { return m.starter().Play(context.Background(), name) }
	}
	for _, row := range []struct {
		name  string
		start func(*mac) error
		err   string
		asked int
	}{
		{name: "a pack this Mac lacks", start: play("light"), err: `this Mac has no pack called "light"`, asked: 1},
		{
			name: "a file to try that can't be read",
			start: func(m *mac) error {
				return m.starter().Try(context.Background(), "shaders", filepath.Join(m.folder, "none.json"))
			},
			err: "none.json can't be tried, so nothing was changed",
		},
		{
			name: "Modrinth is down when it is needed",
			start: func(m *mac) error {
				m.modrinth.Down = errors.New("made up outage")
				return play("shaders")(m)
			},
			err: "made up outage", asked: 1,
		},
		{
			name: "Prism Launcher can't be opened",
			start: func(m *mac) error {
				m.noOpen = true
				return play("shaders")(m)
			},
			err: "Prism Launcher can't be opened", asked: 1,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			m := newMac(t)
			err := row.start(m)
			if err == nil || !strings.Contains(err.Error(), row.err) {
				t.Errorf("error %v, want %q", err, row.err)
			}
			if m.asked != row.asked {
				t.Errorf("asked the server %d times, want %d", m.asked, row.asked)
			}
			if len(m.ran) != 0 {
				t.Errorf("opened %v, want nothing", m.ran)
			}
			if told := strings.Join(m.log, "\n"); strings.Contains(told, "has started") {
				t.Errorf("told %q", told)
			}
		})
	}
}
