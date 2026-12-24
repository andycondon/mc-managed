package pack

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/andycondon/mc-managed/internal/suggest"
)

// Runbook is where the owner reads how to make a pack and its sets.
const Runbook = "docs/runbooks/client-packs.md in the mc-managed repo"

// IsName reports whether name can be a pack's name. A pack is a folder of that
// name, and the name is typed after a command.
func IsName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) &&
		!strings.HasPrefix(name, "-") && !strings.HasPrefix(name, ".") &&
		!strings.Contains(name, "/") && !strings.ContainsFunc(name, unicode.IsControl)
}

// Packs has the Minecraft versions each pack on this Mac has a set for, by the
// pack's name.
type Packs map[string][]string

// Without returns the names of the packs that have no set for that Minecraft
// version, sorted.
func (p Packs) Without(minecraft string) []string {
	var without []string
	for _, name := range slices.Sorted(maps.Keys(p)) {
		if !slices.Contains(p[name], minecraft) {
			without = append(without, name)
		}
	}
	return without
}

// Check fails when there is no pack of that name, or the pack has no set for
// that Minecraft version.
func (p Packs) Check(name, minecraft string) error {
	versions, ok := p[name]
	if !ok {
		hint := suggest.Hint(suggest.Near(name, slices.Sorted(maps.Keys(p))))
		return fmt.Errorf("this Mac has no pack called %q: add a set's file that you were sent with `mcsctl add-set`, or make one as %s says%s", name, Runbook, hint)
	}
	if !slices.Contains(versions, minecraft) {
		return fmt.Errorf("%s has no set for Minecraft %s, which the server runs, so the game wasn't started. It is time to make one: follow %s", name, minecraft, Runbook)
	}
	return nil
}
