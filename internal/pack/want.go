package pack

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Want is what the game of a pack is to have. None of Items is Shared any more: a
// mod which was has its version, but no SHA512 or FileName, since only Modrinth
// knows them.
type Want struct {
	Minecraft, FabricLoader string
	JavaArgs                []string
	Items                   []Item
	StartingSettings        []Setting // only for a game that is being made
}

// Follow returns what a game playing with the set is to have, to match a server
// that gives its versions. installed is the version of each mod that the last
// launch installed, by the set's name for it, or nil: one that the server still
// has is kept without asking modrinth which mod it is of.
func (s Set) Follow(ctx context.Context, server Running, installed map[string]string, modrinth Modrinth) (Want, error) {
	items := slices.Clone(s.Items)
	var left []int // the shared items whose version installed doesn't tell
	for n, item := range items {
		if !item.Shared() {
			continue
		}
		if had := installed[item.Project]; slices.Contains(server.Mods, had) {
			items[n].Version = had
		} else {
			left = append(left, n)
		}
	}
	if len(left) > 0 {
		mods, err := modrinth.Mods(ctx, server.Mods)
		if err != nil {
			return Want{}, fmt.Errorf("Modrinth can't say which mods the server has, so nothing in the game was changed. Launch again once it answers: %w", err)
		}
		for _, n := range left {
			project := items[n].Project
			i := slices.IndexFunc(mods, func(m ModVersion) bool { return m.ID == project || strings.EqualFold(m.Name, project) })
			if i < 0 {
				return Want{}, fmt.Errorf("the set takes the server's version of %s, and the server gives no version of it, so nothing in the game was changed: ask whoever made the set for a file that gives it a version", project)
			}
			items[n].Version = mods[i].Version
		}
	}
	return Want{Minecraft: s.Minecraft, FabricLoader: server.FabricLoader, JavaArgs: s.JavaArgs, Items: items, StartingSettings: s.StartingSettings}, nil
}

// WantAsPicked returns what a game playing with the set is to have when there is
// no server to match: the versions that the set was picked against.
func (s Set) WantAsPicked() Want {
	items := slices.Clone(s.Items)
	for n, item := range items {
		if item.Shared() {
			items[n].Version = s.PickedAgainst.Mods[item.Project]
		}
	}
	return Want{Minecraft: s.Minecraft, FabricLoader: s.PickedAgainst.FabricLoader, JavaArgs: s.JavaArgs, Items: items, StartingSettings: s.StartingSettings}
}
