package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
)

// logLimit is how big the log of the hourly runs may get, in bytes.
const logLimit = 1_000_000

// watchCommand updates mcsctl, then does an offsite run, where offsite.Run says what
// waits and what fails. Each run cuts the log down, writes the time and updates, also
// when it then refuses, as when the config can't be read. So a fault in a version can't
// keep its own fix away.
func watchCommand(out outside) *cli.Command {
	configured := needsOwner(out.places, func(*flag.FlagSet) configuredAction {
		return func(env *cli.Env, _ []string, c config.Config, places files.Places) error {
			ctx := context.Background()
			now, err := reachedReport(ctx, env, out, c, places)
			if err != nil {
				return err
			}
			key, err := readAPIKey(places.APIKey)
			if err != nil {
				return err
			}
			from, err := out.infra(c).HostStore(ctx)
			if err != nil {
				return fmt.Errorf("the offsite copy failed: %w", err)
			}
			return offsite.Run{
				Copier:   offsite.Copier{Stores: out.stores(c, from.Folder), From: from, OffsiteID: c.OffsiteStoreID, LastTrim: now.LastTrim()},
				Interval: c.CopyInterval,
				Host:     out.host(c, key),
				HostName: c.DisplayName,
				Now:      func() time.Time { return out.now().In(out.zone) },
				When:     func(t time.Time) string { return when(t, out.zone) },
				Say:      func(line string) { fmt.Fprintln(env.Stdout, line) },
				Warn:     func(text string) { env.Warnf("%s", text) },
			}.Do(ctx)
		}
	})
	return &cli.Command{
		Name: "watch", Summary: "update mcsctl, and make the offsite copy if it's due; run about hourly",
		Setup: func(fs *flag.FlagSet) cli.Action {
			action := configured(fs)
			return func(env *cli.Env, args []string) error {
				// When there are no places, there is no log to cut, and action says why.
				if places, err := out.places(); err == nil {
					// Half, so that this run's lines fit too.
					if err := files.KeepNewest(places.Log, logLimit/2); err != nil {
						env.Warnf("the log couldn't be cut down: %v", err)
					}
				}
				fmt.Fprintf(env.Stdout, "mcsctl watch, %s\n", when(out.now(), out.zone))
				updateFirst(context.Background(), env, out)
				return action(env, args)
			}
		},
	}
}
