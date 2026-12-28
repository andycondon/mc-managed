// Package job is what mcsctl knows about a job of mcs-guard's that it ran on the
// host: whether it is over, and how it went.
package job

import (
	"context"
	"errors"
	"time"

	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Host is the machine the game runs on, as whoever runs a job there asks it.
type Host interface {
	// RunJob starts the job of that kind and waits until it is over, however
	// long that takes. A job that refused or failed is not an error. An
	// ErrUnknown means that the job may have run, and nobody can say how it
	// went. Any other error means that it never started.
	RunJob(ctx context.Context, kind wire.RunKind) (Ended, error)
}

// ErrUnknown is in a Host's error when how the job went can't be known. Unknown
// makes such an error.
var ErrUnknown = errors.New("how the job went isn't known")

// Unknown returns an ErrUnknown whose text is only why, since whoever prints it
// says which job, and on which host.
func Unknown(why string) error { return unknownError{why} }

type unknownError struct{ why string }

func (e unknownError) Error() string        { return e.why }
func (e unknownError) Is(target error) bool { return target == ErrUnknown }

// Ended is what the host says once a job is over.
type Ended struct {
	Succeeded bool        // whether Doco-CD says so; it doesn't when mcs-guard never ran, nor when mcs-guard is done but the game can't start again
	Started   time.Time   // when the host took the job on, by its own clock
	Status    wire.Status // from mcs-guard, made after the job was over
}

// Run returns mcs-guard's own record of this run of the job. ok is false when it
// has none, as when mcs-guard couldn't start: its last record is then of an
// earlier run, and says nothing about this one. A run can be done though the job
// didn't succeed.
func (e Ended) Run(kind wire.RunKind) (run wire.Run, ok bool) {
	run, ok = e.Status.LastRun[kind]
	// The record's time may be cut to the second.
	if !ok || run.At.Before(e.Started.Truncate(time.Second)) {
		return wire.Run{}, false
	}
	return run, true
}

// Why says why a job refused or failed, to follow a colon in a message that names
// the host.
func Why(f wire.Failure) string { return What(f) + ". " + Advice(f) }

// What says only what went wrong, for a message that has its own advice.
func What(f wire.Failure) string {
	switch f {
	case wire.FailureNotAsked:
		return "nothing was asked of it"
	case wire.FailureNoStore:
		return "the backup store is missing"
	case wire.FailureWrongStore:
		return "the backup store isn't the expected one"
	case wire.FailureRunning:
		return "the game was still running"
	case wire.FailureCutShort:
		return "the game's last stop was cut short, so the world may be only half saved"
	case wire.FailureUnknown:
		return "it can't tell which Minecraft saved the world"
	case wire.FailureNoWorld:
		return "there is no world"
	case wire.FailureNewer:
		return "a newer Minecraft saved the world"
	case wire.FailureNothingToUndo:
		return "the release to go back to has no protected backup"
	case wire.FailureOutOfRoom:
		return "there isn't enough free disk"
	case wire.FailureDamaged:
		return "the backup store is damaged"
	}
	return "the job's log there says why"
}

// Advice says what to do about a job that refused or failed, in a sentence without its
// full stop. It is for the owner alone: players see mcs-guard's own words, which have none.
func Advice(f wire.Failure) string {
	switch f {
	case wire.FailureNotAsked:
		return "The host may not have applied the commit that asks for it: `sudo docker compose -p doco-cd logs` on the host shows why"
	case wire.FailureNoStore:
		return "Look for the store first, such as on a disk that isn't mounted, and never make a new one in its place: see " + runbook.BackupStore
	case wire.FailureWrongStore:
		return "Put the right store back, and change MCS_STORE_ID only if you mean to change stores: see " + runbook.BackupStore
	case wire.FailureRunning:
		return "The job needs it stopped, and Doco-CD should have done that: `sudo docker compose -p doco-cd logs` on the host shows its log"
	case wire.FailureCutShort:
		return "Once the game is up, look over the world, then run the same command again, which stops the game afresh. If it stopped as it should, check that the compose file doesn't turn ENABLE_RCON off, since Minecraft 26.3 and newer show a finished save only with it on. If the game won't stay up, see " + runbook.CrashingGame
	case wire.FailureUnknown:
		return "The world may be missing or damaged, so keep the game from making a new one: see " + runbook.Restore
	case wire.FailureNoWorld:
		return "Put the world back before the game starts, or it makes a new one in its place: see " + runbook.StuckHold
	case wire.FailureNewer:
		return "Release that version or a newer one, or go back with `mcsctl undo`"
	case wire.FailureNothingToUndo:
		return "Name another release to `mcsctl undo`, or restore a backup: see " + runbook.Restore
	case wire.FailureOutOfRoom:
		return "Free room on the host's disk, such as from set-aside worlds that you no longer need, then run it again"
	case wire.FailureDamaged:
		return "Keep the offsite copy as it is until you know how bad it is: see " + runbook.BackupStore
	case wire.FailureUndoFailed:
		return "`journalctl -n 50 -t mcs-guard` on the host shows it. Keep the game stopped and run the same undo again. If that fails too, see " + runbook.StuckHold
	}
	return "`journalctl -n 50 -t mcs-guard` on the host shows it"
}
