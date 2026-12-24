// Package jobtest has what tests need in place of a real host that runs jobs: a
// fake job.Host, and the contract that the fake and the real one both keep.
package jobtest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Host is a fake job.Host, set to how a job on it ends. Err comes before Ended.
type Host struct {
	Ended job.Ended
	Err   error          // why it can't say how the job ended, or nil
	Ran   []wire.RunKind // the jobs it was asked to run
}

// RunJob is job.Host's.
func (h *Host) RunJob(_ context.Context, kind wire.RunKind) (job.Ended, error) {
	h.Ran = append(h.Ran, kind)
	if h.Err != nil {
		return job.Ended{}, h.Err
	}
	return h.Ended, nil
}

// TestHost checks that a job.Host keeps its contract. in returns the Host to
// check, on a host where a backup job ends as the fake says.
func TestHost(t *testing.T, in func(t *testing.T, is Host) job.Host) {
	started := time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)
	for name, outcome := range map[string]wire.Outcome{
		"the job succeeds": wire.OutcomeDone,
		"the job refuses":  wire.OutcomeRefused,
	} {
		t.Run(name, func(t *testing.T) {
			at := started.Add(5 * time.Minute)
			want := job.Ended{
				Succeeded: outcome == wire.OutcomeDone,
				Started:   started,
				Status:    wire.Status{At: at.Add(time.Minute), LastRun: map[wire.RunKind]wire.Run{wire.RunBackup: {At: at, Outcome: outcome}}},
			}
			got, err := in(t, Host{Ended: want}).RunJob(t.Context(), wire.RunBackup)
			if err != nil || got.Succeeded != want.Succeeded || !got.Started.Equal(started) || !got.Status.At.Equal(want.Status.At) {
				t.Errorf("got %+v, %v, want %+v", got, err, want)
			}
			if run, ok := got.Run(wire.RunBackup); !ok || run.Outcome != outcome {
				t.Errorf("got the record %+v, %v, want one that is %s", run, ok, outcome)
			}
		})
	}
	t.Run("nobody can say how it went", func(t *testing.T) {
		got, err := in(t, Host{Err: job.Unknown("it is off")}).RunJob(t.Context(), wire.RunBackup)
		if !errors.Is(err, job.ErrUnknown) || got.Succeeded || !got.Started.IsZero() {
			t.Errorf("got %+v, %v, want only an ErrUnknown", got, err)
		}
	})
}
