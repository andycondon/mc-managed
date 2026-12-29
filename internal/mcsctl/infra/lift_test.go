package infra

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/run"
)

func TestLiftingAHoldChangesOnlyTheHold(t *testing.T) {
	for name, tt := range map[string]struct{ held, want string }{
		"a release's": {
			`# Sam's server – don't touch
x-release: &release
  MCS_RELEASE: 1.21.4-20261222-1530

services:
  minecraft:
    environment: {<<: *release, MEMORY: 4G}
    deploy:
      replicas: 0   # held

  protect:
    environment:
      <<: *release
      MCS_NEXT_RELEASE: "1.21.11-20261223-0900" # the next one
      MCS_NEXT_VERSION: 1.21.11
      MCS_NEXT_DATA_VERSION: '4671'
      MCS_ACCEPT_CUT_STOP: true
  undo:
    environment:
      MCS_UNDO_ID: ""
      MCS_UNDO_TO:
`,
			`# Sam's server – don't touch
x-release: &release
  MCS_RELEASE: 1.21.4-20261222-1530

services:
  minecraft:
    environment: {<<: *release, MEMORY: 4G}
    deploy:
      replicas: 1   # held

  protect:
    environment:
      <<: *release
      MCS_NEXT_RELEASE: "" # the next one
      MCS_NEXT_VERSION: ""
      MCS_NEXT_DATA_VERSION: ""
      MCS_ACCEPT_CUT_STOP: ""
  undo:
    environment:
      MCS_UNDO_ID: ""
      MCS_UNDO_TO:
`,
		},
		"an undo's, on one line": {
			"services:\n  minecraft: {deploy: {replicas: 0}}\n  undo: {environment: {é: ü, MCS_UNDO_ID: u1, MCS_UNDO_TO: old}}\n",
			"services:\n  minecraft: {deploy: {replicas: 1}}\n  undo: {environment: {é: ü, MCS_UNDO_ID: \"\", MCS_UNDO_TO: \"\"}}\n",
		},
		"none": {
			"services:\n  minecraft:\n    image: itzg/minecraft-server\n",
			"services:\n  minecraft:\n    image: itzg/minecraft-server\n",
		},
	} {
		if got, err := lifted([]byte(tt.held)); err != nil || string(got) != tt.want {
			t.Errorf("%s: got %v\n%s\nwant\n%s", name, err, got, tt.want)
		}
	}
}

func TestAHoldThatCannotBeLiftedInPlaceIsAnError(t *testing.T) {
	const game = "services:\n  minecraft:\n    deploy:\n      replicas: 0\n"
	for name, tt := range map[string]struct{ compose, want string }{
		"replicas from an anchor":     {"x-hold: &hold\n  replicas: 0\nservices:\n  minecraft:\n    deploy:\n      <<: *hold\n", "write the game's replicas in its own deploy section"},
		"the whole section elsewhere": {"x-hold: &hold\n  replicas: 0\nservices:\n  minecraft:\n    deploy: *hold\n", "needs services.minecraft.deploy written in place"},
		"settings as a list":          {game + "  undo:\n    environment:\n      - MCS_UNDO_ID=u1\n", "needs services.undo.environment written in place"},
		"a value on more lines":       {game + "  undo:\n    environment:\n      MCS_UNDO_ID: >\n        u1\n", "can't change line 7"},
		"a setting from an anchor":    {"x-ask: &ask\n  MCS_UNDO_ID: u1\n" + game + "  undo:\n    environment:\n      <<: *ask\n", "can't clear MCS_UNDO_ID"},
		"not YAML":                    {"services: [", "can't be read"},
		"no game":                     {"services: {web: {}}", "has no minecraft service"},
	} {
		if got, err := lifted([]byte(tt.compose)); err == nil || got != nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %q, %v, want an error with %q", name, got, err, tt.want)
		}
	}
}

// gitSteps answers show with the compose file, rev-parse with the last commit, and
// any other command by its name, with success when it has no answer for it. It keeps
// what it ran, show and rev-parse left out.
type gitSteps struct {
	compose string
	answers map[string]run.Result
	broken  string // the command that can't be run
	late    bool   // whether a commit that can't be run is made all the same
	stop    func() // what happens during the commit, if anything
	made    bool   // whether the commit was made
	ran     []string
	limits  map[string]time.Duration // how long each command had
}

func (g *gitSteps) Run(ctx context.Context, c run.Command) (run.Result, error) {
	name := c.Args[2] // after -C and the clone
	if deadline, ok := ctx.Deadline(); ok {
		if g.limits == nil {
			g.limits = map[string]time.Duration{}
		}
		g.limits[name] = time.Until(deadline)
	}
	switch name {
	case "show":
		return run.Result{Stdout: []byte(g.compose)}, nil
	case "rev-parse":
		if g.made {
			return run.Result{Stdout: []byte("new\n")}, ctx.Err()
		}
		return run.Result{Stdout: []byte("old\n")}, ctx.Err()
	}
	g.ran = append(g.ran, strings.Join(c.Args[2:], " "))
	if name == "commit" {
		if g.stop != nil {
			g.stop()
		}
		g.made = g.late || (g.broken != "commit" && g.answers["commit"].ExitCode == 0)
	}
	if name == g.broken {
		return run.Result{}, errors.New("git was stopped")
	}
	return g.answers[name], ctx.Err()
}

func TestEachGitCommandHasItsTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // on a fake clock, so the limits are exact
		const compose = "services:\n  minecraft:\n    deploy:\n      replicas: 0\n"
		clone := t.TempDir()
		if err := os.WriteFile(filepath.Join(clone, "compose.yaml"), []byte(compose), 0o600); err != nil {
			t.Fatal(err)
		}
		g := &gitSteps{compose: compose, broken: "push"}
		if err := (Repo{Runner: g, Clone: clone, ComposeFile: "compose.yaml"}).Lift(t.Context(), "Lift it", nil); err == nil {
			t.Error("got no error from a push that was stopped")
		}
		want := map[string]time.Duration{
			"show": 10 * time.Second, "rev-parse": 10 * time.Second, "add": 10 * time.Second, "check": 2 * time.Minute, "commit": 2 * time.Minute,
			"push": time.Minute, "reset": 10 * time.Second, "restore": 10 * time.Second,
		}
		if !maps.Equal(g.limits, want) {
			t.Errorf("the limits are %v, want %v", g.limits, want)
		}
	})
}

func TestLiftThatIsStoppedInTheCommitTakesItBack(t *testing.T) {
	const compose = "services:\n  minecraft:\n    deploy:\n      replicas: 0\n"
	clone := t.TempDir()
	path := filepath.Join(clone, "compose.yaml")
	if err := os.WriteFile(path, []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	g := &gitSteps{compose: compose, stop: cancel}
	err := Repo{Runner: g, Clone: clone, ComposeFile: "compose.yaml"}.Lift(ctx, "Lift it", nil)
	// Only the push gets a ctx that has ended.
	if want := "git push in the infra repo's clone: context canceled"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
	if want := []string{"add", "check", "commit", "push", "reset", "restore"}; !slices.EqualFunc(g.ran, want, strings.HasPrefix) {
		t.Errorf("ran %q, want %q", g.ran, want)
	}
	if left, err := os.ReadFile(path); err != nil || string(left) != compose {
		t.Errorf("the file holds %q, %v, want it as it was", left, err)
	}
}

func TestLiftThatIsStoppedFirstChangesNothing(t *testing.T) {
	const compose = "services:\n  minecraft:\n    deploy:\n      replicas: 0\n"
	clone := t.TempDir()
	path := filepath.Join(clone, "compose.yaml")
	if err := os.WriteFile(path, []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	g := &gitSteps{compose: compose}
	if err := (Repo{Runner: g, Clone: clone, ComposeFile: "compose.yaml"}).Lift(ctx, "Lift it", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if left, err := os.ReadFile(path); err != nil || string(left) != compose || g.ran != nil {
		t.Errorf("ran %q, and the file holds %q, %v, want nothing changed", g.ran, left, err)
	}
}

func TestLiftTakesBackWhatItCannotFinish(t *testing.T) {
	const (
		compose = "services:\n  minecraft:\n    deploy:\n      replicas: 0\n"
		after   = "services:\n  minecraft:\n    deploy:\n      replicas: 1\n"
		add     = "add -- ./compose.yaml"
		commit  = "commit --quiet --message Lift it -- ./compose.yaml"
		push    = "push --quiet --porcelain"
		back    = "reset --quiet --soft old"
		restore = "restore --staged -- ./compose.yaml"
	)
	no := func(said string) run.Result { return run.Result{ExitCode: 1, Stderr: []byte(said + "\n")} }
	refusal := func(lines string) run.Result {
		return run.Result{ExitCode: 1, Stdout: []byte("To github.com:sam/infra\n" + lines + "Done\n")}
	}
	const behind = "!\trefs/heads/main:refs/heads/main\t[rejected] (fetch first)\n"
	for name, tt := range map[string]struct {
		git  gitSteps
		disk string
		pin  *release.Release
		want string // in the error, or "" for none
		ran  []string
		left string // what the file holds in the end
	}{
		"it works":                  {gitSteps{compose: compose}, compose, nil, "", []string{add, "check", commit, push}, after},
		"already lifted":            {gitSteps{compose: after}, after, nil, "", []string{push}, after},
		"lifted, and not pushed":    {gitSteps{compose: after, answers: map[string]run.Result{"push": no("no route")}}, after, nil, "git push failed in the infra repo's clone: no route", []string{push}, after},
		"the owner's edits":         {gitSteps{compose: compose}, compose + "# mine\n", nil, "has edits that aren't committed", nil, compose + "# mine\n"},
		"the pins fail":             {gitSteps{compose: compose}, compose, &release.Release{ID: "new"}, "has no image for the game", nil, compose},
		"the commit's hook says no": {gitSteps{compose: compose, answers: map[string]run.Result{"commit": no("make check: bad")}}, compose, nil, "git commit failed in the infra repo's clone: make check: bad", []string{add, "check", commit, restore}, compose},
		"make check says no":        {gitSteps{compose: compose, answers: map[string]run.Result{"check": no("no stop_grace_period")}}, compose, nil, "the infra repo's own check, `make check`, refused the commit, so put right what it names: no stop_grace_period", []string{add, "check", restore}, compose},
		"make can't be run":         {gitSteps{compose: compose, broken: "check"}, compose, nil, "the infra repo's own check, `make check`: git was stopped", []string{add, "check", restore}, compose},
		"the commit is stopped":     {gitSteps{compose: compose, broken: "commit"}, compose, nil, "git commit in the infra repo's clone: git was stopped", []string{add, "check", commit, restore}, compose},
		"the push fails":            {gitSteps{compose: compose, answers: map[string]run.Result{"push": no("no route")}}, compose, nil, "git push failed in the infra repo's clone: no route", []string{add, "check", commit, push, back, restore}, compose},
		"the clone is behind":       {gitSteps{compose: compose, answers: map[string]run.Result{"push": refusal(behind)}}, compose, nil, hold.ErrBehind.Error(), []string{add, "check", commit, push, back, restore}, compose},
		"only another branch is":    {gitSteps{compose: compose, answers: map[string]run.Result{"push": refusal(" \trefs/heads/main:refs/heads/main\t1a2b3c4..5d6e7f8\n" + strings.ReplaceAll(behind, "main", "old"))}}, compose, nil, "git push failed in the infra repo's clone: ", []string{add, "check", commit, push, back, restore}, compose},
		"the remote's hook says no": {gitSteps{compose: compose, answers: map[string]run.Result{"push": refusal("!\trefs/heads/main:refs/heads/main\t[remote rejected] (pre-receive hook declined)\n")}}, compose, nil, "pre-receive hook declined", []string{add, "check", commit, push, back, restore}, compose},
		"the push is stopped":       {gitSteps{compose: compose, broken: "push"}, compose, nil, "git push in the infra repo's clone: git was stopped", []string{add, "check", commit, push, back, restore}, compose},
		"stopped, but committed":    {gitSteps{compose: compose, broken: "commit", late: true}, compose, nil, "git commit in the infra repo's clone: git was stopped", []string{add, "check", commit, back, restore}, compose},
		"it can't be taken back":    {gitSteps{compose: compose, answers: map[string]run.Result{"push": no("fetch first")}, broken: "reset"}, compose, nil, hold.ErrCommitLeft.Error(), []string{add, "check", commit, push, back}, after},
	} {
		clone := t.TempDir()
		path := filepath.Join(clone, "compose.yaml")
		if err := os.WriteFile(path, []byte(tt.disk), 0o600); err != nil {
			t.Fatal(err)
		}
		err := Repo{Runner: &tt.git, Clone: clone, ComposeFile: "compose.yaml"}.Lift(t.Context(), "Lift it", tt.pin)
		if (tt.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: got %v, want %q", name, err, tt.want)
		}
		if left := tt.git.broken == "reset"; errors.Is(err, hold.ErrCommitLeft) != left {
			t.Errorf("%s: got %v, want hold.ErrCommitLeft: %v", name, err, left)
		}
		pushed := err != nil && slices.Contains(tt.ran, push) && !errors.Is(err, hold.ErrBehind)
		if errors.As(err, new(hold.PushError)) != pushed {
			t.Errorf("%s: got %v, want a hold.PushError: %v", name, err, pushed)
		}
		if !slices.Equal(tt.git.ran, tt.ran) {
			t.Errorf("%s: ran %q, want %q", name, tt.git.ran, tt.ran)
		}
		if left, err := os.ReadFile(path); err != nil || string(left) != tt.left {
			t.Errorf("%s: the file holds %q, %v, want %q", name, left, err, tt.left)
		}
	}
}
