package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/wire"
)

// lostAfter is how many times in a row a question may go wrong before contact
// counts as lost. It is a count and not a time, so that a machine that slept
// while it waited still asks again when it wakes.
const lostAfter = 30

// RunJob starts the job and waits until it is over, then has the status job run
// for mcs-guard's record of it. A backup can take a long time, so it asks how the
// job is every Pause, and no one connection has to last. While Doco-CD has
// another job or a deploy on the stack, the job waits its turn.
func (h Host) RunJob(ctx context.Context, kind wire.RunKind) (job.Ended, error) {
	id, err := h.start(ctx, kind)
	if errors.Is(err, report.ErrUnreached) {
		return job.Ended{}, job.Unknown(fmt.Sprintf("the job may not have started: %v", err))
	}
	if err != nil {
		return job.Ended{}, err
	}

	var ended job.Ended
	err = h.keepAsking(ctx, func() (over bool, err error) {
		ended.Succeeded, ended.Started, over, err = h.look(ctx, id)
		return over || errors.Is(err, errNoJob), err
	})
	switch {
	case errors.Is(err, errNoJob):
		return job.Ended{}, fmt.Errorf("Doco-CD on it has no %s job for the game's stack: check the stack setting", kind)
	case errors.Is(err, report.ErrUnreached):
		return job.Ended{}, job.Unknown(fmt.Sprintf("contact was lost while the job ran: %v", err))
	case err != nil:
		return job.Ended{}, job.Unknown(err.Error())
	}

	err = h.keepAsking(ctx, func() (bool, error) {
		running, status, err := h.Ask(ctx)
		var wrong codeError
		failing := errors.As(err, &wrong) && strings.HasPrefix(wrong.code, "5") // as while Doco-CD shuts down
		if running != "" || failing || errors.Is(err, report.ErrUnreached) || errors.Is(err, errBusy) {
			return false, err
		}
		// The report's time may be cut to the second.
		if err == nil && status.At.Before(ended.Started.Truncate(time.Second)) {
			err = errors.New("the one it gave is from before the job: check the exchange-folder setting")
		}
		ended.Status = status
		return true, err
	})
	if err != nil {
		how := "failed"
		if ended.Succeeded {
			how = "succeeded"
		}
		return job.Ended{}, job.Unknown(fmt.Sprintf("Doco-CD on it says that the job %s, but there is no report since: %v", how, err))
	}
	return ended, nil
}

// keepAsking calls ask every Pause until it is done, and returns the error it is
// done with. It gives up after lostAfter errors in a row, with the last of them.
func (h Host) keepAsking(ctx context.Context, ask func() (done bool, err error)) error {
	for failed := 0; ; {
		done, err := ask()
		if done {
			return err
		}
		if err == nil {
			failed = 0
		} else if failed++; failed == lostAfter {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(h.Pause):
		}
	}
}

// start has Doco-CD start the job, and returns the ID it gives this run of it.
// Doco-CD answers before it looks for the job, so look is what finds that there
// is no such job.
func (h Host) start(ctx context.Context, kind wire.RunKind) (id string, err error) {
	code, body, err := h.ask(ctx, "POST", "/v1/api/job/"+h.Stack+"-"+string(kind)+"-1/run?wait=false")
	if err != nil {
		return "", err
	}
	if code != "202" {
		return "", fmt.Errorf("Doco-CD on it wouldn't start the %s job (HTTP %s): its log says why, and `sudo docker compose -p doco-cd logs` there shows it", kind, code)
	}
	var answer struct {
		ID string `json:"job_id"`
	}
	if err := json.Unmarshal(body, &answer); err != nil || answer.ID == "" {
		return "", job.Unknown("Doco-CD on it started the job, but its answer can't be read")
	}
	return answer.ID, nil
}

// errNoJob is look's error when the stack has no job of that name.
var errNoJob = errors.New("there is no such job")

// look asks Doco-CD how one run of a job is. started is when Doco-CD took it on.
func (h Host) look(ctx context.Context, id string) (succeeded bool, started time.Time, over bool, err error) {
	code, body, err := h.ask(ctx, "GET", "/v1/api/run/"+url.PathEscape(id))
	switch {
	case err != nil:
		return false, time.Time{}, false, err
	case code == "404": // after a restart, Doco-CD may take a moment to know the run again
		return false, time.Time{}, false, errors.New("Doco-CD on it no longer knows the job, as after a restart")
	case code != "200":
		return false, time.Time{}, false, fmt.Errorf("Doco-CD on it wouldn't say how the job is (HTTP %s): its log says why, and `sudo docker compose -p doco-cd logs` there shows it", code)
	}
	var answer struct {
		Content struct {
			Status  string    `json:"status"`
			Message string    `json:"message"`
			Created time.Time `json:"created_at"`
		} `json:"content"`
	}
	// Without the time, an older run's record could pass for this one's.
	if err := json.Unmarshal(body, &answer); err != nil || answer.Content.Created.IsZero() {
		return false, time.Time{}, false, errors.New("Doco-CD's answer on how the job is can't be read")
	}
	run := answer.Content
	switch run.Status {
	case "accepted", "running":
		return false, run.Created, false, nil
	case "succeeded":
		return true, run.Created, true, nil
	case "failed":
		if strings.Contains(run.Message, "scheduled job not found") {
			return false, time.Time{}, false, errNoJob
		}
		return false, run.Created, true, nil
	}
	return false, time.Time{}, false, fmt.Errorf("Doco-CD on it says that the job is %q, which mcsctl doesn't know", run.Status)
}
