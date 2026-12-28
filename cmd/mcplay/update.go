package main

import (
	"context"
	"flag"
	"fmt"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcplay/updatefirst"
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

// updateFirst brings mcplay to the newest release before a start, as package
// updatefirst decides. It reports whether the new version has done the start.
func updateFirst(ctx context.Context, env *cli.Env, out outside) (tookOver bool) {
	return updatefirst.Updater{
		Releases:    out.releases,
		Running:     out.self,
		JustUpdated: out.updated,
		LookLimit:   out.lookLimit,
		UpdateLimit: out.updateLimit,
		Restart:     out.restart,
		// A line that can't be written stops nothing.
		Say:  func(line string) { _, _ = fmt.Fprintln(env.Stdout, line) },
		Note: func(text string) { env.Notef("%s", text) },
		Warn: func(text string) { env.Warnf("%s", text) },
	}.Do(ctx)
}
