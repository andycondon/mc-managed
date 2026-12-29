//go:build slow

package infra_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Not parallel: newThrowaway sets the environment.
func TestTheHistoryHasEachReleaseAsItWasCommitted(t *testing.T) {
	w := newThrowaway(t) // its first compose file has too few pins to read
	sample, err := os.ReadFile("testdata/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(w.clone, w.repo.ComposeFile)
	commit := func(message, compose string) {
		t.Helper()
		write(t, path, compose)
		git(t, w.clone, "commit", "--all", "--message", message)
	}
	// With log.showSignature, git log prints what it finds about each signed commit.
	key := filepath.Join(t.TempDir(), "key")
	if got, err := (run.Exec{}).Run(t.Context(), run.Command{Name: "ssh-keygen", Args: []string{"-q", "-t", "ed25519", "-N", "", "-f", key}}); err != nil || got.ExitCode != 0 {
		t.Fatalf("ssh-keygen: %v\n%s", err, got.Stderr)
	}
	for setting, value := range map[string]string{"gpg.format": "ssh", "user.signingKey": key, "commit.gpgSign": "true", "log.showSignature": "true"} {
		git(t, w.clone, "config", setting, value)
	}
	commit("The first release", string(sample))
	first, err := w.repo.Release(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	second := first
	second.ID, second.Minecraft = "26.4.1-20261223-0905", wire.GameVersion{Name: "26.4.1", DataVersion: 5012}
	second.Mods = []release.ModPin{{Project: "stairs", Version: "stNew001"}}

	hold := func(id string) {
		t.Helper()
		if err := w.repo.Hold(t.Context(), "Hold it", hold.Ask{Job: wire.RunUndo, For: id, To: first.ID}); err != nil {
			t.Fatal(err)
		}
	}
	lift := func(to release.Release) {
		t.Helper()
		if err := w.repo.Lift(t.Context(), "Lift it", infra.Pin(to)); err != nil {
			t.Fatal(err)
		}
	}
	hold("undo-1")
	lift(second)
	now, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	commit("A mod to be pinned", strings.Replace(string(now), "stairs:stNew001", "stairs:stNew001,chunky", 1))
	git(t, w.clone, "rm", "--quiet", path)
	git(t, w.clone, "commit", "--message", "Delete it")
	write(t, path, string(now))
	git(t, w.clone, "add", path)
	git(t, w.clone, "commit", "--message", "Put it back")
	hold("undo-2")
	lift(first)
	hold("undo-3")
	lift(second) // so that the history reads differently in each direction

	got, err := w.repo.History(t.Context())
	if want := []release.Release{first, second, second, first, second}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}
}

// Not parallel: newThrowaway sets the environment.
func TestAReleaseAndAnUndoEachCommitTheVersionsLineWithThePins(t *testing.T) {
	w := newThrowaway(t)
	sample, err := os.ReadFile("testdata/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(w.clone, w.repo.ComposeFile)
	// The first release is from before the versions line: its file has no MOTD.
	write(t, path, string(motdLine.ReplaceAll(sample, nil)))
	git(t, w.clone, "commit", "--all", "--message", "The first release")
	first, err := w.repo.Release(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	second := first
	second.ID, second.FabricLoader = "1.21.11-20261223-0905", "0.18.5"
	second.Mods = []release.ModPin{{Project: "stairs", Version: "stNew001"}}

	holdAndLift := func(undo string, to release.Release) {
		t.Helper()
		if err := w.repo.Hold(t.Context(), "Hold it", hold.Ask{Job: wire.RunUndo, For: undo, To: first.ID}); err != nil {
			t.Fatal(err)
		}
		if err := w.repo.Lift(t.Context(), "Lift it", infra.Pin(to)); err != nil {
			t.Fatal(err)
		}
	}
	holdAndLift("undo-1", second)
	now, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The owner gives the description a first line.
	write(t, path, strings.Replace(string(now), `MOTD: "\n`, `MOTD: "Back soon\n`, 1))
	git(t, w.clone, "commit", "--all", "--message", "Say hello")
	history, err := w.repo.History(t.Context())
	if want := []release.Release{first, second}; err != nil || !reflect.DeepEqual(history, want) {
		t.Fatalf("got %+v, %v\nwant %+v", history, err, want)
	}
	holdAndLift("undo-2", history[0])

	// The first release's commit, then a hold, a lift, the owner's, a hold and a lift.
	commits := w.pushed(t)
	if len(commits) != 6 {
		t.Fatalf("the remote has %d commits, want 6: %q", len(commits), commits)
	}
	for _, c := range []struct {
		name string
		lift int
		has  []string
	}{
		{"the release", 2, []string{`MCS_RELEASE: "1.21.11-20261223-0905"`, `FABRIC_LOADER_VERSION: "0.18.5"`, `MODRINTH_PROJECTS: "stairs:stNew001"`, `MOTD: "\nmcs1:0.18.5:stNew001"`}},
		{"the undo", 5, []string{`MCS_RELEASE: "` + first.ID + `"`, `FABRIC_LOADER_VERSION: "0.18.4"`, `MODRINTH_PROJECTS: "distanthorizons:dhOld001,stairs:stOld001"`, `MOTD: "Back soon\nmcs1:0.18.4:dhOld001.stOld001"`}},
	} {
		before, lift := commits[c.lift-1].Compose, commits[c.lift]
		if lift.Message != "Lift it" {
			t.Errorf("%s: the commit is %q, want its lift", c.name, lift.Message)
		}
		for _, line := range c.has {
			if strings.Contains(before, line) || !strings.Contains(lift.Compose, line) {
				t.Errorf("%s: its lift doesn't add %q:\n%s", c.name, line, lift.Compose)
			}
		}
	}
}

func TestTheHistoryOfAFileThatWasNeverCommittedIsEmpty(t *testing.T) {
	w := newThrowaway(t)
	w.repo.ComposeFile = "elsewhere.yaml"
	if got, err := w.repo.History(t.Context()); err != nil || got != nil {
		t.Errorf("got %+v, %v, want none", got, err)
	}
	w.repo.Clone = t.TempDir()
	if got, err := w.repo.History(t.Context()); err == nil || got != nil {
		t.Errorf("not a clone: got %+v, %v, want an error", got, err)
	}
}
