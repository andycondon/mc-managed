package backup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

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
//
// A missing world is right only on the server's first release, which it knows by the
// server's pins naming no release yet (Maker.Release). After that one it is refused,
// whatever the last stop: the game would make a new world in the old one's place.
//
// A missing world, or one whose version can't be read, is refused for that, before a
// cut-short stop and whether or not one is accepted: mcsctl keeps the game held for
// those reasons, so a crash that also lost or damaged the world mustn't be reported as
// just a cut-short stop.
func (p Protection) Run(ctx context.Context) (Protected, error) {
	if p.NextRelease == "" {
		return Protected{}, refuse(wire.FailureNotAsked, "nothing was asked for: no next release is set, which `mcsctl release` does")
	}
	unlock, stop, err := p.Maker.open(ctx)
	if err != nil {
		return Protected{}, err
	}
	defer unlock()
	// Not Maker.version: a refusal over a missing world has the World's own words.
	version, err := p.Maker.World.Version()
	switch {
	case errors.Is(err, ErrNoWorld) && p.Maker.Release == "":
		return Protected{None: "there is no world yet"}, nil
	case errors.Is(err, ErrNoWorld):
		return Protected{}, refuse(wire.FailureNoWorld, "%w, and the server has had a release, so there should be one. Put it back before the game starts, or the game makes a new one in its place", err)
	case err != nil:
		return Protected{}, unreadable(err)
	case stop != wire.StopClean && !p.AcceptCutStop:
		return Protected{}, cutShort()
	case version.DataVersion > p.Next.DataVersion:
		return Protected{}, refuse(wire.FailureNewer, "the world is newer than the release: Minecraft %s (data version %d) saved it, and the release has %s (data version %d). Release that Minecraft or a newer one, or go back with `mcsctl undo`",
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
