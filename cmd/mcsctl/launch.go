package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/instance"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/mcsctl/packfiles"
	"github.com/andycondon/mc-managed/internal/mcsctl/prism"
)

// launchCommand brings a pack's instance in Prism Launcher in line with what the
// server's game says it runs and with the pack's set on this Mac, then starts its
// game and has it join the server. It asks nothing of the host but the game. A
// game that doesn't answer is started as the last launch left it. With --try the
// set is the one in a file, the instance is the pack's try instance, and the game
// joins only when the server is on the set's Minecraft version.
func launchCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "launch", Summary: "start a pack's game, in line with the server, and join it",
		Args: []string{"pack"}, Optional: true,
		Setup: needsConfig(out.places, func(fs *flag.FlagSet) configuredAction {
			var file string
			// An empty value is refused: it must not start the everyday game instead.
			fs.Func("try", "start the set in a `file`, in a copy of the pack's instance", func(v string) error {
				if v == "" {
					return errors.New("it names no file")
				}
				file = v
				return nil
			})
			return func(env *cli.Env, args []string, c config.Config, places files.Places) error {
				name := c.Pack
				if len(args) > 0 {
					name = args[0]
				}
				if name == "" {
					return errors.New("no pack is named: name one, as in `mcsctl launch <pack>`, or set this Mac's own with `mcsctl config set pack <name>`")
				}
				if c.GameAddress == "" {
					return errors.New("this Mac has no game address to join: set it with `mcsctl config set game-address <address>`")
				}
				ctx := context.Background()
				if file != "" {
					return launchTry(ctx, env, out, c, name, file)
				}
				running, err := out.ask(ctx, c.GameAddress)
				if err != nil {
					return startAsLeft(ctx, env, out, c, name, err)
				}
				return launchInLine(ctx, env, out, c, places, name, running)
			}
		}),
	}
}

// launchInLine brings the game of the pack called name in line with what the
// server runs, then starts it and has it join.
func launchInLine(ctx context.Context, env *cli.Env, out outside, c config.Config, places files.Places, name string, running pack.Running) error {
	set, err := addedSet(env.Stdout, packfiles.Folder(places.Packs), name, running.Minecraft)
	if err != nil {
		return err
	}
	updater, err := updaterOf(env, out, c)
	if err != nil {
		return err
	}
	want, err := wantOnServer(ctx, env, out, updater, name, set, running)
	if err != nil {
		return err
	}
	inst, err := updater.Update(ctx, name, want)
	if err != nil {
		return err
	}
	printGame(env.Stdout, name, want)
	if err := startGame(ctx, env, updater.Prism, inst, c.GameAddress); err != nil {
		return err
	}
	printJoining(env.Stdout, name)
	return nil
}

// wantOnServer is what the game of the pack called name has of set, for a server
// on the set's Minecraft version that says it runs running.
func wantOnServer(ctx context.Context, env *cli.Env, out outside, updater instance.Updater, name string, set pack.Set, running pack.Running) (pack.Want, error) {
	if !running.GivesVersions() {
		env.Warnf("the server gives no versions mcsctl can read, so this uses the ones the set was picked against")
		return set.WantAsPicked(), nil
	}
	installed, err := updater.Installed(name)
	if err != nil {
		return pack.Want{}, err
	}
	return set.Follow(ctx, running, installed, out.modrinth)
}

// startAsLeft starts the game of the pack called name as the last launch left it,
// for a server that gave no answer because of silent. It fails when the pack was
// never launched here. The game is still given the address, since the server may
// be back by the time it has started.
func startAsLeft(ctx context.Context, env *cli.Env, out outside, c config.Config, name string, silent error) error {
	updater, err := updaterOf(env, out, c)
	if err != nil {
		return err
	}
	inst, launched, err := updater.AsLeft(ctx, name)
	if err != nil {
		return err
	}
	if !launched {
		return fmt.Errorf("the server doesn't answer, and %s was never launched here: launch it once while the server answers: %w", name, silent)
	}
	env.Warnf("the server doesn't answer, so the game starts as the last launch left it: %v", silent)
	if err := startGame(ctx, env, updater.Prism, inst, c.GameAddress); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "The game of %s has started.\n", name)
	return nil
}

// launchTry starts the pack's try instance with the set in file.
func launchTry(ctx context.Context, env *cli.Env, out outside, c config.Config, name, file string) error {
	set, err := packfiles.Read(name, file)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Trying the set of %s for Minecraft %s, from %s.\n", name, set.Minecraft, file)
	printLeftOut(env.Stdout, set)
	running, silent := out.ask(ctx, c.GameAddress)
	updater, err := updaterOf(env, out, c)
	if err != nil {
		return err
	}
	joins := silent == nil && running.Minecraft == set.Minecraft
	var want pack.Want
	switch {
	case joins:
		if want, err = wantOnServer(ctx, env, out, updater, name, set, running); err != nil {
			return err
		}
	case silent != nil:
		env.Warnf("the server doesn't answer, so this uses the versions that are the set's own: %v", silent)
		want = set.WantAsPicked()
	default:
		want = set.WantAsPicked()
	}
	inst, err := updater.Try(ctx, name, want)
	if err != nil {
		return err
	}
	printGame(env.Stdout, name, want)
	address := c.GameAddress
	if !joins {
		address = ""
	}
	if err := startGame(ctx, env, updater.Prism, inst, address); err != nil {
		return err
	}
	switch {
	case joins:
		printJoining(env.Stdout, name)
	case silent != nil:
		fmt.Fprintf(env.Stdout, "The game of %s has started.\n", name)
	default:
		fmt.Fprintf(env.Stdout, "The game of %s has started. It doesn't join the server, which runs Minecraft %s, and the set is for Minecraft %s: try the set in a single-player world.\n",
			name, running.Minecraft, set.Minecraft)
	}
	return nil
}

// updaterOf is what changes and reads the instances in this Mac's Prism Launcher.
func updaterOf(env *cli.Env, out outside, c config.Config) (instance.Updater, error) {
	launcher, err := out.prism()
	if err != nil {
		return instance.Updater{}, err
	}
	return instance.Updater{Prism: launcher, Modrinth: out.modrinth, Tell: env.Notef, Pause: prismPause, Memory: c.GameMemory}, nil
}

// printGame says which versions the instance of the pack called name has.
func printGame(w io.Writer, name string, want pack.Want) {
	fmt.Fprintf(w, "The game of %s in Prism Launcher has Minecraft %s and Fabric %s.\n", name, want.Minecraft, want.FabricLoader)
}

// startGame has Prism Launcher start inst's game, and join the server at address
// unless it is empty.
func startGame(ctx context.Context, env *cli.Env, launcher prism.Launcher, inst prism.Instance, address string) error {
	env.Notef("Prism Launcher is starting the game. The first start can take some minutes, since Prism downloads the game then")
	return launcher.Start(ctx, inst, address)
}

func printJoining(w io.Writer, name string) {
	fmt.Fprintf(w, "The game of %s has started, and is joining the server.\n", name)
}

// addedSet is the set of the pack called name that was added on this Mac for the
// server's Minecraft version. It says which set that is.
func addedSet(w io.Writer, added packfiles.Folder, name, minecraft string) (pack.Set, error) {
	packs, err := added.Packs()
	if err != nil {
		return pack.Set{}, err
	}
	if err := packs.Check(name, minecraft); err != nil {
		return pack.Set{}, err
	}
	set, err := added.Set(name, minecraft)
	if err != nil {
		return pack.Set{}, err
	}
	fmt.Fprintf(w, "Using the set of %s for Minecraft %s.\n", name, set.Minecraft)
	printLeftOut(w, set)
	return set, nil
}

// printLeftOut says what the set leaves out.
func printLeftOut(w io.Writer, set pack.Set) {
	if len(set.LeftOut) == 0 {
		return
	}
	fmt.Fprintln(w, "It leaves out:")
	for _, out := range set.LeftOut {
		fmt.Fprintf(w, "  - %s: %s\n", out.Project, out.Why)
	}
}
