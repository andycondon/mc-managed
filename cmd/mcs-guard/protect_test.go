package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/wire"
)

// protectSettings are the settings of a protect that is asked for, beside a world
// that was last played on 1.21.11-20261221-1530.
var protectSettings = map[string]string{
	"MCS_RELEASE":           "1.21.11-20261221-1530",
	"MCS_NEXT_RELEASE":      "26.3-20261222-1000",
	"MCS_NEXT_VERSION":      "26.3",
	"MCS_NEXT_DATA_VERSION": "5000",
}

// tagging keeps the arguments of the tag command it runs, and runs it on next.
type tagging struct {
	next *fakeRestic
	args []string
}

func (r *tagging) Run(ctx context.Context, c run.Command) (run.Result, error) {
	if slices.Contains(c.Args, "tag") {
		r.args = c.Args
	}
	return r.next.Run(ctx, c)
}

// protect runs mcs-guard protect.
func protect(out outside) (code int, stdout, stderr string) {
	var o, e strings.Builder
	code = newApp(out).Run([]string{"protect"}, &o, &e)
	return code, o.String(), e.String()
}

func TestProtectTakesAProtectedBackupAndRecordsIt(t *testing.T) {
	want, err := os.ReadFile("testdata/protect.txt")
	if err != nil {
		t.Fatal(err)
	}
	restic := &fakeRestic{answers: map[string]run.Result{
		"snapshots": {Stdout: []byte(fmt.Sprintf(`[{"id":"5ab1e0ff","time":"2026-12-21T15:30:00Z","tags":["version=1.21.11","data-version=4671","release=%s"]}]`, protectSettings["MCS_RELEASE"]))},
	}}
	tags := &tagging{next: restic}
	out := stopped(t, tags, protectSettings)
	if code, stdout, stderr := protect(out); code != 0 || stdout != string(want) || stderr != "" {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant testdata/protect.txt:\n%s", code, stderr, stdout, want)
	}
	if want := []string{"cat", "backup --dry-run", "unlock", "backup", "snapshots", "tag"}; !slices.Equal(restic.ran, want) {
		t.Errorf("restic ran %q, want %q", restic.ran, want)
	}
	for _, want := range []string{"--set=release=" + protectSettings["MCS_RELEASE"], "--set=protected", "--set=protected-on=2026-12-22"} {
		if !slices.Contains(tags.args, want) {
			t.Errorf("tag was given %q, which lacks %q", tags.args, want)
		}
	}
	last, err := runs.In(out.data).Last()
	if want := (wire.Run{For: "26.3-20261222-1000", At: night, Outcome: wire.OutcomeDone, Backup: "7c2e91aa"}); err != nil || last[wire.RunProtect] != want {
		t.Errorf("recorded %+v, %v, want %+v", last[wire.RunProtect], err, want)
	}
}

func TestProtectWithNoNextReleaseAsksForNothing(t *testing.T) {
	restic := &fakeRestic{}
	out := stopped(t, restic, map[string]string{"MCS_RELEASE": protectSettings["MCS_RELEASE"]})
	if code, stdout, stderr := protect(out); code != 1 || stdout != "" || !strings.Contains(stderr, "nothing was asked for") {
		t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 saying nothing was asked for", code, stdout, stderr)
	}
	if len(restic.ran) != 0 {
		t.Errorf("restic ran %q, want nothing", restic.ran)
	}
	last, err := runs.In(out.data).Last()
	if want := (wire.Run{At: night, Outcome: wire.OutcomeRefused, Failure: wire.FailureNotAsked}); err != nil || last[wire.RunProtect] != want {
		t.Errorf("recorded %+v, %v, want %+v", last[wire.RunProtect], err, want)
	}
}

func TestProtectAcceptedCutShortStopTakesNoBackup(t *testing.T) {
	restic := &fakeRestic{}
	out := stopped(t, restic, map[string]string{"MCS_ACCEPT_CUT_STOP": "true", "MCS_NEXT_RELEASE": protectSettings["MCS_NEXT_RELEASE"], "MCS_NEXT_VERSION": protectSettings["MCS_NEXT_VERSION"], "MCS_NEXT_DATA_VERSION": protectSettings["MCS_NEXT_DATA_VERSION"]})
	worldtest.Write(t, worldtest.Stopping, out.data, "logs", "latest.log") // a stop with no save
	code, stdout, stderr := protect(out)
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "No backup was taken: the last stop was cut short") {
		t.Errorf("exit %d, stderr %q, stdout %q, want exit 0 saying no backup was taken", code, stderr, stdout)
	}
	if want := []string{"cat"}; !slices.Equal(restic.ran, want) {
		t.Errorf("restic ran %q, want %q", restic.ran, want)
	}
}

// missing is stopped for a server that has had a release, with nothing at all in the
// data folder.
func missing(t *testing.T, runner run.Runner) outside {
	t.Helper()
	out := stopped(t, runner, protectSettings)
	out.data = t.TempDir()
	return out
}

func TestProtectRefusesAMissingWorldAfterTheFirstRelease(t *testing.T) {
	restic := &fakeRestic{}
	out := missing(t, restic)
	code, stdout, stderr := protect(out)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "there is no world in ") {
		t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 saying there is no world", code, stdout, stderr)
	}
	if want := []string{"cat"}; !slices.Equal(restic.ran, want) {
		t.Errorf("restic ran %q, want %q", restic.ran, want)
	}
	last, err := runs.In(out.data).Last()
	if want := (wire.Run{For: protectSettings["MCS_NEXT_RELEASE"], At: night, Outcome: wire.OutcomeRefused, Failure: wire.FailureNoWorld}); err != nil || last[wire.RunProtect] != want {
		t.Errorf("recorded %+v, %v, want %+v", last[wire.RunProtect], err, want)
	}
}

// The bare mount point of a disk that isn't mounted is root's, so the run can't be
// recorded there. A link that leads nowhere stops root too: it reads as no record, and
// can't be written through.
func TestAMissingWorldIsToldWithoutARecord(t *testing.T) {
	out := missing(t, &fakeRestic{})
	out.exchange = t.TempDir()
	out.ping = func(context.Context) error { return errors.New("no game is running") }
	if err := os.Symlink(filepath.Join(t.TempDir(), "gone"), filepath.Join(out.data, "mcs")); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := protect(out)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "there is no world in ") || !strings.Contains(stderr, "couldn't be recorded") {
		t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 saying there is no world and the run isn't recorded", code, stdout, stderr)
	}
	if code, _, stderr := report(out); code != 0 || stderr != "" {
		t.Fatalf("status: exit %d, stderr %q", code, stderr)
	}
	got := readReport(t, out)
	if run, ran := got.LastRun[wire.RunProtect]; got.World.Version != nil || ran {
		t.Errorf("got the version %+v and the protect run %+v, want neither", got.World.Version, run)
	}
}
