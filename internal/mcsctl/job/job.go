// Package job is what mcsctl knows about a job of mcs-guard's that it ran on the
// host: whether it is over, and how it went.
package job

import (
	"context"
	"errors"
	"time"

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
func Why(f wire.Failure) string {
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
