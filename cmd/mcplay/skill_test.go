package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/runbooktest"
)

const skillPage = "skills/propose-set/SKILL"

// setsFile is the path that the skill page gives the file of a set.
var setsFile = regexp.MustCompile("`~/([^`]*<pack>-<minecraft-version>\\.json)`")

// handedOver writes set where the skill page puts the file of a set of pack, with
// number after its name, and returns the full path.
func (p player) handedOver(page, pack, number string, set pack.Set) string {
	p.t.Helper()
	found := setsFile.FindStringSubmatch(page)
	if found == nil {
		p.t.Fatal("the page gives no path for the set's file")
	}
	path := strings.NewReplacer("<pack>", pack, "<minecraft-version>", set.Minecraft, ".json", number+".json").Replace(found[1])
	file := filepath.Join(os.Getenv("HOME"), path)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		p.t.Fatal(err)
	}
	p.writeSet(file, set)
	return file
}

// pasted runs the skill page's command to try a set, filled in with pack and
// file, from another folder, and checks that the try of the set starts.
func (p player) pasted(page, pack, file string, mods ...string) {
	p.t.Helper()
	const block = "```sh\nmcplay <pack> --try <file>\n```"
	var calls [][]string
	for _, call := range runbooktest.Calls(page, "mcplay") {
		if slices.Contains(call, "--try") {
			calls = append(calls, call)
		}
	}
	if !strings.Contains(page, block) || len(calls) != 1 {
		p.t.Fatalf("the page's one command to try a set isn't in a block of its own: %q", calls)
	}
	p.t.Chdir(p.t.TempDir())
	args := filledIn(calls[0], "<pack>", pack, "<file>", file)
	if code, _, stderr := p.run(args...); code != 0 {
		p.t.Fatalf("mcplay %s: exit %d, stderr %q", strings.Join(args, " "), code, stderr)
	}
	if got := p.modsOf("try-mcplay-" + pack); !reflect.DeepEqual(got, mods) {
		p.t.Errorf("the try has the mods %v, want %v", got, mods)
	}
	if got, want := p.opened(), []run.Command{joiningTry(pack)}; !reflect.DeepEqual(got, want) {
		p.t.Errorf("opened %v, want %v", got, want)
	}
}

// packsNow returns the content of every file in the Mac's packs folder, by its
// path.
func (p player) packsNow() map[string]string {
	p.t.Helper()
	found := map[string]string{}
	packs := os.DirFS(p.places.Packs)
	err := fs.WalkDir(packs, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(packs, path)
		found[path] = string(data)
		return err
	})
	if err != nil {
		p.t.Fatal(err)
	}
	return found
}

func TestASetForANewMinecraftVersion(t *testing.T) {
	// Read before launching, which changes the working folder.
	skill := runbooktest.Pages(t)[skillPage]

	found := setsFile.FindStringSubmatch(skill)
	if found == nil {
		t.Fatal("the page gives no path under ~ for the set's file")
	}
	if strings.HasPrefix(found[1], "Library/Application Support/mcplay/") {
		t.Errorf("the set's file is among mcplay's own: %s", found[1])
	}
	says(t, section(t, skill, "### Where to start"), "`"+placesNamed(t).set+"`", "Only read them")
	says(t, section(t, skill, "## Hand over the file"), "make the folder if it isn't there", "add a number", "Never write over a file")

	if calls := runbooktest.Calls(skill, "gh"); len(calls) != 0 {
		t.Errorf("the page calls gh: %q", calls)
	}
	git := runbooktest.Calls(skill, "git")
	if len(git) == 0 {
		t.Error("the page has no call of git")
	}
	for _, call := range git {
		words := call
		if len(words) > 2 && words[0] == "-C" {
			words = words[2:]
		}
		reads := len(words) > 0 && (words[0] == "fetch" || words[0] == "show") ||
			len(words) > 1 && words[0] == "remote" && words[1] == "set-head"
		if !reads {
			t.Errorf("the page calls git with %q, which doesn't only read or fetch", call)
		}
	}

	p := launching(t)
	p.server.running.Minecraft = "1.21.12"
	before := p.packsNow()
	file := p.handedOver(skill, "shaders", "", p.nextSet("1.21.12"))
	if code, _, stderr := p.run("shaders", "--try", file); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if got := p.packsNow(); !reflect.DeepEqual(got, before) {
		t.Errorf("the packs folder is now %v, want %v", got, before)
	}
}

func TestTheOwnerReadsTheReply(t *testing.T) {
	skill := runbooktest.Pages(t)[skillPage]
	says(t, section(t, skill, "## Reply to the owner"),
		"where the file is", "why you picked each version", "which are the server's",
		"weakest pairings", "what to try first if one fails", "what is left out, and why",
		"the command to try the set")
}

func TestTheCommandWorksAsPasted(t *testing.T) {
	// Read before launching, which changes the working folder.
	skill := runbooktest.Pages(t)[skillPage]
	says(t, section(t, skill, "## Reply to the owner"), "full path", "Quote a name or a path")

	p := launching(t)
	file := p.handedOver(skill, "shaders", "", p.nextSet("1.21.11"))
	p.pasted(skill, "shaders", file, "DistantHorizons.jar", "zoom.jar")
}

func TestANewPack(t *testing.T) {
	// Read before launching, which changes the working folder.
	skill := runbooktest.Pages(t)[skillPage]
	says(t, section(t, skill, "### Where to start"), "no sets yet", "the owner says what it should have")

	p := launching(t)
	before := p.packsNow()
	file := p.handedOver(skill, "cozy", "", p.nextSet("1.21.11"))
	p.pasted(skill, "cozy", file, "DistantHorizons.jar", "zoom.jar")
	if got := p.packsNow(); !reflect.DeepEqual(got, before) {
		t.Errorf("the packs folder is now %v, want %v", got, before)
	}
}

func TestASetThatFailedItsTry(t *testing.T) {
	// Read before launching, which changes the working folder.
	skill := runbooktest.Pages(t)[skillPage]
	says(t, section(t, skill, "## Propose the next option"),
		"a new file", "leave the failed one", "the command for the new file",
		"what changed since the last try, and why", "[What to check](#what-to-check)")

	named := placesNamed(t)
	everyday, trying := named.everyday, named.trying
	// The game folder has the dotted name only when a folder of that name is there.
	plain := filepath.Base(everyday.GameFolder())
	if err := os.MkdirAll(filepath.Join(everyday.Folder, ".minecraft"), 0o700); err != nil {
		t.Fatal(err)
	}
	dotted := filepath.Base(everyday.GameFolder())
	says(t, section(t, skill, "### What to check"),
		"`"+filepath.Base(everyday.Folder)+"`", "`"+filepath.Base(trying.Folder)+"`",
		"`"+plain+"`", "`"+dotted+"`", "`crash-reports`", "`logs/latest.log`")

	p := launching(t)
	set := p.nextSet("1.21.11")
	failed := p.handedOver(skill, "shaders", "", set)
	p.pasted(skill, "shaders", failed, "DistantHorizons.jar", "zoom.jar")
	p.quit()

	set.Items = set.Items[:1]
	next := p.handedOver(skill, "shaders", "-2", set)
	p.pasted(skill, "shaders", next, "DistantHorizons.jar")
}

func TestTheSkillPutsInTheSettingsAMacNeeds(t *testing.T) {
	// Read before launching, which changes the working folder.
	skill := runbooktest.Pages(t)[skillPage]
	says(t, section(t, skill, "### Starting settings"),
		"settings that a Mac needs", "`startingSettings` only when it is needed")
	says(t, section(t, skill, "## Reply to the owner"), "each starting setting, and why a Mac needs it")

	p := launching(t)
	set := p.nextSet("1.21.11")
	setting := pack.Setting{Path: "made-up/mod.toml", Text: "on = true\n"}
	set.StartingSettings = []pack.Setting{setting}
	file := p.handedOver(skill, "cozy", "", set)
	p.pasted(skill, "cozy", file, "DistantHorizons.jar", "zoom.jar")
	trying, err := prism.Launcher{Folder: p.prismFolder()}.TryInstance("cozy")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.read(filepath.Join(trying.GameFolder(), "config", setting.Path)); got != setting.Text {
		t.Errorf("the game has the setting %q, want %q", got, setting.Text)
	}
}

func TestTheSkillLeavesStartingAndKeepingToTheOwner(t *testing.T) {
	skill := runbooktest.Pages(t)[skillPage]
	says(t, section(t, skill, "## Rules"), "Run none of what starts a game, keeps a set or changes the server",
		"`mcplay`", "`mcplay add`", "`mcsctl release`")

	rules, _ := runbooktest.Section(skill, "## Rules")
	if got, want := runbooktest.Calls(rules, "mcplay"), [][]string{{"add"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the rules call mcplay %q, want %q", got, want)
	}
	want := [][]string{{"add"}, {"<pack>", "--try", "<file>"}}
	if got := runbooktest.Calls(skill, "mcplay"); !reflect.DeepEqual(got, want) {
		t.Errorf("the page calls mcplay %q, want %q", got, want)
	}

	text := strings.Join(strings.Fields(skill), " ")
	allowed := strings.Count(text, "`mcsctl config`") + strings.Count(text, "`mcsctl release`")
	if got := strings.Count(text, "mcsctl"); got != allowed {
		t.Errorf("the page mentions mcsctl %d times, and %d are `mcsctl config` or `mcsctl release`", got, allowed)
	}
}

func TestTheSkillLeavesOutOnlyWhatIsNotOutYet(t *testing.T) {
	skill := runbooktest.Pages(t)[skillPage]
	says(t, section(t, skill, "### What isn't out yet"),
		"goes in `leftOut` with the reason", "everything else is still proposed",
		"Look again at what the current set left out")
	says(t, section(t, skill, "## Reply to the owner"), "what is left out, and why")
}
