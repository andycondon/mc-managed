package release_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/wire"
)

// committed is a history of releases with those IDs, the oldest first. The pins of
// each are its own.
func committed(ids ...string) []release.Release {
	var history []release.Release
	for _, id := range ids {
		r := current
		r.ID, r.FabricLoader = id, "loader of "+id
		history = append(history, r)
	}
	return history
}

// protected are protected backups of those releases, the oldest first, a day apart.
func protected(ids ...string) []wire.Snapshot {
	var backups []wire.Snapshot
	for i, id := range ids {
		backups = append(backups, wire.Snapshot{ID: "of " + id, Time: now.AddDate(0, 0, i), Release: id, Protected: true})
	}
	return backups
}

func TestWhatAnUndoGoesBackTo(t *testing.T) {
	for name, tt := range map[string]struct {
		history []release.Release // the current one last
		backups []wire.Snapshot
		named   string
		want    string
		without []string
	}{
		"one release":                    {committed("a", "b", "c"), protected("a", "b"), "", "b", nil},
		"further, to the one named":      {committed("a", "b", "c"), protected("a", "b"), "a", "a", nil},
		"past one without a backup":      {committed("a", "b", "c"), protected("a"), "", "a", []string{"b"}},
		"past two, to the one named":     {committed("a", "b", "c", "d"), protected("a"), "a", "a", []string{"c", "b"}},
		"past one with a backup":         {committed("a", "b", "c", "d"), protected("a", "c"), "a", "a", []string{"b"}},
		"not to the current one":         {committed("a", "b"), protected("a", "b"), "", "a", nil}, // as after a release that didn't go through
		"a second undo":                  {committed("a", "b", "c", "b"), protected("a", "b"), "", "a", nil},
		"a release after an undo":        {committed("a", "b", "c", "b", "d"), protected("a", "b"), "", "b", nil},
		"not to one that was undone":     {committed("a", "b", "c", "d", "b"), protected("a", "b", "c"), "", "a", nil},
		"to one that was undone, named":  {committed("a", "b", "c", "a"), protected("a", "b"), "b", "b", nil},
		"the newest backup of a release": {committed("a", "b", "c"), protected("a", "b", "b"), "", "b", nil},
	} {
		// One that isn't protected, or whose release isn't known, never counts.
		later := now.AddDate(1, 0, 0)
		backups := append(tt.backups,
			wire.Snapshot{ID: "nightly of a", Time: later, Release: "a"}, wire.Snapshot{ID: "nightly of b", Time: later, Release: "b"},
			wire.Snapshot{ID: "unknown", Time: later, Protected: true})
		undo, err := release.PlanUndo(tt.history, tt.history[len(tt.history)-1].ID, backups, tt.named)
		if err != nil || undo.To.ID != tt.want || undo.To.FabricLoader != "loader of "+tt.want || !slices.Equal(undo.Without, tt.without) {
			t.Errorf("%s: got %+v, %v, want %s, without backups of %q", name, undo, err, tt.want, tt.without)
		}
		if newest, _ := release.NewestProtected(slices.DeleteFunc(slices.Clone(tt.backups), func(b wire.Snapshot) bool { return b.Release != tt.want })); undo.Backup != newest {
			t.Errorf("%s: got the backup %+v, want %+v", name, undo.Backup, newest)
		}
	}
}

func TestNothingToGoBackTo(t *testing.T) {
	for name, tt := range map[string]struct {
		history []release.Release // the current one last
		backups []wire.Snapshot
		named   string
		want    string
		none    bool // whether it is an ErrNoBackup
	}{
		"no protected backup":         {committed("a", "b"), nil, "", "there is no protected backup from an earlier release", true},
		"before the first release":    {[]release.Release{{}}, nil, "", "there is no protected backup from an earlier release", true},
		"only of the current one":     {committed("a", "b"), protected("b"), "", "there is no protected backup from an earlier release", true},
		"only of one that was undone": {committed("a", "b", "c", "a"), protected("a", "b"), "", "there is no protected backup from an earlier release", true},
		"none of the one named":       {committed("a", "b", "c", "d"), protected("a", "c", "a", "d"), "b", "the release b has no protected backup, so an undo can't go back to it; these have one: a, c", false},
		"none of any but the current": {committed("a", "b"), protected("b"), "a", "the release a has no protected backup, so an undo can't go back to it", true},
		"the current one is named":    {committed("a", "b"), protected("a", "b"), "b", "b is the current release already, so there is nothing to undo", false},
		"no pins":                     {committed("b"), protected("a"), "", "the pins of the release a aren't in the infra repo's history", false},
		"no pins of the one named":    {committed("b"), protected("a"), "a", "the pins of the release a aren't in the infra repo's history", false},
		"the newest of them has none": {committed("a", "c"), protected("a", "b"), "", "the pins of the release b aren't in the infra repo's history", false},
	} {
		backups := append(tt.backups, wire.Snapshot{ID: "nightly of b", Time: now, Release: "b"}) // isn't protected
		undo, err := release.PlanUndo(tt.history, tt.history[len(tt.history)-1].ID, backups, tt.named)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %+v, %v, want %q", name, undo, err, tt.want)
		}
		if got := errors.Is(err, release.ErrNoBackup); got != tt.none {
			t.Errorf("%s: %q: ErrNoBackup is in it: %v, want %v", name, err, got, tt.none)
		}
	}
}

func TestAReleaseWithoutAllItsPinsIsNotGoneBackTo(t *testing.T) {
	for name, blank := range map[string]func(*release.Release){
		"the image":        func(r *release.Release) { r.Image.Tag = "" },
		"its digest":       func(r *release.Release) { r.Image.Digest = "" },
		"Minecraft":        func(r *release.Release) { r.Minecraft.Name = "" },
		"the data version": func(r *release.Release) { r.Minecraft.DataVersion = 0 },
		"Fabric":           func(r *release.Release) { r.FabricLoader = "" },
		"its launcher":     func(r *release.Release) { r.FabricLauncher = "" },
		"a mod":            func(r *release.Release) { r.Mods = []release.ModPin{{Project: "stairs"}} },
	} {
		history := committed("a", "b")
		blank(&history[0])
		undo, err := release.PlanUndo(history, "b", protected("a"), "")
		if want := "the pins of the release a aren't in the infra repo's history"; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("without %s: got %+v, %v, want %q", name, undo, err, want)
		}
	}
}

func TestAReleaseHasThePinsLastCommitted(t *testing.T) {
	history := committed("a", "b", "a", "a")
	history[2].FabricLoader = "newer"
	history[3].Mods = []release.ModPin{{Project: "added by hand"}}
	if got, err := release.Committed(history, "a"); err != nil || got.FabricLoader != "newer" {
		t.Errorf("got %+v, %v, want the last that pins everything", got, err)
	}
}

func TestAReleasesModsAsItWasMade(t *testing.T) {
	distant, stairs := release.ModPin{Project: "distanthorizons", Version: "dhOld001"}, release.ModPin{Project: "stairs", Version: "stOld001"}
	added := release.ModPin{Project: "fabric-api"}
	made := current // its mods are distant and stairs
	earlier, unpinned := made, made
	earlier.Mods = []release.ModPin{distant}
	unpinned.Mods = []release.ModPin{distant, stairs, added}
	usual := []release.Release{earlier, made, unpinned}
	for name, tt := range map[string]struct {
		mods    []release.ModPin // as they are now
		history []release.Release
		edited  bool
	}{
		"a mod was added":                          {[]release.ModPin{distant, stairs, added}, usual, true},
		"a mod was removed":                        {[]release.ModPin{distant}, usual, true},
		"a mod is at another version":              {[]release.ModPin{distant, {Project: "stairs", Version: "stNew001"}}, usual, true},
		"a mod is listed twice":                    {[]release.ModPin{distant, stairs, stairs}, usual, true},
		"they are as they were":                    {[]release.ModPin{distant, stairs}, usual, false},
		"only their order differs":                 {[]release.ModPin{stairs, distant}, usual, false},
		"history has no such release":              {[]release.ModPin{distant}, nil, false},
		"its only entry has a mod with no version": {[]release.ModPin{distant}, []release.Release{unpinned}, false},
	} {
		t.Run(name, func(t *testing.T) {
			now := made
			now.Mods, now.FabricLoader = tt.mods, "0.18.9" // the loader was changed by hand
			want := now
			if tt.edited {
				want.Mods = made.Mods
			}
			got, edited := now.WithModsAsMade(tt.history)
			if edited != tt.edited || !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, %t, want %+v, %t", got, edited, want, tt.edited)
			}
		})
	}
}

func TestBeforeTheFirstReleaseNoModsWereEdited(t *testing.T) {
	entry := current
	entry.ID = ""
	now := entry
	now.Mods = nil
	if got, edited := now.WithModsAsMade([]release.Release{entry}); edited || !reflect.DeepEqual(got, now) {
		t.Errorf("got %+v, %t, want it unchanged", got, edited)
	}
}
