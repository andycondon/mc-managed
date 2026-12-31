package main

import (
	"context"
	"flag"
	"fmt"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/disk"
	"github.com/andycondon/mc-managed/internal/guard/exchange"
	"github.com/andycondon/mc-managed/internal/guard/restic"
	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/guard/status"
	"github.com/andycondon/mc-managed/internal/guard/world"
)

// statusCommand is the report for mcsctl. Its exit code only says whether there is a new
// one: what needs attention is in the report.
func statusCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "status", Summary: "report how the game, the world and the backups are",
		Setup: needsSettings(settings.Status, out.getenv, func(*flag.FlagSet) settledAction {
			return func(env *cli.Env, _ []string, s settings.Settings) error {
				w := world.World{Data: out.data, Name: s.World}
				job := status.Job{
					At:          out.now(),
					Held:        w.Held,
					Ping:        out.ping,
					World:       w,
					Store:       restic.Store{Runner: out.runner, Folder: out.hostStore},
					StoreID:     s.StoreID,
					StoreFolder: out.hostStore,
					Runs:        runs.In(out.data),
					FreeDisk:    disk.Free,
					Exchange:    exchange.In(out.exchange),
					Limits: status.Limits{
						Backup: s.WarnIfNoBackupFor, Copy: s.WarnIfNoCopyFor,
						Terrain: s.WarnIfNoTerrainBackupFor, TerrainCopy: s.WarnIfNoTerrainCopyFor,
					},
					Say: func(line string) { fmt.Fprintln(env.Stdout, line) },
				}
				if s.TerrainStoreID != "" {
					job.Terrain = &status.TerrainJob{
						Store:   restic.Store{Runner: out.runner, Folder: out.hostTerrainStore, Terrain: true},
						StoreID: s.TerrainStoreID,
					}
				}
				if err := job.Run(context.Background()); err != nil {
					return err
				}
				fmt.Fprintln(env.Stdout, "The report is in the exchange folder.")
				return nil
			}
		}),
	}
}
