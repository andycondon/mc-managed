package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"slices"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/wire"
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
				ended, err := out.host(c, key).RunJob(ctx, wire.RunBackup)
				switch {
				case errors.Is(err, job.ErrUnknown):
					return fmt.Errorf("it isn't known how the backup on %s went: %w\n`mcsctl status` shows the last backup", c.DisplayName, err)
				case err != nil:
					return fmt.Errorf("the backup on %s didn't start: %w", c.DisplayName, err)
				}
				keepReport(env, places.LastReport, ended.Status)
				said, err := backupResult(ended, c.DisplayName, out.zone)
				if err != nil {
					return err
				}
				fmt.Fprintln(env.Stdout, said)
				return nil
			}
		}),
	}
}

// backupResult says when the backup was made, or returns why there is none. name
// is what to call the host, and times are shown in zone.
func backupResult(ended job.Ended, name string, zone *time.Location) (string, error) {
	run, ok := ended.Run(wire.RunBackup)
	switch {
	case !ok && ended.Succeeded:
		return "", fmt.Errorf("Doco-CD on %s says that the backup succeeded, but mcs-guard has no record of it: the job's log says more, and `journalctl -n 50 -t mcs-guard` there shows it", name)
	case !ok:
		return "", fmt.Errorf("the backup on %s failed, and mcs-guard has no record of it, so it may not have run at all: Doco-CD's log says why, and `sudo docker compose -p doco-cd logs` there shows it", name)
	case run.Outcome == wire.OutcomeRefused: //nolint:forbidigo // until how a backup ended moves to the domain
		return "", fmt.Errorf("the backup on %s refused: %s", name, job.Why(run.Failure))
	case run.Outcome != wire.OutcomeDone: //nolint:forbidigo // until how a backup ended moves to the domain
		return "", fmt.Errorf("the backup on %s failed: %s", name, job.Why(run.Failure))
	}
	i := slices.IndexFunc(ended.Status.Snapshots, func(s wire.Snapshot) bool { return s.ID == run.Backup })
	if i < 0 {
		return "", fmt.Errorf("mcs-guard on %s says that the backup is done, but its report shows no such backup: see `mcsctl status`", name)
	}
	if !ended.Succeeded { // as when Doco-CD can't start the game again after the backup
		return "", fmt.Errorf("the world on %s is backed up, but Doco-CD there says that the job failed, so the game may not be running again: see `mcsctl status`", name)
	}
	made := ended.Status.Snapshots[i].Time
	if made.Before(ended.Started) {
		return fmt.Sprintf("The world hasn't changed since the backup made at %s, so that one still holds all of it.", when(made, zone)), nil
	}
	return fmt.Sprintf("The backup was made at %s.", when(made, zone)), nil
}
