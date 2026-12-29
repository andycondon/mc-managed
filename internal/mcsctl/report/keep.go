package report

import (
	"context"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/wire"
)

// KeepingHost is a host that gives Keep each new Status that its Host answers
// with, on being asked and after a job.
type KeepingHost struct {
	Host interface {
		Host
		job.Host
	}
	Keep func(wire.Status)
}

// Ask is Host's. It keeps the Status, unless there is none: when a job is running,
// or the host gives no answer.
func (h KeepingHost) Ask(ctx context.Context) (string, wire.Status, error) {
	running, status, err := h.Host.Ask(ctx)
	if err == nil && running == "" {
		h.Keep(status)
	}
	return running, status, err
}

// RunJob is job.Host's. It keeps the Status from after the job, however the job
// ended.
func (h KeepingHost) RunJob(ctx context.Context, kind wire.RunKind) (job.Ended, error) {
	ended, err := h.Host.RunJob(ctx, kind)
	if err == nil {
		h.Keep(ended.Status)
	}
	return ended, err
}
