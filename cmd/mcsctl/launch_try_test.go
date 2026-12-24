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

	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/run"
)

// writeSet writes set as the file to try called file. A test that checks messages
// naming the file gives a relative path, so that they read the same everywhere.
// Other callers may pass a full path, as handedOver does.
func (o owner) writeSet(file string, set pack.Set) {
	o.t.Helper()
	if err := os.WriteFile(file, []byte(setFile(o.t, set)), 0o600); err != nil {
		o.t.Fatal(err)
	}
}

// try runs mcsctl launch of the named pack with the file called file to try, and
// checks that it goes by no infra repo and runs only what looks for the game and
// opens it.
func (o owner) try(pack, file string) (code int, stdout, stderr string) {
	o.t.Helper()
	o.server.ran = nil
	code, stdout, stderr = o.run("launch", pack, "--try", file)
	o.leftInfraAlone()
	return code, stdout, stderr
}

func (o owner) leftInfraAlone() {
	o.t.Helper()
	if o.server.infraAsked {
		o.t.Error("the infra repo was asked")
	}
	for _, c := range o.server.ran {
		if c.Name != "ps" && c.Name != "open" {
			o.t.Errorf("ran %v, want only ps and open", c)
		}
	}
}

// modAt is a mod of a set at a version of its own, which Modrinth has.
func (o owner) modAt(project, version, file string) pack.Item {
	added := o.server.modrinth.Add(version, file, "the content of "+file)
	return pack.Item{Kind: pack.Mod, Project: project, Version: version, SHA512: added.SHA512, FileName: added.Name}
}

// nextSet is a set for minecraft, picked against another loader and another Distant
// Horizons than the server's, with a mod of its own.
func (o owner) nextSet(minecraft string) pack.Set {
	o.server.modrinth.Add("dhNew001", "DistantHorizons-new.jar", "made up, newer")
	return pack.Set{
		Minecraft:     minecraft,
		PickedAgainst: pack.PickedAgainst{FabricLoader: "0.19.0", Mods: map[string]string{"distanthorizons": "dhNew001"}},
		Items: []pack.Item{
			{Kind: pack.Mod, Project: "distanthorizons", Version: pack.ServerVersion},
			o.modAt("made-up-zoom", "zoomNew1", "zoom.jar"),
		},
		LeftOut: []pack.LeftOut{{Project: "made-up-menu", Why: "it isn't out for Minecraft " + minecraft + " yet"}},
	}
}

// joiningTry is the open command that starts the try of pack's game and joins the
// server.
func joiningTry(pack string) run.Command {
	return run.Command{Name: "open", Args: []string{
		"-n", "-b", "org.prismlauncher.PrismLauncher", "--args", "--launch", "try-mcsctl-" + pack, "--server", "play.example.com",
	}}
}

// aloneTry is the open command that starts the try of pack's game by itself.
func aloneTry(pack string) run.Command {
	c := joiningTry(pack)
	c.Args = c.Args[:len(c.Args)-2]
	return c
}

// write writes a file of the instance in folder, by its path.
func (o owner) write(folder, path, content string) {
	o.t.Helper()
	file := filepath.Join(o.prismFolder(), "instances", folder, path)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		o.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		o.t.Fatal(err)
	}
}

// modsOf returns the names of the mods in the instance in folder.
func (o owner) modsOf(folder string) []string {
	o.t.Helper()
	entries, err := os.ReadDir(filepath.Join(o.prismFolder(), "instances", folder, "minecraft", "mods"))
	if err != nil {
		o.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// filesOf returns the content of every file of the instance in folder, by its path.
func (o owner) filesOf(folder string) map[string]string {
	o.t.Helper()
	found := map[string]string{}
	root := os.DirFS(filepath.Join(o.prismFolder(), "instances", folder))
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root, path)
		found[path] = string(data)
		return err
	})
	if err != nil {
		o.t.Fatal(err)
	}
	return found
}

// quit has the player quit the game.
func (o owner) quit() {
	o.server.ps, o.server.ran = "", nil
}

func TestATryOnTheServersVersionStartsACopyAndJoins(t *testing.T) {
	o := launching(t)
	o.writeSet("try.json", o.nextSet("1.21.11"))
	code, stdout, stderr := o.try("shaders", "try.json")
	if code != 0 || stderr != "mcsctl: files to get from Modrinth: 2\n"+starting {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "launch-try.txt", stdout)
	o.hasMods("try-mcsctl-shaders", "DistantHorizons.jar", "zoom.jar")
	if got, want := o.opened(), []run.Command{joiningTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestATryWithoutVersionsToReadUsesTheOnesInTheSetAndJoins(t *testing.T) {
	o := launching(t)
	o.server.running = pack.Running{Minecraft: "1.21.11"}
	o.writeSet("try.json", o.nextSet("1.21.11"))
	code, stdout, stderr := o.try("shaders", "try.json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	says(t, stderr, "mcsctl: warning: the server gives no versions mcsctl can read, so this uses the ones the set was picked against\n")
	says(t, stdout, "Fabric 0.19.0.\n", "has started, and is joining the server.\n")
	o.hasMods("try-mcsctl-shaders", "DistantHorizons-new.jar", "zoom.jar")
	if got, want := o.opened(), []run.Command{joiningTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestATryOnAnotherVersionDoesNotJoin(t *testing.T) {
	o := launching(t)
	o.writeSet("try.json", o.nextSet("1.21.12"))
	code, stdout, stderr := o.try("shaders", "try.json")
	if code != 0 || stderr != "mcsctl: files to get from Modrinth: 2\n"+starting {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "launch-try-alone.txt", stdout)
	o.hasMods("try-mcsctl-shaders", "DistantHorizons-new.jar", "zoom.jar")
	if got, want := o.opened(), []run.Command{aloneTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestATryWithNoAnswerStartsTheSetAndDoesNotJoin(t *testing.T) {
	o := launching(t)
	o.server.silent = errors.New("made up silence")
	o.writeSet("try.json", o.nextSet("1.21.11"))
	code, stdout, stderr := o.try("shaders", "try.json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	says(t, stderr, "mcsctl: warning: the server doesn't answer, so this uses the versions that are the set's own: made up silence\n")
	says(t, stdout, "Fabric 0.19.0.\n")
	if !strings.HasSuffix(stdout, "\nThe game of shaders has started.\n") {
		t.Errorf("stdout %q, want a last line that says only that the game started", stdout)
	}
	o.hasMods("try-mcsctl-shaders", "DistantHorizons-new.jar", "zoom.jar")
	if got, want := o.opened(), []run.Command{aloneTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestALaunchAfterATryStartsTheEverydayInstanceAsItWas(t *testing.T) {
	o := launching(t)
	o.plays("shaders")
	const settings, terrain = "minecraft/options.txt", "minecraft/Distant_Horizons_server_data/made-up/DistantHorizons.sqlite"
	o.write("mcsctl-shaders", settings, "renderDistance:12\n")
	o.write("mcsctl-shaders", terrain, "made up terrain")
	before := o.filesOf("mcsctl-shaders")
	o.writeSet("try.json", o.nextSet("1.21.11"))
	if code, _, stderr := o.try("shaders", "try.json"); code != 0 {
		t.Fatalf("the try: exit %d, stderr %q", code, stderr)
	}
	o.write("try-mcsctl-shaders", settings, "renderDistance:32\n")
	o.write("try-mcsctl-shaders", terrain, "made up terrain, changed")
	o.quit()
	o.plays("shaders")
	if after := o.filesOf("mcsctl-shaders"); !maps.Equal(after, before) {
		t.Errorf("the everyday instance is now %v, want %v", after, before)
	}
}

func TestATryOfAPackThisMacLacksAddsNothing(t *testing.T) {
	o := launching(t)
	// This Mac has a set of light already, so take it away.
	if err := os.RemoveAll(filepath.Join(o.places.Packs, "light")); err != nil {
		t.Fatal(err)
	}
	o.writeSet("try.json", o.nextSet("1.21.11"))
	code, _, stderr := o.try("light", "try.json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	o.hasMods("try-mcsctl-light", "DistantHorizons.jar", "zoom.jar")
	if got, want := o.opened(), []run.Command{joiningTry("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
	if _, err := os.Stat(filepath.Join(o.places.Packs, "light")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("light among the packs on this Mac: %v, want no folder", err)
	}
}

func TestATryAgainStartsTheSetAsTheFileHasItNow(t *testing.T) {
	o := launching(t)
	set := o.nextSet("1.21.11")
	o.writeSet("try.json", set)
	if code, _, stderr := o.try("shaders", "try.json"); code != 0 {
		t.Fatalf("the first try: exit %d, stderr %q", code, stderr)
	}
	o.quit()
	set.Items = set.Items[:1]
	o.writeSet("try.json", set)
	if code, _, stderr := o.try("shaders", "try.json"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	o.hasMods("try-mcsctl-shaders", "DistantHorizons.jar")
	if got, want := o.opened(), []run.Command{joiningTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestATryOfNothingStartsNothing(t *testing.T) {
	for _, tc := range []struct{ name, file, says string }{
		{"there is no such file", "gone.json", "mcsctl: gone.json can't be tried: open gone.json: no such file or directory\n"},
		{"the file breaks a rule of the format", "bad.json", "mcsctl: bad.json can't be tried: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := launching(t)
			if err := os.WriteFile("bad.json", []byte(`{"format":1,"body":{"minecraft":"1.21.11"}}`), 0o600); err != nil {
				t.Fatal(err)
			}
			o.plays("shaders")
			instances := os.DirFS(filepath.Join(o.prismFolder(), "instances"))
			before, err := fs.Glob(instances, "*")
			if err != nil {
				t.Fatal(err)
			}
			everyday := o.filesOf("mcsctl-shaders")
			o.server.serverAsked = false
			code, stdout, stderr := o.try("shaders", tc.file)
			if code != 1 || stdout != "" || !strings.HasPrefix(stderr, tc.says) {
				t.Errorf("exit %d, stdout %q, stderr %q, want it to start %q", code, stdout, stderr, tc.says)
			}
			if o.server.serverAsked || len(o.server.ran) != 0 {
				t.Errorf("the server was asked: %v, ran %v, want neither", o.server.serverAsked, o.server.ran)
			}
			after, err := fs.Glob(instances, "*")
			if err != nil || !reflect.DeepEqual(after, before) || !maps.Equal(o.filesOf("mcsctl-shaders"), everyday) {
				t.Errorf("Prism's instances are now %v (%v), want %v as they were", after, err, before)
			}
		})
	}
}

func TestATryWithAnEmptyFileStartsNothing(t *testing.T) {
	o := launching(t)
	code, stdout, stderr := o.run("launch", "shaders", "--try", "")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "it names no file") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if len(o.server.ran) != 0 {
		t.Errorf("ran %v, want nothing", o.server.ran)
	}
}

func TestATryOfANameThatIsNoPacksStartsNothing(t *testing.T) {
	o := launching(t)
	o.writeSet("try.json", o.nextSet("1.21.11"))
	code, stdout, stderr := o.try("a/b", "try.json")
	if code != 1 || stdout != "" || !strings.Contains(stderr, `"a/b" isn't a pack's name`) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if len(o.server.ran) != 0 {
		t.Errorf("ran %v, want nothing", o.server.ran)
	}
}

func TestATryWithNoPackNamedTriesThisMacsOwn(t *testing.T) {
	o := launching(t)
	o.writeSet("try.json", pack.Set{Minecraft: "1.21.11"})
	code, _, stderr := o.run("launch", "--try", "try.json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	o.leftInfraAlone()
	if got, want := o.opened(), []run.Command{joiningTry("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}
