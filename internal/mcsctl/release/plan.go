package release

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/wire"
)

// Catalog says what the newest stable versions are.
type Catalog interface {
	// Game returns a Minecraft release, and the Java version it needs.
	Game(ctx context.Context, version string) (game wire.GameVersion, java int, err error)
	// Image returns the newest itzg image built for that Java version.
	Image(ctx context.Context, java int) (Image, error)
	// Fabric returns the newest stable Fabric loader for that Minecraft version,
	// and the newest stable launcher.
	Fabric(ctx context.Context, minecraft string) (loader, launcher string, err error)
	// Mod returns the newest stable version of a mod for that Minecraft version and
	// Fabric. project is the mod's name in Modrinth's address, or its ID. When there
	// is no such version the error is ErrNoVersion, and the Mod has all but its
	// Version, Number and Needs.
	Mod(ctx context.Context, project, minecraft string) (Mod, error)
}

// ErrNoVersion is in a Catalog's error when a mod has no stable version for that
// Minecraft version.
var ErrNoVersion = errors.New("no stable version")

// Mod is a mod's newest version, as a Catalog knows it.
type Mod struct {
	ModPin
	ID    string   // the mod's ID on Modrinth
	Needs []string // the IDs of the mods it can't run without
}

// Plan returns a new release of that Minecraft version, with the newest stable
// version of everything: the mods of the current release, and each mod those need.
// Its error names every mod that has no such version, or whose licence isn't one
// of allowed. now is when the release is made, in the time zone its ID shows.
func Plan(ctx context.Context, from Catalog, current Release, minecraft string, allowed []string, now time.Time) (Release, error) {
	game, java, err := from.Game(ctx, minecraft)
	if err != nil {
		return Release{}, err
	}
	next := Release{ID: newID(minecraft, now), Minecraft: game}
	if next.Image, err = from.Image(ctx, java); err != nil {
		return Release{}, err
	}
	if next.FabricLoader, next.FabricLauncher, err = from.Fabric(ctx, minecraft); err != nil {
		return Release{}, err
	}
	if next.Mods, err = planMods(ctx, from, current.Mods, minecraft, allowed); err != nil {
		return Release{}, err
	}
	return next, nil
}

// plainName is a mod's name that can stand in the game's compose file, where mods
// have commas between them. Modrinth takes others too, such as better+lib.
var plainName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// planMods pins the mods of current, then each mod those need, and each that those
// need in turn. Every mod in current is kept, also one that nothing needs any more,
// since nothing says which of them the owner chose.
func planMods(ctx context.Context, from Catalog, current []ModPin, minecraft string, allowed []string) ([]ModPin, error) {
	type wanted struct{ project, neededBy string }
	var queue []wanted
	for _, mod := range current {
		queue = append(queue, wanted{mod.Project, ""})
	}
	var pins []ModPin
	var problems []string
	seen := map[string]bool{} // by the mod's ID, since a mod goes by its name too
	for i := 0; i < len(queue); i++ {
		want := queue[i]
		if seen[want.project] {
			continue
		}
		mod, err := from.Mod(ctx, want.project, minecraft)
		if err != nil && !errors.Is(err, ErrNoVersion) {
			return nil, err
		}
		if seen[mod.ID] {
			continue
		}
		seen[mod.ID] = true
		name := mod.Project
		if want.neededBy != "" {
			name += ", which " + want.neededBy + " needs,"
		}
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s has no stable version for Minecraft %s and Fabric: wait for one, or take the mod out", name, minecraft))
		}
		if !slices.Contains(allowed, mod.Licence) {
			problems = append(problems, fmt.Sprintf("%s has the licence %s, which isn't in the allowed-licences setting: take the mod out, or allow it with `mcsctl config set allowed-licences <licences>`, giving the whole list", name, mod.Licence))
		}
		pin := mod.ModPin
		switch {
		case want.neededBy == "":
			pin.Project = want.project // as the owner wrote it
		case !plainName.MatchString(pin.Project):
			pin.Project = mod.ID
		}
		pins = append(pins, pin)
		for _, id := range mod.Needs {
			queue = append(queue, wanted{id, mod.Project})
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("Minecraft %s can't be released with these mods, so nothing was changed:\n  - %s", minecraft, strings.Join(problems, "\n  - "))
	}
	return pins, nil
}
