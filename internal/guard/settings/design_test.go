package settings

import (
	"os"
	"strings"
	"testing"
)

func TestTheHostPageHasEachSetting(t *testing.T) {
	page, err := os.ReadFile("../../../docs/design/host.md")
	if err != nil {
		t.Fatal(err)
	}
	// Other sections have tables of the game's pins, some under the same names.
	_, section, found := strings.Cut(string(page), "\n## Settings\n")
	if !found {
		t.Fatal("the page has no Settings section")
	}
	for _, one := range all {
		var row string
		for line := range strings.SplitSeq(section, "\n") {
			if strings.HasPrefix(line, "| `"+one.name+"` |") {
				row = line
			}
		}
		switch {
		case row == "":
			t.Errorf("%s has no row in the page's Settings tables", one.name)
		case one.unset != "" && !strings.Contains(row, "`"+one.unset+"`"):
			t.Errorf("%s's row doesn't give its default, `%s`: %s", one.name, one.unset, row)
		}
	}
}
