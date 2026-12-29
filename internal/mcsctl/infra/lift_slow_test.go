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
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/wire"
)

// heldFile is a compose file that holds the game for the release "new". It has too
// few pins for another release to be put in it. liftedFile is the same file once
// the hold is lifted.
const (
	heldFile = `services:
  minecraft:
    environment:
      MCS_RELEASE: old
    deploy:
      replicas: 0
  protect:
    environment:
      MCS_NEXT_RELEASE: "new"
      MCS_NEXT_VERSION: ""
      MCS_NEXT_DATA_VERSION: "0"
      MCS_ACCEPT_CUT_STOP: ""
`
	liftedFile = `services:
  minecraft:
    environment:
      MCS_RELEASE: old
    deploy:
      replicas: 1
  protect:
    environment:
      MCS_NEXT_RELEASE: ""
      MCS_NEXT_VERSION: ""
      MCS_NEXT_DATA_VERSION: ""
      MCS_ACCEPT_CUT_STOP: ""
`
)

// newer is another release, which needs a file with a place for each pin.
var newer = &release.Release{
	ID:             "26.4.1-20261223-0905",
	Minecraft:      wire.GameVersion{Name: "26.4.1", DataVersion: 5012},
	Image:          release.Image{Tag: "2026.12.1-java25", Digest: "sha256:" + strings.Repeat("2", 64)},
	FabricLoader:   "0.19.0",
	FabricLauncher: "1.1.1",
	Mods:           []release.ModPin{{Project: "stairs", Version: "stNew001"}},
}

// sampleFiles returns package infra's sample file, and the same file with the game
// held.
func sampleFiles(t *testing.T) (sample, held string) {
	t.Helper()
	text, err := os.ReadFile("testdata/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sample = string(text)
	return sample, strings.Replace(sample, "replicas: 1 # 0 holds the game", "replicas: 0 # 0 holds the game", 1)
}

// pushedCommit is one commit that the remote has, with the whole compose file.
type pushedCommit struct {
	Message string
	Compose string
}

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
	return newThrowawayWith(t, heldFile)
}

// newThrowawayWith is newThrowaway with compose as the first compose file.
func newThrowawayWith(t *testing.T, compose string) throwaway {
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
	write(t, filepath.Join(w.clone, w.repo.ComposeFile), compose)
	write(t, filepath.Join(w.clone, "notes.md"), "Mine\n")
	write(t, filepath.Join(w.clone, "Makefile"), "check:\n\t@! git diff --cached | grep REFUSED\n")
	git(t, w.clone, "add", ".")
	git(t, w.clone, "commit", "--message", "Hold the game")
	git(t, w.clone, "push")
	return w
}

// pushed lists the commits that the remote has since the hold, the oldest first.
func (w throwaway) pushed(t *testing.T) []pushedCommit {
	t.Helper()
	var commits []pushedCommit
	for _, id := range strings.Fields(git(t, w.remote, "rev-list", "--reverse", "main"))[1:] {
		commits = append(commits, pushedCommit{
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
	holdtest.TestRepo(t, func(t *testing.T) (hold.Repo, release.Release, func() []holdtest.Commit) {
		_, held := sampleFiles(t)
		w := newThrowawayWith(t, held)
		current := read(t, held).release
		return w.repo, current, func() []holdtest.Commit {
			var commits []holdtest.Commit
			for _, c := range w.pushed(t) {
				file := read(t, c.Compose)
				commits = append(commits, holdtest.Commit{Message: c.Message, Held: file.held, Pins: file.release})
			}
			return commits
		}
	})
}

// read says what a compose file holds and pins.
func read(t *testing.T, compose string) (file struct {
	held    bool
	release release.Release
}) {
	t.Helper()
	r := repo(&fakeGit{result: run.Result{Stdout: []byte(compose)}})
	var err error
	if file.held, err = r.Held(t.Context()); err != nil {
		t.Fatal(err)
	}
	if file.release, err = r.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	return file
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
		return w.repo.Hold(t.Context(), "Hold it", hold.Ask{Job: wire.RunProtect, For: "new"})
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
	if got := w.pushed(t); len(got) != 3 || got[2] != (pushedCommit{Message: "Hold it", Compose: heldFile}) {
		t.Errorf("the remote has %q, want the hold last", got)
	}
}

func TestAPushThatIsRefusedLeavesTheGameHeld(t *testing.T) {
	_, held := sampleFiles(t)
	w := newThrowawayWith(t, held)
	w.kimPushes(t)
	write(t, filepath.Join(w.clone, "notes.md"), "Mine, edited\n")
	write(t, filepath.Join(w.clone, "new.md"), "New\n")
	git(t, w.clone, "add", "notes.md", "new.md")

	err := w.repo.Lift(t.Context(), "Lift it", newer)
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
		t.Errorf("pushed %+v, want nothing", got)
	}
}

// The Makefile of the throwaway repo refuses a staged change with REFUSED in it.
func TestACommitThatMakeCheckRefusesIsNotMade(t *testing.T) {
	w := newThrowaway(t)
	err := w.repo.Hold(t.Context(), "Hold it", hold.Ask{Job: wire.RunProtect, For: "REFUSED"})
	if err == nil || !strings.Contains(err.Error(), `+      MCS_NEXT_RELEASE: "REFUSED"`) {
		t.Errorf("got %v, want what the check said of the staged change", err)
	}
	if got := git(t, w.clone, "status", "--porcelain"); got != "" {
		t.Errorf("git status is %q, want nothing changed", got)
	}
	if got := w.pushed(t); got != nil {
		t.Errorf("pushed %+v, want nothing", got)
	}
}

func TestACommitThatIsMadeThoughGitFailsIsTakenBack(t *testing.T) {
	_, held := sampleFiles(t)
	w := newThrowawayWith(t, held)
	hook := filepath.Join(w.clone, ".git", "hooks", "post-commit")
	write(t, hook, "#!/bin/sh\nkill $PPID\n") // git itself, once it has committed
	if err := os.Chmod(hook, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := w.repo.Lift(t.Context(), "Lift it", newer); err == nil || !strings.Contains(err.Error(), "git commit in the infra repo's clone: ") {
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
		t.Errorf("pushed %+v, want nothing", got)
	}
}

func TestAPushThatFailsWithTheIndexLockedLeavesTheGameHeld(t *testing.T) {
	sample, held := sampleFiles(t)
	w := newThrowawayWith(t, held)
	hook, lock := filepath.Join(w.clone, ".git", "hooks", "pre-push"), filepath.Join(w.clone, ".git", "index.lock")
	write(t, hook, "#!/bin/sh\n: > .git/index.lock\nexit 1\n")
	if err := os.Chmod(hook, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := w.repo.Lift(t.Context(), "Lift it", newer); err == nil || errors.Is(err, hold.ErrCommitLeft) {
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
	if got := w.pushed(t); len(got) != 1 || got[0] != (pushedCommit{Message: "Lift it again", Compose: sample}) {
		t.Errorf("pushed %+v, want only the next one's commit", got)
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
			if got := w.pushed(t); len(got) != 1 || got[0] != (pushedCommit{Message: "Lift it again", Compose: liftedFile}) {
				t.Errorf("pushed %+v, want only the next one's commit", got)
			}
		})
	}
}
