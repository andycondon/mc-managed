package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/disk"
	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/guard/world"
	"github.com/andycondon/mc-managed/internal/wire"
)

// undoCommand puts the protected backup of an earlier release in the world's place.
func undoCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "undo", Summary: "put a release's protected backup in the world's place, keeping the current world beside it",
		Setup: needsSettings(settings.Undo, out.getenv, func(*flag.FlagSet) settledAction {
			return func(env *cli.Env, _ []string, s settings.Settings) error {
				ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
				defer stop()
				attempt := backup.Attempt{Kind: wire.RunUndo, For: s.UndoID, Began: out.now()}
				m := maker(out, s)
				swap := world.Swap{World: world.World{Data: out.data, Name: s.World}, Undo: s.UndoID}
				last, _ := runs.In(out.data).Last() // Record reports a record that can't be read
				got, err := backup.Undo{
					World:   m.World,
					Store:   m.Store,
					StoreID: m.StoreID,
					// The copy goes on the world's disk, not the store's.
					FreeDisk:    func() (int64, error) { return disk.Free(out.data) },
					MinFreeDisk: m.MinFreeDisk,
					Swap:        swap,
					ID:          s.UndoID,
					To:          s.UndoTo,
					Last:        last[wire.RunUndo],
				}.Run(ctx)
				run, err := attempt.Record(runs.In(out.data), backup.Saved{ID: got.Backup}, err)
				switch {
				case err != nil:
					return attempt.Failed(run, err)
				case got.Already:
					fmt.Fprintln(env.Stdout, "This undo was done already, so nothing was changed.")
					return nil
				case got.Backup == "": // a swap that was cut off, now finished
					fmt.Fprintf(env.Stdout, "The world from the release %s is in place.\n", s.UndoTo)
				default:
					fmt.Fprintf(env.Stdout, "The world is now the one in backup %s, from the release %s.\n", got.Backup, s.UndoTo)
				}
				// With no world in place before, nothing was set aside.
				if _, err := os.Lstat(swap.Aside()); err == nil {
					fmt.Fprintf(env.Stdout, "The world it replaced is in the folder %s, beside it.\n", filepath.Base(swap.Aside()))
				}
				return nil
			}
		}),
	}
}
