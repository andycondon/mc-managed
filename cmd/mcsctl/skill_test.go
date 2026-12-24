package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/runbooktest"
)

const skillPage = "skills/propose-set/SKILL"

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

// says fails the test when text lacks one of words.
func says(t *testing.T, text string, words ...string) {
	t.Helper()
	for _, w := range words {
		if !strings.Contains(text, w) {
			t.Errorf("nothing says %q in %q", w, text)
		}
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

// setsFile is the path that the skill page gives the file of a set.
var setsFile = regexp.MustCompile("`~/([^`]*<pack>-<minecraft-version>\\.json)`")

// handedOver writes set where the skill page puts the file of a set of pack, with
// number after its name, and returns the full path.
func (o owner) handedOver(page, pack, number string, set pack.Set) string {
	o.t.Helper()
	found := setsFile.FindStringSubmatch(page)
	if found == nil {
		o.t.Fatal("the page gives no path for the set's file")
	}
	path := strings.NewReplacer("<pack>", pack, "<minecraft-version>", set.Minecraft, ".json", number+".json").Replace(found[1])
	file := filepath.Join(os.Getenv("HOME"), path)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		o.t.Fatal(err)
	}
	o.writeSet(file, set)
	return file
}

// pasted runs the skill page's command to try a set, filled in with pack and
// file, from another folder, and checks that the try of the set starts.
func (o owner) pasted(page, pack, file string, mods ...string) {
	o.t.Helper()
	const block = "```sh\nmcsctl launch <pack> --try <file>\n```"
	var calls [][]string
	for _, call := range runbooktest.Calls(page, "mcsctl") {
		if len(call) > 0 && call[0] == "launch" {
			calls = append(calls, call)
		}
	}
	if !strings.Contains(page, block) || len(calls) != 1 {
		o.t.Fatalf("the page's one launch command isn't in a block of its own: %q", calls)
	}
	o.t.Chdir(o.t.TempDir())
	args := filledIn(calls[0], "<pack>", pack, "<file>", file)
	if code, _, stderr := o.run(args...); code != 0 {
		o.t.Fatalf("mcsctl %s: exit %d, stderr %q", strings.Join(args, " "), code, stderr)
	}
	if got := o.modsOf("try-mcsctl-" + pack); !reflect.DeepEqual(got, mods) {
		o.t.Errorf("the try has the mods %v, want %v", got, mods)
	}
	if got, want := o.opened(), []run.Command{joiningTry(pack)}; !reflect.DeepEqual(got, want) {
		o.t.Errorf("opened %v, want %v", got, want)
	}
}

// packsNow returns the content of every file in the Mac's packs folder, by its
// path.
func (o owner) packsNow() map[string]string {
	o.t.Helper()
	found := map[string]string{}
	packs := os.DirFS(o.places.Packs)
	err := fs.WalkDir(packs, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(packs, path)
		found[path] = string(data)
		return err
	})
	if err != nil {
		o.t.Fatal(err)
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
	if strings.HasPrefix(found[1], "Library/Application Support/mcsctl/") {
		t.Errorf("the set's file is among mcsctl's own: %s", found[1])
	}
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

	o := launching(t)
	o.server.running.Minecraft = "1.21.12"
	before := o.packsNow()
	file := o.handedOver(skill, "shaders", "", o.nextSet("1.21.12"))
	if code, _, stderr := o.run("launch", "shaders", "--try", file); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if got := o.packsNow(); !reflect.DeepEqual(got, before) {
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

	o := launching(t)
	file := o.handedOver(skill, "shaders", "", o.nextSet("1.21.11"))
	o.pasted(skill, "shaders", file, "DistantHorizons.jar", "zoom.jar")
}

func TestANewPack(t *testing.T) {
	// Read before launching, which changes the working folder.
	skill := runbooktest.Pages(t)[skillPage]
	says(t, section(t, skill, "### Where to start"), "no sets yet", "the owner says what it should have")

	o := launching(t)
	before := o.packsNow()
	file := o.handedOver(skill, "cozy", "", o.nextSet("1.21.11"))
	o.pasted(skill, "cozy", file, "DistantHorizons.jar", "zoom.jar")
	if got := o.packsNow(); !reflect.DeepEqual(got, before) {
		t.Errorf("the packs folder is now %v, want %v", got, before)
	}
}

func TestASetThatFailedItsTry(t *testing.T) {
	// Read before launching, which changes the working folder.
	skill := runbooktest.Pages(t)[skillPage]
	says(t, section(t, skill, "## Propose the next option"),
		"a new file", "leave the failed one", "the command for the new file",
		"what changed since the last try, and why")

	o := launching(t)
	set := o.nextSet("1.21.11")
	failed := o.handedOver(skill, "shaders", "", set)
	o.pasted(skill, "shaders", failed, "DistantHorizons.jar", "zoom.jar")
	o.quit()

	set.Items = set.Items[:1]
	next := o.handedOver(skill, "shaders", "-2", set)
	o.pasted(skill, "shaders", next, "DistantHorizons.jar")
}

func TestTheSkillLeavesOutOnlyWhatIsNotOutYet(t *testing.T) {
	skill := runbooktest.Pages(t)[skillPage]
	says(t, section(t, skill, "### What isn't out yet"),
		"goes in `leftOut` with the reason", "everything else is still proposed",
		"Look again at what the current set left out")
	says(t, section(t, skill, "## Reply to the owner"), "what is left out, and why")
}
