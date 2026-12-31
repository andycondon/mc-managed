//go:build slow

package host_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/host"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// localSSH runs each script here instead of on a host, with the real sh and curl.
type localSSH struct{}

func (localSSH) Run(ctx context.Context, c run.Command) (run.Result, error) {
	return run.Exec{}.Run(ctx, run.Command{Name: "sh", Args: []string{"-c", c.Args[len(c.Args)-1]}, Stdin: c.Stdin})
}

func TestTheScriptsWorkWithARealShellAndCurl(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(t.TempDir(), "sam's exchange")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	report := encoded(t, wire.StatusFormat, wire.Status{Game: wire.GameUp})
	api := http.NewServeMux()
	api.HandleFunc("GET /v1/api/jobs", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("stack"); got != "mc" {
			t.Errorf("asked for the jobs of stack %q", got)
		}
		fmt.Fprint(w, `{"content":[{"name":"mc-backup-1","status":"exited (0)"}]}`)
	})
	api.HandleFunc("POST /v1/api/job/mc-status-1/run", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("wait"); got != "true" {
			t.Errorf("ran the job with wait=%q", got)
		}
		if err := os.WriteFile(filepath.Join(folder, "status"), []byte(report), 0o600); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `{"content":"done"}`)
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != key {
			http.Error(w, `{"error":"invalid api key"}`, http.StatusUnauthorized)
			return
		}
		api.ServeHTTP(w, r)
	}))
	defer server.Close()
	address, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}

	h := host.Host{Runner: localSSH{}, SSHName: "block", Stack: "mc", ExchangeFolder: folder, APIPort: address.Port(), APIKey: key}
	if job, status, err := h.Ask(t.Context()); err != nil || job != "" || status.Game != wire.GameUp {
		t.Errorf("got job %q, %+v, %v", job, status, err)
	}
	h.APIKey = "another"
	if _, _, err := h.Ask(t.Context()); err == nil {
		t.Error("a wrong key was taken")
	}
	server.Close()
	if _, _, err := h.Ask(t.Context()); err == nil {
		t.Error("a server that is gone gave an answer")
	}
}

// Doco-CD's part here is as its v0.143.0 has it: a job started with wait=false
// gives the run's ID at once, and the run is then looked up by it.
func TestRunJobWorksWithARealShellAndCurl(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	started := time.Now()
	report := encoded(t, wire.StatusFormat, wire.Status{At: started, LastRun: map[wire.RunKind]wire.Run{wire.RunBackup: {At: started, Outcome: wire.OutcomeDone}}})
	var looks atomic.Int32
	api := http.NewServeMux()
	api.HandleFunc("POST /v1/api/job/mc-backup-1/run", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("wait"); got != "false" {
			t.Errorf("started the job with wait=%q", got)
		}
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprint(w, `{"content":"scheduled job trigger accepted","job_id":"run-7"}`)
	})
	api.HandleFunc("GET /v1/api/run/run-7", func(w http.ResponseWriter, _ *http.Request) {
		status := "running"
		if looks.Add(1) > 1 {
			status = "succeeded"
		}
		fmt.Fprintf(w, `{"content":{"job_id":"run-7","status":%q,"created_at":%q},"job_id":"look-1"}`, status, started.Format(time.RFC3339Nano))
	})
	api.HandleFunc("GET /v1/api/jobs", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"content":[]}`) })
	api.HandleFunc("POST /v1/api/job/mc-status-1/run", func(w http.ResponseWriter, _ *http.Request) {
		if err := os.WriteFile(filepath.Join(folder, "status"), []byte(report), 0o600); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `{"content":"done"}`)
	})
	server := httptest.NewServer(api)
	defer server.Close()
	address, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}

	h := host.Host{Runner: localSSH{}, SSHName: "block", Stack: "mc", ExchangeFolder: folder, APIPort: address.Port(), APIKey: key}
	ended, err := h.RunJob(t.Context(), wire.RunBackup)
	if _, ok := ended.Run(wire.RunBackup); err != nil || !ended.Succeeded || !ok || looks.Load() != 2 {
		t.Errorf("got %+v, %v, after %d looks", ended, err, looks.Load())
	}
}

func TestRecordCopyWorksWithARealShell(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(t.TempDir(), "sam's exchange")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	// Nothing answers for Doco-CD, so players aren't told.
	h := host.Host{Runner: localSSH{}, SSHName: "block", Stack: "mc", ExchangeFolder: folder, APIPort: "1", APIKey: key}
	var notTold *offsite.NotTold
	if err := h.RecordCopy(t.Context(), copied); !errors.As(err, &notTold) {
		t.Errorf("got %v, want a NotTold", err)
	}
	if err := h.RecordTerrainCopy(t.Context(), copied); err != nil {
		t.Errorf("the terrain's: %v", err)
	}
	for _, name := range []string{"copied", "terrain-copied"} {
		file := filepath.Join(folder, name)
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var got wire.Copied
		if err := versioned.Decode(data, wire.CopiedFormat, &got); err != nil || !got.At.Equal(copied.At) || !got.BackupAt.Equal(copied.BackupAt) {
			t.Errorf("the host has %+v in %s, %v, want %+v", got, name, err, copied)
		}
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o644 {
			t.Errorf("%s: got %v, %v, want a file that everyone may read", name, info, err)
		}
	}
}
