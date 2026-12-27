package protection_test

import (
	"slices"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/protection"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestLapsed(t *testing.T) {
	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	ago := func(days int) time.Time { return day.AddDate(0, 0, -days) }
	// on is a backup made and protected that many days ago.
	on := func(id, release string, days int) wire.Snapshot {
		return wire.Snapshot{ID: id, Release: release, Protected: true, Time: ago(days), ProtectedOn: ago(days)}
	}
	// late is a backup protected some time after it was made.
	late := func(id, release string, made, protected int) wire.Snapshot {
		one := on(id, release, protected)
		one.Time = ago(made)
		return one
	}
	for name, test := range map[string]struct {
		releases int           // MCS_KEEP_RELEASES, when the owner sets it
		keepFor  time.Duration // MCS_PROTECT_FOR, when the owner sets it
		today    time.Time
		backups  []wire.Snapshot
		want     []string // the IDs of the backups whose protection ends, sorted
	}{
		"a fourth release": {
			today:   day,
			backups: []wire.Snapshot{on("a", "one", 20), on("b", "two", 15), on("c", "three", 10), on("d", "four", 1)},
			want:    []string{"a"},
		},
		"one older than 30 days": {
			today:   day,
			backups: []wire.Snapshot{on("a", "one", 31), on("b", "two", 5)},
			want:    []string{"a"},
		},
		"one of exactly 30 days": {
			today:   day,
			backups: []wire.Snapshot{on("a", "one", 30), on("b", "two", 5)},
		},
		"the newest never runs out": {
			today:   day,
			backups: []wire.Snapshot{on("a", "one", 90)},
		},
		"the owner sets other numbers": {
			releases: 2, keepFor: 10 * 24 * time.Hour, today: day,
			backups: []wire.Snapshot{on("a", "one", 12), on("b", "two", 5), on("c", "three", 1)},
			want:    []string{"a"},
		},
		"two of one release": {
			today:   day,
			backups: []wire.Snapshot{on("a", "one", 20), on("b", "two", 15), on("c", "three", 10), on("d", "three", 1)},
			want:    []string{"c"},
		},
		"the days count from the release, not from the backup": {
			today:   day,
			backups: []wire.Snapshot{late("a", "one", 45, 5), on("b", "two", 1)},
		},
		"the newest is the one protected last": {
			today:   day,
			backups: []wire.Snapshot{late("a", "one", 60, 35), late("b", "two", 41, 40)},
			want:    []string{"b"},
		},
		"the days are whole, however late it is today": {
			today:   day.Add(24*time.Hour - time.Second),
			backups: []wire.Snapshot{on("a", "one", 30), on("b", "two", 5)},
		},
		"with no today, none runs out": {
			backups: []wire.Snapshot{on("a", "one", 90), on("b", "two", 5)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			releases, keepFor := 3, 30*24*time.Hour
			if test.releases != 0 {
				releases = test.releases
			}
			if test.keepFor != 0 {
				keepFor = test.keepFor
			}
			var got []string
			for _, one := range protection.Lapsed(test.backups, releases, keepFor, test.today) {
				got = append(got, one.ID)
			}
			slices.Sort(got)
			if !slices.Equal(got, test.want) {
				t.Errorf("the protection ends of %q, want %q", got, test.want)
			}
		})
	}
}
