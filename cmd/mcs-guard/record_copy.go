package main

import (
	"context"
	"flag"
	"fmt"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/guard/exchange"
	"github.com/andycondon/mc-managed/internal/guard/join"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/guard/status"
	"github.com/andycondon/mc-managed/internal/guard/world"
)

// recordCopyCommand puts the newest offsite copy's date in the join message, and tells
// a running game of it.
func recordCopyCommand(out outside) *cli.Command {
	return &cli.Command{
		Name: "record-copy", Summary: "update the offsite copy's date in the join message",
		Setup: needsSettings(settings.RecordCopy, out.getenv, func(*flag.FlagSet) settledAction {
			return func(env *cli.Env, _ []string, s settings.Settings) error {
				w := world.World{Data: out.data, Name: s.World}
				message := join.Message{
					Pack:   join.In(w.Folder()),
					Copies: exchange.In(out.exchange),
					At:     out.now(),
					Limits: status.Limits{Backup: s.WarnIfNoBackupFor, Copy: s.WarnIfNoCopyFor},
				}
				says, err := message.AfterCopy(context.Background(), join.Game{
					Held: w.Held,
					Ping: out.ping,
					Ask: func(ctx context.Context, command string) (string, error) {
						return out.console(ctx, s.ConsolePassword, command)
					},
				})
				if err != nil {
					return err
				}
				fmt.Fprintln(env.Stdout, says)
				return nil
			}
		}),
	}
}
