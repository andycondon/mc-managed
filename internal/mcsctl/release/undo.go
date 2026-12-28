package release

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/andycondon/mc-managed/internal/wire"
)

// Undo is what an undo goes back to.
type Undo struct {
	To      Release
	Backup  wire.Snapshot // the newest protected one of To: the world that comes back
	Without []string      // the IDs of the releases in between that have no protected backup, the newest first
}

// ErrNoBackup is in PlanUndo's error when there is no protected backup to go back to, of
// the release named or of any other.
var ErrNoBackup = errors.New("there is no protected backup from an earlier release, so there is nothing to go back to")

// PlanUndo returns what an undo of the current release goes back to: the release
// named, or when named is "", the one with the newest protected backup. history is
// every release that was committed, the oldest first, and current and named are IDs.
//
// Unless it is named, a release that an earlier undo went back past doesn't count,
// so that one undo after another never goes forward again.
func PlanUndo(history []Release, current string, backups []wire.Snapshot, named string) (Undo, error) {
	if named != "" && named == current {
		return Undo{}, fmt.Errorf("%s is the current release already, so there is nothing to undo", current)
	}
	line := lineage(history, current)
	backup, ok := NewestProtected(slices.DeleteFunc(slices.Clone(backups), func(b wire.Snapshot) bool {
		if named != "" {
			return b.Release != named
		}
		return b.Release == "" || b.Release == current || !slices.Contains(line, b.Release) && slices.ContainsFunc(history, is(b.Release))
	}))
	switch {
	case !ok && named != "":
		err := fmt.Errorf("the release %s has no protected backup, so an undo can't go back to it", named)
		if others := protectedReleases(backups, current); len(others) > 0 {
			return Undo{}, fmt.Errorf("%w; these have one: %s", err, strings.Join(others, ", "))
		}
		return Undo{}, fmt.Errorf("%w: %w", err, ErrNoBackup)
	case !ok:
		return Undo{}, ErrNoBackup
	}
	to, err := Committed(history, backup.Release)
	if err != nil {
		return Undo{}, err
	}
	undo := Undo{To: to, Backup: backup}
	if at := slices.Index(line, to.ID); at >= 0 {
		for _, id := range slices.Backward(line[at+1 : len(line)-1]) {
			if !slices.ContainsFunc(backups, func(b wire.Snapshot) bool { return b.Protected && b.Release == id }) {
				undo.Without = append(undo.Without, id)
			}
		}
	}
	return undo, nil
}

// protectedReleases returns the IDs of the releases other than the current one that
// have a protected backup, the one with the newest first.
func protectedReleases(backups []wire.Snapshot, current string) []string {
	var ids []string
	for _, b := range slices.SortedFunc(slices.Values(backups), func(a, b wire.Snapshot) int { return b.Time.Compare(a.Time) }) {
		if b.Protected && b.Release != "" && b.Release != current && !slices.Contains(ids, b.Release) {
			ids = append(ids, b.Release)
		}
	}
	return ids
}

// Committed returns the release with that ID, with its pins as history last has
// them. It is an error when history has no such release, or not all its pins.
func Committed(history []Release, id string) (Release, error) {
	for _, r := range slices.Backward(history) {
		if r.ID == id && r.complete() {
			return r, nil
		}
	}
	return Release{}, fmt.Errorf("the pins of the release %s aren't in the infra repo's history, so mcsctl can't go back to it: `git pull` in the repo's clone may bring them", id)
}

// WithModsAsMade returns r with the mods that its release was made with, as
// Committed gives them, and whether they were edited since: whether r has other
// mods, or one at another version, whatever their order. Its other pins stay. It
// returns r as it is, and false, before the first release, which has no ID, and
// when Committed gives no release.
func (r Release) WithModsAsMade(history []Release) (made Release, edited bool) {
	if r.ID == "" {
		return r, false
	}
	was, err := Committed(history, r.ID)
	if err != nil || slices.Equal(sortedPins(was.Mods), sortedPins(r.Mods)) {
		return r, false
	}
	r.Mods = was.Mods
	return r, true
}

// sortedPins returns the project and version of each of mods, sorted.
func sortedPins(mods []ModPin) []string {
	var pins []string
	for _, m := range mods {
		pins = append(pins, m.Project+":"+m.Version)
	}
	slices.Sort(pins)
	return pins
}

// complete says whether r pins everything, as each release that mcsctl made does.
// An image without a digest isn't pinned, since its tag can be moved.
func (r Release) complete() bool {
	return r.Image.Tag != "" && r.Image.Digest != "" && r.Minecraft.Name != "" && r.Minecraft.DataVersion != 0 && r.FabricLoader != "" && r.FabricLauncher != "" &&
		!slices.ContainsFunc(r.Mods, func(m ModPin) bool { return m.Version == "" })
}

// lineage returns the IDs of the releases that led to the current one, which is
// last. An undo takes out each release that it went back past.
func lineage(history []Release, current string) []string {
	var line []string
	for _, r := range append(slices.Clone(history), Release{ID: current}) {
		if at := slices.Index(line, r.ID); at >= 0 {
			line = line[:at]
		}
		line = append(line, r.ID)
	}
	return line
}

func is(id string) func(Release) bool { return func(r Release) bool { return r.ID == id } }
