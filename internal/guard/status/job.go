package status

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/wire"
)

// storeLimit is how long the status job may take to read the store. mcsctl waits 30
// seconds for the whole job, the ping included. The backup job keeps to it too, when it
// reads the store after a backup that didn't end well.
const storeLimit = 20 * time.Second

// World is the world, as far as the status job asks about it. It can't take the world's
// lock, which this job must never do.
type World interface {
	LastStop() (wire.StopKind, error)
	Version() (wire.GameVersion, error)
}

// Runs is the record of the last runs.
type Runs interface {
	Last() (map[wire.RunKind]wire.Run, error)
	Terrain() (backup.TerrainRecord, error)
}

// Exchange is the exchange folder: where the records of the newest offsite copies are
// left and the report goes.
type Exchange interface {
	Copied() (*wire.Copied, error)
	TerrainCopied() (*wire.Copied, error)
	Report(s wire.Status) error
}

// Job is the status job: it reads the facts, and leaves the report on them in the
// exchange folder.
type Job struct {
	At time.Time
	// Held says whether something holds the world's lock, without taking it.
	Held func() (bool, error)
	// Ping asks the game for an answer, and returns why there was none.
	Ping        func(ctx context.Context) error
	World       World
	Store       backup.Store
	StoreID     string      // the ID that the store should have
	StoreFolder string      // the store's folder, as this job sees it
	Terrain     *TerrainJob // nil when the server makes no terrain backups
	Runs        Runs
	FreeDisk    func(folder string) (int64, error)
	Exchange    Exchange
	Limits      Limits
	// Say takes a line for the job's log on each thing that the report can only call
	// unknown, or name in a word.
	Say func(line string)
}

// Run makes the report. A silent game, a world whose version can't be read and a store
// that can't be used are all in the report. When anything else can't be read, no report
// is written.
func (j Job) Run(ctx context.Context) error {
	facts, err := j.look(ctx)
	if err != nil {
		return err
	}
	return j.Exchange.Report(Report(facts, j.Limits))
}

// look reads what the report is made from.
func (j Job) look(ctx context.Context) (Facts, error) {
	facts := Facts{At: j.At}
	held, err := j.Held()
	if err != nil {
		return facts, err
	}
	facts.Game = Game(held, func() error {
		err := j.Ping(ctx)
		if err != nil {
			j.say("The game holds its world's lock, but %v.", err)
		}
		return err
	})
	if facts.World.LastStop, err = j.World.LastStop(); err != nil {
		return facts, err
	}
	if version, err := j.World.Version(); err != nil {
		j.say("The world's version isn't known: %v.", err)
	} else {
		facts.World.Version = &version
	}
	// Both stores are read within the one limit, the world's first.
	reading, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	if facts.Snapshots, facts.StoreErr = Backups(reading, j.Store, j.StoreID, backup.WorldStoreSetting); facts.StoreErr != nil {
		j.say("The backups aren't known: %v.", facts.StoreErr)
	}
	if facts.LastRun, err = j.Runs.Last(); err != nil {
		return facts, err
	}
	if j.Terrain != nil {
		facts.Terrain = j.terrain(reading)
	}
	if facts.FreeDisk, err = j.FreeDisk(j.StoreFolder); errors.Is(err, fs.ErrNotExist) {
		facts.FreeDisk, err = j.FreeDisk(filepath.Dir(j.StoreFolder)) // where the store should be
	}
	if err != nil {
		return facts, err
	}
	facts.OffsiteCopy, err = j.Exchange.Copied()
	return facts, err
}

// terrain reads what the report says of the terrain's backups. A store that there was
// no time left to read counts as not asked.
func (j Job) terrain(ctx context.Context) *Terrain {
	terrain := TerrainOnRecord(j.Runs, j.Exchange, j.Say)
	terrain.Snapshots, terrain.StoreErr = Backups(ctx, j.Terrain.Store, j.Terrain.StoreID, backup.TerrainStoreSetting)
	switch {
	case terrain.StoreErr == nil:
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		terrain.StoreErr = ErrStoreNotAsked
		j.say("The terrain's backups aren't known: there was no time left to read its store.")
	default:
		j.say("The terrain's backups aren't known: %v.", terrain.StoreErr)
	}
	return terrain
}

func (j Job) say(format string, args ...any) { j.Say(fmt.Sprintf(format, args...)) }

// Backups returns the backups in store, when it is the one with the ID want. setting
// is what backup.CheckStore calls the setting that holds it.
func Backups(ctx context.Context, store backup.Store, want, setting string) ([]wire.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	if err := backup.CheckStore(ctx, store, want, setting); err != nil {
		return nil, err
	}
	return store.Snapshots(ctx)
}
