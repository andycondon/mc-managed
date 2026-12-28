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
	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/wire"
)

// protectCommand checks the world against the next release, and takes the backup that
// goes back to before it.
func protectCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "protect", Summary: "check the world against the next release, then take a protected backup",
		Setup: needsSettings(settings.Protect, out.getenv, func(*flag.FlagSet) settledAction {
			return func(env *cli.Env, _ []string, s settings.Settings) error {
				ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
				defer stop()
				began := out.now()
				got, err := backup.Protection{
					Maker:         maker(out, s),
					NextRelease:   s.NextRelease,
					Next:          wire.GameVersion{Name: s.NextVersion, DataVersion: s.NextDataVersion},
					AcceptCutStop: s.AcceptCutStop,
					Today:         began,
				}.Run(ctx)
				run := backup.Ended(began, got.Saved, err)
				run.For = s.NextRelease
				if recordErr := runs.In(out.data).Record(wire.RunProtect, run); recordErr != nil {
					err = errors.Join(err, fmt.Errorf("how this backup ended couldn't be recorded: %w", recordErr))
				}
				switch {
				case run.Outcome == wire.OutcomeRefused: //nolint:forbidigo // until telling a refused job from a failed one moves to the domain
					return fmt.Errorf("protect refused: %w", err)
				case err != nil:
					return fmt.Errorf("protect failed: %w", err)
				case got.None != "":
					fmt.Fprintf(env.Stdout, "No backup was taken: %s.\n", got.None)
				case got.Saved.New:
					fmt.Fprintf(env.Stdout, "The world is backed up, in the protected backup %s.\n", got.Saved.ID)
				default:
					fmt.Fprintf(env.Stdout, "The world hasn't changed since its last backup, so that one is the protected one now: %s.\n", got.Saved.ID)
				}
				return nil
			}
		}),
	}
}
