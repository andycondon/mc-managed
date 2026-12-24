package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"text/tabwriter"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcplay/config"
)

// configCommand shows the settings, or changes one. The pack can't be set to the
// name of a command, which commandNames gives.
func configCommand(out outside, commandNames func() []string) *cli.Command {
	return &cli.Command{
		Name: "config", Summary: "show the settings, or change one with `config set <key> <value>`",
		Args: []string{"argument"}, Optional: true, Variadic: true, FlagsFirst: true,
		Setup: func(*flag.FlagSet) cli.Action {
			return func(env *cli.Env, args []string) error {
				if len(args) != 0 && (args[0] != "set" || len(args) != 3) {
					return cli.Usagef("config takes no arguments, or `set <key> <value>` (quote a value that has spaces)")
				}
				if len(args) != 0 && args[1] == "pack" && isCommandName(args[2], commandNames) {
					return fmt.Errorf("pack is %q, which can't be a pack's name, because mcplay has a command of that name: use another name", args[2])
				}
				places, err := out.places()
				if err != nil {
					return err
				}
				values, err := readConfig(places.Config)
				if err != nil {
					return err
				}
				if len(args) == 0 {
					return showConfig(env, places.Config, values)
				}
				return setConfig(env, places.Config, values, args[1], args[2])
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
// ones could never be put right, but the player hears of it.
func setConfig(env *cli.Env, path string, values config.Values, key, value string) error {
	changed, err := values.Set(key, value)
	if err != nil {
		return err
	}
	if err := writeConfig(path, changed); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "%s is now %s\n", key, value)
	warnBadConfig(env, path, changed)
	return nil
}

// warnBadConfig warns of the bad values among those just written to the config
// at path, if there are any.
func warnBadConfig(env *cli.Env, path string, values config.Values) {
	if _, err := values.Config(); err != nil {
		env.Warnf("%v", badConfig(path, err))
	}
}

// readConfig reads the config file, without checking its values. With no such
// file, nothing is set.
func readConfig(path string) (config.Values, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return config.Values{}, nil
	}
	if err != nil {
		return config.Values{}, err
	}
	values, err := config.Decode(data)
	if err != nil {
		return config.Values{}, fmt.Errorf("the config in %s can't be read, and has to be mended by hand: %w", path, err)
	}
	return values, nil
}

// writeConfig writes the values to the config file.
func writeConfig(path string, values config.Values) error {
	data, err := values.Encode()
	if err != nil {
		return err
	}
	return atomicfile.Replace(path, data)
}

// badConfig says where the bad values are and how to put them right. It returns
// nil when err is nil.
func badConfig(path string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("the config needs putting right, with `mcplay config set <key> <value>` or in %s:\n%w", path, err)
}
