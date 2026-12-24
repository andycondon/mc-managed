package host_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/job/jobtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// The scripts RunJob runs on the host, in full, besides Ask's.
const (
	startBackup = `curl -sS -X POST --max-time 10 -H @- -w '\n%{http_code}' 'http://127.0.0.1:8080/v1/api/job/mc-backup-1/run?wait=false'`
	lookAtRun   = `curl -sS -X GET --max-time 10 -H @- -w '\n%{http_code}' 'http://127.0.0.1:8080/v1/api/run/run-7'`
)

// began is when Doco-CD takes the job on.
var began = time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)

var (
	accepted = answer{stdout: `{"content":"scheduled job trigger accepted","job_id":"run-7"}` + "\n202"}
	silent   = answer{exit: 255} // ssh gives no connection
)

// runIs is Doco-CD's answer on the run that accepted started.
func runIs(status, message string) answer {
	return answer{stdout: fmt.Sprintf(`{"content":{"job_id":"run-7","trigger":"scheduled_job","status":%q,"message":%q,"created_at":%q},"job_id":"look-1"}`+"\n200",
		status, message, began.Format(time.RFC3339Nano))}
}

// reported is the three answers that Ask needs for a new Status.
func reported(t *testing.T, status wire.Status) []answer {
	t.Helper()
	return []answer{{stdout: idle}, {stdout: "{}\n200"}, {stdout: encoded(t, wire.StatusFormat, status)}}
}

func times(n int, a answer) []answer { return slices.Repeat([]answer{a}, n) }

func TestAHostKeepsTheContractForJobs(t *testing.T) {
	jobtest.TestHost(t, func(t *testing.T, is jobtest.Host) job.Host {
		if is.Err != nil {
			return newHost(&fakeSSH{t: t, answers: []answer{silent}})
		}
		ended := runIs("failed", "exited with status 1")
		if is.Ended.Succeeded {
			ended = runIs("succeeded", "")
		}
		return newHost(&fakeSSH{t: t, answers: slices.Concat([]answer{accepted, ended}, reported(t, is.Ended.Status))})
	})
}

func TestRunJobStartsTheJobAndLooksUntilItIsOver(t *testing.T) {
	ssh := &fakeSSH{t: t, answers: slices.Concat([]answer{accepted, runIs("accepted", ""), runIs("running", ""), runIs("succeeded", "")}, reported(t, wire.Status{At: began}))}
	if _, err := newHost(ssh).RunJob(t.Context(), wire.RunBackup); err != nil {
		t.Error(err)
	}
	if want := []string{startBackup, lookAtRun, lookAtRun, lookAtRun, list, start, read}; !slices.Equal(ssh.scripts, want) {
		t.Errorf("ran\n%s\nwant\n%s", strings.Join(ssh.scripts, "\n"), strings.Join(want, "\n"))
	}
}

func TestRunJobWaitsAsLongAsTheJobTakes(t *testing.T) {
	status := wire.Status{At: began.Add(3 * time.Hour)}
	for name, answers := range map[string][]answer{
		"a long job":                       slices.Concat(times(1000, runIs("running", "")), []answer{runIs("succeeded", "")}),
		"contact comes back twice":         slices.Concat(times(29, silent), []answer{runIs("running", "")}, times(29, silent), []answer{runIs("succeeded", "")}),
		"another job runs after it":        slices.Concat([]answer{runIs("succeeded", "")}, times(100, answer{stdout: backingUp})),
		"a deploy runs after it":           {runIs("succeeded", ""), {stdout: idle}, {exit: 28}, {stdout: idle}},
		"contact is lost once it is over":  {runIs("succeeded", ""), silent, {stdout: idle}, silent},
		"Doco-CD is slow to say how it is": {{exit: 28}, runIs("succeeded", "")},
		"Doco-CD fails once it is over":    {runIs("succeeded", ""), {stdout: "{}\n500"}, {stdout: idle}, {stdout: "{}\n503"}},
	} {
		ssh := &fakeSSH{t: t, answers: slices.Concat([]answer{accepted}, answers, reported(t, status))}
		got, err := newHost(ssh).RunJob(t.Context(), wire.RunBackup)
		if err != nil || !got.Succeeded || !got.Started.Equal(began) || !got.Status.At.Equal(status.At) || len(ssh.answers) != 0 {
			t.Errorf("%s: got %+v, %v, with %d answers left", name, got, err, len(ssh.answers))
		}
	}
}

// Time in the bubble moves only while everything in it waits, so the hours are
// exact and take no time.
func TestRunJobPausesBeforeItAsksAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHost(&fakeSSH{t: t, answers: slices.Concat([]answer{accepted, runIs("running", ""), silent, runIs("succeeded", "")}, reported(t, wire.Status{At: began}))})
		h.Pause = time.Hour
		from := time.Now()
		if _, err := h.RunJob(t.Context(), wire.RunBackup); err != nil {
			t.Error(err)
		}
		if took := time.Since(from); took != 2*time.Hour {
			t.Errorf("it took %s, want 2h: an hour before each time it asks again", took)
		}
	})
}

// The run began at 21:00:00.7, and the report made in that second says 21:00:00.
func TestRunJobTakesAReportWhoseTimeIsCutToTheSecond(t *testing.T) {
	ran := answer{stdout: `{"content":{"status":"succeeded","created_at":"2026-12-22T21:00:00.7Z"}}` + "\n200"}
	ssh := &fakeSSH{t: t, answers: slices.Concat([]answer{accepted, ran}, reported(t, wire.Status{At: began}))}
	if _, err := newHost(ssh).RunJob(t.Context(), wire.RunBackup); err != nil {
		t.Error(err)
	}
}

func TestRunJobSaysWhyThereIsNoResult(t *testing.T) {
	for name, tt := range map[string]struct {
		answers []answer
		unknown bool // the job may have run
		want    string
	}{
		"ssh can't connect":            {[]answer{silent}, true, "the job may not have started: ssh can't connect"},
		"Doco-CD hangs":                {[]answer{{exit: 28}}, true, "the job may not have started: Doco-CD on it didn't answer in time"},
		"the key can only read":        {[]answer{{stdout: "{}\n403"}}, false, "needs one with the write role"},
		"Doco-CD is stopping":          {[]answer{{stdout: "{}\n503"}}, false, "wouldn't start the backup job (HTTP 503)"},
		"the answer has no ID":         {[]answer{{stdout: "{}\n202"}}, true, "started the job, but its answer can't be read"},
		"there is no backup job":       {[]answer{accepted, runIs("failed", "scheduled job not found")}, false, "no backup job for the game's stack: check the stack setting"},
		"contact is lost for good":     {slices.Concat([]answer{accepted, runIs("running", "")}, times(30, silent)), true, "contact was lost while the job ran: ssh can't connect"},
		"Doco-CD restarted":            {slices.Concat([]answer{accepted}, times(30, answer{stdout: "{}\n404"})), true, "no longer knows the job"},
		"Doco-CD can't say":            {slices.Concat([]answer{accepted}, times(30, answer{stdout: "{}\n500"})), true, "wouldn't say how the job is (HTTP 500)"},
		"a word mcsctl doesn't know":   {slices.Concat([]answer{accepted}, times(30, runIs("paused", ""))), true, `the job is "paused"`},
		"contact is lost after it":     {slices.Concat([]answer{accepted, runIs("failed", "")}, times(30, silent)), true, "the job failed, but there is no report since: ssh can't connect"},
		"its status job then fails":    {slices.Concat([]answer{accepted, runIs("succeeded", "")}, slices.Repeat([]answer{{stdout: idle}, {stdout: "{}\n500"}}, 30)), true, "the job succeeded, but there is no report since: its status job failed"},
		"Doco-CD has no list of jobs":  {[]answer{accepted, runIs("succeeded", ""), {stdout: "{}\n404"}}, true, "there is no report since: Doco-CD on it wouldn't list its jobs (HTTP 404)"},
		"the report is an old one":     {slices.Concat([]answer{accepted, runIs("failed", "")}, reported(t, wire.Status{At: began.Add(-time.Second)})), true, "the job failed, but there is no report since: the one it gave is from before the job: check the exchange-folder setting"},
		"the answer has no time":       {slices.Concat([]answer{accepted}, times(30, answer{stdout: `{"content":{"status":"succeeded"}}` + "\n200"})), true, "Doco-CD's answer on how the job is can't be read"},
		"something else answers later": {slices.Concat([]answer{accepted}, times(30, answer{stdout: "<html>\n200"})), true, "can't be read"},
	} {
		ssh := &fakeSSH{t: t, answers: tt.answers}
		got, err := newHost(ssh).RunJob(t.Context(), wire.RunBackup)
		if err == nil || !strings.Contains(err.Error(), tt.want) || got.Succeeded || !got.Started.IsZero() {
			t.Errorf("%s: got %+v, error %v, want only one with %q", name, got, err, tt.want)
			continue
		}
		if errors.Is(err, job.ErrUnknown) != tt.unknown {
			t.Errorf("%s: %q: want ErrUnknown to be %v", name, err, tt.unknown)
		}
		if strings.Contains(err.Error(), "block") || len(ssh.answers) != 0 {
			t.Errorf("%s: %q, with %d answers left; want no ssh name and no answer left", name, err, len(ssh.answers))
		}
	}
}
