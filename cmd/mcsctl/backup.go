package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
)

// backupCommand has the host's backup job run, the one that also runs each night,
// and waits to say how it went.
func backupCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "backup", Summary: "back up the world now",
		Setup: needsOwner(out.places, func(*flag.FlagSet) configuredAction {
			return func(env *cli.Env, _ []string, c config.Config, places files.Places) error {
				ctx := context.Background()
				if _, _, err := beforeActing(ctx, env, out, c, places, hold.Command{}); err != nil {
					return err
				}
				key, err := readAPIKey(places.APIKey)
				if err != nil {
					return err
				}
				fmt.Fprintf(env.Stdout, "Backing up the world on %s. The game stops for it, so this can take a while.\n", c.DisplayName)
				host := report.KeepingHost{Host: out.host(c, key), Keep: keeper(env, places.LastReport)}
				said, err := job.BackUp(ctx, host, c.DisplayName, func(t time.Time) string { return when(t, out.zone) })
				if err != nil {
					return err
				}
				fmt.Fprintln(env.Stdout, said)
				return nil
			}
		}),
	}
}
