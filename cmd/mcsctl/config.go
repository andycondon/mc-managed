package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"text/tabwriter"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
)

// errNoConfig is what a command says before the first `mcsctl install`.
var errNoConfig = errors.New("there is no config yet; write it with `mcsctl install`")

// configCommand shows the settings, or changes one. It never reaches the host.
func configCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "config", Summary: "show the settings, or change one with `config set <key> <value>`",
		Args: []string{"argument"}, Optional: true, Variadic: true, FlagsFirst: true,
		Setup: func(*flag.FlagSet) cli.Action {
			return func(env *cli.Env, args []string) error {
				if len(args) != 0 && (args[0] != "set" || len(args) != 3) {
					return cli.Usagef("config takes no arguments, or `set <key> <value>` (quote a value that has spaces)")
				}
				places, values, err := readConfig(out.places)
				if err != nil {
					return err
				}
				if len(args) == 0 {
					return showConfig(env, places.Config, values)
				}
				return setConfig(env, places.Config, values, args[1], args[2], out.takeDownWatch)
			}
		},
	}
}

// showConfig prints every setting, then fails if any is bad.
func showConfig(env *cli.Env, path string, values config.Values) error {
	tw := tabwriter.NewWriter(env.Stdout, 0, 0, 3, ' ', 0)
	for _, s := range config.Settings() {
		value := values.Show(s)
		if value == "" {
			value = "(not set)"
		}
		fmt.Fprintf(tw, "%s\t%s\n", s.Key, value)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err := values.Config()
	return badConfig(path, err)
}

// setConfig changes one setting. Another that is bad doesn't stop it, or two bad
// ones could never be put right, but the owner hears of it. Setting the Mac up
// only to play takes the hourly job away.
func setConfig(env *cli.Env, path string, values config.Values, key, value string, takeDownWatch func(context.Context) error) error {
	changed, err := values.Set(key, value)
	if err != nil {
		return err
	}
	if err := writeConfig(path, changed); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "%s is now %s\n", key, value)
	if _, err := changed.Config(); err != nil {
		env.Warnf("%v", badConfig(path, err))
	}
	if key != config.PlayOnlyKey {
		return nil
	}
	if !changed.PlayOnly() {
		env.Notef("this doesn't set the hourly job up; `mcsctl install` does")
		return nil
	}
	if err := takeDownWatch(context.Background()); err != nil {
		return fmt.Errorf("the config is written, but this Mac may still have the hourly job; run `mcsctl config set play-only true` again once this is put right: %w", err)
	}
	return nil
}

// configuredAction runs a command that uses the config, which has been checked.
type configuredAction func(env *cli.Env, args []string, c config.Config, places files.Places) error

// errPlayOnly is what a command of the owner's says on a Mac set up only to play.
var errPlayOnly = errors.New("this Mac is set up only to play, so it doesn't run the owner's commands")

// needsConfig is the Setup of a command that uses the config: it refuses a
// missing or bad one before the command does anything.
func needsConfig(find func() (files.Places, error), setup func(*flag.FlagSet) configuredAction) func(*flag.FlagSet) cli.Action {
	return withConfig(find, func(config.Values) error { return nil }, setup)
}

// needsOwner is the Setup of a command that is the owner's: as needsConfig, but
// it first refuses a Mac set up only to play, whatever else is wrong with the
// config.
func needsOwner(find func() (files.Places, error), setup func(*flag.FlagSet) configuredAction) func(*flag.FlagSet) cli.Action {
	return withConfig(find, func(v config.Values) error {
		if v.PlayOnly() {
			return errPlayOnly
		}
		return nil
	}, setup)
}

// withConfig reads the config once, and runs the command unless refuse or the
// check of the values says otherwise.
func withConfig(find func() (files.Places, error), refuse func(config.Values) error, setup func(*flag.FlagSet) configuredAction) func(*flag.FlagSet) cli.Action {
	return func(fs *flag.FlagSet) cli.Action {
		action := setup(fs)
		return func(env *cli.Env, args []string) error {
			places, values, err := readConfig(find)
			if err != nil {
				return err
			}
			if err := refuse(values); err != nil {
				return err
			}
			c, err := values.Config()
			if err != nil {
				return badConfig(places.Config, err)
			}
			return action(env, args, c, places)
		}
	}
}

// readConfig reads the config file, without checking its values. It returns
// errNoConfig, with the places, when there is no such file.
func readConfig(find func() (files.Places, error)) (places files.Places, values config.Values, err error) {
	places, err = find()
	if err != nil {
		return files.Places{}, config.Values{}, err
	}
	data, err := os.ReadFile(places.Config)
	if errors.Is(err, fs.ErrNotExist) {
		return places, config.Values{}, errNoConfig
	}
	if err != nil {
		return files.Places{}, config.Values{}, err
	}
	values, err = config.Decode(data)
	if err != nil {
		return files.Places{}, config.Values{}, fmt.Errorf("the config in %s can't be read, and has to be mended by hand: %w", places.Config, err)
	}
	return places, values, nil
}

func writeConfig(path string, values config.Values) error {
	data, err := values.Encode()
	if err != nil {
		return err
	}
	return files.Replace(path, data)
}

// badConfig says where the bad values are and how to put them right. It returns
// nil when err is nil.
func badConfig(path string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("the config needs putting right, with `mcsctl config set <key> <value>` or in %s:\n%w", path, err)
}
