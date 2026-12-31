// Package backup is how mcs-guard backs up the world: what has to be true first,
// the backup itself, and what is done for the store after it. It is also how
// mcs-guard undoes, putting a protected backup in the world's place, and how a backup
// is restored beside the world, to be brought back by hand. It records how each run
// of the backup, protect and undo jobs ended, and fails a job whose run can't be
// recorded. It also backs up the world's terrain, in a store of its own that keeps
// only the newest backup, and records how those runs ended.
package backup

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/protection"
	"github.com/andycondon/mc-managed/internal/wire"
)

// What a World or a Store says in an error, for errors.Is.
var (
	ErrRunning = errors.New("the game is still running, and this job needs it stopped")
	ErrNoWorld = errors.New("there is no world")
	ErrNoStore = errors.New("the store is missing")
	ErrDamaged = errors.New("the store is damaged")
)

// ErrUndoFailed is in the error of an undo that started and couldn't finish.
var ErrUndoFailed = errors.New("the undo couldn't finish, so keep the game stopped and run the undo again")

// World is the world the game plays, as a job asks about it.
type World interface {
	// Lock takes the world's own lock, which the game holds while it runs, and
	// returns what lets it go. While the game has it, it returns an ErrRunning.
	Lock() (unlock func(), err error)
	// LastStop returns how the game's last stop ended, or "" when the game never
	// ran.
	LastStop() (wire.StopKind, error)
	// Version returns the Minecraft version that saved the world, or an ErrNoWorld when
	// there is none.
	Version() (wire.GameVersion, error)
	// TerrainFiles returns the files that hold the world's Distant Horizons terrain, at
	// any depth, as paths inside the world's folder, in a steady order. A world with
	// none has an empty list.
	TerrainFiles() ([]string, error)
}

// Store is a backup store: that of the world, or that of its terrain. It is never made
// here: one that isn't there is an ErrNoStore.
//
// Any of its calls may come upon damage, and returns an ErrDamaged when it can tell.
type Store interface {
	ID(ctx context.Context) (string, error)
	// Growth returns how many bytes a backup would add to the store.
	Growth(ctx context.Context, b Backup) (int64, error)
	// Save makes a backup. When the world hasn't changed since the newest one, it
	// makes none and returns that one.
	Save(ctx context.Context, b Backup) (Saved, error)
	// Snapshots returns every backup, the oldest first.
	Snapshots(ctx context.Context) ([]wire.Snapshot, error)
	// Protect gives the backup b.ID exactly b's Version, Release and ProtectedOn and
	// makes it protected. That changes the backup's ID, as in restic, and Protect
	// returns the new one.
	Protect(ctx context.Context, b wire.Snapshot) (id string, err error)
	// Unprotect makes protected backups ordinary ones. That changes their IDs too, as
	// in restic.
	Unprotect(ctx context.Context, backups ...wire.Snapshot) error
	// Size returns how many bytes the backup with this ID takes once restored.
	Size(ctx context.Context, id string) (int64, error)
	// Restore puts all of the backup with this ID in folder, which is a new one or an
	// empty one. When it fails, part of the backup may be there.
	//
	// Size and Restore can also fail from damage without saying so, and Check then may
	// tell.
	Restore(ctx context.Context, id, folder string) error
	// Trim removes the backups that keep's counts don't keep, and no protected one.
	Trim(ctx context.Context, keep settings.Retention) error
	// OnlyTerrain reports whether every backup in the store is marked as terrain,
	// which is so of an empty store. It takes no lock and writes nothing.
	OnlyTerrain(ctx context.Context) (bool, error)
	// Remove takes these backups out of the store, protected or not. With none it does
	// nothing. Their data keeps its room until a Prune.
	Remove(ctx context.Context, backups ...wire.Snapshot) error
	// Prune frees the room of the data that no backup uses, such as that of a removed
	// backup or of a run that was killed, though a file that such a run hadn't finished
	// writing can stay, about one pack in size. It can be a job's first call that takes
	// the store's lock.
	Prune(ctx context.Context) error
	// Check looks for damage, and returns an ErrDamaged when it finds any. It doesn't
	// read the data of the backups, so it can miss damage there.
	Check(ctx context.Context) error
}

// Backup is a backup to make.
//
// With Terrain it holds only those files, each at its place in the world, and is marked
// as terrain. What Skip names is left out of it too.
type Backup struct {
	Folder  string           // the world's folder
	Skip    []string         // the paths to leave out, each from the root of the disk
	Version wire.GameVersion // the Minecraft that saved the world
	Release string           // the release it was last played on, or "" before the first one
	Terrain []string         // the terrain files to back up, as paths inside Folder
}

// Saved is the backup that now holds the world.
type Saved struct {
	ID  string
	New bool // false when an earlier backup already held all of it
	// MadeAt is when the backup was made, as the store lists it, or zero when that
	// isn't known. Only the terrain job fills it in.
	MadeAt time.Time
}

// Problem is why a job refused. It has changed no backup and nothing in the world,
// though a terrain job may have freed unused room in its store first.
type Problem struct {
	Failure wire.Failure // empty when no name fits: a restore's own refusals
	Err     error
}

func (p *Problem) Error() string { return p.Err.Error() }
func (p *Problem) Unwrap() error { return p.Err }

// refuse returns a Problem.
func refuse(why wire.Failure, format string, args ...any) error {
	return &Problem{Failure: why, Err: fmt.Errorf(format, args...)}
}

// Ended is the record of a job that started at a time and ended with err, or well
// when err is nil. saved is the backup it made or used, if it came to that. An error
// that is no Problem, ErrDamaged or ErrUndoFailed is a failure with no name. A damaged
// store is named before an undo that couldn't finish.
func Ended(at time.Time, saved Saved, err error) wire.Run {
	run := wire.Run{At: at, Outcome: wire.OutcomeDone, Backup: saved.ID}
	var problem *Problem
	switch {
	case errors.As(err, &problem):
		run.Outcome, run.Failure = wire.OutcomeRefused, problem.Failure
	case errors.Is(err, ErrDamaged):
		run.Outcome, run.Failure = wire.OutcomeFailed, wire.FailureDamaged
	case errors.Is(err, ErrUndoFailed):
		run.Outcome, run.Failure = wire.OutcomeFailed, wire.FailureUndoFailed
	case err != nil:
		run.Outcome, run.Failure = wire.OutcomeFailed, wire.FailureOther
	}
	return run
}

// What a wrong-store message calls the setting that holds the ID the store must have.
const (
	WorldStoreSetting = "MCS_STORE_ID"
	// The terrain job's MCS_STORE_ID only repeats the terrain's setting, so changing it
	// there would leave the setting with the old ID.
	TerrainStoreSetting = "MCS_TERRAIN_STORE_ID, which the terrain job's MCS_STORE_ID repeats,"
)

// Maker makes the backups of one world in one store.
type Maker struct {
	World       World
	Store       Store
	FreeDisk    func() (int64, error) // the room left on the store's disk, in bytes
	StoreID     string                // the ID the store must have
	Folder      string                // the world's folder
	Skip        []string              // the paths to leave out, each from the root of the disk
	Release     string                // the release the world was last played on, or ""
	MinFreeDisk int64                 // the room a backup must leave, in bytes
	forTerrain  bool                  // set by Terrain: the store is the terrain's own
}

// CheckStore checks that the store is there and has the ID want, which is held by what
// its message calls setting. It returns a Problem when the store isn't there or has
// another ID, and any other error when that can't be told.
func CheckStore(ctx context.Context, store Store, want, setting string) error {
	id, err := store.ID(ctx)
	switch {
	case errors.Is(err, ErrNoStore):
		return refuse(wire.FailureNoStore, "%w", err)
	case err != nil:
		return err
	case id != want:
		return refuse(wire.FailureWrongStore, "the store isn't the expected one: its ID is %s, and %s is %s. Put the right store back, and change the setting only if you mean to change stores", id, setting, want)
	}
	return nil
}

// Ready checks that the store is the expected one, that the game is stopped and that
// its last stop saved the world. It holds the world's lock until unlock is called.
func (m Maker) Ready(ctx context.Context) (unlock func(), err error) {
	unlock, stop, err := m.open(ctx)
	if err != nil {
		return nil, err
	}
	if stop != wire.StopClean {
		unlock()
		return nil, cutShort()
	}
	return unlock, nil
}

// open takes the world's lock as lockWorld does and reads how the last stop ended. It
// holds the lock until unlock is called.
func (m Maker) open(ctx context.Context) (unlock func(), stop wire.StopKind, err error) {
	setting := WorldStoreSetting
	if m.forTerrain {
		setting = TerrainStoreSetting
	}
	unlock, err = lockWorld(ctx, m.Store, m.StoreID, setting, m.World)
	if err != nil {
		return nil, "", err
	}
	stop, err = m.World.LastStop()
	if err != nil {
		unlock()
		return nil, "", err
	}
	return unlock, stop, nil
}

// lockWorld checks that the store is the expected one and that the game is stopped,
// and holds the world's lock until unlock is called.
func lockWorld(ctx context.Context, store Store, storeID, setting string, world World) (unlock func(), err error) {
	if err := CheckStore(ctx, store, storeID, setting); err != nil {
		return nil, err
	}
	unlock, err = world.Lock()
	switch {
	case errors.Is(err, ErrRunning):
		return nil, refuse(wire.FailureRunning, "%w", err)
	case err != nil:
		return nil, err
	}
	return unlock, nil
}

// cutShort refuses a job because nothing shows that the last stop saved the world.
func cutShort() error {
	return refuse(wire.FailureCutShort, "the game's log doesn't show the whole world saved after the last stop began, so the world may be only half saved. Put right any failed save in the log, such as from a full disk. Start the game, look over the world, then run the job again after a clean stop. Minecraft 26.3 and newer show a save only with RCON on, so leave ENABLE_RCON on")
}

// unreadable refuses a job because the world's version can't be read. errors.Is finds
// err in the refusal.
func unreadable(err error) error {
	return refuse(wire.FailureUnknown, "it can't tell which Minecraft saved the world: %w", err)
}

// version returns the Minecraft that saved the world, and refuses when that can't be
// told. errors.Is finds an ErrNoWorld in the refusal.
func (m Maker) version() (wire.GameVersion, error) {
	version, err := m.World.Version()
	if errors.Is(err, ErrNoWorld) {
		err = fmt.Errorf("%w. A new server has none until its first release. Otherwise look for it before the game makes a new one", err)
	}
	if err != nil {
		return wire.GameVersion{}, unreadable(err)
	}
	return version, nil
}

// Make backs up the world. The caller holds the world's lock and has found the last
// stop clean, as Ready does: Make checks neither. It refuses when it can't tell the
// world's version, or when there isn't room.
func (m Maker) Make(ctx context.Context) (Saved, error) {
	version, err := m.version()
	if err != nil {
		return Saved{}, err
	}
	return m.save(ctx, Backup{Folder: m.Folder, Skip: m.Skip, Version: version, Release: m.Release})
}

// save makes the backup b, and refuses when there isn't room for it.
func (m Maker) save(ctx context.Context, b Backup) (Saved, error) {
	free, err := m.FreeDisk()
	if err != nil {
		return Saved{}, err
	}
	growth, err := m.Store.Growth(ctx, b)
	if err != nil {
		return Saved{}, err
	}
	if err := checkRoom(free, growth, m.MinFreeDisk); err != nil {
		return Saved{}, err
	}
	return m.Store.Save(ctx, b)
}

// checkRoom refuses when a disk with free bytes can't take needs more and still have
// keep left.
func checkRoom(free, needs, keep int64) error {
	if free-needs < keep {
		return refuse(wire.FailureOutOfRoom, "there isn't enough room: the disk has %s free, the backup needs %s, and MCS_MIN_FREE_DISK keeps %s. Free room on the host's disk, then run it again", size(free), size(needs), size(keep))
	}
	return nil
}

// size writes bytes as the settings do.
func size(bytes int64) string { return fmt.Sprintf("%.1fG", float64(bytes)/(1<<30)) }

// Routine is the backup job.
type Routine struct {
	Maker     Maker
	Retention settings.Retention
	Today     time.Time // the day that protection is counted to
}

// Run backs up the world, ends the protection of the backups that have had their
// time, trims the store and checks it. The backup it returns is there even when
// what came after it failed.
func (r Routine) Run(ctx context.Context) (Saved, error) {
	unlock, err := r.Maker.Ready(ctx)
	if err != nil {
		return Saved{}, err
	}
	defer unlock()
	saved, err := r.Maker.Make(ctx)
	if err == nil {
		if err = r.cleanUp(ctx); err != nil && !errors.Is(err, ErrDamaged) {
			err = fmt.Errorf("the world is saved, in backup %s, but the old backups weren't all cleaned up this time: %w", saved.ID, err)
		}
	}
	var refused *Problem
	if errors.As(err, &refused) {
		return saved, err
	}
	// Damage can also be why the backup or the trim failed, so this comes after a
	// failure too.
	switch checked := r.Maker.Store.Check(ctx); {
	case errors.Is(checked, ErrDamaged):
		return saved, checked
	case err == nil && checked != nil:
		return saved, fmt.Errorf("the world is saved, in backup %s, but the store couldn't be checked: %w", saved.ID, checked)
	}
	return saved, err
}

// cleanUp ends the protection of the backups that have had their time, then trims the
// store.
func (r Routine) cleanUp(ctx context.Context) error {
	all, err := r.Maker.Store.Snapshots(ctx)
	if err != nil {
		return err
	}
	if err := r.Maker.Store.Unprotect(ctx, protection.Lapsed(all, r.Retention.KeepReleases, r.Retention.ProtectFor, r.Today)...); err != nil {
		return err
	}
	return r.Maker.Store.Trim(ctx, r.Retention)
}
