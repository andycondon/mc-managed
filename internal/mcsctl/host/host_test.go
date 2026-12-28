package host_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/host"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/mcsctl/report/reporttest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

const key = "s3cret-key"

// The scripts a Host runs on the host, in full.
const (
	list  = `curl -sS -X GET --max-time 10 -H @- -w '\n%{http_code}' 'http://127.0.0.1:8080/v1/api/jobs?stack=mc'`
	start = `curl -sS -X POST --max-time 30 -H @- -w '\n%{http_code}' 'http://127.0.0.1:8080/v1/api/job/mc-status-1/run?wait=true'`
	read  = `cat '/srv/sam'\''s exchange/status'`
)

// Doco-CD's lists of jobs, as curl prints them with the HTTP code after.
const (
	idle      = `{"content":[{"name":"mc-backup-1","stack":"mc","status":"exited (0)"},{"name":"mc-status-1","stack":"mc","status":"created"}],"job_id":"1"}` + "\n200"
	backingUp = `{"content":[{"name":"mc-status-1","stack":"mc","status":"running"},{"name":"mc-backup-1","stack":"mc","status":"running","last_run":null}],"job_id":"1"}` + "\n200"
	asking    = `{"content":[{"name":"mc-status-1","stack":"mc","status":"running"}],"job_id":"1"}` + "\n200"
)

// answer is what one ssh command gives back.
type answer struct {
	exit   int
	stdout string
	err    error
}

// fakeSSH answers each command with the next answer, and keeps the scripts. It
// checks what every command must have: ssh's options, the key and a time limit.
type fakeSSH struct {
	t       *testing.T
	answers []answer
	scripts []string
}

func (s *fakeSSH) Run(ctx context.Context, c run.Command) (run.Result, error) {
	s.t.Helper()
	if want := []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "block"}; c.Name != "ssh" || len(c.Args) != 6 || !slices.Equal(c.Args[:5], want) {
		s.t.Fatalf("ran %s %q, want ssh %q and a script", c.Name, c.Args, want)
	}
	script := c.Args[5]
	if strings.Contains(script, key) || (strings.HasPrefix(script, "curl ") && c.Stdin != "x-api-key: "+key+"\n") {
		s.t.Errorf("the key should be on curl's input only: script %q, input %q", script, c.Stdin)
	}
	// 10 seconds to connect, the script's own limit, and 5 to spare.
	limit := 25 * time.Second
	if script == start || script == record {
		limit = 45 * time.Second
	}
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > limit {
		s.t.Errorf("%q should have to end within %s", script, limit)
	}
	s.scripts = append(s.scripts, script)
	if len(s.answers) == 0 {
		s.t.Fatalf("no answer left for %q", script)
	}
	next := s.answers[0]
	s.answers = s.answers[1:]
	return run.Result{ExitCode: next.exit, Stdout: []byte(next.stdout), Stderr: []byte("ssh: connect to host block port 22")}, next.err
}

func newHost(ssh *fakeSSH) host.Host {
	return host.Host{Runner: ssh, SSHName: "block", Stack: "mc", ExchangeFolder: "/srv/sam's exchange", APIPort: "8080", APIKey: key}
}

func encoded(t *testing.T, format int, status wire.Status) string {
	t.Helper()
	data, err := versioned.Encode(format, status)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAHostKeepsTheContract(t *testing.T) {
	reporttest.TestHost(t, func(t *testing.T, is reporttest.Host) report.Host {
		answers := []answer{{stdout: idle}, {stdout: "{}\n200"}, {stdout: encoded(t, wire.StatusFormat, is.Status)}}
		switch {
		case is.Err != nil:
			answers = []answer{{exit: 255}}
		case is.Job != "":
			answers = []answer{{stdout: strings.ReplaceAll(backingUp, "backup", is.Job)}}
		}
		return newHost(&fakeSSH{t: t, answers: answers})
	})
}

// The scripts are all that runs on the host. None of them is Docker's.
func TestAskRunsTheStatusJobAndReadsItsAnswer(t *testing.T) {
	want := wire.Status{At: time.Date(2026, 12, 22, 21, 15, 0, 0, time.UTC), Game: wire.GameUp}
	for name, jobs := range map[string]string{
		"no job is running":                  idle,
		"only another status job is running": asking,
		"Doco-CD has no jobs to show":        `{"content":null}` + "\n200",
	} {
		ssh := &fakeSSH{t: t, answers: []answer{{stdout: jobs}, {stdout: "{}\n200"}, {stdout: encoded(t, wire.StatusFormat, want)}}}
		job, got, err := newHost(ssh).Ask(t.Context())
		if err != nil || job != "" || !got.At.Equal(want.At) || got.Game != want.Game {
			t.Errorf("%s: got job %q, %+v, %v", name, job, got, err)
		}
		if !slices.Equal(ssh.scripts, []string{list, start, read}) {
			t.Errorf("%s: ran\n%s", name, strings.Join(ssh.scripts, "\n"))
		}
	}
}

func TestAskDoesNotWaitForARunningJob(t *testing.T) {
	ssh := &fakeSSH{t: t, answers: []answer{{stdout: backingUp}}}
	job, _, err := newHost(ssh).Ask(t.Context())
	if err != nil || job != "backup" || !slices.Equal(ssh.scripts, []string{list}) {
		t.Errorf("got job %q, %v, after\n%s", job, err, strings.Join(ssh.scripts, "\n"))
	}
}

func TestAskFindsAJobThatStartedJustBeforeItsOwn(t *testing.T) {
	ssh := &fakeSSH{t: t, answers: []answer{{stdout: idle}, {exit: 28}, {stdout: backingUp}}}
	job, _, err := newHost(ssh).Ask(t.Context())
	if err != nil || job != "backup" || !slices.Equal(ssh.scripts, []string{list, start, list}) {
		t.Errorf("got job %q, %v, after\n%s", job, err, strings.Join(ssh.scripts, "\n"))
	}
}

func TestAskSaysWhyThereIsNoAnswer(t *testing.T) {
	for name, tt := range map[string]struct {
		answers   []answer
		unreached bool
		want      string
	}{
		"ssh can't run":               {[]answer{{err: errors.New("ssh can't be run")}}, true, "ssh can't be run: check that ssh is installed on this machine"},
		"ssh takes too long":          {[]answer{{err: fmt.Errorf("ssh was stopped: %w", context.DeadlineExceeded)}}, true, "took too long: check that it is on, and the ssh-name setting"},
		"ssh can't connect":           {[]answer{{exit: 255}}, true, "check that it is on, and that ssh to the name in the ssh-name setting logs in"},
		"Doco-CD is down":             {[]answer{{exit: 7}}, true, "Doco-CD on it doesn't answer"},
		"Doco-CD hangs":               {[]answer{{exit: 28}}, true, "Doco-CD on it didn't answer in time"},
		"contact is lost after a job": {[]answer{{stdout: idle}, {stdout: "{}\n200"}, {exit: 255}}, true, "ssh can't connect"},
		"there is no curl":            {[]answer{{exit: 127}}, false, "it has no curl"},
		"the key is wrong":            {[]answer{{stdout: "{}\n401"}}, false, "refused the API key"},
		"the key can only read":       {[]answer{{stdout: idle}, {stdout: "{}\n403"}}, false, "put one with the write role"},
		"the list fails":              {[]answer{{stdout: "{}\n500"}}, false, "wouldn't list its jobs (HTTP 500)"},
		"something else answers":      {[]answer{{stdout: "<html>\n200"}}, false, "check the api-port setting"},
		"there is no status job":      {[]answer{{stdout: idle}, {stdout: "{}\n404"}}, false, "check the stack setting"},
		"the status job fails":        {[]answer{{stdout: idle}, {stdout: "{}\n500"}}, false, "its status job failed (HTTP 500)"},
		"the status job hangs":        {[]answer{{stdout: idle}, {exit: 28}, {stdout: asking}}, false, "didn't end within 30s: Doco-CD may be busy with a deploy"},
		"a deploy holds the job up":   {[]answer{{stdout: idle}, {exit: 28}, {stdout: idle}}, false, "didn't end within 30s: Doco-CD may be busy with a deploy"},
		"there is no report":          {[]answer{{stdout: idle}, {stdout: "{}\n200"}, {exit: 1}}, false, "check the exchange-folder setting"},
		"the report is a newer one":   {[]answer{{stdout: idle}, {stdout: "{}\n200"}, {stdout: encoded(t, wire.StatusFormat+1, wire.Status{})}}, false, "this program needs updating"},
	} {
		job, _, err := newHost(&fakeSSH{t: t, answers: tt.answers}).Ask(t.Context())
		if err == nil || job != "" || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got job %q, error %v, want one with %q", name, job, err, tt.want)
			continue
		}
		if errors.Is(err, report.ErrUnreached) != tt.unreached {
			t.Errorf("%s: %q: want unreached to be %v", name, err, tt.unreached)
		}
		if tt.unreached && !strings.Contains(err.Error(), ": check that ") {
			t.Errorf("%s: %q doesn't say what to check", name, err)
		}
		if strings.Contains(err.Error(), "block") {
			t.Errorf("%s: %q has the host's ssh name", name, err)
		}
	}
}
