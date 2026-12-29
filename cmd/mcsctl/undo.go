package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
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

				current, err := repo.Release(ctx)
				plan, err := hold.UndoFacts{
					Named: named, Unfinished: unfinished, History: history,
					Current: current, CurrentErr: err, Report: now, HostName: c.DisplayName,
				}.Plan()
				if err != nil {
					return err
				}
				if plan.Finishes {
					fmt.Fprintf(env.Stdout, "Finishing the undo to the release %s, which you said yes to before.\n", plan.Undo.To.ID)
				} else {
					printUndo(env.Stdout, c.DisplayName, current.ID, plan.Undo, now, out.zone)
					if !confirm(env.Stdout, out.stdin, "\nGo ahead, and lose what was played since then? The game stops for it.") {
						fmt.Fprintln(env.Stdout, "Nothing was changed.")
						return nil
					}
				}
				if err := carryOut(ctx, env, out, c, places, plan.Work(out.now().In(out.zone))); err != nil {
					return err
				}
				fmt.Fprintf(env.Stdout, "The undo is done: the release %s is back with its world, and the game is up.\n", plan.Undo.To.ID)
				return nil
			}
		}),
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
