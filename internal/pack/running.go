package pack

import (
	"errors"
	"slices"
	"strings"
)

// The second line of a server's description gives its versions, as
// mcs1:<fabric-version>:<version-id>.<version-id>, with the Modrinth IDs of its
// mods' versions. The first line is the owner's.
const (
	versionsMark = "mcs1"
	partsBetween = ":"
	modsBetween  = "."
)

// Running is what a server says it runs.
type Running struct {
	Minecraft    string
	FabricLoader string   // "" when the server gives no versions that can be read
	Mods         []string // the versions of its mods, by their IDs on Modrinth
}

// GivesVersions reports whether the server gave its Fabric and mod versions.
func (r Running) GivesVersions() bool {
	return r.FabricLoader != ""
}

// VersionsLine returns the second line of a server's description, which ReadRunning
// reads, for that Fabric version and those versions of its mods.
func VersionsLine(fabricLoader string, mods []string) string {
	return versionsMark + partsBetween + fabricLoader + partsBetween + strings.Join(mods, modsBetween)
}

// ReadRunning reads what a server runs from the Minecraft version and the
// description it answers with. A description without versions that can be read
// is no error.
func ReadRunning(minecraft, description string) (Running, error) {
	if !minecraftVersion(minecraft) {
		return Running{}, errors.New("the server says it runs a Minecraft version that can't be read, so check the address that `mcplay config` shows")
	}
	running := Running{Minecraft: minecraft}
	lines := strings.Split(description, "\n")
	if len(lines) < 2 {
		return running, nil
	}
	parts := strings.Split(lines[1], partsBetween)
	if len(parts) != 3 || parts[0] != versionsMark || !versionShape.MatchString(parts[1]) {
		return running, nil
	}
	var mods []string
	if parts[2] != "" {
		mods = strings.Split(parts[2], modsBetween)
	}
	if slices.ContainsFunc(mods, func(v string) bool { return !versionShape.MatchString(v) }) {
		return running, nil
	}
	running.FabricLoader, running.Mods = parts[1], mods
	return running, nil
}
