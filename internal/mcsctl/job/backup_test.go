package job_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/job/jobtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// asShown is how the tests have a time shown.
func asShown(t time.Time) string { return "<" + t.Format(time.RFC3339) + ">" }

func TestHowABackupEnded(t *testing.T) {
	started := time.Date(2026, 12, 22, 21, 30, 0, 0, time.UTC)
	before, after := started.Add(-23*time.Hour), started.Add(7*time.Minute)
	record := func(outcome wire.Outcome, failure wire.Failure, backup string) wire.Run {
		return wire.Run{At: started.Add(9 * time.Minute), Outcome: outcome, Failure: failure, Backup: backup}
	}
	done := func(backup string) wire.Run { return record(wire.OutcomeDone, "", backup) }
	lastNight := wire.Run{At: before, Outcome: wire.OutcomeDone, Backup: "old"}
	noSuchBackup := []string{"says that the backup is done", "its report shows no such backup"}
	for name, tt := range map[string]struct {
		succeeded bool
		run       wire.Run // none when zero
		said      string
		why       []string // parts of the error, or none for a success
	}{
		"succeeded, done with a new backup": {
			succeeded: true, run: done("new"),
			said: "The backup was made at " + asShown(after) + ".",
		},
		"succeeded, done with a backup made when the job started": {
			succeeded: true, run: done("at the start"),
			said: "The backup was made at " + asShown(started) + ".",
		},
		"succeeded, done with a backup from before it": {
			succeeded: true, run: done("old"),
			said: "The world hasn't changed since the backup made at " + asShown(before) + ", so that one still holds all of it.",
		},
		"succeeded, no such run": {
			succeeded: true,
			why:       []string{"says that the backup succeeded, but mcs-guard has no record of it", "`journalctl -n 50 -t mcs-guard`"},
		},
		"succeeded, only last night's run": {
			succeeded: true, run: lastNight,
			why: []string{"mcs-guard has no record of it", "`journalctl -n 50 -t mcs-guard`"},
		},
		"failed, no such run": {
			why: []string{"failed, and mcs-guard has no record of it, so it may not have run at all", "`sudo docker compose -p doco-cd logs`"},
		},
		"failed, only last night's run": {
			run: lastNight,
			why: []string{"may not have run at all", "`sudo docker compose -p doco-cd logs`"},
		},
		"failed, refused": {
			run: record(wire.OutcomeRefused, wire.FailureNoStore, ""),
			why: []string{"refused: " + job.Why(wire.FailureNoStore)},
		},
		"failed, failed": {
			run: record(wire.OutcomeFailed, wire.FailureDamaged, ""),
			why: []string{"failed: " + job.Why(wire.FailureDamaged)},
		},
		"failed, after it saved the world": {
			run: record(wire.OutcomeFailed, wire.FailureOther, "new"),
			why: []string{"saved the world, but cleaning up or checking the store after it failed: " + job.Why(wire.FailureOther)},
		},
		"failed, with the store damaged after it saved the world": {
			run: record(wire.OutcomeFailed, wire.FailureDamaged, "new"),
			why: []string{"the backup on Block Party failed: " + job.Why(wire.FailureDamaged)},
		},
		"succeeded, done with a backup that isn't listed": {succeeded: true, run: done("gone"), why: noSuchBackup},
		"succeeded, done with no backup named":            {succeeded: true, run: done(""), why: noSuchBackup},
		"failed, done with a backup that isn't listed":    {run: done("gone"), why: noSuchBackup},
		"failed, done with a new backup": {
			run: done("new"),
			why: []string{"is backed up", "the job failed, so the game may not be running again", "`mcsctl status`"},
		},
	} {
		status := wire.Status{Snapshots: []wire.Snapshot{{ID: "old", Time: before}, {ID: "at the start", Time: started}, {ID: "new", Time: after}}}
		if tt.run != (wire.Run{}) {
			status.LastRun = map[wire.RunKind]wire.Run{wire.RunBackup: tt.run}
		}
		host := &jobtest.Host{Ended: job.Ended{Succeeded: tt.succeeded, Started: started, Status: status}}
		said, err := job.BackUp(context.Background(), host, "Block Party", asShown)
		if want := []wire.RunKind{wire.RunBackup}; !slices.Equal(host.Ran, want) {
			t.Errorf("%s: ran the jobs %v, want %v", name, host.Ran, want)
		}
		if tt.why == nil {
			if err != nil || said != tt.said {
				t.Errorf("%s: got %q, %v, want %q", name, said, err, tt.said)
			}
			continue
		}
		if err == nil || said != "" {
			t.Errorf("%s: got %q, %v, want only an error", name, said, err)
			continue
		}
		for _, part := range append(tt.why, "on Block Party") {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: got %q, want it to have %q", name, err, part)
			}
		}
	}
}

func TestABackupWhoseJobGivesNoEnd(t *testing.T) {
	for name, tt := range map[string]struct {
		err  error
		want string
	}{
		"the job couldn't be started": {
			errors.New("no such job"),
			"the backup on Block Party didn't start: no such job",
		},
		"contact was lost while the job was going": {
			job.Unknown("contact was lost"),
			"it isn't known how the backup on Block Party went: contact was lost\n`mcsctl status` shows the last backup",
		},
	} {
		said, err := job.BackUp(context.Background(), &jobtest.Host{Err: tt.err}, "Block Party", asShown)
		if said != "" || !errors.Is(err, tt.err) || err.Error() != tt.want {
			t.Errorf("%s: got %q, %v, want the error %q around the host's", name, said, err, tt.want)
		}
	}
}
