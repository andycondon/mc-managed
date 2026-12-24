package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// listed is what restic says of a store with a protected backup and a newer one.
const listed = `[
	{"id":"1f0c2d3e","time":"2026-12-20T04:00:00Z","tags":["version=1.21.11","data-version=4671","release=1.21.11-20261201-1200","protected","protected-on=2026-12-20"]},
	{"id":"5ab1e0ff","time":"2026-12-21T04:00:00Z","tags":["version=1.21.11","data-version=4671","release=1.21.11-20261220-0900"]}]`

// inTime is a runner that fails the test when a command may take longer than the status
// job has for the store.
type inTime struct {
	t *testing.T
	run.Runner
}

func (r inTime) Run(ctx context.Context, c run.Command) (run.Result, error) {
	r.t.Helper()
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 20*time.Second {
		r.t.Errorf("%s %q should have to end within 20s", c.Name, c.Args)
	}
	return r.Runner.Run(ctx, c)
}

// reporting is stopped for the status job: it has an exchange folder, and sees the store
// from the folder above it, and nowhere else.
func reporting(t *testing.T, runner run.Runner) outside {
	t.Helper()
	out := stopped(t, inTime{t, runner}, nil)
	out.hostStore, out.store = out.store, "/no/store/here"
	out.exchange = t.TempDir()
	out.ping = func(context.Context) error { return errors.New("no game is running") }
	return out
}

// report runs mcs-guard status.
func report(out outside) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = newApp(out).Run([]string{"status"}, &o, &e)
	return code, o.String(), e.String()
}

// readReport returns the report in the exchange folder.
func readReport(t *testing.T, out outside) wire.Status {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(out.exchange, "status"))
	if err != nil {
		t.Fatal(err)
	}
	var s wire.Status
	if err := versioned.Decode(data, wire.StatusFormat, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// filesIn returns every file and folder in folders, with what is in it, its permissions
// and when it was last changed.
func filesIn(t *testing.T, folders ...string) map[string]string {
	t.Helper()
	all := map[string]string{}
	for _, folder := range folders {
		err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			var text []byte
			if !entry.IsDir() {
				if text, err = os.ReadFile(path); err != nil {
					return err
				}
			}
			all[path] = info.Mode().String() + " " + info.ModTime().String() + " " + string(text)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return all
}

func TestStatusReportsWhatThereIsAndChangesNothing(t *testing.T) {
	want, err := os.ReadFile("testdata/status.txt")
	if err != nil {
		t.Fatal(err)
	}
	restic := &fakeRestic{answers: map[string]run.Result{"snapshots": {Stdout: []byte(listed)}}}
	out := reporting(t, restic)
	worldtest.Write(t, "☃", out.data, "worlds", "main", "session.lock")
	protect := wire.Run{For: "1.21.11-20261220-0900", At: night.Add(-48 * time.Hour), Outcome: wire.OutcomeDone, Backup: "1f0c2d3e"}
	undo := wire.Run{For: "undo-1", At: night.Add(-time.Hour), Outcome: wire.OutcomeFailed, Failure: wire.FailureUndoFailed}
	for kind, run := range map[wire.RunKind]wire.Run{wire.RunProtect: protect, wire.RunUndo: undo} {
		if err := runs.In(out.data).Record(kind, run); err != nil {
			t.Fatal(err)
		}
	}
	// Older than MCS_WARN_IF_NO_BACKUP_FOR and not than MCS_WARN_IF_NO_COPY_FOR, so there is
	// no warning about its age unless the two settings are mixed up.
	copied := wire.Copied{At: night.Add(-48 * time.Hour), BackupAt: night.Add(-72 * time.Hour)}
	data, err := versioned.Encode(wire.CopiedFormat, copied)
	if err != nil {
		t.Fatal(err)
	}
	worldtest.Write(t, string(data), out.exchange, "copied")

	before := filesIn(t, out.data, out.hostStore)
	if code, stdout, stderr := report(out); code != 0 || stdout != string(want) || stderr != "" {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant testdata/status.txt:\n%s", code, stderr, stdout, want)
	}
	if after := filesIn(t, out.data, out.hostStore); !reflect.DeepEqual(after, before) {
		t.Errorf("the world or the store was changed: got %q, want %q", after, before)
	}
	if want := []string{"cat", "snapshots"}; !slices.Equal(restic.ran, want) {
		t.Errorf("restic ran %q, want %q", restic.ran, want)
	}

	got := readReport(t, out)
	if got.FreeDisk <= 0 {
		t.Errorf("the report has %d bytes of free disk", got.FreeDisk)
	}
	got.FreeDisk = 0
	version := wire.GameVersion{Name: "1.21.11", DataVersion: 4671}
	if want := (wire.Status{
		At:    night,
		Game:  wire.GameDown,
		World: wire.World{Version: &version, LastStop: wire.StopClean},
		Snapshots: []wire.Snapshot{
			{ID: "1f0c2d3e", Time: night.Add(-48 * time.Hour), Version: version, Release: "1.21.11-20261201-1200", Protected: true, ProtectedOn: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)},
			{ID: "5ab1e0ff", Time: night.Add(-24 * time.Hour), Version: version, Release: "1.21.11-20261220-0900"},
		},
		LastRun:     map[wire.RunKind]wire.Run{wire.RunProtect: protect, wire.RunUndo: undo},
		OffsiteCopy: &copied,
		Warnings: []wire.Warning{
			{ID: wire.WarningBackupFailed, Text: "the last undo failed: it couldn't finish, so run it again"},
		},
	}); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestStatusReportsAStoreItCannotUse(t *testing.T) {
	for name, tt := range map[string]struct {
		cat   run.Result
		warns string
		log   string
		gone  bool
	}{
		"it is missing":     {cat: run.Result{ExitCode: 10}, gone: true, warns: "the backup store is missing", log: "The backups aren't known: the store is missing"},
		"it is another one": {cat: run.Result{Stdout: []byte(`{"id": "0000"}`)}, warns: "the backup store isn't the expected one", log: "The backups aren't known: the store isn't the expected one"},
		"it is damaged":     {cat: run.Result{ExitCode: 1, Stderr: []byte("config is damaged")}, warns: "the backup store can't be read", log: "The backups aren't known: the store is damaged"},
	} {
		t.Run(name, func(t *testing.T) {
			restic := &fakeRestic{answers: map[string]run.Result{"cat": tt.cat}}
			out := reporting(t, restic)
			if tt.gone {
				if err := os.Remove(out.hostStore); err != nil {
					t.Fatal(err)
				}
			}
			if code, stdout, stderr := report(out); code != 0 || !strings.HasPrefix(stdout, tt.log) || stderr != "" {
				t.Errorf("exit %d, stdout %q, stderr %q, want exit 0 and %q", code, stdout, stderr, tt.log)
			}
			got := readReport(t, out)
			want := []wire.Warning{{ID: wire.WarningStoreMissing, Text: tt.warns}, {ID: wire.WarningCopyOld, Text: "there is no offsite copy"}}
			if !reflect.DeepEqual(got.Warnings, want) || got.Snapshots != nil || got.FreeDisk <= 0 {
				t.Errorf("got %+v, want the warnings %+v, no backups and the free disk", got, want)
			}
			if !slices.Equal(restic.ran, []string{"cat"}) {
				t.Errorf("restic ran %q, want only cat", restic.ran)
			}
		})
	}
}

func TestStatusReportsAWorldItCannotRead(t *testing.T) {
	out := reporting(t, &fakeRestic{answers: map[string]run.Result{"snapshots": {Stdout: []byte(listed)}}})
	worldtest.Write(t, "damaged", out.data, "worlds", "main", "level.dat")
	if code, stdout, _ := report(out); code != 0 || !strings.HasPrefix(stdout, "The world's version isn't known: ") {
		t.Errorf("exit %d, stdout %q", code, stdout)
	}
	if got := readReport(t, out); got.World.Version != nil || got.World.LastStop != wire.StopClean {
		t.Errorf("got %+v, want no version and a clean stop", got.World)
	}
}

// A report that can't be right isn't made, and mcsctl hears from the exit code that
// there is no new one.
func TestStatusThatFailsKeepsTheEarlierReport(t *testing.T) {
	for name, file := range map[string]func(outside) string{
		"the last runs can't be read":           func(out outside) string { return filepath.Join(out.data, "mcs", "runs") },
		"the newest offsite copy can't be read": func(out outside) string { return filepath.Join(out.exchange, "copied") },
	} {
		t.Run(name, func(t *testing.T) {
			out := reporting(t, &fakeRestic{})
			worldtest.Write(t, "the earlier report", out.exchange, "status")
			worldtest.Write(t, `{"format": 99}`, file(out))
			if code, stdout, stderr := report(out); code != 1 || stdout != "" || !strings.Contains(stderr, file(out)) {
				t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 and the file named", code, stdout, stderr)
			}
			if got, err := os.ReadFile(filepath.Join(out.exchange, "status")); err != nil || string(got) != "the earlier report" {
				t.Errorf("the report is now %q, %v", got, err)
			}
		})
	}
}
