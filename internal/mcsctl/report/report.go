// Package report is what mcsctl knows about the host at one moment, and what in
// it needs the owner's attention.
package report

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Host is the machine the game runs on, as a report asks about it.
type Host interface {
	// Ask returns the job running on the host. When none is, job is "" and
	// status is a new one from mcs-guard. It doesn't wait for a running job.
	Ask(ctx context.Context) (job string, status wire.Status, err error)
}

// ErrUnreached is in a Host's error when the host, or Doco-CD on it, doesn't
// answer. Unreached makes such an error.
var ErrUnreached = errors.New("the host can't be reached")

// Unreached returns an ErrUnreached whose text is only why, since whoever prints
// it says which host.
func Unreached(why string) error { return unreachedError{why} }

type unreachedError struct{ why string }

func (e unreachedError) Error() string        { return e.why }
func (e unreachedError) Is(target error) bool { return target == ErrUnreached }

// Report is what is known about the host.
type Report struct {
	Held    bool         // the infra repo holds the game, for a release or an undo
	HeldErr error        // why the infra repo can't say whether it does, or nil when it can
	Job     string       // the job running now, or "" when none is or it isn't known
	Guard   *wire.Status // the newest from mcs-guard, or nil when there has never been one
	New     bool         // Guard was made for this report, not kept from an earlier one
	Err     error        // why the host gave no new Guard, or nil when it did or a job is running
}

// Fetch asks the host for a report. last is the newest Status kept from before,
// or nil, and stands in when the host gives no new one, or gives last again. Held
// and HeldErr are left for the caller, who asks the infra repo.
func Fetch(ctx context.Context, h Host, last *wire.Status) Report {
	running, status, err := h.Ask(ctx)
	switch {
	case err != nil:
		return Report{Guard: last, Err: err}
	case running != "":
		return Report{Guard: last, Job: running}
	case last != nil && status.At.Equal(last.At): // not Before: the host's clock may have been set back
		return Report{Guard: last, Err: errors.New("it gave the last one again: check the exchange-folder setting")}
	}
	return Report{Guard: &status, New: true}
}

// LastTrim returns when the host last trimmed its store, or zero when that isn't known.
// The backup job trims it last, so that is when the last one ended, if it ended well.
func (r Report) LastTrim() time.Time {
	if r.Guard == nil {
		return time.Time{}
	}
	if last := r.Guard.LastRun[wire.RunBackup]; last.Outcome == wire.OutcomeDone {
		return last.At
	}
	return time.Time{}
}

// The warnings mcsctl adds to mcs-guard's. They never cross between the two.
const (
	GameDown  wire.WarningID = "game-down" // the game is down, and nothing meant it to be
	Unhealthy wire.WarningID = "unhealthy" // the game holds its world, and doesn't answer
	Held      wire.WarningID = "held"      // a release or undo didn't finish
)

// Warnings returns everything that needs the owner's attention: mcsctl's own
// warnings, then mcs-guard's. When the report isn't new they are as old as Guard
// is, but for Held. When it isn't known whether the game is held, a game that is
// down is warned of.
func (r Report) Warnings() []wire.Warning {
	var warnings []wire.Warning
	if r.Guard != nil {
		switch {
		case r.Guard.Game == wire.GameDown && !r.Held && r.Job == "":
			text := "the game is down"
			if r.Guard.World.LastStop == wire.StopCut {
				text += ", and its last stop was cut short, as after a crash"
			}
			warnings = append(warnings, wire.Warning{ID: GameDown, Text: text})
		case r.Guard.Game == wire.GameSilent:
			warnings = append(warnings, wire.Warning{ID: Unhealthy, Text: "the game is still starting, or stuck: it has its world open, and doesn't answer"})
		}
	}
	if r.Held && r.Job == "" {
		warnings = append(warnings, wire.Warning{ID: Held, Text: "the game is held: a release or undo is going on, or didn't finish. If none is going on, run the same command again to finish it"})
	}
	if r.Guard != nil {
		warnings = append(warnings, r.Guard.Warnings...)
	}
	return warnings
}

// Advice says what to do about one of the report's Warnings, in a sentence without its
// full stop, or "" for a warning that this mcsctl doesn't know.
func (r Report) Advice(w wire.Warning) string {
	switch w.ID {
	case GameDown, Unhealthy:
		return "A game that is starting shows this for a few minutes. If it stays this way, see " + runbook.CrashingGame
	case Held:
		return "The infra repo's last commits name that command. Before you lift the hold by hand, see " + runbook.StuckHold
	case wire.WarningBackupFailed:
		for kind, run := range r.Guard.LastRun {
			if strings.HasPrefix(w.Text, "the last "+string(kind)+" failed") {
				return job.Advice(run.Failure)
			}
		}
	case wire.WarningStoreMissing:
		return "Look for the right store first, such as on a disk that isn't mounted, and never make a new one in its place: see " + runbook.BackupStore
	case wire.WarningBackupOld:
		return "Run `mcsctl backup`, for which the game stops, and put right what it reports"
	case wire.WarningCopyOld:
		return "Run `mcsctl watch` on the Mac that makes the copies: it makes one if it is due, or says why it can't"
	}
	return ""
}
