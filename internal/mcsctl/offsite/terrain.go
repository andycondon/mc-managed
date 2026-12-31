package offsite

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/wire"
)

// TerrainHost is what a run asks of the host of the terrain's offsite copy.
type TerrainHost interface {
	// RecordTerrainCopy leaves the date of the copy on the host, for mcs-guard.
	RecordTerrainCopy(ctx context.Context, copied wire.Copied) error
}

// DateNotLeft is why the date of the terrain's copy couldn't be left on the host. The
// copy itself is made.
type DateNotLeft struct{ Err error }

func (e *DateNotLeft) Error() string {
	return fmt.Sprintf("the offsite copy of the terrain is made, but the server couldn't be told of it: %v. The next run tries again", e.Err)
}

// Unwrap returns the error that the host gave.
func (e *DateNotLeft) Unwrap() error { return e.Err }

// TerrainRun is one run of the offsite copy of the terrain, and what it says of it. The
// terrain's offsite store is apart from the one with the world's backups, and keeps only
// the newest terrain backup.
type TerrainRun struct {
	Stores         Stores       // the host's terrain store and the terrain's offsite store
	From           TerrainStore // the host's terrain store, which must be that one
	OffsiteID      string       // the ID that the terrain's offsite store must have
	WorldOffsiteID string       // the ID of the offsite store with the world's backups
	HostName       string
	When           func(time.Time) string // a time, as a person reads it
	Say            func(line string)
	Host           TerrainHost
	Server         *wire.Terrain // what the server's last report says of its terrain, or nil
	LastFailed     bool          // the last try failed
	Now            func() time.Time
}

// Do copies the server's newest terrain backup to the terrain's offsite store, when that
// store has neither it nor a newer one, and only then removes the older one there, once
// the store is checked. It also removes what an earlier run was cut off before removing,
// and frees what one left behind that was cut off while removing. Once the store has a
// sound copy, it leaves the date of it on the host, when Server has another. When a store
// is in use, or the offsite store's disk has too little room, it says so and waits for the
// next run, and that is no failure.
//
// well says that the offsite store has what the host has, or that the host has no backup
// yet, and that nothing failed but, at most, leaving the date. A run that waits isn't
// well. A run with nothing to copy checks the store first when the last try failed, or
// when it is about to leave a date. When all that went wrong is leaving the date, in a
// run that is well or waits, err is a *DateNotLeft.
func (r TerrainRun) Do(ctx context.Context) (well bool, err error) {
	copied, untold, err := r.copyNewest(ctx)
	var waiting *Waiting
	if errors.As(err, &waiting) {
		if copied {
			r.Say(fmt.Sprintf("The terrain backup is copied, but %v, so the check and the removal of the older one are left to the next run.", waiting))
		} else {
			r.Say(fmt.Sprintf("No terrain backup was copied or removed, since %v. mcsctl will try again at its next run.", waiting))
		}
		return false, untold
	}
	if err != nil {
		return false, fmt.Errorf("the offsite copy of the terrain failed: %w", err)
	}
	return true, untold
}

// copyNewest is Do, where err is a *Waiting when the run has to wait, copied says that
// the run had copied the backup by then, and untold is a *DateNotLeft when the date of
// the copy couldn't be left on the host.
func (r TerrainRun) copyNewest(ctx context.Context) (copied bool, untold, err error) {
	if r.OffsiteID == r.WorldOffsiteID {
		return false, nil, fmt.Errorf("terrain-offsite-store-id and offsite-store-id are both %s, but the terrain needs a store of its own, apart from the world's backups. Set terrain-offsite-store and terrain-offsite-store-id to that store", r.OffsiteID)
	}
	away := wanted{r.Stores.Offsite, "the terrain's offsite store", r.OffsiteID, "the terrain-offsite-store setting", "terrain-offsite-store-id"}
	host := wanted{r.Stores.Host, "the host's terrain store", r.From.ID, "where the backup-terrain job mounts it from in the infra repo", "MCS_TERRAIN_STORE_ID in the infra repo"}
	stores := []wanted{away, host}
	for _, s := range stores {
		if err := s.check(ctx); err != nil {
			return false, nil, err
		}
	}
	// Listing takes no lock, so a store with other backups is refused before anything
	// locks or changes either one.
	found := make([][]Backup, len(stores))
	for i, s := range stores {
		var err error
		if found[i], err = s.Backups(ctx); err != nil {
			return false, nil, s.unreadable(err)
		}
		if slices.ContainsFunc(found[i], func(b Backup) bool { return !b.Terrain }) {
			return false, nil, fmt.Errorf("%s holds backups that aren't terrain backups, so it isn't a store of the terrain's own. Check %s", s.name, s.where)
		}
	}
	there, here := found[0], found[1]
	if len(here) == 0 {
		if r.LastFailed {
			if err := r.check(ctx); err != nil {
				return false, nil, err
			}
		}
		r.Say("The server has no terrain backup to copy, so the terrain's offsite store is left as it is.")
		return false, nil, nil
	}
	for _, s := range stores {
		inUse, err := s.InUse(ctx)
		if err != nil {
			return false, nil, s.unreadable(err)
		}
		if inUse {
			return false, nil, &Waiting{s.name + " is in use"}
		}
	}

	newest := latest(here)
	copying := !slices.ContainsFunc(there, func(b Backup) bool {
		return b.Origin == newest.Origin || b.Time.After(newest.Time)
	})
	if copying {
		r.Say(fmt.Sprintf("Copying the terrain backup on %s, made at %s, to the terrain's offsite store. This can take a while.", r.HostName, r.When(newest.Time)))
		if err := r.bring(ctx, here, there, newest); err != nil {
			var waiting *Waiting
			if errors.As(err, &waiting) {
				return false, nil, err
			}
			return false, nil, r.stopped(ctx, err)
		}
	}
	kept := latest(there)
	// leave is called once the store is known to be sound, and before anything is
	// removed or pruned, which can fail with the copy already good.
	leave := func(b Backup) { untold = r.leaveDate(ctx, b) }
	if copying || len(there) > 1 {
		arrived := ""
		if copying {
			arrived = newest.Origin
		}
		if kept, err = r.keepNewest(ctx, arrived, leave); err != nil {
			var waiting *Waiting
			if errors.As(err, &waiting) {
				return copying, untold, err
			}
			return false, untold, r.stopped(ctx, err)
		}
	} else {
		// A first copy that had to wait for its check is still unchecked, so no date is
		// left without one.
		if r.LastFailed || r.lacksDate(kept) {
			if err := r.check(ctx); err != nil {
				return false, nil, err
			}
		}
		leave(kept)
		// A removal that was cut off can have forgotten the older backup and not freed
		// its data.
		err := r.Stores.Offsite.Prune(ctx)
		if errors.Is(err, ErrInUse) {
			return false, untold, waitWhenInUse(err)
		}
		if err != nil {
			return false, untold, r.stopped(ctx, err)
		}
	}
	if copying {
		r.Say(fmt.Sprintf("The terrain backup made at %s is now offsite.", r.When(kept.Time)))
	} else {
		r.Say(fmt.Sprintf("There was no new terrain backup to copy. The one made at %s is offsite.", r.When(kept.Time)))
	}
	return copying, untold, nil
}

// check checks the offsite store, when there is nothing to copy to it.
func (r TerrainRun) check(ctx context.Context) error {
	err := r.Stores.Offsite.Check(ctx)
	if errors.Is(err, ErrInUse) {
		return waitWhenInUse(err)
	}
	if err != nil {
		return r.stopped(ctx, err)
	}
	return nil
}

// waitWhenInUse makes a *Waiting of an ErrInUse from the terrain's offsite store, and
// returns any other err as it is.
func waitWhenInUse(err error) error {
	if errors.Is(err, ErrInUse) {
		return &Waiting{"the terrain's offsite store is in use"}
	}
	return err
}

// lacksDate says whether the server's report has a terrain section without the date of
// kept.
func (r TerrainRun) lacksDate(kept Backup) bool {
	return r.Server != nil && (r.Server.Copy == nil || !r.Server.Copy.BackupAt.Equal(kept.Time))
}

// leaveDate tells the host that the offsite store has kept, when the server lacks that
// backup's date. Its error is a *DateNotLeft.
func (r TerrainRun) leaveDate(ctx context.Context, kept Backup) error {
	if !r.lacksDate(kept) {
		return nil
	}
	if err := r.Host.RecordTerrainCopy(ctx, wire.Copied{At: r.Now(), BackupAt: kept.Time}); err != nil {
		return &DateNotLeft{err}
	}
	return nil
}

// bring copies newest, one of the backups here, to the offsite store, which has those in
// there. When the store's disk seems too full, it first frees what no backup there uses,
// such as what a cut-off copy left behind.
func (r TerrainRun) bring(ctx context.Context, here, there []Backup, newest Backup) error {
	var shared []string // IDs in the host's store of those that the offsite store has
	for _, b := range here {
		if slices.ContainsFunc(there, func(t Backup) bool { return t.Origin == b.Origin }) {
			shared = append(shared, b.ID)
		}
	}
	lacking := []string{newest.ID}
	const away = "the terrain's offsite store"
	err := r.Stores.room(ctx, away, shared, lacking)
	var waiting *Waiting
	if errors.As(err, &waiting) {
		if err = r.Stores.Offsite.Prune(ctx); err == nil {
			err = r.Stores.room(ctx, away, shared, lacking)
		}
	}
	if err == nil {
		err = r.Stores.Offsite.Copy(ctx, lacking)
	}
	if errors.Is(err, ErrInUse) {
		return &Waiting{"one of the two stores is in use"}
	}
	return err
}

// keepNewest checks the offsite store and, only when that is well, removes every backup
// there but the newest, which it returns. arrived is the Origin of a backup that was just
// copied, which the store must list before anything is removed, or "". checked is called
// with the newest once the check is passed, before the removal. A store in use at the
// check or the removal gives a *Waiting.
func (r TerrainRun) keepNewest(ctx context.Context, arrived string, checked func(kept Backup)) (kept Backup, err error) {
	there, err := r.Stores.Offsite.Backups(ctx)
	if err != nil {
		return Backup{}, err
	}
	if arrived != "" && !slices.ContainsFunc(there, func(b Backup) bool { return b.Origin == arrived }) {
		return Backup{}, errors.New("the copy ended well, but the terrain's offsite store doesn't list the backup")
	}
	if err := r.Stores.Offsite.Check(ctx); err != nil {
		return Backup{}, waitWhenInUse(err)
	}
	kept = latest(there)
	checked(kept)
	var older []string
	for _, b := range there {
		if b.ID != kept.ID {
			older = append(older, b.ID)
		}
	}
	return kept, waitWhenInUse(r.Stores.Offsite.Remove(ctx, older))
}

// stopped adds to err which backups the offsite store has now, and that the next run
// tries again.
func (r TerrainRun) stopped(ctx context.Context, err error) error {
	there, listErr := r.Stores.Offsite.Backups(ctx)
	if listErr != nil {
		return fmt.Errorf("%w. What the terrain's offsite store has now can't be read: %w. The next run tries again", err, listErr)
	}
	slices.SortFunc(there, func(a, b Backup) int { return a.Time.Compare(b.Time) })
	made := make([]string, len(there))
	for i, b := range there {
		made[i] = "the one made at " + r.When(b.Time)
	}
	has := "no backup"
	if len(made) > 0 {
		has = strings.Join(made, " and ")
	}
	return fmt.Errorf("%w. The terrain's offsite store now has %s. The next run tries again", err, has)
}

// latest returns the newest of the backups, or the zero Backup when there are none.
func latest(backups []Backup) Backup {
	var newest Backup
	for _, b := range backups {
		if b.Time.After(newest.Time) {
			newest = b
		}
	}
	return newest
}
