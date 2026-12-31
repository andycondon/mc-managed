package restic_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/restic"
	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/wire"
)

// answers is a run.Runner that gives each call the next of its answers.
type answers struct {
	left []run.Result
	ran  []run.Command
}

func (a *answers) Run(_ context.Context, c run.Command) (run.Result, error) {
	a.ran = append(a.ran, c)
	if len(a.left) == 0 {
		return run.Result{}, errors.New("no answer left")
	}
	next := a.left[0]
	a.left = a.left[1:]
	return next, nil
}

func failed(code int, stderr string) run.Result {
	return run.Result{ExitCode: code, Stderr: []byte(stderr)}
}

// A lock that another program has for minutes is too slow to wait for, even in a slow
// test.
func TestEachCallThatTakesTheLockWaitsForIt(t *testing.T) {
	runner := &answers{left: []run.Result{
		{Stdout: []byte("")},                           // unlock
		{Stdout: []byte(`{"message_type":"summary"}`)}, // backup, which makes none
		{Stdout: []byte(`[{"id":"1f0c2d3e"}]`)},        // snapshots
		{Stdout: []byte("[]")},                         // forget
		{Stdout: []byte(`{"message_type":"summary"}`)}, // check
	}}
	store := restic.Store{Runner: runner, Folder: "/backups"}
	if saved, err := store.Save(t.Context(), backup.Backup{Folder: "/data/world"}); err != nil || saved != (backup.Saved{ID: "1f0c2d3e"}) {
		t.Errorf("got %+v, %v, want the backup 1f0c2d3e", saved, err)
	}
	if err := store.Trim(t.Context(), settings.Retention{Daily: 1}); err != nil {
		t.Error(err)
	}
	if err := store.Check(t.Context()); err != nil {
		t.Error(err)
	}
	var waiting []string
	for _, ran := range runner.ran {
		for _, command := range []string{"backup", "snapshots", "forget", "check"} {
			if slices.Contains(ran.Args, command) && slices.Contains(ran.Args, "--retry-lock=5m") {
				waiting = append(waiting, command)
			}
		}
	}
	if want := []string{"backup", "snapshots", "forget", "check"}; !slices.Equal(waiting, want) {
		t.Errorf("%q wait for the lock, want %q", waiting, want)
	}
}

func TestRemoveAndPruneWaitForTheLock(t *testing.T) {
	runner := &answers{left: []run.Result{{}, {}, {}}}
	store := restic.Store{Runner: runner, Folder: "/backups"}
	if err := store.Remove(t.Context()); err != nil {
		t.Error(err)
	}
	if err := store.Remove(t.Context(), wire.Snapshot{ID: "1f0c"}, wire.Snapshot{ID: "2e3d"}); err != nil {
		t.Error(err)
	}
	if err := store.Prune(t.Context()); err != nil {
		t.Error(err)
	}
	want := [][]string{
		resticArgs("forget", "--quiet", "--retry-lock=5m", "1f0c", "2e3d"),
		resticArgs("unlock"),
		resticArgs("prune", "--quiet", "--retry-lock=5m", "--max-unused=0"),
	}
	var got [][]string
	for _, ran := range runner.ran {
		got = append(got, ran.Args)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("restic was run with %q, want %q", got, want)
	}
}

func TestOnlyTerrainTakesNoLock(t *testing.T) {
	runner := &answers{left: []run.Result{{Stdout: []byte(`[{"id":"1f0c","tags":["terrain"]},{"id":"2e3d"}]`)}}}
	only, err := restic.Store{Runner: runner, Folder: "/backups"}.OnlyTerrain(t.Context())
	if err != nil || only {
		t.Errorf("got %t, %v, want a store that holds more than terrain", only, err)
	}
	if got, want := runner.ran[0].Args, resticArgs("snapshots", "--no-lock"); !slices.Equal(got, want) {
		t.Errorf("restic was run with %q, want %q", got, want)
	}
}

func TestAFailureSaysWhatResticSaidInOneLine(t *testing.T) {
	for name, tt := range map[string]struct {
		answer run.Result
		want   string
	}{
		"in use":        {failed(11, `{"message_type":"exit_error","code":11,"message":"unable to create lock"}`), "restic forget: the store was still in use after 5m, so run this again once the other job or copy is done. When none is running, a job that was killed left its lock, and a run that starts 30 minutes after that clears it"},
		"a stack trace": {failed(1, `{"message_type":"exit_error","code":1,"message":"Fatal: no\ngithub.com/restic/x.go:57"}`), "restic forget failed with exit code 1: Fatal: no"},
		"plain text":    {failed(1, "it is broken\n\n"), "restic forget failed with exit code 1: it is broken"},
		"nothing":       {failed(1, ""), "restic forget failed with exit code 1: it doesn't say why, so look the store over with `restic check`"},
	} {
		t.Run(name, func(t *testing.T) {
			err := restic.Store{Runner: &answers{left: []run.Result{tt.answer}}}.Trim(t.Context(), settings.Retention{Daily: 1})
			if err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}

func TestSnapshotsReadsEachBackupAndItsTags(t *testing.T) {
	runner := &answers{left: []run.Result{{Stdout: []byte(`[
		{"id":"2e3d","time":"2026-12-22T04:00:00.5+01:00","tags":["version=26.3","data-version=5000","release=26.3-20261220-1000"]},
		{"id":"1f0c","time":"2026-12-20T04:00:00Z","tags":["version=1.21.11","data-version=4671","release=1.21.11-20261201-1200","protected","protected-on=2026-12-20"]},
		{"id":"0a1b","time":"2026-11-01T04:00:00Z","tags":["nightly","data-version=old"]},
		{"id":"9c8d","time":"2026-10-01T04:00:00Z"}]`)}}}
	got, err := restic.Store{Runner: runner, Folder: "/host/backups"}.Snapshots(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	day := func(month time.Month, day, hour int) time.Time {
		return time.Date(2026, month, day, hour, 0, 0, 0, time.UTC)
	}
	want := []wire.Snapshot{
		{ID: "9c8d", Time: day(10, 1, 4)},
		{ID: "0a1b", Time: day(11, 1, 4)},
		{ID: "1f0c", Time: day(12, 20, 4), Version: wire.GameVersion{Name: "1.21.11", DataVersion: 4671}, Release: "1.21.11-20261201-1200", Protected: true, ProtectedOn: day(12, 20, 0)},
		{ID: "2e3d", Time: day(12, 22, 3).Add(500 * time.Millisecond), Version: wire.GameVersion{Name: "26.3", DataVersion: 5000}, Release: "26.3-20261220-1000"},
	}
	for i := range got {
		got[i].Time = got[i].Time.UTC()
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if args := runner.ran[0].Args; !slices.Contains(args, "--no-lock") {
		t.Errorf("restic was run with %q, want no lock taken", args)
	}
}

// resticArgs are the arguments of a call of restic on the store in /backups.
func resticArgs(more ...string) []string {
	return append([]string{"--repo=/backups", "--insecure-no-password", "--no-cache", "--json"}, more...)
}

func TestIDReadsTheStoresID(t *testing.T) {
	id := func(left ...run.Result) (string, error) {
		return restic.Store{Runner: &answers{left: left}, Folder: "/backups"}.ID(t.Context())
	}
	if got, err := id(run.Result{Stdout: []byte(`{"version":2,"id":"5b9a"}`)}); err != nil || got != "5b9a" {
		t.Errorf("got %q, %v, want the ID 5b9a", got, err)
	}
	if got, err := id(failed(10, "")); !errors.Is(err, backup.ErrNoStore) || got != "" {
		t.Errorf("got %q, %v, want a missing store", got, err)
	}
	if got, err := id(failed(1, `{"message_type":"exit_error","code":1,"message":"config is damaged"}`)); !errors.Is(err, backup.ErrDamaged) || got != "" {
		t.Errorf("got %q, %v, want a damaged store", got, err)
	}
	// With no answer left, the runner can't run restic at all.
	if got, err := id(); err == nil || err.Error() != "no answer left" || got != "" {
		t.Errorf("got %q, %v, want the runner's error", got, err)
	}
}

func TestSizeReadsTheSizeOfTheRestoredBackup(t *testing.T) {
	runner := &answers{left: []run.Result{{Stdout: []byte(`{"total_size":10,"total_file_count":3}`)}}}
	size, err := restic.Store{Runner: runner, Folder: "/backups"}.Size(t.Context(), "1f0c")
	if err != nil || size != 10 {
		t.Errorf("got %d, %v, want 10", size, err)
	}
	if got, want := runner.ran[0].Args, resticArgs("stats", "--no-lock", "--mode=restore-size", "1f0c"); !slices.Equal(got, want) {
		t.Errorf("restic was run with %q, want %q", got, want)
	}
}

func TestSizeFailsWhenResticDoesNotSayIt(t *testing.T) {
	runner := &answers{left: []run.Result{{Stdout: []byte(`{"total_file_count":3}`)}}}
	want := "restic stats doesn't say how big the backup is"
	if size, err := (restic.Store{Runner: runner}).Size(t.Context(), "1f0c"); err == nil || err.Error() != want {
		t.Errorf("got %d, %v, want %q", size, err, want)
	}
}

func TestSizeSaysThatTheStoreIsDamaged(t *testing.T) {
	answer := failed(1, `{"message_type":"exit_error","code":1,"message":"Fatal: decrypting blob failed: ciphertext verification failed"}`)
	_, err := restic.Store{Runner: &answers{left: []run.Result{answer}}}.Size(t.Context(), "1f0c")
	if !errors.Is(err, backup.ErrDamaged) {
		t.Errorf("got %v, want a damaged store", err)
	}
}

func TestRestoreClearsStaleLocksAndRestoresIntoTheFolder(t *testing.T) {
	runner := &answers{left: []run.Result{{}, {}}}
	if err := (restic.Store{Runner: runner, Folder: "/backups"}).Restore(t.Context(), "1f0c", "/data/copy"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{resticArgs("unlock"), resticArgs("restore", "--quiet", "--retry-lock=5m", "--target=/data/copy", "1f0c")}
	var got [][]string
	for _, ran := range runner.ran {
		got = append(got, ran.Args)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("restic was run with %q, want %q", got, want)
	}
}

func TestAFailedRestoreSaysWhichFileFailed(t *testing.T) {
	last := `{"message_type":"exit_error","code":1,"message":"Fatal: There were 2 errors"}`
	for name, tt := range map[string]struct {
		stderr  string
		want    string
		damaged bool
	}{
		"a file is named": {`{"message_type":"error","error":{"message":"no space for /level.dat"},"during":"restore"}` + "\n" +
			`{"message_type":"error","error":{"message":"no space for /region"},"during":"restore"}` + "\n" + last,
			"restic restore failed with exit code 1: Fatal: There were 2 errors: no space for /level.dat", false},
		"no file is named": {last, "restic restore failed with exit code 1: Fatal: There were 2 errors", false},
		"a corrupted backup": {`{"message_type":"error","error":{"message":"decrypting blob <data/45efc6e4> from pack 1f0c failed: ciphertext verification failed"},"during":"restore"}` + "\n" + last,
			"the store is damaged: restic restore failed with exit code 1: Fatal: There were 2 errors: decrypting blob <data/45efc6e4> from pack 1f0c failed: ciphertext verification failed. Keep the offsite copy as it is until you know how bad it is: see docs/runbooks/backup-store.md in the mc-managed repo", true},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &answers{left: []run.Result{{}, failed(1, tt.stderr)}}
			err := restic.Store{Runner: runner}.Restore(t.Context(), "1f0c", "/data/copy")
			if err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			if got := errors.Is(err, backup.ErrDamaged); got != tt.damaged {
				t.Errorf("got damaged %t, want %t", got, tt.damaged)
			}
		})
	}
}

func TestADamagedTerrainStoreGetsAdviceOfItsOwn(t *testing.T) {
	const advice = ". Keep its offsite copy as it is, and don't run this job again before you have followed \"The terrain's store is damaged\" in docs/runbooks/backup-store.md in the mc-managed repo"
	check := failed(1, `{"message_type":"exit_error","code":1,"message":"Fatal: repository contains errors"}`)
	err := restic.Store{Runner: &answers{left: []run.Result{check}}, Terrain: true}.Check(t.Context())
	want := "the store is damaged: restic check failed with exit code 1: Fatal: repository contains errors" + advice
	if !errors.Is(err, backup.ErrDamaged) || err.Error() != want {
		t.Errorf("a failed check: got %v, want %q", err, want)
	}

	restore := failed(1, `{"message_type":"error","error":{"message":"ciphertext verification failed"},"during":"restore"}`+"\n"+
		`{"message_type":"exit_error","code":1,"message":"Fatal: There were 1 errors"}`)
	err = restic.Store{Runner: &answers{left: []run.Result{{}, restore}}, Terrain: true}.Restore(t.Context(), "1f0c", "/data/copy")
	want = "the store is damaged: restic restore failed with exit code 1: Fatal: There were 1 errors: ciphertext verification failed" + advice
	if !errors.Is(err, backup.ErrDamaged) || err.Error() != want {
		t.Errorf("a failed restore: got %v, want %q", err, want)
	}

	err = restic.Store{Runner: &answers{left: []run.Result{check}}}.Check(t.Context())
	want = "the store is damaged: restic check failed with exit code 1: Fatal: repository contains errors. Keep the offsite copy as it is until you know how bad it is: see docs/runbooks/backup-store.md in the mc-managed repo"
	if err == nil || err.Error() != want {
		t.Errorf("the world's store: got %v, want %q", err, want)
	}
}

func TestSaveKeepsAWholeBackupAndSaysThatItIsNew(t *testing.T) {
	runner := &answers{left: []run.Result{
		{}, // unlock
		{Stdout: []byte(`{"message_type":"summary","snapshot_id":"1f0c"}`)},
	}}
	saved, err := restic.Store{Runner: runner}.Save(t.Context(), backup.Backup{Folder: "/data/world"})
	if err != nil || saved != (backup.Saved{ID: "1f0c", New: true}) {
		t.Errorf("got %+v, %v, want the new backup 1f0c", saved, err)
	}
	if len(runner.ran) != 2 {
		t.Errorf("got the calls %+v, want none after the backup", runner.ran)
	}
}

func TestCheckPassesOnlyAStoreThatResticCouldCheck(t *testing.T) {
	check := func(left ...run.Result) error {
		return restic.Store{Runner: &answers{left: left}}.Check(t.Context())
	}
	if err := check(run.Result{}); err != nil {
		t.Errorf("a sound store: got %v", err)
	}
	if err := check(failed(1, `{"message_type":"exit_error","code":1,"message":"Fatal: repository contains errors"}`)); !errors.Is(err, backup.ErrDamaged) {
		t.Errorf("got %v, want a damaged store", err)
	}
	// With no answer left, the runner can't run restic at all.
	if err := check(); err == nil || err.Error() != "no answer left" {
		t.Errorf("got %v, want the runner's error", err)
	}
}

// tagged is what restic tag prints when it changed one backup for each new ID.
func tagged(ids ...string) run.Result {
	var out strings.Builder
	for _, id := range ids {
		fmt.Fprintf(&out, `{"message_type":"changed","old_snapshot_id":"0000","new_snapshot_id":%q}`+"\n", id)
	}
	fmt.Fprintf(&out, `{"message_type":"summary","changed_snapshots":%d}`+"\n", len(ids))
	return run.Result{Stdout: []byte(out.String())}
}

// tagArgs are the arguments of a call of restic tag on the store in /backups.
func tagArgs(more ...string) []string {
	return append([]string{"--repo=/backups", "--insecure-no-password", "--no-cache", "--json", "tag", "--retry-lock=5m"}, more...)
}

func TestProtectSetsExactlyTheBackupsTags(t *testing.T) {
	for name, tt := range map[string]struct {
		release string
		want    []string
	}{
		"of a release": {"26.3-20261220-1000", tagArgs("--set=version=26.3", "--set=data-version=5000", "--set=release=26.3-20261220-1000",
			"--set=protected", "--set=protected-on=2026-12-22", "1f0c")},
		"of no release": {"", tagArgs("--set=version=26.3", "--set=data-version=5000", "--set=protected", "--set=protected-on=2026-12-22", "1f0c")},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &answers{left: []run.Result{tagged("2e3d")}}
			id, err := restic.Store{Runner: runner, Folder: "/backups"}.Protect(t.Context(), wire.Snapshot{
				ID: "1f0c", Version: wire.GameVersion{Name: "26.3", DataVersion: 5000}, Release: tt.release,
				ProtectedOn: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC),
			})
			if err != nil || id != "2e3d" {
				t.Errorf("got %q, %v, want the new ID 2e3d", id, err)
			}
			if got := runner.ran[0].Args; !slices.Equal(got, tt.want) {
				t.Errorf("restic was run with %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUnprotectRemovesTheProtectionAndEachDayOnce(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	runner := &answers{left: []run.Result{tagged("a", "b", "c")}}
	err := restic.Store{Runner: runner, Folder: "/backups"}.Unprotect(t.Context(),
		wire.Snapshot{ID: "1f0c", ProtectedOn: day(20)}, wire.Snapshot{ID: "2e3d", ProtectedOn: day(22)}, wire.Snapshot{ID: "9c8d", ProtectedOn: day(20)})
	if err != nil {
		t.Fatal(err)
	}
	want := tagArgs("--remove=protected", "--remove=protected-on=2026-12-20", "--remove=protected-on=2026-12-22", "1f0c", "2e3d", "9c8d")
	if got := runner.ran[0].Args; !slices.Equal(got, want) {
		t.Errorf("restic was run with %q, want %q", got, want)
	}
}

func TestUnprotectOfNoBackupRunsNothing(t *testing.T) {
	runner := &answers{}
	if err := (restic.Store{Runner: runner, Folder: "/backups"}).Unprotect(t.Context()); err != nil || len(runner.ran) != 0 {
		t.Errorf("got %v and the calls %+v, want neither", err, runner.ran)
	}
}

func TestATagThatChangesTooFewBackupsFails(t *testing.T) {
	answer := run.Result{
		Stdout: []byte(`{"message_type":"summary","changed_snapshots":0}`),
		Stderr: []byte("unable to modify the tags\n"),
	}
	store := restic.Store{Runner: &answers{left: []run.Result{answer, answer}}, Folder: "/backups"}
	want := "restic tag changed 0 of 1 backups: unable to modify the tags"
	if id, err := store.Protect(t.Context(), wire.Snapshot{ID: "1f0c"}); err == nil || err.Error() != want || id != "" {
		t.Errorf("protecting: got %q, %v, want %q", id, err, want)
	}
	if err := store.Unprotect(t.Context(), wire.Snapshot{ID: "1f0c"}); err == nil || err.Error() != want {
		t.Errorf("unprotecting: got %v, want %q", err, want)
	}
}
