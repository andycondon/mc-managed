package offsite

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Run is one offsite run, from asking whether a copy is due until the host has its date.
type Run struct {
	Copier   Copier
	Interval time.Duration // the age of the newest offsite backup at which a copy is due
	Host     Host
	HostName string                 // what messages call the host
	Now      func() time.Time       // in the owner's time zone
	When     func(time.Time) string // a time as messages show it
	Say      func(line string)      // tells the owner how it goes
	Warn     func(text string)      // warns the owner
}

// Do makes a copy when one is due, and tells the host. A copy that is not due, or that
// has to wait for the next run, is no error, and the host is told nothing. Nor is it one
// that players can't be told of yet, which is only warned of.
func (r Run) Do(ctx context.Context) error {
	due, newest, err := r.Copier.Due(ctx, r.Now(), r.Interval)
	if err != nil {
		return fmt.Errorf("the offsite copy failed: %w", err)
	}
	if !due {
		r.Say(fmt.Sprintf("No offsite copy is due. The newest backup in the offsite store was made at %s.", r.When(newest)))
		return nil
	}
	r.Say(fmt.Sprintf("Copying the backups on %s to the offsite store. This can take a while.", r.HostName))
	made, err := r.Copier.Copy(ctx)
	var waiting *Waiting
	switch {
	case errors.As(err, &waiting):
		r.Say(fmt.Sprintf("Nothing was copied, since %v. mcsctl will try again at its next run.", waiting))
		return nil
	case err != nil:
		return fmt.Errorf("the offsite copy failed: %w", err)
	}
	r.Say(fmt.Sprintf("The offsite copy is made, with %d more in the offsite store. The newest backup there was made at %s.", made.Added, r.When(made.Newest)))
	// Before the host is told, so that it shows even when that fails.
	if made.Lost != 0 {
		r.Warn(fmt.Sprintf("nothing was taken away from the offsite store since the host's store has lost %d of the backups that should still be in it. Find out why soon, since a later copy trims them once they are old enough: see %s", made.Lost, runbook.BackupStore))
	}

	// Now is asked again, as the copy can take long, and the join message shows the date
	// as it is written.
	err = r.Host.RecordCopy(ctx, wire.Copied{At: r.Now(), BackupAt: made.Newest})
	var notTold *NotTold
	switch {
	case errors.As(err, &notTold):
		r.Warn(fmt.Sprintf("players on %s see the new copy's date only after its next backup: %v", r.HostName, notTold))
	case err != nil:
		return fmt.Errorf("the offsite copy is made, but its date couldn't be left on %s, which shows the older date until the next copy: %w", r.HostName, err)
	}
	return nil
}
