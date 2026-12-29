package hold

import (
	"errors"
	"fmt"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
)

// UndoFacts is what an undo is decided from, when the owner asks for one. The
// caller has already refused it while a release is unfinished, or an undo other
// than the one named, so Plan doesn't check that again.
type UndoFacts struct {
	Named      string            // the release the owner named, or ""
	Unfinished Unfinished        // the undo that has the game held, or zero
	History    []release.Release // every release that was committed, the oldest first
	Current    release.Release   // what the infra repo pins now
	CurrentErr error             // why Current can't be read, or nil
	Report     report.Report     // the newest report
	HostName   string            // what to call the host
}

// UndoPlan is an undo to do: one that didn't finish, or a new one.
type UndoPlan struct {
	Undo     release.Undo // only To is set when it finishes one
	Finishes bool         // whether it finishes an undo that had its yes

	id      string // the ID of the undo it finishes, or "" for a new one
	current release.Release
	history []release.Release
}

// Plan returns the unfinished undo when there is one, and otherwise a new one,
// which the owner has yet to say yes to. When the unfinished one can't go on, it
// returns why, and never plans a new one in its place. With none unfinished, it
// returns why a new one can't be planned.
func (f UndoFacts) Plan() (UndoPlan, error) {
	plan := UndoPlan{current: f.Current, history: f.History}
	if f.Unfinished.UndoID != "" {
		// It needs no report and no backup, since the undo may be done already.
		to := f.Unfinished.Command.To
		old, err := release.Committed(f.History, to)
		if err != nil {
			return UndoPlan{}, fmt.Errorf("%w\nThe game stays held. Once they are in that history, run `mcsctl undo %s` again to finish it", err, to)
		}
		if f.CurrentErr != nil {
			return UndoPlan{}, fmt.Errorf("%w\nThe game stays held. Once that is put right, run `mcsctl undo %s` again to finish it", f.CurrentErr, to)
		}
		plan.Undo, plan.Finishes, plan.id = release.Undo{To: old}, true, f.Unfinished.UndoID
		return plan, nil
	}
	if f.CurrentErr != nil {
		return UndoPlan{}, f.CurrentErr
	}
	if f.Report.Guard == nil {
		return UndoPlan{}, fmt.Errorf("it isn't known which backups there are, so nothing was changed: run it again once %s gives a new report", f.HostName)
	}
	undo, err := release.PlanUndo(f.History, f.Current.ID, f.Report.Guard.Snapshots, f.Named)
	if errors.Is(err, release.ErrNoBackup) {
		return UndoPlan{}, fmt.Errorf("nothing was changed: %w\n`mcsctl release <minecraft-version>` changes what runs without going back", err)
	}
	if err != nil {
		return UndoPlan{}, fmt.Errorf("nothing was changed: %w", err)
	}
	plan.Undo = undo
	return plan, nil
}

// Work is the work of the undo. An undo that it finishes keeps its ID, and a new
// one gets its ID from now, in the zone that now has.
func (p UndoPlan) Work(now time.Time) Work {
	id := p.id
	if !p.Finishes {
		id = newUndoID(now)
	}
	return UndoWork(id, p.Undo.To, p.current, p.history)
}

// newUndoID returns the ID of an undo made now. It has the seconds, since mcs-guard
// does nothing for an undo whose ID it has done.
func newUndoID(now time.Time) string { return "undo-" + now.Format("20060102-150405") }
