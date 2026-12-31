package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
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

// watchCommand updates mcsctl, then does an offsite run of the world's backups and one
// of the terrain's, where offsite.Run and offsite.TerrainRun say what waits and what
// fails. Neither run holds up the other: each failure is reported, and any makes the
// command fail. A failed try at the terrain's copy is also kept, for status. Each run
// cuts the log down, writes the time and updates, also when it then refuses, as when the
// config can't be read. So a fault in a version can't keep its own fix away.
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
			var failed error
			report := func(err error) {
				if err != nil {
					env.Notef("%v", err)
					failed = cli.ErrFailed
				}
			}
			report(copyWorld(ctx, env, out, c, now, key))
			report(copyTerrain(ctx, env, out, c, places, now, key))
			return failed
		}
	})
	return &cli.Command{
		Name: "watch", Summary: "update mcsctl, and make the offsite copies that are due; run about hourly",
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

// copyWorld does the offsite run of the world's backups, where now is the server's
// report.
func copyWorld(ctx context.Context, env *cli.Env, out outside, c config.Config, now report.Report, key string) error {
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

// copyTerrain does the offsite run of the terrain's backups, when the infra repo has a
// job that makes them. Without one there is nothing to copy, and nothing to set. A
// failure is kept in places.TerrainCopy until a run is well, or the job is gone. A run
// that waits leaves an earlier one as it is, also when it couldn't leave the date of a
// copy on the server, which is no failure of the copy. now is the server's report.
func copyTerrain(ctx context.Context, env *cli.Env, out outside, c config.Config, places files.Places, now report.Report, key string) error {
	from, found, err := out.infra(c).TerrainStore(ctx)
	if err == nil && !found {
		forgetTerrainFailure(env, places.TerrainCopy)
		return nil
	}
	if err == nil {
		err = c.CheckTerrainOffsite()
	}
	well := false
	if err != nil {
		err = fmt.Errorf("the offsite copy of the terrain failed: %w", err)
	} else {
		var server *wire.Terrain
		if now.Guard != nil {
			server = now.Guard.Terrain
		}
		// A record that can't be read counts as a failed try.
		last, readErr := readTerrainFailure(places.TerrainCopy)
		well, err = offsite.TerrainRun{
			Stores:         out.terrainStores(c, from.Folder),
			From:           from,
			OffsiteID:      c.TerrainOffsiteStoreID,
			WorldOffsiteID: c.OffsiteStoreID,
			HostName:       c.DisplayName,
			When:           func(t time.Time) string { return when(t, out.zone) },
			Say:            func(line string) { fmt.Fprintln(env.Stdout, line) },
			Host:           out.host(c, key),
			Server:         server,
			LastFailed:     last != nil || readErr != nil,
			Now:            func() time.Time { return out.now().In(out.zone) },
		}.Do(ctx)
	}
	switch {
	case well:
		forgetTerrainFailure(env, places.TerrainCopy)
	case errors.As(err, new(*offsite.DateNotLeft)):
	case err != nil:
		failed := report.FailedCopy{At: out.now().In(out.zone), Why: strings.Join(strings.Fields(err.Error()), " ")}
		if writeErr := writeTerrainFailure(places.TerrainCopy, failed); writeErr != nil {
			env.Warnf("the failed offsite copy of the terrain wasn't kept for mcsctl status: %v", writeErr)
		}
	}
	return err
}

// forgetTerrainFailure removes the failed try at the terrain's copy, and only warns when
// it can't.
func forgetTerrainFailure(env *cli.Env, path string) {
	if err := removeTerrainFailure(path); err != nil {
		env.Warnf("the failed offsite copy of the terrain is over, but its record couldn't be removed: %v", err)
	}
}
