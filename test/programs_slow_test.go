//go:build slow

package test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// output runs a program at the repo's root and returns what it wrote to
// stdout. The test fails, showing stderr, when the program does.
func output(t *testing.T, name string, args ...string) string {
	t.Helper()
	var stderr strings.Builder
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = root
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, stderr.String())
	}
	return string(out)
}

func TestTheRepoBuildsItsTwoProgramsAndNoOther(t *testing.T) {
	t.Parallel()
	dist := t.TempDir()
	output(t, "make", "build", "DIST="+dist, "VERSION=1.2.3")
	built, err := os.ReadDir(dist)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range built {
		names = append(names, entry.Name())
	}
	if want := []string{"mcs-guard", "mcsctl"}; !slices.Equal(names, want) {
		t.Fatalf("make build made %v, want %v", names, want)
	}
	for _, name := range names {
		if got, want := output(t, filepath.Join(dist, name), "--version"), name+" 1.2.3\n"; got != want {
			t.Errorf("%s --version printed %q, want %q", name, got, want)
		}
	}
}

func TestMcsGuardReadsItsSettingsFromTheEnvironment(t *testing.T) {
	t.Parallel()
	dist := t.TempDir()
	output(t, "make", "build", "DIST="+dist)
	var stderr strings.Builder
	cmd := exec.CommandContext(t.Context(), filepath.Join(dist, "mcs-guard"), "backup")
	cmd.Env = append(os.Environ(), "MCS_KEEP_DAILY=many")
	cmd.Stderr = &stderr
	err := cmd.Run()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 2 || !strings.Contains(stderr.String(), `MCS_KEEP_DAILY is "many"`) {
		t.Errorf("got %v, want exit 2 with MCS_KEEP_DAILY named as bad on stderr:\n%s", err, stderr.String())
	}
}
