package job_test

import (
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/job/jobtest"
	"github.com/andycondon/mc-managed/internal/runbook"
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

func TestAdviceSaysWhatToDo(t *testing.T) {
	log := "`journalctl -n 50 -t mcs-guard` on the host shows it"
	for failure, want := range map[wire.Failure]string{
		wire.FailureNotAsked:      "The host may not have applied the commit that asks for it: `sudo docker compose -p doco-cd logs` on the host shows why",
		wire.FailureNoStore:       "Look for the store first, such as on a disk that isn't mounted, and never make a new one in its place: see " + runbook.BackupStore,
		wire.FailureWrongStore:    "Put the right store back, and change MCS_STORE_ID only if you mean to change stores: see " + runbook.BackupStore,
		wire.FailureRunning:       "The job needs it stopped, and Doco-CD should have done that: `sudo docker compose -p doco-cd logs` on the host shows its log",
		wire.FailureCutShort:      "Once the game is up, look over the world, then run the same command again, which stops the game afresh. If it stopped as it should, check that the compose file doesn't turn ENABLE_RCON off, since Minecraft 26.3 and newer show a finished save only with it on. If the game won't stay up, see " + runbook.CrashingGame,
		wire.FailureUnknown:       "The world may be missing or damaged, so keep the game from making a new one: see " + runbook.Restore,
		wire.FailureNoWorld:       "Put the world back before the game starts, or it makes a new one in its place: see " + runbook.StuckHold,
		wire.FailureNewer:         "Release that version or a newer one, or go back with `mcsctl undo`",
		wire.FailureNothingToUndo: "Name another release to `mcsctl undo`, or restore a backup: see " + runbook.Restore,
		wire.FailureOutOfRoom:     "Free room on the host's disk, such as from set-aside worlds that you no longer need, then run it again",
		wire.FailureDamaged:       "Keep the offsite copy as it is until you know how bad it is: see " + runbook.BackupStore,
		wire.FailureUndoFailed:    log + ". Keep the game stopped and run the same undo again. If that fails too, see " + runbook.StuckHold,
		wire.FailureOther:         log,
		"from-a-newer-guard":      log,
	} {
		if got := job.Advice(failure); got != want {
			t.Errorf("%s: got %q, want %q", failure, got, want)
		}
	}
}
