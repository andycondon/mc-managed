package prism_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcplay/prism"
)

// sample is the Game that the files in testdata hold.
var sample = prism.Game{Minecraft: "1.21.11", FabricLoader: "0.18.4", JavaArgs: "-XX:+UseZGC -XX:+ZGenerational", Memory: 12128}

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// instance copies the samples into a new instance folder.
func instance(t *testing.T) prism.Instance {
	t.Helper()
	i := prism.Instance{Folder: t.TempDir()}
	for _, name := range []string{"instance.cfg", "mmc-pack.json"} {
		write(t, filepath.Join(i.Folder, name), string(read(t, filepath.Join("testdata", name))))
	}
	return i
}

func files(t *testing.T, i prism.Instance) (cfg, pack []byte) {
	t.Helper()
	return read(t, filepath.Join(i.Folder, "instance.cfg")), read(t, filepath.Join(i.Folder, "mmc-pack.json"))
}

// parts returns the components of mmc-pack.json by uid, and the uids in order.
func parts(t *testing.T, data []byte) (map[string]map[string]any, []string) {
	t.Helper()
	var file struct {
		Components []map[string]any `json:"components"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	byUID, uids := map[string]map[string]any{}, []string{}
	for _, c := range file.Components {
		uid, _ := c["uid"].(string)
		byUID[uid] = c
		uids = append(uids, uid)
	}
	return byUID, uids
}

func set(t *testing.T, i prism.Instance, g prism.Game) {
	t.Helper()
	if err := i.SetGame(g); err != nil {
		t.Fatal(err)
	}
}

func checkGame(t *testing.T, i prism.Instance, want prism.Game) {
	t.Helper()
	if got, err := i.Game(); err != nil || got != want {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
}

func TestGameReadsAnInstance(t *testing.T) {
	checkGame(t, instance(t), sample)
}

func TestSetGameWithTheSameGameWritesNothing(t *testing.T) {
	i := instance(t)
	then := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, name := range []string{"instance.cfg", "mmc-pack.json"} {
		if err := os.Chtimes(filepath.Join(i.Folder, name), then, then); err != nil {
			t.Fatal(err)
		}
	}
	cfg, pack := files(t, i)
	set(t, i, sample)
	cfgNow, packNow := files(t, i)
	if !bytes.Equal(cfg, cfgNow) || !bytes.Equal(pack, packNow) {
		t.Errorf("the files changed:\n%s\n%s", cfgNow, packNow)
	}
	for _, name := range []string{"instance.cfg", "mmc-pack.json"} {
		if info, err := os.Stat(filepath.Join(i.Folder, name)); err != nil || !info.ModTime().Equal(then) {
			t.Errorf("%s was written, %v", name, err)
		}
	}
}

func TestSetGameChangesOnlyTheLoader(t *testing.T) {
	i := instance(t)
	cfg, pack := files(t, i)
	g := sample
	g.FabricLoader = "0.19.0"
	set(t, i, g)
	cfgNow, packNow := files(t, i)
	if !bytes.Equal(cfg, cfgNow) {
		t.Errorf("instance.cfg changed:\n%s", cfgNow)
	}
	want, wantUIDs := parts(t, pack)
	want["net.fabricmc.fabric-loader"] = map[string]any{"uid": "net.fabricmc.fabric-loader", "version": "0.19.0"}
	got, uids := parts(t, packNow)
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(uids, wantUIDs) {
		t.Errorf("got %v in order %v, want %v", got, uids, want)
	}
	checkGame(t, i, g)
}

func TestSetGameMovesToAnotherMinecraft(t *testing.T) {
	i := instance(t)
	path := filepath.Join(i.Folder, "mmc-pack.json")
	write(t, path, strings.Replace(string(read(t, path)), `"important": true,`, `"important": true, "madeUp": "kept",`, 1))
	g := sample
	g.Minecraft = "1.22"
	set(t, i, g)
	got, uids := parts(t, read(t, path))
	if want := []string{"net.minecraft", "net.fabricmc.intermediary", "net.fabricmc.fabric-loader"}; !reflect.DeepEqual(uids, want) {
		t.Errorf("got components %v, want %v", uids, want)
	}
	minecraft := map[string]any{"uid": "net.minecraft", "version": "1.22", "important": true, "madeUp": "kept"}
	if !reflect.DeepEqual(got["net.minecraft"], minecraft) {
		t.Errorf("got %v, want %v", got["net.minecraft"], minecraft)
	}
	if v := got["net.fabricmc.intermediary"]["version"]; v != "1.22" {
		t.Errorf("the intermediary is at %v", v)
	}
	checkGame(t, i, g)
}

func TestGameHasNoMinecraftWhenTheMappingsAreForAnother(t *testing.T) {
	i := instance(t)
	path := filepath.Join(i.Folder, "mmc-pack.json")
	write(t, path, strings.Replace(string(read(t, path)), `"version": "1.21.11"
        },
        {
            "cachedName": "Fabric`, `"version": "1.21.10"
        },
        {
            "cachedName": "Fabric`, 1))
	g := sample
	g.Minecraft = ""
	checkGame(t, i, g)
	set(t, i, sample)
	checkGame(t, i, sample)
}

func TestJavaArgs(t *testing.T) {
	got := prism.JavaArgs([]string{"-Xss1M", "-Dname=a b", `-Dq=say"hi\`, "-Dp=it's", `-Dpath=a\b`})
	want := `-Xss1M "-Dname=a b" "-Dq=say\"hi\\" "-Dp=it's" -Dpath=a\b`
	if got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestSetGameRoundTripsJavaArguments(t *testing.T) {
	i := instance(t)
	g := sample
	g.JavaArgs = prism.JavaArgs([]string{"-Da=b,c", `-Dq=a "b"`})
	set(t, i, g)
	checkGame(t, i, g)
	cfg, _ := files(t, i)
	// Qt reads a list, or cuts the value, unless it is in quotes.
	want := `JvmArgs="-Da=b,c \"-Dq=a \\\"b\\\"\""`
	if !strings.Contains(string(cfg), want+"\n") || !strings.Contains(string(cfg), "MaxMemAlloc=12128\n") {
		t.Errorf("got %s, want %s and the memory", cfg, want)
	}
}

func TestSetGameWithNoJavaArgumentsTurnsTheOverrideOff(t *testing.T) {
	i := instance(t)
	g := sample
	g.JavaArgs = ""
	set(t, i, g)
	checkGame(t, i, g)
	cfg, _ := files(t, i)
	for _, line := range []string{"OverrideJavaArgs=false", "JvmArgs=", "OverrideMemory=true"} {
		if !strings.Contains(string(cfg), line+"\n") {
			t.Errorf("no line %s in %s", line, cfg)
		}
	}
}

func TestSetGameLeavesAnOverrideWithNoArguments(t *testing.T) {
	i := instance(t)
	path := filepath.Join(i.Folder, "instance.cfg")
	write(t, path, strings.Replace(string(read(t, path)), "JvmArgs=-XX:+UseZGC -XX:+ZGenerational", "JvmArgs=", 1))
	cfg, _ := files(t, i)
	g := sample
	g.JavaArgs, g.FabricLoader = "", "0.19.0"
	set(t, i, g)
	if cfgNow, _ := files(t, i); !bytes.Equal(cfg, cfgNow) {
		t.Errorf("instance.cfg changed:\n%s", cfgNow)
	}
	checkGame(t, i, g)
}

func TestSetGameAddsAKeyInTheGeneralSection(t *testing.T) {
	i := instance(t)
	write(t, filepath.Join(i.Folder, "instance.cfg"), "[General]\nConfigVersion=1.2\n[Other]\nJvmArgs=theirs\n")
	set(t, i, sample)
	checkGame(t, i, sample)
	cfg, _ := files(t, i)
	if !strings.HasSuffix(string(cfg), "[Other]\nJvmArgs=theirs\n") {
		t.Errorf("the other section changed: %s", cfg)
	}
}

// memoryCfg is an instance.cfg with those memory lines.
func memoryCfg(t *testing.T, lines string) prism.Instance {
	t.Helper()
	i := instance(t)
	write(t, filepath.Join(i.Folder, "instance.cfg"), "[General]\nConfigVersion=1.3\n"+lines)
	return i
}

func TestGameReadsTheLargerAmountOfMemory(t *testing.T) {
	for _, c := range []struct {
		name, lines string
		want        int
	}{
		{"the maximum", "OverrideMemory=true\nMinMemAlloc=512\nMaxMemAlloc=4096\n", 4096},
		{"the minimum is larger", "OverrideMemory=true\nMinMemAlloc=8192\nMaxMemAlloc=4096\n", 8192},
		{"one key", "OverrideMemory=true\nMinMemAlloc=2048\n", 2048},
		{"no number", "OverrideMemory=true\nMaxMemAlloc=lots\n", 0},
		{"the override off", "OverrideMemory=false\nMaxMemAlloc=4096\n", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, err := memoryCfg(t, c.lines).Game()
			if err != nil || g.Memory != c.want {
				t.Errorf("got %d, %v, want %d", g.Memory, err, c.want)
			}
		})
	}
}

func TestSetGameSetsTheMemory(t *testing.T) {
	for _, c := range []struct{ name, lines, least string }{
		{"the override off", "OverrideMemory=false\nMinMemAlloc=1024\nMaxMemAlloc=6144\n", "512"},
		{"no memory key", "", "512"},
		{"the override on", "OverrideMemory=true\nMinMemAlloc=1024\nMaxMemAlloc=4096\n", "1024"},
		{"a minimum above the amount", "OverrideMemory=true\nMinMemAlloc=8192\nMaxMemAlloc=8192\n", "512"},
		{"no minimum", "OverrideMemory=true\nMaxMemAlloc=4096\n", "512"},
	} {
		t.Run(c.name, func(t *testing.T) {
			i := memoryCfg(t, c.lines)
			g := sample
			g.Memory = 6144
			set(t, i, g)
			checkGame(t, i, g)
			cfg, _ := files(t, i)
			for _, line := range []string{"OverrideMemory=true", "MinMemAlloc=" + c.least, "MaxMemAlloc=6144"} {
				if !strings.Contains(string(cfg), line+"\n") {
					t.Errorf("no line %s in %s", line, cfg)
				}
			}
		})
	}
}

func TestSetGameWithNoMemoryLeavesTheMemoryLines(t *testing.T) {
	lines := "OverrideMemory=false\nMinMemAlloc=1024\nMaxMemAlloc=4096\n"
	i := memoryCfg(t, lines)
	g := sample
	g.Memory = 0
	set(t, i, g)
	checkGame(t, i, g)
	cfg, _ := files(t, i)
	if !strings.Contains(string(cfg), lines) || strings.Count(string(cfg), "MemAlloc") != 2 {
		t.Errorf("the memory lines changed: %s", cfg)
	}
}

func TestCreateWritesTheMemory(t *testing.T) {
	for _, c := range []struct {
		memory int
		want   []string
	}{
		{0, nil},
		{6144, []string{"OverrideMemory=true", "MinMemAlloc=512", "MaxMemAlloc=6144"}},
	} {
		g := prism.Game{Minecraft: "1.21.11", FabricLoader: "0.18.4", Memory: c.memory}
		i, err := prism.Create(filepath.Join(t.TempDir(), "mcplay-shaders"), "shaders", g)
		if err != nil {
			t.Fatal(err)
		}
		checkGame(t, i, g)
		cfg, _ := files(t, i)
		for _, line := range c.want {
			if !strings.Contains(string(cfg), line+"\n") {
				t.Errorf("no line %s in %s", line, cfg)
			}
		}
		if c.want == nil && strings.Contains(string(cfg), "Mem") {
			t.Errorf("a memory key was written: %s", cfg)
		}
	}
}

func TestAnUnknownFormatIsRefused(t *testing.T) {
	for _, c := range []struct{ name, old, new, want string }{
		{"instance.cfg", "ConfigVersion=1.3", "ConfigVersion=2.0", `it is in format "2.0", and mcplay knows only 1.2 and 1.3, so run ` + "`mcplay update`"},
		{"mmc-pack.json", `"formatVersion": 1`, `"formatVersion": 2`, "it is in format 2, and mcplay knows only format 1, so run `mcplay update`"},
	} {
		t.Run(c.name, func(t *testing.T) {
			i := instance(t)
			path := filepath.Join(i.Folder, c.name)
			write(t, path, strings.Replace(string(read(t, path)), c.old, c.new, 1))
			cfg, pack := files(t, i)
			want := "Prism Launcher's file " + path + " can't be used: " + c.want
			if _, err := i.Game(); err == nil || err.Error() != want {
				t.Errorf("Game gave %v, want %s", err, want)
			}
			err := i.SetGame(prism.Game{Minecraft: "1.22", FabricLoader: "0.19.0"})
			if err == nil || err.Error() != want {
				t.Errorf("SetGame gave %v, want %s", err, want)
			}
			if cfgNow, packNow := files(t, i); !bytes.Equal(cfg, cfgNow) || !bytes.Equal(pack, packNow) {
				t.Error("a file changed")
			}
		})
	}
}

func TestCreate(t *testing.T) {
	for _, javaArgs := range []string{"", "-Da=b,c -Xss1M"} {
		folder := filepath.Join(t.TempDir(), "mcplay-shaders")
		g := prism.Game{Minecraft: "1.21.11", FabricLoader: "0.18.4", JavaArgs: javaArgs}
		i, err := prism.Create(folder, "shaders; mcsctl", g)
		if err != nil {
			t.Fatal(err)
		}
		checkGame(t, i, g)
		cfg, pack := files(t, i)
		for _, line := range []string{"[General]", "ConfigVersion=1.3", "InstanceType=OneSix", "iconKey=default", `name="shaders; mcsctl"`} {
			if !strings.Contains(string(cfg), line+"\n") {
				t.Errorf("no line %s in %s", line, cfg)
			}
		}
		if _, uids := parts(t, pack); len(uids) != 3 || uids[0] != "net.minecraft" {
			t.Errorf("got components %v", uids)
		}
		if info, err := os.Stat(filepath.Join(folder, "minecraft")); err != nil || !info.IsDir() {
			t.Errorf("no game folder: %v", err)
		}
	}
}

func TestInstanceFollowsInstanceDir(t *testing.T) {
	elsewhere := t.TempDir()
	for _, c := range []struct{ name, cfg, want string }{
		{"no file", "", "instances"},
		{"no key", "[General]\n", "instances"},
		{"empty", "[General]\nInstanceDir=\n", "instances"},
		{"relative", "[General]\nInstanceDir=games\n", "games"},
		{"absolute", "[General]\nInstanceDir=" + elsewhere + "\n", elsewhere},
	} {
		t.Run(c.name, func(t *testing.T) {
			folder := t.TempDir()
			if c.cfg != "" {
				write(t, filepath.Join(folder, "prismlauncher.cfg"), c.cfg)
			}
			want := c.want
			if !filepath.IsAbs(want) {
				want = filepath.Join(folder, want)
			}
			want = filepath.Join(want, "mcplay-shaders")
			i, err := prism.Launcher{Folder: folder}.Instance("shaders")
			if err != nil || i.Folder != want {
				t.Errorf("got %q, %v, want %q", i.Folder, err, want)
			}
		})
	}
}

func TestInstanceRefusesAMissingPrismFolder(t *testing.T) {
	_, err := prism.Launcher{Folder: filepath.Join(t.TempDir(), "none")}.Instance("shaders")
	want := "Prism Launcher has no folder on this Mac: install it, open it once and sign in, then launch again"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestExists(t *testing.T) {
	folder := t.TempDir()
	for path, want := range map[string]bool{folder: true, filepath.Join(folder, "none"): false} {
		if got, err := (prism.Instance{Folder: path}).Exists(); err != nil || got != want {
			t.Errorf("%s: got %v, %v, want %v", path, got, err, want)
		}
	}
}

func TestGameFolderIsDotMinecraftOnlyWhenItIsAlone(t *testing.T) {
	for _, c := range []struct {
		made []string
		want string
	}{
		{nil, "minecraft"},
		{[]string{"minecraft"}, "minecraft"},
		{[]string{".minecraft"}, ".minecraft"},
		{[]string{"minecraft", ".minecraft"}, "minecraft"},
	} {
		i := prism.Instance{Folder: t.TempDir()}
		for _, name := range c.made {
			if err := os.Mkdir(filepath.Join(i.Folder, name), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if got, want := i.GameFolder(), filepath.Join(i.Folder, c.want); got != want {
			t.Errorf("with %v got %q, want %q", c.made, got, want)
		}
	}
}

func TestTryInstanceHasItsOwnFolder(t *testing.T) {
	l := prism.Launcher{Folder: t.TempDir()}
	got, err := l.TryInstance("shaders")
	if want := filepath.Join(l.Folder, "instances", "try-mcplay-shaders"); err != nil || got.Folder != want {
		t.Errorf("got %s, %v, want %s", got.Folder, err, want)
	}
}

func TestSetUpCopyChangesOnlyTheNameAndJoiningAServer(t *testing.T) {
	for name, c := range map[string]struct{ before, want string }{
		"the setting is on": {
			"[General]\nConfigVersion=1.3\nname=shaders\nJoinServerOnLaunch=true\nJoinServerOnLaunchAddress=mc.example\n[UI]\nname=other\nJoinServerOnLaunch=true\n",
			"[General]\nConfigVersion=1.3\nname=\"shaders (try)\"\nJoinServerOnLaunch=false\nJoinServerOnLaunchAddress=mc.example\n[UI]\nname=other\nJoinServerOnLaunch=true\n",
		},
		"the setting isn't there": {
			"[General]\nConfigVersion=1.3\nname=shaders\nJvmArgs=-Xss4M\n[UI]\nname=other\n",
			"[General]\nJoinServerOnLaunch=false\nConfigVersion=1.3\nname=\"shaders (try)\"\nJvmArgs=-Xss4M\n[UI]\nname=other\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			i := instance(t)
			path := filepath.Join(i.Folder, "instance.cfg")
			write(t, path, c.before)
			if err := i.SetUpCopy("shaders (try)"); err != nil {
				t.Fatal(err)
			}
			if got := string(read(t, path)); got != c.want {
				t.Errorf("instance.cfg is %q, want %q", got, c.want)
			}
		})
	}
}

func TestSetMemoryChangesOnlyTheMemory(t *testing.T) {
	i := instance(t)
	path := filepath.Join(i.Folder, "instance.cfg")
	cfg, pack := files(t, i)
	if err := i.SetMemory(6144); err != nil {
		t.Fatal(err)
	}
	want := sample
	want.Memory = 6144
	checkGame(t, i, want)
	cfgNow, packNow := files(t, i)
	if !bytes.Equal(pack, packNow) {
		t.Errorf("mmc-pack.json changed:\n%s", packNow)
	}
	others := func(data []byte) string {
		var kept []string
		for line := range strings.Lines(string(data)) {
			if !strings.HasPrefix(line, "OverrideMemory=") && !strings.HasPrefix(line, "MinMemAlloc=") && !strings.HasPrefix(line, "MaxMemAlloc=") {
				kept = append(kept, line)
			}
		}
		return strings.Join(kept, "")
	}
	if got := others(cfgNow); got != others(cfg) {
		t.Errorf("more than the memory changed in %s:\n%s", path, got)
	}
}

func TestSetMemoryWritesNothingForNoneOrTheSameAmount(t *testing.T) {
	for _, limit := range []int{0, sample.Memory} {
		i := instance(t)
		path := filepath.Join(i.Folder, "instance.cfg")
		then := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		if err := os.Chtimes(path, then, then); err != nil {
			t.Fatal(err)
		}
		if err := i.SetMemory(limit); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(then) {
			t.Errorf("with %d instance.cfg was written, %v", limit, err)
		}
	}
}

func TestPrismChoosesItsOwnJavaAgainAndNeverThePlayers(t *testing.T) {
	const javas = "/prism data/java"
	for name, c := range map[string]struct {
		lines string
		prism bool
	}{
		"one Prism downloaded":              {"AutomaticJava=true\nJavaPath=/prism data/java/java-runtime-delta/bin/java\nOverrideJavaLocation=true\n", true},
		"one Prism found on the Mac":        {"AutomaticJava=true\nJavaPath=/usr/bin/java\nOverrideJavaLocation=true\n", true},
		"one in its folder, with no mark":   {"JavaPath=/prism data/java/java-runtime-delta/bin/java\nOverrideJavaLocation=true\n", true},
		"the player's":                      {"AutomaticJava=false\nJavaPath=/usr/bin/java\nOverrideJavaLocation=true\n", false},
		"the player's, in a folder like it": {"JavaPath=/prism data/java-mine/bin/java\nOverrideJavaLocation=true\n", false},
		"turned off":                        {"AutomaticJava=true\nJavaPath=/prism data/java/java-runtime-delta/bin/java\nOverrideJavaLocation=false\n", false},
		"none":                              {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			i := instance(t)
			i.Javas = javas
			before := "[General]\nConfigVersion=1.3\n" + c.lines + "name=A made up pack\n"
			write(t, filepath.Join(i.Folder, "instance.cfg"), before)
			if got, err := i.HasPrismsJava(); err != nil || got != c.prism {
				t.Errorf("got %v, %v, want %v", got, err, c.prism)
			}
			if err := i.LetPrismChooseJava(); err != nil {
				t.Fatal(err)
			}
			want := before
			if c.prism {
				want = strings.Replace(before, "OverrideJavaLocation=true", "OverrideJavaLocation=false", 1)
			}
			if cfg, _ := files(t, i); string(cfg) != want {
				t.Errorf("instance.cfg is\n%s\nwant\n%s", cfg, want)
			}
		})
	}
}

func TestTheFolderOfPrismsJavasIsTheOneItIsSetTo(t *testing.T) {
	folder := t.TempDir()
	for name, c := range map[string]struct{ cfg, want string }{
		"none set":      {"[General]\n", filepath.Join(folder, "java")},
		"in its folder": {"[General]\nJavaDir=runtimes\n", filepath.Join(folder, "runtimes")},
		"elsewhere":     {"[General]\nJavaDir=/made up/java\n", "/made up/java"},
	} {
		t.Run(name, func(t *testing.T) {
			write(t, filepath.Join(folder, "prismlauncher.cfg"), c.cfg)
			if i, err := (prism.Launcher{Folder: folder}).Instance("shaders"); err != nil || i.Javas != c.want {
				t.Errorf("got %q, %v, want %q", i.Javas, err, c.want)
			}
		})
	}
}
