// Package updatefirst is the update before a start: whether a start of the game
// brings mcplay to the newest release first, what a failure of that does, and
// whether the new version does the start.
package updatefirst

import (
	"context"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/selfupdate"
)

// Updater does the update before a start, and tells of it.
type Updater struct {
	Releases    selfupdate.Site
	Running     func() (selfupdate.Copy, error) // the copy that is running
	JustUpdated bool                            // an update has just started this process
	LookLimit   time.Duration                   // how long to look for a new version
	UpdateLimit time.Duration                   // how long to download one
	Restart     func(program string) error      // goes on in the program at that path; it returns nil only when that did the whole start
	Say         func(line string)               // tells the player, on stdout
	Note        func(text string)               // tells of something on the way that is no warning
	Warn        func(text string)
}

// Do brings mcplay to the newest release before a start, and goes on in the new
// version. It reports whether the new version has done the start. No failure here
// stops the start, which then goes on in the version that is running. A copy
// built by hand, or one that an update just started, is left alone, without a
// word.
func (u Updater) Do(ctx context.Context) (tookOver bool) {
	if u.JustUpdated {
		return false
	}
	running, err := u.Running()
	if err != nil {
		u.warnNotUpdated(err)
		return false
	}
	if !running.Released {
		return false
	}
	looking, stopLooking := context.WithTimeout(ctx, u.LookLimit)
	defer stopLooking()
	newest, err := u.Releases.Newest(looking)
	if err != nil {
		u.Note(fmt.Sprintf("couldn't look for a new version of mcplay, so this start goes on with %s; `mcplay update` says why", running.Version))
		return false
	}
	if newest.Version == running.Version {
		return false
	}
	u.Note("downloading mcplay " + newest.Version)
	updating, stopUpdating := context.WithTimeout(ctx, u.UpdateLimit)
	defer stopUpdating()
	if err := u.Releases.Install(updating, running, newest); err != nil {
		u.warnNotUpdated(err)
		return false
	}
	u.Say(fmt.Sprintf("mcplay updated itself from %s to %s.", running.Version, newest.Version))
	if err := u.Restart(running.Path); err != nil {
		u.Warn(fmt.Sprintf("the new mcplay couldn't be started, so this start goes on with %s: %v", running.Version, err))
		return false
	}
	return true
}

// warnNotUpdated warns that the start left mcplay as it was.
func (u Updater) warnNotUpdated(err error) {
	u.Warn(selfupdate.NotUpdated("mcplay", err).Error())
}
