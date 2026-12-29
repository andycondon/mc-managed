package hold

import (
	"errors"
	"fmt"

	"github.com/andycondon/mc-managed/internal/mcsctl/report"
)

// Whether a command may act on the host now is asked in two steps, Reached and then
// MayAct, because the command tells the owner what needs attention between them:
// nothing is told of a host that can't be reached, and the warnings come before the
// other refusals.

// Reached returns nil unless the host, called hostName, can't be reached, as the
// report now says. It is for every command that does something on the host. Another
// error from the host stops nothing here, and neither does a job that is running.
func Reached(now report.Report, hostName string) error {
	if errors.Is(now.Err, report.ErrUnreached) {
		return fmt.Errorf("mcsctl can't reach %s, so nothing was changed: %w", hostName, now.Err)
	}
	return nil
}

// MayAct returns nil when c may go on, as a command that must not come between a
// hold and its end. c is what the owner ran, and the zero Command for a backup, which
// finishes no release or undo. unfinished is what has the game held, zero when nothing
// does or the owner held it by hand, and unfinishedErr is why that can't be read.
// It refuses when it can't be told what is unfinished, and when c doesn't finish
// what is.
func (c Command) MayAct(now report.Report, unfinished Unfinished, unfinishedErr error) error {
	cannotTell := now.HeldErr
	if cannotTell == nil {
		cannotTell = unfinishedErr
	}
	switch {
	case cannotTell != nil:
		return fmt.Errorf("mcsctl can't tell whether a release or undo is unfinished, so nothing was changed: %w", cannotTell)
	case unfinished != Unfinished{} && !c.Finishes(unfinished.Command):
		return fmt.Errorf("`%s` is unfinished and has the game held, so nothing was changed: run it again to finish it", unfinished.Command)
	}
	return nil
}
