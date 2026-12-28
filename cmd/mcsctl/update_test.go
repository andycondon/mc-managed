package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/selfupdate"
	"github.com/andycondon/mc-managed/internal/selfupdate/selfupdatetest"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestUpdateGoesToTheNewestRelease(t *testing.T) {
	o := newOwner(t)
	o.self, o.releases = selfupdatetest.Installed(t, "mcsctl", "0.1.0", true), selfupdatetest.Newer()
	if err := os.MkdirAll(filepath.Dir(o.places.Config), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.places.Config, []byte("settings"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := o.run("update")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "update.txt", stdout)
	selfupdatetest.Holds(t, o.self.Path, "new mcsctl")
	selfupdatetest.Holds(t, filepath.Join(filepath.Dir(o.self.Path), "mcplay"), "old mcplay")
	selfupdatetest.Holds(t, o.places.Config, "settings")
}

func TestUpdateThatFailsSaysWhy(t *testing.T) {
	o := newOwner(t)
	o.self, o.releases = selfupdatetest.Installed(t, "mcsctl", "0.1.0", true), selfupdatetest.Newer()
	o.releases.Down = true
	code, stdout, stderr := o.run("update")
	want := "mcsctl: not updated, so mcsctl is as it was: couldn't look for the newest release, so try again later: couldn't reach github.example: no network\n"
	if code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	selfupdatetest.Holds(t, o.self.Path, "old mcsctl")
}

func TestUpdateLeavesACopyBuiltByHand(t *testing.T) {
	o := newOwner(t)
	o.self, o.releases = selfupdatetest.Installed(t, "mcsctl", "0.1.0", false), selfupdatetest.Newer()
	code, stdout, stderr := o.run("update")
	want := "mcsctl: not updated, so mcsctl is as it was: " + selfupdate.ByHandError{Program: "mcsctl", Version: "0.1.0"}.Error() + "\n"
	if code != 1 || stdout != "" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	selfupdatetest.Holds(t, o.self.Path, "old mcsctl")
}

// updatable is an owner's machine where an offsite copy can be made, with a released
// copy of mcsctl at 0.1.0, and 0.2.0 out.
func updatable(t *testing.T) owner {
	t.Helper()
	o := copying(t)
	o.self, o.releases = selfupdatetest.Installed(t, "mcsctl", "0.1.0", true), selfupdatetest.Newer()
	return o
}

const updated = "mcsctl updated itself from 0.1.0 to 0.2.0 at Dec 22, 2026 16:45.\n"

func TestWatchUpdatesMcsctl(t *testing.T) {
	o := updatable(t)
	code, stdout, stderr := o.run("watch")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "watch-updated.txt", stdout)
	selfupdatetest.Holds(t, o.self.Path, "new mcsctl")
	if len(o.server.away.All) != 4 {
		t.Errorf("the offsite store has %+v, want the copy made in the same run", o.server.away.All)
	}

	o.self.Version = "0.2.0"
	// The stand-in's host gives one report over, which status would remark on.
	if err := os.Remove(o.places.LastReport); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	golden(t, "status-updated.txt", o.status(0))
	code, stdout, stderr = o.run("watch")
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, watchStarted) || strings.Contains(stdout, "updated") {
		t.Errorf("the next run: exit %d, stdout %q, stderr %q, want no word of an update", code, stdout, stderr)
	}
}

func TestWatchTellsOfAnUpdateItCannotKeep(t *testing.T) {
	o := updatable(t)
	// A plain file where the record's folder goes, so the record can't be written.
	records := filepath.Dir(o.places.LastUpdate)
	if err := os.RemoveAll(records); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(records), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(records, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := o.run("watch")
	if code != 0 || !strings.Contains(stdout, updated) {
		t.Errorf("exit %d, stdout %q, want 0 and %q", code, stdout, updated)
	}
	// The last report goes in the same folder, so it is warned of too.
	if want := "the update is in place, but it wasn't kept for status to tell of"; !strings.Contains(stderr, want) {
		t.Errorf("stderr %q, want %q", stderr, want)
	}
	selfupdatetest.Holds(t, o.self.Path, "new mcsctl")
	if len(o.server.away.All) != 4 {
		t.Errorf("the offsite store has %+v, want the copy made in the same run", o.server.away.All)
	}
}

func TestWatchUpdatesWhenItsOwnWorkCannotGoOn(t *testing.T) {
	for name, change := range map[string]func(owner){
		"the server can't be reached":         func(o owner) { o.server.Err = unreached },
		"a setting of mcsctl has a bad value": func(o owner) { o.edit(`"36h"`, `"often"`) },
	} {
		t.Run(name, func(t *testing.T) {
			without := updatable(t)
			without.releases = selfupdatetest.Release("0.1.0", map[string][]byte{})
			change(without)
			wantCode, _, wantErr := without.run("watch")
			// The two machines' folders differ, and a message may name one.
			wantErr = strings.ReplaceAll(wantErr, without.places.Config, "CONFIG")

			o := updatable(t)
			change(o)
			code, stdout, stderr := o.run("watch")
			stderr = strings.ReplaceAll(stderr, o.places.Config, "CONFIG")
			if code != wantCode || code == 0 || stderr != wantErr {
				t.Errorf("exit %d, stderr %q, want %d and %q", code, stderr, wantCode, wantErr)
			}
			if !strings.HasPrefix(stdout, watchStarted+updated) {
				t.Errorf("stdout %q, want the update first", stdout)
			}
			selfupdatetest.Holds(t, o.self.Path, "new mcsctl")
		})
	}
}

func TestWatchGoesOnWhenItCannotUpdate(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*selfupdatetest.GitHub)
		why    string
	}{
		"GitHub can't be reached": {
			func(g *selfupdatetest.GitHub) { g.Down = true },
			"couldn't look for the newest release, so try again later: couldn't reach github.example: no network",
		},
		"v0.2.0's download doesn't match the release's checksum, so try again": {
			func(g *selfupdatetest.GitHub) { g.Files["mcsctl-darwin-arm64"] = []byte("another mcsctl") },
			"the download of mcsctl-darwin-arm64 doesn't match the release's checksum, so try again",
		},
	} {
		t.Run(name, func(t *testing.T) {
			o := updatable(t)
			tt.change(o.releases)
			code, stdout, stderr := o.run("watch")
			want := "mcsctl: warning: not updated, so mcsctl is as it was: " + tt.why + "\n"
			if code != 0 || stderr != want || strings.Contains(stdout, "updated itself") {
				t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
			}
			selfupdatetest.Holds(t, o.self.Path, "old mcsctl")
			if len(o.server.away.All) != 4 {
				t.Errorf("the offsite store has %+v, want the copy made", o.server.away.All)
			}
		})
	}
}

func TestWatchLeavesACopyBuiltByHand(t *testing.T) {
	o := updatable(t)
	o.self.Released = false
	code, stdout, stderr := o.run("watch")
	if code != 0 || stderr != "" || strings.Contains(stdout, "updat") || len(o.releases.Asked) != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q, and asked %d times, want no word of an update and nothing asked", code, stdout, stderr, len(o.releases.Asked))
	}
	selfupdatetest.Holds(t, o.self.Path, "old mcsctl")
	if len(o.server.away.All) != 4 {
		t.Errorf("the offsite store has %+v, want the copy made", o.server.away.All)
	}
}

func TestOnlyWatchLooksForANewVersion(t *testing.T) {
	for name, run := range map[string]func(*testing.T, func(*owner)) (int, string, string){
		"status": func(t *testing.T, change func(*owner)) (int, string, string) {
			o := ready(t)
			change(&o)
			return o.run("status")
		},
		"release": func(t *testing.T, change func(*owner)) (int, string, string) {
			o := releasing(t, wire.OutcomeDone, "")
			change(&o)
			return o.release("y\n", "26.4.1")
		},
	} {
		t.Run(name, func(t *testing.T) {
			wantCode, wantOut, wantErr := run(t, func(*owner) {})
			var down *selfupdatetest.GitHub
			code, stdout, stderr := run(t, func(o *owner) {
				o.self, o.releases = selfupdatetest.Installed(t, "mcsctl", "0.1.0", true), selfupdatetest.Newer()
				o.releases.Down = true
				down = o.releases
			})
			if code != wantCode || stdout != wantOut || stderr != wantErr {
				t.Errorf("exit %d, stdout %q, stderr %q, want %d, %q and %q", code, stdout, stderr, wantCode, wantOut, wantErr)
			}
			if len(down.Asked) != 0 {
				t.Errorf("asked %d times for a new version, want none", len(down.Asked))
			}
		})
	}
}
