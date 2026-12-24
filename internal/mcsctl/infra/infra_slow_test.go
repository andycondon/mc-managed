//go:build slow

package infra_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/run"
)

// Not parallel: it sets the environment, to keep the owner's git settings out.
func TestAHoldCountsOnceItIsCommitted(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	clone := t.TempDir()
	r := infra.Repo{Runner: run.Exec{}, Clone: clone, ComposeFile: "hosts/block/compose.yaml"}
	git := func(args ...string) {
		t.Helper()
		got, err := r.Runner.Run(t.Context(), run.Command{Name: "git", Args: append([]string{"-C", clone, "-c", "user.name=Sam", "-c", "user.email=sam@example.com"}, args...)})
		if err != nil || got.ExitCode != 0 {
			t.Fatalf("git %v: %v\n%s", args, err, got.Stderr)
		}
	}
	write := func(replicas string) {
		t.Helper()
		path := filepath.Join(clone, r.ComposeFile)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("services:\n  minecraft:\n    deploy:\n      replicas: "+replicas+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, want bool) {
		t.Helper()
		if got, err := r.Held(t.Context()); err != nil || got != want {
			t.Errorf("%s: held is %v, %v, want %v", when, got, err, want)
		}
	}
	git("init")
	write("1")
	git("add", ".")
	git("commit", "-m", "Run the game")
	check("running", false)
	write("0")
	check("edited, and not committed", false)
	git("commit", "-a", "-m", "Hold the game")
	check("held", true)
}
