package main

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/run"
)

func TestConfigShowsThatNothingIsSetBeforeAnythingIs(t *testing.T) {
	p := newPlayer(t)
	code, stdout, stderr := p.run("config")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "config.txt", stdout)
	if got := p.read(p.places.Config); got != "" {
		t.Errorf("showing the settings made the config: %q", got)
	}
}

func TestConfigSetMakesTheConfigAndChangesASetting(t *testing.T) {
	p := newPlayer(t)
	code, stdout, stderr := p.run("config", "set", "game-memory", "6G")
	if code != 0 || stdout != "game-memory is now 6G\n" || stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = p.run("config")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "game-memory    6G\n") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// Each setting can be changed once it has a value, or given one, and the next
// start uses the new one.
func TestASettingChangedLaterIsUsedByTheNextStart(t *testing.T) {
	change := func(t *testing.T, p player, key, value string) {
		t.Helper()
		if code, _, stderr := p.run("config", "set", key, value); code != 0 || stderr != "" {
			t.Fatalf("config set: exit %d, stderr %q", code, stderr)
		}
		code, stdout, stderr := p.run("config")
		shown := false
		for line := range strings.Lines(stdout) {
			words := strings.Fields(line)
			shown = shown || len(words) > 1 && words[0] == key && words[1] == value
		}
		if code != 0 || stderr != "" || !shown {
			t.Errorf("config: exit %d, stdout %q, stderr %q, want %s to be %s", code, stdout, stderr, key, value)
		}
	}
	start := func(t *testing.T, p player) []run.Command {
		t.Helper()
		if code, _, stderr := p.run(); code != 0 {
			t.Fatalf("the start: exit %d, stderr %q", code, stderr)
		}
		return p.opened()
	}
	t.Run("pack", func(t *testing.T) {
		p := launching(t)
		change(t, p, "pack", "shaders")
		if got, want := start(t, p), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
			t.Errorf("opened %v, want %v", got, want)
		}
	})
	t.Run("game-address", func(t *testing.T) {
		p := launching(t)
		change(t, p, "game-address", "other.example.com")
		want := joining("light")
		want.Args[len(want.Args)-1] = "other.example.com"
		if got := start(t, p); !reflect.DeepEqual(got, []run.Command{want}) {
			t.Errorf("opened %v, want %v", got, want)
		}
	})
	t.Run("game-memory", func(t *testing.T) {
		p := launching(t)
		p.plays("light")
		change(t, p, "game-memory", "8G")
		p.server.ran = nil
		start(t, p)
		if got := p.memoryOf("light").Memory; got != 8192 {
			t.Errorf("the instance's memory is %d MiB, want 8192", got)
		}
	})
}

func TestConfigSetRefusesABadValueAndAnUnknownKey(t *testing.T) {
	p := newPlayer(t)
	if code, _, stderr := p.run("config", "set", "pack", "light"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	before := p.read(p.places.Config)
	for _, c := range []struct{ key, value, says string }{
		{"game-memory", "lots", "game-memory is \"lots\""},
		{"pck", "light", "pck isn't a setting"},
	} {
		code, stdout, stderr := p.run("config", "set", c.key, c.value)
		if code != 1 || stdout != "" || !strings.Contains(stderr, c.says) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", c.key, code, stdout, stderr)
		}
		if got := p.read(p.places.Config); got != before {
			t.Errorf("%s: the config changed to %q", c.key, got)
		}
	}
}

func TestConfigRefusesOtherArguments(t *testing.T) {
	p := newPlayer(t)
	for _, args := range [][]string{{"foo"}, {"set"}, {"set", "pack"}, {"set", "pack", "light", "too"}} {
		code, _, stderr := p.run(append([]string{"config"}, args...)...)
		if code != 2 || !strings.Contains(stderr, "`set <key> <value>`") {
			t.Errorf("config %v: exit %d, stderr %q", args, code, stderr)
		}
	}
}

func TestConfigSetRefusesTheNameOfACommandAsThePack(t *testing.T) {
	p := launching(t)
	before := p.read(p.places.Config)
	for _, name := range []string{"add", "config", "update"} {
		code, stdout, stderr := p.run("config", "set", "pack", name)
		want := "mcplay: pack is \"" + name + "\", which can't be a pack's name, because mcplay has a command of that name: use another name\n"
		if code != 1 || stdout != "" || stderr != want {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want %q", name, code, stdout, stderr, want)
		}
		if got := p.read(p.places.Config); got != before {
			t.Errorf("%s: the config changed to %q", name, got)
		}
	}
	// Only the pack is held to these names.
	if code, _, stderr := p.run("config", "set", "game-address", "config"); code != 0 || stderr != "" {
		t.Errorf("game-address: exit %d, stderr %q", code, stderr)
	}
}

func TestABadValueInTheFileStopsEachCommandThatUsesIt(t *testing.T) {
	p := launching(t)
	p.edit(`"6G"`, `"lots"`)
	says := "the config needs putting right, with `mcplay config set <key> <value>` or in " + p.places.Config +
		":\ngame-memory is \"lots\", which isn't an amount of memory: write it like 6G or 6144M"
	stopsBeforeAnything(t, p, says)
	stopsBeforeAnything(t, p, says, "shaders")
	if code, _, stderr := p.run("config"); code != 1 || stderr != "mcplay: "+says+"\n" {
		t.Errorf("config: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := p.run("config", "set", "game-memory", "6G"); code != 0 || stderr != "" {
		t.Errorf("config set: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := p.run("config"); code != 0 || stderr != "" {
		t.Errorf("config, once put right: exit %d, stderr %q", code, stderr)
	}
}

// Without its quotes a value isn't JSON, so config set can't put it right
// either. The player is told the setting and the line, and the file is left alone.
func TestAFileThatIsNotJSONNamesTheSettingToMendByHand(t *testing.T) {
	p := launching(t)
	p.edit(`"6G"`, `6G`)
	want := p.read(p.places.Config)
	says := "mcplay: the config in " + p.places.Config + " can't be read, and has to be mended by hand: line 3, at game-memory, isn't JSON: "
	p.server.serverAsked = false
	for _, args := range [][]string{{"shaders"}, {"config"}, {"config", "set", "game-memory", "6G"}} {
		if code, stdout, stderr := p.run(args...); code != 1 || stdout != "" || !strings.HasPrefix(stderr, says) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want it to start with %q", args, code, stdout, stderr, says)
		}
	}
	if got := p.read(p.places.Config); got != want {
		t.Errorf("the config changed to:\n%s", got)
	}
	if p.server.serverAsked || len(p.server.ran) != 0 {
		t.Errorf("asked the server: %t, ran %v, want neither", p.server.serverAsked, p.server.ran)
	}
	if entries, err := os.ReadDir(p.prismFolder()); err != nil || len(entries) != 0 {
		t.Errorf("Prism Launcher's folder holds %v, %v, want nothing", entries, err)
	}
}

func TestConfigSetPutsOneBadValueRightAndWarnsOfAnother(t *testing.T) {
	p := launching(t)
	p.edit(`"6G"`, `"lots"`)
	p.edit(`"play.example.com"`, `"not an address"`)
	code, _, stderr := p.run("config", "set", "game-memory", "6G")
	if code != 0 || !strings.Contains(stderr, "\ngame-address is \"not an address\"") || strings.Contains(stderr, "game-memory") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}
