package updatefirst_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/updatefirst"
	"github.com/andycondon/mc-managed/internal/selfupdate"
	"github.com/andycondon/mc-managed/internal/selfupdate/selfupdatetest"
)

func TestTheHourlyJobUpdatesFirst(t *testing.T) {
	at := time.Date(2026, time.December, 22, 16, 45, 0, 0, time.UTC)
	const said = "say: mcsctl updated itself from 0.1.0 to 0.2.0 at 16:45."
	kept := updatefirst.Update{From: "0.1.0", To: "0.2.0", At: at}
	for name, tt := range map[string]struct {
		version   string // the running copy's; the newest release is 0.2.0
		byHand    bool
		unknown   bool // the running copy can't be told
		down      bool // the releases can't be reached
		unkept    bool // the update can't be kept
		want      []string
		wantKept  []updatefirst.Update
		wantHolds string
		noAsking  bool
	}{
		"a newer release is out": {
			version: "0.1.0", want: []string{said}, wantKept: []updatefirst.Update{kept}, wantHolds: "new mcsctl",
		},
		"mcsctl is the newest": {version: "0.2.0", wantHolds: "old mcsctl"},
		"mcsctl was built by hand": {
			version: "0.1.0", byHand: true, wantHolds: "old mcsctl", noAsking: true,
		},
		"the update fails": {
			version: "0.1.0", down: true, wantHolds: "old mcsctl",
			want: []string{"warn: not updated, so mcsctl is as it was: couldn't look for the newest release, so try again later: couldn't reach github.example: no network"},
		},
		"the update is in place, but can't be kept for status": {
			version: "0.1.0", unkept: true, wantKept: []updatefirst.Update{kept}, wantHolds: "new mcsctl",
			want: []string{said, "warn: the update is in place, but it wasn't kept for status to tell of: no room"},
		},
		"the running copy can't be told": {
			version: "0.1.0", unknown: true, wantHolds: "old mcsctl", noAsking: true,
			want: []string{"warn: not updated, so mcsctl is as it was: no such file"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			running := selfupdatetest.Installed(t, "mcsctl", tt.version, !tt.byHand)
			releases := selfupdatetest.Newer()
			releases.Down = tt.down
			var lines []string // all that is said and warned, in order
			var keptNow []updatefirst.Update
			updatefirst.Updater{
				Releases: releases.Site(),
				Running: func() (selfupdate.Copy, error) {
					if tt.unknown {
						return selfupdate.Copy{}, errors.New("no such file")
					}
					return running, nil
				},
				Now:  func() time.Time { return at },
				When: func(t time.Time) string { return t.Format("15:04") },
				Keep: func(u updatefirst.Update) error {
					keptNow = append(keptNow, u)
					if tt.unkept {
						return errors.New("no room")
					}
					return nil
				},
				Say:  func(line string) { lines = append(lines, "say: "+line) },
				Warn: func(text string) { lines = append(lines, "warn: "+text) },
			}.Do(context.Background())
			if !slices.Equal(lines, tt.want) {
				t.Errorf("said and warned %q, want %q", lines, tt.want)
			}
			if !slices.Equal(keptNow, tt.wantKept) {
				t.Errorf("kept %+v, want %+v", keptNow, tt.wantKept)
			}
			if tt.noAsking && len(releases.Asked) != 0 {
				t.Errorf("asked %d times, want nothing asked", len(releases.Asked))
			}
			selfupdatetest.Holds(t, running.Path, tt.wantHolds)
		})
	}
}

func TestWhichUpdateStatusTellsOf(t *testing.T) {
	update := updatefirst.Update{From: "0.1.0", To: "0.2.0"}
	for name, tt := range map[string]struct {
		running string
		want    bool
	}{
		"is running now":         {"0.2.0", true},
		"isn't running any more": {"0.3.0", false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := update.Brought(selfupdate.Copy{Version: tt.running}); got != tt.want {
				t.Errorf("Brought with %s running is %t, want %t", tt.running, got, tt.want)
			}
		})
	}
}
