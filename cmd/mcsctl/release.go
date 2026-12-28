package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

// releaseCommand works out a new release, shows the owner what it changes and
// which packs have no set for it, and on their yes has the world backed up and commits it.
func releaseCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "release", Summary: "move the server to a new release, after a protected backup", Args: []string{"minecraft-version"},
		Setup: needsOwner(out.places, func(fs *flag.FlagSet) configuredAction {
			accept := fs.Bool("accept-cut-stop", false, "go ahead, without a backup, though the game's stop is cut short, as when it keeps crashing")
			return func(env *cli.Env, args []string, c config.Config, places files.Places) error {
				ctx := context.Background()
				now, _, err := beforeActing(ctx, env, out, c, places, hold.Command{Job: wire.RunProtect, To: args[0], AcceptCutStop: *accept})
				if err != nil {
					return err
				}
				repo := out.infra(c)
				current, err := repo.Release(ctx)
				if err != nil {
					return err
				}
				next, err := release.Plan(ctx, out.catalog, current, args[0], c.AllowedLicences, out.now().In(out.zone))
				if err != nil && now.Held && current.Minecraft.Name == "" { // the infra repo's check refuses to start a game with no version
					return fmt.Errorf("%w\nThe game stays held until the server's first release, so leave its replicas at 0. %s", err, anotherFirst)
				}
				if err != nil && now.Held {
					return fmt.Errorf("%w\nThe game stays held. If this release can't go ahead any more, lift the hold by hand, as %s says: the current release then comes back", err, runbook.StuckHold)
				}
				if err != nil {
					return err
				}
				if err := printChanges(env.Stdout, c.DisplayName, next.Changes(current)); err != nil {
					return err
				}
				history, err := repo.History(ctx)
				if err != nil {
					return err
				}
				back := modsBack(current, history)
				if *accept {
					fmt.Fprint(env.Stdout, "\n"+noBackup(now, append(history, next), out.zone))
				}
				warnWithoutSets(env, out.packs, next.Minecraft.Name, now.Held)
				if !confirm(env.Stdout, out.stdin, "\nGo ahead? The game stops for it.") {
					fmt.Fprintln(env.Stdout, "Nothing was changed.")
					return nil
				}

				work := releaseWork(next, args[0], *accept)
				work.Back = back
				work.First = current.ID == "" // as mcs-guard tells
				work.NoWorld = !work.First && now.Guard != nil && now.Guard.World.Version == nil
				err = carryOut(ctx, env, out, c, places, work)
				if job := (hold.JobError{}); errors.As(err, &job) && job.Failure == wire.FailureCutShort {
					stillHeld := errors.As(err, new(hold.StillHeldError))
					if stillHeld && current.Minecraft.Name == "" { // nothing can lift that hold but a release
						return fmt.Errorf("%w\nThis is the server's first release, so the game can't come up before it. Stop the old server cleanly, copy its folder again, logs included, and run the same command. To go ahead without a backup instead, add --accept-cut-stop. %s", err, anotherFirst)
					}
					first := ""
					if stillHeld { // until then it would be refused, as another command
						first = "Once that has lifted the hold, "
					}
					return fmt.Errorf("%w\n%s`mcsctl release %s --accept-cut-stop` goes ahead without a backup", err, first, args[0])
				}
				if err != nil {
					return err
				}
				fmt.Fprintf(env.Stdout, "The release %s is done, and the game is up.\n", next.ID)
				return nil
			}
		}),
	}
}

// anotherFirst is how the owner gives another version or flag for a server's first
// release, while an earlier try has the game held.
const anotherFirst = "Before you run it with another version or flag, set MCS_NEXT_VERSION back to \"\" in the infra repo, and commit and push that"

// warnWithoutSets warns of each of mcplay's packs on this Mac that has no set for
// that Minecraft version. It never stops a release: when read can't give the
// packs, it warns of that instead. While the game is held it doesn't advise a no, which
// would leave the game down.
func warnWithoutSets(env *cli.Env, read func() (pack.Packs, error), minecraft string, held bool) {
	packs, err := read()
	if err != nil {
		env.Warnf("it can't be told which packs have no set for Minecraft %s, which doesn't stop the release: %v", minecraft, err)
		return
	}
	without := packs.Without(minecraft)
	switch {
	case len(without) == 0:
	case held:
		env.Warnf("packs with no set for Minecraft %s: %s. Nobody can play with a pack named here after the release until its set is made. The game is held and stays down until this release is done, so answer yes, and make the set after it, by following %s",
			minecraft, strings.Join(without, ", "), pack.Runbook)
	default:
		env.Warnf("packs with no set for Minecraft %s: %s. Nobody can play with a pack named here after the release until its set is made. To make it first, answer no and follow %s",
			minecraft, strings.Join(without, ", "), pack.Runbook)
	}
}

// releaseWork is what the hold does for a release, with what it tells the protect
// job.
func releaseWork(next release.Release, minecraft string, accept bool) hold.Work {
	return hold.Work{
		Job: wire.RunProtect, For: next.ID, Pin: infra.Pin(next), Ask: infra.ProtectAsk(next, accept),
		Command: hold.Command{Job: wire.RunProtect, To: minecraft, AcceptCutStop: accept}.String(),
	}
}

// modsBack returns what puts back the mods that current was made with, as the last
// entry of history with its ID has them, and leaves its other pins as they are. It
// returns nil when the mods are still those, before the first release, and when
// history has no such entry.
func modsBack(current release.Release, history []release.Release) func(compose []byte) ([]byte, error) {
	if current.ID == "" {
		return nil
	}
	for _, was := range slices.Backward(history) {
		if was.ID != current.ID {
			continue
		}
		if slices.Equal(was.Mods, current.Mods) {
			return nil
		}
		current.Mods = was.Mods
		return infra.Pin(current)
	}
	return nil
}

// printChanges shows the pins that a release changes, the new one of each under the
// old, since an image's name is too long for two on a line. The changes are from what the
// infra repo has now, so they can't show a mod that the owner has taken out of it. name is
// what to call the host.
func printChanges(w io.Writer, name string, changes []release.Change) error {
	fmt.Fprintf(w, "This release changes on %s:\n", name)
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	for _, c := range changes {
		fmt.Fprintf(tw, "  %s\t   %s\n\t-> %s\n", c.What, cmp.Or(c.From, "none"), cmp.Or(c.To, "none"))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintln(w, "A mod that was taken out of the infra repo isn't listed.")
	return err
}

// noBackup says that a release takes no backup, and which one an undo of it would
// use. When r isn't new it says so, since the host may have a newer backup. history
// is every release, that one last.
func noBackup(r report.Report, history []release.Release, zone *time.Location) string {
	said := "This release takes no backup of the world as it is now, because of --accept-cut-stop.\n"
	if r.Guard == nil {
		return said + "It isn't known which backup `mcsctl undo` would go back to.\n"
	}
	var undo string
	if back, err := release.PlanUndo(history, history[len(history)-1].ID, r.Guard.Snapshots, ""); err != nil {
		undo = fmt.Sprintf("`mcsctl undo` couldn't take it back: %v.\n", err)
	} else {
		undo = fmt.Sprintf("`mcsctl undo` would go back to the backup made at %s, of the release %s.\n", when(back.Backup.Time, zone), back.To.ID)
	}
	if !r.New {
		undo += fmt.Sprintf("That is as of the last report, from %s.\n", when(r.Guard.At, zone))
	}
	return said + undo
}

// confirm asks the owner a question, and says whether the answer is yes. No answer
// is no.
func confirm(w io.Writer, answers io.Reader, question string) bool {
	fmt.Fprintf(w, "%s [y/N] ", question)
	line, err := bufio.NewReader(answers).ReadString('\n')
	if err != nil {
		fmt.Fprintln(w) // the line that nobody ended
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes"
}
