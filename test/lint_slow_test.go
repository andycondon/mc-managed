//go:build slow

package test

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/slowtest"
)

// module is what the import paths of the repo's packages start with.
const module = "github.com/andycondon/mc-managed"

// smallRepo makes a repo in a temp folder with this repo's Makefile, tools and lint
// rules, and as little code as they need: each program uses the shared messages.
// changed is laid over it, each file's text by its path.
func smallRepo(t *testing.T, changed map[string]string) string {
	t.Helper()
	files := map[string]string{
		"go.mod":                        "module " + module + "\n\ngo 1.27\n",
		"internal/wire/wire.go":         "package wire\n",
		"internal/run/run.go":           "package run\n\ntype Exec struct{}\n",
		"internal/slowtest/slowtest.go": "//go:build slow\n\npackage slowtest\n\nfunc Run() {}\n",
		"internal/guard/world/world.go": importing("world", "internal/wire"),
		"internal/mcsctl/plan/plan.go":  importing("plan", "internal/wire"),
		"internal/mcplay/game/game.go":  importing("game", "internal/wire"),
		"cmd/mcs-guard/main.go":         importing("main", "internal/guard/world") + "\nfunc main() {}\n",
		"cmd/mcsctl/main.go":            importing("main", "internal/mcsctl/plan") + "\nfunc main() {}\n",
		"cmd/mcplay/main.go":            importing("main", "internal/mcplay/game") + "\nfunc main() {}\n",
		"test/doc.go":                   "package test\n",
	}
	for _, name := range []string{"Makefile", ".golangci.yml"} {
		files[name] = text(t, name)
	}
	maps.Copy(files, changed)
	folder := t.TempDir()
	if err := os.CopyFS(filepath.Join(folder, "tools"), os.DirFS(filepath.Join(root, "tools"))); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

// importing is a Go file of package name that imports one of the repo's packages.
func importing(name, path string) string {
	return "package " + name + "\n\nimport _ \"" + module + "/" + path + "\"\n"
}

// refuses runs a make target in a repo with changed laid over it. The target has to
// fail, and to print each of want.
func refuses(t *testing.T, target string, changed map[string]string, want ...string) {
	t.Helper()
	out, err := slowtest.Run(t, smallRepo(t, changed), "make", target)
	if err == nil {
		t.Errorf("make %s passed:\n%s", target, out)
	}
	for _, text := range want {
		if !strings.Contains(out, text) {
			t.Errorf("make %s doesn't say %q:\n%s", target, text, out)
		}
	}
}

func TestLintRefusesAnImportThatIsNotAllowed(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ file, imports string }{
		"mcs-guard uses mcsctl":        {"internal/guard/world/bad.go", "internal/mcsctl/plan"},
		"mcs-guard's main uses mcsctl": {"cmd/mcs-guard/bad.go", "internal/mcsctl/plan"},
		"mcsctl uses mcs-guard":        {"internal/mcsctl/plan/bad.go", "internal/guard/world"},
		"mcsctl's main uses mcs-guard": {"cmd/mcsctl/bad.go", "internal/guard/world"},
		"mcplay uses mcsctl":           {"internal/mcplay/game/bad.go", "internal/mcsctl/plan"},
		"mcplay's main uses mcsctl":    {"cmd/mcplay/bad.go", "internal/mcsctl/plan"},
		"mcsctl uses mcplay":           {"internal/mcsctl/plan/bad.go", "internal/mcplay/game"},
		"mcplay uses mcs-guard":        {"internal/mcplay/game/bad.go", "internal/guard/world"},
		"mcs-guard uses mcplay":        {"internal/guard/world/bad.go", "internal/mcplay/game"},
		"shared code uses mcplay":      {"internal/shared/bad.go", "internal/mcplay/game"},
		"shared code uses mcs-guard":   {"internal/shared/bad.go", "internal/guard/world"},
		"shared code uses mcsctl":      {"internal/shared/bad.go", "internal/mcsctl/plan"},
		"internal/cli uses the repo":   {"internal/cli/bad.go", "internal/wire"},
		"only the Linux build does":    {"internal/guard/world/bad_linux.go", "internal/mcsctl/plan"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pkg := filepath.Base(filepath.Dir(test.file))
			if strings.HasPrefix(test.file, "cmd/") {
				pkg = "main"
			}
			refuses(t, "lint", map[string]string{test.file: importing(pkg, test.imports)},
				test.file, "import '"+module+"/"+test.imports+"' is not allowed")
		})
	}
}

func TestLintRefusesCodeThatIsNotAllowed(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		changed map[string]string
		want    string
	}{
		"a slow test of mcs-guard uses mcsctl": {
			map[string]string{"internal/guard/world/bad_slow_test.go": "//go:build slow\n\n" + importing("world", "internal/mcsctl/plan")},
			"import '" + module + "/internal/mcsctl/plan' is not allowed from list 'guard-without-others'"},
		"internal/cli uses another module": {
			map[string]string{
				"go.mod":              "module " + module + "\n\ngo 1.27\n\nrequire example.com/ext v0.0.0\n\nreplace example.com/ext => ./ext\n",
				"ext/go.mod":          "module example.com/ext\n\ngo 1.27\n",
				"ext/ext.go":          "package ext\n",
				"internal/cli/bad.go": "package cli\n\nimport _ \"example.com/ext\"\n",
			},
			"import 'example.com/ext' is not allowed from list 'cli-std-and-suggest-only'"},
		"code outside internal/run runs a program": {
			map[string]string{"internal/suggest/bad.go": "package suggest\n\nimport \"os/exec\"\n\nfunc Bad() { _ = exec.Command(\"true\") }\n"},
			"import 'os/exec' is not allowed from list 'only-run-starts-programs'"},
		"code outside main makes a run.Exec": {
			map[string]string{"internal/suggest/bad.go": "package suggest\n\nimport \"" + module + "/internal/run\"\n\nfunc Bad() { _ = run.Exec{} }\n"},
			"use of `run.Exec` forbidden"},
		"a nolint has no reason": {
			map[string]string{"internal/suggest/bad.go": "package suggest\n\nimport _ \"os/exec\" //nolint:depguard\n"},
			"should provide explanation"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refuses(t, "lint", test.changed, test.want)
		})
	}
}

func TestLintLetsEveryProgramUseTheSharedMessages(t *testing.T) {
	t.Parallel()
	if out, err := slowtest.Run(t, smallRepo(t, nil), "make", "lint"); err != nil {
		t.Errorf("make lint: %v\n%s", err, out)
	}
}

func TestCheckRefusesASlowTestWithoutTheTag(t *testing.T) {
	t.Parallel()
	const runs = "package wire\n\nimport (\n\t\"os/exec\"\n\t\"testing\"\n)\n\nfunc TestRuns(t *testing.T) { _ = exec.Command(\"true\") }\n"
	const uses = "package wire\n\nimport (\n\t\"testing\"\n\n\t\"" + module + "/internal/"
	for name, test := range map[string]struct{ file, text, want string }{
		"it runs a program": {"internal/wire/wire_test.go", runs,
			"import 'os/exec' is not allowed from list 'only-run-starts-programs': only internal/run starts other programs"},
		"it runs a program through run.Exec": {"internal/wire/wire_test.go",
			uses + "run\"\n)\n\nfunc TestRuns(t *testing.T) { _ = run.Exec{} }\n",
			"use of `run.Exec` forbidden because \"only main makes a run.Exec"},
		"it runs a program through os.StartProcess": {"internal/wire/wire_test.go",
			"package wire\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestRuns(t *testing.T) { _, _ = os.StartProcess(\"true\", nil, nil) }\n",
			"use of `os.StartProcess` forbidden"},
		"it runs a program through syscall.ForkExec": {"internal/wire/wire_test.go",
			"package wire\n\nimport (\n\t\"syscall\"\n\t\"testing\"\n)\n\nfunc TestRuns(t *testing.T) { _, _ = syscall.ForkExec(\"true\", nil, nil) }\n",
			"use of `syscall.ForkExec` forbidden"},
		"it is internal/run's own": {"internal/run/run_test.go", strings.Replace(runs, "package wire", "package run", 1),
			"import 'os/exec' is not allowed from list 'only-run-starts-programs'"},
		"only its name says it is slow": {"internal/wire/wire_slow_test.go", runs,
			"internal/wire/wire_slow_test.go: needs the line //go:build slow"},
		"its name says it is slow and its tag that it isn't": {"internal/wire/wire_slow_test.go", "//go:build !slow\n\n" + runs,
			"internal/wire/wire_slow_test.go: needs the line //go:build slow"},
		"its tag also lets it build without slow": {"internal/wire/wire_slow_test.go", "//go:build slow || darwin\n\n" + runs,
			"internal/wire/wire_slow_test.go: needs the line //go:build slow"},
		"only its tag says it is slow": {"internal/wire/wire_test.go", "//go:build slow\n\n" + runs,
			"internal/wire/wire_test.go: has the slow tag, so its name has to end in _slow_test.go"},
		"it uses the slow-test support": {"internal/wire/wire_test.go",
			uses + "slowtest\"\n)\n\nfunc TestRuns(t *testing.T) { slowtest.Run() }\n",
			"internal/slowtest: build constraints exclude all Go files"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refuses(t, "check", map[string]string{test.file: test.text}, test.want)
		})
	}
}

func TestCheckRefusesAFileThatIsNotAsItShouldBe(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ file, text, want string }{
		"slow-test support without the tag": {"internal/slowtest/more.go", "package slowtest\n",
			"internal/slowtest/more.go: needs the line //go:build slow"},
		"a file that go fmt would change": {"internal/wire/more.go", "package wire\n\nvar  More = 1\n",
			"these files need go fmt:\ninternal/wire/more.go"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refuses(t, "check", map[string]string{test.file: test.text}, test.want)
		})
	}
}

func TestCheckSaysThatItNeedsJq(t *testing.T) {
	t.Parallel()
	out, err := slowtest.Run(t, root, "env", "PATH=/nowhere", "tools/test.sh", "./internal/wire")
	if want := "tools/test.sh needs jq"; err == nil || !strings.Contains(out, want) {
		t.Errorf("without jq, tools/test.sh gave %v and doesn't say %q:\n%s", err, want, out)
	}
}

func TestCheckRunsTheFastTests(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		text string
		want []string
	}{
		"one fails": {"package wire\n\nimport \"testing\"\n\nfunc TestFails(t *testing.T) { t.Error(\"it is wrong\") }\n",
			[]string{"--- FAIL: TestFails", "it is wrong"}},
		"one ends the whole run": {"package wire\n\nimport (\n\t\"log\"\n\t\"testing\"\n)\n\nfunc TestDies(t *testing.T) { log.Fatal(\"why it died\") }\n",
			[]string{"why it died"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refuses(t, "check", map[string]string{"internal/wire/wire_test.go": test.text}, test.want...)
		})
	}
}

// decidingNames lays the names a command would decide by over a small repo.
func decidingNames(changed map[string]string) map[string]string {
	files := map[string]string{
		"internal/wire/wire.go": `package wire

type Outcome string

type Failure string

type GameState string

type GameVersion struct{}

type RunKind string

const (
	OutcomeRefused Outcome   = "refused"
	FailureCutShort Failure  = "cut-short"
	FailureNoStore  Failure  = "no-store"
	GameUp          GameState = "up"
	GameSilent      GameState = "silent"
	RunBackup       RunKind   = "backup"
)
`,
		"internal/mcsctl/infra/pins.go": "package infra\n\nfunc Pin() {}\n\nfunc Settings() {}\n",
	}
	maps.Copy(files, changed)
	return files
}

// deciding is a Go file of package name whose line 5 uses the name that expression
// takes from the repo's package at path.
func deciding(name, path, expression string) string {
	return "package " + name + "\n\nimport \"" + module + "/" + path + "\"\n\nfunc decides() { _ = " + expression + " }\n"
}

func TestLintRefusesADecisionInACommand(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ file, path, expression string }{
		"mcsctl compares a job's outcome": {"cmd/mcsctl/bad.go", "internal/wire",
			`wire.Outcome("") == wire.OutcomeRefused`},
		"mcs-guard compares a job's outcome": {"cmd/mcs-guard/bad.go", "internal/wire",
			`wire.Outcome("") == wire.OutcomeRefused`},
		"mcsctl compares a job's failure": {"cmd/mcsctl/bad.go", "internal/wire",
			`wire.Failure("") == wire.FailureCutShort`},
		"mcs-guard compares a job's failure": {"cmd/mcs-guard/bad.go", "internal/wire",
			`wire.Failure("") == wire.FailureNoStore`},
		"mcsctl compares the game's state": {"cmd/mcsctl/bad.go", "internal/wire",
			`wire.GameState("") == wire.GameSilent`},
		"mcs-guard compares the game's state": {"cmd/mcs-guard/bad.go", "internal/wire",
			`wire.GameState("") == wire.GameUp`},
		"mcsctl makes the pinned values":   {"cmd/mcsctl/bad.go", "internal/mcsctl/infra", "infra.Pin"},
		"mcsctl names a job's settings":    {"cmd/mcsctl/bad.go", "internal/mcsctl/infra", "infra.Settings"},
		"mcplay's main decides on a state": {"cmd/mcplay/main.go", "internal/wire", `wire.GameState("") == wire.GameUp`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := deciding("main", test.path, test.expression)
			if filepath.Base(test.file) == "main.go" {
				text += "\nfunc main() {}\n"
			}
			refuses(t, "lint", decidingNames(map[string]string{test.file: text}),
				test.file+":5:", "belongs in the domain")
		})
	}
}

func TestLintLetsTheDomainAndTestsUseTheNamesOfADecision(t *testing.T) {
	t.Parallel()
	const imports = "import (\n\t\"" + module + "/internal/mcsctl/infra\"\n\t\"" + module + "/internal/wire\"\n)\n\n"
	uses := func(name, function string) string {
		return "package " + name + "\n\n" + imports + "func " + function +
			"() {\n\t_, _, _ = wire.OutcomeRefused, wire.FailureNoStore, wire.GameUp\n\tinfra.Pin()\n\tinfra.Settings()\n}\n"
	}
	changed := decidingNames(map[string]string{
		"internal/mcsctl/plan/uses.go": uses("plan", "uses"),
		"cmd/mcsctl/uses_test.go":      uses("main", "usesInAFastTest"),
		"cmd/mcsctl/uses_slow_test.go": "//go:build slow\n\n" + uses("main", "usesInASlowTest"),
		"cmd/mcsctl/allowed.go": "package main\n\nimport \"" + module + "/internal/wire\"\n\n" +
			"func allowed(wire.Outcome, wire.Failure, wire.GameState, wire.GameVersion) wire.RunKind {\n\treturn wire.RunBackup\n}\n",
	})
	if out, err := slowtest.Run(t, smallRepo(t, changed), "make", "lint"); err != nil {
		t.Errorf("make lint: %v\n%s", err, out)
	}
}

func TestLintExceptionCoversOnlyItsOwnPlace(t *testing.T) {
	t.Parallel()
	changed := decidingNames(map[string]string{
		"cmd/mcsctl/bad.go": "package main\n\nimport \"" + module + "/internal/wire\"\n\n" +
			"func excepted() { _ = wire.GameUp } //nolint:forbidigo // until it moves\n" +
			"func another() { _ = wire.GameSilent }\n",
	})
	out, err := slowtest.Run(t, smallRepo(t, changed), "make", "lint")
	if err == nil || !strings.Contains(out, "cmd/mcsctl/bad.go:6:") || strings.Contains(out, "cmd/mcsctl/bad.go:5:") {
		t.Errorf("make lint gave %v, want it to name line 6 and not line 5:\n%s", err, out)
	}
}

func TestLintPassesOnTheCodeAsItIs(t *testing.T) {
	t.Parallel()
	if out, err := slowtest.Run(t, root, "make", "lint"); err != nil {
		t.Errorf("make lint: %v\n%s", err, out)
	}
}
