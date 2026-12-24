package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/listping/listpingtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/catalog"
	"github.com/andycondon/mc-managed/internal/mcsctl/gameserver"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/mcsctl/prism"
	"github.com/andycondon/mc-managed/internal/run"
)

// launching is an owner whose server runs Minecraft 1.21.11, with Prism Launcher
// on the machine and, among the Mac's packs, one called shaders that has a set for
// that version and one for 1.21.10, and one called light that has a set for it.
// light is the Mac's own pack. No API key is put there, since a launch needs none.
func launching(t *testing.T) owner {
	t.Helper()
	o := installed(t)
	o.withPrism()
	o.server.modrinth.Add("dhOld001", "DistantHorizons.jar", "made up")
	o.server.modrinth.AddMod("made-up-dh", "distanthorizons", "dhOld001", "dhNew001")
	o.server.running = pack.Running{Minecraft: "1.21.11", FabricLoader: "0.18.4", Mods: []string{"dhOld001"}}
	o.keep("light", pack.Set{Minecraft: "1.21.11"})
	o.keep("shaders", pack.Set{Minecraft: "1.21.10"})
	o.keep("shaders", pack.Set{
		Minecraft:     "1.21.11",
		PickedAgainst: pack.PickedAgainst{Mods: map[string]string{"distanthorizons": "dhOld001"}},
		Items:         []pack.Item{{Kind: pack.Mod, Project: "distanthorizons", Version: pack.ServerVersion}},
		LeftOut:       []pack.LeftOut{{Project: "made-up-menu", Why: "it isn't out for Minecraft 1.21.11 yet"}},
	})
	return o
}

// keep puts set among the Mac's packs, as the set of the pack called name.
func (o owner) keep(name string, set pack.Set) {
	o.t.Helper()
	folder := filepath.Join(o.places.Packs, name)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		o.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, set.Minecraft+".json"), []byte(setFile(o.t, set)), 0o600); err != nil {
		o.t.Fatal(err)
	}
}

// addSet runs mcsctl add-set with a file of set, as the player was sent it, and
// returns what it says.
func (o owner) addSet(name string, set pack.Set) string {
	o.t.Helper()
	file := filepath.Join(o.t.TempDir(), "sent.json")
	if err := os.WriteFile(file, []byte(setFile(o.t, set)), 0o600); err != nil {
		o.t.Fatal(err)
	}
	code, stdout, stderr := o.run("add-set", name, file)
	if code != 0 || stderr != "" {
		o.t.Fatalf("add-set: exit %d, stderr %q", code, stderr)
	}
	return stdout
}

// opened returns the open commands that were run.
func (o owner) opened() []run.Command {
	var found []run.Command
	for _, c := range o.server.ran {
		if c.Name == "open" {
			found = append(found, c)
		}
	}
	return found
}

// joining is the open command that starts pack's game and joins the server.
func joining(pack string) run.Command {
	return run.Command{Name: "open", Args: []string{
		"-n", "-b", "org.prismlauncher.PrismLauncher", "--args", "--launch", "mcsctl-" + pack, "--server", "play.example.com",
	}}
}

// started is what a launch of pack's game says last.
func started(pack string) string {
	return "The game of " + pack + " has started, and is joining the server.\n"
}

// starting is what a launch says while the game starts.
const starting = "mcsctl: Prism Launcher is starting the game. The first start can take some minutes, since Prism downloads the game then\n"

func TestLaunchStartsTheGameAndJoins(t *testing.T) {
	o := launching(t)
	code, stdout, stderr := o.run("launch", "shaders")
	if want := "mcsctl: files to get from Modrinth: 1\n" + starting; code != 0 || stderr != want {
		t.Errorf("exit %d, stderr %q, want %q", code, stderr, want)
	}
	golden(t, "launch.txt", stdout)
	mod := filepath.Join(o.prismFolder(), "instances", "mcsctl-shaders", "minecraft", "mods", "DistantHorizons.jar")
	if _, err := os.Stat(mod); err != nil {
		t.Errorf("the set's mod isn't in the instance: %v", err)
	}
	if got, want := o.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestLaunchWithoutAPackStartsThisMacsOwn(t *testing.T) {
	o := launching(t)
	code, stdout, stderr := o.run("launch")
	if code != 0 || !strings.HasSuffix(stdout, started("light")) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got, want := o.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestLaunchOfAnotherPackLeavesTheConfig(t *testing.T) {
	o := launching(t)
	before := o.read(o.places.Config)
	code, stdout, stderr := o.run("launch", "shaders")
	if code != 0 || !strings.HasSuffix(stdout, started("shaders")) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if after := o.read(o.places.Config); after != before {
		t.Errorf("the config is now:\n%s\nwant:\n%s", after, before)
	}
}

// memoryOf returns what pack's instance plays, as Prism Launcher has it.
func (o owner) memoryOf(pack string) prism.Game {
	o.t.Helper()
	inst, err := prism.Launcher{Folder: o.prismFolder()}.Instance(pack)
	if err != nil {
		o.t.Fatal(err)
	}
	game, err := inst.Game()
	if err != nil {
		o.t.Fatal(err)
	}
	return game
}

// The config of an installed owner has 6G.
func TestLaunchGivesEveryPackTheMemoryInTheConfig(t *testing.T) {
	o := launching(t)
	for _, pack := range []string{"shaders", "light"} {
		if code, _, stderr := o.run("launch", pack); code != 0 {
			t.Fatalf("%s: exit %d, stderr %q", pack, code, stderr)
		}
		if game := o.memoryOf(pack); game.Memory != 6144 {
			t.Errorf("%s has a limit of %d MiB, want 6144", pack, game.Memory)
		}
	}
}

// stopsBeforeAnything checks that a launch with args fails with says, before it
// runs a program, changes Prism Launcher's folder or asks the server or the infra
// repo.
func stopsBeforeAnything(t *testing.T, o owner, says string, args ...string) {
	t.Helper()
	o.server.serverAsked, o.server.infraAsked = false, false
	code, stdout, stderr := o.run(args...)
	if want := "mcsctl: " + says + "\n"; code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	if o.server.serverAsked {
		t.Error("asked the server, want not")
	}
	if o.server.infraAsked {
		t.Error("asked for the infra repo, want not")
	}
	if len(o.server.ran) != 0 {
		t.Errorf("ran %v, want nothing", o.server.ran)
	}
	if entries, err := os.ReadDir(o.prismFolder()); err != nil || len(entries) != 0 {
		t.Errorf("Prism Launcher's folder holds %v, %v, want nothing", entries, err)
	}
}

func TestLaunchWithNoPackAnywhereStartsNothing(t *testing.T) {
	o := launching(t)
	o.edit(`"pack": "light",`, "")
	stopsBeforeAnything(t, o, "no pack is named: name one, as in `mcsctl launch <pack>`, or set this Mac's own with `mcsctl config set pack <name>`", "launch")
}

func TestLaunchWithNoGameAddressStartsNothing(t *testing.T) {
	o := launching(t)
	o.edit(`"game-address": "play.example.com",`, "")
	stopsBeforeAnything(t, o, "this Mac has no game address to join: set it with `mcsctl config set game-address <address>`", "launch", "shaders")
}

func TestLaunchSaysWhenTheGameDidNotStart(t *testing.T) {
	o := launching(t)
	o.server.noGame = true
	code, stdout, stderr := o.run("launch", "shaders")
	if code != 1 || !strings.Contains(stderr, "mcsctl: the game didn't start") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if strings.Contains(stdout, "has started") {
		t.Errorf("stdout %q says that the game started", stdout)
	}
}

func TestLaunchReachesNothingElseOnTheHost(t *testing.T) {
	o := launching(t)
	o.server.Err = unreached
	o.server.hostAsked, o.server.storesAsked = false, false // the install isn't the launch
	code, stdout, stderr := o.run("launch", "shaders")
	if code != 0 || !strings.HasSuffix(stdout, started("shaders")) || strings.Contains(stderr, "warning") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if o.server.hostAsked || o.server.storesAsked {
		t.Errorf("the host was asked for: %v, and its stores: %v, want neither", o.server.hostAsked, o.server.storesAsked)
	}
	for _, c := range o.server.ran {
		if c.Name != "ps" && c.Name != "open" {
			t.Errorf("ran %v, want only ps and open", c)
		}
	}
}

func TestLaunchWithoutASetStops(t *testing.T) {
	o := launching(t)
	o.server.running.Minecraft = "1.21.12"
	code, stdout, stderr := o.run("launch", "shaders")
	want := "mcsctl: shaders has no set for Minecraft 1.21.12, which the server runs, so the game wasn't started. It is time to make one: follow docs/runbooks/client-packs.md in the mc-managed repo\n"
	if code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	if entries, err := os.ReadDir(o.prismFolder()); err != nil || len(entries) != 0 {
		t.Errorf("Prism Launcher's folder holds %v, %v, want nothing", entries, err)
	}
	if got := o.opened(); len(got) != 0 {
		t.Errorf("opened %v, want nothing", got)
	}
}

// plays launches the pack called name, which has to work, and then quits the game.
// It returns what the launch printed.
func (o owner) plays(name string) string {
	o.t.Helper()
	code, stdout, stderr := o.run("launch", name)
	if code != 0 {
		o.t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got, want := o.opened(), []run.Command{joining(name)}; !reflect.DeepEqual(got, want) {
		o.t.Errorf("opened %v, want %v", got, want)
	}
	o.quit()
	return stdout
}

// hasMods checks that the instance in folder has the mods called want, and no other.
func (o owner) hasMods(folder string, want ...string) {
	o.t.Helper()
	if got := o.modsOf(folder); !reflect.DeepEqual(got, want) {
		o.t.Errorf("%s has the mods %v, want %v", folder, got, want)
	}
}

func TestASetThatWasAddedIsPlayed(t *testing.T) {
	o := launching(t)
	o.addSet("cozy", o.nextSet("1.21.11"))
	stdout := o.plays("cozy")
	says(t, stdout, "Using the set of cozy for Minecraft 1.21.11.\n", "made-up-menu")
	o.hasMods("mcsctl-cozy", "DistantHorizons.jar", "zoom.jar")
}

func TestANewerFileReplacesTheSetThatIsPlayed(t *testing.T) {
	o := launching(t)
	o.plays("shaders")
	o.hasMods("mcsctl-shaders", "DistantHorizons.jar")

	says(t, o.addSet("shaders", o.nextSet("1.21.11")), "The set of shaders for Minecraft 1.21.11 was replaced.")
	o.plays("shaders")
	o.hasMods("mcsctl-shaders", "DistantHorizons.jar", "zoom.jar")
}

func TestLaunchGoesBackToAnOlderVersionsSet(t *testing.T) {
	o := launching(t)
	newer := o.nextSet("1.21.12")
	newer.Items = append(newer.Items, o.modAt("made-up-map", "mapNew01", "map.jar"))
	o.addSet("cozy", o.nextSet("1.21.11"))
	o.addSet("cozy", newer)

	o.server.running.Minecraft = "1.21.12"
	says(t, o.plays("cozy"), "Using the set of cozy for Minecraft 1.21.12.\n")
	o.hasMods("mcsctl-cozy", "DistantHorizons.jar", "map.jar", "zoom.jar")

	o.server.running.Minecraft = "1.21.11"
	says(t, o.plays("cozy"), "Using the set of cozy for Minecraft 1.21.11.\n")
	o.hasMods("mcsctl-cozy", "DistantHorizons.jar", "zoom.jar")
}

func TestLaunchOfAPackThisMacLacksStops(t *testing.T) {
	o := launching(t)
	code, stdout, stderr := o.run("launch", "shadres")
	want := "mcsctl: this Mac has no pack called \"shadres\": add a set's file that you were sent with `mcsctl add-set`, or make one as docs/runbooks/client-packs.md in the mc-managed repo says; did you mean `shaders`?\n"
	if code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	if entries, err := os.ReadDir(o.prismFolder()); err != nil || len(entries) != 0 {
		t.Errorf("Prism Launcher's folder holds %v, %v, want nothing", entries, err)
	}
	if got := o.opened(); len(got) != 0 {
		t.Errorf("opened %v, want nothing", got)
	}
}

func TestLaunchWithoutPrismSaysSo(t *testing.T) {
	o := launching(t)
	if err := os.Remove(o.prismFolder()); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := o.run("launch", "shaders")
	if code != 1 || !strings.Contains(stderr, "Prism Launcher has no folder on this Mac") || len(o.opened()) != 0 {
		t.Errorf("exit %d, stderr %q, opened %v", code, stderr, o.opened())
	}
}

// The other launch tests have stand-ins for Prism Launcher and Modrinth. This one
// only compares what mcsctl is built with, and runs and asks nothing.
func TestLaunchReachesPrismAndModrinth(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	folder, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	out := realOutside(runner)
	got, err := out.prism()
	if want := (prism.Launcher{Folder: filepath.Join(folder, "PrismLauncher"), Runner: runner, Pause: prismPause, StartLimit: prismStartLimit}); err != nil || got != want {
		t.Errorf("Prism Launcher is %+v, %v, want %+v", got, err, want)
	}
	if sites, ok := out.modrinth.(catalog.Sites); !ok || sites.Client == nil {
		t.Errorf("Modrinth is %+v, want the real sites with a client", out.modrinth)
	}
	if out.ask == nil {
		t.Error("nothing asks the game what the server runs")
	}
}

func TestLaunchSaysWhatItDid(t *testing.T) {
	o := launching(t)
	code, stdout, stderr := o.run("launch", "shaders")
	if code != 0 || !strings.HasSuffix(stderr, starting) || strings.Contains(stderr, "warning") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "launch.txt", stdout)
}

// runs is a server on that Minecraft and Fabric loader, with Distant Horizons at
// that version.
func runs(minecraft, loader, distantHorizons string) pack.Running {
	return pack.Running{Minecraft: minecraft, FabricLoader: loader, Mods: []string{distantHorizons}}
}

func TestLaunchFollowsTheServer(t *testing.T) {
	older := runs("1.21.11", "0.18.4", "dhOld001")
	newer := runs("1.21.12", "0.19.0", "dhNew001")
	for name, c := range map[string]struct {
		before, after pack.Running
		mods          []string
	}{
		"a release":                       {older, newer, []string{"DistantHorizons-new.jar", "zoom.jar"}},
		"an undo":                         {newer, older, []string{"DistantHorizons.jar"}},
		"only Fabric and a shared mod do": {older, runs("1.21.11", "0.19.0", "dhNew001"), []string{"DistantHorizons-new.jar"}},
	} {
		t.Run(name, func(t *testing.T) {
			o := launching(t)
			o.keep("shaders", o.nextSet("1.21.12"))
			o.server.running = c.before
			o.plays("shaders")
			o.server.running = c.after
			o.plays("shaders") // which checks that it joins
			game := o.memoryOf("shaders")
			if game.Minecraft != c.after.Minecraft || game.FabricLoader != c.after.FabricLoader {
				t.Errorf("the instance has Minecraft %s and Fabric %s, want %s and %s", game.Minecraft, game.FabricLoader, c.after.Minecraft, c.after.FabricLoader)
			}
			if got := o.modsOf("mcsctl-shaders"); !reflect.DeepEqual(got, c.mods) {
				t.Errorf("the instance has the mods %v, want %v", got, c.mods)
			}
		})
	}
}

func TestLaunchWithoutVersionsToReadUsesTheOnesTheSetWasPickedAgainst(t *testing.T) {
	for name, description := range map[string]string{
		"only the owner's line":            "A made up server",
		"a second line in an unknown form": "A made up server\nmcs2:0.19.0:dhNew001",
	} {
		t.Run(name, func(t *testing.T) {
			o := launching(t)
			running, err := pack.ReadRunning("1.21.11", description)
			if err != nil {
				t.Fatal(err)
			}
			o.server.running = running
			code, stdout, stderr := o.run("launch", "shaders")
			warning := "mcsctl: warning: the server gives no versions mcsctl can read, so this uses the ones the set was picked against\n"
			if code != 0 || !strings.HasPrefix(stderr, warning) || !strings.HasSuffix(stderr, starting) || !strings.HasSuffix(stdout, started("shaders")) {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if got, want := o.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
				t.Errorf("opened %v, want %v", got, want)
			}
			if game := o.memoryOf("shaders"); game.FabricLoader != "0.18.0" {
				t.Errorf("the instance has Fabric %s, want 0.18.0", game.FabricLoader)
			}
			o.hasMods("mcsctl-shaders", "DistantHorizons.jar")
		})
	}
}

// asking is a real Asker whose every connection is what dial gives. No name
// resolves, so it opens nothing.
func asking(dial func() (net.Conn, error)) func(context.Context, string) (pack.Running, error) {
	return gameserver.Asker{
		Dial: func(context.Context, string, string) (net.Conn, error) { return dial() },
		LookupSRV: func(context.Context, string, string, string) (string, []*net.SRV, error) {
			return "", nil, errors.New("no made up record")
		},
	}.Ask
}

func TestLaunchWithNoAnswerStartsTheGameAsItWasLeft(t *testing.T) {
	for name, dial := range map[string]func() (net.Conn, error){
		"nothing can be reached": func() (net.Conn, error) { return nil, errors.New("connection refused") },
		"the connection is closed with no data": func() (net.Conn, error) {
			ours, theirs := net.Pipe()
			go func() {
				listpingtest.Read(theirs)
				theirs.Close()
			}()
			return ours, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			o := launching(t)
			o.plays("shaders")
			o.addSet("shaders", o.nextSet("1.21.11"))
			before := o.filesOf("mcsctl-shaders")
			o.server.realAsk = asking(dial)
			code, stdout, stderr := o.run("launch", "shaders")
			warning := "mcsctl: warning: the server doesn't answer, so the game starts as the last launch left it: "
			if code != 0 || !strings.HasPrefix(stderr, warning) || stdout != "The game of shaders has started.\n" {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if got, want := o.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
				t.Errorf("opened %v, want %v", got, want)
			}
			if after := o.filesOf("mcsctl-shaders"); !reflect.DeepEqual(after, before) {
				t.Errorf("the instance changed from %v to %v", before, after)
			}
		})
	}
}

func TestLaunchWithNoAnswerAndNoGameStops(t *testing.T) {
	o := launching(t)
	o.server.silent = errors.New("made up silence")
	code, stdout, stderr := o.run("launch", "shaders")
	want := "mcsctl: the server doesn't answer, and shaders was never launched here: launch it once while the server answers: made up silence\n"
	if code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	if got := o.opened(); len(got) != 0 {
		t.Errorf("opened %v, want nothing", got)
	}
	if entries, err := os.ReadDir(o.prismFolder()); err != nil || len(entries) != 0 {
		t.Errorf("Prism Launcher's folder holds %v, %v, want nothing", entries, err)
	}
}

func TestLaunchWithNothingToChangeNeedsNothingFromModrinth(t *testing.T) {
	o := launching(t)
	o.plays("shaders")
	o.server.modrinth.Down = errors.New("made up outage")
	o.plays("shaders")
}

func TestLaunchNeverAsksForTheInfraRepo(t *testing.T) {
	o := launching(t)
	o.server.infraAsked = false
	o.plays("shaders")
	o.server.silent = errors.New("made up silence")
	o.plays("shaders")
	if o.server.infraAsked {
		t.Error("asked for the infra repo")
	}
}

func TestLaunchWithNoAnswerGivesTheGameTheMemoryInTheConfig(t *testing.T) {
	o := launching(t)
	o.plays("shaders")
	o.edit(`"6G"`, `"4G"`)
	o.server.silent = errors.New("made up silence")
	o.plays("shaders")
	if game := o.memoryOf("shaders"); game.Memory != 4096 {
		t.Errorf("the instance has a limit of %d MiB, want 4096", game.Memory)
	}
}
