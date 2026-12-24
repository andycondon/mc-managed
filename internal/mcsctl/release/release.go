// Package release works out what a release of the game pins, and what it changes.
// Where the newest versions come from is behind Catalog.
package release

import (
	"strconv"
	"time"

	"github.com/andycondon/mc-managed/internal/wire"
)

// Release is everything that decides which game runs.
type Release struct {
	ID             string // its Minecraft version and when it was made
	Minecraft      wire.GameVersion
	Image          Image
	FabricLoader   string
	FabricLauncher string
	Mods           []ModPin
}

// Image is a build of the itzg image. The digest is what decides which one runs,
// since a tag can be moved.
type Image struct {
	Tag    string // with the image's name, such as itzg/minecraft-server:2026.12.1-java25
	Digest string // empty when only the tag is pinned
}

func (i Image) String() string {
	if i.Digest == "" {
		return i.Tag
	}
	return i.Tag + "@" + i.Digest
}

// ModPin is one mod at one version.
type ModPin struct {
	Project string // what Modrinth calls the mod in its address, or the mod's ID there
	Version string // the version's ID on Modrinth, or "" when the mod isn't pinned yet
	Number  string // what people call that version, when it is known
	Licence string // as Modrinth names it, when it is known
}

func (m ModPin) String() string {
	if m.Number == "" {
		return m.Version
	}
	return m.Number + " (" + m.Version + ")"
}

// newID returns the ID of a release made now.
func newID(minecraft string, now time.Time) string {
	return minecraft + "-" + now.Format("20060102-1504")
}

// Change is one pin that differs between two releases.
type Change struct {
	What     string
	From, To string // empty when there was or is none
}

// Changes lists the pins of r that differ from those of old: the image,
// Minecraft, Fabric, the mods in r's order, and the release's ID.
func (r Release) Changes(old Release) []Change {
	var changes []Change
	add := func(what, from, to string) {
		if from != to {
			changes = append(changes, Change{what, from, to})
		}
	}
	add("image", old.Image.String(), r.Image.String())
	add("Minecraft", old.Minecraft.Name, r.Minecraft.Name)
	add("data version", dataVersion(old), dataVersion(r))
	add("Fabric loader", old.FabricLoader, r.FabricLoader)
	add("Fabric launcher", old.FabricLauncher, r.FabricLauncher)
	had := map[string]ModPin{}
	for _, mod := range old.Mods {
		had[mod.Project] = mod
	}
	for _, mod := range r.Mods {
		if before := had[mod.Project]; before.Version != mod.Version {
			add(mod.Project, before.String(), mod.String())
		}
		delete(had, mod.Project)
	}
	for _, mod := range old.Mods { // as when a mod was listed twice
		if _, gone := had[mod.Project]; gone {
			changes = append(changes, Change{mod.Project, mod.String(), ""})
		}
	}
	add("release", old.ID, r.ID)
	return changes
}

// dataVersion returns the data version that r pins, or "" when it pins none yet.
func dataVersion(r Release) string {
	if r.Minecraft.DataVersion == 0 {
		return ""
	}
	return strconv.Itoa(r.Minecraft.DataVersion)
}

// NewestProtected returns the newest protected one of backups. ok is false when
// there is none. Which of them an undo goes back to is PlanUndo's to say.
func NewestProtected(backups []wire.Snapshot) (newest wire.Snapshot, ok bool) {
	for _, backup := range backups {
		if backup.Protected && (!ok || backup.Time.After(newest.Time)) {
			newest, ok = backup, true
		}
	}
	return newest, ok
}
