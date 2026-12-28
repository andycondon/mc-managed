package main

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/run"
)

// writeSet writes set as the file to try called file. A test that checks messages
// naming the file gives a relative path, so that they read the same everywhere.
// Other callers may pass a full path.
func (p player) writeSet(file string, set pack.Set) {
	p.t.Helper()
	if err := os.WriteFile(file, []byte(setFile(p.t, set)), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

// try runs mcplay of the named pack with the file called file to try, and checks
// that it runs only what looks for the game and opens it.
func (p player) try(pack, file string) (code int, stdout, stderr string) {
	p.t.Helper()
	p.server.ran = nil
	code, stdout, stderr = p.run(pack, "--try", file)
	p.ranOnlyTheGames()
	return code, stdout, stderr
}

func (p player) ranOnlyTheGames() {
	p.t.Helper()
	for _, c := range p.server.ran {
		if c.Name != "ps" && c.Name != "open" {
			p.t.Errorf("ran %v, want only ps and open", c)
		}
	}
}

// modAt is a mod of a set at a version of its own, which Modrinth has.
func (p player) modAt(project, version, file string) pack.Item {
	added := p.server.modrinth.Add(version, file, "the content of "+file)
	return pack.Item{Kind: pack.Mod, Project: project, Version: version, SHA512: added.SHA512, FileName: added.Name}
}

// nextSet is a set for minecraft, picked against another loader and another Distant
// Horizons than the server's, with a mod of its own.
func (p player) nextSet(minecraft string) pack.Set {
	p.server.modrinth.Add("dhNew001", "DistantHorizons-new.jar", "made up, newer")
	return pack.Set{
		Minecraft:     minecraft,
		PickedAgainst: pack.PickedAgainst{FabricLoader: "0.19.0", Mods: map[string]string{"distanthorizons": "dhNew001"}},
		Items: []pack.Item{
			{Kind: pack.Mod, Project: "distanthorizons", Version: pack.ServerVersion},
			p.modAt("made-up-zoom", "zoomNew1", "zoom.jar"),
		},
		LeftOut: []pack.LeftOut{{Project: "made-up-menu", Why: "it isn't out for Minecraft " + minecraft + " yet"}},
	}
}

// joiningTry is the open command that starts the try of pack's game and joins the
// server.
func joiningTry(pack string) run.Command {
	return run.Command{Name: "open", Args: []string{
		"-n", "-b", "org.prismlauncher.PrismLauncher", "--args", "--launch", "try-mcplay-" + pack, "--server", "play.example.com",
	}}
}

// aloneTry is the open command that starts the try of pack's game by itself.
func aloneTry(pack string) run.Command {
	c := joiningTry(pack)
	c.Args = c.Args[:len(c.Args)-2]
	return c
}

// write writes a file of the instance in folder, by its path.
func (p player) write(folder, path, content string) {
	p.t.Helper()
	file := filepath.Join(p.prismFolder(), "instances", folder, path)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

// modsOf returns the names of the mods in the instance in folder.
func (p player) modsOf(folder string) []string {
	p.t.Helper()
	entries, err := os.ReadDir(filepath.Join(p.prismFolder(), "instances", folder, "minecraft", "mods"))
	if err != nil {
		p.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// filesOf returns the content of every file of the instance in folder, by its path.
func (p player) filesOf(folder string) map[string]string {
	p.t.Helper()
	found := map[string]string{}
	root := os.DirFS(filepath.Join(p.prismFolder(), "instances", folder))
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root, path)
		found[path] = string(data)
		return err
	})
	if err != nil {
		p.t.Fatal(err)
	}
	return found
}

// quit has the player quit the game.
func (p player) quit() {
	p.server.ps, p.server.ran = "", nil
}

func TestATryOnTheServersVersionStartsACopyAndJoins(t *testing.T) {
	p := launching(t)
	p.writeSet("try.json", p.nextSet("1.21.11"))
	code, stdout, stderr := p.try("shaders", "try.json")
	if code != 0 || stderr != "mcplay: files to get from Modrinth: 2\n"+starting {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "try.txt", stdout)
	p.hasMods("try-mcplay-shaders", "DistantHorizons.jar", "zoom.jar")
	if got, want := p.opened(), []run.Command{joiningTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestATryWithoutVersionsToReadUsesTheOnesInTheSetAndJoins(t *testing.T) {
	p := launching(t)
	p.server.running = pack.Running{Minecraft: "1.21.11"}
	p.writeSet("try.json", p.nextSet("1.21.11"))
	code, stdout, stderr := p.try("shaders", "try.json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	says(t, stderr, "mcplay: warning: the server doesn't say which versions of Fabric and its mods it runs, so this uses the ones the set was picked against. If the game can't join, tell the server's owner, whose next `mcsctl release` adds them to its description\n")
	says(t, stdout, "Fabric 0.19.0.\n", "has started, and is joining the server.\n")
	p.hasMods("try-mcplay-shaders", "DistantHorizons-new.jar", "zoom.jar")
	if got, want := p.opened(), []run.Command{joiningTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestATryOnAnotherVersionDoesNotJoin(t *testing.T) {
	p := launching(t)
	p.writeSet("try.json", p.nextSet("1.21.12"))
	code, stdout, stderr := p.try("shaders", "try.json")
	if code != 0 || stderr != "mcplay: files to get from Modrinth: 2\n"+starting {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "try-alone.txt", stdout)
	p.hasMods("try-mcplay-shaders", "DistantHorizons-new.jar", "zoom.jar")
	if got, want := p.opened(), []run.Command{aloneTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestATryWithNoAnswerStartsTheSetAndDoesNotJoin(t *testing.T) {
	p := launching(t)
	p.server.silent = errors.New("made up silence")
	p.writeSet("try.json", p.nextSet("1.21.11"))
	code, stdout, stderr := p.try("shaders", "try.json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	says(t, stderr, "mcplay: warning: the server doesn't answer, so this uses the versions that are the set's own: made up silence\n")
	says(t, stdout, "Fabric 0.19.0.\n")
	if !strings.HasSuffix(stdout, "\nThe game of shaders has started.\n") {
		t.Errorf("stdout %q, want a last line that says only that the game started", stdout)
	}
	p.hasMods("try-mcplay-shaders", "DistantHorizons-new.jar", "zoom.jar")
	if got, want := p.opened(), []run.Command{aloneTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestALaunchAfterATryStartsTheEverydayInstanceAsItWas(t *testing.T) {
	p := launching(t)
	p.plays("shaders")
	const settings, terrain = "minecraft/options.txt", "minecraft/Distant_Horizons_server_data/made-up/DistantHorizons.sqlite"
	p.write("mcplay-shaders", settings, "renderDistance:12\n")
	p.write("mcplay-shaders", terrain, "made up terrain")
	before := p.filesOf("mcplay-shaders")
	p.writeSet("try.json", p.nextSet("1.21.11"))
	if code, _, stderr := p.try("shaders", "try.json"); code != 0 {
		t.Fatalf("the try: exit %d, stderr %q", code, stderr)
	}
	p.write("try-mcplay-shaders", settings, "renderDistance:32\n")
	p.write("try-mcplay-shaders", terrain, "made up terrain, changed")
	p.quit()
	p.plays("shaders")
	if after := p.filesOf("mcplay-shaders"); !maps.Equal(after, before) {
		t.Errorf("the everyday instance is now %v, want %v", after, before)
	}
}

func TestATryOfAPackThisMacLacksAddsNothing(t *testing.T) {
	p := launching(t)
	// This Mac has a set of light already, so take it away.
	if err := os.RemoveAll(filepath.Join(p.places.Packs, "light")); err != nil {
		t.Fatal(err)
	}
	p.writeSet("try.json", p.nextSet("1.21.11"))
	code, _, stderr := p.try("light", "try.json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	p.hasMods("try-mcplay-light", "DistantHorizons.jar", "zoom.jar")
	if got, want := p.opened(), []run.Command{joiningTry("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
	if _, err := os.Stat(filepath.Join(p.places.Packs, "light")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("light among the packs on this Mac: %v, want no folder", err)
	}
}

func TestATryAgainStartsTheSetAsTheFileHasItNow(t *testing.T) {
	p := launching(t)
	set := p.nextSet("1.21.11")
	p.writeSet("try.json", set)
	if code, _, stderr := p.try("shaders", "try.json"); code != 0 {
		t.Fatalf("the first try: exit %d, stderr %q", code, stderr)
	}
	p.quit()
	set.Items = set.Items[:1]
	p.writeSet("try.json", set)
	if code, _, stderr := p.try("shaders", "try.json"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	p.hasMods("try-mcplay-shaders", "DistantHorizons.jar")
	if got, want := p.opened(), []run.Command{joiningTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestATryOfNothingStartsNothing(t *testing.T) {
	for _, tc := range []struct{ name, file, says string }{
		{"there is no such file", "gone.json", "mcplay: gone.json can't be tried, so nothing was changed: open gone.json: no such file or directory\n"},
		{"the file breaks a rule of the format", "bad.json", "mcplay: bad.json can't be tried, so nothing was changed: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := launching(t)
			if err := os.WriteFile("bad.json", []byte(`{"format":1,"body":{"minecraft":"1.21.11"}}`), 0o600); err != nil {
				t.Fatal(err)
			}
			p.plays("shaders")
			instances := os.DirFS(filepath.Join(p.prismFolder(), "instances"))
			before, err := fs.Glob(instances, "*")
			if err != nil {
				t.Fatal(err)
			}
			everyday := p.filesOf("mcplay-shaders")
			p.server.serverAsked = false
			code, stdout, stderr := p.try("shaders", tc.file)
			if code != 1 || stdout != "" || !strings.HasPrefix(stderr, tc.says) {
				t.Errorf("exit %d, stdout %q, stderr %q, want it to start %q", code, stdout, stderr, tc.says)
			}
			if p.server.serverAsked || len(p.server.ran) != 0 {
				t.Errorf("the server was asked: %v, ran %v, want neither", p.server.serverAsked, p.server.ran)
			}
			after, err := fs.Glob(instances, "*")
			if err != nil || !reflect.DeepEqual(after, before) || !maps.Equal(p.filesOf("mcplay-shaders"), everyday) {
				t.Errorf("Prism's instances are now %v (%v), want %v as they were", after, err, before)
			}
		})
	}
}

func TestATryWithAnEmptyFileStartsNothing(t *testing.T) {
	p := launching(t)
	code, stdout, stderr := p.run("shaders", "--try", "")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "it names no file") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if len(p.server.ran) != 0 {
		t.Errorf("ran %v, want nothing", p.server.ran)
	}
}

func TestATryOfANameThatIsNoPacksStartsNothing(t *testing.T) {
	p := launching(t)
	p.writeSet("try.json", p.nextSet("1.21.11"))
	code, stdout, stderr := p.try("a/b", "try.json")
	if code != 1 || stdout != "" || !strings.Contains(stderr, `"a/b" isn't a pack's name`) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if len(p.server.ran) != 0 {
		t.Errorf("ran %v, want nothing", p.server.ran)
	}
}

func TestATryWithNoPackNamedTriesThisMacsOwn(t *testing.T) {
	p := launching(t)
	p.writeSet("try.json", pack.Set{Minecraft: "1.21.11"})
	code, _, stderr := p.run("--try", "try.json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	p.ranOnlyTheGames()
	if got, want := p.opened(), []run.Command{joiningTry("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}
