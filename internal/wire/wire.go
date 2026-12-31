// Package wire defines the two messages that cross between mcs-guard and
// mcsctl, Status and Copied, and holds nothing else. Package versioned writes
// and reads them with their format numbers.
//
// Any change to a message, a new field or a new word included, raises its
// format number, so an older reader refuses it instead of misreading it. mcsctl
// also has to keep working with the older mcs-guard on the server, so it still
// reads that one's Status and writes the Copied it reads: the development guide,
// docs/development.md, says how.
package wire

import "time"

// The format each message is written in, and the newest its reader knows.
const (
	StatusFormat = 3
	CopiedFormat = 1
)

// Status is mcs-guard's answer to mcsctl: how the game, the world and the
// backups are.
type Status struct {
	At          time.Time       `json:"at"` // when it was made
	Game        GameState       `json:"game"`
	World       World           `json:"world"`
	Snapshots   []Snapshot      `json:"snapshots,omitempty"`   // every backup in the host's store
	LastRun     map[RunKind]Run `json:"lastRun,omitempty"`     // a kind that never ran is left out
	FreeDisk    int64           `json:"freeDisk"`              // in bytes
	OffsiteCopy *Copied         `json:"offsiteCopy,omitempty"` // the newest one; nil when there is none
	Warnings    []Warning       `json:"warnings,omitempty"`
	Terrain     *Terrain        `json:"terrain,omitempty"` // nil when the server makes no terrain backups
}

// Terrain is how the backups of the terrain are, Distant Horizons' files, which
// have a store of their own.
type Terrain struct {
	LastRun *Run    `json:"lastRun,omitempty"` // how the last terrain backup ended; nil when none ran
	Copy    *Copied `json:"copy,omitempty"`    // the newest offsite copy of it that mcs-guard was told of
}

// Copied tells mcs-guard of the newest offsite copy.
type Copied struct {
	At       time.Time `json:"at"`       // when the copy was made
	BackupAt time.Time `json:"backupAt"` // when the newest backup in it was made
}

// GameState is what the game is doing.
type GameState string

const (
	GameDown   GameState = "down"   // nothing holds the world's lock
	GameUp     GameState = "up"     // the lock is held, and the game answers
	GameSilent GameState = "silent" // the lock is held, and the game doesn't answer
)

// World is the world the game plays.
type World struct {
	Version  *GameVersion `json:"version,omitempty"`  // nil when there is no world, or it can't be read
	LastStop StopKind     `json:"lastStop,omitempty"` // empty when the game has never stopped, or has its world open now
}

// GameVersion is a Minecraft version.
type GameVersion struct {
	Name        string `json:"name"`
	DataVersion int    `json:"dataVersion"` // Minecraft's number for the world format
}

// StopKind is how the game's last stop ended.
type StopKind string

const (
	StopClean StopKind = "clean" // the world was saved
	StopCut   StopKind = "cut"   // it wasn't, or not all of it
)

// Snapshot is one backup in the store.
type Snapshot struct {
	ID          string      `json:"id"`
	Time        time.Time   `json:"time"`
	Version     GameVersion `json:"version"`
	Release     string      `json:"release"` // the release the world was last played on
	Protected   bool        `json:"protected"`
	ProtectedOn time.Time   `json:"protectedOn,omitzero"` // the day it was protected
}

// Run is how the last run of one of mcs-guard's jobs ended. mcs-guard also keeps it
// on disk, so a change to it raises the format number in internal/guard/runs too.
type Run struct {
	For     string    `json:"for,omitempty"` // the release a protect was for, or the undo's ID
	At      time.Time `json:"at"`
	Outcome Outcome   `json:"outcome"`
	Failure Failure   `json:"failure,omitempty"` // empty when the outcome is done
	Backup  string    `json:"backup,omitempty"`  // the ID of the snapshot it made or used
}

// RunKind is a job whose last run is remembered.
type RunKind string

const (
	RunBackup  RunKind = "backup"
	RunProtect RunKind = "protect"
	RunUndo    RunKind = "undo"
)

// Outcome is how a run ended.
type Outcome string

const (
	OutcomeDone    Outcome = "done"
	OutcomeRefused Outcome = "refused" // it changed nothing
	OutcomeFailed  Outcome = "failed"  // it went wrong part way
)

// Failure is why a run refused or failed.
type Failure string

const (
	FailureNotAsked      Failure = "not-asked"       // no release or undo is set for the job
	FailureNoStore       Failure = "no-store"        // the store is missing
	FailureWrongStore    Failure = "wrong-store"     // the store's ID isn't the expected one
	FailureRunning       Failure = "running"         // the game still holds the world's lock
	FailureCutShort      Failure = "cut-short"       // the last stop didn't end in a clean save
	FailureUnknown       Failure = "unknown"         // the world's version can't be read or isn't known
	FailureNewer         Failure = "newer"           // a newer Minecraft saved the world
	FailureNoWorld       Failure = "no-world"        // there is no world, though the server has had a release
	FailureNoTerrain     Failure = "no-terrain"      // the world has no terrain files
	FailureNothingToUndo Failure = "nothing-to-undo" // the release to go back to has no protected backup
	FailureOutOfRoom     Failure = "out-of-room"     // it would leave too little free disk
	FailureDamaged       Failure = "damaged"         // the store is damaged
	FailureUndoFailed    Failure = "undo-failed"     // an undo couldn't finish; running it again does
	FailureOther         Failure = "other"
)

// Warning is something that needs the owner's attention.
type Warning struct {
	ID   WarningID `json:"id"`
	Text string    `json:"text"` // what to tell a person
}

// WarningID names a warning. mcsctl's own warnings aren't here, since they
// never cross.
type WarningID string

const (
	WarningBackupFailed WarningID = "backup-failed" // the last backup, protect or undo refused or failed, other than a protect or undo that only ran too early (not-asked, running). There is one for each such job, in the order backup, protect, undo, and mcsctl relies on it
	WarningStoreMissing WarningID = "store-missing" // the host's store is missing, isn't the expected one, or can't be read
	WarningBackupOld    WarningID = "backup-old"    // there is no backup, or the newest is too old
	WarningCopyOld      WarningID = "copy-old"      // there is no offsite copy, or the newest is too old

	WarningTerrainFailed       WarningID = "terrain-failed"        // the last terrain backup refused or failed
	WarningTerrainStoreMissing WarningID = "terrain-store-missing" // the terrain's store is missing, isn't the expected one, or can't be read
	WarningTerrainOld          WarningID = "terrain-old"           // there is no terrain backup, or the last good run is too long ago
	WarningTerrainCopyOld      WarningID = "terrain-copy-old"      // the newest terrain backup has waited too long for its offsite copy
)
