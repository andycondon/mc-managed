// Package status works out mcs-guard's report: how the game, the world and the backups
// are, and what needs attention. Job reads the facts, through what it is given, and leaves
// the report in the exchange folder.
package status

import (
	"errors"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Game returns the game's state. held says whether something holds the world's lock.
// ping asks the game for an answer, and is only called when the lock is held.
func Game(held bool, ping func() error) wire.GameState {
	switch {
	case !held:
		return wire.GameDown
	case ping() != nil:
		return wire.GameSilent
	}
	return wire.GameUp
}

// ErrStoreNotAsked is a Facts.StoreErr that says nothing about the store: a report with
// it has no warning about the store or the backups' age.
var ErrStoreNotAsked = errors.New("the store wasn't asked for its backups")

// Facts is what a report is made from.
type Facts struct {
	At          time.Time // when they were read
	Game        wire.GameState
	World       wire.World
	Snapshots   []wire.Snapshot // every backup in the store
	StoreErr    error           // why Snapshots couldn't be read, a backup.Problem when the store is missing or another one, ErrStoreNotAsked, or nil
	LastRun     map[wire.RunKind]wire.Run
	FreeDisk    int64        // in bytes
	OffsiteCopy *wire.Copied // the newest one, or nil
	Terrain     *Terrain     // nil on a server that makes no terrain backups
}

// Limits is how old things may get before the report warns.
type Limits struct {
	Backup      time.Duration // the newest backup
	Copy        time.Duration // the newest offsite copy
	Terrain     time.Duration // the last good terrain backup
	TerrainCopy time.Duration // a terrain backup that waits for its offsite copy
}

// Report returns the report of the facts. While the game has its world open, its log is
// of the run that isn't over, and doesn't say how the last stop went, so that is left out.
// A game that is starting has a new log before it opens its world. Until it does, it is
// reported as down with its last stop cut short, since nothing tells that from a crash.
func Report(f Facts, l Limits) wire.Status {
	if f.Game != wire.GameDown {
		f.World.LastStop = ""
	}
	s := wire.Status{
		At: f.At, Game: f.Game, World: f.World, Snapshots: f.Snapshots, LastRun: f.LastRun,
		FreeDisk: f.FreeDisk, OffsiteCopy: f.OffsiteCopy, Warnings: warnings(f, l),
	}
	if t := f.Terrain; t != nil {
		s.Terrain = &wire.Terrain{LastRun: t.Record.LastRun, Copy: t.Copy}
	}
	return s
}

// warnings returns what needs attention.
func warnings(f Facts, l Limits) []wire.Warning {
	var all []wire.Warning
	warn := func(id wire.WarningID, text string) { all = append(all, wire.Warning{ID: id, Text: text}) }
	for _, kind := range []wire.RunKind{wire.RunBackup, wire.RunProtect, wire.RunUndo} {
		run, ran := f.LastRun[kind]
		failed := " failed: "
		if kind == wire.RunBackup && backup.SavedWorld(run) {
			failed = " saved the world, but cleaning up or checking the store after it failed: "
		}
		if ran && run.Outcome != wire.OutcomeDone && !tooEarly(kind, run.Failure) {
			warn(wire.WarningBackupFailed, "the last "+string(kind)+failed+why(run.Failure))
		}
	}
	// With no store to look in, nothing is known of the backups' age.
	newest := newest(f.Snapshots)
	switch {
	case errors.Is(f.StoreErr, ErrStoreNotAsked):
	case f.StoreErr != nil:
		warn(wire.WarningStoreMissing, storeText(f.StoreErr))
	case newest.IsZero():
		warn(wire.WarningBackupOld, "there is no backup")
	case f.At.Sub(newest) > l.Backup:
		warn(wire.WarningBackupOld, "the newest backup is too old")
	}
	if f.OffsiteCopy == nil {
		warn(wire.WarningCopyOld, "there is no offsite copy")
	} else if f.At.Sub(f.OffsiteCopy.At) > l.Copy {
		warn(wire.WarningCopyOld, "the newest offsite copy is too old")
	}
	if f.Terrain != nil {
		all = append(all, terrainWarnings(*f.Terrain, f.At, l)...)
	}
	return all
}

// tooEarly says whether a job only ran before its hold was applied. mcsctl asks for a
// protect or an undo again until it is, so that is no failure.
func tooEarly(kind wire.RunKind, f wire.Failure) bool {
	return kind != wire.RunBackup && (f == wire.FailureNotAsked || f == wire.FailureRunning)
}

// newest returns when the newest of the backups was made, or the zero time when there
// is none.
func newest(backups []wire.Snapshot) time.Time {
	var newest time.Time
	for _, b := range backups {
		if b.Time.After(newest) {
			newest = b.Time
		}
	}
	return newest
}

// storeText says what is wrong with a store whose backups couldn't be read. Players may
// see it, so it has none of the error's own words.
func storeText(err error) string {
	var problem *backup.Problem
	if errors.As(err, &problem) {
		return why(problem.Failure)
	}
	return "the backup store can't be read"
}

// why says why a job refused or failed, to follow a colon.
func why(f wire.Failure) string {
	switch f {
	case wire.FailureNotAsked:
		return "nothing was asked of it"
	case wire.FailureNoStore:
		return "the backup store is missing"
	case wire.FailureWrongStore:
		return "the backup store isn't the expected one"
	case wire.FailureRunning:
		return "the game was still running"
	case wire.FailureCutShort:
		return "the game's last stop was cut short"
	case wire.FailureUnknown:
		return "it can't tell which Minecraft saved the world"
	case wire.FailureNewer:
		return "a newer Minecraft saved the world"
	case wire.FailureNoWorld:
		return "there is no world"
	case wire.FailureNothingToUndo:
		return "the release to go back to has no protected backup"
	case wire.FailureOutOfRoom:
		return "there isn't enough free disk"
	case wire.FailureDamaged:
		return "the backup store is damaged"
	case wire.FailureUndoFailed:
		return "it couldn't finish, so run it again"
	}
	return "its log says why"
}
