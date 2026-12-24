package main

import (
	"flag"
	"fmt"
	"slices"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/packfiles"
)

// isCommandName says whether mcplay has a command called name.
func isCommandName(name string, commandNames func() []string) bool {
	return slices.Contains(commandNames(), name)
}

// addCommand adds a set's file to a pack. It needs no settings and reaches
// nothing. The first pack added, while no pack is set, becomes the pack
// setting, and then the player hears of any other setting that is bad. A pack
// can't have the name of a command, which commandNames gives.
func addCommand(out outside, commandNames func() []string) *cli.Command {
	return &cli.Command{
		Name: "add", Summary: "add a set's file to a pack on this Mac",
		Args: []string{"pack", "file"},
		Setup: func(*flag.FlagSet) cli.Action {
			return func(env *cli.Env, args []string) error {
				name := args[0]
				if isCommandName(name, commandNames) {
					return fmt.Errorf("%q can't be a pack's name, because mcplay has a command of that name: add the set to a pack with another name", name)
				}
				places, err := out.places()
				if err != nil {
					return err
				}
				// Read before adding, so a file that can't be read stops the
				// command with nothing added.
				values, err := readConfig(places.Config)
				if err != nil {
					return err
				}
				set, replaced, err := packfiles.Folder(places.Packs).Add(name, args[1])
				if pack.MayNeedNewer(err) {
					return fmt.Errorf("%w\nthe file may need a newer mcplay: run `mcplay update` and add it again", err)
				}
				if err != nil {
					return err
				}
				if replaced {
					fmt.Fprintf(env.Stdout, "The set of %s for Minecraft %s was replaced.\n", name, set.Minecraft)
				} else {
					fmt.Fprintf(env.Stdout, "%s now has a set for Minecraft %s.\n", name, set.Minecraft)
				}
				changed, first, err := values.FirstPack(name)
				if err != nil {
					return err
				}
				if !first {
					return nil
				}
				if err := writeConfig(places.Config, changed); err != nil {
					return err
				}
				fmt.Fprintf(env.Stdout, "`mcplay` alone now starts %s.\n", name)
				warnBadConfig(env, places.Config, changed)
				return nil
			}
		},
	}
}
