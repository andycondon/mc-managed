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
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/guard/world"
)

// restoreCommand copies a backup into a new folder beside the world, for someone to take
// files from by hand. It records no run and writes no join message.
func restoreCommand(out outside) *cli.Command {
	return &cli.Command{
		Name:    "restore",
		Summary: "restore a backup into a new folder beside the world",
		Args:    []string{"backup"},
		Setup: needsSettings(settings.Restore, out.getenv, func(*flag.FlagSet) settledAction {
			return func(env *cli.Env, args []string, s settings.Settings) error {
				ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
				defer stop()
				m := maker(out, s)
				folder, err := backup.Restore{
					Store:   m.Store,
					StoreID: m.StoreID,
					// The copy goes on the world's disk, not the store's.
					FreeDisk:    func() (int64, error) { return disk.Free(out.data) },
					MinFreeDisk: m.MinFreeDisk,
					Beside:      world.Beside{World: world.World{Data: out.data, Name: s.World}},
					Backup:      args[0],
				}.Run(ctx)
				var problem *backup.Problem
				switch {
				case errors.As(err, &problem):
					return fmt.Errorf("restore refused: %w", err)
				case err != nil:
					return fmt.Errorf("restore failed: %w", err)
				}
				_, err = fmt.Fprintf(env.Stdout, "The backup is in the folder %s, beside the world.\n", filepath.Base(folder))
				return err
			}
		}),
	}
}
