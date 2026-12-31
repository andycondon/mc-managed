package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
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
				attempt := backup.Attempt{Kind: wire.RunBackup, Began: out.now()}
				saved, err := backup.Routine{Maker: maker(out, s), Retention: s.Retention, Today: attempt.Began}.Run(ctx)
				last, _ := runs.In(out.data).Last() // Record reports that error
				run, err := attempt.Record(runs.In(out.data), saved, err)
				message := join.Message{
					Pack:   join.In(world.World{Data: out.data, Name: s.World}.Folder()),
					Copies: exchange.In(out.exchange),
					At:     out.now(),
					Limits: status.Limits{
						Backup: s.WarnIfNoBackupFor, Copy: s.WarnIfNoCopyFor,
						Terrain: s.WarnIfNoTerrainBackupFor, TerrainCopy: s.WarnIfNoTerrainCopyFor,
					},
				}
				if s.TerrainStoreID != "" {
					message.Terrain = status.TerrainOnRecord(runs.In(out.data), exchange.In(out.exchange),
						func(line string) { env.Warnf("%s", line) })
				}
				store := restic.Store{Runner: out.runner, Folder: out.store}
				err = errors.Join(err, message.AfterBackup(ctx, run, last, store, s.StoreID))
				switch {
				case err != nil:
					return attempt.Failed(run, err)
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
