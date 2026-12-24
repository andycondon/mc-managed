package test

import (
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/runbooktest"
)

func TestTheInstallScriptsDifferOnlyInTheirPrograms(t *testing.T) {
	mcplay := text(t, "install/install-mcplay.sh")
	mcsctl := text(t, "install/install-mcsctl.sh")
	const one, both = "\tprograms='mcplay'\n", "\tprograms='mcsctl mcplay'\n"
	if strings.Count(mcplay, one) != 1 {
		t.Fatalf("install-mcplay.sh should name its programs once, as %q", one)
	}
	if want := strings.Replace(mcplay, one, both, 1); mcsctl != want {
		t.Errorf("install-mcsctl.sh should be install-mcplay.sh with %q for %q, and no other change", both, one)
	}
}

// releaseFiles is every file that a release holds.
var releaseFiles = []string{
	"mcplay-darwin-arm64", "mcplay-darwin-amd64", "mcsctl-darwin-arm64", "mcsctl-darwin-amd64",
	"checksums.txt", "install-mcplay.sh", "install-mcsctl.sh",
}

func TestTheGuideSaysWhatAReleaseHolds(t *testing.T) {
	section, found := runbooktest.Section(text(t, "docs/development.md"), "## What a release holds")
	if !found {
		t.Fatal("docs/development.md has no section on what a release holds")
	}
	for _, file := range releaseFiles {
		if !strings.Contains(section, "`"+file+"`") {
			t.Errorf("the section on what a release holds doesn't name %s", file)
		}
	}
}
