package hold_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/release/releasetest"
)

// What a new release pins is package release's to prove, and what ReleaseWork makes of
// each value is plan_test.go's. The mods were edited, the stop is accepted and the report
// has no world, so that the work shows each value that the plan holds.
func TestAReleaseIsPlanned(t *testing.T) {
	accepting := releaseCmd
	accepting.AcceptCutStop = true
	edited := nowMade
	edited.Mods = []release.ModPin{{Project: "stairs", Version: "stByHand"}}
	allowed := []string{"MIT", "Apache-2.0"}
	now := time.Date(2026, 12, 23, 23, 5, 0, 0, time.UTC).In(time.FixedZone("", 2*60*60))

	want, err := release.Plan(t.Context(), releasetest.Known(), edited, "26.4.1", allowed, now)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := hold.ReleaseFacts{
		Command: accepting, Current: edited, Report: lastWith(nil), AllowedLicences: allowed,
	}.Plan(t.Context(), releasetest.Known(), now)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Release, want) {
		t.Errorf("got %+v, want %+v", plan.Release, want)
	}
	if got, want := plan.Changes(), want.Changes(edited); !reflect.DeepEqual(got, want) {
		t.Errorf("it changes %+v, want %+v", got, want)
	}
	if got, want := plan.Work(releases), hold.ReleaseWork(accepting, want, edited, releases, lastWith(nil)); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
