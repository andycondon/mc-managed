package main

import (
	"context"
	"fmt"
	"os/signal"
	"syscall"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
)

// reachedReport is fetchReport for a command that does something on the host. It goes
// no further when hold.Reached refuses, and else shows the owner what needs attention.
func reachedReport(ctx context.Context, env *cli.Env, out outside, c config.Config, places files.Places) (report.Report, error) {
	now, err := fetchReport(ctx, env, out, c, places)
	if err == nil {
		err = hold.Reached(now, c.DisplayName)
	}
	if err != nil {
		return report.Report{}, err
	}
	printAttention(env.Stdout, c.DisplayName, now, out.zone)
	return now, nil
}

// beforeActing is reachedReport for a command that must not come between a hold and
// its end. It asks the infra repo what has a held game held, and returns that when
// command may go on, as its MayAct says.
func beforeActing(ctx context.Context, env *cli.Env, out outside, c config.Config, places files.Places, command hold.Command) (now report.Report, unfinished hold.Unfinished, err error) {
	now, err = reachedReport(ctx, env, out, c, places)
	if err != nil {
		return report.Report{}, hold.Unfinished{}, err
	}
	if now.HeldErr == nil && now.Held {
		unfinished, err = out.infra(c).Unfinished(ctx)
	}
	if err = command.MayAct(now, unfinished, err); err != nil {
		return report.Report{}, hold.Unfinished{}, err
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
