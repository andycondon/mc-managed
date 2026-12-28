package release_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/release/releasetest"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestTheFakeCatalogKeepsTheContract(t *testing.T) {
	releasetest.TestCatalog(t, releasetest.Known())
}

var (
	allowed = []string{"MIT", "Apache-2.0", "LGPL-3.0-only"}
	now     = time.Date(2026, 12, 23, 9, 5, 0, 0, time.UTC)
	current = release.Release{
		ID:             "1.21.11-20261201-1200",
		Minecraft:      wire.GameVersion{Name: "1.21.11", DataVersion: 4671},
		Image:          release.Image{Tag: "itzg/minecraft-server:2026.12.0-java21", Digest: "sha256:1111"},
		FabricLoader:   "0.18.4",
		FabricLauncher: "1.1.0",
		Mods:           []release.ModPin{{Project: "distanthorizons", Version: "dhOld001"}, {Project: "stairs", Version: "stOld001"}},
	}
)

func TestAReleasePinsTheNewestOfEverything(t *testing.T) {
	next, err := release.Plan(t.Context(), releasetest.Known(), current, "26.4.1", allowed, now)
	if err != nil {
		t.Fatal(err)
	}
	want := []release.Change{
		{What: "image", From: "itzg/minecraft-server:2026.12.0-java21@sha256:1111", To: releasetest.Known().Newest.String()},
		{What: "Minecraft", From: "1.21.11", To: "26.4.1"},
		{What: "data version", From: "4671", To: "5012"},
		{What: "Fabric loader", From: "0.18.4", To: "0.20.1"},
		{What: "Fabric launcher", From: "1.1.0", To: "2.0.1"},
		{What: "distanthorizons", From: "dhOld001", To: "3.4.1-26.4.1 (dhNew001)"},
		{What: "stairs", From: "stOld001", To: "1.2.0 (stNew001)"},
		{What: "fabric-api", From: "", To: "0.150.0+26.4.1 (apiNew01)"}, // stairs needs it
		{What: "release", From: "1.21.11-20261201-1200", To: "26.4.1-20261223-0905"},
	}
	if got := next.Changes(current); !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestAReleaseOfTheSameMinecraftChangesOnlyWhatIsNewer(t *testing.T) {
	sites := releasetest.Known()
	running, err := release.Plan(t.Context(), sites, current, "26.4.1", allowed, now)
	if err != nil {
		t.Fatal(err)
	}
	sites.Mods[2].Version, sites.Mods[2].Number = "stNew002", "1.3.0"
	next, err := release.Plan(t.Context(), sites, running, "26.4.1", allowed, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	want := []release.Change{
		{What: "stairs", From: "1.2.0 (stNew001)", To: "1.3.0 (stNew002)"},
		{What: "release", From: "26.4.1-20261223-0905", To: "26.4.1-20261223-1005"},
	}
	if got := next.Changes(running); !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestAModCountsOnceByItsNameOrItsID(t *testing.T) {
	twice := release.Release{Mods: []release.ModPin{{Project: "P7dR8mSH", Version: "apiOld01"}, {Project: "fabric-api", Version: "apiOld01"}, {Project: "stairs"}}}
	next, err := release.Plan(t.Context(), releasetest.Known(), twice, "26.4.1", allowed, now)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, mod := range next.Mods {
		got = append(got, mod.Project+":"+mod.Version)
	}
	if want := []string{"P7dR8mSH:apiNew01", "stairs:stNew001"}; !slices.Equal(got, want) {
		t.Errorf("pinned %q, want %q", got, want)
	}
	if changes := next.Changes(twice); !slices.Contains(changes, release.Change{What: "fabric-api", From: "apiOld01"}) {
		t.Errorf("the changes are %+v, want the second fabric-api gone", changes)
	}
}

func TestAModWhoseNameCannotBeWrittenIsPinnedByItsID(t *testing.T) {
	for _, name := range []string{"better+lib", "one,two", "wow!"} {
		sites := releasetest.Known()
		sites.Mods[0].Project = name
		next, err := release.Plan(t.Context(), sites, current, "26.4.1", allowed, now)
		if err != nil {
			t.Fatal(err)
		}
		if got := next.Mods[len(next.Mods)-1]; got.Project != "P7dR8mSH" || got.Version != "apiNew01" {
			t.Errorf("%s, which stairs needs, is pinned as %+v, want its ID", name, got)
		}
	}
}

func TestTheFirstReleaseHadNoPins(t *testing.T) {
	first := release.Release{ID: "new", Minecraft: wire.GameVersion{Name: "26.4.1", DataVersion: 5012}}
	want := []release.Change{{What: "Minecraft", To: "26.4.1"}, {What: "data version", To: "5012"}, {What: "release", To: "new"}}
	if got := first.Changes(release.Release{}); !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestAModThatCannotBeReleased(t *testing.T) {
	for name, tt := range map[string]struct {
		mods   []string
		change func(*releasetest.Catalog)
		allow  []string
		want   []string
	}{
		"two have no stable version": {
			[]string{"distanthorizons", "stairs", "fabric-api"},
			func(c *releasetest.Catalog) { c.Mods[0].Version, c.Mods[1].Version = "", "" },
			allowed,
			[]string{"distanthorizons has no stable version for Minecraft 26.4.1 and Fabric: wait for one, or take the mod out", "fabric-api has no stable version for Minecraft 26.4.1 and Fabric: wait for one, or take the mod out"},
		},
		"a licence isn't allowed": {
			[]string{"distanthorizons", "fabric-api"}, func(*releasetest.Catalog) {}, []string{"Apache-2.0"},
			[]string{"distanthorizons has the licence LGPL-3.0-only, which isn't in the allowed-licences setting: take the mod out, or allow it with `mcsctl config set allowed-licences <licences>`, giving the whole list"},
		},
		"nor that of one another needs": {
			[]string{"stairs"}, func(*releasetest.Catalog) {}, []string{"MIT"},
			[]string{"fabric-api, which stairs needs, has the licence Apache-2.0, which isn't in the allowed-licences setting: take the mod out, or allow it with `mcsctl config set allowed-licences <licences>`, giving the whole list"},
		},
		"both at once": {
			[]string{"chunky"}, func(*releasetest.Catalog) {}, allowed,
			[]string{"chunky has no stable version for Minecraft 26.4.1 and Fabric: wait for one, or take the mod out", "chunky has the licence GPL-3.0-only, which isn't in the allowed-licences setting: take the mod out, or allow it with `mcsctl config set allowed-licences <licences>`, giving the whole list"},
		},
	} {
		sites := releasetest.Known()
		tt.change(sites)
		var from release.Release
		for _, mod := range tt.mods {
			from.Mods = append(from.Mods, release.ModPin{Project: mod})
		}
		_, err := release.Plan(t.Context(), sites, from, "26.4.1", tt.allow, now)
		want := "Minecraft 26.4.1 can't be released with these mods, so nothing was changed:\n  - " + strings.Join(tt.want, "\n  - ")
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v\nwant %s", name, err, want)
		}
	}
}

func TestAReleaseOfAnUnknownMinecraftIsAnError(t *testing.T) {
	if _, err := release.Plan(t.Context(), releasetest.Known(), current, "1.99", allowed, now); err == nil {
		t.Error("got no error")
	}
}

func TestTheNewestProtectedBackup(t *testing.T) {
	at := func(day int) time.Time { return time.Date(2026, 12, day, 3, 0, 0, 0, time.UTC) }
	backups := []wire.Snapshot{{ID: "a", Time: at(1), Protected: true}, {ID: "b", Time: at(9), Protected: true}, {ID: "c", Time: at(5), Protected: true}, {ID: "d", Time: at(20)}}
	if got, ok := release.NewestProtected(backups); !ok || got.ID != "b" {
		t.Errorf("got %+v, %v, want b", got, ok)
	}
	if got, ok := release.NewestProtected(backups[3:]); ok {
		t.Errorf("got %+v, want none", got)
	}
}
