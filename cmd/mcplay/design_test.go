package main

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcplay/config"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/runbooktest"
)

// launchPage is the text of mcplay's design page.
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
	t.Run("who it is for, and what it needs", func(t *testing.T) {
		opening, _, _ := strings.Cut(page, "\n## ")
		says(t, strings.Join(strings.Fields(opening), " "), "any Mac that plays", "[set of the pack](#packs-and-sets)", "game address",
			"Prism Launcher installed, opened once and signed in", "It reaches Modrinth and the game")
	})
	for _, c := range []struct {
		name, heading string
		words         []string
	}{
		{"packs and sets", "## Packs and sets", []string{"`~/Library/Application Support/mcplay/packs/<pack>/<minecraft-version>.json`", "`mcplay add <pack> <file>`", "Minecraft version", "`pack` setting", "makes the pack", "only in capitals", "sending its file", "`add`, `config` or `update`"}},
		{"a set written by hand", "## The set's file", []string{"may be left out", "`server` when the server runs it", "`modrinth.com/mod/<name>`", "`Version ID`", "`https://api.modrinth.com/v2/version/<version-id>`", "`sha512` under `hashes`"}},
		{"versions", "## Where the versions come from", []string{"Fabric loader", "`server`", "mcs1:", "second line", "`pickedAgainst`", "`mcsctl release`", "first line is the owner's"}},
		{"no versions or no answer", "## Where the versions come from", []string{"no such line", "can't be read", "warns", "gives no answer", "as the last launch left it"}},
		{"order and stops", "## What a launch does", []string{"Modrinth", "sha512", "server doesn't answer", "`game-address`", "10 minutes", "same file", "can't be opened", "value it can't take", "two exceptions", "`game-memory`", "`mcplay.json`"}},
		{"files", "## What it may change", []string{"`mcplay.json`", "`mcplay-<pack>`", "Java arguments", "`game-memory`", "partly updated", "`mmc-pack.json`", "`instance.cfg`"}},
		{"a try", "## Trying a set from a file", []string{"`mcplay [<pack>] --try <file>`", "`try-mcplay-<pack>`", "`<pack> (try)`", "`pickedAgainst`", "server doesn't answer", "`mcplay add", "single-player", "to be quit"}},
		{"a Mac that only plays", "## A Mac that only plays", []string{"has no `mcsctl`", "`pack`", "`game-address`", "Prism Launcher, opened once and signed in", "`mcplay add <pack> <file>`", "Modrinth and the game", "no git, no key and no infra repo", "(../runbooks/setup-play-only-mac.md)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			says(t, section(t, page, c.heading), c.words...)
			if c.name == "order and stops" {
				inOrder(t, section(t, page, c.heading), "Looks for a new version", "Takes the pack named", "Asks the game", "pack's set", "Gets each missing file", "Puts the new files in", "start the instance's game")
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
			want = append(want, s.Key)
			byDefault := s.Default
			if byDefault == "" {
				byDefault = "none"
			}
			row := regexp.MustCompile("\n\\| `" + s.Key + "` \\|[^|\n]+\\| " + regexp.QuoteMeta(byDefault) + " \\|[^|\n]+\\|")
			if !row.MatchString(text) {
				t.Errorf("the table has no row for %s with what it is, the default %q and what it may be", s.Key, byDefault)
			}
		}
		got := runbooktest.FirstColumn(text, "Setting")
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("the table has the settings %q, want %q", got, want)
		}
		says(t, section(t, page, "## Settings"),
			"`mcplay config set <key> <value>` changes one",
			"While `game-address` isn't set, a launch that knows its pack asks for it", "keeps the answer",
			"[adding the first pack](#packs-and-sets) gives it that pack's name",
			"Without `game-memory`, whatever Prism has there counts")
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
	says(t, string(host), "[`mcplay`](launch.md#where-the-versions-come-from)")
}

func TestTheLaunchPageHasEachCommandAndPlace(t *testing.T) {
	// Read before newPlayer, which changes the working folder.
	page, pages := launchPage(t), runbooktest.Pages(t)
	p := newPlayer(t)
	help := func(args ...string) string {
		code, stdout, stderr := p.run(append(args, "--help")...)
		if code != 0 {
			t.Fatalf("mcplay %v --help: exit %d, stderr %q", args, code, stderr)
		}
		return stdout
	}

	commands := []string{"mcplay [<pack>]", "mcplay [<pack>] --try <file>", "mcplay add <pack> <file>", "mcplay config", "mcplay config set <key> <value>", "mcplay update"}
	for _, c := range newApp(outside{}).Commands {
		if !slices.ContainsFunc(commands, func(s string) bool { return strings.Fields(s)[1] == c.Name }) {
			t.Errorf("mcplay has the command %s, which the test doesn't ask of the page", c.Name)
		}
	}
	var want []string
	for _, c := range commands {
		want = append(want, "`"+c+"`")
	}
	table, found := runbooktest.Section(page, "## Commands")
	if !found {
		t.Fatal(`there is no "## Commands"`)
	}
	got := runbooktest.FirstColumn(table, "Command")
	for i := range got {
		got[i] = "`" + got[i] + "`"
	}
	if !slices.Equal(got, want) {
		t.Errorf("the page has the commands %q, want %q", got, want)
	}
	for _, flag := range regexp.MustCompile(`--[a-z][a-z-]*`).FindAllString(help(), -1) {
		says(t, page, flag)
	}
	helps := help()
	for _, c := range newApp(outside{}).Commands {
		helps += help(c.Name)
	}
	for _, span := range runbooktest.Spans(runbooktest.Unfenced(page)) {
		if unknown := runbooktest.UnknownFlags(strings.Fields(span), helps); len(unknown) != 0 {
			t.Errorf("the page has `%s`, with flags that no help of mcplay shows: %v", span, unknown)
		}
	}
	_, usage, _ := strings.Cut(help("add"), "Usage:\n")
	usage, _, _ = strings.Cut(usage, " [flags]")
	says(t, page, "`"+strings.TrimSpace(usage)+"`")
	for name, other := range pages {
		if !strings.HasPrefix(name, "design/") {
			continue
		}
		for _, call := range runbooktest.Calls(other, "mcplay") {
			if call[0] == "add" && len(call) > len(strings.Fields(usage))-1 {
				t.Errorf("%s calls mcplay %v with more arguments than its help shows", name, call)
			}
		}
	}

	named := placesNamed(t)
	text, found := runbooktest.Section(page, "## Where it keeps things")
	if !found {
		t.Fatal(`there is no "## Where it keeps things"`)
	}
	kept := runbooktest.FirstColumn(text, "Place")
	for _, place := range []string{
		named.config,
		named.set,
		filepath.Base(named.everyday.Folder),
		filepath.Base(named.trying.Folder),
		"mcplay.json",
	} {
		if !slices.ContainsFunc(kept, func(cell string) bool { return strings.Contains(cell, place) }) {
			t.Errorf("the table of places %q lacks %s", kept, place)
		}
	}
}
