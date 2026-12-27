package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/wire"
)

// logLimit is how big the log of the hourly runs may get, in bytes.
const logLimit = 1_000_000

// lastTrim is when the host's backup job, which trims its store, last ended well by
// the report, or zero when that isn't known.
func lastTrim(now report.Report) time.Time {
	if now.Guard == nil {
		return time.Time{}
	}
	if last := now.Guard.LastRun[wire.RunBackup]; last.Outcome == wire.OutcomeDone {
		return last.At
	}
	return time.Time{}
}

// watchCommand updates mcsctl, then makes an offsite copy when one is due, and tells the
// host. A copy that has to wait for the next run is no failure. Each run cuts the log
// down, writes the time and updates, also when it then refuses, as when the config can't
// be read. So a fault in a version can't keep its own fix away.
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
			copier := offsite.Copier{Stores: out.stores(c, from.Folder), From: from, OffsiteID: c.OffsiteStoreID, LastTrim: lastTrim(now)}
			due, newest, err := copier.Due(ctx, out.now(), c.CopyInterval)
			if err != nil {
				return fmt.Errorf("the offsite copy failed: %w", err)
			}
			if !due {
				fmt.Fprintf(env.Stdout, "No offsite copy is due. The newest backup in the offsite store was made at %s.\n", when(newest, out.zone))
				return nil
			}
			fmt.Fprintf(env.Stdout, "Copying the backups on %s to the offsite store. This can take a while.\n", c.DisplayName)
			made, err := copier.Copy(ctx)
			var waiting *offsite.Waiting
			switch {
			case errors.As(err, &waiting):
				fmt.Fprintf(env.Stdout, "Nothing was copied, since %v. mcsctl will try again at its next run.\n", waiting)
				return nil
			case err != nil:
				return fmt.Errorf("the offsite copy failed: %w", err)
			}
			fmt.Fprintf(env.Stdout, "The offsite copy is made, with %d more in the offsite store. The newest backup there was made at %s.\n", made.Added, when(made.Newest, out.zone))
			// Before the host is told, so that it shows even when that fails.
			if made.Lost != 0 {
				env.Warnf("nothing was taken away from the offsite store since the host's store has lost %d of the backups that should still be in it", made.Lost)
			}

			// In the owner's time zone, since the join message shows the date as it is written.
			err = out.host(c, key).RecordCopy(ctx, wire.Copied{At: out.now().In(out.zone), BackupAt: made.Newest})
			var notTold *offsite.NotTold
			switch {
			case errors.As(err, &notTold):
				env.Warnf("players on %s see the new copy's date only after its next backup: %v", c.DisplayName, notTold)
			case err != nil:
				return fmt.Errorf("the offsite copy is made, but its date couldn't be left on %s: %w", c.DisplayName, err)
			}
			return nil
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
