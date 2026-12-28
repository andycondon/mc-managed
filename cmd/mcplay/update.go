package main

import (
	"context"
	"flag"
	"fmt"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/selfupdate"
)

// updateCommand brings this copy of mcplay to the newest release. It reads no
// settings.
func updateCommand(out outside) *cli.Command {
	return &cli.Command{
		Name:    "update",
		Summary: "bring mcplay to the newest version",
		Setup: func(*flag.FlagSet) cli.Action {
			return func(env *cli.Env, _ []string) error {
				running, err := out.self()
				if err != nil {
					return selfupdate.NotUpdated("mcplay", err)
				}
				newest, err := out.releases.Update(context.Background(), running)
				if err != nil {
					return selfupdate.NotUpdated("mcplay", err)
				}
				_, err = fmt.Fprintln(env.Stdout, selfupdate.Went(running, newest))
				return err
			}
		},
	}
}

// updateFirst brings mcplay to the newest release before a start, and goes on in
// the new version. It reports whether the new version has done the start. No
// failure here stops the start, which then goes on in the version that is
// running. A copy built by hand, or one that an update just started, is left
// alone, without a word.
func updateFirst(ctx context.Context, env *cli.Env, out outside) (tookOver bool) {
	if out.updated {
		return false
	}
	running, err := out.self()
	if err != nil {
		warnNotUpdated(env, err)
		return false
	}
	if !running.Released {
		return false
	}
	looking, stopLooking := context.WithTimeout(ctx, out.lookLimit)
	defer stopLooking()
	newest, err := out.releases.Newest(looking)
	if err != nil {
		// The runbook's test finds the messages of a call named note.
		note := env.Notef
		note("couldn't look for a new version of mcplay, so this start goes on with %s; `mcplay update` says why", running.Version)
		return false
	}
	if newest.Version == running.Version {
		return false
	}
	env.Notef("downloading mcplay %s", newest.Version)
	updating, stopUpdating := context.WithTimeout(ctx, out.updateLimit)
	defer stopUpdating()
	if err := out.releases.Install(updating, running, newest); err != nil {
		warnNotUpdated(env, err)
		return false
	}
	// The new version is in place, so a line that can't be written stops nothing.
	_, _ = fmt.Fprintf(env.Stdout, "mcplay updated itself from %s to %s.\n", running.Version, newest.Version)
	if err := out.restart(running.Path); err != nil {
		env.Warnf("the new mcplay couldn't be started, so this start goes on with %s: %v", running.Version, err)
		return false
	}
	return true
}

// warnNotUpdated warns that a start left mcplay as it was.
func warnNotUpdated(env *cli.Env, err error) {
	failed := selfupdate.NotUpdated("mcplay", err)
	env.Warnf("%v", failed)
}
