package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/disk"
	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/exchange"
	"github.com/andycondon/mc-managed/internal/guard/join"
	"github.com/andycondon/mc-managed/internal/guard/restic"
	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/guard/status"
	"github.com/andycondon/mc-managed/internal/guard/world"
	"github.com/andycondon/mc-managed/internal/wire"
)

// backupCommand is the nightly backup.
func backupCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "backup", Summary: "back up the world, trim and check the store, and write the join message",
		Setup: needsSettings(settings.Backup, out.getenv, func(*flag.FlagSet) settledAction {
			return func(env *cli.Env, _ []string, s settings.Settings) error {
				// When the container is stopped, restic is too, and the run is recorded.
				ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
				defer stop()
				began := out.now()
				saved, err := backup.Routine{Maker: maker(out, s), Retention: s.Retention, Today: began}.Run(ctx)
				run := backup.Ended(began, saved, err)
				last, lastErr := runs.In(out.data).Last()
				if lastErr != nil {
					last = map[wire.RunKind]wire.Run{} // Record reports that error
				}
				if recordErr := runs.In(out.data).Record(wire.RunBackup, run); recordErr != nil {
					err = errors.Join(err, fmt.Errorf("how this backup ended couldn't be recorded: %w", recordErr))
				}
				if tellErr := tell(ctx, out, s, last, run); tellErr != nil {
					err = errors.Join(err, fmt.Errorf("the join message couldn't be written, so players see older dates until the next good backup: %w", tellErr))
				}
				switch {
				case run.Outcome == wire.OutcomeRefused: //nolint:forbidigo // until telling a refused job from a failed one moves to the domain
					return fmt.Errorf("the backup refused: %w", err)
				case err != nil:
					return fmt.Errorf("the backup failed: %w", err)
				case saved.New:
					fmt.Fprintf(env.Stdout, "The world is backed up, in backup %s.\n", saved.ID)
				default:
					fmt.Fprintf(env.Stdout, "The world hasn't changed since backup %s, so that one still holds all of it.\n", saved.ID)
				}
				fmt.Fprintln(env.Stdout, "The store is trimmed, and a check found no damage in it.")
				return nil
			}
		}),
	}
}

// tell writes the join message after a backup that ended as run. last holds the last
// runs from before it.
func tell(ctx context.Context, out outside, s settings.Settings, last map[wire.RunKind]wire.Run, run wire.Run) error {
	copied, copyErr := exchange.In(out.exchange).Copied()
	facts := status.Facts{At: out.now(), LastRun: maps.Clone(last), OffsiteCopy: copied}
	facts.LastRun[wire.RunBackup] = run
	switch {
	case run.Outcome == wire.OutcomeDone: //nolint:forbidigo // until what the join message is made from, and what becomes of it, moves to the domain
		// A good backup may add none to an unchanged world, and has just proved the store.
		facts.Snapshots = []wire.Snapshot{{ID: run.Backup, Time: run.At}}
	case run.Failure == wire.FailureNoStore || run.Failure == wire.FailureWrongStore: //nolint:forbidigo // until what the join message is made from, and what becomes of it, moves to the domain
		facts.StoreErr = status.ErrStoreNotAsked // why the run failed says it already
	default:
		facts.Snapshots, facts.StoreErr = snapshots(ctx, out, out.store, s.StoreID)
		if facts.StoreErr != nil && ctx.Err() != nil {
			facts.StoreErr = status.ErrStoreNotAsked // the job is being stopped, which is no fault of the store
		}
	}
	warnings := status.Report(facts, status.Limits{Backup: s.WarnIfNoBackupFor, Copy: s.WarnIfNoCopyFor}).Warnings

	pack := join.In(world.World{Data: out.data, Name: s.World}.Folder())
	err := pack.WriteBackup(join.LastGood(run, last[wire.RunBackup]), warnings)
	if copyErr != nil {
		return errors.Join(err, copyErr) // the copy's date stays as it was
	}
	return errors.Join(err, pack.WriteCopy(copied, warnings))
}

// maker makes the backups of the world in the host's store.
func maker(out outside, s settings.Settings) backup.Maker {
	w := world.World{Data: out.data, Name: s.World}
	var skip []string
	for _, path := range s.SkipPaths {
		skip = append(skip, filepath.Join(out.data, path))
	}
	// The date in the join message changes each night, and would make a world nobody
	// played look changed.
	skip = append(skip, join.In(w.Folder()).Folder())
	return backup.Maker{
		World:       w,
		Store:       restic.Store{Runner: out.runner, Folder: out.store},
		FreeDisk:    func() (int64, error) { return disk.Free(out.store) },
		StoreID:     s.StoreID,
		Folder:      w.Folder(),
		Skip:        skip,
		Release:     s.Release,
		MinFreeDisk: s.MinFreeDisk,
	}
}
