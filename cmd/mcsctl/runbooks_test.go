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

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/runbooktest"
)

func TestTheDocsUseOnlyWhatMcsctlHas(t *testing.T) {
	pages := runbooktest.Pages(t)
	var keys []string
	for _, s := range config.Settings() {
		keys = append(keys, s.Key)
	}
	namedSetting := regexp.MustCompile("`([^`]+)`\\s+setting\\b")

	for _, name := range slices.Sorted(maps.Keys(pages)) {
		t.Run(name, func(t *testing.T) {
			hasKey := func(key string) {
				if !strings.HasPrefix(key, "<") && !slices.Contains(keys, key) {
					t.Errorf("mcsctl has no setting %q", key)
				}
			}
			for _, call := range runbooktest.Calls(pages[name], "mcsctl") {
				code, help, _ := runOnEmpty(t, call[0], "--help")
				if code != 0 {
					t.Errorf("mcsctl has no command %q", call[0])
					continue
				}
				for _, flag := range runbooktest.UnknownFlags(call[1:], help) {
					t.Errorf("mcsctl %s has no flag %s", call[0], flag)
				}
				if len(call) > 2 && call[0] == "config" && call[1] == "set" {
					hasKey(call[2])
				}
			}
			for _, m := range namedSetting.FindAllStringSubmatch(pages[name], -1) {
				hasKey(m[1])
			}
		})
	}
}

const playOnlyRunbook = "setup-play-only-mac"

// installCall returns the page's one call of mcsctl install.
func installCall(t *testing.T, page string) []string {
	t.Helper()
	var found [][]string
	for _, words := range runbooktest.Calls(page, "mcsctl") {
		if len(words) > 1 && words[0] == "install" {
			found = append(found, words)
		}
	}
	if len(found) != 1 {
		t.Fatalf("the page has %d calls of mcsctl install with flags, want 1", len(found))
	}
	return found[0]
}

// setUpPlayOnly follows the page on a Mac with nothing set up, up to the game:
// its install, then, with Prism Launcher's folder there and no pack, its calls of
// add-set with a set's file and of launch. It returns the Mac and what the file
// holds.
func setUpPlayOnly(t *testing.T, page string) (o owner, text string) {
	t.Helper()
	args := filledIn(installCall(t, page), "<pack>", "light", "<game-address>", "play.example.com")
	o = newOwner(t)
	code, stdout, stderr := o.run(args...)
	if code != 0 || stderr != "" {
		t.Fatalf("mcsctl %s: exit %d, stdout %q, stderr %q", strings.Join(args, " "), code, stdout, stderr)
	}

	// A plain mcsctl launch is no call to runbooktest.Calls, so the steps' blocks
	// are read here.
	var calls [][]string
	for _, block := range runbooktest.Blocks(page, "## Set it up", "sh") {
		for line := range strings.Lines(block) {
			words := strings.Fields(line)
			if len(words) > 1 && words[0] == "mcsctl" && (words[1] == "add-set" || words[1] == "launch") {
				calls = append(calls, words[1:])
			}
		}
	}
	if len(calls) != 2 || calls[0][0] != "add-set" || calls[1][0] != "launch" {
		t.Fatalf("the steps call %v, want add-set and then launch", calls)
	}

	o.withPrism()
	o.server.running = pack.Running{Minecraft: "1.21.11", FabricLoader: "0.18.4"}
	file, text := sentFile(t)
	for _, call := range calls {
		args := filledIn(call, "<pack>", "light", "<set-file>", file)
		if code, _, stderr := o.run(args...); code != 0 {
			t.Fatalf("mcsctl %s: exit %d, stderr %q", strings.Join(args, " "), code, stderr)
		}
	}
	return o, text
}

func TestTheRunbookSetsUpAMacThatOnlyPlays(t *testing.T) {
	// Read before newOwner, which changes the working folder.
	page := runbooktest.Pages(t)[playOnlyRunbook]
	o, set := setUpPlayOnly(t, page)
	if len(o.server.watchLogs) != 0 {
		t.Error("the watch was set up")
	}
	o.showsPlayOnly("true")
	if got := o.read(filepath.Join(o.places.Packs, "light", "1.21.11.json")); got != set {
		t.Errorf("the pack light has the set %q, want the file's %q", got, set)
	}
	if got, want := o.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}

	// Joined, so a phrase is found where the page wraps it.
	text := strings.Join(strings.Fields(page), " ")
	launch := strings.Index(text, "mcsctl launch")
	if launch < 0 {
		t.Fatal("the page has no call of mcsctl launch")
	}
	for _, step := range []string{"Install Prism Launcher", "signs in to Microsoft in it with their own Microsoft account"} {
		if !strings.Contains(text[:launch], step) {
			t.Errorf("the page doesn't have %q before mcsctl launch", step)
		}
	}
	says(t, section(t, page, "## Set it up"),
		"On your own Mac, get the pack's file",
		"`~/Library/Application Support/mcsctl/packs/<pack>/<minecraft-version>.json`",
		"Finder hides that Library folder",
		"(client-packs.md)",
		"the server has to be up")
}

func TestTheRunbookAddsALaterVersionsSetToAMacThatOnlyPlays(t *testing.T) {
	// Read before newOwner, which changes the working folder.
	page := runbooktest.Pages(t)[playOnlyRunbook]
	const heading = "## When the server moves to a new Minecraft version"
	part, found := runbooktest.Section(page, heading)
	if !found {
		t.Fatalf("the page has no %q", heading)
	}
	says(t, section(t, page, heading), "(client-packs.md)", "stays on the Mac")

	o, older := setUpPlayOnly(t, page)
	o.quit()
	o.server.running.Minecraft = "1.21.12"
	const file = "newer.json"
	o.writeSet(file, pack.Set{Minecraft: "1.21.12"})
	add := filledIn(addSetCall(t, part), "<pack>", "light", "<set-file>", file)
	if code, _, stderr := o.run(add...); code != 0 {
		t.Fatalf("mcsctl %s: exit %d, stderr %q", strings.Join(add, " "), code, stderr)
	}
	if code, _, stderr := o.run("launch"); code != 0 {
		t.Fatalf("launch: exit %d, stderr %q", code, stderr)
	}
	if got, want := o.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
	if got := o.memoryOf("light").Minecraft; got != "1.21.12" {
		t.Errorf("the instance plays Minecraft %q, want 1.21.12", got)
	}
	if got := o.read(filepath.Join(o.places.Packs, "light", "1.21.11.json")); got != older {
		t.Errorf("the older set is now %q, want %q", got, older)
	}
}

func TestTheRunbookPutsNothingOfTheOwnersOnTheMac(t *testing.T) {
	page := runbooktest.Pages(t)[playOnlyRunbook]
	allowed := map[string]bool{config.PlayOnlyKey: true, "game-memory": true}
	for _, s := range config.Settings() {
		if s.ToPlay {
			allowed[s.Key] = true
		}
	}
	for _, word := range installCall(t, page) {
		if flag, ok := strings.CutPrefix(word, "--"); ok {
			if key, _, _ := strings.Cut(flag, "="); !allowed[key] {
				t.Errorf("the install call gives %s, which only the owner's commands need", word)
			}
		}
	}
	for _, program := range []string{"sops", "age-keygen", "restic", "git", "ssh", "ssh-keygen", "ssh-add"} {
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
		"`play-only` as `true`",
		"`ssh-name` and `infra-clone` as `(not set)`", "no clone of the infra repo",
		"xcode-select -p", "put no git there",
		"ls ~/.ssh", "no ssh access to the host and no key to the infra repo", "put none there",
		"mcsctl.watch.plist", "no hourly job",
		"doco-cd-api-key", "no Doco-CD key",
		"sops/age/keys.txt", "no age key")
}

// setRunbook returns the page that a launch names when it has no set to use.
func setRunbook(t *testing.T, pages map[string]string) string {
	t.Helper()
	file, _, _ := strings.Cut(pack.Runbook, " ")
	page, ok := pages[strings.TrimSuffix(path.Base(file), ".md")]
	if !ok {
		t.Fatalf("there is no %s", file)
	}
	return page
}

// addSetCall returns the words of the page's call of mcsctl add-set.
func addSetCall(t *testing.T, page string) []string {
	t.Helper()
	for _, words := range runbooktest.Calls(page, "mcsctl") {
		if len(words) > 1 && words[0] == "add-set" {
			return words
		}
	}
	t.Fatal("the page has no call of mcsctl add-set")
	return nil
}

// launchCall returns the words of the page's call of mcsctl launch that names a
// pack, with --try or without it, filled in for the pack shaders and file.
func launchCall(t *testing.T, page, file string, try bool) []string {
	t.Helper()
	for _, words := range runbooktest.Calls(page, "mcsctl") {
		if len(words) > 1 && words[0] == "launch" && slices.Contains(words, "--try") == try {
			return filledIn(words, "<pack>", "shaders", "<file>", file)
		}
	}
	t.Fatalf("the page has no call of mcsctl launch with a pack, --try %v", try)
	return nil
}

func TestTheRunbookLeadsFromAMissingSetToTheGame(t *testing.T) {
	// Read before launching, which changes the working folder.
	pages := runbooktest.Pages(t)
	page := setRunbook(t, pages)
	const file = "shaders.json"

	o := launching(t)
	o.server.running.Minecraft = "1.21.12"
	code, _, stderr := o.run("launch", "shaders")
	if code != 1 || !strings.Contains(stderr, pack.Runbook) {
		t.Fatalf("a launch without a set: exit %d, stderr %q", code, stderr)
	}

	skill := regexp.MustCompile("`([a-z-]+)` skill").FindStringSubmatch(page)
	if skill == nil {
		t.Fatal("the page names no skill")
	}
	says(t, pages["skills/"+skill[1]+"/SKILL"], "name: "+skill[1]+"\n")

	set := o.nextSet("1.21.12")
	o.writeSet(file, set)
	if code, _, stderr := o.run(launchCall(t, page, file, true)...); code != 0 {
		t.Fatalf("the try: exit %d, stderr %q", code, stderr)
	}
	if got, want := o.opened(), []run.Command{joiningTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("the try opened %v, want %v", got, want)
	}
	o.quit()

	part, found := runbooktest.Section(page, "## Make the set")
	if !found {
		t.Fatal("the page has no steps to make the set")
	}
	add := filledIn(addSetCall(t, part), "<pack>", "shaders", "<file>", file)
	if code, _, stderr := o.run(add...); code != 0 {
		t.Fatalf("mcsctl %s: exit %d, stderr %q", strings.Join(add, " "), code, stderr)
	}
	if code, _, stderr := o.run(launchCall(t, page, file, false)...); code != 0 {
		t.Fatalf("after adding: exit %d, stderr %q", code, stderr)
	}
	if got, want := o.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("after adding it opened %v, want %v", got, want)
	}
	if got, want := o.modsOf("mcsctl-shaders"), []string{"DistantHorizons.jar", "zoom.jar"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the everyday instance has the mods %v, want %v", got, want)
	}

	steps := section(t, page, "## Make the set")
	says(t, steps, "has a set for that version, or that its set for that version was replaced")
	last := -1
	for _, step := range []string{
		"`" + skill[1] + "` skill",
		"mcsctl launch <pack> --try <file>",
		"mcsctl add-set <pack> <file>",
		"mcsctl launch <pack> ```",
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
		`~/Library/Application\ Support/mcsctl/packs/<pack>/<minecraft-version>.json`,
		"(#send-it-to-the-other-macs)")

	const file = "arrived.json"
	o := launching(t)
	o.server.running.Minecraft = "1.21.12"
	if code, _, stderr := o.run("launch", "shaders"); code != 1 || !strings.Contains(stderr, pack.Runbook) {
		t.Fatalf("a launch without a set: exit %d, stderr %q", code, stderr)
	}
	o.writeSet(file, o.nextSet("1.21.12"))
	add := filledIn(addSetCall(t, part), "<pack>", "shaders", "<set-file>", file)
	if code, _, stderr := o.run(add...); code != 0 {
		t.Fatalf("mcsctl %s: exit %d, stderr %q", strings.Join(add, " "), code, stderr)
	}
	if code, _, stderr := o.run(launchCall(t, part, file, false)...); code != 0 {
		t.Fatalf("after adding: exit %d, stderr %q", code, stderr)
	}
	if got, want := o.opened(), []run.Command{joining("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
	o.hasMods("mcsctl-shaders", "DistantHorizons.jar", "zoom.jar")
}

func TestTheRunbookSaysWhatToDoWhenATryFails(t *testing.T) {
	part := section(t, setRunbook(t, runbooktest.Pages(t)), "## When the try fails")
	says(t, part, "Neither add nor send the set", "Tell the agent",
		"The try of the pack <pack> with the file <file> failed", "What happened", "<any message>",
		"proposes the next option", "Try the file it gives next in the same way",
		"message is about the proposed set itself", "don't fix or add the set",
		"takes the server's version of a mod that the server gives no version of",
		"Give the message to the agent")
	for _, call := range runbooktest.Calls(part, "mcsctl") {
		if call[0] == "add-set" {
			t.Errorf("the part adds a set: %v", call)
		}
	}
}

func TestTheRunbookHasASetTriedBeforeARelease(t *testing.T) {
	// Read before launching, which changes the working folder.
	page := setRunbook(t, runbooktest.Pages(t))
	const file = "shaders.json"

	o := launching(t)
	o.writeSet(file, o.nextSet("1.21.12"))
	if code, _, stderr := o.run(launchCall(t, page, file, true)...); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if got, want := o.opened(), []run.Command{aloneTry("shaders")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}

	o.quit()

	raw, found := runbooktest.Section(page, "## Before a release")
	if !found {
		t.Fatal("the page has no part on a release")
	}
	add := filledIn(addSetCall(t, raw), "<pack>", "shaders", "<file>", file)
	if code, _, stderr := o.run(add...); code != 0 {
		t.Fatalf("mcsctl %s: exit %d, stderr %q", strings.Join(add, " "), code, stderr)
	}
	o.plays("shaders")
	o.hasMods("mcsctl-shaders", "DistantHorizons.jar")
	o.quit()
	o.server.running.Minecraft = "1.21.12"
	o.plays("shaders")
	o.hasMods("mcsctl-shaders", "DistantHorizons.jar", "zoom.jar")

	part := section(t, page, "## Before a release")
	says(t, part, "Answer no", "fails after the release", "Tell the agent", "It replaces the set")
	last := -1
	for _, step := range []string{
		"single-player world",
		"mcsctl add-set <pack> <file>",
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
	for _, old := range []string{"<branch>", "<infra-clone>", "pull request", "merge", "github"} {
		if strings.Contains(text, old) {
			t.Errorf("the page has %q", old)
		}
	}
}
