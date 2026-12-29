package hold

import (
	"context"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
)

// ReleaseFacts is what a release is decided from, when the owner asks for one. The
// caller has already refused it while an undo is unfinished, or a release other than
// the one asked for, so Plan doesn't check that again.
type ReleaseFacts struct {
	Command         Command         // what the owner ran
	Current         release.Release // what the infra repo pins now
	Report          report.Report   // the newest report
	AllowedLicences []string        // the licences that a mod may have
}

// ReleasePlan is a release to do, which the owner has yet to say yes to.
type ReleasePlan struct {
	Release release.Release // the new one

	facts ReleaseFacts
}

// Plan returns the release with the newest versions that from knows. now is when it is
// made, in the time zone its ID shows. When it can't be worked out, Plan returns why,
// with what the owner does next. An earlier try of the same release is planned anew too.
func (f ReleaseFacts) Plan(ctx context.Context, from release.Catalog, now time.Time) (ReleasePlan, error) {
	next, err := release.Plan(ctx, from, f.Current, f.Command.To, f.AllowedLicences, now)
	if err != nil {
		return ReleasePlan{}, notPlanned(err, f.Current, f.Report.Held)
	}
	return ReleasePlan{Release: next, facts: f}, nil
}

// Changes lists the pins that the release changes.
func (p ReleasePlan) Changes() []release.Change { return p.Release.Changes(p.facts.Current) }

// Work is the work of the release. history is every release that was committed, the
// oldest first.
func (p ReleasePlan) Work(history []release.Release) Work {
	return ReleaseWork(p.facts.Command, p.Release, p.facts.Current, history, p.facts.Report)
}
