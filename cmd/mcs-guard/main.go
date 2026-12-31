// Command mcs-guard protects the Minecraft world on the host. It does one job
// per run, in its own short-lived container.
package main

import (
	"context"
	"os"
	"time"
	// The image has no time zones of its own, and the join message's dates follow the
	// job's TZ.
	_ "time/tzdata"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/guard/console"
	"github.com/andycondon/mc-managed/internal/guard/ping"
	"github.com/andycondon/mc-managed/internal/run"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() { os.Exit(newApp(realOutside(run.Exec{})).Run(os.Args[1:], os.Stdout, os.Stderr)) }

// outside is everything mcs-guard reaches beyond its own code. Tests put stand-ins
// in it.
type outside struct {
	getenv func(name string) string // an environment variable's value, or ""
	now    func() time.Time
	runner run.Runner                      // runs restic
	ping   func(ctx context.Context) error // asks the game for an answer, and returns why there was none
	// console runs a command on the game's console, and returns its reply.
	console          func(ctx context.Context, password, command string) (string, error)
	data             string // the folder that holds the world
	store            string // the backup store's folder
	hostStore        string // the same folder as the status job sees it, which is given the one above
	hostTerrainStore string // the terrain's store, as the status job sees it
	exchange         string // the exchange folder
}

// realOutside is the real thing, with runner to run restic. The folders are where
// the host's compose file mounts them in each job's container.
func realOutside(runner run.Runner) outside {
	return outside{
		getenv: os.Getenv, now: time.Now, runner: runner,
		ping: func(ctx context.Context) error { return ping.Game(ctx, "minecraft:25565") }, // the game's service
		console: func(ctx context.Context, password, command string) (string, error) {
			return console.Run(ctx, "minecraft:25575", password, command)
		},
		data: "/data", store: "/backups", hostStore: "/host/backups", exchange: "/exchange",
		hostTerrainStore: "/host/terrain-backups",
	}
}

// newApp builds mcs-guard.
func newApp(out outside) *cli.App {
	return &cli.App{
		Name:    "mcs-guard",
		Version: version,
		Summary: "mcs-guard protects the Minecraft world on the host. It does one job per run.",
		// Doco-CD would count a job with no command as done.
		NeedsCommand: true,
		Commands: []*cli.Command{
			backupCommand(out),
			backupTerrainCommand(out),
			protectCommand(out),
			undoCommand(out),
			statusCommand(out),
			recordCopyCommand(out),
			restoreCommand(out),
		},
	}
}
