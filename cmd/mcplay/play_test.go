package main

import (
	"context"
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/listping/listpingtest"
	"github.com/andycondon/mc-managed/internal/mcplay/gameserver"
	"github.com/andycondon/mc-managed/internal/mcplay/modrinth"
	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/pack/packtest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/versioned"
)

// launching is a player whose server runs Minecraft 1.21.11, with Prism Launcher
// on the machine and, among the Mac's packs, one called shaders that has a set for
// that version and one for 1.21.10, and one called light that has a set for it.
// light is the Mac's own pack.
func launching(t *testing.T) player {
	t.Helper()
	p := newPlayer(t)
	for _, setting := range [][2]string{{"pack", "light"}, {"game-address", "play.example.com"}, {"game-memory", "6G"}} {
		if code, _, stderr := p.run("config", "set", setting[0], setting[1]); code != 0 {
			t.Fatalf("config set %s: exit %d, stderr %q", setting[0], code, stderr)
		}
	}
	p.withPrism()
	p.server.modrinth.Add("dhOld001", "DistantHorizons.jar", "made up")
	p.server.modrinth.AddMod("made-up-dh", "distanthorizons", "dhOld001", "dhNew001")
	p.server.running = pack.Running{Minecraft: "1.21.11", FabricLoader: "0.18.4", Mods: []string{"dhOld001"}}
	p.keep("light", pack.Set{Minecraft: "1.21.11"})
	p.keep("shaders", pack.Set{Minecraft: "1.21.10"})
	p.keep("shaders", pack.Set{
		Minecraft:     "1.21.11",
		PickedAgainst: pack.PickedAgainst{Mods: map[string]string{"distanthorizons": "dhOld001"}},
		Items:         []pack.Item{{Kind: pack.Mod, Project: "distanthorizons", Version: pack.ServerVersion}},
		LeftOut:       []pack.LeftOut{{Project: "made-up-menu", Why: "it isn't out for Minecraft 1.21.11 yet"}},
	})
	return p
}

// keep puts set among the Mac's packs, as the set of the pack called name.
func (p player) keep(name string, set pack.Set) {
	p.t.Helper()
	folder := filepath.Join(p.places.Packs, name)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, set.Minecraft+".json"), []byte(setFile(p.t, set)), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

// addSet runs mcplay add with a file of set, as the player was sent it, and
// returns what it says.
func (p player) addSet(name string, set pack.Set) string {
	p.t.Helper()
	file := filepath.Join(p.t.TempDir(), "sent.json")
	if err := os.WriteFile(file, []byte(setFile(p.t, set)), 0o600); err != nil {
		p.t.Fatal(err)
	}
	code, stdout, stderr := p.run("add", name, file)
	if code != 0 || stderr != "" {
		p.t.Fatalf("add: exit %d, stderr %q", code, stderr)
	}
	return stdout
}

// opened returns the open commands that were run.
func (p player) opened() []run.Command {
	var found []run.Command
	for _, c := range p.server.ran {
		if c.Name == "open" {
			found = append(found, c)
		}
	}
	return found
}

// joining is the open command that starts pack's game and joins the server.
func joining(pack string) run.Command {
	return run.Command{Name: "open", Args: []string{
		"-n", "-b", "org.prismlauncher.PrismLauncher", "--args", "--launch", "mcplay-" + pack, "--server", "play.example.com",
	}}
}

// started is what a launch of pack's game says last.
func started(pack string) string {
	return "The game of " + pack + " has started, and is joining the server.\n"
}

// starting is what a launch says while the game starts.
const starting = "mcplay: Prism Launcher is starting the game. The first start can take some minutes, since Prism downloads the game then\n"

func TestLaunchStartsTheGameAndJoins(t *testing.T) {
	p := launching(t)
	code, stdout, stderr := p.run("shaders")
	if want := "mcplay: files to get from Modrinth: 1\n" + starting; code != 0 || stderr != want {
		t.Errorf("exit %d, stderr %q, want %q", code, stderr, want)
	}
	golden(t, "play.txt", stdout)
	mod := filepath.Join(p.prismFolder(), "instances", "mcplay-shaders", "minecraft", "mods", "DistantHorizons.jar")
	if _, err := os.Stat(mod); err != nil {
		t.Errorf("the set's mod isn't in the instance: %v", err)
	}
	if got, want := p.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestLaunchWithoutAPackStartsThisMacsOwn(t *testing.T) {
	p := launching(t)
	code, stdout, stderr := p.run()
	if code != 0 || !strings.HasSuffix(stdout, started("light")) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got, want := p.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestLaunchOfAnotherPackLeavesTheConfig(t *testing.T) {
	p := launching(t)
	before := p.read(p.places.Config)
	code, stdout, stderr := p.run("shaders")
	if code != 0 || !strings.HasSuffix(stdout, started("shaders")) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if after := p.read(p.places.Config); after != before {
		t.Errorf("the config is now:\n%s\nwant:\n%s", after, before)
	}
}

// memoryOf returns what pack's instance plays, as Prism Launcher has it.
func (p player) memoryOf(pack string) prism.Game {
	p.t.Helper()
	inst, err := prism.Launcher{Folder: p.prismFolder()}.Instance(pack)
	if err != nil {
		p.t.Fatal(err)
	}
	game, err := inst.Game()
	if err != nil {
		p.t.Fatal(err)
	}
	return game
}

// A player who names no amount gets the one Prism Launcher has.
func TestLaunchWithoutAnAmountLeavesPrismsOwn(t *testing.T) {
	p := newPlayer(t)
	p.withPrism()
	p.server.running = pack.Running{Minecraft: "1.21.11", FabricLoader: "0.18.4"}
	p.keep("shaders", pack.Set{Minecraft: "1.21.11"})
	if code, _, stderr := p.run("config", "set", "game-address", "play.example.com"); code != 0 {
		t.Fatalf("config set: exit %d, stderr %q", code, stderr)
	}
	p.plays("shaders")
	if game := p.memoryOf("shaders"); game.Memory != 0 {
		t.Errorf("the instance has a limit of %d MiB, want none of its own", game.Memory)
	}
}

// launching puts 6G in the config.
func TestLaunchGivesEveryPackTheMemoryInTheConfig(t *testing.T) {
	p := launching(t)
	for _, pack := range []string{"shaders", "light"} {
		if code, _, stderr := p.run(pack); code != 0 {
			t.Fatalf("%s: exit %d, stderr %q", pack, code, stderr)
		}
		if game := p.memoryOf(pack); game.Memory != 6144 {
			t.Errorf("%s has a limit of %d MiB, want 6144", pack, game.Memory)
		}
	}
}

// stopsBeforeAnything checks that a launch with args fails with says, before it
// runs a program, changes Prism Launcher's folder or asks the server.
func stopsBeforeAnything(t *testing.T, p player, says string, args ...string) {
	t.Helper()
	p.server.serverAsked = false
	code, stdout, stderr := p.run(args...)
	if want := "mcplay: " + says + "\n"; code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	if p.server.serverAsked {
		t.Error("asked the server, want not")
	}
	if len(p.server.ran) != 0 {
		t.Errorf("ran %v, want nothing", p.server.ran)
	}
	if entries, err := os.ReadDir(p.prismFolder()); err != nil || len(entries) != 0 {
		t.Errorf("Prism Launcher's folder holds %v, %v, want nothing", entries, err)
	}
}

func TestLaunchWithNoPackAnywhereStartsNothing(t *testing.T) {
	p := launching(t)
	p.edit(",\n  \"pack\": \"light\"", "")
	stopsBeforeAnything(t, p, "no pack is named: name one, as in `mcplay <pack>`, or set this Mac's own with `mcplay config set pack <name>`")
}

// noAddress is what a start says when there is no game address and no one gives
// one.
const noAddress = "this Mac has no game address to join: set it with `mcplay config set game-address <address>`"

// withoutAddress is launching with no game address in the config.
func withoutAddress(t *testing.T) player {
	t.Helper()
	p := launching(t)
	p.edit(`"game-address": "play.example.com",`, "")
	return p
}

func TestTheFirstStartAsksForTheAddressAndTheNextDoesNot(t *testing.T) {
	p := launching(t)
	before := p.read(p.places.Config)
	p.edit(`"game-address": "play.example.com",`, "")
	p.answers = strings.NewReader("  play.example.com \n")
	code, stdout, stderr := p.run()
	if code != 0 || !strings.HasSuffix(stdout, started("light")) {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	says(t, stdout, "server's address", "The address is kept", "`mcplay config set game-address <address>`")
	if after := p.read(p.places.Config); after != before {
		t.Errorf("the config is now:\n%s\nwant:\n%s", after, before)
	}
	_, shown, _ := p.run("config")
	says(t, shown, "play.example.com", "6G", "light")

	p.quit()
	p.answers = nil
	code, stdout, stderr = p.run()
	if code != 0 || !strings.HasSuffix(stdout, started("light")) || strings.Contains(stdout, "address") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got, want := p.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestAnAddressThatCannotBeOneIsNotKept(t *testing.T) {
	const bad, wrong = "not an address\n", `game-address is "not an address", which isn't a server's address`

	p := withoutAddress(t)
	before := p.read(p.places.Config)
	p.answers = strings.NewReader(bad)
	code, stdout, stderr := p.run()
	if code != 1 || stderr != "mcplay: "+noAddress+"\n" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	says(t, stdout, wrong)
	if after := p.read(p.places.Config); after != before {
		t.Errorf("the config is now:\n%s\nwant:\n%s", after, before)
	}
	if p.server.serverAsked || len(p.server.ran) != 0 {
		t.Errorf("asked the server: %v, ran %v, want neither", p.server.serverAsked, p.server.ran)
	}

	p.answers = strings.NewReader(bad + "play.example.com\n")
	code, stdout, stderr = p.run()
	if code != 0 || !strings.HasSuffix(stdout, started("light")) {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	says(t, stdout, wrong)
	says(t, p.read(p.places.Config), `"game-address": "play.example.com"`)
	if got, want := p.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestAStartWithNoOneToAskGivesTheCommandThatSetsTheAddress(t *testing.T) {
	p := withoutAddress(t)
	before := p.read(p.places.Config)
	stopsBeforeAnything(t, p, noAddress, "shaders")

	p.answers = strings.NewReader("")
	code, _, stderr := p.run("shaders")
	if code != 1 || stderr != "mcplay: "+noAddress+"\n" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if p.server.serverAsked || len(p.server.ran) != 0 {
		t.Errorf("asked the server: %v, ran %v, want neither", p.server.serverAsked, p.server.ran)
	}
	if after := p.read(p.places.Config); after != before {
		t.Errorf("the config is now:\n%s\nwant:\n%s", after, before)
	}
}

func TestLaunchSaysWhenTheGameDidNotStart(t *testing.T) {
	p := launching(t)
	p.server.noGame = true
	code, stdout, stderr := p.run("shaders")
	if code != 1 || !strings.Contains(stderr, "mcplay: the game didn't start") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if strings.Contains(stdout, "has started") {
		t.Errorf("stdout %q says that the game started", stdout)
	}
}

func TestLaunchReachesNothingElseOnTheHost(t *testing.T) {
	p := launching(t)
	code, stdout, stderr := p.run("shaders")
	if code != 0 || !strings.HasSuffix(stdout, started("shaders")) || strings.Contains(stderr, "warning") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	for _, c := range p.server.ran {
		if c.Name != "ps" && c.Name != "open" {
			t.Errorf("ran %v, want only ps and open", c)
		}
	}
}

func TestLaunchWithoutASetStops(t *testing.T) {
	p := launching(t)
	p.server.running.Minecraft = "1.21.12"
	code, stdout, stderr := p.run("shaders")
	want := "mcplay: shaders has no set for Minecraft 1.21.12, which the server runs, so the game wasn't started. It is time to make one: follow docs/runbooks/client-packs.md in the mc-managed repo\n"
	if code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	if entries, err := os.ReadDir(p.prismFolder()); err != nil || len(entries) != 0 {
		t.Errorf("Prism Launcher's folder holds %v, %v, want nothing", entries, err)
	}
	if got := p.opened(); len(got) != 0 {
		t.Errorf("opened %v, want nothing", got)
	}
}

// plays launches the pack called name, which has to work, and then quits the game.
// It returns what the launch printed.
func (p player) plays(name string) string {
	p.t.Helper()
	code, stdout, stderr := p.run(name)
	if code != 0 {
		p.t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got, want := p.opened(), []run.Command{joining(name)}; !reflect.DeepEqual(got, want) {
		p.t.Errorf("opened %v, want %v", got, want)
	}
	p.quit()
	return stdout
}

// hasMods checks that the instance in folder has the mods called want, and no other.
func (p player) hasMods(folder string, want ...string) {
	p.t.Helper()
	if got := p.modsOf(folder); !reflect.DeepEqual(got, want) {
		p.t.Errorf("%s has the mods %v, want %v", folder, got, want)
	}
}

func TestASetThatWasAddedIsPlayed(t *testing.T) {
	p := launching(t)
	p.addSet("cozy", p.nextSet("1.21.11"))
	stdout := p.plays("cozy")
	says(t, stdout, "Using the set of cozy for Minecraft 1.21.11.\n", "made-up-menu")
	p.hasMods("mcplay-cozy", "DistantHorizons.jar", "zoom.jar")
}

func TestANewerFileReplacesTheSetThatIsPlayed(t *testing.T) {
	p := launching(t)
	p.plays("shaders")
	p.hasMods("mcplay-shaders", "DistantHorizons.jar")

	says(t, p.addSet("shaders", p.nextSet("1.21.11")), "The set of shaders for Minecraft 1.21.11 was replaced.")
	p.plays("shaders")
	p.hasMods("mcplay-shaders", "DistantHorizons.jar", "zoom.jar")
}

func TestLaunchGoesBackToAnOlderVersionsSet(t *testing.T) {
	p := launching(t)
	newer := p.nextSet("1.21.12")
	newer.Items = append(newer.Items, p.modAt("made-up-map", "mapNew01", "map.jar"))
	p.addSet("cozy", p.nextSet("1.21.11"))
	p.addSet("cozy", newer)

	p.server.running.Minecraft = "1.21.12"
	says(t, p.plays("cozy"), "Using the set of cozy for Minecraft 1.21.12.\n")
	p.hasMods("mcplay-cozy", "DistantHorizons.jar", "map.jar", "zoom.jar")

	p.server.running.Minecraft = "1.21.11"
	says(t, p.plays("cozy"), "Using the set of cozy for Minecraft 1.21.11.\n")
	p.hasMods("mcplay-cozy", "DistantHorizons.jar", "zoom.jar")
}

func TestLaunchOfAPackThisMacLacksStops(t *testing.T) {
	p := launching(t)
	code, stdout, stderr := p.run("shadres")
	want := "mcplay: this Mac has no pack called \"shadres\": add a set's file that you were sent with `mcplay add`, or make one as docs/runbooks/client-packs.md in the mc-managed repo says; did you mean `shaders`?\n"
	if code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	if entries, err := os.ReadDir(p.prismFolder()); err != nil || len(entries) != 0 {
		t.Errorf("Prism Launcher's folder holds %v, %v, want nothing", entries, err)
	}
	if got := p.opened(); len(got) != 0 {
		t.Errorf("opened %v, want nothing", got)
	}
}

func TestLaunchWithoutPrismSaysSo(t *testing.T) {
	p := launching(t)
	if err := os.Remove(p.prismFolder()); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := p.run("shaders")
	if code != 1 || !strings.Contains(stderr, "Prism Launcher has no folder on this Mac") || len(p.opened()) != 0 {
		t.Errorf("exit %d, stderr %q, opened %v", code, stderr, p.opened())
	}
}

// The other launch tests have stand-ins for Prism Launcher and Modrinth. This one
// only compares what mcplay is built with, and runs and asks nothing.
func TestLaunchReachesPrismAndModrinth(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	folder, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	runner := &psOf{}
	out := realOutside(runner)
	got, err := out.prism()
	if want := (prism.Launcher{Folder: filepath.Join(folder, "PrismLauncher"), Runner: runner, Pause: prismPause, StartLimit: prismStartLimit}); err != nil || got != want {
		t.Errorf("Prism Launcher is %+v, %v, want %+v", got, err, want)
	}
	if site, ok := out.modrinth.(modrinth.Site); !ok || site.Client == nil {
		t.Errorf("Modrinth is %+v, want the real site with a client", out.modrinth)
	}
	if out.ask == nil {
		t.Error("nothing asks the game what the server runs")
	}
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
			p := launching(t)
			p.keep("shaders", p.nextSet("1.21.12"))
			p.server.running = c.before
			p.plays("shaders")
			p.server.running = c.after
			p.plays("shaders") // which checks that it joins
			game := p.memoryOf("shaders")
			if game.Minecraft != c.after.Minecraft || game.FabricLoader != c.after.FabricLoader {
				t.Errorf("the instance has Minecraft %s and Fabric %s, want %s and %s", game.Minecraft, game.FabricLoader, c.after.Minecraft, c.after.FabricLoader)
			}
			if got := p.modsOf("mcplay-shaders"); !reflect.DeepEqual(got, c.mods) {
				t.Errorf("the instance has the mods %v, want %v", got, c.mods)
			}
		})
	}
}

func TestLaunchWithoutVersionsToReadUsesTheOnesTheSetWasPickedAgainst(t *testing.T) {
	const instead = ", so this uses the ones the set was picked against. If the game can't join, "
	for name, c := range map[string]struct{ description, why, advice string }{
		"only the owner's line": {"A made up server",
			"the server doesn't say which versions of Fabric and its mods it runs", "tell the server's owner, whose next `mcsctl release` adds them to its description"},
		"a second line in an unknown form": {"A made up server\nmcs2:0.19.0:dhNew001",
			"the server gives its versions in a form this mcplay doesn't know", "run `mcplay update` and launch again"},
		"a second line that is damaged": {"A made up server\nmcs1:0.19.0",
			"the versions in the server's description can't be read", "tell the server's owner, whose next `mcsctl release` writes them again"},
	} {
		t.Run(name, func(t *testing.T) {
			p := launching(t)
			running, err := pack.ReadRunning("1.21.11", c.description)
			if err != nil {
				t.Fatal(err)
			}
			p.server.running = running
			code, stdout, stderr := p.run("shaders")
			warning := "mcplay: warning: " + c.why + instead + c.advice + "\n"
			if code != 0 || !strings.HasPrefix(stderr, warning) || !strings.HasSuffix(stderr, starting) || !strings.HasSuffix(stdout, started("shaders")) {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if got, want := p.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
				t.Errorf("opened %v, want %v", got, want)
			}
			if game := p.memoryOf("shaders"); game.FabricLoader != "0.18.0" {
				t.Errorf("the instance has Fabric %s, want 0.18.0", game.FabricLoader)
			}
			p.hasMods("mcplay-shaders", "DistantHorizons.jar")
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
			p := launching(t)
			p.plays("shaders")
			p.addSet("shaders", p.nextSet("1.21.11"))
			before := p.filesOf("mcplay-shaders")
			p.server.realAsk = asking(dial)
			code, stdout, stderr := p.run("shaders")
			warning := "mcplay: warning: the server doesn't answer, so the game starts as the last launch left it: "
			if code != 0 || !strings.HasPrefix(stderr, warning) || stdout != "The game of shaders has started.\n" {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if got, want := p.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
				t.Errorf("opened %v, want %v", got, want)
			}
			if after := p.filesOf("mcplay-shaders"); !reflect.DeepEqual(after, before) {
				t.Errorf("the instance changed from %v to %v", before, after)
			}
		})
	}
}

func TestLaunchWithNoAnswerAndNoGameStops(t *testing.T) {
	p := launching(t)
	p.server.silent = errors.New("made up silence")
	code, stdout, stderr := p.run("shaders")
	want := "mcplay: the server doesn't answer, and shaders was never launched here: launch it once while the server answers: made up silence\n"
	if code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	if got := p.opened(); len(got) != 0 {
		t.Errorf("opened %v, want nothing", got)
	}
	if entries, err := os.ReadDir(p.prismFolder()); err != nil || len(entries) != 0 {
		t.Errorf("Prism Launcher's folder holds %v, %v, want nothing", entries, err)
	}
}

func TestLaunchWithNothingToChangeNeedsNothingFromModrinth(t *testing.T) {
	p := launching(t)
	p.plays("shaders")
	p.server.modrinth.Down = errors.New("made up outage")
	p.plays("shaders")
}

func TestLaunchWithNoAnswerGivesTheGameTheMemoryInTheConfig(t *testing.T) {
	p := launching(t)
	p.plays("shaders")
	p.edit(`"6G"`, `"4G"`)
	p.server.silent = errors.New("made up silence")
	p.plays("shaders")
	if game := p.memoryOf("shaders"); game.Memory != 4096 {
		t.Errorf("the instance has a limit of %d MiB, want 4096", game.Memory)
	}
}

// The pack has been played, and then a set with a new mod comes whose file is
// spoiled.
func TestAFileThatCannotBeHadOrTrustedStartsNoGame(t *testing.T) {
	for name, spoil := range map[string]func(m *packtest.Modrinth, address string){
		"can't be had from Modrinth": func(m *packtest.Modrinth, address string) {
			m.Errs = map[string]error{address: errors.New("made up outage")}
		},
		"doesn't match its hash": func(m *packtest.Modrinth, address string) {
			m.Contents[address] = "something else"
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := launching(t)
			p.plays("light")
			before := p.filesOf("mcplay-light")
			added := p.server.modrinth.Add("zoomNew1", "zoom.jar", "the content of zoom.jar")
			p.addSet("light", pack.Set{Minecraft: "1.21.11", Items: []pack.Item{
				{Kind: pack.Mod, Project: "made-up-zoom", Version: "zoomNew1", SHA512: added.SHA512, FileName: added.Name},
			}})
			spoil(&p.server.modrinth, added.Address)

			code, _, stderr := p.run()
			if code != 1 || !strings.Contains(stderr, "zoom.jar") {
				t.Errorf("exit %d, stderr %q", code, stderr)
			}
			if got := p.opened(); len(got) != 0 {
				t.Errorf("opened %v, want nothing", got)
			}
			if after := p.filesOf("mcplay-light"); !maps.Equal(after, before) {
				t.Errorf("the instance's files are now %v, want %v", after, before)
			}
		})
	}
}

// setFile returns set as the text of its file. A set that names no Fabric loader
// is given one.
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

// edit replaces before with after in the config.
func (p player) edit(before, after string) {
	p.t.Helper()
	config := p.read(p.places.Config)
	if !strings.Contains(config, before) {
		p.t.Fatalf("the config has no %s:\n%s", before, config)
	}
	if err := os.WriteFile(p.places.Config, []byte(strings.Replace(config, before, after, 1)), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

// says checks that text holds each of words.
func says(t *testing.T, text string, words ...string) {
	t.Helper()
	for _, w := range words {
		if !strings.Contains(text, w) {
			t.Errorf("nothing says %q in %q", w, text)
		}
	}
}
