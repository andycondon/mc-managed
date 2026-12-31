package backup

import (
	"errors"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/wire"
)

// TerrainRecord is what is kept of the runs of the terrain backup. mcs-guard keeps it
// on disk, so a change to it raises the format number in internal/guard/runs.
type TerrainRecord struct {
	LastRun *wire.Run    `json:"lastRun,omitempty"` // nil before the first run
	Good    *GoodTerrain `json:"good,omitempty"`    // nil when no run has saved the terrain or found it unchanged
}

// GoodTerrain is of the last run that saved the terrain or found it unchanged.
type GoodTerrain struct {
	RunAt  time.Time `json:"runAt"`  // when that run started
	Backup string    `json:"backup"` // the backup that holds the terrain
	MadeAt time.Time `json:"madeAt"` // when that backup was made
}

// After returns the record after a run that started at began, made or used saved and
// ended with err. When the run didn't save the terrain, Good stays as it was.
//
// When saved doesn't say when its backup was made, a new one is taken as made at
// began. So is an old one, unless the record already has a time for it.
func (r TerrainRecord) After(began time.Time, saved Saved, err error) TerrainRecord {
	run := Ended(began, saved, err)
	r.LastRun = &run
	if !SavedWorld(run) {
		return r
	}
	made := saved.MadeAt
	if made.IsZero() {
		made = began
		if !saved.New && r.Good != nil && r.Good.Backup == saved.ID {
			made = r.Good.MadeAt
		}
	}
	r.Good = &GoodTerrain{RunAt: began, Backup: saved.ID, MadeAt: made}
	return r
}

// TerrainRecords keeps the record of the terrain backup.
type TerrainRecords interface {
	// Terrain returns the record, which is empty before the first run.
	Terrain() (TerrainRecord, error)
	// RecordTerrain puts record in the place of the one kept.
	RecordTerrain(record TerrainRecord) error
}

// RecordTerrain has records keep how a run of the terrain backup ended, as After
// takes it. It returns err, joined with why the run couldn't be recorded. A record
// that can't be read is left as it is.
func RecordTerrain(records TerrainRecords, began time.Time, saved Saved, err error) error {
	record, recordErr := records.Terrain()
	if recordErr == nil {
		recordErr = records.RecordTerrain(record.After(began, saved, err))
	}
	if recordErr != nil {
		err = errors.Join(err, fmt.Errorf("how this terrain backup ended couldn't be recorded: %w", recordErr))
	}
	return err
}
