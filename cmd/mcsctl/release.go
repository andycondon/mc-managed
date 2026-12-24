package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/mcsctl/packfiles"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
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
				if err != nil && now.Held {
					return fmt.Errorf("%w\nThe game stays held. If this release can't go ahead any more, set the game's replicas back to 1 in the infra repo, and commit and push that: the current release then comes back", err)
				}
				if err != nil {
					return err
				}
				if err := printChanges(env.Stdout, c.DisplayName, next.Changes(current)); err != nil {
					return err
				}
				if *accept {
					history, err := repo.History(ctx)
					if err != nil {
						return err
					}
					fmt.Fprint(env.Stdout, "\n"+noBackup(now, append(history, next), out.zone))
				}
				warnWithoutSets(env, packfiles.Folder(places.Packs), next.Minecraft.Name, now.Held)
				if !confirm(env.Stdout, out.stdin, "\nGo ahead? The game stops for it.") {
					fmt.Fprintln(env.Stdout, "Nothing was changed.")
					return nil
				}

				err = carryOut(ctx, env, out, c, places, releaseWork(next, args[0], *accept))
				if job := (hold.JobError{}); errors.As(err, &job) && job.Failure == wire.FailureCutShort {
					first := ""
					if errors.As(err, new(hold.StillHeldError)) { // until then it would be refused, as another command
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

// warnWithoutSets warns of each pack on this Mac that has no set for that
// Minecraft version. It never stops a release: when the packs can't be read, it
// warns of that instead. While the game is held it doesn't advise a no, which
// would leave the game down.
func warnWithoutSets(env *cli.Env, added packfiles.Folder, minecraft string, held bool) {
	packs, err := added.Packs()
	if err != nil {
		env.Warnf("it can't be told which packs have no set for Minecraft %s: %v", minecraft, err)
		return
	}
	without := packs.Without(minecraft)
	switch {
	case len(without) == 0:
	case held:
		env.Warnf("packs with no set for Minecraft %s: %s. Nobody can play with a pack named here after the release until its set is made. The game is held, so make it after the release, by following %s",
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

// printChanges shows the pins that a release changes, the new one of each under the
// old, since an image's name is too long for two on a line. name is what to call
// the host.
func printChanges(w io.Writer, name string, changes []release.Change) error {
	fmt.Fprintf(w, "This release changes on %s:\n", name)
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	for _, c := range changes {
		fmt.Fprintf(tw, "  %s\t   %s\n\t-> %s\n", c.What, cmp.Or(c.From, "none"), cmp.Or(c.To, "none"))
	}
	return tw.Flush()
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
