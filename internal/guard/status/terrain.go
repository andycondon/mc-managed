package status

import (
	"errors"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Terrain is what the report knows of the terrain's backups.
type Terrain struct {
	Record    backup.TerrainRecord
	Copy      *wire.Copied    // the newest offsite copy, or nil
	Snapshots []wire.Snapshot // every backup in the terrain's store
	StoreErr  error           // why Snapshots couldn't be read, as Facts.StoreErr says it
}

// TerrainJob is what the status job reads the terrain's store with.
type TerrainJob struct {
	Store   backup.Store
	StoreID string // the ID that the store should have
}

// TerrainOnRecord returns what is on record of the terrain's backups, without asking its
// store. A record or a copy that can't be read counts as none, and say gets a line on it.
func TerrainOnRecord(
	records interface {
		Terrain() (backup.TerrainRecord, error)
	},
	copies interface{ TerrainCopied() (*wire.Copied, error) },
	say func(line string),
) *Terrain {
	terrain := &Terrain{StoreErr: ErrStoreNotAsked}
	if record, err := records.Terrain(); err != nil {
		say(fmt.Sprintf("The record of the terrain's backups isn't known: %v.", err))
	} else {
		terrain.Record = record
	}
	if copied, err := copies.TerrainCopied(); err != nil {
		say(fmt.Sprintf("The terrain's offsite copy isn't known: %v.", err))
	} else {
		terrain.Copy = copied
	}
	return terrain
}

// terrainWarnings returns what needs attention about the terrain's backups at the time
// at. Players see these texts.
func terrainWarnings(t Terrain, at time.Time, l Limits) []wire.Warning {
	var all []wire.Warning
	warn := func(id wire.WarningID, text string) { all = append(all, wire.Warning{ID: id, Text: text}) }
	if run := t.Record.LastRun; run != nil && run.Outcome != wire.OutcomeDone {
		failed := " failed: "
		if backup.SavedWorld(*run) {
			failed = " saved the terrain, but cleaning up or checking the store after it failed: "
		}
		warn(wire.WarningTerrainFailed, "the last terrain backup"+failed+terrainWhy(run.Failure))
	}

	stored, good := newest(t.Snapshots), t.Record.Good
	asked := !errors.Is(t.StoreErr, ErrStoreNotAsked)
	switch {
	case asked && t.StoreErr != nil:
		warn(wire.WarningTerrainStoreMissing, terrainStoreText(t.StoreErr))
	case asked && stored.IsZero(), !asked && good == nil:
		warn(wire.WarningTerrainOld, "there is no terrain backup")
	default:
		// A run that finds nothing changed makes no backup, so the last good run says
		// more than the newest backup does.
		last := stored
		if good != nil {
			last = good.RunAt
		}
		if at.Sub(last) > l.Terrain {
			warn(wire.WarningTerrainOld, "the terrain backup is overdue")
		}
	}

	made := stored
	if t.StoreErr != nil && good != nil {
		made = good.MadeAt
	}
	waiting := !made.IsZero() && (t.Copy == nil || made.After(t.Copy.BackupAt))
	if waiting && at.Sub(made) > l.TerrainCopy {
		warn(wire.WarningTerrainCopyOld, "the terrain's offsite copy is overdue")
	}
	return all
}

// terrainStoreText says what is wrong with a terrain store whose backups couldn't be
// read, with none of the error's own words.
func terrainStoreText(err error) string {
	var problem *backup.Problem
	if errors.As(err, &problem) &&
		(problem.Failure == wire.FailureNoStore || problem.Failure == wire.FailureWrongStore) {
		return terrainWhy(problem.Failure)
	}
	return "the terrain store can't be read"
}

// terrainWhy is why, for a terrain backup.
func terrainWhy(f wire.Failure) string {
	switch f {
	case wire.FailureNoStore:
		return "the terrain store is missing"
	case wire.FailureWrongStore:
		return "the terrain store isn't the expected one"
	case wire.FailureDamaged:
		return "the terrain store is damaged"
	case wire.FailureNoTerrain:
		return "the world has no terrain files"
	}
	return why(f)
}
