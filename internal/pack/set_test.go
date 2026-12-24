package pack_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/pack"
)

var hash = strings.Repeat("0f", 64)

var example = `{"format":1,"body":{"minecraft":"1.21.11",` +
	`"pickedAgainst":{"fabricLoader":"0.18.4","mods":{"distanthorizons":"dhOld001"}},` +
	`"javaArgs":["-XX:+UseZGC"],` +
	`"items":[{"kind":"mod","project":"distanthorizons","version":"server"},` +
	`{"kind":"shader","project":"made-up-shader","version":"shNew001","sha512":"` + hash + `","fileName":"made-up-shader.zip"}],` +
	`"leftOut":[{"project":"made-up-menu","why":"it isn't out for Minecraft 1.21.11 yet"}],` +
	`"startingSettings":[{"path":"made-up/mod.toml","text":"on = false\n"}]}}`

func TestASetHasAllThatIsWrittenInItsFile(t *testing.T) {
	got, err := pack.DecodeSet([]byte(example), "1.21.11")
	if err != nil {
		t.Fatal(err)
	}
	want := pack.Set{
		Minecraft: "1.21.11",
		PickedAgainst: pack.PickedAgainst{
			FabricLoader: "0.18.4",
			Mods:         map[string]string{"distanthorizons": "dhOld001"},
		},
		JavaArgs: []string{"-XX:+UseZGC"},
		Items: []pack.Item{
			{Kind: pack.Mod, Project: "distanthorizons", Version: pack.ServerVersion},
			{Kind: pack.Shader, Project: "made-up-shader", Version: "shNew001", SHA512: hash, FileName: "made-up-shader.zip"},
		},
		LeftOut: []pack.LeftOut{{Project: "made-up-menu", Why: "it isn't out for Minecraft 1.21.11 yet"}},

		StartingSettings: []pack.Setting{{Path: "made-up/mod.toml", Text: "on = false\n"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if !got.Items[0].Shared() || got.Items[1].Shared() {
		t.Errorf("want only distanthorizons to take the server's version")
	}
}

// changed is the example with one thing in it replaced.
func changed(t *testing.T, set, old, with string) string {
	t.Helper()
	if !strings.Contains(set, old) {
		t.Fatalf("the set has no %q", old)
	}
	return strings.Replace(set, old, with, 1)
}

func TestASetWithAMistakeIsRefused(t *testing.T) {
	const shared = `"version":"server"}`
	another := func(project, fileName string) string {
		return shared + `,{"kind":"shader","project":"` + project + `","version":"v1","sha512":"` + hash + `","fileName":"` + fileName + `"}`
	}
	for name, c := range map[string]struct{ old, with, want string }{
		"another version's": {`"minecraft":"1.21.11"`, `"minecraft":"1.21.10"`,
			`it is for Minecraft "1.21.10", and its file is named for 1.21.11`},
		"no Fabric loader": {`"fabricLoader":"0.18.4",`, ``,
			"it doesn't say which Fabric loader it was picked against"},
		"blank Fabric loader": {`"fabricLoader":"0.18.4"`, `"fabricLoader":" "`,
			"it doesn't say which Fabric loader it was picked against"},
		"blank Java argument": {`"-XX:+UseZGC"`, `" "`, "it has an empty Java argument"},
		"most memory": {`"-XX:+UseZGC"`, `"-Xmx6G"`,
			`it has the Java argument "-Xmx6G", which a set can't have: the game's memory and its Java are each Mac's own`},
		"most memory, spelt out": {`"-XX:+UseZGC"`, `"-XX:MaxHeapSize=6G"`,
			`it has the Java argument "-XX:MaxHeapSize=6G", which a set can't have`},
		"a Java of its own": {`"-XX:+UseZGC"`, `"-version:21"`,
			`it has the Java argument "-version:21", which a set can't have`},
		"bad project": {`"project":"made-up-shader"`, `"project":"made up"`,
			`item 2 has the project "made up", which isn't a name or an ID on Modrinth`},
		"unknown kind": {`"kind":"shader"`, `"kind":"plugin"`,
			`made-up-shader has the kind "plugin": use mod, shader or resource-pack`},
		"project twice": {shared, another("made-up-shader", "other.zip"), "made-up-shader is in the set twice"},
		"shared shader": {`"kind":"mod"`, `"kind":"shader"`,
			"distanthorizons takes the server's version, so it has to be a mod, and has no sha512 or fileName of its own"},
		"shared mod with a hash": {shared, `"version":"server","sha512":"` + hash + `"}`,
			"distanthorizons takes the server's version, so it has to be a mod, and has no sha512 or fileName of its own"},
		"shared mod with a file name": {shared, `"version":"server","fileName":"distanthorizons.jar"}`,
			"distanthorizons takes the server's version, so it has to be a mod, and has no sha512 or fileName of its own"},
		"shared version unsaid": {`"distanthorizons":"dhOld001"`, ``,
			"distanthorizons takes the server's version, and pickedAgainst doesn't say which that was"},
		"bad version": {`"version":"shNew001"`, `"version":"new one"`,
			`made-up-shader has the version "new one", which isn't a version's ID on Modrinth`},
		"bad hash": {hash, strings.ToUpper(hash), "made-up-shader needs a sha512 of 128 digits and small letters a to f"},
		"file in a folder": {`"made-up-shader.zip"`, `"shaders/made-up-shader.zip"`,
			`made-up-shader has the fileName "shaders/made-up-shader.zip", which isn't a plain file name`},
		"file in a Windows folder": {`"made-up-shader.zip"`, `"shaders\\made-up-shader.zip"`,
			`made-up-shader has the fileName "shaders\\made-up-shader.zip", which isn't a plain file name`},
		"hidden file": {`"made-up-shader.zip"`, `".made-up-shader.zip"`,
			`made-up-shader has the fileName ".made-up-shader.zip", which isn't a plain file name`},
		"file name of two lines": {`"made-up-shader.zip"`, `"made-up\nshader.zip"`,
			`made-up-shader has the fileName "made-up\nshader.zip", which isn't a plain file name`},
		"no file name": {`"made-up-shader.zip"`, `""`,
			`made-up-shader has the fileName "", which isn't a plain file name`},
		"file name twice": {shared, another("other", "Made-Up-Shader.zip"),
			"made-up-shader has the same fileName as another shader"},
		"left out without a why": {`"it isn't out for Minecraft 1.21.11 yet"`, `""`,
			"what is left out needs both a project and a why"},
		"left out without a project": {`"project":"made-up-menu"`, `"project":""`,
			"what is left out needs both a project and a why"},
		"misspelt key": {`"javaArgs"`, `"javaArg"`, "unknown field"},
		"newer format": {`"format":1`, `"format":2`, "this program needs updating"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := pack.DecodeSet([]byte(changed(t, example, c.old, c.with)), "1.21.11")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestAShaderAndAResourcePackMayShareAFileName(t *testing.T) {
	const shared = `"version":"server"}`
	set := changed(t, example, shared, shared+`,{"kind":"resource-pack","project":"made-up-textures","version":"v1","sha512":"`+hash+`","fileName":"made-up-shader.zip"}`)
	got, err := pack.DecodeSet([]byte(set), "1.21.11")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 3 {
		t.Errorf("got %+v, want 3 items", got.Items)
	}
}

func TestEveryMistakeInASetIsNamed(t *testing.T) {
	set := changed(t, example, `"fabricLoader":"0.18.4",`, ``)
	set = changed(t, set, `"-XX:+UseZGC"`, `""`)
	_, err := pack.DecodeSet([]byte(set), "1.21.11")
	for _, want := range []string{"which Fabric loader", "an empty Java argument"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}

func TestReadSetTakesTheVersionFromTheSet(t *testing.T) {
	set, err := pack.ReadSet([]byte(example))
	if err != nil || set.Minecraft != "1.21.11" {
		t.Fatalf("got %+v, %v, want the set for 1.21.11", set, err)
	}
	for _, version := range []string{"", "1.21/11", "../1.21.11", ".1.21.11", "1.21.11 (2)"} {
		data := changed(t, example, `"minecraft":"1.21.11"`, `"minecraft":"`+version+`"`)
		if _, err := pack.ReadSet([]byte(data)); err == nil || !strings.Contains(err.Error(), "which Minecraft version it is for") {
			t.Errorf("%q: got %v, want the version refused", version, err)
		}
	}
}

func TestASetWithoutStartingSettingsHasNone(t *testing.T) {
	set, err := pack.ReadSet([]byte(changed(t, example, `,"startingSettings":[{"path":"made-up/mod.toml","text":"on = false\n"}]`, ``)))
	if err != nil || len(set.StartingSettings) != 0 {
		t.Fatalf("got %+v, %v, want a set with no starting settings", set.StartingSettings, err)
	}
}

func TestABadStartingSettingIsRefused(t *testing.T) {
	const entry = `{"path":"made-up/mod.toml","text":"on = false\n"}`
	for _, path := range []string{
		``, `/mod.toml`, `..`, `../mod.toml`, `made-up/../../mod.toml`, `.`, `./mod.toml`, `.mod.toml`,
		`.made-up/mod.toml`, `made-up/`, `made-up//mod.toml`, `made-up\\mod.toml`, `mod\ntoml`,
	} {
		data := changed(t, example, `"made-up/mod.toml"`, `"`+path+`"`)
		_, err := pack.ReadSet([]byte(data))
		if err == nil || !strings.Contains(err.Error(), "starting setting 1 has the path") ||
			!strings.Contains(err.Error(), "isn't a plain path inside the game's config folder") {
			t.Errorf("%q: got %v, want the path refused", path, err)
		}
	}
	for name, c := range map[string]struct{ with, want string }{
		"twice":        {entry + `,{"path":"Made-Up/Mod.toml","text":"x"}`, "Made-Up/Mod.toml is in the starting settings twice"},
		"no text":      {`{"path":"made-up/mod.toml","text":""}`, "the starting setting made-up/mod.toml has no text"},
		"blank text":   {`{"path":"made-up/mod.toml","text":" \n"}`, "the starting setting made-up/mod.toml has no text"},
		"misspelt key": {`{"file":"mod.toml","text":"x"}`, "unknown field"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := pack.ReadSet([]byte(changed(t, example, entry, c.with)))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestMayNeedNewer(t *testing.T) {
	for name, c := range map[string]struct {
		old, with string
		want      bool
	}{
		"newer format":                            {`"format":1`, `"format":2`, true},
		"unknown key at the top":                  {`"javaArgs"`, `"javaArg"`, true},
		"unknown key in an item":                  {`"kind":"shader"`, `"kind":"shader","side":"client"`, true},
		"unknown kind":                            {`"kind":"shader"`, `"kind":"plugin"`, true},
		"no Fabric loader":                        {`"fabricLoader":"0.18.4",`, ``, false},
		"a value of another type":                 {`"minecraft":"1.21.11"`, `"minecraft":1`, false},
		"unknown key and a value of another type": {`"minecraft":"1.21.11"`, `"new":true,"minecraft":1`, false},
		"no format":                               {`"format":1,`, ``, false},
		"a file cut off":                          {`}]}}`, ``, false},
	} {
		t.Run(name, func(t *testing.T) {
			data := []byte(changed(t, example, c.old, c.with))
			_, readErr := pack.ReadSet(data)
			_, decodeErr := pack.DecodeSet(data, "1.21.11")
			for _, err := range []error{readErr, decodeErr} {
				if err == nil {
					t.Fatal("the set was taken")
				}
				if got := pack.MayNeedNewer(fmt.Errorf("it can't be added: %w", err)); got != c.want {
					t.Errorf("MayNeedNewer(%v) = %v, want %v", err, got, c.want)
				}
			}
		})
	}
}
