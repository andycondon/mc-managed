package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/disk"
	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/exchange"
	"github.com/andycondon/mc-managed/internal/guard/restic"
	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/guard/status"
	"github.com/andycondon/mc-managed/internal/guard/world"
	"github.com/andycondon/mc-managed/internal/wire"
)

// storeLimit is how long the status job may take to read the store. mcsctl waits 30
// seconds for the whole job, the ping included. The backup job keeps to it too, when it
// reads the store after a backup that didn't end well.
const storeLimit = 20 * time.Second

// statusCommand is the report for mcsctl. Its exit code only says whether there is a new
// one: what needs attention is in the report.
func statusCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "status", Summary: "report how the game, the world and the backups are",
		Setup: needsSettings(settings.Status, out.getenv, func(*flag.FlagSet) settledAction {
			return func(env *cli.Env, _ []string, s settings.Settings) error {
				// A line for the job's log on each thing that the report can only call
				// unknown, or name in a word.
				note := func(format string, args ...any) { fmt.Fprintf(env.Stdout, format+"\n", args...) }
				facts, err := look(context.Background(), out, s, note)
				if err != nil {
					return err
				}
				report := status.Report(facts, status.Limits{Backup: s.WarnIfNoBackupFor, Copy: s.WarnIfNoCopyFor})
				if err := exchange.In(out.exchange).Report(report); err != nil {
					return err
				}
				fmt.Fprintln(env.Stdout, "The report is in the exchange folder.")
				return nil
			}
		}),
	}
}

// look reads what a report is made from, and changes nothing. note takes why the game
// is silent, why the world has no version, and what is wrong with the store. Anything
// else that can't be read is an error, since a report without it would say what isn't so.
func look(ctx context.Context, out outside, s settings.Settings, note func(format string, args ...any)) (status.Facts, error) {
	facts := status.Facts{At: out.now()}
	w := world.World{Data: out.data, Name: s.World}
	held, err := w.Held()
	if err != nil {
		return status.Facts{}, err
	}
	facts.Game = status.Game(held, func() error {
		err := out.ping(ctx)
		if err != nil {
			note("The game holds its world's lock, but %v.", err)
		}
		return err
	})
	if facts.World.LastStop, err = w.LastStop(); err != nil {
		return status.Facts{}, err
	}
	if version, err := w.Version(); err != nil {
		note("The world's version isn't known: %v.", err)
	} else {
		facts.World.Version = &version
	}
	if facts.Snapshots, facts.StoreErr = snapshots(ctx, out, out.hostStore, s.StoreID); facts.StoreErr != nil {
		note("The backups aren't known: %v.", facts.StoreErr)
	}
	if facts.LastRun, err = runs.In(out.data).Last(); err != nil {
		return status.Facts{}, err
	}
	if facts.FreeDisk, err = disk.Free(out.hostStore); errors.Is(err, fs.ErrNotExist) {
		facts.FreeDisk, err = disk.Free(filepath.Dir(out.hostStore)) // where the store should be
	}
	if err != nil {
		return status.Facts{}, err
	}
	facts.OffsiteCopy, err = exchange.In(out.exchange).Copied()
	return facts, err
}

// snapshots returns the backups in the host's store, when it is the one with the ID want.
// folder is where the job sees the store: the status job, and the backup job after a
// backup that didn't end well, see it in different places.
func snapshots(ctx context.Context, out outside, folder, want string) ([]wire.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	store := restic.Store{Runner: out.runner, Folder: folder}
	if err := backup.CheckStore(ctx, store, want); err != nil {
		return nil, err
	}
	return store.Snapshots(ctx)
}
