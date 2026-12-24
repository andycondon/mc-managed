package test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// workflow is what these tests read of .github/workflows/ci.yml.
type workflow struct {
	On          map[string]trigger `yaml:"on"`
	Permissions map[string]string  `yaml:"permissions"`
	Env         map[string]string  `yaml:"env"`
	Jobs        map[string]job     `yaml:"jobs"`
}

type trigger struct {
	Branches []string `yaml:"branches"`
	Tags     []string `yaml:"tags"`
}

type job struct {
	If              string            `yaml:"if"`
	Needs           any               `yaml:"needs"` // one name, or a list of them
	TimeoutMinutes  int               `yaml:"timeout-minutes"`
	ContinueOnError any               `yaml:"continue-on-error"`
	Permissions     map[string]string `yaml:"permissions"`
	Env             map[string]string `yaml:"env"`
	Steps           []step            `yaml:"steps"`
}

type step struct {
	If              string            `yaml:"if"`
	Uses            string            `yaml:"uses"`
	With            map[string]string `yaml:"with"`
	Run             string            `yaml:"run"`
	Env             map[string]string `yaml:"env"`
	ContinueOnError any               `yaml:"continue-on-error"`
}

// ci reads the workflow.
func ci(t *testing.T) workflow {
	t.Helper()
	var w workflow
	if err := yaml.Unmarshal([]byte(text(t, ".github/workflows/ci.yml")), &w); err != nil {
		t.Fatal(err)
	}
	return w
}

// releaseJob is the job that publishes a release.
func releaseJob(t *testing.T) job {
	t.Helper()
	j, ok := ci(t).Jobs["release"]
	if !ok {
		t.Fatal("the workflow has no release job")
	}
	return j
}

// runs is the place of the job's one step whose whole script is the command, so
// that nothing beside it can let a failure pass.
func runs(t *testing.T, j job, command string) int {
	t.Helper()
	return oneStep(t, j, command, func(script string) bool { return strings.TrimSpace(script) == command })
}

// runsAmong is the place of the job's one step whose script has the command,
// among whatever else it does.
func runsAmong(t *testing.T, j job, command string) int {
	t.Helper()
	return oneStep(t, j, command, func(script string) bool { return strings.Contains(script, command) })
}

// oneStep is the place of the job's one step whose script runs the command, as
// has tells it.
func oneStep(t *testing.T, j job, command string, has func(script string) bool) int {
	t.Helper()
	var at []int
	for i, s := range j.Steps {
		if has(s.Run) {
			at = append(at, i)
		}
	}
	if len(at) != 1 {
		t.Fatalf("%d steps run %q, want 1", len(at), command)
	}
	return at[0]
}

const (
	makeFiles = `make release-files VERSION="$GITHUB_REF_NAME"`
	publish   = `gh release create "$GITHUB_REF_NAME" dist/release/* `
	onMain    = `git merge-base --is-ancestor "$GITHUB_SHA" origin/main`
)

func TestAVersionTagPublishesARelease(t *testing.T) {
	w := ci(t)
	if got := w.On["push"].Tags; !slices.Equal(got, []string{"v*"}) {
		t.Errorf("a push of tags %q starts the workflow, want v*", got)
	}
	release := releaseJob(t)
	if release.TimeoutMinutes == 0 {
		t.Error("the release job has no time limit")
	}
	if made, out := runs(t, release, makeFiles), runsAmong(t, release, publish); made > out {
		t.Error("the release is published before its files are made")
	}
	if last := release.Steps[len(release.Steps)-1].Run; !strings.Contains(last, " --latest ") {
		t.Errorf("the release isn't marked as the latest: %s", last)
	}
	image := w.Jobs["image"]
	if image.If != "github.event_name == 'push'" || image.Needs != "test" {
		t.Errorf("the image job runs if %q after %v", image.If, image.Needs)
	}
	runsAmong(t, image, `docker push "$IMAGE"`)
}

func TestNoReleaseWithoutEveryCheck(t *testing.T) {
	release := releaseJob(t)
	// An if with no status function, such as always(), skips the job when one it
	// needs fails.
	if release.Needs != "test" || release.If != "github.event_name == 'push'" {
		t.Errorf("the release job runs if %q after %v", release.If, release.Needs)
	}
	test := ci(t).Jobs["test"]
	runs(t, test, "make check")
	runs(t, test, "make test-slow")
	for name, j := range map[string]job{"test": test, "release": release} {
		if j.ContinueOnError != nil {
			t.Errorf("the %s job goes on after a failure", name)
		}
		for _, s := range j.Steps {
			if s.If != "" || s.ContinueOnError != nil {
				t.Errorf("the %s job has a step that can go on after a failure: %s%s", name, s.Uses, s.Run)
			}
		}
	}
}

func TestNoReleaseForATagThatIsNotOnMain(t *testing.T) {
	release := releaseJob(t)
	if runs(t, release, onMain) > runsAmong(t, release, publish) {
		t.Error("the release is published before the tag is known to be on main")
	}
	if release.Steps[0].With["fetch-depth"] != "0" {
		t.Error("the release job hasn't the history that says what is on main")
	}
}

func TestAReleaseIsPublishedWholeOrNotAtAll(t *testing.T) {
	release := releaseJob(t)
	out := runsAmong(t, release, publish)
	if out != len(release.Steps)-1 || runs(t, release, makeFiles) >= out {
		t.Error("the files aren't made in an earlier step, with publishing as the last")
	}
	script := strings.TrimSpace(release.Steps[out].Run)
	if !strings.HasPrefix(script, publish) || strings.ContainsAny(script, "\n;&|") {
		t.Errorf("publishing is more than one command: %s", script)
	}
	if !strings.Contains(script, " --verify-tag ") || strings.Contains(script, "--draft") {
		t.Errorf("publishing should refuse a tag GitHub lacks, and leave no draft: %s", script)
	}
	for name, j := range ci(t).Jobs {
		for _, s := range j.Steps {
			if name != "release" && strings.Contains(s.Run, "gh release") {
				t.Errorf("the %s job touches releases too", name)
			}
		}
	}
}

func TestAnOrdinaryChangePublishesNothing(t *testing.T) {
	w := ci(t)
	if got := slices.Sorted(maps.Keys(w.On)); !slices.Equal(got, []string{"pull_request", "push"}) {
		t.Errorf("the workflow starts on %q", got)
	}
	if push := w.On["push"]; len(push.Branches) != 0 || len(push.Tags) == 0 {
		t.Errorf("a push of branches %q starts the workflow, want tags alone", push.Branches)
	}
	if got := releaseJob(t).If; got != "github.event_name == 'push'" {
		t.Errorf("the release job runs if %q, so a pull request could publish", got)
	}
}

func TestOnlyTheReleaseJobMayWriteReleases(t *testing.T) {
	w := ci(t)
	if !maps.Equal(w.Permissions, map[string]string{"contents": "read"}) {
		t.Errorf("the workflow's own rights are %v", w.Permissions)
	}
	rights := map[string]map[string]string{
		"test":    nil, // the workflow's own
		"image":   {"contents": "read", "packages": "write"},
		"release": {"contents": "write"},
	}
	for name, j := range w.Jobs {
		if want, known := rights[name]; !known || !maps.Equal(j.Permissions, want) {
			t.Errorf("the %s job's rights are %v", name, j.Permissions)
		}
	}

	release := releaseJob(t)
	if release.Steps[0].With["persist-credentials"] != "false" {
		t.Error("the checkout leaves the token for later steps")
	}
	out := runsAmong(t, release, publish)
	for i, s := range release.Steps {
		if strings.Contains(s.Run, "${{") {
			t.Errorf("an expression is put inside a script: %s", s.Run)
		}
		if i != out && len(s.Env) != 0 {
			t.Errorf("a step that doesn't publish gets %v", s.Env)
		}
	}
	if len(w.Env) != 0 || len(release.Env) != 0 {
		t.Error("every step gets the workflow's or the job's environment")
	}
	if got := release.Steps[out].Env; !maps.Equal(got, map[string]string{"GH_TOKEN": "${{ github.token }}"}) {
		t.Errorf("the publishing step gets %v", got)
	}

	// Each action is pinned by commit, as the test job has it.
	tested := w.Jobs["test"].Steps
	for _, s := range release.Steps {
		if s.Uses != "" && !slices.ContainsFunc(tested, func(other step) bool { return other.Uses == s.Uses }) {
			t.Errorf("the release job uses %s, which the test job doesn't", s.Uses)
		}
	}
}
