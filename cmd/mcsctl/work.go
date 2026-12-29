package main

import (
	"context"
	"errors"
	"fmt"
	"os/signal"
	"syscall"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
)

// reachedReport is fetchReport for a command that does something on the host. It shows
// the owner what needs attention, and goes no further when the host can't be reached.
func reachedReport(ctx context.Context, env *cli.Env, out outside, c config.Config, places files.Places) (report.Report, error) {
	now, err := fetchReport(ctx, env, out, c, places)
	switch {
	case err != nil:
		return report.Report{}, err
	case errors.Is(now.Err, report.ErrUnreached):
		return report.Report{}, fmt.Errorf("mcsctl can't reach %s, so nothing was changed: %w", c.DisplayName, now.Err)
	}
	printAttention(env.Stdout, c.DisplayName, now, out.zone)
	return now, nil
}

// beforeActing is reachedReport for a command that must not come between a hold and
// its end. It refuses when the game is held by a release or an undo that command
// wouldn't finish, and returns the one that it would. For a backup, which finishes
// neither, command is the zero Command.
func beforeActing(ctx context.Context, env *cli.Env, out outside, c config.Config, places files.Places, command hold.Command) (now report.Report, unfinished hold.Unfinished, err error) {
	now, err = reachedReport(ctx, env, out, c, places)
	if err != nil {
		return report.Report{}, hold.Unfinished{}, err
	}
	if err = now.HeldErr; err == nil && now.Held {
		unfinished, err = out.infra(c).Unfinished(ctx)
	}
	switch {
	case err != nil:
		return report.Report{}, hold.Unfinished{}, fmt.Errorf("mcsctl can't tell whether a release or undo is unfinished, so nothing was changed: %w", err)
	case unfinished != hold.Unfinished{} && !command.Finishes(unfinished.Command):
		return report.Report{}, hold.Unfinished{}, fmt.Errorf("`%s` is unfinished and has the game held, so nothing was changed: run it again to finish it", unfinished.Command)
	}
	return now, unfinished, nil
}

// carryOut does a release or an undo that the owner has said yes to, until the game
// is up again, and tells them how it goes. Ctrl-C ends mcsctl at once before this. From
// here on it lets a commit finish or be taken back, and mcsctl says how things are left.
func carryOut(ctx context.Context, env *cli.Env, out outside, c config.Config, places files.Places, w hold.Work) error {
	key, err := readAPIKey(places.APIKey)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	keep := report.KeepingHost{Host: out.host(c, key), Keep: keeper(env, places.LastReport)}
	return hold.Worker{
		Finisher: hold.Finisher{Host: keep, HostName: c.DisplayName, Repo: out.infra(c), Poll: pollInterval},
		Game:     keep,
		Say:      func(line string) { fmt.Fprintln(env.Stdout, line) },
	}.Do(ctx, w)
}
