package main

import (
	"maps"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcplay/config"
	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/runbooktest"
)

// section returns the text under the heading of page, with each run of space as
// one space. It fails the test when page has no such heading.
func section(t *testing.T, page, heading string) string {
	t.Helper()
	text, found := runbooktest.Section(page, heading)
	if !found {
		t.Fatalf("there is no %q", heading)
	}
	return strings.Join(strings.Fields(text), " ")
}

// namedPlaces are the places that a page names for a pack written <pack>.
type namedPlaces struct {
	config, set      string // mcplay's settings file and the file of a set
	everyday, trying prism.Instance
}

// placesNamed works out the places that a page names, as the program has them.
func placesNamed(t *testing.T) namedPlaces {
	t.Helper()
	mine := placesIn("~/Library/Application Support")
	launcher := prism.Launcher{Folder: t.TempDir()}
	everyday, err := launcher.Instance("<pack>")
	if err != nil {
		t.Fatal(err)
	}
	trying, err := launcher.TryInstance("<pack>")
	if err != nil {
		t.Fatal(err)
	}
	return namedPlaces{
		config:   mine.Config,
		set:      filepath.Join(mine.Packs, "<pack>", "<minecraft-version>.json"),
		everyday: everyday,
		trying:   trying,
	}
}

// filledIn returns words with their placeholders filled in. values are pairs of
// a placeholder and what goes in its place.
func filledIn(words []string, values ...string) []string {
	filled := strings.NewReplacer(values...)
	var args []string
	for _, word := range words {
		args = append(args, filled.Replace(word))
	}
	return args
}

func TestTheDocsUseOnlyWhatMcplayHas(t *testing.T) {
	// Read before newPlayer, which changes the working folder.
	pages := runbooktest.Pages(t)
	p := newPlayer(t)
	help := func(args ...string) string {
		code, stdout, stderr := p.run(append(args, "--help")...)
		if code != 0 {
			t.Fatalf("mcplay %v --help: exit %d, stderr %q", args, code, stderr)
		}
		return stdout
	}
	var keys []string
	for _, s := range config.Settings() {
		keys = append(keys, s.Key)
	}
	// The design page of the launch is about mcplay, so a setting it names is
	// one of mcplay's.
	namedSetting := regexp.MustCompile("`([^`]+)`\\s+setting\\b")
	for _, m := range namedSetting.FindAllStringSubmatch(pages["design/launch"], -1) {
		if !slices.Contains(keys, m[1]) {
			t.Errorf("design/launch names the setting %q, which mcplay doesn't have", m[1])
		}
	}

	for _, name := range slices.Sorted(maps.Keys(pages)) {
		for _, words := range runbooktest.Calls(pages[name], "mcplay") {
			if len(words) == 0 {
				continue
			}
			var command []string
			switch {
			case slices.Equal(words, []string{"--version"}):
				continue
			case words[0] == "add" || words[0] == "config" || words[0] == "update":
				command = words[:1]
				if len(words) > 2 && words[1] == "set" && !strings.HasPrefix(words[2], "<") && !slices.Contains(keys, words[2]) {
					t.Errorf("%s sets %s, which is no setting of mcplay", name, words[2])
				}
			case words[0] == "--try", strings.HasPrefix(words[0], "<"), words[0] == "[<pack>]":
				if len(words) > 1 && words[0] != "--try" && !strings.HasPrefix(words[1], "--") {
					t.Errorf("%s calls mcplay %v, which gives a start more than a pack", name, words)
				}
			default:
				t.Errorf("%s calls mcplay %v, which is no command of mcplay and no start", name, words)
				continue
			}
			if unknown := runbooktest.UnknownFlags(words, help(command...)); len(unknown) != 0 {
				t.Errorf("%s calls mcplay %v with flags it doesn't have: %v", name, words, unknown)
			}
		}
	}
}

const playOnlyRunbook = "setup-play-only-mac"

// setUpPlayOnly follows the page on a Mac with nothing set up, up to the game:
// with Prism Launcher's folder there, its adding of a set's file and its start,
// at which the player types the server's address. It returns the Mac and what
// the file holds.
func setUpPlayOnly(t *testing.T, page string) (p player, text string) {
	t.Helper()
	// A plain mcplay is no call to runbooktest.Calls, so the steps' blocks are
	// read here.
	var calls [][]string
	var steps []string
	for _, block := range runbooktest.Blocks(page, "## Set it up", "sh") {
		for line := range strings.Lines(block) {
			words := strings.Fields(line)
			if len(words) > 0 && words[0] == "mcplay" {
				calls = append(calls, words[1:])
				steps = append(steps, strings.Join(words[:min(len(words), 2)], " "))
			}
		}
	}
	if want := []string{"mcplay add", "mcplay"}; !slices.Equal(steps, want) {
		t.Fatalf("the steps call %v, want add and then a start", calls)
	}

	p = newPlayer(t)
	p.withPrism()
	p.answers = strings.NewReader("play.example.com\n")
	p.server.running = pack.Running{Minecraft: "1.21.11", FabricLoader: "0.18.4"}
	file, text := sentFile(t, "0.18.4")
	for _, call := range calls {
		args := filledIn(call, "<pack>", "light", "<set-file>", file)
		if code, _, stderr := p.run(args...); code != 0 {
			t.Fatalf("mcplay %s: exit %d, stderr %q", strings.Join(args, " "), code, stderr)
		}
	}
	return p, text
}

func TestTheRunbookSetsUpAMacThatOnlyPlays(t *testing.T) {
	// Read before newPlayer, which changes the working folder.
	page := runbooktest.Pages(t)[playOnlyRunbook]
	p, set := setUpPlayOnly(t, page)
	if got := p.read(filepath.Join(p.places.Packs, "light", "1.21.11.json")); got != set {
		t.Errorf("the pack light has the set %q, want the file's %q", got, set)
	}
	if got, want := p.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
	code, shown, stderr := p.run("config")
	if code != 0 {
		t.Fatalf("mcplay config: exit %d, stderr %q", code, stderr)
	}
	for key, value := range map[string]string{"pack": "light", "game-address": "play.example.com"} {
		if !regexp.MustCompile(`(?m)^` + key + `\b.*\b` + regexp.QuoteMeta(value) + `$`).MatchString(shown) {
			t.Errorf("mcplay config doesn't show %s as %s: %q", key, value, shown)
		}
	}

	// Joined, so a phrase is found where the page wraps it.
	text := strings.Join(strings.Fields(page), " ")
	start := strings.Index(text, "```sh mcplay ```")
	if start < 0 {
		t.Fatal("the page has no block that starts the game")
	}
	for _, step := range []string{"Install Prism Launcher", "signs in to Microsoft in it with their own Microsoft account"} {
		if !strings.Contains(text[:start], step) {
			t.Errorf("the page doesn't have %q before the start", step)
		}
	}
	says(t, section(t, page, "## Set it up"),
		"On your own Mac, get the pack's file",
		"`~/Library/Application Support/mcplay/packs/<pack>/<minecraft-version>.json`",
		"Finder hides that Library folder",
		"(client-packs.md)",
		"the server has to be up",
		"can't start without the server's answer",
		"asks for the server's address: type `<game-address>`",
		"`mcplay config set game-address <game-address>`")
}

func TestTheRunbookAddsALaterVersionsSetToAMacThatOnlyPlays(t *testing.T) {
	// Read before newPlayer, which changes the working folder.
	page := runbooktest.Pages(t)[playOnlyRunbook]
	const heading = "## When the server moves to a new Minecraft version"
	part, found := runbooktest.Section(page, heading)
	if !found {
		t.Fatalf("the page has no %q", heading)
	}
	says(t, section(t, page, heading), "(client-packs.md)", "stays on the Mac")

	p, older := setUpPlayOnly(t, page)
	p.quit()
	p.server.running.Minecraft = "1.21.12"
	const file = "newer.json"
	p.writeSet(file, pack.Set{Minecraft: "1.21.12"})
	add := filledIn(addCall(t, part), "<pack>", "light", "<set-file>", file)
	if code, _, stderr := p.run(add...); code != 0 {
		t.Fatalf("mcplay %s: exit %d, stderr %q", strings.Join(add, " "), code, stderr)
	}
	if code, _, stderr := p.run(); code != 0 {
		t.Fatalf("the start: exit %d, stderr %q", code, stderr)
	}
	if got, want := p.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
	if got := p.memoryOf("light").Minecraft; got != "1.21.12" {
		t.Errorf("the instance plays Minecraft %q, want 1.21.12", got)
	}
	if got := p.read(filepath.Join(p.places.Packs, "light", "1.21.11.json")); got != older {
		t.Errorf("the older set is now %q, want %q", got, older)
	}
}

func TestTheRunbookPutsNothingOfTheOwnersOnTheMac(t *testing.T) {
	page := runbooktest.Pages(t)[playOnlyRunbook]
	for _, program := range []string{"mcsctl", "sops", "age-keygen", "restic", "git", "ssh", "ssh-keygen", "ssh-add"} {
		if calls := runbooktest.Calls(page, program); len(calls) != 0 {
			t.Errorf("the page calls %s: %v", program, calls)
		}
	}
	for _, placeholder := range []string{"<infra-repo>", "<infra-clone>"} {
		if strings.Contains(page, placeholder) {
			t.Errorf("the page has %s", placeholder)
		}
	}
	says(t, section(t, page, "## Check what is on the Mac"),
		"`mcplay config`", "the pack you added", "the address you typed", "no clone of the infra repo",
		"which mcsctl", "that it is not found",
		"xcode-select -p", "put no git there",
		"ls ~/.ssh", "no ssh access to the host and no key to the infra repo", "put none there",
		"mcsctl.watch.plist", "no hourly job",
		"doco-cd-api-key", "no Doco-CD key",
		"sops/age/keys.txt", "no age key")
}

// setRunbook returns the page that a start names when it has no set to use.
func setRunbook(t *testing.T, pages map[string]string) string {
	t.Helper()
	file, _, _ := strings.Cut(pack.Runbook, " ")
	page, ok := pages[strings.TrimSuffix(path.Base(file), ".md")]
	if !ok {
		t.Fatalf("there is no %s", file)
	}
	return page
}

// addCall returns the words of the page's call of mcplay add.
func addCall(t *testing.T, page string) []string {
	t.Helper()
	for _, words := range runbooktest.Calls(page, "mcplay") {
		if len(words) > 1 && words[0] == "add" {
			return words
		}
	}
	t.Fatal("the page has no call of mcplay add")
	return nil
}

// startCall returns the words of the page's call of mcplay that starts a named
// pack's game, with --try or without it, filled in for the pack shaders and file.
func startCall(t *testing.T, page, file string, try bool) []string {
	t.Helper()
	for _, words := range runbooktest.Calls(page, "mcplay") {
		if len(words) > 0 && words[0] != "add" && words[0] != "config" && slices.Contains(words, "--try") == try {
			return filledIn(words, "<pack>", "shaders", "<file>", file)
		}
	}
	t.Fatalf("the page has no call of mcplay with a pack, --try %v", try)
	return nil
}

func TestTheRunbookLeadsFromAMissingSetToTheGame(t *testing.T) {
	// Read before launching, which changes the working folder.
	pages := runbooktest.Pages(t)
	page := setRunbook(t, pages)
	const file = "shaders.json"

	p := launching(t)
	p.server.running.Minecraft = "1.21.12"
	code, _, stderr := p.run("shaders")
	if code != 1 || !strings.Contains(stderr, pack.Runbook) {
		t.Fatalf("a start without a set: exit %d, stderr %q", code, stderr)
	}

	skill := regexp.MustCompile("`([a-z-]+)` skill").FindStringSubmatch(page)
	if skill == nil {
		t.Fatal("the page names no skill")
	}
	says(t, pages["skills/"+skill[1]+"/SKILL"], "name: "+skill[1]+"\n")

	set := p.nextSet("1.21.12")
	p.writeSet(file, set)
	if code, _, stderr := p.run(startCall(t, page, file, true)...); code != 0 {
		t.Fatalf("the try: exit %d, stderr %q", code, stderr)
	}
	if got, want := p.opened(), []run.Command{joiningTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("the try opened %v, want %v", got, want)
	}
	p.quit()

	part, found := runbooktest.Section(page, "## Make the set")
	if !found {
		t.Fatal("the page has no steps to make the set")
	}
	add := filledIn(addCall(t, part), "<pack>", "shaders", "<file>", file)
	if code, _, stderr := p.run(add...); code != 0 {
		t.Fatalf("mcplay %s: exit %d, stderr %q", strings.Join(add, " "), code, stderr)
	}
	if code, _, stderr := p.run(startCall(t, page, file, false)...); code != 0 {
		t.Fatalf("after adding: exit %d, stderr %q", code, stderr)
	}
	if got, want := p.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("after adding it opened %v, want %v", got, want)
	}
	if got, want := p.modsOf("mcplay-shaders"), []string{"DistantHorizons.jar", "zoom.jar"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the everyday instance has the mods %v, want %v", got, want)
	}

	steps := section(t, page, "## Make the set")
	says(t, steps, "has a set for that version, or that its set for that version was replaced")
	last := -1
	for _, step := range []string{
		"`" + skill[1] + "` skill",
		"mcplay <pack> --try <file>",
		"mcplay add <pack> <file>",
		"mcplay <pack> ```",
		"(#send-it-to-the-other-macs)",
	} {
		at := strings.Index(steps, step)
		if at <= last {
			t.Errorf("the steps don't have %q after the step before it", step)
		}
		last = at
	}
}

func TestTheRunbookSendsTheSetToTheOtherMacs(t *testing.T) {
	// Read before launching, which changes the working folder.
	page := setRunbook(t, runbooktest.Pages(t))
	const heading = "## Send it to the other Macs"
	part, found := runbooktest.Section(page, heading)
	if !found {
		t.Fatalf("the page has no %q", heading)
	}
	says(t, section(t, page, heading), "each other Mac that plays the pack", "(setup-play-only-mac.md)")

	intro, _, _ := strings.Cut(page, "## Make the set\n")
	says(t, strings.Join(strings.Fields(intro), " "), "your own Mac may already have the set",
		`~/Library/Application\ Support/mcplay/packs/<pack>/<minecraft-version>.json`,
		"(#send-it-to-the-other-macs)")

	const file = "arrived.json"
	p := launching(t)
	p.server.running.Minecraft = "1.21.12"
	if code, _, stderr := p.run("shaders"); code != 1 || !strings.Contains(stderr, pack.Runbook) {
		t.Fatalf("a start without a set: exit %d, stderr %q", code, stderr)
	}
	p.writeSet(file, p.nextSet("1.21.12"))
	add := filledIn(addCall(t, part), "<pack>", "shaders", "<set-file>", file)
	if code, _, stderr := p.run(add...); code != 0 {
		t.Fatalf("mcplay %s: exit %d, stderr %q", strings.Join(add, " "), code, stderr)
	}
	if code, _, stderr := p.run(startCall(t, part, file, false)...); code != 0 {
		t.Fatalf("after adding: exit %d, stderr %q", code, stderr)
	}
	if got, want := p.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
	p.hasMods("mcplay-shaders", "DistantHorizons.jar", "zoom.jar")
}

func TestTheRunbookSaysWhatToDoWhenATryFails(t *testing.T) {
	part := section(t, setRunbook(t, runbooktest.Pages(t)), "## When the try fails")
	says(t, part, "Neither add nor send the set", "Tell the agent",
		"The try of the pack <pack> with the file <file> failed", "What happened", "<any message>",
		"proposes the next option", "Try the file it gives next in the same way",
		"message is about the proposed set itself", "don't fix or add the set",
		"takes the server's version of a mod that the server gives no version of",
		"Give the message to the agent")
	for _, call := range runbooktest.Calls(part, "mcplay") {
		if call[0] == "add" {
			t.Errorf("the part adds a set: %v", call)
		}
	}
}

func TestTheRunbookHasASetTriedBeforeARelease(t *testing.T) {
	// Read before launching, which changes the working folder.
	page := setRunbook(t, runbooktest.Pages(t))
	const file = "shaders.json"

	p := launching(t)
	p.writeSet(file, p.nextSet("1.21.12"))
	if code, _, stderr := p.run(startCall(t, page, file, true)...); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if got, want := p.opened(), []run.Command{aloneTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}

	p.quit()

	raw, found := runbooktest.Section(page, "## Before a release")
	if !found {
		t.Fatal("the page has no part on a release")
	}
	add := filledIn(addCall(t, raw), "<pack>", "shaders", "<file>", file)
	if code, _, stderr := p.run(add...); code != 0 {
		t.Fatalf("mcplay %s: exit %d, stderr %q", strings.Join(add, " "), code, stderr)
	}
	p.plays("shaders")
	p.hasMods("mcplay-shaders", "DistantHorizons.jar")
	p.quit()
	p.server.running.Minecraft = "1.21.12"
	p.plays("shaders")
	p.hasMods("mcplay-shaders", "DistantHorizons.jar", "zoom.jar")

	part := section(t, page, "## Before a release")
	says(t, part, "Answer no", "fails after the release", "Tell the agent", "It replaces the set")
	last := -1
	for _, step := range []string{
		"single-player world",
		"mcplay add <pack> <file>",
		"(#send-it-to-the-other-macs)",
		"[release](release.md)",
	} {
		at := strings.Index(part, step)
		if at <= last {
			t.Errorf("the part doesn't have %q after the step before it: %q", step, part)
		}
		last = at
	}
}

func TestTheRunbookHasNothingOfTheOldWay(t *testing.T) {
	page := setRunbook(t, runbooktest.Pages(t))
	for _, program := range []string{"git", "gh"} {
		if calls := runbooktest.Calls(page, program); len(calls) != 0 {
			t.Errorf("the page calls %s: %v", program, calls)
		}
	}
	// Joined, so words are found where the page wraps them.
	text := strings.ToLower(strings.Join(strings.Fields(page), " "))
	for _, old := range []string{"<branch>", "<infra-clone>", "pull request", "merge", "github",
		"older than starting settings", "unknown field"} {
		if strings.Contains(text, old) {
			t.Errorf("the page has %q", old)
		}
	}
}

func TestTheRunbookUsesMcplayForPacksSetsAndGames(t *testing.T) {
	page := setRunbook(t, runbooktest.Pages(t))

	// Joined, so a command is found where the page wraps it.
	text := strings.Join(strings.Fields(page), " ")
	allowed := strings.Count(text, "mcsctl release")
	if got := strings.Count(text, "mcsctl"); got != allowed {
		t.Errorf("the page mentions mcsctl %d times, and %d are `mcsctl release`", got, allowed)
	}

	const heading = "## Send it to the other Macs"
	if part := section(t, page, heading); strings.Contains(part, "mcsctl") {
		t.Errorf("%q mentions mcsctl: %q", heading, part)
	}
	raw, _ := runbooktest.Section(page, heading)
	want := [][]string{{"add", "<pack>", "<set-file>"}, {"<pack>"}}
	if got := runbooktest.Calls(raw, "mcplay"); !reflect.DeepEqual(got, want) {
		t.Errorf("%q calls mcplay %q, want %q", heading, got, want)
	}
}
