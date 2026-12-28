package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/guard/exchange"
	"github.com/andycondon/mc-managed/internal/guard/join"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/guard/status"
	"github.com/andycondon/mc-managed/internal/guard/world"
	"github.com/andycondon/mc-managed/internal/wire"
)

// recordCopyCommand puts the newest offsite copy's date in the join message, and tells
// a running game of it.
func recordCopyCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "record-copy", Summary: "update the offsite copy's date in the join message",
		Setup: needsSettings(settings.RecordCopy, out.getenv, func(*flag.FlagSet) settledAction {
			return func(env *cli.Env, _ []string, s settings.Settings) error {
				copied, err := exchange.In(out.exchange).Copied()
				if err != nil {
					return err
				}
				if copied == nil {
					return errors.New("there is no record of an offsite copy in the exchange folder: the next one that `mcsctl watch` makes leaves it")
				}
				// Only the warning about the copy is used, since this job doesn't look at
				// the backups.
				warnings := status.Report(status.Facts{At: out.now(), OffsiteCopy: copied},
					status.Limits{Backup: s.WarnIfNoBackupFor, Copy: s.WarnIfNoCopyFor}).Warnings

				w := world.World{Data: out.data, Name: s.World}
				pack := join.In(w.Folder())
				written, err := pack.Written()
				if err != nil {
					return err
				}
				if !written {
					// The backup job reads the copy's date itself.
					fmt.Fprintln(env.Stdout, "There is no join message in the world yet. The next backup writes it, with the offsite copy's date.")
					return nil
				}
				// Written before the game is asked about, so a game that starts in between
				// has it.
				if err := pack.WriteCopy(copied, warnings); err != nil {
					return err
				}
				return tellGame(context.Background(), env, out, w, s.ConsolePassword, copied, warnings)
			}
		}),
	}
}

// tellGame puts the offsite copy's date in the game, when it is up, and prints what
// becomes of the join message.
func tellGame(ctx context.Context, env *cli.Env, out outside, w world.World, password string, copied *wire.Copied, warnings []wire.Warning) error {
	held, err := w.Held()
	if err != nil {
		return err
	}
	switch status.Game(held, func() error { return out.ping(ctx) }) {
	case wire.GameDown: //nolint:forbidigo // until what the join message is made from, and what becomes of it, moves to the domain
		fmt.Fprintln(env.Stdout, "The join message has the offsite copy's new date from the game's next start.")
	case wire.GameSilent: //nolint:forbidigo // until what the join message is made from, and what becomes of it, moves to the domain
		fmt.Fprintln(env.Stdout, "The game holds its world's lock but doesn't answer, so the join message has the offsite copy's new date from its next start.")
	case wire.GameUp: //nolint:forbidigo // until what the join message is made from, and what becomes of it, moves to the domain
		ask := func(ctx context.Context, command string) (string, error) {
			return out.console(ctx, password, command)
		}
		if err := join.Tell(ctx, ask, copied, warnings); err != nil {
			return fmt.Errorf("the running game couldn't be told, so its join message has the offsite copy's new date from its next start: %w", err)
		}
		fmt.Fprintln(env.Stdout, "The join message has the offsite copy's new date.")
	}
	return nil
}
