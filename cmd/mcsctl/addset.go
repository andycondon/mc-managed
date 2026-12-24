package main

import (
	"flag"
	"fmt"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/packfiles"
)

// addSetCommand adds a set's file to a pack on this Mac. It reads no config and
// reaches nothing else, so it works on any Mac.
func addSetCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "add-set", Summary: "add a set's file to a pack on this Mac",
		Args: []string{"pack", "file"},
		Setup: func(*flag.FlagSet) cli.Action {
			return func(env *cli.Env, args []string) error {
				places, err := out.places()
				if err != nil {
					return err
				}
				name := args[0]
				set, replaced, err := packfiles.Folder(places.Packs).Add(name, args[1])
				if err != nil {
					return err
				}
				if replaced {
					fmt.Fprintf(env.Stdout, "The set of %s for Minecraft %s was replaced.\n", name, set.Minecraft)
				} else {
					fmt.Fprintf(env.Stdout, "%s now has a set for Minecraft %s.\n", name, set.Minecraft)
				}
				return nil
			}
		},
	}
}
