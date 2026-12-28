package updatefirst_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/andycondon/mc-managed/internal/mcplay/updatefirst"
	"github.com/andycondon/mc-managed/internal/selfupdate"
	"github.com/andycondon/mc-managed/internal/selfupdate/selfupdatetest"
)

// start is what one start told the player, and asked to have restarted.
type start struct {
	told    []string // every line, in order, after how it was told
	started []string // the programs a restart was asked for
}

// updater is the update before a start of the copy at self, from releases. A
// restart does the whole start.
func (s *start) updater(t *testing.T, self *selfupdate.Copy, releases *selfupdatetest.GitHub) updatefirst.Updater {
	t.Helper()
	return updatefirst.Updater{
		Releases:    releases.Site(),
		Running:     func() (selfupdate.Copy, error) { return *self, nil },
		LookLimit:   time.Minute,
		UpdateLimit: time.Minute,
		Restart: func(program string) error {
			s.started = append(s.started, program)
			selfupdatetest.Holds(t, program, "new mcplay")
			return nil
		},
		Say:  func(line string) { s.told = append(s.told, "say: "+line) },
		Note: func(text string) { s.told = append(s.told, "note: "+text) },
		Warn: func(text string) { s.told = append(s.told, "warn: "+text) },
	}
}

const (
	downloading = "note: downloading mcplay 0.2.0"
	updated     = "say: mcplay updated itself from 0.1.0 to 0.2.0."
	noLook      = "note: couldn't look for a new version of mcplay, so this start goes on with 0.1.0; `mcplay update` says why"
)

func TestAStartUpdatesFirst(t *testing.T) {
	for _, row := range []struct {
		name     string
		change   func(*updatefirst.Updater, *selfupdate.Copy, *selfupdatetest.GitHub)
		tookOver bool
		told     []string // the last may be only how its line begins
		restarts int
		holds    string
		asks     bool
	}{
		{
			name:     "a newer release is out",
			tookOver: true,
			told:     []string{downloading, updated},
			restarts: 1,
			holds:    "new mcplay",
			asks:     true,
		},
		{
			name:   "mcplay is the newest",
			change: func(_ *updatefirst.Updater, c *selfupdate.Copy, _ *selfupdatetest.GitHub) { c.Version = "0.2.0" },
			holds:  "old mcplay",
			asks:   true,
		},
		{
			name:   "mcplay was built by hand",
			change: func(_ *updatefirst.Updater, c *selfupdate.Copy, _ *selfupdatetest.GitHub) { c.Released = false },
			holds:  "old mcplay",
		},
		{
			name: "an update has just started this mcplay",
			change: func(u *updatefirst.Updater, _ *selfupdate.Copy, _ *selfupdatetest.GitHub) {
				u.JustUpdated = true
				u.Running = func() (selfupdate.Copy, error) {
					t.Error("the running copy was asked for")
					return selfupdate.Copy{}, nil
				}
			},
			holds: "old mcplay",
		},
		{
			name:   "the look for a new version fails",
			change: func(_ *updatefirst.Updater, _ *selfupdate.Copy, g *selfupdatetest.GitHub) { g.Down = true },
			told:   []string{noLook},
			holds:  "old mcplay",
			asks:   true,
		},
		{
			name: "the update fails",
			change: func(_ *updatefirst.Updater, _ *selfupdate.Copy, g *selfupdatetest.GitHub) {
				g.Cut = "mcplay-darwin-arm64"
			},
			told:  []string{downloading, "warn: not updated, so mcplay is as it was: couldn't download mcplay-darwin-arm64 of release 0.2.0: the download stopped partway"},
			holds: "old mcplay",
			asks:  true,
		},
		{
			name: "the new version can't be started",
			change: func(u *updatefirst.Updater, _ *selfupdate.Copy, _ *selfupdatetest.GitHub) {
				restart := u.Restart
				u.Restart = func(program string) error {
					_ = restart(program)
					return errors.New("exec format error")
				}
			},
			told:     []string{downloading, updated, "warn: the new mcplay couldn't be started, so this start goes on with 0.1.0: exec format error"},
			restarts: 1,
			holds:    "new mcplay",
			asks:     true,
		},
		{
			name: "the running copy can't be told",
			change: func(u *updatefirst.Updater, _ *selfupdate.Copy, _ *selfupdatetest.GitHub) {
				u.Running = func() (selfupdate.Copy, error) { return selfupdate.Copy{}, errors.New("no such file") }
			},
			told:  []string{"warn: not updated, so mcplay is as it was: no such file"},
			holds: "old mcplay",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			self, releases := selfupdatetest.Installed(t, "mcplay", "0.1.0", true), selfupdatetest.Newer()
			path := self.Path
			var s start
			u := s.updater(t, &self, releases)
			if row.change != nil {
				row.change(&u, &self, releases)
			}
			if got := u.Do(context.Background()); got != row.tookOver {
				t.Errorf("Do returned %v, want %v", got, row.tookOver)
			}
			// A failure's line goes on with what the system said.
			if n := len(row.told); n > 0 && len(s.told) == n && strings.HasPrefix(s.told[n-1], row.told[n-1]+": ") {
				s.told[n-1] = row.told[n-1]
			}
			if !reflect.DeepEqual(s.told, row.told) {
				t.Errorf("told %q, want %q", s.told, row.told)
			}
			var started []string
			for range row.restarts {
				started = append(started, path)
			}
			if !reflect.DeepEqual(s.started, started) {
				t.Errorf("restarted %q, want %q", s.started, started)
			}
			selfupdatetest.Holds(t, path, row.holds)
			if got := len(releases.Asked) > 0; got != row.asks {
				t.Errorf("%d requests were made", len(releases.Asked))
			}
		})
	}
}

func TestALimitEndsTheLookAndTheUpdate(t *testing.T) {
	// The package selfupdate has limits of its own, which end a request with the
	// same message, so the time Do took shows which limit ended it.
	const short = 5 * time.Second
	for _, row := range []struct {
		name   string
		silent string
		limit  func(*updatefirst.Updater)
		told   []string // the last may be only how its line begins
	}{
		{"a site that never answers the look", "all",
			func(u *updatefirst.Updater) { u.LookLimit = short },
			[]string{noLook}},
		{"a site that never sends the program", "mcplay-darwin-arm64",
			func(u *updatefirst.Updater) { u.UpdateLimit = short },
			[]string{downloading, "warn: not updated, so mcplay is as it was: couldn't download mcplay-darwin-arm64 of release 0.2.0: files.example didn't answer in time"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				self, releases := selfupdatetest.Installed(t, "mcplay", "0.1.0", true), selfupdatetest.Newer()
				releases.Silent = row.silent
				var s start
				u := s.updater(t, &self, releases)
				row.limit(&u)
				began := time.Now()
				if u.Do(t.Context()) {
					t.Error("Do returned true")
				}
				if took := time.Since(began); took != short {
					t.Errorf("Do took %s, want %s", took, short)
				}
				if n := len(row.told); len(s.told) == n && strings.HasPrefix(s.told[n-1], row.told[n-1]+": ") {
					s.told[n-1] = row.told[n-1]
				}
				if !reflect.DeepEqual(s.told, row.told) {
					t.Errorf("told %q, want %q", s.told, row.told)
				}
				selfupdatetest.Holds(t, self.Path, "old mcplay")
			})
		})
	}
}
