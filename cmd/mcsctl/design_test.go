package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/runbooktest"
)

// mcsctlPage is the design page's text.
func mcsctlPage(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../docs/design/mcsctl.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// helpShows is what mcsctl shows for args and --help.
func helpShows(t *testing.T, args ...string) string {
	t.Helper()
	code, stdout, stderr := runOnEmpty(t, append(args, "--help")...)
	if code != 0 {
		t.Fatalf("%v --help: exit %d: %s", args, code, stderr)
	}
	return stdout
}

// flagsOf is the flags that help lists, without their dashes.
func flagsOf(help string) []string {
	var flags []string
	_, list, _ := strings.Cut(help, "\nFlags:\n")
	for line := range strings.Lines(list) {
		if name, found := strings.CutPrefix(strings.TrimSpace(line), "--"); found {
			flags = append(flags, strings.Fields(name)[0])
		}
	}
	return flags
}

func TestTheMcsctlPageHasEachCommand(t *testing.T) {
	// Read before running, which changes the working folder.
	page := mcsctlPage(t)
	spans := runbooktest.Spans(runbooktest.Unfenced(page))
	settings, found := runbooktest.Section(page, "## Settings")
	if !found {
		t.Fatal(`there is no "## Settings"`)
	}
	rows := runbooktest.FirstColumn(settings, "Key")
	written := map[string]bool{}
	for _, span := range spans {
		for _, word := range strings.Fields(span) {
			written[word] = true
		}
	}

	var names []string
	for _, command := range newApp(outside{}).Commands {
		names = append(names, command.Name)
	}
	helps := helpShows(t)
	flags := flagsOf(helps)
	for _, name := range names {
		help := helpShows(t, name)
		helps += help

		_, usage, _ := strings.Cut(help, "Usage:\n")
		usage, _, _ = strings.Cut(usage, "\n")
		usage = strings.TrimSuffix(strings.TrimSpace(usage), " [flags]")
		// The page marks an optional argument as [<name>].
		usage = strings.NewReplacer("[", "[<", "]", ">]").Replace(usage)
		calls := []string{usage}
		if name == "config" {
			// Its help shows only a general argument.
			calls = []string{"mcsctl config", "mcsctl config set <key> <value>"}
		}
		for _, call := range calls {
			if !slices.Contains(spans, call) {
				t.Errorf("the page has no `%s`", call)
			}
		}

		for _, flag := range flagsOf(help) {
			// The settings' table stands for install's flags.
			if name != "install" || !slices.Contains(rows, flag) {
				flags = append(flags, flag)
			}
		}
	}

	if len(flags) == 0 {
		t.Fatal("the help shows no flags")
	}
	for _, flag := range flags {
		if !written["--"+flag] {
			t.Errorf("the page has no --%s", flag)
		}
	}
	for _, span := range spans {
		words := strings.Fields(span)
		if len(words) == 0 || words[0] != "mcsctl" && !strings.HasPrefix(words[0], "--") {
			continue
		}
		for _, flag := range runbooktest.UnknownFlags(words, helps) {
			t.Errorf("the page has %s, which no help of mcsctl shows", flag)
		}
	}

	// A later table also starts with `Command`.
	opening, _, _ := strings.Cut(page, "\n## Settings")
	listed := runbooktest.FirstColumn(opening, "Command")
	if listed == nil {
		t.Fatal("the page has no table whose first heading is `Command`")
	}
	for _, cell := range listed {
		// One cell may have two calls.
		for _, call := range strings.Split(cell, "`, `") {
			words := strings.Fields(call)
			if len(words) < 2 || words[0] != "mcsctl" || !slices.Contains(names, words[1]) {
				t.Errorf("the table of commands has `%s`, which mcsctl doesn't have", call)
			}
		}
	}
}

func TestTheMcsctlPageSaysWhatItNeeds(t *testing.T) {
	opening, _, found := strings.Cut(mcsctlPage(t), "\n| Command |")
	if !found {
		t.Fatal("the page has no table of commands")
	}
	says(t, strings.Join(strings.Fields(opening), " "),
		"a Mac", "ssh to the host", "clone of the infra repo", "leave to push", "Doco-CD's API key",
		"`ssh`", "`git`", "`make`", "`restic`", "`launchctl`",
		"Mojang", "Docker Hub", "Fabric", "Modrinth", "updates from GitHub",
		"(../runbooks/setup-mac.md)", "Playing is done with `mcplay`")
}

func TestTheMcsctlPageHasEachSetting(t *testing.T) {
	page := mcsctlPage(t)
	for _, setting := range config.Settings() {
		byDefault := setting.Default
		if byDefault == "" {
			byDefault = "none"
		}
		row := "\n| `" + setting.Key + "` | " + byDefault + " |"
		if !strings.Contains(page, row) {
			t.Errorf("the page has no row starting %q", row[1:])
		}
	}
}

func TestTheMcsctlPageHasItsOwnWarnings(t *testing.T) {
	got := runbooktest.FirstColumn(mcsctlPage(t), "Warning")
	if got == nil {
		t.Fatal("the page has no table whose first heading is `Warning`")
	}
	want := []string{string(report.GameDown), string(report.Unhealthy), string(report.Held)}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the page's warnings are %v, want %v", got, want)
	}
}

func TestTheMcsctlPageHasAReleaseGoByMcplaysPacks(t *testing.T) {
	page := mcsctlPage(t)
	says(t, section(t, page, "## Release"),
		"warns by name of each of `mcplay`'s packs on this Mac that has no set for the new Minecraft version",
		"When there is no such pack, it says nothing of packs",
		"A pack without a set doesn't stop the release")
	kept, found := runbooktest.Section(page, "## Kept on disk")
	if !found {
		t.Fatal(`there is no "## Kept on disk"`)
	}
	for _, file := range runbooktest.FirstColumn(kept, "File") {
		if strings.Contains(file, "packs") {
			t.Errorf("the table of mcsctl's files has %q", file)
		}
	}
}

func TestTheDocsHaveTheSettingsThatConfigShows(t *testing.T) {
	// Read before running, which changes the working folder.
	mcsctl := mcsctlPage(t)
	code, shown, stderr := installed(t).run("config")
	if code != 0 {
		t.Fatalf("config: exit %d: %s", code, stderr)
	}
	var want []string
	for line := range strings.Lines(shown) {
		want = append(want, strings.Fields(line)[0])
	}
	settings, found := runbooktest.Section(mcsctl, "## Settings")
	if !found {
		t.Fatal(`there is no "## Settings"`)
	}
	got := runbooktest.FirstColumn(settings, "Key")
	slices.Sort(got)
	slices.Sort(want)
	if len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("mcsctl.md has the settings %q, and `mcsctl config` shows %q", got, want)
	}
}
