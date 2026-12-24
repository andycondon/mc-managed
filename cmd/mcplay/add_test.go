package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/versioned"
)

// sentFile is a set's file for Minecraft 1.21.11, as it was sent to the player,
// picked against a made up loader.
func sentFile(t *testing.T, loader string) (path, text string) {
	t.Helper()
	set := pack.Set{Minecraft: "1.21.11"}
	set.PickedAgainst.FabricLoader = loader
	data, err := versioned.Encode(pack.SetFormat, set)
	if err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(t.TempDir(), "1.21.11 (2).json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, string(data)
}

// The player's Mac has no config, which add doesn't need: the first add makes it.
func TestAddKeepsTheFileAsSentAndASecondReplacesIt(t *testing.T) {
	p := newPlayer(t)
	for _, c := range []struct{ golden, loader string }{
		{"add.txt", "0.18.0"},
		{"add-replaced.txt", "0.18.1"},
	} {
		file, text := sentFile(t, c.loader)
		code, stdout, stderr := p.run("add", "shaders", file)
		if code != 0 || stderr != "" {
			t.Fatalf("exit %d, stderr %q", code, stderr)
		}
		golden(t, c.golden, stdout)
		if got := p.read(filepath.Join(p.places.Packs, "shaders", "1.21.11.json")); got != text {
			t.Errorf("the set is %q, want %q", got, text)
		}
	}
}

func TestTheFirstPackAddedIsTheOneMcplayStarts(t *testing.T) {
	p := newPlayer(t)
	p.withPrism()
	p.server.running = pack.Running{Minecraft: "1.21.11", FabricLoader: "0.18.4"}
	if code, _, stderr := p.run("config", "set", "game-address", "play.example.com"); code != 0 {
		t.Fatalf("config set: exit %d, stderr %q", code, stderr)
	}
	file, _ := sentFile(t, "0.18.4")
	if stdout := p.addSetFile("shaders", file); !strings.Contains(stdout, "\n`mcplay` alone now starts shaders.\n") {
		t.Errorf("add said %q", stdout)
	}
	if code, _, stderr := p.run(); code != 0 {
		t.Fatalf("the start: exit %d, stderr %q", code, stderr)
	}
	if got, want := p.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestAnotherPackAddedLaterLeavesTheOneMcplayStarts(t *testing.T) {
	p := launching(t)
	if code, _, stderr := p.run("config", "set", "pack", "shaders"); code != 0 {
		t.Fatalf("config set: exit %d, stderr %q", code, stderr)
	}
	before := p.read(p.places.Config)
	file, _ := sentFile(t, "0.18.4")
	if stdout := p.addSetFile("light", file); strings.Contains(stdout, "alone now starts") {
		t.Errorf("add said %q", stdout)
	}
	if got := p.read(p.places.Config); got != before {
		t.Errorf("the config changed to %q, want %q", got, before)
	}
	if code, _, stderr := p.run(); code != 0 {
		t.Fatalf("the start: exit %d, stderr %q", code, stderr)
	}
	if got, want := p.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestTheFirstPackAddedWarnsOfAnotherSettingThatIsBad(t *testing.T) {
	p := newPlayer(t)
	if code, _, stderr := p.run("config", "set", "game-memory", "6G"); code != 0 {
		t.Fatalf("config set: exit %d, stderr %q", code, stderr)
	}
	p.edit(`"6G"`, `"lots"`)
	file, _ := sentFile(t, "0.18.4")
	code, stdout, stderr := p.run("add", "shaders", file)
	if code != 0 || !strings.Contains(stdout, "\n`mcplay` alone now starts shaders.\n") {
		t.Errorf("exit %d, stdout %q", code, stdout)
	}
	if !strings.Contains(stderr, "the config needs putting right") || !strings.Contains(stderr, "\ngame-memory is \"lots\"") {
		t.Errorf("stderr %q, want a warning of game-memory", stderr)
	}
	got := p.read(p.places.Config)
	if !strings.Contains(got, `"shaders"`) || !strings.Contains(got, `"lots"`) {
		t.Errorf("the config is:\n%s", got)
	}
}

// The file is read before the set is kept, so nothing is added.
func TestAddStopsAtAConfigThatIsNotJSON(t *testing.T) {
	p := launching(t)
	p.edit(`"6G"`, `6G`)
	want := p.read(p.places.Config)
	file, _ := sentFile(t, "0.18.4")
	code, stdout, stderr := p.run("add", "heavy", file)
	says := "mcplay: the config in " + p.places.Config + " can't be read, and has to be mended by hand: "
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, says) {
		t.Errorf("exit %d, stdout %q, stderr %q, want it to start with %q", code, stdout, stderr, says)
	}
	if _, err := os.Stat(filepath.Join(p.places.Packs, "heavy")); !os.IsNotExist(err) {
		t.Errorf("the pack heavy was made: %v", err)
	}
	if got := p.read(p.places.Config); got != want {
		t.Errorf("the config changed to:\n%s", got)
	}
}

func TestAddOfAFileThatIsTooNewSaysToUpdate(t *testing.T) {
	const advice = "the file may need a newer mcplay: run `mcplay update` and add it again"
	for name, c := range map[string]struct {
		old, with, reason string
		tooNew            bool
	}{
		"newer format": {`"format": 1`, `"format": 2`, "it is in format 2", true},
		"unknown key":  {`"minecraft"`, `"dataPacks": [], "minecraft"`, `unknown field "dataPacks"`, true},
		"unknown kind": {`"items": null`, `"items": [{"kind": "data-pack", "project": "made-up", "version": "server"}]`,
			`made-up has the kind "data-pack"`, true},
		"an ordinary mistake": {`"0.18.0"`, `""`, "which Fabric loader", false},
	} {
		t.Run(name, func(t *testing.T) {
			p := launching(t)
			before := p.read(p.places.Config)
			file, text := sentFile(t, "0.18.0")
			if !strings.Contains(text, c.old) {
				t.Fatalf("the set has no %q:\n%s", c.old, text)
			}
			if err := os.WriteFile(file, []byte(strings.Replace(text, c.old, c.with, 1)), 0o600); err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := p.run("add", "newer", file)
			if code != 1 || stdout != "" || !strings.Contains(stderr, c.reason) {
				t.Errorf("exit %d, stdout %q, stderr %q, want the reason %q", code, stdout, stderr, c.reason)
			}
			if got := strings.HasSuffix(stderr, "\n"+advice+"\n"); got != c.tooNew {
				t.Errorf("stderr %q, want the advice: %v", stderr, c.tooNew)
			}
			if _, err := os.Stat(filepath.Join(p.places.Packs, "newer")); !os.IsNotExist(err) {
				t.Errorf("the pack was made: %v", err)
			}
			if got := p.read(p.places.Config); got != before {
				t.Errorf("the config changed to:\n%s", got)
			}
		})
	}
}

// addSetFile adds the set's file at path to the pack name, and returns what add
// said.
func (p player) addSetFile(name, path string) string {
	p.t.Helper()
	code, stdout, stderr := p.run("add", name, path)
	if code != 0 || stderr != "" {
		p.t.Fatalf("add %s: exit %d, stderr %q", name, code, stderr)
	}
	return stdout
}

func TestAddRefusesAPackNamedLikeACommand(t *testing.T) {
	for _, name := range []string{"add", "config", "update"} {
		t.Run(name, func(t *testing.T) {
			p := newPlayer(t)
			file, _ := sentFile(t, "0.18.0")
			code, stdout, stderr := p.run("add", name, file)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "a command of that name") {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if _, err := os.Stat(p.places.Packs); !os.IsNotExist(err) {
				t.Errorf("the packs folder was made: %v", err)
			}
		})
	}
}
