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

func TestTheRepoBuildsItsThreeProgramsAndNoOther(t *testing.T) {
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
	if want := []string{"mcplay", "mcs-guard", "mcsctl"}; !slices.Equal(names, want) {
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

func TestEachProgramKeepsItsOwnSettings(t *testing.T) {
	// The programs are built before HOME changes, which go goes by.
	dist := t.TempDir()
	output(t, "make", "build", "DIST="+dist)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	settings, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	// Written by hand: `mcsctl install` would set up a real hourly job.
	for program, config := range map[string]string{
		"mcsctl": `{
			"ssh-name": "host",
			"stack": "minecraft",
			"exchange-folder": "/srv/exchange",
			"api-port": "8080",
			"infra-clone": "/srv/infra",
			"compose-file": "host/minecraft/compose.yaml",
			"allowed-licences": "MIT",
			"offsite-store": "/srv/offsite",
			"offsite-store-id": "` + strings.Repeat("a", 64) + `"
		}`,
		"mcplay": `{"pack": "shaders", "game-address": "play.example.com"}`,
	} {
		folder := filepath.Join(settings, program)
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "config.json"), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mcsctl := func(args ...string) string {
		t.Helper()
		return output(t, filepath.Join(dist, "mcsctl"), args...)
	}
	mcplay := func(args ...string) string {
		t.Helper()
		return output(t, filepath.Join(dist, "mcplay"), args...)
	}

	owners := mcsctl("config")
	mcplay("config", "set", "pack", "light")
	players := mcplay("config")
	if !strings.Contains(players, "light") {
		t.Errorf("mcplay config doesn't show its change:\n%s", players)
	}
	if got := mcsctl("config"); got != owners {
		t.Errorf("mcsctl config printed\n%s\nafter mcplay's change, want\n%s", got, owners)
	}

	mcsctl("config", "set", "stack", "other-stack")
	if got := mcsctl("config"); !strings.Contains(got, "other-stack") {
		t.Errorf("mcsctl config doesn't show its change:\n%s", got)
	}
	if got := mcplay("config"); got != players {
		t.Errorf("mcplay config printed\n%s\nafter mcsctl's change, want\n%s", got, players)
	}
}
