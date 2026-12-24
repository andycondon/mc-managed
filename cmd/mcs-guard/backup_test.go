package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/join"
	"github.com/andycondon/mc-managed/internal/guard/join/jointest"
	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

var night = time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)

// fakeRestic answers each restic command as a sound store does, or with what is set
// for it, and keeps which it was asked.
type fakeRestic struct {
	answers map[string]run.Result
	ran     []string
}

func (r *fakeRestic) Run(_ context.Context, c run.Command) (run.Result, error) {
	for _, command := range []string{"cat", "unlock", "backup", "snapshots", "forget", "check", "tag", "stats", "restore"} {
		if !slices.Contains(c.Args, command) {
			continue
		}
		if slices.Contains(c.Args, "--dry-run") {
			r.ran = append(r.ran, command+" --dry-run")
		} else {
			r.ran = append(r.ran, command)
		}
		if answer, ok := r.answers[command]; ok {
			return answer, nil
		}
		if command == "restore" {
			if err := restoreInto(c.Args); err != nil {
				return run.Result{}, err
			}
		}
		return run.Result{Stdout: []byte(map[string]string{
			"cat":       `{"id": "` + good["MCS_STORE_ID"] + `"}`,
			"backup":    `{"message_type":"summary","snapshot_id":"5ab1e0ff","data_added_packed":814}`,
			"forget":    `[]`,
			"check":     `{"message_type":"summary","num_errors":0}`,
			"stats":     `{"total_size":10}`,
			"snapshots": `[{"id":"1f0c2d3e"}]`,
			"tag":       `{"message_type":"changed","old_snapshot_id":"5ab1e0ff","new_snapshot_id":"7c2e91aa"}` + "\n" + `{"message_type":"summary","changed_snapshots":1}`,
		}[command])}, nil
	}
	panic("restic was asked for something else")
}

// restored is the level.dat that fakeRestic restores.
const restored = "the restored world"

// restoreInto writes a level.dat in the folder that restic restore's --target= names.
func restoreInto(args []string) error {
	for _, arg := range args {
		if folder, ok := strings.CutPrefix(arg, "--target="); ok {
			if err := os.MkdirAll(folder, 0o700); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(folder, "level.dat"), []byte(restored), 0o600)
		}
	}
	return errors.New("restic restore was given no --target")
}

// stopped is mcs-guard beside a small world whose game has stopped well. settings are
// put over the ones it has.
func stopped(t *testing.T, runner run.Runner, settings map[string]string) outside {
	t.Helper()
	env := maps.Clone(good)
	env["MCS_MIN_FREE_DISK"] = "1M" // so that the test needs no more room than that
	env["LEVEL"] = "worlds/main"    // not the default, so that a test sees it is used
	maps.Copy(env, settings)
	data, store := t.TempDir(), t.TempDir()
	worldtest.Write(t, worldtest.LevelDat(t, wire.GameVersion{Name: "1.21.11", DataVersion: 4671}), data, "worlds", "main", "level.dat")
	worldtest.Write(t, worldtest.Stopping+worldtest.Saved, data, "logs", "latest.log")
	return outside{getenv: func(name string) string { return env[name] }, now: func() time.Time { return night }, runner: runner, data: data, store: store, exchange: t.TempDir()}
}

// offsiteCopy puts in the exchange folder that the newest offsite copy was made at at.
func offsiteCopy(t *testing.T, out outside, at time.Time) {
	t.Helper()
	data, err := versioned.Encode(wire.CopiedFormat, wire.Copied{At: at, BackupAt: at})
	if err != nil {
		t.Fatal(err)
	}
	worldtest.Write(t, string(data), out.exchange, "copied")
}

// joined returns what a player who joins the world's game now is shown.
func joined(t *testing.T, out outside) string {
	t.Helper()
	return jointest.Start(t, filepath.Join(out.data, "worlds", "main")).Joined(t)
}

// backUp runs mcs-guard backup.
func backUp(out outside) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = newApp(out).Run([]string{"backup"}, &o, &e)
	return code, o.String(), e.String()
}

// threeReleases is what restic says of a store with three protected releases, protected
// 12, 5 and 1 days before night.
const threeReleases = `[
	{"id":"3c4d5e6f","time":"2026-12-10T04:00:00Z","tags":["release=1.21.11-20261209-0900","protected","protected-on=2026-12-10"]},
	{"id":"9a8b7c6d","time":"2026-12-17T04:00:00Z","tags":["release=1.21.11-20261216-0900","protected","protected-on=2026-12-17"]},
	{"id":"1f0c2d3e","time":"2026-12-21T04:00:00Z","tags":["release=1.21.11-20261220-0900","protected","protected-on=2026-12-21"]}]`

func TestBackupRunsTheJobAndRecordsIt(t *testing.T) {
	want, err := os.ReadFile("testdata/backup.txt")
	if err != nil {
		t.Fatal(err)
	}
	restic := &fakeRestic{answers: map[string]run.Result{"snapshots": {Stdout: []byte(threeReleases)}}}
	tags := &tagging{next: restic}
	out := stopped(t, tags, map[string]string{"MCS_KEEP_RELEASES": "2", "MCS_PROTECT_FOR": "10d"})
	offsiteCopy(t, out, night.Add(-24*time.Hour))
	if code, stdout, stderr := backUp(out); code != 0 || stdout != string(want) || stderr != "" {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant testdata/backup.txt:\n%s", code, stderr, stdout, want)
	}
	if want := []string{"cat", "backup --dry-run", "unlock", "backup", "snapshots", "tag", "forget", "check"}; !slices.Equal(restic.ran, want) {
		t.Errorf("restic ran %q, want %q", restic.ran, want)
	}
	if !slices.Contains(tags.args, "--remove=protected-on=2026-12-10") || !slices.Contains(tags.args, "3c4d5e6f") || slices.Contains(tags.args, "9a8b7c6d") || slices.Contains(tags.args, "1f0c2d3e") {
		t.Errorf("tag was given %q, want it to end the protection of the oldest backup only, by the owner's numbers", tags.args)
	}
	last, err := runs.In(out.data).Last()
	if want := (wire.Run{At: night, Outcome: wire.OutcomeDone, Backup: "5ab1e0ff"}); err != nil || last[wire.RunBackup] != want {
		t.Errorf("recorded %+v, %v, want %+v", last, err, want)
	}
	if got, want := joined(t, out), "Last backup: Dec 22. Offsite copy: Dec 21."; got != want {
		t.Errorf("a player is shown %q, want %q", got, want)
	}
}

func TestBackupSaysWhenTheWorldHasNotChanged(t *testing.T) {
	out := stopped(t, &fakeRestic{answers: map[string]run.Result{"backup": {Stdout: []byte(`{"message_type":"summary"}`)}}}, nil)
	if code, stdout, _ := backUp(out); code != 0 || !strings.HasPrefix(stdout, "The world hasn't changed since backup 1f0c2d3e, ") {
		t.Errorf("exit %d, stdout %q", code, stdout)
	}
}

func TestABackupThatDoesNotEndWellSaysWhyAndIsRecorded(t *testing.T) {
	for name, tt := range map[string]struct {
		settings map[string]string
		answers  map[string]run.Result
		ran      []string
		says     string
		want     wire.Run
	}{
		"it refuses": {
			nil, map[string]run.Result{"cat": {ExitCode: 10}},
			[]string{"cat"},
			"mcs-guard: the backup refused: the store is missing",
			wire.Run{At: night, Outcome: wire.OutcomeRefused, Failure: wire.FailureNoStore}},
		"there is too little room": {
			map[string]string{"MCS_MIN_FREE_DISK": "8000000T"}, nil,
			[]string{"cat", "backup --dry-run", "cat", "snapshots"},
			"mcs-guard: the backup refused: there isn't enough room",
			wire.Run{At: night, Outcome: wire.OutcomeRefused, Failure: wire.FailureOutOfRoom}},
		"it fails": {
			nil, map[string]run.Result{"check": {ExitCode: 1, Stderr: []byte(`{"message_type":"exit_error","code":1,"message":"Fatal: repository contains errors"}`)}},
			[]string{"cat", "backup --dry-run", "unlock", "backup", "snapshots", "forget", "check", "cat", "snapshots"},
			"mcs-guard: the backup failed: the store is damaged",
			wire.Run{At: night, Outcome: wire.OutcomeFailed, Failure: wire.FailureDamaged, Backup: "5ab1e0ff"}},
	} {
		t.Run(name, func(t *testing.T) {
			restic := &fakeRestic{answers: tt.answers}
			out := stopped(t, restic, tt.settings)
			if code, stdout, stderr := backUp(out); code != 1 || stdout != "" || !strings.HasPrefix(stderr, tt.says) {
				t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 and %q", code, stdout, stderr, tt.says)
			}
			if !slices.Equal(restic.ran, tt.ran) {
				t.Errorf("restic ran %q, want %q", restic.ran, tt.ran)
			}
			if last, err := runs.In(out.data).Last(); err != nil || last[wire.RunBackup] != tt.want {
				t.Errorf("recorded %+v, %v, want %+v", last, err, tt.want)
			}
		})
	}
}

func TestAFailedBackupKeepsTheDateOfTheLastGoodOneInTheJoinMessage(t *testing.T) {
	out := stopped(t, &fakeRestic{}, nil)
	offsiteCopy(t, out, night.Add(-24*time.Hour))
	at := func(when time.Time) { out.now = func() time.Time { return when } }
	at(night.Add(-48 * time.Hour))
	if code, _, stderr := backUp(out); code != 0 {
		t.Fatalf("a good backup: exit %d, stderr %q", code, stderr)
	}
	// As if an older world had been put back.
	if err := join.In(filepath.Join(out.data, "worlds", "main")).WriteBackup(time.Date(2026, 12, 10, 4, 0, 0, 0, time.UTC), nil); err != nil {
		t.Fatal(err)
	}
	out.runner = &fakeRestic{answers: map[string]run.Result{
		"check":     {ExitCode: 1, Stderr: []byte(`{"message_type":"exit_error","code":1,"message":"Fatal: repository contains errors"}`)},
		"snapshots": {Stdout: []byte(listed)},
	}}
	const want = "Last backup: Dec 20. Offsite copy: Dec 21. The last backup failed: the backup store is damaged."
	for _, when := range []time.Time{night.Add(-24 * time.Hour), night} {
		at(when)
		if code, _, stderr := backUp(out); code != 1 {
			t.Fatalf("a failing backup: exit %d, stderr %q", code, stderr)
		}
		if got := joined(t, out); got != want {
			t.Errorf("after the backup of %s a player is shown %q, want %q", when.Format("Jan 2"), got, want)
		}
	}
}

func TestAFailedBackupStillSaysWhatElseIsWrongWithTheStore(t *testing.T) {
	denied := run.Result{ExitCode: 1, Stderr: []byte(`{"message_type":"exit_error","code":1,"message":"Fatal: permission denied"}`)}
	for name, tt := range map[string]struct {
		at       time.Time
		settings map[string]string
		answers  map[string]run.Result
		says     string
	}{
		"its newest backup is too old": {
			night.Add(96 * time.Hour), nil,
			map[string]run.Result{
				"check":     {ExitCode: 1, Stderr: []byte(`{"message_type":"exit_error","code":1,"message":"Fatal: repository contains errors"}`)},
				"snapshots": {Stdout: []byte(listed)},
			},
			"the backup store is damaged. The newest backup is too old. The newest offsite copy is too old."},
		"its backups can't be listed": {
			night, map[string]string{"MCS_MIN_FREE_DISK": "8000000T"},
			map[string]run.Result{"snapshots": denied},
			"there isn't enough free disk. The backup store can't be read."},
		"it can't be opened": {
			night, nil,
			map[string]run.Result{"cat": denied},
			"its log says why. The backup store can't be read."},
	} {
		t.Run(name, func(t *testing.T) {
			out := stopped(t, &fakeRestic{answers: tt.answers}, tt.settings)
			out.now = func() time.Time { return tt.at }
			offsiteCopy(t, out, night.Add(-24*time.Hour))
			if code, _, stderr := backUp(out); code != 1 {
				t.Errorf("exit %d, stderr %q, want exit 1", code, stderr)
			}
			if got, want := joined(t, out), "Last backup: not known. Offsite copy: Dec 21. The last backup failed: "+tt.says; got != want {
				t.Errorf("a player is shown %q, want %q", got, want)
			}
		})
	}
}

func TestAStoreThatIsNotThereIsNamedOnce(t *testing.T) {
	for name, tt := range map[string]struct {
		cat  run.Result
		says string
	}{
		"it is missing":     {run.Result{ExitCode: 10}, "the backup store is missing."},
		"it is another one": {run.Result{Stdout: []byte(`{"id": "another"}`)}, "the backup store isn't the expected one."},
	} {
		t.Run(name, func(t *testing.T) {
			out := stopped(t, &fakeRestic{answers: map[string]run.Result{"cat": tt.cat}}, nil)
			if code, _, stderr := backUp(out); code != 1 {
				t.Errorf("exit %d, stderr %q, want exit 1", code, stderr)
			}
			if got, want := joined(t, out), "Last backup: not known. Offsite copy: none. The last backup failed: "+tt.says; got != want {
				t.Errorf("a player is shown %q, want %q", got, want)
			}
		})
	}
}

func TestTheJoinMessageNamesAnOldOffsiteCopy(t *testing.T) {
	out := stopped(t, &fakeRestic{}, nil)
	offsiteCopy(t, out, night.Add(-73*time.Hour))
	if code, _, stderr := backUp(out); code != 0 {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if got, want := joined(t, out), "Last backup: Dec 22. Offsite copy: Dec 19. The newest offsite copy is too old."; got != want {
		t.Errorf("a player is shown %q, want %q", got, want)
	}
}

func TestABackupWhoseJoinMessageCannotBeWrittenFails(t *testing.T) {
	out := stopped(t, &fakeRestic{}, nil)
	worldtest.Write(t, `{"format": 99}`, out.exchange, "copied")
	if code, stdout, stderr := backUp(out); code != 1 || stdout != "" || !strings.Contains(stderr, "the join message couldn't be written") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := joined(t, out); !strings.HasPrefix(got, "Last backup: Dec 22.") {
		t.Errorf("a player is shown %q, want the backup's date", got)
	}
}

// stoppedInBackup is a fakeRestic whose container is stopped while it makes the
// backup. Like run.Exec, it runs nothing to its end once ctx has ended.
type stoppedInBackup struct{ fakeRestic }

func (r *stoppedInBackup) Run(ctx context.Context, c run.Command) (run.Result, error) {
	result, err := r.fakeRestic.Run(ctx, c)
	if r.ran[len(r.ran)-1] == "backup" {
		if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
			return run.Result{}, err
		}
		<-ctx.Done()
	}
	if ctx.Err() != nil {
		return run.Result{}, fmt.Errorf("restic was stopped: %w", ctx.Err())
	}
	return result, err
}

// The signal goes to this whole test program, so without the command's own handling of
// it the program ends here. For the same reason this test can't be a parallel one.
func TestABackupWhoseContainerIsStoppedIsRecorded(t *testing.T) {
	out := stopped(t, &stoppedInBackup{}, nil)
	if code, stdout, stderr := backUp(out); code != 1 || stdout != "" || !strings.HasPrefix(stderr, "mcs-guard: the backup failed: restic was stopped") {
		t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 and that restic was stopped", code, stdout, stderr)
	}
	want := wire.Run{At: night, Outcome: wire.OutcomeFailed, Failure: wire.FailureOther}
	if last, err := runs.In(out.data).Last(); err != nil || last[wire.RunBackup] != want {
		t.Errorf("recorded %+v, %v, want %+v", last, err, want)
	}
	if got, want := joined(t, out), "Last backup: not known. Offsite copy: none. The last backup failed: its log says why."; got != want {
		t.Errorf("a player is shown %q, want %q", got, want)
	}
}

func TestTheRoomIsReadOnTheStoresDisk(t *testing.T) {
	out := stopped(t, &fakeRestic{}, nil)
	out.store = filepath.Join(t.TempDir(), "gone")
	if code, _, stderr := backUp(out); code != 1 || !strings.Contains(stderr, "the disk of "+out.store) {
		t.Errorf("exit %d, stderr %q, want exit 1 and the store's folder named", code, stderr)
	}
}

func TestTheRealFoldersAreWhereTheHostMountsThem(t *testing.T) {
	out := realOutside(&fakeRestic{})
	got := []string{out.data, out.store, out.hostStore, out.exchange}
	if want := []string{"/data", "/backups", "/host/backups", "/exchange"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestABackupThatCannotBeRecordedFails(t *testing.T) {
	out := stopped(t, &fakeRestic{}, nil)
	worldtest.Write(t, `{"format": 99}`, filepath.Join(out.data, "mcs", "runs"))
	if code, stdout, stderr := backUp(out); code != 1 || stdout != "" || !strings.Contains(stderr, "couldn't be recorded") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
