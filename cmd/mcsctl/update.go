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

// lastUpdate is the record of the last update that watch made, which status tells
// of. The versions are as the releases name them.
type lastUpdate struct {
	From string    `json:"from"`
	To   string    `json:"to"`
	At   time.Time `json:"at"`
}

// line is what watch and status say of the update, with no line end.
func (u lastUpdate) line(zone *time.Location) string {
	return fmt.Sprintf("mcsctl updated itself from %s to %s at %s.", u.From, u.To, when(u.At, zone))
}

// updateFirst brings mcsctl to the newest release, for the hourly job. It returns
// nothing, so that no failure here stops the job or changes how it exits. The run
// goes on as the version it started with. A copy built by hand is left alone,
// without a word.
func updateFirst(ctx context.Context, env *cli.Env, out outside) {
	running, err := out.self()
	if err != nil {
		warnNotUpdated(env, err)
		return
	}
	if !running.Released {
		return
	}
	newest, err := out.releases.Update(ctx, running)
	if err != nil {
		warnNotUpdated(env, err)
		return
	}
	if newest == running.Version {
		return
	}
	update := lastUpdate{From: running.Version, To: newest, At: out.now()}
	fmt.Fprintln(env.Stdout, update.line(out.zone))
	places, err := out.places()
	if err == nil {
		err = writeLastUpdate(places.LastUpdate, update)
	}
	if err != nil {
		env.Warnf("the update is in place, but it wasn't kept for status to tell of: %v", err)
	}
}

// warnNotUpdated warns that the hourly job left mcsctl as it was.
func warnNotUpdated(env *cli.Env, err error) {
	failed := selfupdate.NotUpdated("mcsctl", err)
	env.Warnf("%v", failed)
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
