package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcplay/config"
	"github.com/andycondon/mc-managed/internal/mcplay/instance"
	"github.com/andycondon/mc-managed/internal/mcplay/launch"
	"github.com/andycondon/mc-managed/internal/packfiles"
)

// playCommand is what mcplay does when no command is named. It first updates
// mcplay, and leaves the start to the new version when there is one. Then it
// brings a pack's instance in Prism Launcher in line with what the server's game
// says it runs and with the pack's set on this Mac, then starts its game and has
// it join the server. A Mac with no game address is asked for one first. A game
// that doesn't answer is started as the last start left it. With --try the set is
// the one in a file, the instance is the pack's try instance, and the game joins
// only when the server is on the set's Minecraft version.
func playCommand(out outside) *cli.Command {
	return &cli.Command{
		Summary: "start a pack's game, in line with the server, and join it",
		Args:    []string{"pack"}, Optional: true,
		Setup: func(fs *flag.FlagSet) cli.Action {
			var file string
			// An empty value is refused: it must not start the everyday game instead.
			fs.Func("try", "start the set in a `file`, in a copy of the pack's instance", func(v string) error {
				if v == "" {
					return errors.New("it names no file")
				}
				file = v
				return nil
			})
			return func(env *cli.Env, args []string) error {
				ctx := context.Background()
				// Before the settings and any question, so that a fault there can't
				// keep its own fix away, and no typed answer is lost.
				if updateFirst(ctx, env, out) {
					return nil
				}
				places, err := out.places()
				if err != nil {
					return err
				}
				values, err := readConfig(places.Config)
				if err != nil {
					return err
				}
				c, err := values.Config()
				if err != nil {
					return badConfig(places.Config, err)
				}
				name := c.Pack
				if len(args) > 0 {
					name = args[0]
				}
				if name == "" {
					return errors.New("no pack is named: name one, as in `mcplay <pack>`, or set this Mac's own with `mcplay config set pack <name>`")
				}
				if c.GameAddress == "" {
					if c, err = askAddress(env, out.stdin, places.Config, values); err != nil {
						return err
					}
				}
				starter, err := starterOf(env, out, c, places)
				if err != nil {
					return err
				}
				if file != "" {
					return starter.Try(ctx, name, file)
				}
				return starter.Play(ctx, name)
			}
		},
	}
}

// askAddress asks for the address players type in Minecraft until answers gives
// one that the setting takes, keeps it in the config at path, and returns the
// config with it. It fails when answers is nil or ends without such an address.
func askAddress(env *cli.Env, answers io.Reader, path string, values config.Values) (config.Config, error) {
	none := errors.New("this Mac has no game address to join: set it with `mcplay config set game-address <address>`")
	if answers == nil {
		return config.Config{}, none
	}
	lines := bufio.NewScanner(answers)
	for {
		fmt.Fprint(env.Stdout, "Type the server's address, as you type it in Minecraft: ")
		if !lines.Scan() {
			fmt.Fprintln(env.Stdout)
			return config.Config{}, none
		}
		changed, err := values.Set("game-address", strings.TrimSpace(lines.Text()))
		if err != nil {
			fmt.Fprintln(env.Stdout, err)
			continue
		}
		if err := writeConfig(path, changed); err != nil {
			return config.Config{}, err
		}
		fmt.Fprintln(env.Stdout, "The address is kept. `mcplay config set game-address <address>` changes it.")
		return changed.Config()
	}
}

// starterOf is what starts the games of this Mac's packs, and tells the player
// of it on env.
func starterOf(env *cli.Env, out outside, c config.Config, at places) (launch.Starter, error) {
	launcher, err := out.prism()
	if err != nil {
		return launch.Starter{}, err
	}
	return launch.Starter{
		Packs:   packfiles.Folder(at.Packs),
		Games:   instance.Updater{Prism: launcher, Modrinth: out.modrinth, Tell: env.Notef, Pause: prismPause, Memory: c.GameMemory},
		Address: c.GameAddress,
		Ask:     out.ask,
		// A line that can't be written stops nothing.
		Say:  func(line string) { _, _ = fmt.Fprintln(env.Stdout, line) },
		Note: func(text string) { env.Notef("%s", text) },
		Warn: func(text string) { env.Warnf("%s", text) },
	}, nil
}
