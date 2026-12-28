package pack_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/pack"
)

func TestTheVersionsAreReadFromTheDescriptionsSecondLine(t *testing.T) {
	none := pack.Running{Minecraft: "1.21.11"}
	otherForm := pack.Running{Minecraft: "1.21.11", Why: pack.VersionsInOtherForm}
	damaged := pack.Running{Minecraft: "1.21.11", Why: pack.VersionsDamaged}
	loader := pack.Running{Minecraft: "1.21.11", FabricLoader: "0.19.0"}
	mods := pack.Running{Minecraft: "1.21.11", FabricLoader: "0.19.0", Mods: []string{"dhNew001", "apiNew01"}}
	for name, c := range map[string]struct {
		description string
		want        pack.Running
	}{
		"loader and mods":          {"Our world\nmcs1:0.19.0:dhNew001.apiNew01", mods},
		"no mods":                  {"Our world\nmcs1:0.19.0:", loader},
		"an empty owner's line":    {"\nmcs1:0.19.0:dhNew001.apiNew01", mods},
		"a third line":             {"Our world\nmcs1:0.19.0:dhNew001.apiNew01\nmore", mods},
		"nothing":                  {"", none},
		"only the owner's line":    {"Our world", none},
		"on the first line only":   {"mcs1:0.19.0:dhNew001", none},
		"an empty second line":     {"Our world\n", none},
		"another form":             {"Our world\nmcs2:0.19.0:dhNew001", otherForm},
		"other words":              {"Our world\nHave fun", none},
		"no mods part":             {"Our world\nmcs1:0.19.0", damaged},
		"a part too many":          {"Our world\nmcs1:0.19.0:dhNew001:", damaged},
		"no loader":                {"Our world\nmcs1::dhNew001", damaged},
		"a path for a loader":      {"Our world\nmcs1:../0.19.0:dhNew001", damaged},
		"an empty mod":             {"Our world\nmcs1:0.19.0:dhNew001..apiNew01", damaged},
		"a dot at the end":         {"Our world\nmcs1:0.19.0:dhNew001.", damaged},
		"a path for a mod":         {"Our world\nmcs1:0.19.0:dhNew001.a/b", damaged},
		"a control character":      {"Our world\nmcs1:0.19.0:dhNew001.\x1b[2J", damaged},
		"a return before the line": {"Our world\r\nmcs1:0.19.0:dhNew001\r", damaged},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pack.ReadRunning("1.21.11", c.description)
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, %v, want %+v", got, err, c.want)
			}
			if got.GivesVersions() != (c.want.FabricLoader != "") {
				t.Errorf("GivesVersions is %v", got.GivesVersions())
			}
		})
	}
}

func TestTheVersionsLineIsReadBack(t *testing.T) {
	for name, mods := range map[string][]string{"mods": {"dhNew001", "apiNew01"}, "no mods": nil} {
		t.Run(name, func(t *testing.T) {
			got, err := pack.ReadRunning("1.21.11", "Our world\n"+pack.VersionsLine("0.19.0", mods))
			want := pack.Running{Minecraft: "1.21.11", FabricLoader: "0.19.0", Mods: mods}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, %v, want %+v", got, err, want)
			}
		})
	}
}

func TestAMinecraftVersionThatNoSetCanBeForIsRefused(t *testing.T) {
	for name, minecraft := range map[string]string{
		"none":                "",
		"a path":              "../1.21.11",
		"a hidden file":       ".1.21.11",
		"a control character": "1.21.11\x1b[2J",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := pack.ReadRunning(minecraft, "Our world\nmcs1:0.19.0:")
			if err == nil || minecraft != "" && strings.Contains(err.Error(), minecraft) {
				t.Errorf("got %v, want an error that doesn't quote the version", err)
			}
		})
	}
}
