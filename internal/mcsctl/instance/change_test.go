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
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/mcsctl/prism"
)

const (
	prismOpen = "/Applications/Prism Launcher.app/Contents/MacOS/prismlauncher\n"
	quitPrism = "the game's Java arguments or memory have to change, and Prism Launcher can write the old ones back: quit Prism Launcher, and this goes on by itself"
)

// launched is a Mac that has launched want() once.
func launched(t *testing.T) (*mac, pack.Want, prism.Instance) {
	t.Helper()
	m := newMac(t)
	want := m.want()
	inst, err := m.launch(want)
	if err != nil {
		t.Fatal(err)
	}
	m.said, m.modrinth.Downloaded = nil, nil
	return m, want, inst
}

// without returns want without the items of the project, and then with more.
func without(want pack.Want, project string, more ...pack.Item) pack.Want {
	want.Items = slices.DeleteFunc(slices.Clone(want.Items), func(i pack.Item) bool { return i.Project == project })
	want.Items = append(want.Items, more...)
	return want
}

func (m *mac) again(want pack.Want) {
	m.t.Helper()
	if _, err := m.launch(want); err != nil {
		m.t.Fatal(err)
	}
}

func write(t *testing.T, folder, name, content string) {
	t.Helper()
	path := filepath.Join(folder, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkGame(t *testing.T, inst prism.Instance, want prism.Game) {
	t.Helper()
	if got, err := inst.Game(); err != nil || got != want {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
}

func checkFiles(t *testing.T, folder string, want map[string]string) {
	t.Helper()
	if got := files(t, folder); !maps.Equal(got, want) {
		t.Errorf("%s has %v, want %v", folder, got, want)
	}
}

// newer is want() with another version of every item.
func (m *mac) newer(minecraft string) pack.Want {
	shared := m.addVersion(pack.Mod, "fabric-api", "api-"+minecraft, "api-"+minecraft+".jar", "api for "+minecraft)
	shared.SHA512, shared.FileName = "", ""
	item := func(kind pack.Kind, project, end string) pack.Item {
		version := project + "-" + minecraft
		return m.addVersion(kind, project, version, version+end, version)
	}
	return pack.Want{
		Minecraft:    minecraft,
		FabricLoader: "0.19.0",
		JavaArgs:     []string{"-XX:+UseZGC"},
		Items: []pack.Item{
			shared,
			item(pack.Mod, "sodium", ".jar"),
			item(pack.Shader, "bsl", ".zip"),
			item(pack.ResourcePack, "faithful", ".zip"),
		},
	}
}

func setFiles(minecraft string) map[string]string {
	return map[string]string{
		"mods/api-" + minecraft + ".jar":               "api for " + minecraft,
		"mods/sodium-" + minecraft + ".jar":            "sodium-" + minecraft,
		"shaderpacks/bsl-" + minecraft + ".zip":        "bsl-" + minecraft,
		"resourcepacks/faithful-" + minecraft + ".zip": "faithful-" + minecraft,
	}
}

func TestTheInstanceFollowsTheServer(t *testing.T) {
	tests := []struct {
		name      string
		minecraft string // of the new set, or "" when only Fabric and a shared mod moved
	}{
		{name: "a release took the server to a newer Minecraft", minecraft: "26.5"},
		{name: "an undo took the server back to an older Minecraft", minecraft: "26.3"},
		{name: "a release changed only Fabric and a shared mod's version"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m, want, inst := launched(t)
			var wantFiles map[string]string
			if test.minecraft != "" {
				want = m.newer(test.minecraft)
				wantFiles = setFiles(test.minecraft)
			} else {
				shared := m.addVersion(pack.Mod, "fabric-api", "fabric-api-2", "fabric-api-2.jar", "the new api")
				shared.SHA512, shared.FileName = "", ""
				want = without(want, "fabric-api", shared)
				want.FabricLoader = "0.19.1"
				wantFiles = map[string]string{
					"mods/fabric-api-2.jar":      "the new api",
					"mods/sodium.jar":            "a mod",
					"shaderpacks/bsl.zip":        "a shader",
					"resourcepacks/faithful.zip": "textures",
				}
			}
			m.again(want)
			checkGame(t, inst, prism.Game{Minecraft: want.Minecraft, FabricLoader: want.FabricLoader, JavaArgs: "-XX:+UseZGC"})
			checkFiles(t, inst.GameFolder(), wantFiles)
		})
	}
}

func TestAModTheSetDroppedIsGone(t *testing.T) {
	m, want, inst := launched(t)
	m.again(without(want, "sodium"))
	checkFiles(t, inst.GameFolder(), map[string]string{
		"mods/fabric-api.jar":        "the api",
		"shaderpacks/bsl.zip":        "a shader",
		"resourcepacks/faithful.zip": "textures",
	})
	if record := files(t, inst.Folder)["mcsctl.json"]; strings.Contains(record, "sodium") {
		t.Errorf("the record still has sodium:\n%s", record)
	}
}

func TestAFileThatCannotBeHadOrTrustedChangesNothing(t *testing.T) {
	tests := []struct {
		name  string
		spoil func(m *mac, third pack.Item)
	}{
		{"Modrinth doesn't answer for the third", func(m *mac, third pack.Item) {
			m.modrinth.Errs = map[string]error{m.modrinth.Versions[third.Version][0].Address: errors.New("Modrinth is down")}
		}},
		{"the third arrives but doesn't match its hash", func(m *mac, third pack.Item) {
			m.modrinth.Contents[m.modrinth.Versions[third.Version][0].Address] = "something else"
		}},
		{"the third would come from a site not Modrinth's", func(m *mac, third pack.Item) {
			m.modrinth.Versions[third.Version][0].Address = "https://example.com/three.jar"
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m, want, inst := launched(t)
			third := m.add(pack.Mod, "three", "three.jar", "3")
			want = without(want, "faithful", m.add(pack.Mod, "one", "one.jar", "1"), m.add(pack.Mod, "two", "two.jar", "2"), third)
			want.Minecraft, want.FabricLoader, want.JavaArgs = "26.5", "0.19.1", []string{"-Xss4M"}
			test.spoil(m, third)
			before := files(t, inst.Folder)
			_, err := m.launch(want)
			if err == nil || !strings.Contains(err.Error(), "three.jar") {
				t.Errorf("got %v, want an error naming three.jar", err)
			}
			checkFiles(t, inst.Folder, before)
		})
	}
}

func TestThePlayersOwnFilesStayAsTheyWere(t *testing.T) {
	m, want, inst := launched(t)
	own := map[string]string{
		"options.txt":                    "key_jump:x",
		"screenshots/a.png":              "a picture",
		"saves/w/level.dat":              "terrain",
		"Distant_Horizons_server_data/x": "far terrain",
		"mods/mine.jar":                  "added by hand",
		"mods/sodium.jar":                "the player's build of it",
	}
	for name, content := range own {
		write(t, inst.GameFolder(), name, content)
	}
	m.again(without(want, "sodium", m.add(pack.Mod, "lithium", "lithium.jar", "another")))
	wantFiles := maps.Clone(own)
	maps.Copy(wantFiles, map[string]string{
		"mods/fabric-api.jar":        "the api",
		"mods/lithium.jar":           "another",
		"shaderpacks/bsl.zip":        "a shader",
		"resourcepacks/faithful.zip": "textures",
	})
	checkFiles(t, inst.GameFolder(), wantFiles)
}

func TestAPlayersFileInTheWayIsNamedAndKept(t *testing.T) {
	m, want, inst := launched(t)
	write(t, inst.GameFolder(), "mods/lithium.jar", "the player's")
	write(t, inst.GameFolder(), "mods/iris.jar/inside", "a folder of the player's")
	want = without(want, "sodium", m.add(pack.Mod, "lithium", "lithium.jar", "another"), m.add(pack.Mod, "iris", "iris.jar", "shaders"))
	want.Minecraft = "26.5"
	before := files(t, inst.Folder)
	_, err := m.launch(want)
	var lines []string
	for _, name := range []string{"lithium.jar", "iris.jar"} {
		lines = append(lines, filepath.Join(inst.GameFolder(), "mods", name)+
			" is in the way: mcsctl didn't install it, and the set of shaders has a file of that name. Move or rename yours, then launch again")
	}
	if err == nil || err.Error() != strings.Join(lines, "\n") {
		t.Errorf("got %v, want %v", err, lines)
	}
	checkFiles(t, inst.Folder, before)
}

func TestAPlayersFileAddedDuringTheDownloadsIsKept(t *testing.T) {
	m, want, inst := launched(t)
	wantFiles := files(t, inst.Folder)
	wantFiles["minecraft/mods/lithium.jar"] = "the player's"
	// The player is told how many files to get just before they are downloaded.
	m.onTell = func() { write(t, inst.GameFolder(), "mods/lithium.jar", "the player's") }
	_, err := m.launch(without(want, "sodium", m.add(pack.Mod, "lithium", "lithium.jar", "another")))
	if err == nil || !strings.Contains(err.Error(), filepath.Join(inst.GameFolder(), "mods", "lithium.jar")+" is in the way") {
		t.Errorf("got %v", err)
	}
	if len(m.modrinth.Downloaded) != 1 {
		t.Errorf("downloaded %v, want the one file before the refusal", m.modrinth.Downloaded)
	}
	checkFiles(t, inst.Folder, wantFiles)
}

func TestAPlayersFileThatIsTheSetsIsNotTakenOver(t *testing.T) {
	m, want, inst := launched(t)
	write(t, inst.GameFolder(), "mods/lithium.jar", "another")
	m.again(without(want, "", m.add(pack.Mod, "lithium", "lithium.jar", "another")))
	m.again(want)
	if got := files(t, inst.GameFolder())["mods/lithium.jar"]; got != "another" {
		t.Errorf("the player's mods/lithium.jar has %q", got)
	}
}

func TestNothingToChangeLeavesTheInstanceAlone(t *testing.T) {
	tests := []struct {
		name  string
		bring func(m *mac, want pack.Want, inst prism.Instance) // to the state the last launch finds
	}{
		{"no amount of memory is set, and the instance has none", func(*mac, pack.Want, prism.Instance) {}},
		{"6144 is set, and an earlier launch gave it to the instance", func(m *mac, want pack.Want, _ prism.Instance) {
			m.memory = 6144
			m.again(want)
		}},
		{"no amount is set, and the player chose 5120 for the instance", func(m *mac, _ pack.Want, inst prism.Instance) {
			game, err := inst.Game()
			if err != nil {
				m.t.Fatal(err)
			}
			game.Memory = 5120
			if err := inst.SetGame(game); err != nil {
				m.t.Fatal(err)
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m, want, inst := launched(t)
			test.bring(m, want, inst)
			down := errors.New("Modrinth is down")
			m.modrinth.Errs = map[string]error{}
			for version := range m.modrinth.Versions {
				m.modrinth.Errs[version] = down
			}
			old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
			walk := func(see func(path string, entry fs.DirEntry)) {
				err := filepath.WalkDir(inst.Folder, func(path string, entry fs.DirEntry, err error) error {
					if err == nil {
						see(path, entry)
					}
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			walk(func(path string, _ fs.DirEntry) {
				if err := os.Chtimes(path, old, old); err != nil {
					t.Fatal(err)
				}
			})
			m.again(want)
			walk(func(path string, entry fs.DirEntry) {
				if info, err := entry.Info(); err != nil || !info.ModTime().Equal(old) {
					t.Errorf("%s was changed", path)
				}
			})
		})
	}
}

func TestAShaderWithAFixedNameIsReplaced(t *testing.T) {
	m, want, inst := launched(t)
	m.again(without(want, "bsl", m.addVersion(pack.Shader, "bsl", "bsl-2", "bsl.zip", "a newer shader")))
	if got := files(t, inst.GameFolder())["shaderpacks/bsl.zip"]; got != "a newer shader" {
		t.Errorf("shaderpacks/bsl.zip has %q", got)
	}
}

func TestASetsFileThePlayerDeletedComesBack(t *testing.T) {
	m, want, inst := launched(t)
	before := files(t, inst.GameFolder())
	for name := range before {
		if err := os.Remove(filepath.Join(inst.GameFolder(), filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	m.again(want)
	checkFiles(t, inst.GameFolder(), before)
}

func TestARunningGameIsNotChanged(t *testing.T) {
	m, want, inst := launched(t)
	m.ps = []string{"java -Djava.library.path=" + inst.Folder + "/natives -cp x\n"}
	before := files(t, inst.Folder)
	_, err := m.launch(without(want, "sodium"))
	if err == nil || err.Error() != "the game of shaders is already running, so nothing was changed: quit it, then launch again" {
		t.Errorf("got %v", err)
	}
	checkFiles(t, inst.Folder, before)
}

func TestAGameStartedDuringTheDownloadsIsNotChanged(t *testing.T) {
	m, want, inst := launched(t)
	m.ps = []string{"", "java -Djava.library.path=" + inst.Folder + "/natives -cp x\n"}
	before := files(t, inst.Folder)
	_, err := m.launch(without(want, "sodium", m.add(pack.Mod, "lithium", "lithium.jar", "another")))
	if err == nil || err.Error() != "the game of shaders is already running, so nothing was changed: quit it, then launch again" {
		t.Errorf("got %v", err)
	}
	if len(m.modrinth.Downloaded) != 1 {
		t.Errorf("downloaded %v, want the one file before the refusal", m.modrinth.Downloaded)
	}
	checkFiles(t, inst.Folder, before)
}

func TestNewJavaArgumentsWaitForPrismToClose(t *testing.T) {
	m, want, inst := launched(t)
	m.ps = []string{prismOpen, prismOpen, prismOpen, ""}
	want.JavaArgs = []string{"-Xss4M"}
	m.again(want)
	if !slices.Equal(m.said, []string{quitPrism}) {
		t.Errorf("said %q", m.said)
	}
	if len(m.ps) != 1 || m.ps[0] != "" {
		t.Errorf("ps wasn't asked until Prism was closed: %q is left", m.ps)
	}
	checkGame(t, inst, prism.Game{Minecraft: "26.4", FabricLoader: "0.19.0", JavaArgs: "-Xss4M"})
}

func TestNewVersionsDoNotWaitForPrism(t *testing.T) {
	m, _, inst := launched(t)
	m.ps = []string{prismOpen}
	m.again(m.newer("26.5"))
	if slices.Contains(m.said, quitPrism) {
		t.Errorf("said %q", m.said)
	}
	checkGame(t, inst, prism.Game{Minecraft: "26.5", FabricLoader: "0.19.0", JavaArgs: "-XX:+UseZGC"})
}

func TestASetWithoutJavaArguments(t *testing.T) {
	t.Run("leaves the player's", func(t *testing.T) {
		m, want, inst := launched(t)
		players := prism.Game{Minecraft: "26.4", FabricLoader: "0.19.0", JavaArgs: "-Xmx8G"}
		if err := inst.SetGame(players); err != nil {
			t.Fatal(err)
		}
		want.JavaArgs = nil
		m.again(want)
		m.again(want)
		checkGame(t, inst, players)
	})
	t.Run("takes a launch's own away", func(t *testing.T) {
		m, want, inst := launched(t)
		want.JavaArgs = nil
		m.again(want)
		checkGame(t, inst, prism.Game{Minecraft: "26.4", FabricLoader: "0.19.0"})
	})
}

func TestALaunchStoppedHalfwayIsFinishedByTheNext(t *testing.T) {
	m, want, inst := launched(t)
	sodium := m.addVersion(pack.Mod, "sodium", "sodium-2", "sodium-2.jar", "a newer mod")
	complementary := m.add(pack.Shader, "complementary", "complementary.zip", "another shader")
	want = without(want, "sodium", sodium, complementary)

	// The mod is moved in, and then the shader can't be.
	shaders := filepath.Join(inst.GameFolder(), "shaderpacks")
	if err := os.Chmod(shaders, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shaders, 0o755) }) // so that the temp folder can be removed
	_, err := m.launch(want)
	if err == nil || !strings.HasPrefix(err.Error(), "the game of shaders is only partly updated: launch again to finish it: ") {
		t.Fatalf("got %v", err)
	}
	if got := files(t, inst.GameFolder())["mods/sodium-2.jar"]; got != "a newer mod" {
		t.Fatalf("mods/sodium-2.jar has %q", got)
	}
	if err := os.Chmod(shaders, 0o755); err != nil {
		t.Fatal(err)
	}

	m.again(want)
	wantFiles := map[string]string{
		"mods/fabric-api.jar":           "the api",
		"mods/sodium-2.jar":             "a newer mod",
		"shaderpacks/bsl.zip":           "a shader",
		"shaderpacks/complementary.zip": "another shader",
		"resourcepacks/faithful.zip":    "textures",
	}
	checkFiles(t, inst.GameFolder(), wantFiles)
	// The next set without it takes it away, so the record owns the file.
	m.again(without(want, "sodium"))
	delete(wantFiles, "mods/sodium-2.jar")
	checkFiles(t, inst.GameFolder(), wantFiles)
}

func TestTheFirstLaunchWithAnAmountOfMemory(t *testing.T) {
	m := newMac(t)
	m.memory = 6144
	want := m.want()
	inst, err := m.launch(want)
	if err != nil {
		t.Fatal(err)
	}
	game := prism.Game{Minecraft: "26.4", FabricLoader: "0.19.0", JavaArgs: "-XX:+UseZGC", Memory: 6144}
	checkGame(t, inst, game)
	m.said, m.ps = nil, []string{prismOpen}
	m.again(want)
	if len(m.said) != 0 {
		t.Errorf("said %q", m.said)
	}
}

func TestANewAmountOfMemoryWaitsForPrismToClose(t *testing.T) {
	m := newMac(t)
	m.memory = 6144
	want := m.want()
	inst, err := m.launch(want)
	if err != nil {
		t.Fatal(err)
	}
	m.said, m.memory, m.ps = nil, 8192, []string{prismOpen, prismOpen, prismOpen, ""}
	m.again(want)
	if !slices.Equal(m.said, []string{quitPrism}) {
		t.Errorf("said %q", m.said)
	}
	if len(m.ps) != 1 || m.ps[0] != "" {
		t.Errorf("ps wasn't asked until Prism was closed: %q is left", m.ps)
	}
	checkGame(t, inst, prism.Game{Minecraft: "26.4", FabricLoader: "0.19.0", JavaArgs: "-XX:+UseZGC", Memory: 8192})
}

func TestWithoutAnAmountThePlayersMemoryStays(t *testing.T) {
	m, want, inst := launched(t)
	game := prism.Game{Minecraft: "26.4", FabricLoader: "0.19.0", JavaArgs: "-XX:+UseZGC", Memory: 5120}
	if err := inst.SetGame(game); err != nil {
		t.Fatal(err)
	}
	m.ps = []string{prismOpen}
	m.again(want)
	checkGame(t, inst, game)
	m.again(m.newer("26.5"))
	if slices.Contains(m.said, quitPrism) {
		t.Errorf("said %q", m.said)
	}
	game.Minecraft = "26.5"
	checkGame(t, inst, game)
}
