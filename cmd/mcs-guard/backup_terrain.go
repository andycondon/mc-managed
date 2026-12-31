package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os/signal"
	"syscall"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/restic"
	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/settings"
)

// backupTerrainCommand backs up the world's terrain into the store it is given, which
// is the terrain's own. It records how each run ended, apart from the runs of the
// world's jobs, and fails a run that can't be recorded. It writes no join message, so
// that the backups of the world are still reported as they are.
func backupTerrainCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "backup-terrain", Summary: "back up the world's Distant Horizons terrain, keeping only the newest backup",
		Setup: needsSettings(settings.BackupTerrain, out.getenv, func(*flag.FlagSet) settledAction {
			return func(env *cli.Env, _ []string, s settings.Settings) error {
				// When the container is stopped, restic is too.
				ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
				defer stop()
				m := maker(out, s)
				m.Store = restic.Store{Runner: out.runner, Folder: out.store, Terrain: true}
				began := out.now()
				saved, err := backup.Terrain{Maker: m}.Run(ctx)
				err = backup.RecordTerrain(runs.In(out.data), began, saved, err)
				var problem *backup.Problem
				switch {
				case errors.As(err, &problem):
					return fmt.Errorf("the terrain backup refused: %w", err)
				case err != nil:
					return fmt.Errorf("the terrain backup failed: %w", err)
				case saved.New:
					_, err = fmt.Fprintf(env.Stdout, "The terrain is backed up, in backup %s. It is the only terrain backup that is kept.\n", saved.ID)
				default:
					_, err = fmt.Fprintf(env.Stdout, "The terrain hasn't changed since backup %s, so that one still holds all of it.\n", saved.ID)
				}
				return err
			}
		}),
	}
}
