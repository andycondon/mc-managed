package report_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/mcsctl/report/reporttest"
	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestTheFakeHostKeepsTheContract(t *testing.T) {
	reporttest.TestHost(t, func(_ *testing.T, is reporttest.Host) report.Host { return &is })
}

func TestFetchKeepsTheLastStatusUntilThereIsANewOne(t *testing.T) {
	last := &wire.Status{At: time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC), Game: wire.GameUp}
	fresh := wire.Status{At: time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC), Game: wire.GameDown}
	earlier := wire.Status{At: time.Date(2026, 12, 22, 19, 0, 0, 0, time.UTC), Game: wire.GameUp} // the host's clock was set back
	lost := errors.New("lost")
	for name, tt := range map[string]struct {
		host reporttest.Host
		want report.Report
	}{
		"a new one":          {reporttest.Host{Status: fresh}, report.Report{Guard: &fresh, New: true}},
		"a job is running":   {reporttest.Host{Job: "backup"}, report.Report{Guard: last, Job: "backup"}},
		"the host is silent": {reporttest.Host{Err: lost}, report.Report{Guard: last, Err: lost}},
		"the last one again": {reporttest.Host{Status: *last}, report.Report{Guard: last, Err: errors.New("it gave the last one again: check the exchange-folder setting")}},
		"an earlier one":     {reporttest.Host{Status: earlier}, report.Report{Guard: &earlier, New: true}},
	} {
		var kept, wantKept []wire.Status
		if tt.want.New {
			wantKept = []wire.Status{*tt.want.Guard}
		}
		got := report.Fetch(t.Context(), &tt.host, last, func(s wire.Status) { kept = append(kept, s) })
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %+v, want %+v", name, got, tt.want)
		}
		if !reflect.DeepEqual(kept, wantKept) {
			t.Errorf("%s: kept %+v, want %+v", name, kept, wantKept)
		}
	}
}

func TestTheLastTrimIsTheLastGoodBackupJob(t *testing.T) {
	at := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	backup := func(o wire.Outcome) report.Report {
		return report.Report{Guard: &wire.Status{LastRun: map[wire.RunKind]wire.Run{wire.RunBackup: {At: at, Outcome: o}}}}
	}
	for name, tt := range map[string]struct {
		report report.Report
		want   time.Time
	}{
		"it was done":        {backup(wire.OutcomeDone), at},
		"it failed":          {backup(wire.OutcomeFailed), time.Time{}},
		"it refused":         {backup(wire.OutcomeRefused), time.Time{}},
		"it never ran":       {report.Report{Guard: &wire.Status{}}, time.Time{}},
		"never a report yet": {report.Report{}, time.Time{}},
	} {
		if got := tt.report.LastTrim(); !got.Equal(tt.want) {
			t.Errorf("%s: got %s, want %s", name, got, tt.want)
		}
	}
}

func TestWarnings(t *testing.T) {
	old := wire.Warning{ID: wire.WarningBackupOld, Text: "the newest backup is too old"}
	down := wire.Warning{ID: report.GameDown, Text: "the game is down"}
	crashed := wire.Warning{ID: report.GameDown, Text: "the game is down, and its last stop was cut short, as after a crash"}
	silent := wire.Warning{ID: report.Unhealthy, Text: "the game is still starting, or stuck: it has its world open, and doesn't answer"}
	held := wire.Warning{ID: report.Held, Text: "the game is held: a release or undo is going on, or didn't finish. If none is going on, run the same command again to finish it"}
	cut := wire.World{LastStop: wire.StopCut}
	for name, tt := range map[string]struct {
		report report.Report
		want   []wire.Warning
	}{
		"all is well":                         {report.Report{Guard: &wire.Status{Game: wire.GameUp}}, nil},
		"up, after a stop that was cut short": {report.Report{Guard: &wire.Status{Game: wire.GameUp, World: cut}}, nil},
		"the host reports an old backup":      {report.Report{Guard: &wire.Status{Game: wire.GameUp, Warnings: []wire.Warning{old}}}, []wire.Warning{old}},
		"down":                                {report.Report{Guard: &wire.Status{Game: wire.GameDown}}, []wire.Warning{down}},
		"down after a cut-short stop":         {report.Report{Guard: &wire.Status{Game: wire.GameDown, World: cut}}, []wire.Warning{crashed}},
		"down for a job":                      {report.Report{Job: "backup", Guard: &wire.Status{Game: wire.GameDown, World: cut}}, nil},
		"silent":                              {report.Report{Guard: &wire.Status{Game: wire.GameSilent}}, []wire.Warning{silent}},
		"held":                                {report.Report{Held: true, Guard: &wire.Status{Game: wire.GameDown}}, []wire.Warning{held}},
		"down, and maybe held":                {report.Report{HeldErr: errors.New("no clone"), Guard: &wire.Status{Game: wire.GameDown}}, []wire.Warning{down}},
		"held, and a job is running":          {report.Report{Held: true, Job: "protect", Guard: &wire.Status{Game: wire.GameDown}}, nil},
		"held, and never a report":            {report.Report{Held: true}, []wire.Warning{held}},
		"never a report":                      {report.Report{}, nil},
		"several":                             {report.Report{Guard: &wire.Status{Game: wire.GameDown, Warnings: []wire.Warning{old}}}, []wire.Warning{down, old}},
	} {
		if got := tt.report.Warnings(); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %v, want %v", name, got, tt.want)
		}
	}
}

func TestAllWell(t *testing.T) {
	well := &wire.Status{Game: wire.GameUp}
	warned := &wire.Status{Game: wire.GameUp, Warnings: []wire.Warning{{ID: wire.WarningBackupOld, Text: "the newest backup is too old"}}}
	for name, tt := range map[string]struct {
		report report.Report
		want   bool
	}{
		"a new report with no warning":                      {report.Report{Guard: well, New: true}, true},
		"a new report with a warning":                       {report.Report{Guard: warned, New: true}, false},
		"the host gives no new report":                      {report.Report{Guard: well, Err: errors.New("lost")}, false},
		"the infra repo can't say whether the game is held": {report.Report{Guard: well, New: true, HeldErr: errors.New("no clone")}, false},
		"a job is running, with no warning":                 {report.Report{Guard: well, Job: "backup"}, true},
		"a new report of a game that is held":               {report.Report{Guard: well, New: true, Held: true}, false},
		"a new report of a game that is down, and not held": {report.Report{Guard: &wire.Status{Game: wire.GameDown}, New: true}, false},
		"a new report of a game that doesn't answer":        {report.Report{Guard: &wire.Status{Game: wire.GameSilent}, New: true}, false},
	} {
		if got := tt.report.AllWell(); got != tt.want {
			t.Errorf("%s: got %t, want %t", name, got, tt.want)
		}
	}
}

func TestTheAdviceForAJobThatFailed(t *testing.T) {
	failed := func(why wire.Failure) wire.Run { return wire.Run{Outcome: wire.OutcomeFailed, Failure: why} }
	refused := func(why wire.Failure) wire.Run { return wire.Run{Outcome: wire.OutcomeRefused, Failure: why} }
	warning := func(text string) wire.Warning { return wire.Warning{ID: wire.WarningBackupFailed, Text: text} }
	type runs = map[wire.RunKind]wire.Run
	for name, tt := range map[string]struct {
		lastRun  runs
		warnings []wire.Warning
		want     []string // the advice under each warning
	}{
		"backup, the backup store is missing": {
			runs{wire.RunBackup: refused(wire.FailureNoStore)},
			[]wire.Warning{warning("the last backup failed: the backup store is missing")},
			[]string{job.Advice(wire.FailureNoStore)}},
		"protect, a newer Minecraft saved the world": {
			runs{wire.RunProtect: refused(wire.FailureNewer)},
			[]wire.Warning{warning("worded some other way")},
			[]string{job.Advice(wire.FailureNewer)}},
		"undo, it couldn't finish": {
			runs{wire.RunUndo: failed(wire.FailureUndoFailed), wire.RunBackup: {Outcome: wire.OutcomeDone}},
			[]wire.Warning{warning("the last undo failed: it couldn't finish, so run it again")},
			[]string{job.Advice(wire.FailureUndoFailed)}},
		"two jobs failed": {
			runs{wire.RunBackup: refused(wire.FailureOutOfRoom), wire.RunUndo: failed(wire.FailureUndoFailed)},
			[]wire.Warning{warning("the last undo, says the first"), warning("the last backup, says the second")},
			[]string{job.Advice(wire.FailureOutOfRoom), job.Advice(wire.FailureUndoFailed)}},
		"a protect that ran too early, and a failed backup": {
			runs{wire.RunBackup: refused(wire.FailureCutShort), wire.RunProtect: refused(wire.FailureRunning)},
			[]wire.Warning{warning("the last backup failed: the game's last stop was cut short")},
			[]string{job.Advice(wire.FailureCutShort)}},
		"a protect that wasn't asked for, and a failed backup": {
			runs{wire.RunBackup: refused(wire.FailureCutShort), wire.RunProtect: refused(wire.FailureNotAsked)},
			[]wire.Warning{warning("something failed")},
			[]string{job.Advice(wire.FailureCutShort)}},
		"an undo that ran too early, and a failed backup": {
			runs{wire.RunBackup: refused(wire.FailureNoStore), wire.RunUndo: refused(wire.FailureRunning)},
			[]wire.Warning{warning("something failed")},
			[]string{job.Advice(wire.FailureNoStore)}},
		"an undo that wasn't asked for, and a failed backup": {
			runs{wire.RunBackup: refused(wire.FailureNoStore), wire.RunUndo: refused(wire.FailureNotAsked)},
			[]wire.Warning{warning("something failed")},
			[]string{job.Advice(wire.FailureNoStore)}},
		"a backup that met a running game": {
			runs{wire.RunBackup: refused(wire.FailureRunning)},
			[]wire.Warning{warning("the last backup failed: the game was still running")},
			[]string{job.Advice(wire.FailureRunning)}},
		"all three jobs failed": {
			runs{wire.RunUndo: failed(wire.FailureUndoFailed), wire.RunProtect: refused(wire.FailureNoWorld), wire.RunBackup: failed(wire.FailureDamaged)},
			[]wire.Warning{warning("one"), warning("two"), warning("three")},
			[]string{job.Advice(wire.FailureDamaged), job.Advice(wire.FailureNoWorld), job.Advice(wire.FailureUndoFailed)}},
		"more warnings than failed jobs": {
			runs{wire.RunBackup: refused(wire.FailureNoStore)},
			[]wire.Warning{warning("one"), warning("two")},
			[]string{"", ""}},
		"fewer warnings than failed jobs": {
			runs{wire.RunBackup: refused(wire.FailureNoStore), wire.RunUndo: failed(wire.FailureUndoFailed)},
			[]wire.Warning{warning("the last undo failed: it couldn't finish, so run it again")},
			[]string{""}},
	} {
		r := report.Report{Guard: &wire.Status{Game: wire.GameUp, LastRun: tt.lastRun, Warnings: tt.warnings}}
		var want []report.Attention
		for i, w := range tt.warnings {
			want = append(want, report.Attention{Warning: w, Advice: tt.want[i]})
		}
		if got := r.Attention(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
}

func TestHowLongARefusedReleaseIsWarnedOf(t *testing.T) {
	at := time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)
	run := func(hours int, o wire.Outcome, f wire.Failure) wire.Run {
		return wire.Run{At: at.Add(time.Duration(hours) * time.Hour), Outcome: o, Failure: f}
	}
	protect := wire.Warning{ID: wire.WarningBackupFailed, Text: "the last protect failed: the game's last stop was cut short"}
	undo := wire.Warning{ID: wire.WarningBackupFailed, Text: "the last undo failed: it couldn't finish, so run it again"}
	oldCopy := wire.Warning{ID: wire.WarningCopyOld, Text: "the newest offsite copy is too old"}
	held := wire.Warning{ID: report.Held, Text: "the game is held: a release or undo is going on, or didn't finish. If none is going on, run the same command again to finish it"}
	refused := run(0, wire.OutcomeRefused, wire.FailureCutShort)
	later := run(7, wire.OutcomeDone, "")
	type runs = map[wire.RunKind]wire.Run
	for name, tt := range map[string]struct {
		runs    runs
		held    bool
		heldErr error
		given   []wire.Warning
		want    []wire.Warning
	}{
		"no backup since": {
			runs: runs{wire.RunProtect: refused}, given: []wire.Warning{protect}, want: []wire.Warning{protect}},
		"a good backup from before it": {
			runs: runs{wire.RunProtect: refused, wire.RunBackup: run(-17, wire.OutcomeDone, "")}, given: []wire.Warning{protect}, want: []wire.Warning{protect}},
		"a later backup that failed": {
			runs: runs{wire.RunProtect: refused, wire.RunBackup: run(7, wire.OutcomeFailed, wire.FailureOther)}, given: []wire.Warning{protect, protect}, want: []wire.Warning{protect, protect}},
		"a later good backup": {
			runs: runs{wire.RunProtect: refused, wire.RunBackup: later}, given: []wire.Warning{protect}},
		"a later good backup, after a release that failed": {
			runs: runs{wire.RunProtect: run(0, wire.OutcomeFailed, wire.FailureOther), wire.RunBackup: later}, given: []wire.Warning{protect}},
		"a later good backup, with the game still held": {
			runs: runs{wire.RunProtect: refused, wire.RunBackup: later}, held: true, given: []wire.Warning{protect}, want: []wire.Warning{held, protect}},
		"a later good backup, and nobody knows if the game is held": {
			runs: runs{wire.RunProtect: refused, wire.RunBackup: later}, heldErr: errors.New("no clone"), given: []wire.Warning{protect}, want: []wire.Warning{protect}},
		"a later good backup, with other warnings": {
			runs: runs{wire.RunProtect: refused, wire.RunBackup: later, wire.RunUndo: run(-90, wire.OutcomeFailed, wire.FailureUndoFailed)}, given: []wire.Warning{protect, undo, oldCopy}, want: []wire.Warning{undo, oldCopy}},
		"a later good backup, and a warning that no job explains": {
			runs: runs{wire.RunProtect: refused, wire.RunBackup: later}, given: []wire.Warning{protect, undo}, want: []wire.Warning{protect, undo}},
	} {
		t.Run(name, func(t *testing.T) {
			r := report.Report{Held: tt.held, HeldErr: tt.heldErr, New: true, Guard: &wire.Status{Game: wire.GameUp, LastRun: tt.runs, Warnings: tt.given}}
			if got := r.Warnings(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
			if got, want := r.AllWell(), tt.want == nil; got != want {
				t.Errorf("all well: %t, want %t", got, want)
			}
			for _, a := range r.Attention() {
				if a.Warning == undo && len(tt.given) == 3 && a.Advice != job.Advice(wire.FailureUndoFailed) {
					t.Errorf("the undo's advice is %q, want its own", a.Advice)
				}
			}
		})
	}
}

func TestTheAdviceForEachOtherWarning(t *testing.T) {
	up := func(id wire.WarningID) report.Report {
		return report.Report{Guard: &wire.Status{Game: wire.GameUp, Warnings: []wire.Warning{{ID: id, Text: "some words"}}}}
	}
	starting := "A game that is starting shows this for a few minutes. If it stays this way, see " + runbook.CrashingGame
	for name, tt := range map[string]struct {
		report report.Report
		want   string
	}{
		"the game is down":      {report.Report{Guard: &wire.Status{Game: wire.GameDown}}, starting},
		"the game is silent":    {report.Report{Guard: &wire.Status{Game: wire.GameSilent}}, starting},
		"the game is held":      {report.Report{Held: true}, "The infra repo's last commits name that command. Before you lift the hold by hand, see " + runbook.StuckHold},
		"the store":             {up(wire.WarningStoreMissing), "Look for the right store first, such as on a disk that isn't mounted, and never make a new one in its place: see " + runbook.BackupStore},
		"an old backup":         {up(wire.WarningBackupOld), "Run `mcsctl backup`, for which the game stops, and put right what it reports"},
		"an old copy":           {up(wire.WarningCopyOld), "Run `mcsctl watch` on the Mac that makes the copies: it makes one if it is due, or says why it can't"},
		"the terrain's store":   {up(wire.WarningTerrainStoreMissing), "Look for the right store first, such as on a disk that isn't mounted, and never make a new one in its place: see " + runbook.BackupStore},
		"an old terrain backup": {up(wire.WarningTerrainOld), `To run the terrain job, follow "Start the terrain backup by hand" in ` + runbook.SetupServer + ", and put right what it reports"},
		"an old terrain copy":   {up(wire.WarningTerrainCopyOld), "Run `mcsctl watch` on the Mac that makes the copies: it makes one if it is due, or says why it can't"},
		"one it doesn't know":   {up("from-a-newer-guard"), ""},
	} {
		got := tt.report.Attention()
		if len(got) != 1 || got[0].Advice != tt.want {
			t.Errorf("%s: got %+v, want the advice %q", name, got, tt.want)
		}
	}
}

func TestEachWarningAmongOthersHasItsOwnAdvice(t *testing.T) {
	backup := wire.Warning{ID: wire.WarningBackupFailed, Text: "the last backup failed: the backup store is missing"}
	undo := wire.Warning{ID: wire.WarningBackupFailed, Text: "the last undo failed: it couldn't finish, so run it again"}
	oldCopy := wire.Warning{ID: wire.WarningCopyOld, Text: "the newest offsite copy is too old"}
	r := report.Report{Guard: &wire.Status{
		Game: wire.GameDown,
		LastRun: map[wire.RunKind]wire.Run{
			wire.RunBackup: {Outcome: wire.OutcomeRefused, Failure: wire.FailureNoStore},
			wire.RunUndo:   {Outcome: wire.OutcomeFailed, Failure: wire.FailureUndoFailed},
		},
		Warnings: []wire.Warning{backup, undo, oldCopy},
	}}
	want := []report.Attention{
		{Warning: wire.Warning{ID: report.GameDown, Text: "the game is down"}, Advice: "A game that is starting shows this for a few minutes. If it stays this way, see " + runbook.CrashingGame},
		{Warning: backup, Advice: job.Advice(wire.FailureNoStore)},
		{Warning: undo, Advice: job.Advice(wire.FailureUndoFailed)},
		{Warning: oldCopy, Advice: "Run `mcsctl watch` on the Mac that makes the copies: it makes one if it is due, or says why it can't"},
	}
	if got := r.Attention(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestTheAdviceForAFailedTerrainBackup(t *testing.T) {
	then := `. To run the terrain job, follow "Start the terrain backup by hand" in ` + runbook.SetupServer
	for failure, first := range map[wire.Failure]string{
		wire.FailureNotAsked:   job.Advice(wire.FailureNotAsked),
		wire.FailureRunning:    job.Advice(wire.FailureRunning),
		wire.FailureOutOfRoom:  job.Advice(wire.FailureOutOfRoom),
		wire.FailureNoStore:    "Look for the store first, such as on a disk that isn't mounted, and never make a new one in its place: see " + runbook.BackupStore,
		wire.FailureWrongStore: "Put the right store back, and change MCS_TERRAIN_STORE_ID, which the terrain job's MCS_STORE_ID repeats, only if you mean to change stores",
		wire.FailureCutShort:   "Check that the game stays up, and that the compose file doesn't turn ENABLE_RCON off, since Minecraft 26.3 and newer show a finished save only with it on. If it won't stay up, see " + runbook.CrashingGame,
		wire.FailureDamaged:    "Keep its offsite copy as it is, and don't run the terrain job again before you have followed \"The terrain's store is damaged\" in " + runbook.BackupStore,
		wire.FailureNoTerrain:  "Distant Horizons makes these files. Without it, take the backup-terrain service out of the compose file and clear MCS_TERRAIN_STORE_ID, since the terrain's warnings stay on until both are done",
		wire.FailureOther:      "`journalctl -n 50 -t mcs-guard` on the host shows it",
	} {
		r := report.Report{Guard: &wire.Status{
			Game:     wire.GameUp,
			Terrain:  &wire.Terrain{LastRun: &wire.Run{Outcome: wire.OutcomeFailed, Failure: failure}},
			Warnings: []wire.Warning{{ID: wire.WarningTerrainFailed, Text: "some words"}},
		}}
		got := r.Attention()
		if len(got) != 1 || got[0].Advice != first+then {
			t.Errorf("%s: got %+v, want the advice %q", failure, got, first+then)
		}
	}
}

func TestAFailedTerrainBackupLeavesTheWorldsJobsTheirAdvice(t *testing.T) {
	backup := wire.Warning{ID: wire.WarningBackupFailed, Text: "the last backup failed"}
	terrain := wire.Warning{ID: wire.WarningTerrainFailed, Text: "the last terrain backup failed"}
	undo := wire.Warning{ID: wire.WarningBackupFailed, Text: "the last undo failed"}
	r := report.Report{Guard: &wire.Status{
		Game: wire.GameUp,
		LastRun: map[wire.RunKind]wire.Run{
			wire.RunBackup: {Outcome: wire.OutcomeRefused, Failure: wire.FailureNoStore},
			wire.RunUndo:   {Outcome: wire.OutcomeFailed, Failure: wire.FailureUndoFailed},
		},
		Terrain:  &wire.Terrain{LastRun: &wire.Run{Outcome: wire.OutcomeFailed, Failure: wire.FailureRunning}},
		Warnings: []wire.Warning{backup, terrain, undo},
	}}
	got := r.Attention()
	if len(got) != 3 || got[0].Advice != job.Advice(wire.FailureNoStore) || got[2].Advice != job.Advice(wire.FailureUndoFailed) {
		t.Errorf("got %+v", got)
	}
}

func TestWhenAFailedTerrainCopyIsWarnedOf(t *testing.T) {
	at := time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)
	why := "the offsite copy of the terrain failed: no room"
	copied := func(at time.Time) *wire.Status {
		return &wire.Status{Game: wire.GameUp, Terrain: &wire.Terrain{Copy: &wire.Copied{At: at}}}
	}
	for name, tt := range map[string]struct {
		guard *wire.Status
		want  bool
	}{
		"there is no report":                  {nil, true},
		"no copy was ever made":               {&wire.Status{Game: wire.GameUp, Terrain: &wire.Terrain{}}, true},
		"the last copy is older":              {copied(at.Add(-time.Hour)), true},
		"another Mac has made it since":       {copied(at.Add(time.Hour)), false},
		"no terrain backups, or an older one": {&wire.Status{Game: wire.GameUp}, false},
	} {
		r := report.Report{Guard: tt.guard, TerrainCopy: &offsite.FailedCopy{At: at, Why: why}, Err: errors.New("lost")}
		var want []report.Attention
		if tt.want {
			want = []report.Attention{{
				Warning: wire.Warning{ID: report.TerrainCopyFailed, Text: why},
				Advice:  "Put right what it says, then run `mcsctl watch` on the Mac that makes the copies: it tries again if a copy is due",
			}}
		}
		if got := r.Attention(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
		if r.WarnsFromOldReport() {
			t.Errorf("%s: it is dated as the old report is", name)
		}
	}
}

func TestWhenAnOldReportIsDated(t *testing.T) {
	warned := &wire.Status{Game: wire.GameUp, Warnings: []wire.Warning{{ID: wire.WarningBackupOld, Text: "the newest backup is too old"}}}
	for name, tt := range map[string]struct {
		report report.Report
		want   bool
	}{
		"the last report has a warning": {report.Report{Guard: warned, Err: errors.New("lost")}, true},
		"only the hold needs attention": {report.Report{Held: true, Guard: &wire.Status{Game: wire.GameUp}, Err: errors.New("lost")}, false},
		"a new report with a warning":   {report.Report{Guard: warned, New: true}, false},
		"an old report of a game that is down": {
			report.Report{Guard: &wire.Status{Game: wire.GameDown}, Err: errors.New("lost")}, true},
		"never a report": {report.Report{Held: true, Err: errors.New("lost")}, false},
	} {
		if got := tt.report.WarnsFromOldReport(); got != tt.want {
			t.Errorf("%s: got %t, want %t", name, got, tt.want)
		}
	}
}

func TestTheWordsForTheGamesState(t *testing.T) {
	for state, want := range map[wire.GameState]string{
		wire.GameUp: "up", wire.GameDown: "down", wire.GameSilent: "not answering", "paused": "paused",
	} {
		if got := report.GameWords(state); got != want {
			t.Errorf("%s: got %q, want %q", state, got, want)
		}
	}
}
