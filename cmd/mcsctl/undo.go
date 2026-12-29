package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/wire"
)

// undoCommand shows the owner which release an undo goes back to and what is lost,
// and on their yes has that release's world put back and commits the release. An
// undo that didn't finish has had its yes, so it is finished without asking again.
func undoCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "undo", Summary: "go back one release, or to the named one, with the world as it was then", Args: []string{"release"}, Optional: true,
		Setup: needsOwner(out.places, func(*flag.FlagSet) configuredAction {
			return func(env *cli.Env, args []string, c config.Config, places files.Places) error {
				ctx := context.Background()
				named := strings.Join(args, "") // there is one at most
				now, unfinished, err := beforeActing(ctx, env, out, c, places, hold.Command{Job: wire.RunUndo, To: named})
				if err != nil {
					return err
				}
				repo := out.infra(c)
				history, err := repo.History(ctx)
				if err != nil {
					return err
				}

				id := unfinished.UndoID
				var current, old release.Release
				if id != "" {
					to := unfinished.Command.To
					if old, err = release.Committed(history, to); err != nil {
						return fmt.Errorf("%w\nThe game stays held. Once they are in that history, run `mcsctl undo %s` again to finish it", err, to)
					}
					if current, err = repo.Release(ctx); err != nil {
						return fmt.Errorf("%w\nThe game stays held. Once that is put right, run `mcsctl undo %s` again to finish it", err, to)
					}
					fmt.Fprintf(env.Stdout, "Finishing the undo to the release %s, which you said yes to before.\n", to)
				} else {
					if current, err = repo.Release(ctx); err != nil {
						return err
					}
					if now.Guard == nil {
						return fmt.Errorf("it isn't known which backups there are, so nothing was changed: run it again once %s gives a new report", c.DisplayName)
					}
					undo, err := release.PlanUndo(history, current.ID, now.Guard.Snapshots, named)
					if errors.Is(err, release.ErrNoBackup) {
						return fmt.Errorf("nothing was changed: %w\n`mcsctl release <minecraft-version>` changes what runs without going back", err)
					}
					if err != nil {
						return fmt.Errorf("nothing was changed: %w", err)
					}
					printUndo(env.Stdout, c.DisplayName, current.ID, undo, now, out.zone)
					if !confirm(env.Stdout, out.stdin, "\nGo ahead, and lose what was played since then? The game stops for it.") {
						fmt.Fprintln(env.Stdout, "Nothing was changed.")
						return nil
					}
					id, old = newUndoID(out.now().In(out.zone)), undo.To
				}
				work := undoWork(id, old)
				work.Back = modsBack(current, history)
				if err := carryOut(ctx, env, out, c, places, work); err != nil {
					return err
				}
				fmt.Fprintf(env.Stdout, "The undo is done: the release %s is back with its world, and the game is up.\n", old.ID)
				return nil
			}
		}),
	}
}

// newUndoID returns the ID of an undo made now. It has the seconds, since mcs-guard
// does nothing for an undo whose ID it has done.
func newUndoID(now time.Time) string { return "undo-" + now.Format("20060102-150405") }

// undoWork is what the hold does for the undo with that ID, back to the release old.
//
// Its command names the release, also when the owner didn't, so that running it
// again never goes back a release further: once the undo is committed, it refuses.
// A plain `mcsctl undo` finishes an unfinished undo too, so it counts as the same command.
func undoWork(id string, old release.Release) hold.Work {
	return hold.Work{
		Ask:     hold.Ask{Job: wire.RunUndo, For: id, To: old.ID},
		Pin:     infra.Pin(old), //nolint:forbidigo // until what a release or an undo pins and puts back moves to the domain
		Command: hold.Command{Job: wire.RunUndo, To: old.ID}.String(),
	}
}

// printUndo shows what an undo of the release current goes back to, and what is
// lost. When r isn't new it says so, since the host may have a newer backup. name is
// what to call the host.
func printUndo(w io.Writer, name, current string, undo release.Undo, r report.Report, zone *time.Location) {
	fmt.Fprintf(w, "This undo takes %s back from the release %s to the release %s.\n", name, current, undo.To.ID)
	fmt.Fprintf(w, "The world goes back to the backup made at %s. Everything played since then is lost.\n", when(undo.Backup.Time, zone))
	if !r.New {
		fmt.Fprintf(w, "That is as of the last report, from %s.\n", when(r.Guard.At, zone))
	}
	if len(undo.Without) > 0 {
		fmt.Fprintf(w, "It goes back past these, which have no protected backup: %s.\n", strings.Join(undo.Without, ", "))
	}
}
