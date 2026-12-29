package report_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/job/jobtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/mcsctl/report/reporttest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Both fakes are named Host, so they need other names to be embedded together.
type (
	asked = reporttest.Host
	ran   = jobtest.Host
)

// bothHosts is a fake of all that a KeepingHost asks.
type bothHosts struct {
	*asked
	*ran
}

func TestAKeepingHostKeepsTheContractsOfBothHosts(t *testing.T) {
	keep := func(wire.Status) {}
	reporttest.TestHost(t, func(_ *testing.T, is reporttest.Host) report.Host {
		return report.KeepingHost{Host: bothHosts{asked: &is}, Keep: keep}
	})
	jobtest.TestHost(t, func(_ *testing.T, is jobtest.Host) job.Host {
		return report.KeepingHost{Host: bothHosts{ran: &is}, Keep: keep}
	})
}

func TestANewReportIsKeptWhenAsked(t *testing.T) {
	status := wire.Status{At: time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC), Game: wire.GameUp}
	var kept []wire.Status
	h := report.KeepingHost{Host: bothHosts{asked: &reporttest.Host{Status: status}}, Keep: func(s wire.Status) { kept = append(kept, s) }}
	if _, _, err := h.Ask(t.Context()); err != nil || !reflect.DeepEqual(kept, []wire.Status{status}) {
		t.Errorf("kept %+v, %v, want the new status", kept, err)
	}
}

func TestAReportFromAfterAJobIsKept(t *testing.T) {
	after := wire.Status{At: time.Date(2026, 12, 22, 21, 30, 0, 0, time.UTC), Game: wire.GameUp}
	for name, succeeded := range map[string]bool{"the job is done": true, "the job refused": false} {
		var kept []wire.Status
		h := report.KeepingHost{
			Host: bothHosts{ran: &jobtest.Host{Ended: job.Ended{Succeeded: succeeded, Status: after}}},
			Keep: func(s wire.Status) { kept = append(kept, s) },
		}
		if _, err := h.RunJob(t.Context(), wire.RunBackup); err != nil || !reflect.DeepEqual(kept, []wire.Status{after}) {
			t.Errorf("%s: kept %+v, %v, want the one from after the job", name, kept, err)
		}
	}
}

func TestNothingIsKeptWithoutANewReport(t *testing.T) {
	ask := func(h report.KeepingHost) { _, _, _ = h.Ask(t.Context()) }
	run := func(h report.KeepingHost) { _, _ = h.RunJob(t.Context(), wire.RunBackup) }
	for name, tt := range map[string]struct {
		host bothHosts
		call func(report.KeepingHost)
	}{
		"a job is running":           {bothHosts{asked: &reporttest.Host{Job: "backup"}}, ask},
		"the host gives no answer":   {bothHosts{asked: &reporttest.Host{Err: report.Unreached("it is off")}}, ask},
		"a job never started":        {bothHosts{ran: &jobtest.Host{Err: errors.New("refused")}}, run},
		"nobody can say how it went": {bothHosts{ran: &jobtest.Host{Err: job.Unknown("contact was lost")}}, run},
	} {
		tt.call(report.KeepingHost{Host: tt.host, Keep: func(s wire.Status) { t.Errorf("%s: kept %+v", name, s) }})
	}
}
