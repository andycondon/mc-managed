// Package releasetest has what tests need in place of the sites that know the
// newest versions: a fake release.Catalog, and the contract that the fake and the
// real one both keep.
package releasetest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Catalog is a fake release.Catalog, set to what the sites know. It has one
// Minecraft release.
type Catalog struct {
	Minecraft        wire.GameVersion
	Java             int
	Newest           release.Image
	Loader, Launcher string
	Mods             []release.Mod // one with no Version has no stable one
}

// Known is a Catalog whose sites know one Minecraft release and four mods. Of
// those, chunky has no stable version for it, and stairs needs fabric-api.
func Known() *Catalog {
	return &Catalog{
		Minecraft: wire.GameVersion{Name: "26.4.1", DataVersion: 5012},
		Java:      25,
		Newest:    release.Image{Tag: "itzg/minecraft-server:2026.12.1-java25", Digest: "sha256:2222222222222222222222222222222222222222222222222222222222222222"},
		Loader:    "0.20.1",
		Launcher:  "2.0.1",
		Mods: []release.Mod{
			{ModPin: release.ModPin{Project: "fabric-api", Version: "apiNew01", Number: "0.150.0+26.4.1", Licence: "Apache-2.0"}, ID: "P7dR8mSH"},
			{ModPin: release.ModPin{Project: "distanthorizons", Version: "dhNew001", Number: "3.4.1-26.4.1", Licence: "LGPL-3.0-only"}, ID: "uCdwusMi"},
			{ModPin: release.ModPin{Project: "stairs", Version: "stNew001", Number: "1.2.0", Licence: "MIT"}, ID: "StAiRs01", Needs: []string{"P7dR8mSH"}},
			{ModPin: release.ModPin{Project: "chunky", Licence: "GPL-3.0-only"}, ID: "fALzjamp"},
		},
	}
}

// Game is release.Catalog's.
func (c *Catalog) Game(_ context.Context, version string) (wire.GameVersion, int, error) {
	if version != c.Minecraft.Name {
		return wire.GameVersion{}, 0, fmt.Errorf("there is no Minecraft release %s", version)
	}
	return c.Minecraft, c.Java, nil
}

// Image is release.Catalog's.
func (c *Catalog) Image(_ context.Context, java int) (release.Image, error) {
	if java != c.Java {
		return release.Image{}, fmt.Errorf("there is no image for Java %d", java)
	}
	return c.Newest, nil
}

// Fabric is release.Catalog's.
func (c *Catalog) Fabric(_ context.Context, minecraft string) (string, string, error) {
	if minecraft != c.Minecraft.Name {
		return "", "", fmt.Errorf("there is no Fabric for Minecraft %s", minecraft)
	}
	return c.Loader, c.Launcher, nil
}

// Mod is release.Catalog's.
func (c *Catalog) Mod(_ context.Context, project, _ string) (release.Mod, error) {
	for _, mod := range c.Mods {
		if project != mod.Project && project != mod.ID {
			continue
		}
		if mod.Version == "" {
			return mod, release.ErrNoVersion
		}
		return mod, nil
	}
	return release.Mod{}, fmt.Errorf("there is no mod %s", project)
}

// TestCatalog checks that a release.Catalog keeps its contract. is knows what
// Known does.
func TestCatalog(t *testing.T, is release.Catalog) {
	known := Known()
	t.Run("a Minecraft release", func(t *testing.T) {
		game, java, err := is.Game(t.Context(), known.Minecraft.Name)
		if err != nil || game != known.Minecraft || java != known.Java {
			t.Errorf("got %+v, Java %d, %v, want %+v, Java %d", game, java, err, known.Minecraft, known.Java)
		}
		if _, _, err := is.Game(t.Context(), "1.99"); err == nil {
			t.Error("got no error for a Minecraft that was never released")
		}
	})
	t.Run("the image", func(t *testing.T) {
		if got, err := is.Image(t.Context(), known.Java); err != nil || got != known.Newest {
			t.Errorf("got %s, %v, want %s", got, err, known.Newest)
		}
		if _, err := is.Image(t.Context(), 99); err == nil {
			t.Error("got no error for a Java that no image has")
		}
	})
	t.Run("Fabric", func(t *testing.T) {
		loader, launcher, err := is.Fabric(t.Context(), known.Minecraft.Name)
		if err != nil || loader != known.Loader || launcher != known.Launcher {
			t.Errorf("got %s and %s, %v, want %s and %s", loader, launcher, err, known.Loader, known.Launcher)
		}
	})
	t.Run("a mod", func(t *testing.T) {
		for _, want := range known.Mods {
			for _, project := range []string{want.Project, want.ID} {
				got, err := is.Mod(t.Context(), project, known.Minecraft.Name)
				if got.ModPin != want.ModPin || got.ID != want.ID || !slices.Equal(got.Needs, want.Needs) {
					t.Errorf("%s: got %+v, want %+v", project, got, want)
				}
				if none := want.Version == ""; none != errors.Is(err, release.ErrNoVersion) || !none && err != nil {
					t.Errorf("%s: got the error %v", project, err)
				}
			}
		}
		if _, err := is.Mod(t.Context(), "nothing", known.Minecraft.Name); err == nil || errors.Is(err, release.ErrNoVersion) {
			t.Errorf("got %v for a mod that doesn't exist, want another error", err)
		}
	})
}
