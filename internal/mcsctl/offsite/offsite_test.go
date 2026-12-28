package offsite_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite/offsitetest"
)

const (
	hostID = "1f0c"
	awayID = "4f1c"
)

// newCopier returns a Copier whose host's store has offsitetest's four backups, and whose
// offsite store has only the oldest.
func newCopier() (c offsite.Copier, host, away *offsitetest.Store) {
	host = &offsitetest.Store{StoreID: hostID, Each: 3e9, All: offsitetest.Backups()}
	oldest := offsitetest.Backups()[0]
	oldest.ID = "copy-of-a"
	away = &offsitetest.Store{StoreID: awayID, From: host, All: []offsite.Backup{oldest}}
	return offsite.Copier{
		Stores: offsite.Stores{Host: host, Offsite: away, FreeDisk: func() (int64, error) { return 9e9, nil }}, // just enough for three
		From: offsite.HostStore{ID: hostID, Keep: offsite.Retention{Daily: 7, Weekly: 4, Monthly: 6},
			KeepReleases: 3, ProtectFor: 30 * 24 * time.Hour},
		OffsiteID: awayID,
	}, host, away
}

// mirrored is newCopier with every backup of the host's store in the offsite one too.
func mirrored() (c offsite.Copier, host, away *offsitetest.Store) {
	c, host, away = newCopier()
	c.FreeDisk = nil
	away.All = slices.Clone(host.All)
	for i := range away.All {
		away.All[i].ID = "copy-of-" + away.All[i].ID
	}
	return c, host, away
}

// lose removes the backups with those Origins from a store.
func lose(s *offsitetest.Store, origins ...string) {
	s.All = slices.DeleteFunc(slices.Clone(s.All), func(b offsite.Backup) bool { return slices.Contains(origins, b.Origin) })
}

// protections returns each backup's protection in a store, by its Origin.
func protections(s *offsitetest.Store) map[string]offsite.Protection {
	is := map[string]offsite.Protection{}
	for _, b := range s.All {
		is[b.Origin] = b.Protection
	}
	return is
}

// protected says of each backup in a store, by its Origin, whether it is protected.
func protected(s *offsitetest.Store) map[string]bool {
	is := map[string]bool{}
	for _, b := range s.All {
		is[b.Origin] = b.Protection.On
	}
	return is
}

func TestTheFakeStoresKeepTheContract(t *testing.T) {
	offsitetest.TestStores(t, func(_ *testing.T, host, away *offsitetest.Store) (offsite.Store, offsite.Offsite, string) {
		return host, away, away.StoreID
	})
}

func TestTheFakeHostKeepsTheContract(t *testing.T) {
	offsitetest.TestHost(t, func(_ *testing.T, is offsitetest.Host) offsite.Host { return &is })
}

func TestACopyBringsOverWhatIsMissing(t *testing.T) {
	c, _, away := newCopier()
	made, err := c.Copy(t.Context())
	if err != nil || made.Added != 3 || !made.Newest.Equal(offsitetest.Night(22)) {
		t.Errorf("got %+v, %v, want 3 more backups, the newest from %s", made, err, offsitetest.Night(22))
	}
	if got, want := protected(away), map[string]bool{"a": true, "b": true, "c": false, "d": false}; len(away.All) != 4 || !reflect.DeepEqual(got, want) {
		t.Errorf("the offsite store has %+v, want each of %v once", away.All, want)
	}
	if !reflect.DeepEqual(away.Trims, []offsite.Retention{c.From.Keep}) || away.Checked != 1 {
		t.Errorf("trimmed to %+v and checked %d times, want once each, to %+v", away.Trims, away.Checked, c.From.Keep)
	}

	again, err := c.Copy(t.Context())
	if err != nil || again.Added != 0 || !again.Newest.Equal(offsitetest.Night(22)) || len(away.All) != 4 {
		t.Errorf("a second copy: got %+v, %v, and %+v, want nothing more", again, err, away.All)
	}
}

func TestACopyIsDueByTheNewestOffsite(t *testing.T) {
	newest := offsitetest.Night(22)
	older := offsite.Backup{ID: "older", Origin: "older", Time: offsitetest.Night(1)}
	for name, tt := range map[string]struct {
		change func(away *offsitetest.Store)
		age    time.Duration // of the newest, when asked
		due    bool
		newest time.Time
		want   string // the error
	}{
		"25 hours old":     {func(*offsitetest.Store) {}, 25 * time.Hour, true, newest, ""},
		"2 hours old":      {func(*offsitetest.Store) {}, 2 * time.Hour, false, newest, ""},
		"exactly 24 hours": {func(*offsitetest.Store) {}, 24 * time.Hour, false, newest, ""},
		"not there":        {func(away *offsitetest.Store) { away.All = nil }, 0, true, time.Time{}, ""},
		"an older one listed last": {func(away *offsitetest.Store) { away.All = append(away.All, older) },
			2 * time.Hour, false, newest, ""},
		"the store is missing": {func(away *offsitetest.Store) { away.StoreID = "" }, 0, false, time.Time{},
			"the offsite store is missing: check the offsite-store setting, and look for it, such as on a disk that isn't mounted, before you make a new one"},
		"the store has another ID": {func(away *offsitetest.Store) { away.StoreID = "beef" }, 0, false, time.Time{},
			"the offsite store isn't the expected one: its ID is beef, and offsite-store-id is 4f1c. Put the right store back, and change the setting only if you mean to change stores"},
	} {
		c, host, away := newCopier()
		away.All[0].Time = newest
		host.StoreID = "" // it is asked nothing
		tt.change(away)
		due, got, err := c.Due(t.Context(), newest.Add(tt.age), 24*time.Hour)
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		if due != tt.due || !got.Equal(tt.newest) || msg != tt.want {
			t.Errorf("%s: got %v, %s, %v, want %v, %s, %q", name, due, got, err, tt.due, tt.newest, tt.want)
		}
	}
}

func TestProtectionOffsiteFollowsTheHosts(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(host, away *offsitetest.Store)
		want   offsite.Protection // the oldest backup's protection offsite, after the copy
	}{
		"it lost its protection": {func(host, _ *offsitetest.Store) { host.All[0].ID, host.All[0].Protection = "a2", offsite.Protection{} }, offsite.Protection{}},
		"it is protected anew": {func(host, _ *offsitetest.Store) { host.All[0].Protection = offsitetest.Protection("2026-12-22") },
			offsitetest.Protection("2026-12-22")},
		"it is there twice, and one is protected": {func(host, _ *offsitetest.Store) {
			host.All = append(host.All, offsite.Backup{ID: "a2", Origin: "a", Time: offsitetest.Night(1)})
		}, offsitetest.Protection("2026-12-01")},
		"it wasn't protected before": {func(_, away *offsitetest.Store) { away.All[0].Protection = offsite.Protection{} }, offsitetest.Protection("2026-12-01")},
	} {
		c, host, away := newCopier()
		tt.change(host, away)
		if _, err := c.Copy(t.Context()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := away.All[0]; got.Origin != "a" || got.Protection != tt.want {
			t.Errorf("%s: the oldest is %+v offsite, want it with the protection %+v", name, got, tt.want)
		}
		if len(away.All) != 4 {
			t.Errorf("%s: the offsite store has %+v, want each backup once", name, away.All)
		}
	}
}

func TestACopyThatCannotGoAheadChangesNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(c *offsite.Copier, host, away *offsitetest.Store)
		waits  bool // for the next run
		want   string
	}{
		"the offsite store is missing": {func(_ *offsite.Copier, _, away *offsitetest.Store) { away.StoreID = "" }, false,
			"the offsite store is missing: check the offsite-store setting, and look for it, such as on a disk that isn't mounted, before you make a new one"},
		"the offsite store has another ID": {func(_ *offsite.Copier, _, away *offsitetest.Store) { away.StoreID = "beef" }, false,
			"the offsite store isn't the expected one: its ID is beef, and offsite-store-id is 4f1c. Put the right store back, and change the setting only if you mean to change stores"},
		"the host's store is missing": {func(_ *offsite.Copier, host, _ *offsitetest.Store) { host.StoreID = "" }, false,
			"the host's store is missing: check where the backup job mounts it from in the infra repo, and look for it, such as on a disk that isn't mounted, before you make a new one"},
		"the host's store has another ID": {func(_ *offsite.Copier, host, _ *offsitetest.Store) { host.StoreID = "beef" }, false,
			"the host's store isn't the expected one: its ID is beef, and MCS_STORE_ID in the infra repo is 1f0c. Put the right store back, and change the setting only if you mean to change stores"},
		"the host has no backup": {func(_ *offsite.Copier, host, _ *offsitetest.Store) { host.All = nil }, false,
			"the host's store has no backup to copy: make one with `mcsctl backup`"},
		"the offsite store is locked": {func(_ *offsite.Copier, _, away *offsitetest.Store) { away.Busy = true }, true,
			"the offsite store is in use"},
		"the host's store is locked": {func(_ *offsite.Copier, host, _ *offsitetest.Store) { host.Busy = true }, true,
			"the host's store is in use"},
		"a store is locked just before the copy": {func(_ *offsite.Copier, _, away *offsitetest.Store) { away.CopyErr = offsite.ErrInUse }, true,
			"one of the two stores is in use"},
		"there isn't enough room": {func(c *offsite.Copier, _, _ *offsitetest.Store) {
			c.FreeDisk = func() (int64, error) { return 9e9 - 1e8, nil }
		}, true, "the offsite store's disk has 8.9 GB free, and the copy needs 9.0 GB, so free room on it"},
	} {
		c, host, away := newCopier()
		tt.change(&c, host, away)
		_, err := c.Copy(t.Context())
		var waiting *offsite.Waiting
		if err == nil || err.Error() != tt.want || errors.As(err, &waiting) != tt.waits {
			t.Errorf("%s: got %v, want %q, and to wait for the next run: %v", name, err, tt.want, tt.waits)
		}
		if len(away.All) != 1 || away.All[0].ID != "copy-of-a" || len(away.Trims) != 0 {
			t.Errorf("%s: the offsite store has %+v and was trimmed to %+v, want it as it was", name, away.All, away.Trims)
		}
	}
}

func TestAStoreElsewhereIsNotAskedForItsRoom(t *testing.T) {
	c, _, _ := newCopier()
	c.FreeDisk = nil
	if made, err := c.Copy(t.Context()); err != nil || made.Added != 3 {
		t.Errorf("got %+v, %v, want 3 more backups", made, err)
	}
}

func TestACopyToADamagedStoreFails(t *testing.T) {
	c, _, away := newCopier()
	away.Damage = errors.New("the store is damaged")
	if made, err := c.Copy(t.Context()); !errors.Is(err, away.Damage) || !strings.Contains(err.Error(), "isn't trimmed and checked") {
		t.Errorf("got %+v, %v, want the damage", made, err)
	}
}

func TestACopyTakesNothingAwayAfterALoss(t *testing.T) {
	damage := errors.New("the store is damaged")
	for name, tt := range map[string]struct {
		change func(c *offsite.Copier, host, away *offsitetest.Store)
		lost   int
	}{
		"a protected backup whose protection hasn't run out":   {func(_ *offsite.Copier, host, _ *offsitetest.Store) { lose(host, "b") }, 1},
		"an ordinary backup that the host's counts still keep": {func(_ *offsite.Copier, host, _ *offsitetest.Store) { lose(host, "d") }, 1},
		"every backup it had": {func(_ *offsite.Copier, host, _ *offsitetest.Store) { lose(host, "a", "b", "c", "d") }, 4},
		"a protection that has run out since the host's last trim": {func(c *offsite.Copier, host, away *offsitetest.Store) {
			lose(host, "a")
			away.All[0].Protection = offsitetest.Protection("2026-11-25")
			c.LastTrim = offsitetest.Night(24)
		}, 1},
		"a protection that ran out after the last trim, with a newer backup since": {func(c *offsite.Copier, host, away *offsitetest.Store) {
			lose(host, "a")
			away.All[0].Protection = offsitetest.Protection("2026-11-22")
			c.LastTrim = offsitetest.Night(22) // the newer backup, e, is from the 23rd
		}, 1},
		"a protection past its time, with no last trim known": {func(c *offsite.Copier, host, away *offsitetest.Store) {
			lose(host, "a")
			away.All[0].Protection = offsitetest.Protection("2026-11-22")
			c.LastTrim = time.Time{}
		}, 1},
		"a check that fails": {func(_ *offsite.Copier, host, away *offsitetest.Store) {
			lose(host, "b")
			away.Damage = damage
		}, 1},
	} {
		c, host, away := mirrored()
		c.From.Keep = offsite.Retention{Daily: 3}
		// One that the next trim offsite would remove, and one that is new on the host.
		away.All = append(away.All, offsite.Backup{ID: "copy-of-old", Origin: "old", Time: offsitetest.Night(2)})
		host.All = append(host.All, offsite.Backup{ID: "e", Origin: "e", Time: offsitetest.Night(23)})
		tt.change(&c, host, away)
		want := protections(away)
		want["e"] = offsite.Protection{}
		made, err := c.Copy(t.Context())
		if away.Damage != nil {
			const why = "nothing was taken away from the offsite store since the host's store has lost backups, but protecting or checking the offsite store failed. Change nothing in either, and see docs/runbooks/backup-store.md in the mc-managed repo: "
			if !errors.Is(err, damage) || !strings.Contains(err.Error(), why) || strings.Contains(err.Error(), "isn't trimmed") {
				t.Errorf("%s: got %v, want the damage, and %q", name, err, why)
			}
		} else if err != nil || made.Added != 1 || made.Lost != tt.lost {
			t.Errorf("%s: got %+v, %v, want 1 more backup and %d lost", name, made, err, tt.lost)
		}
		if got := protections(away); len(away.All) != len(want) || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the offsite store has the protection %+v, want %+v", name, got, want)
		}
		if len(away.Trims) != 0 || away.Checked != 1 {
			t.Errorf("%s: trimmed to %+v and checked %d times, want only checked, once", name, away.Trims, away.Checked)
		}
	}
}

func TestALossKeepsTheProtectionOfTheOthers(t *testing.T) {
	c, host, away := mirrored()
	lose(host, "b")
	host.All[0].Protection = offsite.Protection{} // a is protected only offsite
	host.All[1].Protection = offsitetest.Protection("2026-12-22")
	want := protections(away)
	want["c"] = offsitetest.Protection("2026-12-22") // c had none
	if made, err := c.Copy(t.Context()); err != nil || made.Lost != 1 {
		t.Errorf("got %+v, %v, want 1 lost", made, err)
	}
	if got := protections(away); !reflect.DeepEqual(got, want) {
		t.Errorf("the offsite store has the protection %+v, want %+v", got, want)
	}
}

func TestACopyThatCannotTellALossTakesNothingAway(t *testing.T) {
	c, host, away := mirrored()
	lose(host, "a")
	away.KeptErr = errors.New("restic failed")
	want := slices.Clone(away.All)
	if made, err := c.Copy(t.Context()); !errors.Is(err, away.KeptErr) || !strings.Contains(err.Error(), "isn't trimmed and checked") {
		t.Errorf("got %+v, %v, want the failure", made, err)
	}
	if !reflect.DeepEqual(away.All, want) || len(away.Trims) != 0 {
		t.Errorf("the offsite store has %+v and was trimmed to %+v, want it as it was", away.All, away.Trims)
	}
}

func TestACopyFollowsTheHostsTrims(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(c *offsite.Copier, host, away *offsitetest.Store)
		gone   string // the Origin of the backup that the host trimmed
	}{
		"the counts no longer keep it": {func(c *offsite.Copier, host, _ *offsitetest.Store) {
			c.From.Keep = offsite.Retention{Daily: 2}
			lose(host, "c")
			host.All = append(host.All, offsite.Backup{ID: "e", Origin: "e", Time: offsitetest.Night(23)})
		}, "c"},
		"the owner lowered a count": {func(c *offsite.Copier, host, _ *offsitetest.Store) {
			c.From.Keep = offsite.Retention{Daily: 1}
			lose(host, "c")
		}, "c"},
		"its protection ended after later releases": {func(c *offsite.Copier, host, _ *offsitetest.Store) {
			c.From.Keep = offsite.Retention{Daily: 3}
			c.From.KeepReleases = 1
			lose(host, "a")
		}, "a"},
		"its protection ended with its time, by the host's last trim": {func(c *offsite.Copier, host, away *offsitetest.Store) {
			c.From.Keep = offsite.Retention{Daily: 3}
			c.LastTrim = offsitetest.Night(27)
			away.All[0].Protection = offsitetest.Protection("2026-11-23")
			lose(host, "a")
		}, "a"},
		"a later backup of its release was protected, which the host has twice": {func(c *offsite.Copier, host, away *offsitetest.Store) {
			c.From.Keep = offsite.Retention{Daily: 3}
			away.All[0].Release = host.All[1].Release
			lose(host, "a")
			twice := host.All[0]
			twice.ID, twice.Protection = "b", offsite.Protection{}
			host.All = append([]offsite.Backup{twice}, host.All...)
		}, "a"},
	} {
		c, host, away := mirrored()
		tt.change(&c, host, away)
		made, err := c.Copy(t.Context())
		if err != nil || made.Lost != 0 {
			t.Errorf("%s: got %+v, %v, want none lost", name, made, err)
		}
		if _, there := protections(away)[tt.gone]; there {
			t.Errorf("%s: the offsite store has %+v, want %s gone", name, away.All, tt.gone)
		}
	}
}
