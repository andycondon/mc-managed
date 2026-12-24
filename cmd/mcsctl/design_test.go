package main

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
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

func TestTheMcsctlPageHasEachCommand(t *testing.T) {
	page := mcsctlPage(t)
	for _, command := range newApp(outside{}).Commands {
		inline := regexp.MustCompile("`mcsctl " + regexp.QuoteMeta(command.Name) + "( [^`\n]*)?`")
		if !inline.MatchString(page) {
			t.Errorf("the page has no `mcsctl %s`", command.Name)
		}
	}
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

func TestTheMcsctlPageSaysWhereSetsAreKept(t *testing.T) {
	text, found := runbooktest.Section(mcsctlPage(t), "## Kept on disk")
	if !found {
		t.Fatal(`there is no "## Kept on disk"`)
	}
	const file = "packs/<pack>/<minecraft-version>.json"
	if got := runbooktest.FirstColumn(text, "File"); !slices.Contains(got, file) {
		t.Errorf("the table has the files %q, and not %q", got, file)
	}
}

// launchPage is the text of launch's design page.
func launchPage(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../docs/design/launch.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTheLaunchPageHasAllOfASetsFile(t *testing.T) {
	const heading = "## The set's file"
	page := launchPage(t)
	blocks := runbooktest.Blocks(page, heading, "json")
	if len(blocks) != 1 {
		t.Fatalf("%d json blocks under %q, want 1", len(blocks), heading)
	}
	filled := strings.NewReplacer(
		"<loader-version>", "0.1.0", "<shared-mod>", "shared", "<version-id>", "abcd1234",
		"<128 hex digits>", strings.Repeat("ab", 64), "<shader>", "shiny", "<mod>", "other",
	).Replace(blocks[0])
	if _, err := pack.DecodeSet([]byte(filled), "1.21.11"); err != nil {
		t.Errorf("the page's set isn't one: %v", err)
	}
	keys := []string{"format", "body"}
	var add func(reflect.Type)
	add = func(typ reflect.Type) {
		switch typ.Kind() {
		case reflect.Slice:
			add(typ.Elem())
		case reflect.Struct:
			for i := range typ.NumField() {
				keys = append(keys, typ.Field(i).Tag.Get("json"))
				add(typ.Field(i).Type)
			}
		}
	}
	add(reflect.TypeFor[pack.Set]())
	text := section(t, page, heading)
	for _, key := range keys {
		says(t, text, "`"+key+"`")
	}
}

func TestTheLaunchPageSaysHowItWorks(t *testing.T) {
	page := launchPage(t)
	for _, c := range []struct {
		name, heading string
		words         []string
	}{
		{"packs and sets", "## Packs and sets", []string{"`~/Library/Application Support/mcsctl/packs/<pack>/<minecraft-version>.json`", "`mcsctl add-set <pack> <file>`", "Minecraft version", "`pack` setting", "makes the pack", "only in capitals", "sending its file"}},
		{"a set written by hand", "## The set's file", []string{"may be left out", "`server` when the server runs it", "`modrinth.com/mod/<name>`", "`Version ID`", "`https://api.modrinth.com/v2/version/<version-id>`", "`sha512` under `hashes`"}},
		{"versions", "## Where the versions come from", []string{"Fabric loader", "`server`", "mcs1:", "second line", "`pickedAgainst`", "`mcsctl release`", "first line is the owner's"}},
		{"no versions or no answer", "## Where the versions come from", []string{"no such line", "can't be read", "warns", "gives no answer", "as the last launch left it"}},
		{"order and stops", "## What a launch does", []string{"Modrinth", "sha512", "server doesn't answer", "`game-address`", "10 minutes", "same file", "can't be opened", "value it can't take", "two exceptions", "`game-memory`", "`mcsctl.json`"}},
		{"files", "## What it may change", []string{"`mcsctl.json`", "`mcsctl-<pack>`", "Java arguments", "`game-memory`", "partly updated", "`mmc-pack.json`", "`instance.cfg`"}},
		{"a try", "## Trying a set from a file", []string{"`mcsctl launch [<pack>] --try <file>`", "`try-mcsctl-<pack>`", "`<pack> (try)`", "`pickedAgainst`", "server doesn't answer", "`mcsctl add-set", "single-player", "to be quit"}},
		{"a Mac that only plays", "## A Mac that only plays", []string{"`play-only`", "`pack`", "`game-address`", "Prism Launcher, opened once and signed in", "`mcsctl add-set <pack> <file>`", "Modrinth and the game", "no git, no key and no infra repo", "(../runbooks/setup-play-only-mac.md)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			says(t, section(t, page, c.heading), c.words...)
			if c.name == "order and stops" {
				inOrder(t, section(t, page, c.heading), "Takes the pack named", "Asks the game", "pack's set", "Gets each missing file", "Puts the new files in", "start the instance's game")
			}
		})
	}
	t.Run("settings", func(t *testing.T) {
		text, found := runbooktest.Section(page, "## Settings")
		if !found {
			t.Fatal(`there is no "## Settings"`)
		}
		var want []string
		for _, s := range config.Settings() {
			if s.ToPlay || strings.Contains(s.About, "only launch needs it") {
				want = append(want, s.Key)
			}
		}
		got := runbooktest.FirstColumn(text, "Setting")
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("the table has the settings %q, want %q", got, want)
		}
	})
}

// inOrder reports each of words that the text lacks after the one before it.
func inOrder(t *testing.T, text string, words ...string) {
	t.Helper()
	for _, w := range words {
		_, after, found := strings.Cut(text, w)
		if !found {
			t.Errorf("%q isn't in the text after the step before it", w)
			return
		}
		text = after
	}
}

func TestTheDesignPagesHaveTheVersionsLine(t *testing.T) {
	host, err := os.ReadFile("../../docs/design/host.md")
	if err != nil {
		t.Fatal(err)
	}
	line := pack.VersionsLine("<fabric-version>", []string{"<version-id>", "<version-id>"})
	for name, page := range map[string]string{"launch.md": launchPage(t), "host.md": string(host)} {
		t.Run(name, func(t *testing.T) {
			says(t, page, line, "`mcsctl release`", "`mcsctl undo`")
		})
	}
	says(t, string(host), "`mcsctl launch`")
}

func TestTheDocsHaveAllThatLaunchShows(t *testing.T) {
	// Read before running, which changes the working folder.
	launch, mcsctl, pages := launchPage(t), mcsctlPage(t), runbooktest.Pages(t)
	code, help, stderr := runOnEmpty(t, "launch", "--help")
	if code != 0 {
		t.Fatalf("launch --help: exit %d: %s", code, stderr)
	}
	says(t, launch, "`mcsctl launch [<pack>]`")
	for _, flag := range regexp.MustCompile(`--[a-z][a-z-]*`).FindAllString(help+stderr, -1) {
		if flag != "--help" {
			says(t, launch, flag)
		}
	}
	code, addHelp, stderr := runOnEmpty(t, "add-set", "--help")
	if code != 0 {
		t.Fatalf("add-set --help: exit %d: %s", code, stderr)
	}
	addCall := usage(t, addHelp+stderr)
	says(t, launch, "`"+strings.Join(addCall, " ")+"`")
	says(t, mcsctl, "`"+strings.Join(addCall, " ")+"`")
	takes := map[string]int{"launch": len(usage(t, help+stderr)) - 2, "add-set": len(addCall) - 2}
	for name, page := range pages {
		if !strings.HasPrefix(name, "design/") {
			continue
		}
		for _, call := range runbooktest.Calls(page, "mcsctl") {
			most, checked := takes[call[0]]
			if got := positional(call[1:]); checked && got > most {
				t.Errorf("%s calls `mcsctl %s` with %d arguments, and its help shows %d", name, strings.Join(call, " "), got, most)
			}
		}
	}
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

// usage is the words of the call that help's usage shows, without [flags].
func usage(t *testing.T, help string) []string {
	t.Helper()
	_, after, found := strings.Cut(help, "Usage:\n")
	line, _, _ := strings.Cut(after, "\n")
	words := strings.Fields(strings.TrimSuffix(line, " [flags]"))
	if !found || len(words) < 2 {
		t.Fatalf("no usage in %q", help)
	}
	return words
}

// positional counts the arguments of a call that are neither a flag nor the file
// that --try takes.
func positional(args []string) int {
	n := 0
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--try":
			i++
		case !strings.HasPrefix(args[i], "-"):
			n++
		}
	}
	return n
}
