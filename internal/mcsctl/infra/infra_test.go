package infra_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/run"
)

// fakeGit answers every command with the same result, and keeps the last one.
type fakeGit struct {
	limited bool // whether the last one had to end within 10 seconds
	result  run.Result
	err     error
	ran     run.Command
}

func (g *fakeGit) Run(ctx context.Context, c run.Command) (run.Result, error) {
	deadline, ok := ctx.Deadline()
	g.limited = ok && time.Until(deadline) <= 10*time.Second
	g.ran = c
	return g.result, g.err
}

func repo(g *fakeGit) infra.Repo {
	return infra.Repo{Runner: g, Clone: "/home/sam/infra", ComposeFile: "hosts/block/compose.yaml"}
}

func TestTheGameIsHeldAtNoReplicas(t *testing.T) {
	for name, tt := range map[string]struct {
		compose string
		want    bool
	}{
		"held":                   {"services:\n  minecraft:\n    deploy:\n      replicas: 0 # held\n", true},
		"not held":               {"services:\n  minecraft:\n    deploy:\n      replicas: 1\n", false},
		"never held":             {"services:\n  minecraft:\n    image: itzg/minecraft-server\n", false},
		"another service at 0":   {"services:\n  minecraft: {}\n  backup:\n    deploy: {replicas: 0}\n", false},
		"held through an anchor": {"x-hold: &hold\n  replicas: 0\nservices:\n  minecraft:\n    deploy:\n      <<: *hold\n", true},
	} {
		g := &fakeGit{result: run.Result{Stdout: []byte(tt.compose)}}
		if got, err := repo(g).Held(t.Context()); err != nil || got != tt.want {
			t.Errorf("%s: got %v, %v, want %v", name, got, err, tt.want)
		}
		if want := []string{"-C", "/home/sam/infra", "show", "HEAD:./hosts/block/compose.yaml"}; g.ran.Name != "git" || !slices.Equal(g.ran.Args, want) {
			t.Errorf("%s: ran %s %q, want git %q", name, g.ran.Name, g.ran.Args, want)
		}
		if !g.limited {
			t.Errorf("%s: git ran without its time limit", name)
		}
	}
}

func TestWhenTheComposeFileCannotTellItIsAnError(t *testing.T) {
	broken := errors.New("git can't be run")
	for name, tt := range map[string]struct {
		git  fakeGit
		want string
	}{
		"no git":         {fakeGit{err: broken}, "git can't be run"},
		"no such file":   {fakeGit{result: run.Result{ExitCode: 128, Stderr: []byte("fatal: path 'hosts/block/compose.yaml' does not exist")}}, "check the infra-clone and compose-file settings"},
		"not YAML":       {fakeGit{result: run.Result{Stdout: []byte("services: [")}}, "can't be read"},
		"not a number":   {fakeGit{result: run.Result{Stdout: []byte("services: {minecraft: {deploy: {replicas: none}}}")}}, "can't be read"},
		"not the game's": {fakeGit{result: run.Result{Stdout: []byte("services: {web: {}}")}}, "has no minecraft service"},
	} {
		if _, err := repo(&tt.git).Held(t.Context()); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %v, want it to have %q", name, err, tt.want)
		}
	}
}
