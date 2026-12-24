package test

import (
	"cmp"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/andycondon/mc-managed/internal/runbooktest"
)

// docs returns every .md file of the repo, by its path from the root, outside
// folders that start with a dot, and every one in .claude/skills.
func docs(t *testing.T) []string {
	t.Helper()
	var found []string
	for _, top := range []string{root, filepath.Join(root, ".claude", "skills")} {
		err := filepath.WalkDir(top, func(p string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && p != top && strings.HasPrefix(entry.Name(), ".") {
				return fs.SkipDir
			}
			if !entry.IsDir() && filepath.Ext(p) == ".md" {
				name, err := filepath.Rel(root, p)
				if err != nil {
					return err
				}
				found = append(found, filepath.ToSlash(name))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return found
}

var (
	heading = regexp.MustCompile(`^#{1,6}\s+(.*)`)
	link    = regexp.MustCompile(`\[[^\]]*\]\(([^)\s]+)\)`)
)

// anchor is the name GitHub gives a heading: small letters, punctuation dropped
// and spaces to -.
func anchor(title string) string {
	title = link.ReplaceAllStringFunc(title, func(l string) string {
		return l[1:strings.Index(l, "](")]
	})
	return strings.Map(func(r rune) rune {
		switch {
		case r == ' ':
			return '-'
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
			return unicode.ToLower(r)
		}
		return -1
	}, strings.TrimSpace(title))
}

func TestThereIsADesignPageOnEachSubject(t *testing.T) {
	for subject, file := range map[string]string{
		"the whole system":                  "README.md",
		"the host's compose project":        "host.md",
		"mcs-guard":                         "mcs-guard.md",
		"mcsctl":                            "mcsctl.md",
		"launch, packs and sets":            "launch.md",
		"deployment through the infra repo": "deployment.md",
	} {
		t.Run(subject, func(t *testing.T) {
			text(t, path.Join("docs", "design", file))
		})
	}
}

// oneLine is the text with each run of spaces and line breaks as one space.
func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// listed is an entry of a numbered list, with the indented lines that go on from it.
var listed = regexp.MustCompile(`(?m)^\d+\. .*(?:\n[ \t]+.*)*`)

func TestTheSummaryLeadsToLaunch(t *testing.T) {
	summary, _, _ := strings.Cut(text(t, "docs/design/README.md"), "\n## ")
	entries := listed.FindAllString(summary, -1)
	pages, err := filepath.Glob(filepath.Join(root, "docs", "design", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range pages {
		name := filepath.Base(page)
		mark := "](" + name + ")"
		if name == "README.md" {
			mark = "(this page)"
		}
		var found []string
		for _, entry := range entries {
			if strings.Contains(entry, mark) {
				found = append(found, oneLine(entry))
			}
		}
		if len(found) != 1 {
			t.Errorf("the summary lists %s %d times, not once", name, len(found))
			continue
		}
		if name != "launch.md" {
			continue
		}
		for _, want := range []string{"`mcplay`", "starts the game", "server's versions", "pack's mods", "joins the server"} {
			if !strings.Contains(found[0], want) {
				t.Errorf("the summary's entry for launch.md doesn't say %q: %s", want, found[0])
			}
		}
	}
}

func TestNoPageContradictsLaunch(t *testing.T) {
	for _, page := range []struct {
		file      string
		has, gone []string
	}{
		{
			file: "docs/design/README.md",
			has:  []string{"| Launch |", "doesn't show the host's warnings first", "commits nothing", "(infra repo: compose file)]", "(packs folder)]", `M -- "versions, when asked" --> L`, "as a player's game does", "files from Modrinth", "Prism Launcher", "joins the server", "runs on the host when the game starts"},
			gone: []string{"five pages", "compose file, packs"},
		},
		{
			file: "docs/design/deployment.md",
			has:  []string{"A commit that changes a host's folder is a deploy", "runs only on the owner's Mac"},
			gone: []string{"mcsctl.md#launch", "A commit is a deploy", "the repo's history is also the deploy history", "deploys nothing", "Change a pack's set", "pull request", "refuses a set"},
		},
		{
			file: "README.md",
			has:  []string{"`mcplay`", "starts your game", "Packs are files on each Mac", "`mcplay add` adds one", "goes by the packs on the owner's Mac"},
			gone: []string{"`packs` folder", "proposed, or were merged"},
		},
		{
			file: "docs/runbooks/setup-mac.md",
			has:  []string{"as it arrived on this Mac", "`~/Library/Application Support/mcplay/packs/<pack>/<minecraft-version>.json`"},
			gone: []string{"you merged", "git pull"},
		},
		{
			file: "docs/runbooks/setup-server.md",
			gone: []string{"`packs` folder", "proposed, or were merged"},
		},
		{
			file: "docs/runbooks/troubleshooting.md",
			has:  []string{"which goes on to the game starting and the other Macs", "from the agent", "send it to the other Macs"},
			gone: []string{"pull request", "merged"},
		},
	} {
		t.Run(page.file, func(t *testing.T) {
			got := oneLine(text(t, page.file))
			for _, want := range page.has {
				if !strings.Contains(got, want) {
					t.Errorf("%s doesn't say %q", page.file, want)
				}
			}
			for _, gone := range page.gone {
				if strings.Contains(got, gone) {
					t.Errorf("%s still says %q", page.file, gone)
				}
			}
		})
	}
}

var (
	sentenceEnd = regexp.MustCompile(`[.;!?](?:\s+|$)`)
	packOrSet   = regexp.MustCompile(`(?i)\b(?:packs?|sets?)\b`)
	review      = regexp.MustCompile(`(?i)\b(?:propos\w*|merg(?:e|es|ed|ing)|pull requests?|branch(?:es)?)\b`)
	packWord    = regexp.MustCompile(`(?i)\bpacks?\b`)
	launchOrTry = regexp.MustCompile(`(?i)\b(?:launch(?:es)?|try|tries)\b`)
	infraRepo   = regexp.MustCompile(`(?i)\binfra repo`)
	noInfraRepo = regexp.MustCompile(`(?i)\bno infra repo`)
	cloneOrFile = regexp.MustCompile(`(?i)\b(?:clone|compose file)s?\b`)

	mermaid   = regexp.MustCompile("(?ms)^```mermaid\n(.*?)^```")
	edgeLabel = regexp.MustCompile(`(--|-\.|==)\s*"[^"]*"`)
	node      = regexp.MustCompile(`(\w+)[\[({]+"?([^\])}"]*)"?[\])}]+`)
	edge      = regexp.MustCompile(`--|-\.-|==`)
	word      = regexp.MustCompile(`\w+`)
)

// infraEdges is each line of a diagram with an edge between the infra repo's
// node and the node of mcplay or of the packs folder.
func infraEdges(diagram string) []string {
	infra, mac := map[string]bool{}, map[string]bool{}
	var lines []string
	for _, line := range strings.Split(diagram, "\n") {
		line = edgeLabel.ReplaceAllString(line, "$1")
		for _, m := range node.FindAllStringSubmatch(line, -1) {
			infra[m[1]] = infra[m[1]] || strings.Contains(m[2], "infra repo")
			mac[m[1]] = mac[m[1]] || strings.Contains(m[2], "mcplay") || strings.Contains(m[2], "packs folder")
		}
		lines = append(lines, line)
	}
	var found []string
	for _, line := range lines {
		bare := node.ReplaceAllString(line, "$1")
		if !edge.MatchString(bare) {
			continue
		}
		ids := word.FindAllString(bare, -1)
		if slices.ContainsFunc(ids, func(id string) bool { return infra[id] }) &&
			slices.ContainsFunc(ids, func(id string) bool { return mac[id] }) {
			found = append(found, strings.TrimSpace(line))
		}
	}
	return found
}

// sentenceFaults is what a sentence of a page says that puts packs or a launch
// in the infra repo. A sentence that only denies it, with "no infra repo",
// passes. Any other that names the infra repo with a pack, set, launch or try is
// to be written as two sentences, so there is no exception for it.
func sentenceFaults(s string) []string {
	var faults []string
	if found := review.FindString(s); found != "" && packOrSet.MatchString(s) {
		faults = append(faults, fmt.Sprintf("says %q of a pack or set", found))
	}
	if found := infraRepo.FindString(noInfraRepo.ReplaceAllString(s, "")); found != "" {
		if with := cmp.Or(packOrSet.FindString(s), launchOrTry.FindString(s)); with != "" {
			faults = append(faults, fmt.Sprintf("names %q with %q", found, with))
		}
	}
	// "set" alone isn't enough here: a value is set in the compose file.
	if found := cloneOrFile.FindString(s); found != "" {
		if with := cmp.Or(packWord.FindString(s), launchOrTry.FindString(s)); with != "" {
			faults = append(faults, fmt.Sprintf("names %q with %q", found, with))
		}
	}
	return faults
}

func TestTheSentencesThatPutPacksInTheInfraRepo(t *testing.T) {
	for _, c := range []struct {
		sentence string
		caught   bool
	}{
		{"Packs are in the infra repo.", true},
		{"The infra repo holds each pack's sets.", true},
		{"A pack's sets are kept in the infra repo, one file for each Minecraft version.", true},
		{"`mcsctl launch` pulls the infra repo first.", true},
		{"A launch uses the versions in the compose file.", true},
		{"A try takes its mods from the clone.", true},
		{"A new set is proposed, then merged.", true},
		{"`mcsctl launch` asks the game what the server runs, and it reads no infra repo.", false},
		{"`mcsctl release` commits to the infra repo.", false},
		{"Each Mac keeps its packs in a `packs` folder.", false},
	} {
		t.Run(c.sentence, func(t *testing.T) {
			if faults := sentenceFaults(c.sentence); (len(faults) > 0) != c.caught {
				t.Errorf("caught = %t, want %t: %q", len(faults) > 0, c.caught, faults)
			}
		})
	}
	t.Run("a pack after a set, on the deployment page", func(t *testing.T) {
		if found := packWord.FindString("The set of a pack is a file in this repo."); found != "pack" {
			t.Errorf("found %q, want %q", found, "pack")
		}
	})
}

func TestNoPageSaysThatPacksAreInTheInfraRepo(t *testing.T) {
	for _, doc := range docs(t) {
		if !strings.HasPrefix(doc, "docs/design/") && doc != "docs/development.md" && doc != "README.md" {
			continue
		}
		t.Run(doc, func(t *testing.T) {
			page := text(t, doc)
			// The deployment page is about the infra repo, so it names no pack.
			if found := packWord.FindString(page); doc == "docs/design/deployment.md" && found != "" {
				t.Errorf("%s, about the infra repo, says %q", doc, found)
			}
			for line := range strings.Lines(page) {
				for _, s := range sentenceEnd.Split(strings.TrimSpace(line), -1) {
					for _, fault := range sentenceFaults(s) {
						t.Errorf("%s %s: %s", doc, fault, s)
					}
				}
			}
			for _, diagram := range mermaid.FindAllStringSubmatch(page, -1) {
				for _, m := range node.FindAllStringSubmatch(diagram[1], -1) {
					if strings.Contains(m[2], "infra repo") && strings.Contains(m[2], "pack") {
						t.Errorf("%s has an infra repo node that says %q", doc, m[2])
					}
				}
				for _, line := range infraEdges(diagram[1]) {
					t.Errorf("%s joins the infra repo to a Mac's launch or packs: %s", doc, line)
				}
			}
		})
	}
}

func TestTheDocsLinksWork(t *testing.T) {
	for _, doc := range docs(t) {
		t.Run(doc, func(t *testing.T) {
			for _, line := range strings.Split(runbooktest.Unfenced(text(t, doc)), "\n") {
				for _, m := range link.FindAllStringSubmatch(line, -1) {
					if strings.Contains(m[1], ":") {
						continue // a web address
					}
					file, part, hasPart := strings.Cut(m[1], "#")
					target := doc
					if file != "" {
						target = path.Join(path.Dir(doc), file)
					}
					// text fails the test when there is no such file.
					page := text(t, target)
					if hasPart && !slices.ContainsFunc(strings.Split(runbooktest.Unfenced(page), "\n"), func(l string) bool {
						h := heading.FindStringSubmatch(l)
						return h != nil && anchor(h[1]) == part
					}) {
						t.Errorf("%s links to %s, and %s has no such heading", doc, m[1], target)
					}
				}
			}
		})
	}
}

func TestTheReadmeLeadsToEveryDoc(t *testing.T) {
	readme := text(t, "README.md")
	for _, program := range []string{"`mcs-guard`", "`mcsctl`", "`mcplay`"} {
		if !strings.Contains(readme, program) {
			t.Errorf("README.md doesn't name %s", program)
		}
	}
	linked := map[string]bool{}
	for _, m := range link.FindAllStringSubmatch(readme, -1) {
		linked[m[1]] = true
	}
	for _, doc := range docs(t) {
		if (strings.HasPrefix(doc, "docs/design/") || strings.HasPrefix(doc, "docs/runbooks/") ||
			doc == "docs/development.md") && !linked[doc] {
			t.Errorf("README.md has no link to %s", doc)
		}
	}
}

func TestTheSummarySaysWhoEachProgramIsFor(t *testing.T) {
	summary, _, _ := strings.Cut(text(t, "docs/design/README.md"), "\n## ")
	for _, program := range []struct {
		entry string
		says  []string
	}{
		{"- **`mcs-guard`**", []string{"runs on the host"}},
		{"- **`mcsctl`**", []string{"runs on the owner's Mac"}},
		{"- **[`mcplay`](launch.md)**", []string{"runs on any Mac that plays", "the owner's", "a Mac that only plays"}},
	} {
		t.Run(program.entry, func(t *testing.T) {
			_, entry, found := strings.Cut(summary, "\n"+program.entry)
			if !found {
				t.Fatalf("the summary's list of programs has no %s", program.entry)
			}
			entry, _, _ = strings.Cut(entry, "\n")
			for _, want := range program.says {
				if !strings.Contains(entry, want) {
					t.Errorf("the summary's %s doesn't say %q: %s", program.entry, want, entry)
				}
			}
		})
	}
}

var (
	linkText = regexp.MustCompile(`\[([^\]]*)\]\([^)\s]+\)`)
	// launcherClaims are what a sentence says to give mcsctl the launcher, read
	// without its links' addresses, backticks and asterisks.
	launcherClaims = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bmcsctl (?:(?:also|then|can|will) )?launch(?:es|ed)?\b`),
		regexp.MustCompile(`(?i)\bmcsctl (?:(?:also|then|can|will) )?(?:starts?|started|made|makes?|opens?) (?:(?:a|the|your|each|its|their) )?(?:(?:player|pack)'s )?(?:game|Minecraft|instance)\b`),
		regexp.MustCompile(`(?i)\b(?:games?|instances?) (?:that )?(?:mcsctl (?:made|makes|started|starts)|(?:made|started|launched) by mcsctl)\b`),
		regexp.MustCompile(`(?i)\bmcsctl (?:(?:also|then|can|will) )?(?:keeps?|adds?|installs?) (?:(?:a|the|your|each|its|their) )?(?:(?:player|pack)'s )?(?:packs?|sets?)\b`),
		regexp.MustCompile(`(?i)\bmcsctl\b.*\b(?:only (?:to|for) play(?:ing)?|to only play|for playing only)\b`),
		regexp.MustCompile(`(?i)\bmcsctl add-set\b|--play-only\b|\bplay-only (?:setting|mode|flag)\b|\bconfig set play-only\b|^\| play-only \|`),
		regexp.MustCompile(`^\| Launch \|.*\bmcsctl\b`),
		regexp.MustCompile(`(?i)\bmcsctl (?:(?:also|then|can|will) )?runs? (?:(?:also|too) )?on (?:(?:a|any|the|each|every|all|your) )?macs? that (?:only |just )?plays?\b`),
		regexp.MustCompile(`(?i)\bmcsctl/packs/`),
	}
)

// givesLauncher reports whether a sentence says that mcsctl starts a player's
// game, keeps packs, runs on a Mac that plays or can be set up only to play, or
// names what did that, the folder of its packs included.
func givesLauncher(sentence string) bool {
	bare := strings.NewReplacer("`", "", "*", "").Replace(linkText.ReplaceAllString(sentence, "$1"))
	return slices.ContainsFunc(launcherClaims, func(claim *regexp.Regexp) bool { return claim.MatchString(bare) })
}

func TestNoPageGivesMcsctlTheLauncher(t *testing.T) {
	t.Run("the rule", func(t *testing.T) {
		for _, c := range []struct {
			sentence string
			caught   bool
		}{
			{"`mcsctl` starts your game and joins the server.", true},
			{"**`mcsctl`** launches a pack.", true},
			{"A game that `mcsctl` made isn't changed.", true},
			{"`mcsctl` keeps each pack in a folder.", true},
			{"`mcsctl` also adds a set.", true},
			{"On a player's Mac, `mcsctl` can be set up only to play.", true},
			{"Run `mcsctl launch` to play.", true},
			{"`mcsctl add-set` adds one.", true},
			{"`mcsctl install --play-only` skips the server's settings.", true},
			{"| Launch | starts the game | `mcsctl` |", true},
			{"`mcsctl` also runs on Macs that only play", true},
			{"`mcsctl` runs on a Mac that only plays.", true},
			{"A pack's set is in `~/Library/Application Support/mcsctl/packs/<pack>/<minecraft-version>.json`.", true},
			{"A Mac that only plays, such as a player's, has no `mcsctl`.", false},
			{"`mcsctl` runs on the owner's Mac.", false},
			{"A pack's set is in `~/Library/Application Support/mcplay/packs/<pack>/<minecraft-version>.json`.", false},
			{"`mcsctl` waits for the game to be up.", false},
			{"`mcsctl release` reads `mcplay`'s packs on this Mac.", false},
			{"Playing is done with `mcplay`, not with `mcsctl`.", false},
			{"`mcsctl` starts them through Doco-CD's API.", false},
			{"`mcsctl` keeps a second copy of the backups.", false},
			{"A Mac with no `mcsctl` follows [Set up a Mac that only plays](../runbooks/setup-play-only-mac.md)", false},
		} {
			t.Run(c.sentence, func(t *testing.T) {
				if got := givesLauncher(c.sentence); got != c.caught {
					t.Errorf("caught = %t, want %t", got, c.caught)
				}
			})
		}
	})
	for _, doc := range docs(t) {
		if !strings.HasPrefix(doc, "docs/design/") && doc != "docs/development.md" && doc != "README.md" {
			continue
		}
		t.Run(doc, func(t *testing.T) {
			for line := range strings.Lines(text(t, doc)) {
				for _, s := range sentenceEnd.Split(strings.TrimSpace(line), -1) {
					if givesLauncher(s) {
						t.Errorf("%s gives mcsctl the launcher: %s", doc, s)
					}
				}
			}
		})
	}
}

func TestTheDiagramShowsMcplayAsItsOwnProgram(t *testing.T) {
	ids := map[string]string{} // a node's id, by its label
	var onThePlayingMac []string
	var toPrism [][]string
	for _, diagram := range mermaid.FindAllStringSubmatch(text(t, "docs/design/README.md"), -1) {
		playing := false
		for _, line := range strings.Split(diagram[1], "\n") {
			line = edgeLabel.ReplaceAllString(line, "$1")
			nodes := node.FindAllStringSubmatch(line, -1)
			switch trimmed := strings.TrimSpace(line); {
			case strings.HasPrefix(trimmed, "subgraph "):
				playing = strings.Contains(line, "a Mac that plays")
				continue
			case trimmed == "end":
				playing = false
			}
			for _, m := range nodes {
				ids[m[2]] = m[1]
				if playing {
					onThePlayingMac = append(onThePlayingMac, m[2])
				}
			}
			if bare := node.ReplaceAllString(line, "$1"); edge.MatchString(bare) {
				toPrism = append(toPrism, word.FindAllString(bare, -1))
			}
		}
	}
	mcplay, mcsctl, prism := ids["mcplay"], ids["mcsctl"], ids["Prism Launcher"]
	if mcplay == "" || mcsctl == "" || mcplay == mcsctl || prism == "" {
		t.Fatalf("the summary's flowchart has mcplay as %q, mcsctl as %q and Prism Launcher as %q, not three nodes", mcplay, mcsctl, prism)
	}
	if !slices.Contains(onThePlayingMac, "mcplay") {
		t.Errorf("mcplay isn't among what is on a Mac that plays: %q", onThePlayingMac)
	}
	var from []string
	for _, words := range toPrism {
		if words[len(words)-1] == prism {
			from = append(from, words[0])
		}
	}
	if !slices.Equal(from, []string{mcplay}) {
		t.Errorf("%q lead to Prism Launcher, want only mcplay (%s)", from, mcplay)
	}

	for _, doc := range docs(t) {
		if !strings.HasPrefix(doc, "docs/design/") {
			continue
		}
		for _, diagram := range mermaid.FindAllStringSubmatch(text(t, doc), -1) {
			for _, m := range node.FindAllStringSubmatch(diagram[1], -1) {
				if strings.Contains(m[2], "mcplay") && strings.Contains(m[2], "mcsctl") {
					t.Errorf("%s has one node for both programs: %q", doc, m[2])
				}
			}
		}
	}
}
