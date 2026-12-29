package infra

import (
	_ "embed"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/release/releasetest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// sample is a compose file laid out as the owner's is.
//
//go:embed testdata/compose.yaml
var sample string

var (
	running = release.Release{
		ID:             "1.21.11-20261201-1200",
		Minecraft:      wire.GameVersion{Name: "1.21.11", DataVersion: 4671},
		Image:          release.Image{Tag: "itzg/minecraft-server:2026.12.0-java21", Digest: "sha256:" + strings.Repeat("1", 64)},
		FabricLoader:   "0.18.4",
		FabricLauncher: "1.1.0",
		Mods:           []release.ModPin{{Project: "distanthorizons", Version: "dhOld001"}, {Project: "stairs", Version: "stOld001"}},
	}
	next = release.Release{
		ID:             "26.10-20261223-0905",
		Minecraft:      wire.GameVersion{Name: "26.10", DataVersion: 5012},
		Image:          release.Image{Tag: "itzg/minecraft-server:2026.12.1-java25", Digest: "sha256:" + strings.Repeat("2", 64)},
		FabricLoader:   "0.20.1",
		FabricLauncher: "2.0.1",
		Mods:           []release.ModPin{{Project: "distanthorizons", Version: "dhNew001"}, {Project: "stairs", Version: "stNew001"}, {Project: "fabric-api", Version: "apiNew01"}},
	}
)

// changed lists the lines of after that differ from those of before, which has as
// many.
func changed(t *testing.T, before, after string) []string {
	t.Helper()
	old, lines := strings.Split(before, "\n"), strings.Split(after, "\n")
	if len(old) != len(lines) {
		t.Fatalf("got %d lines, want %d:\n%s", len(lines), len(old), after)
	}
	var changes []string
	for i, line := range lines {
		if line != old[i] {
			changes = append(changes, strings.TrimSpace(line))
		}
	}
	return changes
}

func TestTheSampleSaysWhichReleaseRuns(t *testing.T) {
	r := Repo{Runner: &gitSteps{compose: sample}, Clone: "/home/sam/infra", ComposeFile: "compose.yaml"}
	if got, err := r.Release(t.Context()); err != nil || !reflect.DeepEqual(got, running) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, running)
	}
}

func TestPinChangesOnlyThePins(t *testing.T) {
	after, err := Pin(next)([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`MCS_RELEASE: "26.10-20261223-0905"`,
		`VERSION: "26.10"`,
		`MCS_DATA_VERSION: "5012"`,
		`image: "` + next.Image.String() + `"`,
		`FABRIC_LOADER_VERSION: "0.20.1"`,
		`FABRIC_LAUNCHER_VERSION: "2.0.1"`,
		`MODRINTH_PROJECTS: "distanthorizons:dhNew001,stairs:stNew001,fabric-api:apiNew01"`,
		`MOTD: "Welcome to our world\nmcs1:0.20.1:dhNew001.stNew001.apiNew01"`,
	}
	if got := changed(t, sample, string(after)); !slices.Equal(got, want) {
		t.Errorf("changed %q\nwant %q", got, want)
	}
	if got, err := pinned(after); err != nil || !reflect.DeepEqual(got, next) {
		t.Errorf("the file pins %+v, %v\nwant %+v", got, err, next)
	}
	var file struct {
		Services map[string]struct {
			Environment map[string]string `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(after, &file); err != nil {
		t.Fatal(err)
	}
	for _, service := range []string{"minecraft", "backup", "protect", "undo", "status", "record-copy"} {
		if got := file.Services[service].Environment["VERSION"]; got != "26.10" {
			t.Errorf("%s has VERSION %q, want the release's", service, got)
		}
	}
	if same, err := Pin(running)([]byte(sample)); err != nil || string(same) != sample {
		t.Errorf("pinning the same release changed %q, %v", changed(t, sample, string(same)), err)
	}
}

func TestPinPutsANumberInQuotes(t *testing.T) {
	compose := strings.Replace(sample, `VERSION: "1.21.11"`, "VERSION: 26.10", 1)
	after, err := Pin(next)([]byte(compose))
	if err != nil || !strings.Contains(string(after), "\n  VERSION: \"26.10\"\n") {
		t.Errorf("got %v, want VERSION in quotes:\n%s", err, after)
	}
}

func TestWhatPinWritesCanBeReadBack(t *testing.T) {
	sites := releasetest.Known()
	sites.Mods[0].Project = "better+lib,too" // stairs needs it
	planned, err := release.Plan(t.Context(), sites, running, "26.4.1", []string{"MIT", "LGPL-3.0-only", "Apache-2.0"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	after, err := Pin(planned)([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	got, err := pinned(after)
	if err != nil || len(got.Mods) != 3 || got.Mods[2] != (release.ModPin{Project: "P7dR8mSH", Version: "apiNew01"}) {
		t.Errorf("read back %+v, %v, want the third mod by its ID", got.Mods, err)
	}
}

func TestProtectIsAskedOnlyWhatALiftClears(t *testing.T) {
	protect := hold.Ask{Job: wire.RunProtect, For: next.ID, Minecraft: next.Minecraft}
	accepting := protect
	accepting.AcceptCutStop = true
	for _, ask := range []hold.Ask{protect, accepting, {Job: wire.RunUndo, For: "undo-1", To: "old"}} {
		want := map[string]string{}
		for _, cleared := range asks {
			if cleared.service == string(ask.Job) {
				want[cleared.setting] = ""
			}
		}
		got := Settings(ask)
		for setting := range got {
			got[setting] = ""
		}
		if !maps.Equal(got, want) {
			t.Errorf("a %s hold sets %v, and a lift clears %v", ask.Job, got, want)
		}
	}
}

func TestAHoldChangesOnlyTheHoldAndIsLiftedAgain(t *testing.T) {
	after, err := holding([]byte(sample), "protect", Settings(hold.Ask{Job: wire.RunProtect, For: next.ID, Minecraft: next.Minecraft, AcceptCutStop: true}))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"replicas: 0 # 0 holds the game",
		`MCS_NEXT_RELEASE: "26.10-20261223-0905"`, `MCS_NEXT_VERSION: "26.10"`, `MCS_NEXT_DATA_VERSION: "5012"`, `MCS_ACCEPT_CUT_STOP: "true"`,
	}
	if got := changed(t, sample, string(after)); !slices.Equal(got, want) {
		t.Errorf("changed %q\nwant %q", got, want)
	}
	if back, err := lifted(after); err != nil || string(back) != sample {
		t.Errorf("lifted, it differs in %q, %v", changed(t, sample, string(back)), err)
	}
}

func TestAFileThatCannotBeHeldIsAnError(t *testing.T) {
	for name, tt := range map[string]struct{ before, after, want string }{
		"no replicas":          {"      replicas: 1 # 0 holds the game\n", "      labels: {}\n", "write `replicas: 1` in the game's own deploy section"},
		"no setting":           {"      MCS_NEXT_RELEASE: \"\"\n", "", "has no MCS_NEXT_RELEASE of its own"},
		"a setting left empty": {"      MCS_NEXT_RELEASE: \"\"\n", "      MCS_NEXT_RELEASE:\n", "has no MCS_NEXT_RELEASE of its own"},
	} {
		compose := strings.Replace(sample, tt.before, tt.after, 1)
		if got, err := holding([]byte(compose), "protect", map[string]string{"MCS_NEXT_RELEASE": "new"}); err == nil || got != nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %q, %v, want an error with %q", name, got, err, tt.want)
		}
	}
}

func TestReadingTheRelease(t *testing.T) {
	const mods = `"distanthorizons:dhOld001,stairs:stOld001"`
	for name, tt := range map[string]struct {
		before, after string
		want          string // in the error, or "" for none
		mods          []release.ModPin
	}{
		"a mod to be pinned":    {mods, "stairs:stOld001, chunky", "", []release.ModPin{{Project: "stairs", Version: "stOld001"}, {Project: "chunky"}}},
		"no mods":               {mods, `""`, "", nil},
		"mods on more lines":    {mods, "|\n        stairs\n        chunky", "can't change line", nil},
		"a mod in another form": {mods, "fabric:stairs:stOld001", `has "fabric:stairs:stOld001"`, nil},
		"not Fabric":            {"TYPE: FABRIC", "TYPE: PAPER", "has to set TYPE to FABRIC", nil},
		"needs by itself":       {"DEPENDENCIES: none", "DEPENDENCIES: required", "MODRINTH_DOWNLOAD_DEPENDENCIES to none", nil},
		"no loader":             {"      FABRIC_LOADER_VERSION: 0.18.4\n", "", "doesn't set FABRIC_LOADER_VERSION", nil},
		"no Fabric":             {"      TYPE: FABRIC\n", "", "has to set TYPE to FABRIC", nil},
		"needs left out":        {"      MODRINTH_DOWNLOAD_DEPENDENCIES: none\n", "", "MODRINTH_DOWNLOAD_DEPENDENCIES to none", nil},
		"no number":             {`"4671"`, "new", `MCS_DATA_VERSION in the game's compose file in the infra repo is "new"`, nil},
		"no image":              {"    image: itzg/minecraft-server", "    x-image: itzg/minecraft-server", "has no image for the game", nil},
	} {
		if !strings.Contains(sample, tt.before) {
			t.Fatalf("%s: the sample has no %q", name, tt.before)
		}
		got, err := pinned([]byte(strings.Replace(sample, tt.before, tt.after, 1)))
		if (tt.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: got %v, want %q", name, err, tt.want)
		}
		if err == nil && !slices.Equal(got.Mods, tt.mods) {
			t.Errorf("%s: got the mods %+v, want %+v", name, got.Mods, tt.mods)
		}
	}
}

// The advice in the error for a pin that is missing has to work for each.
func TestAPinMayBeEmptyBeforeTheFirstRelease(t *testing.T) {
	for _, setting := range []string{"MCS_RELEASE", "VERSION", "MCS_DATA_VERSION", "FABRIC_LOADER_VERSION", "FABRIC_LAUNCHER_VERSION", "MODRINTH_PROJECTS"} {
		line := regexp.MustCompile(`(?m)^( +)` + setting + `: .*$`)
		_, err := pinned([]byte(line.ReplaceAllString(sample, "")))
		if want := "write it as `" + setting + ": \"\"`"; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s is missing: got %v, want %q", setting, err, want)
		}
		empty := []byte(line.ReplaceAllString(sample, `${1}`+setting+`: ""`))
		if _, err := pinned(empty); err != nil {
			t.Errorf("%s is empty: got %v", setting, err)
		}
		filled, err := Pin(next)(empty)
		if err != nil {
			t.Errorf("%s is empty: got %v", setting, err)
		}
		if got, err := pinned(filled); err != nil || !reflect.DeepEqual(got, next) {
			t.Errorf("%s was empty: the file pins %+v, %v\nwant %+v", setting, got, err, next)
		}
	}
}

func TestASettingMayComeFromAnySectionMergedIn(t *testing.T) {
	const compose = "x-a: &a {A: one}\nx-b: &b {A: two, B: three}\nx-all: &all {<<: [*a, *b], C: four}\nservices:\n  minecraft:\n    environment: *all\n"
	for setting, want := range map[string]string{"A": "one", "B": "three", "C": "four"} {
		if got, err := pinAt([]byte(compose), setting); err != nil || got.Value != want {
			t.Errorf("%s: got %+v, %v, want %s", setting, got, err, want)
		}
	}
}

// motd is the line of the sample that gives the server's description.
const motd = `      MOTD: "Welcome to our world\nmcs1:0.18.4:dhOld001.stOld001"` + "\n"

// nextVersions is the versions line of the release next.
const nextVersions = `mcs1:0.20.1:dhNew001.stNew001.apiNew01`

// describedAs checks that the description is first and then the versions of next.
func describedAs(t *testing.T, compose, first string) {
	t.Helper()
	environment, err := find([]byte(compose), "services", game, "environment")
	if err != nil {
		t.Fatal(err)
	}
	if got := lookUp(environment, "MOTD"); got == nil || got.Value != first+"\n"+nextVersions {
		t.Errorf("got the description %+v, want the first line %q", got, first)
	}
}

func TestWhatTheOwnerHadBefore(t *testing.T) {
	pinnedNext, err := Pin(next)([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	written := func(first string) string {
		return "      MOTD: " + strconv.Quote(first+"\n"+nextVersions)
	}
	for name, tt := range map[string]struct {
		before, after string // the lines in the place of the sample's description
		first         string
	}{
		"one line":                     {"      MOTD: Our world\n", written("Our world") + "\n", "Our world"},
		"a second line by hand":        {`      MOTD: "Our world\nHave fun\nalways"` + "\n", written("Our world") + "\n", "Our world"},
		"an older versions line":       {`      MOTD: "Our world\nmcs1:0.1:a"` + "\n", written("Our world") + "\n", "Our world"},
		"a backslash and an n":         {`      MOTD: 'Our world\nHave fun'` + "\n", written("Our world") + "\n", "Our world"},
		"plain, with a comment":        {"      MOTD: Our #1 world # mine\n      # below\n", written("Our") + " #1 world # mine\n      # below\n", "Our"},
		"plain over lines":             {"      MOTD: Our\n        world\n\n        more # mine\n      # below\n", written("Our world") + " # mine\n      # below\n", "Our world"},
		"double quotes with escapes":   {`      MOTD: "The \"best\" \\ \u00a7a # world: $$5 %NAME%" # mine` + "\n", written(`The "best" \ §a # world: $$5 %NAME%`) + " # mine\n", `The "best" \ §a # world: $$5 %NAME%`},
		"a written-out section sign":   {`      MOTD: '\u00a7a it''s: # here'` + "\n", written(`\u00a7a it's: # here`) + "\n", `\u00a7a it's: # here`},
		"double quotes over lines":     {"      MOTD: \"Our\n        world\" # mine\n", written("Our world") + " # mine\n", "Our world"},
		"single quotes over lines":     {"      MOTD: 'Our\n        world'\n", written("Our world") + "\n", "Our world"},
		"a literal block":              {"      MOTD: |- # mine\n        Our \"world\"\n        # not a comment\n\n      # below\n", written(`Our "world"`) + " # mine\n\n      # below\n", `Our "world"`},
		"a folded block":               {"      MOTD: >\n        Our\n        world\n# below\n", written("Our world") + "\n# below\n", "Our world"},
		"a block that gives its space": {"      MOTD: |2+\n          Our\n\n      A: b\n", written("  Our") + "\n\n      A: b\n", "  Our"},
		"a tag":                        {"      MOTD: !!str Our world\n", "      MOTD: !!str " + strconv.Quote("Our world\n"+nextVersions) + "\n", "Our world"},
		"a closed expression":          {`      MOTD: '${HELLO:-Hi} all\nHave fun'` + "\n", written("${HELLO:-Hi} all") + "\n", "${HELLO:-Hi} all"},
		"two dollars and a brace":      {`      MOTD: '$${HELLO:-Hi\nthere}'` + "\n", written("$${HELLO:-Hi") + "\n", "$${HELLO:-Hi"},
		"empty":                        {"      MOTD: \"\"\n", written("") + "\n", ""},
		"null":                         {"      MOTD: ~ # none\n", written("") + " # none\n", ""},
		"nothing after the colon":      {"      MOTD: # none\n", written("") + " # none\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			before := strings.Replace(sample, motd, tt.before, 1)
			after, err := Pin(next)([]byte(before))
			if err != nil {
				t.Fatal(err)
			}
			if want := strings.Replace(string(pinnedNext), written("Welcome to our world")+"\n", tt.after, 1); string(after) != want {
				t.Errorf("got:\n%s\nwant the description as %q", after, tt.after)
			}
			describedAs(t, string(after), tt.first)
			if same, err := Pin(next)(after); err != nil || string(same) != string(after) {
				t.Errorf("pinned again: %v, changed %q", err, changed(t, string(after), string(same)))
			}
		})
	}
	t.Run("no description", func(t *testing.T) {
		after, err := Pin(next)([]byte(strings.Replace(sample, motd, "", 1)))
		if err != nil {
			t.Fatal(err)
		}
		const loader = `      FABRIC_LOADER_VERSION: "0.20.1"` + "\n"
		want := strings.Replace(string(pinnedNext), written("Welcome to our world")+"\n", "", 1)
		if want = strings.Replace(want, loader, loader+written("")+"\n", 1); string(after) != want {
			t.Errorf("got:\n%s", after)
		}
	})
}

func TestADescriptionIsAddedOrChangedWhereTheSectionIs(t *testing.T) {
	for name, tt := range map[string]struct{ before, after string }{
		"in braces": {
			"services:\n  minecraft:\n    environment: {FABRIC_LOADER_VERSION: 1}\n",
			"services:\n  minecraft:\n    environment: {MOTD: \"\\nV\", FABRIC_LOADER_VERSION: 1}\n",
		},
		"in braces over lines": {
			"services:\n  minecraft:\n    environment: {\n      FABRIC_LOADER_VERSION: 1}\n",
			"services:\n  minecraft:\n    environment: {MOTD: \"\\nV\",\n      FABRIC_LOADER_VERSION: 1}\n",
		},
		"plain in braces": {
			"services:\n  minecraft:\n    environment: {MOTD: Hi there, A: b}\n",
			"services:\n  minecraft:\n    environment: {MOTD: \"Hi there\\nV\", A: b}\n",
		},
		"in a section merged in": {
			"x-a: &a\n  FABRIC_LOADER_VERSION: 1 # pinned\nservices:\n  minecraft:\n    environment:\n      <<: *a\n",
			"x-a: &a\n  FABRIC_LOADER_VERSION: 1 # pinned\n  MOTD: \"\\nV\"\nservices:\n  minecraft:\n    environment:\n      <<: *a\n",
		},
		"at the end of a file with returns": {
			"services:\r\n  minecraft:\r\n    environment:\r\n      FABRIC_LOADER_VERSION: 1",
			"services:\r\n  minecraft:\r\n    environment:\r\n      FABRIC_LOADER_VERSION: 1\r\n      MOTD: \"\\nV\"\r\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := describe([]byte(tt.before), "V"); err != nil || string(got) != tt.after {
				t.Errorf("got %q, %v\nwant %q", got, err, tt.after)
			}
		})
	}
}

// undone returns the description and the release of a file pinned to the release to.
func undone(t *testing.T, compose []byte, to release.Release) (string, release.Release) {
	t.Helper()
	after, err := Pin(to)(compose)
	if err != nil {
		t.Fatal(err)
	}
	environment, err := find(after, "services", game, "environment")
	if err != nil {
		t.Fatal(err)
	}
	is, err := pinned(after)
	if got := lookUp(environment, "MOTD"); err == nil && got != nil {
		return got.Value, is
	}
	t.Fatalf("no description or no release: %v", err)
	return "", is
}

func TestAnUndo(t *testing.T) {
	newer, err := Pin(next)([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(newer), "Welcome to our world", "Welcome back", 1)
	got, is := undone(t, []byte(edited), running)
	if got != "Welcome back\nmcs1:0.18.4:dhOld001.stOld001" || !reflect.DeepEqual(is, running) {
		t.Errorf("got %q, %+v", got, is)
	}
}

func TestAnUndoToAReleaseFromBeforeTheVersionsLine(t *testing.T) {
	old, err := pinned([]byte(strings.Replace(sample, motd, "", 1)))
	if err != nil {
		t.Fatal(err)
	}
	newer, err := Pin(next)([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	got, is := undone(t, newer, old)
	if got != "Welcome to our world\nmcs1:0.18.4:dhOld001.stOld001" || !reflect.DeepEqual(is, running) {
		t.Errorf("got %q, %+v", got, is)
	}
}

func TestADescriptionThatPinCannotChangeIsRefused(t *testing.T) {
	for name, line := range map[string]string{
		"an alias":                      "      NAME: &world Our world\n      MOTD: *world\n",
		"a list":                        "      MOTD: [a]\n",
		"an anchor that a setting uses": "      MOTD: &n Our world\n      NAME: *n\n",
		"an anchor that nothing uses":   "      MOTD: &n Our world\n",
		"an expression cut at a backslash and an n":    `      MOTD: ${HELLO:-Hi\nthere}` + "\n",
		"an expression cut at a line break":            `      MOTD: "${HELLO:-Hi\nthere}"` + "\n",
		"an expression cut after another inside it":    `      MOTD: ${HELLO:-${NAME} Hi\nthere}` + "\n",
		"an expression inside another, cut in the two": `      MOTD: ${HELLO:-Hi ${NAME:-you\nall}}` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			compose := strings.Replace(sample, motd, line, 1)
			_, pinErr := Pin(next)([]byte(compose))
			r := Repo{Runner: &gitSteps{compose: compose}, Clone: "/home/sam/infra", ComposeFile: "compose.yaml"}
			_, err := r.Release(t.Context())
			for _, got := range []error{pinErr, err} {
				if got == nil || !strings.Contains(got.Error(), "mcsctl can't change line") || !strings.HasSuffix(got.Error(), "write its value plainly, on one line") {
					t.Errorf("got %v", got)
				}
			}
			if is, err := pinned([]byte(compose)); err != nil || !reflect.DeepEqual(is, running) {
				t.Errorf("an undo reads %+v, %v", is, err)
			}
		})
	}
}
