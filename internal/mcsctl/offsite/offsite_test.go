package offsite_test

import (
	"errors"
	"reflect"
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
		Stores:    offsite.Stores{Host: host, Offsite: away, FreeDisk: func() (int64, error) { return 9e9, nil }}, // just enough for three
		From:      offsite.HostStore{ID: hostID, Keep: offsite.Retention{Daily: 7, Weekly: 4, Monthly: 6}},
		OffsiteID: awayID,
	}, host, away
}

// protected says of each backup in a store, by its Origin, whether it is protected.
func protected(s *offsitetest.Store) map[string]bool {
	is := map[string]bool{}
	for _, b := range s.All {
		is[b.Origin] = len(b.Protection) > 0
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
			"the offsite store is missing: check the offsite-store setting"},
		"the store has another ID": {func(away *offsitetest.Store) { away.StoreID = "beef" }, 0, false, time.Time{},
			"the offsite store isn't the expected one: its ID is beef, and offsite-store-id is 4f1c"},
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
		want   []string // the oldest backup's protection offsite, after the copy
	}{
		"it lost its protection": {func(host, _ *offsitetest.Store) { host.All[0].ID, host.All[0].Protection = "a2", nil }, nil},
		"it is gone":             {func(host, _ *offsitetest.Store) { host.All = host.All[1:] }, nil},
		"it is protected anew": {func(host, _ *offsitetest.Store) { host.All[0].Protection = offsitetest.Protection("2026-12-22") },
			offsitetest.Protection("2026-12-22")},
		"it is there twice, and one is protected": {func(host, _ *offsitetest.Store) {
			host.All = append(host.All, offsite.Backup{ID: "a2", Origin: "a", Time: offsitetest.Night(1)})
		}, offsitetest.Protection("2026-12-01")},
		"it wasn't protected before": {func(_, away *offsitetest.Store) { away.All[0].Protection = nil }, offsitetest.Protection("2026-12-01")},
	} {
		c, host, away := newCopier()
		tt.change(host, away)
		if _, err := c.Copy(t.Context()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := away.All[0]; got.Origin != "a" || strings.Join(got.Protection, " ") != strings.Join(tt.want, " ") {
			t.Errorf("%s: the oldest is %+v offsite, want it with the protection %q", name, got, tt.want)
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
			"the offsite store is missing: check the offsite-store setting"},
		"the offsite store has another ID": {func(_ *offsite.Copier, _, away *offsitetest.Store) { away.StoreID = "beef" }, false,
			"the offsite store isn't the expected one: its ID is beef, and offsite-store-id is 4f1c"},
		"the host's store is missing": {func(_ *offsite.Copier, host, _ *offsitetest.Store) { host.StoreID = "" }, false,
			"the host's store is missing: check where the backup job mounts it from in the infra repo"},
		"the host's store has another ID": {func(_ *offsite.Copier, host, _ *offsitetest.Store) { host.StoreID = "beef" }, false,
			"the host's store isn't the expected one: its ID is beef, and MCS_STORE_ID in the infra repo is 1f0c"},
		"the host has no backup": {func(_ *offsite.Copier, host, _ *offsitetest.Store) { host.All = nil }, false,
			"the host's store has no backup to copy"},
		"the offsite store is locked": {func(_ *offsite.Copier, _, away *offsitetest.Store) { away.Busy = true }, true,
			"the offsite store is in use"},
		"the host's store is locked": {func(_ *offsite.Copier, host, _ *offsitetest.Store) { host.Busy = true }, true,
			"the host's store is in use"},
		"a store is locked just before the copy": {func(_ *offsite.Copier, _, away *offsitetest.Store) { away.CopyErr = offsite.ErrInUse }, true,
			"one of the two stores is in use"},
		"there isn't enough room": {func(c *offsite.Copier, _, _ *offsitetest.Store) {
			c.FreeDisk = func() (int64, error) { return 9e9 - 1e8, nil }
		}, true, "the offsite store's disk has 8.9 GB free, and the copy needs 9.0 GB"},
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
