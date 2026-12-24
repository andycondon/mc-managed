package backup

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Protection is the protect job: before a release, it checks that the release can take
// the world, and backs it up as the protected backup to go back to.
type Protection struct {
	Maker         Maker
	NextRelease   string           // the release asked for, or "" when none is
	Next          wire.GameVersion // the Minecraft of the next release
	AcceptCutStop bool             // a stop that was cut short is accepted, with no backup
	Today         time.Time        // the day the backup is protected on
}

// Protected is what the protect job did.
type Protected struct {
	Saved Saved
	None  string // why no backup was taken, or ""
}

// Run checks the world against the next release and makes its backup the protected one
// of the release it was last played on, and the only one. The backup it returns after a
// failure has the last ID known. A stop that was cut short never adds a backup.
func (p Protection) Run(ctx context.Context) (Protected, error) {
	if p.NextRelease == "" {
		return Protected{}, refuse(wire.FailureNotAsked, "nothing was asked for: no next release is set")
	}
	unlock, stop, err := p.Maker.open(ctx)
	if err != nil {
		return Protected{}, err
	}
	defer unlock()
	version, err := p.Maker.version()
	switch {
	case errors.Is(err, ErrNoWorld):
		return Protected{None: "there is no world yet"}, nil
	case stop != wire.StopClean && !p.AcceptCutStop:
		return Protected{}, cutShort()
	case err != nil:
		return Protected{}, err
	case version.DataVersion > p.Next.DataVersion:
		return Protected{}, refuse(wire.FailureNewer, "the world is newer than the release: Minecraft %s (data version %d) saved it, and the release has %s (data version %d)",
			version.Name, version.DataVersion, p.Next.Name, p.Next.DataVersion)
	case stop != wire.StopClean:
		return Protected{None: "the last stop was cut short, so the world may be only half saved"}, nil
	}
	saved, err := p.backUp(ctx, version)
	return Protected{Saved: saved}, err
}

// backUp makes the backup of the world, or finds the one that holds it already, and
// protects it in place of the others of its release.
func (p Protection) backUp(ctx context.Context, version wire.GameVersion) (Saved, error) {
	saved, err := p.Maker.Make(ctx)
	if err != nil {
		return saved, err
	}
	all, err := p.Maker.Store.Snapshots(ctx)
	if err != nil {
		return saved, err
	}
	i := slices.IndexFunc(all, func(b wire.Snapshot) bool { return b.ID == saved.ID })
	if i < 0 {
		return saved, fmt.Errorf("the store doesn't list the backup %s, which holds the world", saved.ID)
	}
	kept := all[i]
	// Nobody has played the world since an earlier backup of it, so it keeps its release.
	if kept.Release == "" {
		kept.Release = p.Maker.Release
	}
	kept.Version, kept.ProtectedOn = version, p.Today
	id, err := p.Maker.Store.Protect(ctx, kept)
	if err != nil {
		return saved, err
	}
	saved.ID = id
	held := all[i].ID // DeleteFunc moves the entries
	others := slices.DeleteFunc(all, func(b wire.Snapshot) bool {
		return b.ID == held || !b.Protected || b.Release != kept.Release
	})
	return saved, p.Maker.Store.Unprotect(ctx, others...)
}

// lapsed returns the protected backups in all whose protection ends today. The one
// protected last always stays. Of the others, one stays only as the latest of its
// release, among the keep.KeepReleases latest releases, and for keep.ProtectFor from
// the day it was protected.
func lapsed(all []wire.Snapshot, keep settings.Retention, today time.Time) []wire.Snapshot {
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
		if i > 0 && (stays[one.Release] || len(stays) >= keep.KeepReleases || date.Sub(one.ProtectedOn) > keep.ProtectFor) {
			ended = append(ended, one)
			continue
		}
		stays[one.Release] = true
	}
	return ended
}
