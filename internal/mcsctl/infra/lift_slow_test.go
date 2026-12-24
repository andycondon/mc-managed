//go:build slow

package infra_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold/holdtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/wire"
)

// throwaway is an infra repo made for one test: a bare repo to push to, and a
// clone of it whose last commit holds the game.
type throwaway struct {
	remote string
	clone  string
	repo   infra.Repo
}

// newThrowaway sets the environment, to keep the owner's git settings out, so
// tests that use it aren't parallel.
func newThrowaway(t *testing.T) throwaway {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	folder := t.TempDir()
	w := throwaway{remote: filepath.Join(folder, "remote.git"), clone: filepath.Join(folder, "clone")}
	w.repo = infra.Repo{Runner: run.Exec{}, Clone: w.clone, ComposeFile: "hosts/block/compose.yaml"}
	git(t, folder, "init", "--bare", "--initial-branch=main", w.remote)
	git(t, folder, "clone", w.remote, w.clone)
	git(t, w.clone, "config", "user.name", "Sam")
	git(t, w.clone, "config", "user.email", "sam@example.com")
	write(t, filepath.Join(w.clone, w.repo.ComposeFile), holdtest.Held)
	write(t, filepath.Join(w.clone, "notes.md"), "Mine\n")
	write(t, filepath.Join(w.clone, "Makefile"), "check:\n\t@! git diff --cached | grep REFUSED\n")
	git(t, w.clone, "add", ".")
	git(t, w.clone, "commit", "--message", "Hold the game")
	git(t, w.clone, "push")
	return w
}

// pushed lists the commits that the remote has since the hold, the oldest first.
func (w throwaway) pushed(t *testing.T) []holdtest.Commit {
	t.Helper()
	var commits []holdtest.Commit
	for _, id := range strings.Fields(git(t, w.remote, "rev-list", "--reverse", "main"))[1:] {
		commits = append(commits, holdtest.Commit{
			Message: strings.TrimSpace(git(t, w.remote, "log", "-1", "--format=%B", id)),
			Compose: git(t, w.remote, "show", id+":"+w.repo.ComposeFile),
		})
	}
	return commits
}

func git(t *testing.T, folder string, args ...string) string {
	t.Helper()
	got, err := run.Exec{}.Run(t.Context(), run.Command{Name: "git", Args: append([]string{"-C", folder}, args...)})
	if err != nil || got.ExitCode != 0 {
		t.Fatalf("git %v: %v\n%s", args, err, got.Stderr)
	}
	return string(got.Stdout)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTheInfraRepoKeepsTheContract(t *testing.T) {
	holdtest.TestRepo(t, func(t *testing.T) (hold.Repo, func() []holdtest.Commit) {
		w := newThrowaway(t)
		return w.repo, func() []holdtest.Commit { return w.pushed(t) }
	})
}

func TestLiftLeavesTheOwnersOtherEditsAlone(t *testing.T) {
	w := newThrowaway(t)
	write(t, filepath.Join(w.clone, "notes.md"), "Mine, edited\n")
	git(t, w.clone, "add", "notes.md")
	if err := w.repo.Lift(t.Context(), "Lift it", nil); err != nil {
		t.Fatal(err)
	}
	if got := git(t, w.clone, "show", "--name-only", "--format=", "HEAD"); got != w.repo.ComposeFile+"\n" {
		t.Errorf("committed %q, want only the compose file", got)
	}
	if got := git(t, w.clone, "status", "--porcelain"); got != "M  notes.md\n" {
		t.Errorf("git status is %q, want the edit to notes.md still staged", got)
	}
}

// kimPushes has another clone push a commit, so that w's is behind.
func (w throwaway) kimPushes(t *testing.T) {
	t.Helper()
	other := filepath.Join(filepath.Dir(w.clone), "other")
	git(t, filepath.Dir(w.clone), "clone", w.remote, other)
	git(t, other, "-c", "user.name=Kim", "-c", "user.email=kim@example.com", "commit", "--allow-empty", "--message", "Kim's")
	git(t, other, "push")
}

func TestAHoldInACloneThatIsBehindIsNotMadeUntilAPull(t *testing.T) {
	w := newThrowaway(t)
	if err := w.repo.Lift(t.Context(), "Lift it", nil); err != nil {
		t.Fatal(err)
	}
	w.kimPushes(t)
	again := func() error {
		return w.repo.Hold(t.Context(), "Hold it", wire.RunProtect, map[string]string{"MCS_NEXT_RELEASE": "new"})
	}
	if err := again(); !errors.Is(err, hold.ErrBehind) || errors.As(err, new(hold.PushError)) || errors.Is(err, hold.ErrCommitLeft) {
		t.Errorf("got %v, want only hold.ErrBehind", err)
	}
	if held, err := w.repo.Held(t.Context()); err != nil || held {
		t.Errorf("held is %v, %v, want false", held, err)
	}
	if got := w.pushed(t); len(got) != 2 || got[1].Message != "Kim's" {
		t.Errorf("the remote has %q, want no hold", got)
	}
	git(t, w.clone, "pull")
	if err := again(); err != nil {
		t.Errorf("after a pull: %v", err)
	}
	if got := w.pushed(t); len(got) != 3 || got[2] != (holdtest.Commit{Message: "Hold it", Compose: holdtest.Held}) {
		t.Errorf("the remote has %q, want the hold last", got)
	}
}

func TestAPushThatIsRefusedLeavesTheGameHeld(t *testing.T) {
	w := newThrowaway(t)
	w.kimPushes(t)
	write(t, filepath.Join(w.clone, "notes.md"), "Mine, edited\n")
	write(t, filepath.Join(w.clone, "new.md"), "New\n")
	git(t, w.clone, "add", "notes.md", "new.md")

	err := w.repo.Lift(t.Context(), "Lift it", holdtest.Pin)
	if !errors.Is(err, hold.ErrBehind) {
		t.Errorf("got %v, want hold.ErrBehind", err)
	}
	if held, err := w.repo.Held(t.Context()); err != nil || !held {
		t.Errorf("held is %v, %v, want true", held, err)
	}
	if got := git(t, w.clone, "status", "--porcelain"); got != "A  new.md\nM  notes.md\n" {
		t.Errorf("git status is %q, want only the owner's edits, still staged", got)
	}
	if got := w.pushed(t); len(got) != 1 || got[0].Message != "Kim's" {
		t.Errorf("the remote has %q, want only Kim's commit", got)
	}
}

func TestACommitThatTheInfraReposCheckRefusesIsNotMade(t *testing.T) {
	w := newThrowaway(t)
	hook := filepath.Join(w.clone, ".git", "hooks", "pre-commit")
	write(t, hook, "#!/bin/sh\necho 'the check says no'\nexit 1\n")
	if err := os.Chmod(hook, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := w.repo.Lift(t.Context(), "Lift it", nil); err == nil || !strings.Contains(err.Error(), "the check says no") {
		t.Errorf("got %v, want what the check said", err)
	}
	if got := git(t, w.clone, "status", "--porcelain"); got != "" {
		t.Errorf("git status is %q, want nothing changed", got)
	}
	if got := w.pushed(t); got != nil {
		t.Errorf("pushed %q, want nothing", got)
	}
}

// The Makefile of the throwaway repo refuses a staged change with REFUSED in it.
func TestACommitThatMakeCheckRefusesIsNotMade(t *testing.T) {
	w := newThrowaway(t)
	err := w.repo.Hold(t.Context(), "Hold it", wire.RunProtect, map[string]string{"MCS_NEXT_RELEASE": "REFUSED"})
	if err == nil || !strings.Contains(err.Error(), `+      MCS_NEXT_RELEASE: "REFUSED"`) {
		t.Errorf("got %v, want what the check said of the staged change", err)
	}
	if got := git(t, w.clone, "status", "--porcelain"); got != "" {
		t.Errorf("git status is %q, want nothing changed", got)
	}
	if got := w.pushed(t); got != nil {
		t.Errorf("pushed %q, want nothing", got)
	}
}

func TestACommitThatIsMadeThoughGitFailsIsTakenBack(t *testing.T) {
	w := newThrowaway(t)
	hook := filepath.Join(w.clone, ".git", "hooks", "post-commit")
	write(t, hook, "#!/bin/sh\nkill $PPID\n") // git itself, once it has committed
	if err := os.Chmod(hook, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := w.repo.Lift(t.Context(), "Lift it", holdtest.Pin); err == nil || !strings.Contains(err.Error(), "git commit in the infra repo's clone: ") {
		t.Errorf("got %v, want that git commit failed", err)
	}
	if held, err := w.repo.Held(t.Context()); err != nil || !held {
		t.Errorf("held is %v, %v, want true", held, err)
	}
	if got := git(t, w.clone, "reflog", "--format=%gs", "-2"); !strings.Contains(got, "commit: Lift it") {
		t.Errorf("the last moves of HEAD are %q, want a commit that was taken back", got)
	}
	if got := git(t, w.clone, "status", "--porcelain"); got != "" {
		t.Errorf("git status is %q, want nothing changed", got)
	}
	if got := w.pushed(t); got != nil {
		t.Errorf("pushed %q, want nothing", got)
	}
}

func TestAPushThatFailsWithTheIndexLockedLeavesTheGameHeld(t *testing.T) {
	w := newThrowaway(t)
	hook, lock := filepath.Join(w.clone, ".git", "hooks", "pre-push"), filepath.Join(w.clone, ".git", "index.lock")
	write(t, hook, "#!/bin/sh\n: > .git/index.lock\nexit 1\n")
	if err := os.Chmod(hook, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := w.repo.Lift(t.Context(), "Lift it", holdtest.Pin); err == nil || errors.Is(err, hold.ErrCommitLeft) {
		t.Errorf("got %v, want an error, with the commit taken back", err)
	}
	if held, err := w.repo.Held(t.Context()); err != nil || !held {
		t.Errorf("held is %v, %v, want true", held, err)
	}
	for _, path := range []string{hook, lock} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.repo.Lift(t.Context(), "Lift it again", nil); err != nil {
		t.Errorf("the next one: %v", err)
	}
	if got := w.pushed(t); len(got) != 1 || got[0] != (holdtest.Commit{Message: "Lift it again", Compose: holdtest.Lifted}) {
		t.Errorf("pushed %q, want only the next one's commit", got)
	}
}

// hurried is a run.Runner that can stop a git commit, as the time limit does.
type hurried struct {
	run.Exec
	limit context.Context // ends when the commit's time is up
}

func (h hurried) Run(ctx context.Context, c run.Command) (run.Result, error) {
	if c.Args[2] == "commit" { // after -C and the clone
		ctx = h.limit
	}
	return h.Exec.Run(ctx, c)
}

func TestLiftWorksAgainAfterItWasStoppedInACommit(t *testing.T) {
	for name, timeIsUp := range map[string]bool{"the owner stops it": false, "its time is up": true} {
		t.Run(name, func(t *testing.T) {
			w := newThrowaway(t)
			// The infra repo's check says that it began, then waits to be let go on.
			began, goOn := filepath.Join(w.clone, ".git", "began"), filepath.Join(w.clone, ".git", "go-on")
			for _, pipe := range []string{began, goOn} {
				if err := syscall.Mkfifo(pipe, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			hook := filepath.Join(w.clone, ".git", "hooks", "pre-commit")
			write(t, hook, "#!/bin/sh\nexec >/dev/null 2>&1\n: > .git/began\nread -r _ < .git/go-on\nexit 0\n")
			if err := os.Chmod(hook, 0o700); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stopped := w.repo
			if timeIsUp {
				stopped.Runner = hurried{limit: ctx}
				ctx = t.Context()
			}
			go func() {
				_, _ = os.ReadFile(began) // waits for the check to open it
				cancel()
				if !timeIsUp {
					_ = os.WriteFile(goOn, []byte("\n"), 0o600)
				}
			}()
			if err := stopped.Lift(ctx, "Lift it", nil); err == nil || !strings.Contains(err.Error(), "was stopped") {
				t.Errorf("got %v, want that git was stopped", err)
			}
			if held, err := w.repo.Held(t.Context()); err != nil || !held {
				t.Errorf("held is %v, %v, want true", held, err)
			}
			if got := git(t, w.clone, "status", "--porcelain"); got != "" {
				t.Errorf("git status is %q, want nothing changed", got)
			}

			if err := os.Remove(hook); err != nil {
				t.Fatal(err)
			}
			if err := w.repo.Lift(t.Context(), "Lift it again", nil); err != nil {
				t.Errorf("the next one: %v", err)
			}
			if got := w.pushed(t); len(got) != 1 || got[0] != (holdtest.Commit{Message: "Lift it again", Compose: holdtest.Lifted}) {
				t.Errorf("pushed %q, want only the next one's commit", got)
			}
		})
	}
}
