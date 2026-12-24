package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
)

// installCommand writes the first config, with a flag for each setting, and sets
// up the hourly watch. Run again it fills in only what isn't set, so a value the
// owner changed stays, and sets the watch up anew.
func installCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "install", Summary: "write the first config, and set up the hourly watch",
		Setup: func(fs *flag.FlagSet) cli.Action {
			for _, s := range config.Settings() {
				usage := s.About
				if s.Default != "" {
					usage += fmt.Sprintf(" (%s when not given)", s.Default)
				}
				fs.String(s.Key, "", usage)
			}
			return func(env *cli.Env, _ []string) error {
				places, values, err := readConfig(out.places)
				first := errors.Is(err, errNoConfig)
				if err != nil && !first {
					return err
				}
				given := map[string]string{}
				fs.Visit(func(f *flag.Flag) { given[f.Name] = f.Value.String() })
				changed, kept, err := values.Fill(given)
				if err != nil {
					return fmt.Errorf("nothing was written:\n%w", err)
				}
				if len(kept) > 0 {
					env.Notef("already set, and left as they are: %s; change one with `mcsctl config set <key> <value>`", strings.Join(kept, ", "))
				}
				switch _, err := changed.Config(); {
				case err != nil && first:
					return fmt.Errorf("nothing was written; give each setting as a flag, such as --ssh-name <name>:\n%w", err)
				case err != nil:
					return badConfig(places.Config, err)
				}
				if err := writeConfig(places.Config, changed); err != nil {
					return err
				}
				fmt.Fprintf(env.Stdout, "The config is in %s\n", places.Config)
				if err := out.setUpWatch(context.Background(), places.Log); err != nil {
					return fmt.Errorf("the config is written, but the hourly watch isn't set up; run mcsctl install again once this is put right: %w", err)
				}
				fmt.Fprintf(env.Stdout, "mcsctl watch runs now, and about once an hour from now on. Its log is in %s\n", places.Log)
				return nil
			}
		},
	}
}
