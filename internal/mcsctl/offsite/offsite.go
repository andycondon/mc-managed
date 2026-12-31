// Package offsite is the offsite copy: every backup in the host's store, brought over to
// a store that is left when the host is lost, and the newest terrain backup, brought over
// to a store of its own.
package offsite

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andycondon/mc-managed/internal/protection"
	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

// What a Store says in an error, for errors.Is.
var (
	ErrNoStore = errors.New("the store is missing")
	ErrInUse   = errors.New("the store is in use")
)

// Backup is one backup in a store.
type Backup struct {
	ID         string    // its ID in this store, which changes when its tags do
	Origin     string    // the ID it had when it was made, which its copies keep
	Time       time.Time // when it was made
	Protection Protection
	Release    string // the release it was last played on, or "" when the store doesn't say
	Terrain    bool   // it is marked as terrain: it holds the world's terrain files and nothing else
}

// Protection says whether a backup is protected from every trim. The zero one says it isn't.
type Protection struct {
	On    bool
	Since time.Time // the day it was protected, at 00:00 UTC, or zero when it isn't, or when that can't be read
}

// or returns the protection of a backup that is there twice: it is protected if either
// is, since the later day.
func (p Protection) or(other Protection) Protection {
	if !p.On || other.On && other.Since.After(p.Since) {
		return other
	}
	return p
}

func (p Protection) equal(other Protection) bool {
	return p.On == other.On && p.Since.Equal(other.Since)
}

// Store is a backup store, as a copy asks about it. It is never made here: one that
// isn't there is an ErrNoStore.
type Store interface {
	ID(ctx context.Context) (string, error)
	// InUse says whether another program has the store locked. A lock that a killed
	// program left behind doesn't count, once that can be told.
	InUse(ctx context.Context) (bool, error)
	Backups(ctx context.Context) ([]Backup, error)
	// Size returns how many bytes the backups with those IDs take up in the store
	// together. What they share counts once.
	Size(ctx context.Context, ids []string) (int64, error)
}

// Offsite is the store that a copy goes to.
type Offsite interface {
	Store
	// Copy brings over the backups with those IDs in the host's store, tags included.
	// When either store is locked it copies nothing, and returns an ErrInUse.
	Copy(ctx context.Context, ids []string) error
	// Protect gives a backup of this store that protection in place of the one it has.
	Protect(ctx context.Context, b Backup, as Protection) error
	// Trim removes the backups that keep's counts don't keep, and no protected one.
	Trim(ctx context.Context, keep Retention) error
	// KeptByCounts returns the IDs of the backups in the store that keep's daily, weekly
	// and monthly counts alone would keep. Protection saves none here, though a protected
	// backup is still counted, and can be kept by a count, like any other. It changes
	// nothing and takes no lock.
	KeptByCounts(ctx context.Context, keep Retention) (ids []string, err error)
	// Check looks for damage. It is an error when there is any.
	Check(ctx context.Context) error
	// Remove takes the backups with those IDs out of this store, protected or not, and
	// frees the room that only they used. With none it does nothing.
	Remove(ctx context.Context, ids []string) error
	// Prune frees the room of data that no backup uses, such as what a copy or a removal
	// that was cut off left behind.
	Prune(ctx context.Context) error
}

// Retention is how many backups a trim keeps.
type Retention struct{ Daily, Weekly, Monthly int }

// HostStore is what the host's own jobs are told of its store.
type HostStore struct {
	Folder string // where it is on the host, a full path
	ID     string // the ID it must have
	Keep   Retention
	// KeepReleases is how many releases' backups stay protected on the host, and
	// ProtectFor is for how long.
	KeepReleases int
	ProtectFor   time.Duration
}

// TerrainStore is what the host's terrain job is told of its store.
type TerrainStore struct {
	Folder string // where it is on the host, a full path
	ID     string // the ID it must have
}

// Stores are the two stores of a copy.
type Stores struct {
	Host     Store
	Offsite  Offsite
	FreeDisk func() (int64, error) // the room left on the offsite store's disk, in bytes; nil when it isn't a folder on this machine
}

// Copier makes the offsite copies.
type Copier struct {
	Stores
	From      HostStore
	OffsiteID string // the ID the offsite store must have
	// LastTrim is when the host's backup job last ended well, by its report, or zero
	// when the last one didn't or that isn't known. A copy judges as of then whether a
	// protection's time had run out, and with zero none has.
	LastTrim time.Time
}

// Made is a copy that was made.
type Made struct {
	Added  int       // how many backups it brought over
	Newest time.Time // when the newest backup in the offsite store was made
	// Lost is how many backups the host's store has lost, for which nothing was taken
	// away from the offsite store, or 0 when nothing was held back.
	Lost int
}

// Waiting is the error when nothing was copied now, for a reason that may be gone at the
// next run.
type Waiting struct{ Why string }

func (w *Waiting) Error() string { return w.Why }

// Copy brings over every backup that the offsite store lacks, makes the same ones
// protected there as on the host, then trims the store and checks it. When the host's
// store has lost backups, it takes no protection off and trims nothing. It refuses, and
// copies nothing, when a store is missing or isn't the expected one.
func (c Copier) Copy(ctx context.Context) (Made, error) {
	here, there, err := c.look(ctx)
	if err != nil {
		return Made{}, err
	}
	have := map[string]bool{}
	for _, b := range there {
		have[b.Origin] = true
	}
	var shared, lacking []string // IDs in the host's store
	for _, b := range here {
		if have[b.Origin] {
			shared = append(shared, b.ID)
		} else {
			lacking = append(lacking, b.ID)
		}
	}
	if len(lacking) > 0 {
		err := c.room(ctx, "the offsite store", shared, lacking)
		if err == nil {
			err = c.Offsite.Copy(ctx, lacking)
		}
		if errors.Is(err, ErrInUse) {
			return Made{}, &Waiting{"one of the two stores is in use"}
		}
		if err != nil {
			return Made{}, err
		}
	}
	lost, err := c.lost(ctx, here, there)
	if err == nil {
		err = c.tidy(ctx, here, there, lost > 0)
	}
	switch {
	case err != nil && lost > 0:
		return Made{}, fmt.Errorf("nothing was taken away from the offsite store since the host's store has lost backups, but protecting or checking the offsite store failed. Change nothing in either, and see %s: %w", runbook.BackupStore, err)
	case err != nil:
		return Made{}, fmt.Errorf("the offsite store has every backup, but it isn't trimmed and checked, which the next copy tries again: %w", err)
	}
	return Made{Added: len(lacking), Newest: newestOf(slices.Concat(here, there)), Lost: lost}, nil
}

// Due says whether a copy is due at now: the offsite store has no backup, or its newest
// was made more than interval ago. newest is when that one was made, or zero when there
// is none. It asks the host's store nothing and takes no lock. It refuses, as Copy does,
// when the offsite store is missing or isn't the expected one.
func (c Copier) Due(ctx context.Context, now time.Time, interval time.Duration) (due bool, newest time.Time, err error) {
	away := c.wantOffsite()
	if err := away.check(ctx); err != nil {
		return false, time.Time{}, err
	}
	there, err := away.Backups(ctx)
	if err != nil {
		return false, time.Time{}, away.unreadable(err)
	}
	newest = newestOf(there)
	return len(there) == 0 || now.Sub(newest) > interval, newest, nil
}

// newestOf returns when the newest of the backups was made, or zero when there are none.
func newestOf(backups []Backup) time.Time {
	var newest time.Time
	for _, b := range backups {
		if b.Time.After(newest) {
			newest = b.Time
		}
	}
	return newest
}

// wanted is a store of a copy, with what it takes to know it is the expected one.
type wanted struct {
	Store
	name, id  string
	where, is string // the settings that say where it is and what its ID is
}

func (c Copier) wantOffsite() wanted {
	return wanted{c.Offsite, "the offsite store", c.OffsiteID, "the offsite-store setting", "offsite-store-id"}
}

// check is an error when the store is missing, can't be read or isn't the expected one.
func (w wanted) check(ctx context.Context) error {
	id, err := w.ID(ctx)
	switch {
	case errors.Is(err, ErrNoStore):
		return fmt.Errorf("%s is missing: check %s, and look for it, such as on a disk that isn't mounted, before you make a new one", w.name, w.where)
	case err != nil:
		return w.unreadable(err)
	case id != w.id:
		return fmt.Errorf("%s isn't the expected one: its ID is %s, and %s is %s. Put the right store back, and change the setting only if you mean to change stores", w.name, id, w.is, w.id)
	}
	return nil
}

func (w wanted) unreadable(err error) error {
	return fmt.Errorf("%s can't be read: %w", w.name, err)
}

// look returns the backups in the host's store and in the offsite one, once each is
// known to be the expected store and not in use.
func (c Copier) look(ctx context.Context) (here, there []Backup, err error) {
	stores := []wanted{
		c.wantOffsite(),
		{c.Host, "the host's store", c.From.ID, "where the backup job mounts it from in the infra repo", "MCS_STORE_ID in the infra repo"},
	}
	for _, s := range stores {
		if err := s.check(ctx); err != nil {
			return nil, nil, err
		}
	}
	found := make([][]Backup, len(stores))
	for i, s := range stores {
		inUse, err := s.InUse(ctx)
		if err == nil && inUse {
			return nil, nil, &Waiting{s.name + " is in use"}
		}
		if err == nil {
			found[i], err = s.Backups(ctx)
		}
		if err != nil {
			return nil, nil, s.unreadable(err)
		}
	}
	// A store with no backup at all is more likely a wrong or new one than one to copy
	// from, so it is refused rather than taken to have lost every backup.
	if len(found[1]) == 0 {
		return nil, nil, errors.New("the host's store has no backup to copy: make one with `mcsctl backup`")
	}
	return found[1], found[0], nil
}

// room is a Waiting error, which calls the offsite store name, when that store's disk has less room than the copy
// needs: what the lacking backups take up on the host, less what they share with those
// that the offsite store has.
func (s Stores) room(ctx context.Context, name string, shared, lacking []string) error {
	if s.FreeDisk == nil {
		return nil
	}
	need, err := s.Host.Size(ctx, slices.Concat(shared, lacking))
	if err != nil {
		return err
	}
	if len(shared) > 0 {
		already, err := s.Host.Size(ctx, shared)
		if err != nil {
			return err
		}
		need -= already
	}
	free, err := s.FreeDisk()
	if err != nil {
		return err
	}
	if free < need {
		return &Waiting{fmt.Sprintf("%s's disk has %.1f GB free, and the copy needs %.1f GB, so free room on it", name, float64(free)/1e9, float64(need)/1e9)}
	}
	return nil
}

// lost returns how many backups the host's store has lost: those that were in the offsite
// store before the copy, that no backup on the host has the Origin of, and that the host
// wouldn't have removed, being still protected or still kept by the counts. It is asked
// after the copy, so that the offsite store holds all the backups that are known.
func (c Copier) lost(ctx context.Context, here, there []Backup) (int, error) {
	onHost := map[string]bool{}
	for _, b := range here {
		onHost[b.Origin] = true
	}
	missing := slices.DeleteFunc(slices.Clone(there), func(b Backup) bool { return onHost[b.Origin] })
	if len(missing) == 0 {
		return 0, nil
	}
	kept, err := c.Offsite.KeptByCounts(ctx, c.From.Keep)
	if err != nil {
		return 0, err
	}
	lost := map[string]bool{} // by Origin
	for _, b := range missing {
		if slices.Contains(kept, b.ID) {
			lost[b.Origin] = true
		}
	}
	known := snapshots(slices.Concat(here, missing))
	ended := map[string]bool{}
	// The host ends protection only when it trims, so a protection's time is judged as of
	// LastTrim: not by the clock, nor by a newer backup on the host, which is saved
	// before a trim, or with none.
	for _, one := range protection.Lapsed(known, c.From.KeepReleases, c.From.ProtectFor, c.LastTrim) {
		ended[one.ID] = true
	}
	for _, one := range known {
		if one.Protected && !onHost[one.ID] && !ended[one.ID] {
			lost[one.ID] = true
		}
	}
	return len(lost), nil
}

// snapshots returns the backups as the rule that ends protection takes them: each Origin
// once, as its ID, with the protection that its backups have together.
func snapshots(backups []Backup) []wire.Snapshot {
	together := protections(backups)
	var all []wire.Snapshot
	seen := map[string]bool{}
	for _, b := range backups {
		if seen[b.Origin] {
			continue
		}
		seen[b.Origin] = true
		is := together[b.Origin]
		all = append(all, wire.Snapshot{ID: b.Origin, Time: b.Time, Release: b.Release, Protected: is.On, ProtectedOn: is.Since})
	}
	return all
}

// protections returns the protection of each backup, by its Origin. A store can have a
// backup twice, when a change of its protection was cut off.
func protections(backups []Backup) map[string]Protection {
	by := map[string]Protection{}
	for _, b := range backups {
		by[b.Origin] = by[b.Origin].or(b.Protection)
	}
	return by
}

// tidy gives each backup that was there before the copy the protection it has on the
// host now, then trims the offsite store and checks it. One that is gone from the host
// has none. After a loss on the host, it takes nothing away: a backup that is protected
// offsite keeps exactly that, only one that isn't gets the host's, and nothing is trimmed.
func (c Copier) tidy(ctx context.Context, here, there []Backup, loss bool) error {
	onHost := protections(here)
	for _, b := range there {
		want := onHost[b.Origin]
		if want.equal(b.Protection) || loss && b.Protection.On {
			continue
		}
		if err := c.Offsite.Protect(ctx, b, want); err != nil {
			return err
		}
	}
	if !loss {
		if err := c.Offsite.Trim(ctx, c.From.Keep); err != nil {
			return err
		}
	}
	return c.Offsite.Check(ctx)
}

// Host is the machine the game runs on, as a copy tells it.
type Host interface {
	// RecordCopy leaves the newest copy's date on the host, then has the players' join
	// message updated. A NotTold error means that the host has the date all the same.
	RecordCopy(ctx context.Context, copied wire.Copied) error
}

// NotTold is a Host's error when it has the copy's date, but its job that updates the
// join message didn't run or failed.
type NotTold struct{ Why string }

func (n *NotTold) Error() string { return n.Why }
