// Package launch is how mcplay starts a game: whether it is the pack's everyday
// game or a try of a set from a file, which versions it gets, whether it joins
// the server, and what the player is told of that.
package launch

import (
	"context"
	"fmt"

	"github.com/andycondon/mc-managed/internal/mcplay/instance"
	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/packfiles"
)

// Starter starts the games of the packs added on this Mac.
type Starter struct {
	Packs   packfiles.Folder                                                // the packs added on this Mac
	Games   instance.Updater                                                // their instances, and the Prism Launcher that starts them
	Address string                                                          // the server's, as players type it
	Ask     func(ctx context.Context, address string) (pack.Running, error) // what the server there runs; an error means no answer
	Say     func(line string)                                               // on stdout, with no line end
	Note    func(text string)                                               // something on the way that is no warning
	Warn    func(text string)
}

// Play starts the everyday game of the named pack. When the server answers, the
// game has the set for the server's Minecraft version and joins it, and with no
// such set nothing is started or changed. When it doesn't, the game starts as
// the last start left it, and a pack that was never started here is an error,
// with nothing started.
func (s Starter) Play(ctx context.Context, name string) error {
	running, silent := s.Ask(ctx, s.Address)
	if silent != nil {
		return s.playAsLeft(ctx, name, silent)
	}
	set, err := s.addedSet(name, running.Minecraft)
	if err != nil {
		return err
	}
	want, err := s.wantOnServer(ctx, name, set, running)
	if err != nil {
		return err
	}
	inst, err := s.Games.Update(ctx, name, want)
	if err != nil {
		return err
	}
	s.sayGame(name, want)
	if err := s.start(ctx, inst, s.Address); err != nil {
		return err
	}
	s.sayJoining(name)
	return nil
}

// Try starts the set in file, in the named pack's try instance, so that the
// everyday game is left as it was. The game joins the server only when the
// server answers and runs the set's Minecraft version.
func (s Starter) Try(ctx context.Context, name, file string) error {
	set, err := packfiles.Read(name, file)
	if err != nil {
		return err
	}
	s.Say(fmt.Sprintf("Trying the set of %s for Minecraft %s, from %s.", name, set.Minecraft, file))
	s.sayLeftOut(set)
	running, silent := s.Ask(ctx, s.Address)
	joins := silent == nil && running.Minecraft == set.Minecraft
	var want pack.Want
	switch {
	case joins:
		if want, err = s.wantOnServer(ctx, name, set, running); err != nil {
			return err
		}
	case silent != nil:
		s.Warn(fmt.Sprintf("the server doesn't answer, so this uses the versions that are the set's own: %v", silent))
		want = set.WantAsPicked()
	default:
		want = set.WantAsPicked()
	}
	inst, err := s.Games.Try(ctx, name, want)
	if err != nil {
		return err
	}
	s.sayGame(name, want)
	address := s.Address
	if !joins {
		address = ""
	}
	if err := s.start(ctx, inst, address); err != nil {
		return err
	}
	switch {
	case joins:
		s.sayJoining(name)
	case silent != nil:
		s.sayStarted(name)
	default:
		s.Say(fmt.Sprintf("The game of %s has started. It doesn't join the server, which runs Minecraft %s, and the set is for Minecraft %s: try the set in a single-player world.", name, running.Minecraft, set.Minecraft))
	}
	return nil
}

// playAsLeft starts the pack's game as the last start left it, for a server
// that doesn't answer. It is still given the address, to join if the server is
// back by the time the game is up. A pack never started here is an error.
func (s Starter) playAsLeft(ctx context.Context, name string, silent error) error {
	inst, launched, err := s.Games.AsLeft(ctx, name)
	if err != nil {
		return err
	}
	if !launched {
		return fmt.Errorf("the server doesn't answer, and %s was never launched here: launch it once while the server answers: %w", name, silent)
	}
	s.Warn(fmt.Sprintf("the server doesn't answer, so the game starts as the last launch left it: %v", silent))
	if err := s.start(ctx, inst, s.Address); err != nil {
		return err
	}
	s.sayStarted(name)
	return nil
}

// addedSet is the set added for the named pack and the server's Minecraft
// version.
func (s Starter) addedSet(name, minecraft string) (pack.Set, error) {
	packs, err := s.Packs.Packs()
	if err != nil {
		return pack.Set{}, err
	}
	if err := packs.Check(name, minecraft); err != nil {
		return pack.Set{}, err
	}
	set, err := s.Packs.Set(name, minecraft)
	if err != nil {
		return pack.Set{}, err
	}
	s.Say(fmt.Sprintf("Using the set of %s for Minecraft %s.", name, set.Minecraft))
	s.sayLeftOut(set)
	return set, nil
}

// wantOnServer is what the game needs to join a server on the set's Minecraft
// version: the server's versions, or those the set was picked against when the
// server's can't be had.
func (s Starter) wantOnServer(ctx context.Context, name string, set pack.Set, running pack.Running) (pack.Want, error) {
	if !running.GivesVersions() {
		s.Warn(withoutVersions(running.Why))
		return set.WantAsPicked(), nil
	}
	installed, err := s.Games.Installed(name)
	if err != nil {
		return pack.Want{}, err
	}
	return set.Follow(ctx, running, installed, s.Games.Modrinth)
}

// withoutVersions is the warning for a server that answers without versions
// that can be read.
func withoutVersions(why pack.NoVersions) string {
	const instead = ", so this uses the ones the set was picked against. If the game can't join, "
	switch why {
	case pack.VersionsInOtherForm:
		return "the server gives its versions in a form this mcplay doesn't know" + instead +
			"run `mcplay update` and launch again"
	case pack.VersionsDamaged:
		return "the versions in the server's description can't be read" + instead +
			"tell the server's owner, whose next `mcsctl release` writes them again"
	default:
		return "the server doesn't say which versions of Fabric and its mods it runs" + instead +
			"tell the server's owner, whose next `mcsctl release` adds them to its description"
	}
}

// start has Prism Launcher start the instance's game, which joins the server at
// address unless there is none.
func (s Starter) start(ctx context.Context, inst prism.Instance, address string) error {
	s.Note("Prism Launcher is starting the game. The first start can take some minutes, since Prism downloads the game then")
	return s.Games.Prism.Start(ctx, inst, address)
}

func (s Starter) sayGame(name string, want pack.Want) {
	s.Say(fmt.Sprintf("The game of %s in Prism Launcher has Minecraft %s and Fabric %s.", name, want.Minecraft, want.FabricLoader))
}

func (s Starter) sayStarted(name string) {
	s.Say(fmt.Sprintf("The game of %s has started.", name))
}

func (s Starter) sayJoining(name string) {
	s.Say(fmt.Sprintf("The game of %s has started, and is joining the server.", name))
}

func (s Starter) sayLeftOut(set pack.Set) {
	if len(set.LeftOut) == 0 {
		return
	}
	s.Say("It leaves out:")
	for _, left := range set.LeftOut {
		s.Say(fmt.Sprintf("  - %s: %s", left.Project, left.Why))
	}
}
