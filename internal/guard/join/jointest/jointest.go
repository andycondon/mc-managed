// Package jointest stands in for the game's part in the join message: it loads the
// datapack, keeps the command storage and shows the message.
package jointest

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/join"
)

// Game is a fake of the game, on one world.
type Game struct {
	world   string
	storage map[string]string // the command storage mcs:join
}

// Start returns the game on the world in the folder world, with nothing in its storage
// and the pack loaded.
func Start(t *testing.T, world string) *Game {
	t.Helper()
	g := &Game{world: world, storage: map[string]string{}}
	g.load(t)
	return g
}

// Restart starts the game again, which keeps its storage.
func (g *Game) Restart(t *testing.T) {
	t.Helper()
	g.load(t)
}

// Ask runs a command on the game's console and returns its reply.
func (g *Game) Ask(ctx context.Context, command string) (string, error) {
	const unknown = "Unknown or incomplete command, see below for error"
	if text, found := strings.CutPrefix(command, "data merge storage mcs:join "); found {
		var values map[string]string
		if json.Unmarshal([]byte(text), &values) != nil {
			return unknown, nil
		}
		before := maps.Clone(g.storage)
		maps.Copy(g.storage, values)
		if maps.Equal(before, g.storage) {
			return "Nothing changed. The specified properties already have these values", nil
		}
		return "Modified storage mcs:join", nil
	}
	if key, found := strings.CutPrefix(command, "data get storage mcs:join "); found {
		value, has := g.storage[key]
		if !has {
			return "Found no elements matching " + key, nil
		}
		return `Storage mcs:join has the following contents: "` + value + `"`, nil
	}
	return unknown, nil
}

// Joined returns what a player who joins now is shown, or "" when there is no pack.
func (g *Game) Joined(t *testing.T) string {
	t.Helper()
	if _, has := g.read(t, "pack.mcmeta"); !has {
		return ""
	}
	data, has := g.read(t, "data/mcs/function/join.mcfunction")
	if !has {
		t.Fatal("the pack has no join function")
	}
	text, found := strings.CutPrefix(string(data), "tellraw @a ")
	if !found {
		t.Fatalf("the join function doesn't tell everyone: %q", data)
	}
	var parts []struct {
		Text, NBT, Storage string
		Interpret          bool
	}
	if err := json.Unmarshal([]byte(text), &parts); err != nil {
		t.Fatalf("the join function's message: %v", err)
	}
	var shown strings.Builder
	for _, part := range parts {
		shown.WriteString(part.Text)
		if part.Storage == "mcs:join" {
			value := g.storage[part.NBT]
			if !part.Interpret { // as Minecraft 26.4.1 shows it
				value = strconv.Quote(value)
			}
			shown.WriteString(value)
		}
	}
	return shown.String()
}

// load runs the pack's load functions, as the game does at each start. The game
// ignores a folder with no pack.mcmeta.
func (g *Game) load(t *testing.T) {
	t.Helper()
	meta, has := g.read(t, "pack.mcmeta")
	if !has {
		return
	}
	if !json.Valid(meta) {
		t.Fatalf("pack.mcmeta isn't JSON: %q", meta)
	}
	data, has := g.read(t, "data/minecraft/tags/function/load.json")
	if !has {
		t.Fatal("the pack has no load.json")
	}
	var tag struct{ Values []struct{ ID string } }
	if err := json.Unmarshal(data, &tag); err != nil {
		t.Fatalf("load.json: %v", err)
	}
	for _, value := range tag.Values {
		name, found := strings.CutPrefix(value.ID, "mcs:")
		if !found {
			t.Fatalf("load.json names %q, which isn't one of the pack's", value.ID)
		}
		function, has := g.read(t, "data/mcs/function/"+name+".mcfunction")
		if !has {
			continue
		}
		for line := range strings.Lines(string(function)) {
			if _, err := g.Ask(t.Context(), strings.TrimSuffix(line, "\n")); err != nil {
				t.Fatalf("loading %s: %v", value.ID, err)
			}
		}
	}
}

// read returns one of the pack's files, and whether it is there.
func (g *Game) read(t *testing.T, name string) ([]byte, bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(join.In(g.world).Folder(), name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return data, true
}
