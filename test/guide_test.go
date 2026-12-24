package test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/runbooktest"
)

const guide = "docs/development.md"

func TestTheGuideNamesTheTestMethod(t *testing.T) {
	if want := "The repo's test method is the `foreman:testing-method` skill."; !strings.Contains(text(t, guide), want) {
		t.Errorf("%s doesn't say %q", guide, want)
	}
}

func TestTheGuideSaysWhichTestsAChangeRuns(t *testing.T) {
	for _, want := range []string{
		"| Every change | `go fmt ./...`, `make lint`, and only the changed packages' tests: `go test -tags slow` and those packages |",
		"| A change that touches the image or the deploy | those, and the container tests: `go test -tags slow ./test` |",
		"| Before a merge | `make check`, then the full suite: `make test-slow` |",
	} {
		if !strings.Contains(text(t, guide), want) {
			t.Errorf("%s doesn't have the row %q", guide, want)
		}
	}
}

func TestTheGuideSaysWhatToDoAboutTheMcsGuardOnTheServer(t *testing.T) {
	section, found := runbooktest.Section(text(t, guide), "### The mcs-guard on the server")
	if !found {
		t.Fatalf("%s has no section on the mcs-guard on the server", guide)
	}
	for _, want := range []string{
		"`cmd/mcsctl/testdata/older-guard/`",
		"**When a message changes,** raise its format number",
		"**When a new `mcs-guard` is released,**",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("%s's section on the mcs-guard on the server doesn't say %q", guide, want)
		}
	}
}

func TestNoCheckOrBuildStepRunsMutationTesting(t *testing.T) {
	scripts, err := filepath.Glob(filepath.Join(root, "tools", "*.sh"))
	if err != nil || len(scripts) == 0 {
		t.Fatalf("got the scripts %v, %v", scripts, err)
	}
	files := []string{"Makefile", "tools/go.mod", guide, "CLAUDE.md", "README.md"}
	for _, script := range scripts {
		files = append(files, filepath.Join("tools", filepath.Base(script)))
	}
	mutation := regexp.MustCompile(`(?i)mutat|mutest|gremlins`)
	for _, file := range files {
		if found := mutation.FindString(text(t, file)); found != "" {
			t.Errorf("%s has %q: no build step runs mutation testing", file, found)
		}
	}
}
