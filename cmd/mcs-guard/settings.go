package main

import (
	"flag"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/guard/settings"
)

// settledAction runs a job with its settings, which have been checked.
type settledAction func(env *cli.Env, args []string, s settings.Settings) error

// needsSettings is the Setup of a job: it reads the job's settings from the
// environment, and refuses bad ones before the job does anything.
func needsSettings(job settings.Job, getenv func(string) string, setup func(*flag.FlagSet) settledAction) func(*flag.FlagSet) cli.Action {
	return func(fs *flag.FlagSet) cli.Action {
		action := setup(fs)
		return func(env *cli.Env, args []string) error {
			s, err := settings.Read(job, getenv)
			if err != nil {
				return cli.Envf("the %s job's settings in the host's compose file need putting right in the infra repo, and the job run again once that is deployed:\n%v", job, err)
			}
			return action(env, args, s)
		}
	}
}
