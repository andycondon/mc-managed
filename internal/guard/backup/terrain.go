package backup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andycondon/mc-managed/internal/wire"
)

// Terrain is the terrain backup job. Its Maker's store is the terrain's own, and it
// leaves no path out: Maker.Skip is what the backups of the world leave out, which the
// terrain files can be among.
type Terrain struct {
	Maker Maker
}

// Run backs up the world's terrain, checks the store, and only then removes every
// other backup from it. The backup it returns is there even when what came after it
// failed.
func (t Terrain) Run(ctx context.Context) (Saved, error) {
	t.Maker.forTerrain = true
	unlock, err := t.Maker.Ready(ctx)
	if err != nil {
		return Saved{}, err
	}
	defer unlock()
	b, err := t.backup(ctx)
	if err != nil {
		return Saved{}, err
	}
	// What a run that was killed left would count against the room.
	if err := t.Maker.Store.Prune(ctx); err != nil {
		return Saved{}, t.orDamage(ctx, err)
	}
	saved, err := t.Maker.save(ctx, b)
	var refused *Problem
	switch {
	case errors.As(err, &refused):
		return Saved{}, err
	case err != nil:
		return Saved{}, t.orDamage(ctx, err)
	}
	if err := t.Maker.Store.Check(ctx); err != nil {
		left := "no earlier backup was removed"
		if !errors.Is(err, ErrDamaged) {
			left += ", since the store couldn't be checked"
		}
		return saved, afterSave(saved, left, err)
	}
	made, left, err := t.keepOnly(ctx, saved.ID)
	saved.MadeAt = made
	if err != nil {
		return saved, afterSave(saved, left, t.orDamage(ctx, err))
	}
	return saved, nil
}

// backup returns the backup to make, and refuses a store that isn't the terrain's and
// a world that has no terrain to back up. It writes nothing.
func (t Terrain) backup(ctx context.Context) (Backup, error) {
	only, err := t.Maker.Store.OnlyTerrain(ctx)
	if err != nil {
		return Backup{}, err
	}
	if !only {
		return Backup{}, refuse(wire.FailureWrongStore, "the store holds backups of the world, and this job would remove them. It needs the terrain's own store: give it that one, and set its ID as MCS_TERRAIN_STORE_ID")
	}
	version, err := t.Maker.version()
	if err != nil {
		return Backup{}, err
	}
	files, err := t.Maker.World.TerrainFiles()
	if err != nil {
		return Backup{}, err
	}
	if len(files) == 0 {
		return Backup{}, refuse(wire.FailureNoTerrain, "the world has no terrain files, which are named DistantHorizons.sqlite*, so there is nothing to back up. Distant Horizons makes them: without it, take the backup-terrain service out of the compose file and clear MCS_TERRAIN_STORE_ID, since the terrain's warnings stay on until both are done")
	}
	return Backup{Folder: t.Maker.Folder, Version: version, Release: t.Maker.Release, Terrain: files}, nil
}

// keepOnly removes every backup but the one with this ID, and frees their room. made
// is when that one was made, or zero when the backups couldn't be listed. When it
// fails, left says what that leaves undone.
func (t Terrain) keepOnly(ctx context.Context, id string) (made time.Time, left string, err error) {
	all, err := t.Maker.Store.Snapshots(ctx)
	if err != nil {
		return time.Time{}, "no earlier backup was removed", err
	}
	if i := slices.IndexFunc(all, func(b wire.Snapshot) bool { return b.ID == id }); i >= 0 {
		made = all[i].Time
	}
	old := slices.DeleteFunc(all, func(b wire.Snapshot) bool { return b.ID == id })
	if err := t.Maker.Store.Remove(ctx, old...); err != nil {
		return made, "the one before it wasn't removed", err
	}
	if err := t.Maker.Store.Prune(ctx); err != nil {
		if len(old) == 0 {
			return made, "the store's unused room wasn't freed", err
		}
		return made, "the room of the one before it wasn't freed", err
	}
	return made, "", nil
}

// orDamage returns the damage that the store's check finds, which can be why a step
// failed, and err when it finds none.
func (t Terrain) orDamage(ctx context.Context, err error) error {
	if checked := t.Maker.Store.Check(ctx); errors.Is(checked, ErrDamaged) {
		return checked
	}
	return err
}

// afterSave is the error of a run that failed with the terrain saved.
func afterSave(saved Saved, left string, err error) error {
	return fmt.Errorf("the terrain is saved, in backup %s, but %s: %w", saved.ID, left, err)
}
