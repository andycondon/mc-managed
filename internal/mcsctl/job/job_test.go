package job_test

import (
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/job/jobtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestTheFakeHostKeepsTheContract(t *testing.T) {
	jobtest.TestHost(t, func(_ *testing.T, is jobtest.Host) job.Host { return &is })
}

func TestOnlyARecordOfThisRunCounts(t *testing.T) {
	started := time.Date(2026, 12, 22, 21, 0, 0, 700_000_000, time.UTC)
	lastNight, after := started.Add(-17*time.Hour), started.Add(5*time.Minute)
	record := func(at time.Time, outcome wire.Outcome) map[wire.RunKind]wire.Run {
		return map[wire.RunKind]wire.Run{wire.RunBackup: {At: at, Outcome: outcome}}
	}
	for name, tt := range map[string]struct {
		succeeded bool
		lastRun   map[wire.RunKind]wire.Run
		want      bool
	}{
		"it is done":                    {true, record(after, wire.OutcomeDone), true},
		"it refused":                    {false, record(after, wire.OutcomeRefused), true},
		"it failed":                     {false, record(after, wire.OutcomeFailed), true},
		"its time is cut to the second": {true, record(started.Truncate(time.Second), wire.OutcomeDone), true},
		"it couldn't run, and last night's is done": {false, record(lastNight, wire.OutcomeDone), false},
		"it couldn't run, and last night's failed":  {false, record(lastNight, wire.OutcomeFailed), false},
		"it is done, but the job failed":            {false, record(after, wire.OutcomeDone), true},
		"it succeeded, and only last night's shows": {true, record(lastNight, wire.OutcomeDone), false},
		"there was never a backup":                  {false, map[wire.RunKind]wire.Run{wire.RunUndo: {At: after, Outcome: wire.OutcomeFailed}}, false},
	} {
		ended := job.Ended{Succeeded: tt.succeeded, Started: started, Status: wire.Status{LastRun: tt.lastRun}}
		run, ok := ended.Run(wire.RunBackup)
		if ok != tt.want || (ok && run != tt.lastRun[wire.RunBackup]) || (!ok && run != wire.Run{}) {
			t.Errorf("%s: got %+v, %v, want %v", name, run, ok, tt.want)
		}
	}
}

func TestWhySaysWhatWentWrongAndWhatToDo(t *testing.T) {
	for failure, want := range map[wire.Failure]string{
		wire.FailureNotAsked:      "nothing was asked of it",
		wire.FailureUnknown:       "it can't tell which Minecraft saved the world",
		wire.FailureNoWorld:       "there is no world",
		wire.FailureNewer:         "a newer Minecraft saved the world",
		wire.FailureNothingToUndo: "the release to go back to has no protected backup",
		wire.FailureUndoFailed:    "the job's log there says why",
		wire.FailureWrongStore:    "the backup store isn't the expected one",
		wire.FailureRunning:       "the game was still running",
		wire.FailureDamaged:       "the backup store is damaged",
	} {
		if got := job.Why(failure); got != want+". "+job.Advice(failure) {
			t.Errorf("%s: got %q, want %q and the advice", failure, got, want)
		}
	}
}
