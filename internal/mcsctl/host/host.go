// Package host is mcsctl's handle on the machine the game runs on. Everything
// about ssh, Doco-CD and the exchange folder stays in here.
//
// It runs only curl, cat, printf and mv on the host, never Docker, so the login it uses
// needs no access to Docker. Its errors never have the host's ssh name, nor what ssh
// printed, which may have it: messages call the host by its display name.
package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/exchangefile"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Host reaches the machine over ssh. It is a report.Host, a job.Host and an offsite.Host.
type Host struct {
	Runner         run.Runner    // runs ssh
	SSHName        string        // what ssh calls the machine
	Stack          string        // the game's stack, as Doco-CD names it
	ExchangeFolder string        // the folder that mcs-guard and mcsctl leave each other files in
	APIPort        string        // the port of Doco-CD's API, on the machine's loopback
	APIKey         string        // a secret; it goes only to curl's input
	Pause          time.Duration // how long RunJob waits before it asks again how a job is
}

// statusJob is the job that writes a new Status.
const statusJob = "status"

// How long each step may take. A status job takes a second or so, up to four
// when the game doesn't answer, unless another job started just before it.
const (
	connectLimit = 10 * time.Second
	listLimit    = 10 * time.Second
	statusLimit  = 30 * time.Second
	spare        = 5 * time.Second // what ssh gets on top, so that curl's own limit ends first
)

// errSlow is the error for an answer from Doco-CD that didn't come in time.
var errSlow = errors.New("no answer in time")

// errBusy is Ask's error when the status job had to wait for something that isn't
// in the list of jobs, as a deploy isn't.
var errBusy = fmt.Errorf("its status job didn't end within %s: Doco-CD may be busy with a deploy, so try again in a few minutes", statusLimit)

// codeError is the error for an answer from Doco-CD with an HTTP code that isn't
// the one for a good answer.
type codeError struct{ code, text string }

func (e codeError) Error() string { return e.text }

// Ask returns the job running on the host, or runs the status job and returns
// the new Status when no job is running.
func (h Host) Ask(ctx context.Context) (string, wire.Status, error) {
	job, err := h.running(ctx)
	if err != nil || job != "" {
		return job, wire.Status{}, err
	}
	err = h.runStatus(ctx)
	if errors.Is(err, errSlow) {
		// Doco-CD runs one thing on a stack at a time. When a job started since,
		// show that one.
		if job, listErr := h.running(ctx); listErr != nil || job != "" {
			return job, wire.Status{}, listErr
		}
		err = errBusy
	}
	if err != nil {
		return "", wire.Status{}, err
	}
	status, err := h.readStatus(ctx)
	return "", status, err
}

// running returns the stack's job that is running now, by its service's name, or
// "". A status job doesn't count: it is over in a moment and stops nothing.
func (h Host) running(ctx context.Context) (string, error) {
	code, body, err := h.ask(ctx, "GET", "/v1/api/jobs?stack="+h.Stack)
	if err != nil {
		return "", err
	}
	if code != "200" {
		return "", codeError{code, fmt.Sprintf("Doco-CD on it wouldn't list its jobs (HTTP %s): its log says why, and `sudo docker compose -p doco-cd logs` there shows it", code)}
	}
	var list struct {
		Content []struct {
			Name   string `json:"name"` // the container's name, <stack>-<service>-1
			Status string `json:"status"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return "", errors.New("Doco-CD's list of jobs can't be read: check the api-port setting")
	}
	for _, job := range list.Content {
		name := strings.TrimSuffix(strings.TrimPrefix(job.Name, h.Stack+"-"), "-1")
		if job.Status == "running" && name != statusJob {
			return name, nil
		}
	}
	return "", nil
}

// runStatus runs the status job and waits for it to end. It returns errSlow when
// that takes longer than statusLimit.
func (h Host) runStatus(ctx context.Context) error {
	code, _, err := h.api(ctx, "POST", "/v1/api/job/"+h.Stack+"-"+statusJob+"-1/run?wait=true", statusLimit)
	switch {
	case err != nil:
		return err
	case code == "404":
		return errors.New("Doco-CD on it has no status job for the game's stack: check the stack setting")
	case code != "200":
		return codeError{code, fmt.Sprintf("its status job failed (HTTP %s): the job's log says why, and `journalctl -n 50 -t mcs-guard` there shows it", code)}
	}
	return nil
}

// readStatus reads the Status that the status job left in the exchange folder.
func (h Host) readStatus(ctx context.Context) (wire.Status, error) {
	got, err := h.remote(ctx, listLimit, "cat "+quote(path.Join(h.ExchangeFolder, exchangefile.Status)), "")
	if err != nil {
		return wire.Status{}, err
	}
	if got.ExitCode != 0 {
		return wire.Status{}, errors.New("its exchange folder has no report that this login can read: check the exchange-folder setting")
	}
	var status wire.Status
	if err := versioned.Decode(got.Stdout, wire.StatusFormat, &status); err != nil {
		return wire.Status{}, fmt.Errorf("its report can't be read: %w", err)
	}
	return status, nil
}

// ask is api for a question that Doco-CD answers at once. No answer in time means
// that it can't be reached.
func (h Host) ask(ctx context.Context, method, target string) (code string, body []byte, err error) {
	code, body, err = h.api(ctx, method, target, listLimit)
	if errors.Is(err, errSlow) {
		return "", nil, report.Unreached("Doco-CD on it didn't answer in time: check that it is running, and its log, which `sudo docker compose -p doco-cd logs` there shows")
	}
	return code, body, err
}

// api calls Doco-CD's API with curl on the host, and returns the HTTP code and
// the body. The key goes in on curl's input, so that the host's list of
// processes never shows it.
func (h Host) api(ctx context.Context, method, target string, limit time.Duration) (code string, body []byte, err error) {
	script := fmt.Sprintf(`curl -sS -X %s --max-time %d -H @- -w '\n%%{http_code}' %s`,
		method, int(limit.Seconds()), quote("http://127.0.0.1:"+h.APIPort+target))
	got, err := h.remote(ctx, limit, script, "x-api-key: "+h.APIKey+"\n")
	if err != nil {
		return "", nil, err
	}
	switch got.ExitCode {
	case 0:
	case 28: // curl's own time limit
		return "", nil, errSlow
	case 127: // the shell found no such program
		return "", nil, errors.New("it has no curl, which mcsctl needs there: install it on the host")
	default:
		return "", nil, report.Unreached("Doco-CD on it doesn't answer: check that it is running, and the api-port setting")
	}
	i := strings.LastIndexByte(string(got.Stdout), '\n')
	if i < 0 {
		return "", nil, errors.New("Doco-CD's answer can't be read: check the api-port setting")
	}
	code, body = string(got.Stdout[i+1:]), got.Stdout[:i]
	if code == "401" || code == "403" {
		return "", nil, fmt.Errorf("Doco-CD on it refused the API key (HTTP %s): put one with the write role in mcsctl's doco-cd-api-key file", code)
	}
	return code, body, nil
}

// remote runs script on the host, giving it stdin. limit is how long the script
// itself may take.
func (h Host) remote(ctx context.Context, limit time.Duration, script, stdin string) (run.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, connectLimit+limit+spare)
	defer cancel()
	got, err := h.Runner.Run(ctx, run.Command{
		Name: "ssh",
		Args: []string{
			"-o", "BatchMode=yes", // never ask for a password
			"-o", fmt.Sprintf("ConnectTimeout=%d", int(connectLimit.Seconds())),
			h.SSHName, script,
		},
		Stdin: stdin,
	})
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return run.Result{}, report.Unreached("ssh to it was stopped, since it took too long: check that it is on, and the ssh-name setting")
	case err != nil:
		return run.Result{}, report.Unreached(fmt.Sprintf("%v: check that ssh is installed on this machine", err))
	case got.ExitCode == 255: // ssh's own failure, not the script's
		return run.Result{}, report.Unreached("ssh can't connect or log in: check that it is on, and that ssh to the name in the ssh-name setting logs in without asking for anything")
	}
	return got, nil
}

// quote makes s one word for the host's shell.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
