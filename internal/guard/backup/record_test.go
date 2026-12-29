package backup_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/backup/backuptest"
	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// job is a job that keeps a record, ready to run.
type job struct {
	attempt backup.Attempt
	work    func(context.Context) (backup.Saved, error)
}

// backingUp is night's job, after change.
func backingUp(change func(*backuptest.World, *backuptest.Store)) job {
	routine, world, store := night()
	if change != nil {
		change(world, store)
	}
	return job{backup.Attempt{Kind: wire.RunBackup, Began: routine.Today}, routine.Run}
}

// protecting is protection's job, after change.
func protecting(change func(*backuptest.World, *backuptest.Store)) job {
	p, world, store := protection()
	if change != nil {
		change(world, store)
	}
	return job{backup.Attempt{Kind: wire.RunProtect, For: p.NextRelease, Began: p.Today},
		func(ctx context.Context) (backup.Saved, error) {
			got, err := p.Run(ctx)
			return got.Saved, err
		}}
}

// puttingBack is undoing's job, after change.
func puttingBack(t *testing.T, change func(*backuptest.World, *backuptest.Store)) job {
	t.Helper()
	u, world, store, _ := undoing(t)
	if change != nil {
		change(world, store)
	}
	return job{backup.Attempt{Kind: wire.RunUndo, For: u.ID, Began: today},
		func(ctx context.Context) (backup.Saved, error) {
			got, err := u.Run(ctx)
			return backup.Saved{ID: got.Backup}, err
		}}
}

// jobs makes each job that keeps a record, after change.
var jobs = map[string]func(*testing.T, func(*backuptest.World, *backuptest.Store)) job{
	"backup":  func(_ *testing.T, change func(*backuptest.World, *backuptest.Store)) job { return backingUp(change) },
	"protect": func(_ *testing.T, change func(*backuptest.World, *backuptest.Store)) job { return protecting(change) },
	"undo":    puttingBack,
}

// errInUse is why a store's call failed that waited for its lock in vain.
var errInUse = errors.New("the store was still in use")

// missingStore is a store that isn't there.
func missingStore(_ *backuptest.World, s *backuptest.Store) { s.StoreID = "" }

func TestHowEachJobEndedIsRecorded(t *testing.T) {
	for name, tt := range map[string]struct {
		job   func(*testing.T) job
		want  wire.Run // without For and At, which come from the attempt
		says  string   // how the job's failure starts, or "" when it is done
		cause error    // what errors.Is finds in the failure
	}{
		"backup makes a backup": {
			job:  func(*testing.T) job { return backingUp(nil) },
			want: wire.Run{Outcome: wire.OutcomeDone, Backup: backuptest.NewID},
		},
		"backup finds no store": {
			job:   func(*testing.T) job { return backingUp(missingStore) },
			want:  wire.Run{Outcome: wire.OutcomeRefused, Failure: wire.FailureNoStore},
			says:  "the backup refused: ",
			cause: backup.ErrNoStore,
		},
		"backup finds a damaged store": {
			job: func(*testing.T) job {
				return backingUp(func(_ *backuptest.World, s *backuptest.Store) { s.Damaged = true })
			},
			want:  wire.Run{Outcome: wire.OutcomeFailed, Failure: wire.FailureDamaged, Backup: backuptest.NewID},
			says:  "the backup failed: ",
			cause: backup.ErrDamaged,
		},
		"backup saves the world, and the store is in use after it": {
			job: func(*testing.T) job {
				return backingUp(func(_ *backuptest.World, s *backuptest.Store) { s.TrimErr = errInUse })
			},
			want:  wire.Run{Outcome: wire.OutcomeFailed, Failure: wire.FailureOther, Backup: backuptest.NewID},
			says:  "what follows the backup failed: the world is saved, in backup " + backuptest.NewID + ", but ",
			cause: errInUse,
		},
		"backup is stopped with its container": {
			job: func(*testing.T) job {
				return backingUp(func(_ *backuptest.World, s *backuptest.Store) { s.SaveErr = context.Canceled })
			},
			want:  wire.Run{Outcome: wire.OutcomeFailed, Failure: wire.FailureOther},
			says:  "the backup failed: ",
			cause: context.Canceled,
		},
		"protect makes a backup": {
			job:  func(*testing.T) job { return protecting(nil) },
			want: wire.Run{Outcome: wire.OutcomeDone, Backup: backuptest.NewID + "+"},
		},
		"protect finds no world after the first release": {
			job: func(*testing.T) job {
				return protecting(func(w *backuptest.World, _ *backuptest.Store) { w.Missing = true })
			},
			want:  wire.Run{Outcome: wire.OutcomeRefused, Failure: wire.FailureNoWorld},
			says:  "protect refused: ",
			cause: backup.ErrNoWorld,
		},
		"undo puts a world back": {
			job:  func(t *testing.T) job { return puttingBack(t, nil) },
			want: wire.Run{Outcome: wire.OutcomeDone, Backup: "9a8b"},
		},
		"undo finds no backup": {
			job: func(t *testing.T) job {
				return puttingBack(t, func(_ *backuptest.World, s *backuptest.Store) { s.Backups = nil })
			},
			want: wire.Run{Outcome: wire.OutcomeRefused, Failure: wire.FailureNothingToUndo},
			says: "undo refused: ",
		},
	} {
		t.Run(name, func(t *testing.T) {
			j := tt.job(t)
			kept := runs.In(t.TempDir())
			saved, err := j.work(t.Context())
			run, err := j.attempt.Record(kept, saved, err)
			want := tt.want
			want.For, want.At = j.attempt.For, j.attempt.Began
			last, lastErr := kept.Last()
			if lastErr != nil || last[j.attempt.Kind] != want || run != want {
				t.Errorf("recorded %+v, %v, returned %+v, want %+v", last[j.attempt.Kind], lastErr, run, want)
			}
			failed := j.attempt.Failed(run, err)
			if tt.says == "" {
				if failed != nil {
					t.Errorf("got %v, want the job to be done", failed)
				}
				return
			}
			var problem *backup.Problem
			if failed == nil || !strings.HasPrefix(failed.Error(), tt.says) {
				t.Fatalf("got %v, want it to start %q", failed, tt.says)
			}
			if tt.cause != nil && !errors.Is(failed, tt.cause) {
				t.Errorf("got %v, want %v in it", failed, tt.cause)
			}
			if tt.want.Outcome == wire.OutcomeRefused && !errors.As(failed, &problem) {
				t.Errorf("got %v, want a Problem in it", failed)
			}
		})
	}
}

func TestARunLeavesTheRecordsOfTheOtherJobs(t *testing.T) {
	for name, ready := range jobs {
		t.Run(name, func(t *testing.T) {
			kept := runs.In(t.TempDir())
			before := map[wire.RunKind]wire.Run{}
			for _, kind := range []wire.RunKind{wire.RunBackup, wire.RunProtect, wire.RunUndo} {
				before[kind] = wire.Run{For: "earlier " + string(kind), At: today.AddDate(0, 0, -1), Outcome: wire.OutcomeDone}
				if err := kept.Record(kind, before[kind]); err != nil {
					t.Fatal(err)
				}
			}
			j := ready(t, nil)
			saved, err := j.work(t.Context())
			run, err := j.attempt.Record(kept, saved, err)
			if err != nil {
				t.Fatal(err)
			}
			last, err := kept.Last()
			if err != nil {
				t.Fatal(err)
			}
			for kind, earlier := range before {
				want := earlier
				if kind == j.attempt.Kind {
					want = run
				}
				if last[kind] != want {
					t.Errorf("%s: got %+v, want %+v", kind, last[kind], want)
				}
			}
		})
	}
}

func TestAJobWhoseRunCannotBeRecordedFails(t *testing.T) {
	const damaged = `{"format": 99}`
	for name, ready := range jobs {
		what := "how this backup ended couldn't be recorded"
		if name == "undo" {
			what = "how this undo ended couldn't be recorded"
		}
		says := name
		if name == "backup" {
			says = "the backup"
		}
		for after, tt := range map[string]struct {
			change func(*backuptest.World, *backuptest.Store)
			says   string
			ended  wire.Outcome // how the work ended, whatever became of the record
			also   error        // what else errors.Is finds in the failure
		}{
			"work that went well": {says: says + " failed: ", ended: wire.OutcomeDone},
			"a refusal":           {change: missingStore, says: says + " refused: ", ended: wire.OutcomeRefused, also: backup.ErrNoStore},
		} {
			t.Run(name+" after "+after, func(t *testing.T) {
				data := t.TempDir()
				worldtest.Write(t, damaged, data, "mcs", "runs")
				j := ready(t, tt.change)
				saved, err := j.work(t.Context())
				run, err := j.attempt.Record(runs.In(data), saved, err)
				if run.Outcome != tt.ended {
					t.Errorf("returned %+v, want the outcome %q", run, tt.ended)
				}
				failed := j.attempt.Failed(run, err)
				if failed == nil || !strings.HasPrefix(failed.Error(), tt.says) || !strings.Contains(failed.Error(), what) {
					t.Fatalf("got %v, want it to start %q and say %q", failed, tt.says, what)
				}
				if tt.also != nil && !errors.Is(failed, tt.also) {
					t.Errorf("got %v, want %v in it", failed, tt.also)
				}
				if got, err := os.ReadFile(filepath.Join(data, "mcs", "runs")); err != nil || string(got) != damaged {
					t.Errorf("the record holds %q, %v, want it left as %q", got, err, damaged)
				}
			})
		}
	}
}
