package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/selfupdate"
	"github.com/andycondon/mc-managed/internal/selfupdate/selfupdatetest"
)

func TestUpdateGoesToTheNewestRelease(t *testing.T) {
	p := newPlayer(t)
	p.self, p.releases = selfupdatetest.Installed(t, "mcplay", "0.1.0", true), selfupdatetest.Newer()
	if err := os.MkdirAll(filepath.Dir(p.places.Config), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.places.Config, []byte("settings"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := p.run("update")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "update.txt", stdout)
	selfupdatetest.Holds(t, p.self.Path, "new mcplay")
	selfupdatetest.Holds(t, filepath.Join(filepath.Dir(p.self.Path), "mcsctl"), "old mcsctl")
	selfupdatetest.Holds(t, p.places.Config, "settings")
}

func TestUpdateSaysWhenItIsTheNewest(t *testing.T) {
	p := newPlayer(t)
	p.self, p.releases = selfupdatetest.Installed(t, "mcplay", "0.2.0", true), selfupdatetest.Newer()
	code, stdout, stderr := p.run("update")
	if code != 0 || stdout != "mcplay is already the newest, 0.2.0.\n" || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	selfupdatetest.Holds(t, p.self.Path, "old mcplay")
}

func TestUpdateLeavesACopyBuiltByHand(t *testing.T) {
	p := newPlayer(t)
	p.self, p.releases = selfupdatetest.Installed(t, "mcplay", "0.2.0-3-g1a2b3c4", false), selfupdatetest.Newer()
	code, stdout, stderr := p.run("update")
	want := "mcplay: not updated, so mcplay is as it was: " + selfupdate.ByHandError{Program: "mcplay", Version: "0.2.0-3-g1a2b3c4"}.Error() + "\n"
	if code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	selfupdatetest.Holds(t, p.self.Path, "old mcplay")
}

// newerRelease has mcplay v0.2.0 as the newest release.
func newerRelease() *selfupdatetest.GitHub {
	return selfupdatetest.Release("v0.2.0", map[string][]byte{"mcplay-darwin-arm64": []byte("new mcplay")})
}

// installed is a Mac ready to play, with the released mcplay v0.1.0 and a newer
// release to get.
func installed(t *testing.T) player {
	t.Helper()
	p := launching(t)
	p.self, p.releases = selfupdatetest.Installed(t, "mcplay", "v0.1.0", true), newerRelease()
	return p
}

// startWithoutALook is what a start says when nothing is looked for: that of a
// copy built by hand.
func startWithoutALook(t *testing.T) (stdout, stderr string) {
	t.Helper()
	code, stdout, stderr := launching(t).run()
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	return stdout, stderr
}

func TestAStartUpdatesFirst(t *testing.T) {
	const file = "try.json"
	for _, row := range []struct {
		name string
		args []string
		want run.Command
	}{
		{"mcplay", nil, joining("light")},
		{"mcplay light", []string{"light"}, joining("light")},
		{"mcplay light --try", []string{"light", "--try", file}, joiningTry("light")},
	} {
		t.Run(row.name, func(t *testing.T) {
			p := installed(t)
			p.writeSet(file, pack.Set{Minecraft: "1.21.11"})
			var (
				started        []string
				code           int
				stdout, stderr string
			)
			// The new version gets the same arguments.
			p.restart = func(program string) error {
				started = append(started, program)
				selfupdatetest.Holds(t, program, "new mcplay")
				if got := p.opened(); len(got) != 0 {
					t.Errorf("the old version opened %v", got)
				}
				next := p
				next.updated, next.self.Version, next.restart = true, "v0.2.0", nil
				code, stdout, stderr = next.run(row.args...)
				return nil
			}
			oldCode, oldStdout, oldStderr := p.run(row.args...)
			if oldCode != 0 || oldStdout != "mcplay updated itself from v0.1.0 to v0.2.0.\n" || oldStderr != "mcplay: downloading mcplay v0.2.0\n" {
				t.Errorf("exit %d, stdout %q, stderr %q", oldCode, oldStdout, oldStderr)
			}
			if code != 0 {
				t.Errorf("the new version: exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if want := []string{p.self.Path}; !reflect.DeepEqual(started, want) {
				t.Errorf("started %v, want %v", started, want)
			}
			if got, want := p.opened(), []run.Command{row.want}; !reflect.DeepEqual(got, want) {
				t.Errorf("opened %v, want %v", got, want)
			}
		})
	}
}

func TestAStartUpdatesBeforeReadingTheSettings(t *testing.T) {
	p := installed(t)
	if err := os.WriteFile(p.places.Config, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.restart = func(string) error { return nil }
	if code, _, stderr := p.run(); code != 0 {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	selfupdatetest.Holds(t, p.self.Path, "new mcplay")
}

func TestAStartWithNothingNewSaysNothing(t *testing.T) {
	wantStdout, wantStderr := startWithoutALook(t)
	p := installed(t)
	p.self.Version = "v0.2.0"
	code, stdout, stderr := p.run()
	if code != 0 || stdout != wantStdout || stderr != wantStderr {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if len(p.releases.Asked) == 0 {
		t.Error("nothing was looked for")
	}
	selfupdatetest.Holds(t, p.self.Path, "old mcplay")
}

func TestAStartGoesOnWhenTheLookComesToNothing(t *testing.T) {
	for _, row := range []struct {
		name  string
		fault func(*player)
	}{
		{"GitHub can't be reached", func(p *player) { p.releases.Down = true }},
		{"GitHub doesn't answer", func(p *player) { p.releases.Silent, p.lookLimit = "all", 20*time.Millisecond }},
		{"the answer makes no sense", func(p *player) { p.releases.Nonsense = true }},
	} {
		t.Run(row.name, func(t *testing.T) {
			wantStdout, wantStderr := startWithoutALook(t)
			p := installed(t)
			row.fault(&p)
			code, stdout, stderr := p.run()
			said := "mcplay: couldn't look for a new version of mcplay, so this start goes on with v0.1.0; `mcplay update` says why\n"
			if code != 0 || stdout != wantStdout || stderr != said+wantStderr {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if got, want := p.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
				t.Errorf("opened %v, want %v", got, want)
			}
			selfupdatetest.Holds(t, p.self.Path, "old mcplay")
		})
	}
}

func TestAStartGoesOnWhenTheUpdateFails(t *testing.T) {
	const program = "mcplay-darwin-arm64"
	for _, row := range []struct {
		name  string
		fault func(*player)
		why   string
	}{
		{"the download stops partway", func(p *player) { p.releases.Cut = program }, "the download stopped partway"},
		{"the download doesn't match its checksum", func(p *player) { p.releases.Files[program] = []byte("other") },
			"doesn't match the release's checksum"},
		{"the download never answers", func(p *player) { p.releases.Silent, p.updateLimit = program, 200*time.Millisecond },
			"didn't answer in time"},
	} {
		t.Run(row.name, func(t *testing.T) {
			wantStdout, wantStderr := startWithoutALook(t)
			p := installed(t)
			row.fault(&p)
			code, stdout, stderr := p.run()
			said := "mcplay: downloading mcplay v0.2.0\nmcplay: warning: not updated, so mcplay is as it was: "
			if code != 0 || stdout != wantStdout || !strings.HasPrefix(stderr, said) ||
				!strings.Contains(stderr, row.why) || !strings.HasSuffix(stderr, "\n"+wantStderr) {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if got, want := p.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
				t.Errorf("opened %v, want %v", got, want)
			}
			selfupdatetest.Holds(t, p.self.Path, "old mcplay")
		})
	}
}

func TestAStartLeavesACopyBuiltByHand(t *testing.T) {
	p := installed(t)
	p.self.Released = false
	code, stdout, stderr := p.run()
	if code != 0 || strings.Contains(stdout+stderr, "new version") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if len(p.releases.Asked) != 0 {
		t.Errorf("%d requests were made", len(p.releases.Asked))
	}
	selfupdatetest.Holds(t, p.self.Path, "old mcplay")
}

func TestOneStartUpdatesAtMostOnce(t *testing.T) {
	// As when a newer release still came out after the update.
	p := installed(t)
	p.updated = true
	if code, _, stderr := p.run(); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if len(p.releases.Asked) != 0 {
		t.Errorf("%d requests were made", len(p.releases.Asked))
	}
	if got, want := p.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestAStartGoesOnWhenTheNewVersionCannotBeStarted(t *testing.T) {
	wantStdout, wantStderr := startWithoutALook(t)
	p := installed(t)
	p.restart = func(string) error { return errors.New("exec format error") }
	code, stdout, stderr := p.run()
	said := "mcplay: downloading mcplay v0.2.0\n" +
		"mcplay: warning: the new mcplay couldn't be started, so this start goes on with v0.1.0: exec format error\n"
	if code != 0 || stdout != "mcplay updated itself from v0.1.0 to v0.2.0.\n"+wantStdout || stderr != said+wantStderr {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got, want := p.opened(), []run.Command{joining("light")}; !reflect.DeepEqual(got, want) {
		t.Errorf("opened %v, want %v", got, want)
	}
}

func TestOnlyAStartLooks(t *testing.T) {
	p := installed(t)
	p.writeSet("set.json", pack.Set{Minecraft: "1.21.11"})
	for _, args := range [][]string{{"add", "light", "set.json"}, {"config"}} {
		if code, _, stderr := p.run(args...); code != 0 {
			t.Errorf("mcplay %v: exit %d, stderr %q", args, code, stderr)
		}
	}
	if len(p.releases.Asked) != 0 {
		t.Errorf("%d requests were made", len(p.releases.Asked))
	}
}
