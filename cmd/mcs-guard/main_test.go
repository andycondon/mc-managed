package main

import (
	"bytes"
	"maps"
	"os"
	"strings"
	"testing"
)

// good is an environment that no job refuses.
var good = map[string]string{
	"MCS_STORE_ID":              "4f1c0a9be2d37586b0c1d2e3f4a5968778695a4b3c2d1e0ffedcba9876543210",
	"MCS_MIN_FREE_DISK":         "20G",
	"MCS_WARN_IF_NO_BACKUP_FOR": "36h",
	"MCS_WARN_IF_NO_COPY_FOR":   "3d",
	"MCS_KEEP_DAILY":            "7",
	"MCS_KEEP_WEEKLY":           "4",
	"MCS_KEEP_MONTHLY":          "6",
	"RCON_PASSWORD":             "a password",
}

// mcsGuard runs mcs-guard with args and the environment env, in an empty folder: no
// world, no store, no config.
func mcsGuard(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	empty := t.TempDir()
	t.Chdir(empty)
	t.Setenv("HOME", empty)
	var out, errOut bytes.Buffer
	code = newApp(outside{getenv: func(name string) string { return env[name] }}).Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// The golden file is the whole list of mcs-guard's commands, so one that does
// what itzg does, or that builds something, can't be added unseen.
func TestHelpListsTheCommandsAndWhatEachIsFor(t *testing.T) {
	want, err := os.ReadFile("testdata/help.txt")
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := mcsGuard(t, nil, "--help")
	if code != 0 || stderr != "" || stdout != string(want) {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant testdata/help.txt:\n%s", code, stderr, stdout, want)
	}
}

func TestAJobWithNoCommandFails(t *testing.T) {
	code, stdout, stderr := mcsGuard(t, nil)
	if code != 2 || stdout != "" || !strings.Contains(stderr, "no command was given, so nothing was done") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestVersion(t *testing.T) {
	if code, stdout, _ := mcsGuard(t, nil, "--version"); code != 0 || stdout != "mcs-guard dev\n" {
		t.Errorf("exit %d, stdout %q", code, stdout)
	}
}

func TestABadSettingStopsEachJobBeforeItStarts(t *testing.T) {
	bad := maps.Clone(good)
	bad["MCS_STORE_ID"], bad["MCS_MIN_FREE_DISK"] = "mine", "lots"
	// restore needs its backup to get as far as its settings.
	for _, args := range [][]string{{"backup"}, {"protect"}, {"undo"}, {"status"}, {"record-copy"}, {"restore", "1f0c2d3e"}, {"backup-terrain"}} {
		job := args[0]
		code, stdout, stderr := mcsGuard(t, bad, args...)
		if code != 2 || stdout != "" {
			t.Errorf("%s: exit %d, stdout %q, want exit 2 and nothing on stdout", job, code, stdout)
		}
		lines := strings.Split(stderr, "\n")
		if len(lines) != 4 || lines[0] != "mcs-guard: the "+job+" job's settings in the host's compose file need putting right in the infra repo, and the job run again once that is deployed:" ||
			!strings.HasPrefix(lines[1], `MCS_STORE_ID is "mine"`) || !strings.HasPrefix(lines[2], `MCS_MIN_FREE_DISK is "lots"`) {
			t.Errorf("%s: stderr doesn't name both settings and nothing else:\n%s", job, stderr)
		}
	}
}

func TestAJobsHelpNeedsNoSettings(t *testing.T) {
	if code, stdout, stderr := mcsGuard(t, nil, "backup", "--help"); code != 0 || stdout == "" || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
