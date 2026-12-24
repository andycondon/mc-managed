package test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/runbooktest"
)

// readmeLine returns the one line to paste that the README's section under
// heading has.
func readmeLine(t *testing.T, heading string) string {
	t.Helper()
	readme := text(t, "README.md")
	section, found := runbooktest.Section(readme, heading)
	if !found {
		t.Fatalf("README.md has no %q", heading)
	}
	blocks := runbooktest.Blocks(readme, heading, "sh")
	// Two fences are the one block, so there is none of another kind.
	if len(blocks) != 1 || strings.Count(section, "```") != 2 || strings.Count(blocks[0], "\n") != 1 {
		t.Fatalf("%q should have one sh block with one line, and no other block:\n%s", heading, section)
	}
	return strings.TrimSpace(blocks[0])
}

func TestTheReadmeHasOneLineToPasteForEachSection(t *testing.T) {
	for heading, script := range map[string]string{
		"## Play on a server": "install-mcplay.sh",
		"## Run a server":     "install-mcsctl.sh",
	} {
		t.Run(script, func(t *testing.T) {
			want := "curl -fsSL https://github.com/andycondon/mc-managed/releases/latest/download/" + script + " | sh"
			if got := readmeLine(t, heading); got != want {
				t.Errorf("the line under %q is %q, want %q", heading, got, want)
			}
		})
	}
}

// buildsAProgram finds a command that builds or copies one of the programs, or
// installs go to build it.
var buildsAProgram = regexp.MustCompile(`\bmake build\b|\bgo (?:build|install)\b|\bcp\b.*\bdist/|\bbrew install\b.*\bgo\b`)

func TestTheRunbooksInstallWithTheReadmesLine(t *testing.T) {
	line := readmeLine(t, "## Run a server")
	page := text(t, "docs/runbooks/setup-mac.md")
	var pasted []string
	for _, block := range runbooktest.Blocks(page, "# Set up a Mac", "sh") {
		for l := range strings.Lines(block) {
			pasted = append(pasted, strings.TrimSpace(l))
		}
	}
	if !slices.Contains(pasted, line) {
		t.Errorf("setup-mac.md doesn't give the README's line, %q", line)
	}
	if !strings.Contains(page, "](../../README.md#run-a-server)") {
		t.Error("setup-mac.md doesn't link to the README's section on running a server")
	}
	if found := buildsAProgram.FindString(page); found != "" {
		t.Errorf("setup-mac.md still has %q", found)
	}
	server, found := runbooktest.Section(text(t, "docs/runbooks/setup-server.md"), "## Your Mac")
	if !found {
		t.Fatal("setup-server.md has no section on your Mac")
	}
	if got := oneLine(server); !strings.Contains(got, "installing `mcsctl`") || strings.Contains(got, "building") {
		t.Errorf("setup-server.md should lead to installing mcsctl, not to building it: %s", got)
	}

	line = readmeLine(t, "## Play on a server")
	page = text(t, "docs/runbooks/setup-play-only-mac.md")
	blocks := runbooktest.Blocks(page, "## Set it up", "sh")
	if len(blocks) == 0 || strings.TrimSpace(blocks[0]) != line {
		t.Errorf("setup-play-only-mac.md doesn't start with the README's line, %q", line)
	}
	if !strings.Contains(page, "](../../README.md#play-on-a-server)") {
		t.Error("setup-play-only-mac.md doesn't link to the README's section on playing")
	}
	if found := buildsAProgram.FindString(page); found != "" {
		t.Errorf("setup-play-only-mac.md still has %q", found)
	}
	exports := regexp.MustCompile(`export PATH="[^"]*"`).FindAllString(page, -1)
	if len(exports) == 0 {
		t.Error("setup-play-only-mac.md has no line for the PATH")
	}
	script := text(t, "install/install-mcplay.sh")
	for _, export := range exports {
		if !strings.Contains(script, export) {
			t.Errorf("install-mcplay.sh doesn't print %q", export)
		}
	}
}

func TestTheRunbookForPlayingSendsOnlyThePack(t *testing.T) {
	page := text(t, "docs/runbooks/setup-play-only-mac.md")
	asks := regexp.MustCompile(`(?i)\bchip\b|<chip>|\buname\b|\b(?:arm64|amd64|x86_64)\b|\bGOARCH\b`)
	if found := asks.FindString(page); found != "" {
		t.Errorf("the page asks for a chip: %q", found)
	}
	handles := regexp.MustCompile(`\bxattr\b|\bchmod\b|\bmv\b`)
	if found := handles.FindString(page); found != "" {
		t.Errorf("the page unblocks or moves a program: %q", found)
	}
	sends := regexp.MustCompile(`\b[Ss]end\b|\b[Cc]opy (?:it|the|that)\b|\bAirDrop\b|\bUSB\b`)
	sent := 0
	for _, sentence := range strings.Split(oneLine(page), ". ") {
		if !sends.MatchString(sentence) {
			continue
		}
		sent++
		if !strings.Contains(sentence, "file") || strings.Contains(sentence, "mcplay`") {
			t.Errorf("the page has something other than the pack's file sent: %q", sentence)
		}
	}
	if sent == 0 {
		t.Error("the page doesn't say how to send the pack's file")
	}
}
