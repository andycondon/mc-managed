package pack_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/pack/packtest"
)

// followed is a set with two shared mods, one named in other capitals than
// Modrinth's and one by its ID, and a mod at a version of its own. The server
// has versions of all three, and of a mod that the set lacks.
func followed() (pack.Set, pack.Running, *packtest.Modrinth) {
	set := pack.Set{
		Minecraft:     "1.21.11",
		PickedAgainst: pack.PickedAgainst{FabricLoader: "0.18.4", Mods: map[string]string{"DistantHorizons": "dhOld001", "P7dR8mSH": "apiOld01"}},
		JavaArgs:      []string{"-XX:+UseZGC"},
		Items: []pack.Item{
			{Kind: pack.Mod, Project: "DistantHorizons", Version: pack.ServerVersion},
			{Kind: pack.Mod, Project: "P7dR8mSH", Version: pack.ServerVersion},
			{Kind: pack.Mod, Project: "lithium", Version: "liSet001", SHA512: hash, FileName: "lithium.jar"},
		},
		StartingSettings: []pack.Setting{{Path: "mod.toml", Text: "on = false"}},
	}
	server := pack.Running{Minecraft: "1.21.11", FabricLoader: "0.19.0", Mods: []string{"svOnly01", "liNew001", "apiNew01", "dhNew001"}}
	modrinth := &packtest.Modrinth{}
	modrinth.AddMod("uCdwusMi", "distanthorizons", "dhOld001", "dhNew001")
	modrinth.AddMod("P7dR8mSH", "fabric-api", "apiOld01", "apiNew01")
	modrinth.AddMod("gvQqBUqZ", "lithium", "liSet001", "liNew001")
	modrinth.AddMod("made0000", "server-only", "svOnly01")
	return set, server, modrinth
}

// matched is what the followed set's game is to have with those two versions of
// its shared mods.
func matched(set pack.Set, loader, horizons, api string) pack.Want {
	return pack.Want{
		Minecraft:    "1.21.11",
		FabricLoader: loader,
		JavaArgs:     []string{"-XX:+UseZGC"},
		Items: []pack.Item{
			{Kind: pack.Mod, Project: "DistantHorizons", Version: horizons},
			{Kind: pack.Mod, Project: "P7dR8mSH", Version: api},
			set.Items[2],
		},
		StartingSettings: set.StartingSettings,
	}
}

// counted counts the questions about which mods versions are of.
type counted struct {
	*packtest.Modrinth
	questions int
}

func (c *counted) Mods(ctx context.Context, versions []string) ([]pack.ModVersion, error) {
	c.questions++
	return c.Modrinth.Mods(ctx, versions)
}

// Proves "A mod that only the server has".
func TestOnlyTheSetsSharedModsTakeTheServersVersions(t *testing.T) {
	set, server, fake := followed()
	modrinth := &counted{Modrinth: fake}
	got, err := set.Follow(t.Context(), server, nil, modrinth)
	if err != nil {
		t.Fatal(err)
	}
	if want := matched(set, "0.19.0", "dhNew001", "apiNew01"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if modrinth.questions != 1 {
		t.Errorf("asked %d times, want once", modrinth.questions)
	}
	if before, _, _ := followed(); !reflect.DeepEqual(set, before) {
		t.Errorf("the set is now %+v", set)
	}
}

func TestModrinthIsAskedOnlyAboutAModWhoseInstalledVersionIsGone(t *testing.T) {
	for name, c := range map[string]struct {
		installed map[string]string
		questions int
	}{
		"both still there": {map[string]string{"DistantHorizons": "dhNew001", "P7dR8mSH": "apiNew01"}, 0},
		"one is gone":      {map[string]string{"DistantHorizons": "dhNew001", "P7dR8mSH": "apiOld01"}, 1},
		"one is new":       {map[string]string{"DistantHorizons": "dhNew001"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			set, server, fake := followed()
			modrinth := &counted{Modrinth: fake}
			got, err := set.Follow(t.Context(), server, c.installed, modrinth)
			if want := matched(set, "0.19.0", "dhNew001", "apiNew01"); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, %v, want %+v", got, err, want)
			}
			if modrinth.questions != c.questions {
				t.Errorf("asked %d times, want %d", modrinth.questions, c.questions)
			}
		})
	}
}

func TestASetWithNothingSharedAsksModrinthNothing(t *testing.T) {
	set, server, modrinth := followed()
	set.Items = set.Items[2:]
	modrinth.Down = errors.New("made-up outage")
	got, err := set.Follow(t.Context(), server, nil, modrinth)
	if err != nil || got.FabricLoader != "0.19.0" || !slices.Equal(got.Items, set.Items) {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestASharedModThatTheServerLacksIsNamed(t *testing.T) {
	set, server, modrinth := followed()
	server.Mods = []string{"dhNew001", "liNew001"}
	_, err := set.Follow(t.Context(), server, map[string]string{"P7dR8mSH": "apiOld01"}, modrinth)
	const want = "the set takes the server's version of P7dR8mSH, and the server gives no version of it, so nothing in the game was changed: ask whoever made the set for a file that gives it a version"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}

func TestAQuestionThatFailsSaysThatNothingChanged(t *testing.T) {
	set, server, modrinth := followed()
	modrinth.Down = errors.New("made-up outage")
	_, err := set.Follow(t.Context(), server, nil, modrinth)
	if !errors.Is(err, modrinth.Down) || !strings.Contains(err.Error(), "nothing in the game was changed") {
		t.Errorf("got %v", err)
	}
}

func TestWithNoServerToMatchASetHasWhatItWasPickedAgainst(t *testing.T) {
	set, _, _ := followed()
	if got, want := set.WantAsPicked(), matched(set, "0.18.4", "dhOld001", "apiOld01"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if before, _, _ := followed(); !reflect.DeepEqual(set, before) {
		t.Errorf("the set is now %+v", set)
	}
}
