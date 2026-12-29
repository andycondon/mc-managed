package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcsctl/updatefirst"
	"github.com/andycondon/mc-managed/internal/selfupdate"
	"github.com/andycondon/mc-managed/internal/versioned"
)

// updateCommand brings this copy of mcsctl to the newest release. It reads no
// settings.
func updateCommand(out outside) *cli.Command {
	return &cli.Command{
		Name:    "update",
		Summary: "bring mcsctl to the newest version",
		Setup: func(*flag.FlagSet) cli.Action {
			return func(env *cli.Env, _ []string) error {
				running, err := out.self()
				if err != nil {
					return selfupdate.NotUpdated("mcsctl", err)
				}
				newest, err := out.releases.Update(context.Background(), running)
				if err != nil {
					return selfupdate.NotUpdated("mcsctl", err)
				}
				_, err = fmt.Fprintln(env.Stdout, selfupdate.Went(running, newest))
				return err
			}
		},
	}
}

// lastUpdateFormat is the format of the record of the last update.
const lastUpdateFormat = 1

// lastUpdate is the form on disk of the record of the last update that watch made,
// an updatefirst.Update, which status tells of.
type lastUpdate struct {
	From string    `json:"from"`
	To   string    `json:"to"`
	At   time.Time `json:"at"`
}

// updateFirst brings mcsctl to the newest release, for the hourly job, as
// updatefirst.Updater does.
func updateFirst(ctx context.Context, env *cli.Env, out outside) {
	updatefirst.Updater{
		Releases: out.releases,
		Running:  out.self,
		Now:      out.now,
		When:     func(t time.Time) string { return when(t, out.zone) },
		Keep: func(update updatefirst.Update) error {
			places, err := out.places()
			if err != nil {
				return err
			}
			return writeLastUpdate(places.LastUpdate, lastUpdate(update))
		},
		Say:  func(line string) { fmt.Fprintln(env.Stdout, line) },
		Warn: func(text string) { env.Warnf("%s", text) },
	}.Do(ctx)
}

// readLastUpdate returns what writeLastUpdate kept, or nil when there is none.
func readLastUpdate(path string) (*lastUpdate, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var update lastUpdate
	if err := versioned.Decode(data, lastUpdateFormat, &update); err != nil {
		return nil, err
	}
	return &update, nil
}

func writeLastUpdate(path string, update lastUpdate) error {
	data, err := versioned.Encode(lastUpdateFormat, update)
	if err != nil {
		return err
	}
	return atomicfile.Replace(path, data)
}
