package main

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/host"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// ended is how a backup job that the host took on at 21:30 on December 22 ends,
// with run as mcs-guard's last record of a backup.
func ended(succeeded bool, run wire.Run) job.Ended {
	status := well()
	status.Snapshots = append(status.Snapshots, wire.Snapshot{ID: "new", Time: at(22, 21).Add(7 * time.Minute)})
	status.LastRun = map[wire.RunKind]wire.Run{wire.RunBackup: run}
	return job.Ended{Succeeded: succeeded, Started: at(22, 21), Status: status}
}

// after is when the job that ended is about records its run.
var after = at(22, 21).Add(9 * time.Minute)

func TestBackupRunsTheJobAndSaysWhenTheBackupWasMade(t *testing.T) {
	o := ready(t)
	o.server.jobs.Ended = ended(true, wire.Run{At: after, Outcome: wire.OutcomeDone, Backup: "new"})
	code, stdout, stderr := o.run("backup")
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "backup.txt", stdout)
	if want := []wire.RunKind{wire.RunBackup}; !slices.Equal(o.server.jobs.Ran, want) {
		t.Errorf("ran the jobs %v, want %v", o.server.jobs.Ran, want)
	}
	if kept, err := readLastReport(o.places.LastReport); err != nil || kept == nil || kept.LastRun[wire.RunBackup].Backup != "new" {
		t.Errorf("the report kept for next time is %+v, %v, want the one with the new backup", kept, err)
	}
}

func TestBackupSaysWhyThereIsNone(t *testing.T) {
	o := ready(t)
	o.server.jobs.Ended = ended(false, wire.Run{At: after, Outcome: wire.OutcomeRefused, Failure: wire.FailureNoStore})
	code, stdout, stderr := o.run("backup")
	if want := "refused: the backup store is missing"; code != 1 || !strings.Contains(stderr, want) || strings.Contains(stdout+stderr, "Dec ") {
		t.Errorf("exit %d, stdout %q, stderr %q, want it to have %q and no date", code, stdout, stderr, want)
	}
}

func TestBackupPausesBetweenItsQuestionsToTheHost(t *testing.T) {
	h, ok := realOutside(&fakeRunner{}).host(config.Config{}, "").(host.Host)
	if !ok || h.Pause != jobPause {
		t.Errorf("the host is %+v, want one with a pause of %s", h, jobPause)
	}
}

// Every setting from installArgs that a job needs, and the key, reaches the
// command that needs it. The commands in full are for package host's tests.
func TestBackupReachesTheHostByTheConfig(t *testing.T) {
	o := ready(t)
	is := ended(true, wire.Run{At: after, Outcome: wire.OutcomeDone, Backup: "new"})
	status, err := versioned.Encode(wire.StatusFormat, is.Status)
	if err != nil {
		t.Fatal(err)
	}
	run := fmt.Sprintf(`{"content":{"status":"succeeded","created_at":%q}}`+"\n200", is.Started.Format(time.RFC3339))
	report := []string{"{}\n200", "{}\n200", string(status)}
	before := append(slices.Clone(report), "services: {minecraft: {}}") // the last is the infra repo's, for whether the game is held
	runner := &fakeRunner{outputs: slices.Concat(before, []string{`{"job_id":"run-7"}` + "\n202", run}, report)}
	out := realOutside(runner)
	out.places = func() (files.Places, error) { return o.places, nil }
	var stdout, stderr bytes.Buffer
	if code := newApp(out).Run([]string{"backup"}, &stdout, &stderr); code != 0 {
		t.Errorf("exit %d, stdout:\n%s\nstderr:\n%s", code, &stdout, &stderr)
	}
	if len(runner.ran) != len(runner.outputs) {
		t.Fatalf("ran %d commands, want %d:\n%q", len(runner.ran), len(runner.outputs), runner.ran)
	}
	first := runner.ran[len(before)]
	all := strings.Join(append([]string{first.Name}, first.Args...), " ") + "\n" + first.Stdin
	for _, has := range []string{"ssh ", " block ", ":8080/", "/minecraft-backup-1/", "s3cret-key"} {
		if !strings.Contains(all, has) {
			t.Errorf("the job's first command is %q, want it to have %q", all, has)
		}
	}
}
