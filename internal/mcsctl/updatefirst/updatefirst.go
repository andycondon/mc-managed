// Package updatefirst decides the update that the hourly job of mcsctl makes
// before its own work: whether to look for a new version, what a failure does,
// and which update status tells of. No failure stops the job.
package updatefirst

import (
	"context"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/selfupdate"
)

// Update is an update that the hourly job made. The versions are as the releases
// name them.
type Update struct {
	From, To string
	At       time.Time
}

// Line is what watch and status say of the update, with no line end. when gives a
// time as messages show it.
func (u Update) Line(when func(time.Time) string) string {
	return fmt.Sprintf("mcsctl updated itself from %s to %s at %s.", u.From, u.To, when(u.At))
}

// Brought says whether the update brought the version that is running.
func (u Update) Brought(running selfupdate.Copy) bool {
	return running.Version == u.To
}

// Updater brings mcsctl to the newest release before the hourly job's own work.
type Updater struct {
	Releases selfupdate.Site
	Running  func() (selfupdate.Copy, error) // the copy that is running
	Now      func() time.Time
	When     func(time.Time) string // a time as messages show it
	Keep     func(Update) error     // keeps the update for status to tell of
	Say      func(line string)      // tells the owner of an update
	Warn     func(text string)
}

// Do updates the copy that is running. It returns nothing, so that no failure here
// stops the job or changes how it exits. The run goes on as the version it started
// with. A copy built by hand is left alone, without a word.
func (u Updater) Do(ctx context.Context) {
	running, err := u.Running()
	if err != nil {
		u.warnNotUpdated(err)
		return
	}
	if !running.Released {
		return
	}
	newest, err := u.Releases.Update(ctx, running)
	if err != nil {
		u.warnNotUpdated(err)
		return
	}
	if newest == running.Version {
		return
	}
	update := Update{From: running.Version, To: newest, At: u.Now()}
	u.Say(update.Line(u.When))
	if err := u.Keep(update); err != nil {
		u.Warn(fmt.Sprintf("the update is in place, but it wasn't kept for status to tell of: %v", err))
	}
}

// warnNotUpdated warns that mcsctl is as it was.
func (u Updater) warnNotUpdated(err error) {
	u.Warn(selfupdate.NotUpdated("mcsctl", err).Error())
}
