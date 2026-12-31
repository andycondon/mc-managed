// Package report is what mcsctl knows about the host at one moment, and what in
// it needs the owner's attention.
package report

import (
	"context"
	"errors"
	"slices"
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

// FailedCopy is a try at an offsite copy that failed.
type FailedCopy struct {
	At  time.Time
	Why string // the whole sentence, which says which copy failed
}

// Report is what is known about the host.
type Report struct {
	Held    bool         // the infra repo holds the game, for a release or an undo
	HeldErr error        // why the infra repo can't say whether it does, or nil when it can
	Job     string       // the job running now, or "" when none is or it isn't known
	Guard   *wire.Status // the newest from mcs-guard, or nil when there has never been one
	New     bool         // Guard was made for this report, not kept from an earlier one
	Err     error        // why the host gave no new Guard, or nil when it did or a job is running
	// TerrainCopy is this Mac's last try at the terrain's offsite copy, when that
	// failed, or nil.
	TerrainCopy *FailedCopy
}

// Fetch asks the host for a report. last is the newest Status kept from before,
// or nil, and stands in when the host gives no new one, or gives last again. A new
// one is given to keep, to be the next last. Held and HeldErr are left for the
// caller, who asks the infra repo.
func Fetch(ctx context.Context, h Host, last *wire.Status, keep func(wire.Status)) Report {
	running, status, err := h.Ask(ctx)
	switch {
	case err != nil:
		return Report{Guard: last, Err: err}
	case running != "":
		return Report{Guard: last, Job: running}
	case last != nil && status.At.Equal(last.At): // not Before: the host's clock may have been set back
		return Report{Guard: last, Err: errors.New("it gave the last one again: check the exchange-folder setting")}
	}
	keep(status)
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
	// TerrainCopyFailed says that this Mac's last try at the terrain's offsite copy
	// failed. mcs-guard can't know that.
	TerrainCopyFailed wire.WarningID = "terrain-copy-failed"
)

// Warnings returns everything that needs the owner's attention: mcsctl's own
// warnings, then mcs-guard's. When the report isn't new they are as old as Guard
// is, but for Held and TerrainCopyFailed. When it isn't known whether the game is held, a game that is
// down is warned of. A release that didn't go through is left out once nothing is left
// to do about it.
func (r Report) Warnings() []wire.Warning {
	var warnings []wire.Warning
	for _, a := range r.Attention() {
		warnings = append(warnings, a.Warning)
	}
	return warnings
}

// own returns the warnings that mcsctl adds.
func (r Report) own() []wire.Warning {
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
	if r.terrainCopyFailed() {
		warnings = append(warnings, wire.Warning{ID: TerrainCopyFailed, Text: r.TerrainCopy.Why})
	}
	return warnings
}

// terrainCopyFailed says whether this Mac's failed try at the terrain's offsite copy
// still stands. It doesn't when the server makes no terrain backups, or its mcs-guard
// is too old to say, nor when another Mac has made the copy since.
func (r Report) terrainCopyFailed() bool {
	if r.TerrainCopy == nil {
		return false
	}
	if r.Guard == nil {
		return true
	}
	terrain := r.Guard.Terrain
	return terrain != nil && (terrain.Copy == nil || !terrain.Copy.At.After(r.TerrainCopy.At))
}

// AllWell says whether nothing needs attention: the host gave no error, the infra
// repo could say whether the game is held, and there is no warning.
func (r Report) AllWell() bool {
	return r.Err == nil && r.HeldErr == nil && len(r.Warnings()) == 0
}

// WarnsFromOldReport says whether some warning is from a Guard that isn't new, and
// so is as old as it. Held comes from the infra repo, and TerrainCopyFailed from this
// Mac, so they never are.
func (r Report) WarnsFromOldReport() bool {
	return r.Guard != nil && !r.New &&
		slices.ContainsFunc(r.Warnings(), func(w wire.Warning) bool { return w.ID != Held && w.ID != TerrainCopyFailed })
}

// GameWords is what to tell a person the game is doing. A state that this mcsctl
// doesn't know is told in its own word.
func GameWords(g wire.GameState) string {
	if g == wire.GameSilent {
		return "not answering"
	}
	return string(g)
}

// Attention is a warning, with what to do about it.
type Attention struct {
	Warning wire.Warning
	Advice  string // a sentence without its full stop, or "" when there is none
}

// Attention returns the report's Warnings, in their order, each with its advice. A
// warning that this mcsctl doesn't know has none.
func (r Report) Attention() []Attention {
	var all []Attention
	for _, warning := range r.own() {
		all = append(all, Attention{Warning: warning, Advice: advice(warning.ID)})
	}
	if r.Guard == nil {
		return all
	}
	// mcs-guard writes one WarningBackupFailed for each of these jobs, in this order,
	// so they pair up by place. With more or fewer warnings than jobs, nothing says
	// which job a warning is of, so each is kept, and none gets advice rather than
	// another job's.
	failed := r.failedJobs()
	var ofAJob int
	for _, warning := range r.Guard.Warnings {
		if warning.ID == wire.WarningBackupFailed {
			ofAJob++
		}
	}
	if ofAJob != len(failed) {
		failed = nil
	}
	for _, warning := range r.Guard.Warnings {
		a := Attention{Warning: warning, Advice: advice(warning.ID)}
		if warning.ID == wire.WarningBackupFailed && len(failed) > 0 {
			kind := failed[0]
			failed = failed[1:]
			if kind == wire.RunProtect && r.releaseIsOver() {
				continue
			}
			a.Advice = job.Advice(r.Guard.LastRun[kind].Failure)
		}
		if warning.ID == wire.WarningTerrainFailed {
			a.Advice = terrainAdvice(r.Guard.Terrain)
		}
		all = append(all, a)
	}
	return all
}

// failedJobs returns the jobs that failed that mcs-guard warns of, in the order of its
// warnings. A protect or undo that only ran before its hold was applied isn't one.
func (r Report) failedJobs() []wire.RunKind {
	var failed []wire.RunKind
	for _, kind := range []wire.RunKind{wire.RunBackup, wire.RunProtect, wire.RunUndo} {
		run, ran := r.Guard.LastRun[kind]
		tooEarly := kind != wire.RunBackup && (run.Failure == wire.FailureNotAsked || run.Failure == wire.FailureRunning)
		if ran && run.Outcome != wire.OutcomeDone && !tooEarly {
			failed = append(failed, kind)
		}
	}
	return failed
}

// releaseIsOver says whether nothing is left to do about a release whose protect refused
// or failed. The game isn't held for it any more, so the current release is back, and a
// backup job that started later was done: it found the store sound, with room in it, and
// a world that it could read after a clean stop. mcs-guard can't say this, since it
// doesn't know whether the game is held.
func (r Report) releaseIsOver() bool {
	protect, backup := r.Guard.LastRun[wire.RunProtect], r.Guard.LastRun[wire.RunBackup]
	return !r.Held && r.HeldErr == nil && backup.Outcome == wire.OutcomeDone && backup.At.After(protect.At)
}

// advice says what to do about a warning, when that doesn't depend on a job.
func advice(id wire.WarningID) string {
	switch id {
	case GameDown, Unhealthy:
		return "A game that is starting shows this for a few minutes. If it stays this way, see " + runbook.CrashingGame
	case Held:
		return "The infra repo's last commits name that command. Before you lift the hold by hand, see " + runbook.StuckHold
	case wire.WarningStoreMissing:
		return "Look for the right store first, such as on a disk that isn't mounted, and never make a new one in its place: see " + runbook.BackupStore
	case wire.WarningBackupOld:
		return "Run `mcsctl backup`, for which the game stops, and put right what it reports"
	case wire.WarningCopyOld:
		return "Run `mcsctl watch` on the Mac that makes the copies: it makes one if it is due, or says why it can't"
	case wire.WarningTerrainStoreMissing:
		return "Look for the right store first, such as on a disk that isn't mounted, and never make a new one in its place: see " + runbook.BackupStore
	case wire.WarningTerrainOld:
		return startTerrain + ", and put right what it reports"
	case wire.WarningTerrainCopyOld:
		return "Run `mcsctl watch` on the Mac that makes the copies: it makes one if it is due, or says why it can't"
	case TerrainCopyFailed:
		return "Put right what it says, then run `mcsctl watch` on the Mac that makes the copies: it tries again if a copy is due"
	}
	return ""
}

// startTerrain says where to read how to run the terrain's job, which no mcsctl
// command does.
const startTerrain = "To run the terrain job, follow \"Start the terrain backup by hand\" in " + runbook.SetupServer

// terrainAdvice says what to do about a terrain backup that failed. It is apart from
// job.Advice, whose store and commands are the world's.
func terrainAdvice(terrain *wire.Terrain) string {
	var failure wire.Failure
	if terrain != nil && terrain.LastRun != nil {
		failure = terrain.LastRun.Failure
	}
	var first string
	switch failure {
	case wire.FailureNotAsked, wire.FailureRunning, wire.FailureOutOfRoom:
		first = job.Advice(failure)
	case wire.FailureNoStore:
		first = "Look for the store first, such as on a disk that isn't mounted, and never make a new one in its place: see " + runbook.BackupStore
	case wire.FailureWrongStore:
		first = "Put the right store back, and change MCS_TERRAIN_STORE_ID, which the terrain job's MCS_STORE_ID repeats, only if you mean to change stores"
	case wire.FailureCutShort:
		first = "Check that the game stays up, and that the compose file doesn't turn ENABLE_RCON off, since Minecraft 26.3 and newer show a finished save only with it on. If it won't stay up, see " + runbook.CrashingGame
	case wire.FailureDamaged:
		first = "Keep its offsite copy as it is, and don't run the terrain job again before you have followed \"The terrain's store is damaged\" in " + runbook.BackupStore
	case wire.FailureNoTerrain:
		first = "Distant Horizons makes these files. Without it, take the backup-terrain service out of the compose file and clear MCS_TERRAIN_STORE_ID, since the terrain's warnings stay on until both are done"
	default:
		first = job.Advice("") // where the host's log says why
	}
	return first + ". " + startTerrain
}
