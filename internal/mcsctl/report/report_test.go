package report_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/mcsctl/report/reporttest"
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
		if got := report.Fetch(t.Context(), &tt.host, last); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %+v, want %+v", name, got, tt.want)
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

func TestAFailedJobsAdviceIsForWhyItFailed(t *testing.T) {
	r := report.Report{Guard: &wire.Status{LastRun: map[wire.RunKind]wire.Run{
		wire.RunBackup: {Outcome: wire.OutcomeRefused, Failure: wire.FailureOutOfRoom},
		wire.RunUndo:   {Outcome: wire.OutcomeFailed, Failure: wire.FailureUndoFailed},
	}}}
	for text, failure := range map[string]wire.Failure{
		"the last backup failed: there isn't enough free disk":      wire.FailureOutOfRoom,
		"the last undo failed: it couldn't finish, so run it again": wire.FailureUndoFailed,
	} {
		got := r.Advice(wire.Warning{ID: wire.WarningBackupFailed, Text: text})
		if want := job.Advice(failure); got != want {
			t.Errorf("%s: got %q, want %q", text, got, want)
		}
	}
	if got := r.Advice(wire.Warning{ID: "from-a-newer-guard", Text: "something new"}); got != "" {
		t.Errorf("a warning it doesn't know: got %q, want nothing", got)
	}
}
