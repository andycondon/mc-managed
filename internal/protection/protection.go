// Package protection is the rule by which a protected backup's protection ends. mcs-guard
// applies it when it trims the store, and mcsctl uses it to tell a backup the host
// trimmed from one it lost. It takes the two settings as plain values, so it uses no code
// of a program.
package protection

import (
	"cmp"
	"slices"
	"time"

	"github.com/andycondon/mc-managed/internal/wire"
)

// What MCS_KEEP_RELEASES and MCS_PROTECT_FOR are when the owner sets neither.
const (
	DefaultKeepReleases = "3"
	DefaultProtectFor   = "30d"
)

// Lapsed returns the protected backups in all whose protection ends today. The one
// protected last always stays. Of the others, one stays only as the latest of its
// release, among the keepReleases latest releases, and for protectFor from the day it
// was protected.
func Lapsed(all []wire.Snapshot, keepReleases int, protectFor time.Duration, today time.Time) []wire.Snapshot {
	var protected []wire.Snapshot
	for _, one := range all {
		if one.Protected {
			protected = append(protected, one)
		}
	}
	slices.SortStableFunc(protected, func(a, b wire.Snapshot) int {
		return cmp.Or(b.ProtectedOn.Compare(a.ProtectedOn), b.Time.Compare(a.Time))
	})
	// ProtectedOn is a day at 00:00 UTC, so today is too: days are compared, not hours.
	year, month, day := today.Date()
	date := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	var ended []wire.Snapshot
	stays := map[string]bool{} // the releases that have a backup that stays
	for i, one := range protected {
		if i > 0 && (stays[one.Release] || len(stays) >= keepReleases || date.Sub(one.ProtectedOn) > protectFor) {
			ended = append(ended, one)
			continue
		}
		stays[one.Release] = true
	}
	return ended
}
