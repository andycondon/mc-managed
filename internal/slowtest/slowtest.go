//go:build slow

// Package slowtest helps the tests that run another program. Every file in it has
// the slow build tag, so a test that uses it without the tag doesn't build.
package slowtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run runs a program in folder, and returns all it printed. The error is the
// program's own failure, for the test to judge.
func Run(t *testing.T, folder, name string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = folder
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// ResticOnPath puts the restic that tools/restic/go.mod pins first on the PATH of
// the whole test program, building it when Go's build cache lacks it. A package
// calls it once, so that its tests can run in parallel:
//
//	func TestMain(m *testing.M) {
//		if err := slowtest.ResticOnPath(); err != nil {
//			log.Fatal(err)
//		}
//		m.Run()
//	}
func ResticOnPath() error {
	module, err := output("go", "env", "GOMOD")
	if err != nil {
		return err
	}
	pin := filepath.Join(filepath.Dir(module), "tools", "restic", "go.mod")
	// With -n, go tool builds restic and prints where it is, without running it.
	restic, err := output("go", "tool", "-modfile="+pin, "-n", "restic")
	if err != nil {
		return err
	}
	return os.Setenv("PATH", filepath.Dir(restic)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// output returns what a program wrote to stdout, without the last line's end.
func output(name string, args ...string) (string, error) {
	var stderr strings.Builder
	cmd := exec.Command(name, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, stderr.String())
	}
	return strings.TrimSpace(string(out)), nil
}
