// Package reporttest has what tests need in place of a real host: a fake
// report.Host, and the contract that the fake and the real one both keep.
package reporttest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Host is a fake report.Host, set to how the host is. Err comes before Job, and
// Job before Status.
type Host struct {
	Job    string      // the job running on it, or ""
	Status wire.Status // what mcs-guard would answer
	Err    error       // why it gives no answer, or nil
}

// Ask is report.Host's.
func (h *Host) Ask(context.Context) (string, wire.Status, error) {
	switch {
	case h.Err != nil:
		return "", wire.Status{}, h.Err
	case h.Job != "":
		return h.Job, wire.Status{}, nil
	}
	return "", h.Status, nil
}

// TestHost checks that a report.Host keeps its contract. in returns the Host to
// check, on a host that is as the fake says.
func TestHost(t *testing.T, in func(t *testing.T, is Host) report.Host) {
	status := wire.Status{At: time.Date(2026, 12, 22, 21, 15, 0, 0, time.UTC), Game: wire.GameUp}
	t.Run("no job is running", func(t *testing.T) {
		job, got, err := in(t, Host{Status: status}).Ask(t.Context())
		if err != nil || job != "" || !got.At.Equal(status.At) || got.Game != status.Game {
			t.Errorf("got job %q, %+v, %v, want the new status", job, got, err)
		}
	})
	t.Run("a job is running", func(t *testing.T) {
		job, got, err := in(t, Host{Job: "backup", Status: status}).Ask(t.Context())
		if err != nil || job != "backup" || !got.At.IsZero() {
			t.Errorf("got job %q, %+v, %v, want the backup job and no status", job, got, err)
		}
	})
	t.Run("it can't be reached", func(t *testing.T) {
		job, got, err := in(t, Host{Status: status, Err: report.Unreached("it is off")}).Ask(t.Context())
		if !errors.Is(err, report.ErrUnreached) || job != "" || !got.At.IsZero() {
			t.Errorf("got job %q, %+v, %v, want only an ErrUnreached", job, got, err)
		}
	})
}
