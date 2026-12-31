package main

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

// terrainBackups is what restic says of a terrain store that holds the backup before
// and the new one.
const terrainBackups = `[
	{"id":"1f0c2d3e","time":"2026-11-22T04:00:00Z","tags":["terrain"]},
	{"id":"5ab1e0ff","time":"2026-12-22T04:00:00Z","tags":["terrain"]}]`

// writeTerrain gives out's world terrain.
func writeTerrain(t *testing.T, out outside) {
	t.Helper()
	worldtest.Write(t, "far hills", out.data, "worlds", "main", "data", "DistantHorizons.sqlite")
}

// backUpTerrain runs mcs-guard backup-terrain.
func backUpTerrain(out outside) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = newApp(out).Run([]string{"backup-terrain"}, &o, &e)
	return code, o.String(), e.String()
}

// forgetting keeps the arguments of each restic forget.
type forgetting struct {
	next run.Runner
	args []string
}

func (r *forgetting) Run(ctx context.Context, c run.Command) (run.Result, error) {
	if slices.Contains(c.Args, "forget") {
		r.args = append(r.args, c.Args...)
	}
	return r.next.Run(ctx, c)
}

func TestBackupTerrainRunsTheJob(t *testing.T) {
	want, err := os.ReadFile("testdata/backup-terrain.txt")
	if err != nil {
		t.Fatal(err)
	}
	restic := &fakeRestic{answers: map[string]run.Result{"snapshots": {Stdout: []byte(terrainBackups)}}}
	forgets := &forgetting{next: restic}
	out := stopped(t, forgets, nil)
	out.now = func() time.Time { return night.Add(time.Hour) }
	writeTerrain(t, out)
	if code, stdout, stderr := backUpTerrain(out); code != 0 || stdout != string(want) || stderr != "" {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant testdata/backup-terrain.txt:\n%s", code, stderr, stdout, want)
	}
	if want := []string{"cat", "snapshots", "unlock", "prune", "backup --dry-run", "unlock", "backup", "check", "snapshots", "forget", "unlock", "prune"}; !slices.Equal(restic.ran, want) {
		t.Errorf("restic ran %q, want %q", restic.ran, want)
	}
	if !slices.Contains(forgets.args, "1f0c2d3e") || slices.Contains(forgets.args, "5ab1e0ff") {
		t.Errorf("forget was given %q, want the backup before only", forgets.args)
	}
	began := night.Add(time.Hour)
	wantRecord := backup.TerrainRecord{
		LastRun: &wire.Run{At: began, Outcome: wire.OutcomeDone, Backup: "5ab1e0ff"},
		Good:    &backup.GoodTerrain{RunAt: began, Backup: "5ab1e0ff", MadeAt: time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)},
	}
	if got := terrainRecord(t, out); !reflect.DeepEqual(got, wantRecord) {
		t.Errorf("the record is %+v and %+v, want %+v and %+v", got.LastRun, got.Good, wantRecord.LastRun, wantRecord.Good)
	}
}

// terrainRecord returns what mcs-guard has on record of the terrain backup.
func terrainRecord(t *testing.T, out outside) backup.TerrainRecord {
	t.Helper()
	record, err := runs.In(out.data).Terrain()
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func TestATerrainBackupThatCannotBeRecordedFails(t *testing.T) {
	out := stopped(t, &fakeRestic{answers: map[string]run.Result{"snapshots": {Stdout: []byte(`[]`)}}}, nil)
	writeTerrain(t, out)
	worldtest.Write(t, "{", out.data, "mcs", "runs")
	code, stdout, stderr := backUpTerrain(out)
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "mcs-guard: the terrain backup failed: how this terrain backup ended couldn't be recorded: ") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestBackupTerrainSaysHowElseItEnded(t *testing.T) {
	for name, tt := range map[string]struct {
		answers        map[string]run.Result
		noTerrain      bool
		code           int
		stdout, stderr string // what each starts with
		says, never    string // what stderr holds further on, and what it doesn't
		outcome        wire.Outcome
	}{
		"unchanged": {
			answers: map[string]run.Result{"backup": {Stdout: []byte(`{"message_type":"summary"}`)}, "snapshots": {Stdout: []byte(`[{"id":"1f0c2d3e","tags":["terrain"]}]`)}},
			stdout:  "The terrain hasn't changed since backup 1f0c2d3e, ",
			outcome: wire.OutcomeDone,
		},
		"refused": {noTerrain: true, answers: map[string]run.Result{"snapshots": {Stdout: []byte(`[]`)}}, code: 1, stderr: "mcs-guard: the terrain backup refused: the world has no terrain files", outcome: wire.OutcomeRefused},
		"failed": {
			answers: map[string]run.Result{"snapshots": {Stdout: []byte(`[]`)}, "check": {ExitCode: 1, Stderr: []byte(`{"message_type":"exit_error","code":1,"message":"Fatal: repository contains errors"}`)}},
			code:    1, stderr: "mcs-guard: the terrain backup failed: the terrain is saved, in backup 5ab1e0ff, but no earlier backup was removed: ",
			says: `followed "The terrain's store is damaged" in ` + runbook.BackupStore, never: "until you know how bad it is", outcome: wire.OutcomeFailed,
		},
	} {
		t.Run(name, func(t *testing.T) {
			out := stopped(t, &fakeRestic{answers: tt.answers}, nil)
			if !tt.noTerrain {
				writeTerrain(t, out)
			}
			code, stdout, stderr := backUpTerrain(out)
			if code != tt.code || !strings.HasPrefix(stdout, tt.stdout) || !strings.HasPrefix(stderr, tt.stderr) ||
				(tt.stdout == "") != (stdout == "") || (tt.stderr == "") != (stderr == "") ||
				!strings.Contains(stderr, tt.says) || tt.never != "" && strings.Contains(stderr, tt.never) {
				t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if got := terrainRecord(t, out).LastRun; got == nil || got.Outcome != tt.outcome {
				t.Errorf("the last run on record is %+v, want it %s", got, tt.outcome)
			}
		})
	}
}

// The signal goes to this whole test program, so this can't be a parallel test.
func TestATerrainBackupWhoseContainerIsStoppedStopsRestic(t *testing.T) {
	restic := &stoppedInBackup{fakeRestic{answers: map[string]run.Result{"snapshots": {Stdout: []byte(`[]`)}}}}
	out := stopped(t, restic, nil)
	writeTerrain(t, out)
	if code, stdout, stderr := backUpTerrain(out); code != 1 || stdout != "" || !strings.HasPrefix(stderr, "mcs-guard: the terrain backup failed: restic was stopped") {
		t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 and that restic was stopped", code, stdout, stderr)
	}
	if got := terrainRecord(t, out).LastRun; got == nil || got.Outcome != wire.OutcomeFailed {
		t.Errorf("the last run on record is %+v, want it failed", got)
	}
}

// byStore answers as the fakeRestic of the store that restic is run on.
type byStore map[string]*fakeRestic

func (r byStore) Run(ctx context.Context, c run.Command) (run.Result, error) {
	for folder, restic := range r {
		if slices.Contains(c.Args, "--repo="+folder) {
			return restic.Run(ctx, c)
		}
	}
	panic("restic was run on a store that isn't there")
}

func TestTheNewestBackupOfTheWorldStaysTheNewest(t *testing.T) {
	stores := byStore{}
	out := stopped(t, stores, nil)
	writeTerrain(t, out)
	terrain := out
	terrain.store = t.TempDir()
	terrain.now = func() time.Time { return night.Add(24 * time.Hour) }
	stores[out.store] = &fakeRestic{answers: map[string]run.Result{"snapshots": {Stdout: []byte(`[{"id":"5ab1e0ff","time":"2026-12-22T04:00:00Z","tags":["version=1.21.11","data-version=4671"]}]`)}}}
	stores[terrain.store] = &fakeRestic{answers: map[string]run.Result{
		"backup":    {Stdout: []byte(`{"message_type":"summary","snapshot_id":"0e11a1aa","data_added_packed":814}`)},
		"snapshots": {Stdout: []byte(`[{"id":"0e11a1aa","time":"2026-12-23T04:00:00Z","tags":["terrain"]}]`)},
	}}

	if code, _, stderr := backUp(out); code != 0 {
		t.Fatalf("the nightly backup: exit %d, stderr %q", code, stderr)
	}
	message, before := joined(t, out), filesIn(t, out.data, out.exchange)
	worldRuns, err := runs.In(out.data).Last()
	if err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := backUpTerrain(terrain); code != 0 {
		t.Fatalf("the terrain backup: exit %d, stderr %q", code, stderr)
	}
	// Of all that is there, only mcs-guard's own file differs, and so does when its
	// folder was last changed.
	after := filesIn(t, out.data, out.exchange)
	for _, own := range []string{filepath.Join(out.data, "mcs"), filepath.Join(out.data, "mcs", "runs")} {
		delete(before, own)
		delete(after, own)
	}
	if last, err := runs.In(out.data).Last(); err != nil || !maps.Equal(last, worldRuns) {
		t.Errorf("the world's runs are %+v, %v, want %+v still", last, err, worldRuns)
	}
	if !maps.Equal(after, before) {
		t.Errorf("the terrain backup changed the world's folder or the exchange folder:\n%q\nwas\n%q", after, before)
	}

	if got := joined(t, out); got != message {
		t.Errorf("a player is shown %q, want %q still", got, message)
	}
	status := out
	status.hostStore, status.store = out.store, "/no/store/here"
	status.ping = func(context.Context) error { return errors.New("no game is running") }
	status.now = terrain.now
	if code, _, stderr := report(status); code != 0 {
		t.Fatalf("status: exit %d, stderr %q", code, stderr)
	}
	got := readReport(t, status)
	if want := (wire.Run{At: night, Outcome: wire.OutcomeDone, Backup: "5ab1e0ff"}); got.LastRun[wire.RunBackup] != want {
		t.Errorf("the last backup run is %+v, want %+v", got.LastRun[wire.RunBackup], want)
	}
	if len(got.Snapshots) != 1 || got.Snapshots[0].ID != "5ab1e0ff" {
		t.Errorf("the backups are %+v, want the nightly one only", got.Snapshots)
	}
}
