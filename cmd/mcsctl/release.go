package main

import (
	"bufio"
	"cmp"
	"context"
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
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/pack"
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
				command := hold.Command{Job: wire.RunProtect, To: args[0], AcceptCutStop: *accept}
				now, _, err := beforeActing(ctx, env, out, c, places, command)
				if err != nil {
					return err
				}
				repo := out.infra(c)
				current, err := repo.Release(ctx)
				if err != nil {
					return err
				}
				next, err := release.Plan(ctx, out.catalog, current, args[0], c.AllowedLicences, out.now().In(out.zone))
				if err != nil {
					return hold.ReleaseNotPlanned(err, current, now.Held)
				}
				if err := printChanges(env.Stdout, c.DisplayName, next.Changes(current)); err != nil {
					return err
				}
				history, err := repo.History(ctx)
				if err != nil {
					return err
				}
				if *accept {
					fmt.Fprint(env.Stdout, "\n"+noBackup(now, append(history, next), out.zone))
				}
				warnWithoutSets(env, out.packs, next.Minecraft.Name, now.Held)
				if !confirm(env.Stdout, out.stdin, "\nGo ahead? The game stops for it.") {
					fmt.Fprintln(env.Stdout, "Nothing was changed.")
					return nil
				}

				err = carryOut(ctx, env, out, c, places, hold.ReleaseWork(command, next, current, history, now))
				if err != nil {
					return hold.ReleaseNotDone(err, command, current)
				}
				fmt.Fprintf(env.Stdout, "The release %s is done, and the game is up.\n", next.ID)
				return nil
			}
		}),
	}
}

// warnWithoutSets warns of each of mcplay's packs on this Mac that has no set for
// that Minecraft version. It never stops a release: when read can't give the
// packs, it warns of that instead.
func warnWithoutSets(env *cli.Env, read func() (pack.Packs, error), minecraft string, held bool) {
	packs, err := read()
	if err != nil {
		env.Warnf("it can't be told which packs have no set for Minecraft %s, which doesn't stop the release: %v", minecraft, err)
		return
	}
	if warning := hold.WithoutSets(packs, minecraft, held); warning != "" {
		env.Warnf("%s", warning)
	}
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
