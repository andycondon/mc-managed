package hold_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold/holdtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/release/releasetest"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/wire"
)

// noRelease is what the infra repo pins before a server's first release.
var noRelease = release.Release{Mods: []release.ModPin{{Project: "fabric-api"}}}

// versionNoID is a release that has a Minecraft version and no ID.
func versionNoID() release.Release {
	r := nowMade
	r.ID = ""
	return r
}

// planned is the plan of releaseCmd, for a server that pins current.
func planned(t *testing.T, current release.Release, held bool) hold.ReleasePlan {
	t.Helper()
	plan, err := hold.ReleaseFacts{
		Command: releaseCmd, Current: current, Report: report.Report{Held: held}, AllowedLicences: []string{"MIT", "Apache-2.0"},
	}.Plan(t.Context(), releasetest.Known(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// noVersion is a release.Catalog that gives err when it is asked for a Minecraft release.
type noVersion struct {
	release.Catalog
	err error
}

func (c noVersion) Game(context.Context, string) (wire.GameVersion, int, error) {
	return wire.GameVersion{}, 0, c.err
}

// onlyAdvises checks that said has want, and none of the others.
func onlyAdvises(t *testing.T, said, want string, all []string) {
	t.Helper()
	if !strings.Contains(said, want) {
		t.Errorf("got %q, want it to advise %q", said, want)
	}
	for _, other := range all {
		if other != want && strings.Contains(said, other) {
			t.Errorf("got %q, want it not to advise %q", said, other)
		}
	}
}

func TestAReleaseThatCannotBeWorkedOut(t *testing.T) {
	const (
		byHand = "The game stays held. If this release can't go ahead any more, lift the hold by hand, as docs/runbooks/stuck-hold.md in the mc-managed repo says: the current release then comes back"
		leave  = "The game stays held until the server's first release, so leave its replicas at 0. Before you run it with another version or flag, set MCS_NEXT_VERSION back to \"\" in the infra repo, and commit and push that"
	)
	all := []string{byHand, leave}
	why := errors.New("there is no such version")
	for name, tt := range map[string]struct {
		current release.Release
		held    bool
		want    string // empty for nothing more
	}{
		"a server that has had a release, not held":  {nowMade, false, ""},
		"a server that has had a release, held":      {nowMade, true, byHand},
		"a server before its first release, held":    {noRelease, true, leave},
		"a version and no release ID, held":          {versionNoID(), true, byHand},
		"a server before its first release, is free": {noRelease, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, got := hold.ReleaseFacts{
				Command: releaseCmd, Current: tt.current, Report: report.Report{Held: tt.held},
			}.Plan(t.Context(), noVersion{err: why}, time.Now())
			if !errors.Is(got, why) {
				t.Fatalf("got %v, want the reason in it", got)
			}
			if tt.want == "" {
				if got.Error() != why.Error() {
					t.Errorf("got %q, want nothing more than %q", got, why)
				}
				return
			}
			onlyAdvises(t, got.Error(), tt.want, all)
		})
	}
}

func TestAStopThatWasCutShort(t *testing.T) {
	const (
		accept = "\n`mcsctl release 26.4.1 --accept-cut-stop` goes ahead without a backup"
		after  = "\nOnce that has lifted the hold, `mcsctl release 26.4.1 --accept-cut-stop` goes ahead without a backup"
		again  = "Stop the old server cleanly, copy its folder again, logs included, and run the same command. To go ahead without a backup instead, add --accept-cut-stop. Before you run it with another version or flag"
	)
	all := []string{accept, after, again}
	// ended is how a release ends whose job refuses for why, and whose hold stays when
	// liftFails.
	ended := func(t *testing.T, current release.Release, why wire.Failure, liftFails bool) error {
		t.Helper()
		r := &holdtest.Repo{Current: current, Free: true}
		if liftFails {
			r.Errs = []error{errors.New("git push failed")}
		}
		work := hold.ReleaseWork(releaseCmd, newMade, current, releases, seen)
		_, _, err := do(t.Context(), &game{up: -1}, r, work, refused(wire.RunProtect, newMade.ID, why))
		if held := errors.As(err, new(hold.StillHeldError)); err == nil || held != liftFails {
			t.Fatalf("got %v, held %v, want %v", err, held, liftFails)
		}
		return err
	}
	for name, tt := range map[string]struct {
		current release.Release
		held    bool
		want    string
	}{
		"a server that has had a release, comes back":   {nowMade, false, accept},
		"a server that has had a release, stays held":   {nowMade, true, after},
		"a server before its first release, stays held": {noRelease, true, again},
		"a version and no release ID, stays held":       {versionNoID(), true, after},
		"a server before its first release, comes back": {noRelease, false, accept},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				why := ended(t, tt.current, wire.FailureCutShort, tt.held)
				got := planned(t, tt.current, false).NotDone(why)
				job := hold.JobError{}
				if !errors.Is(got, why) || !errors.As(got, &job) || job.Failure != wire.FailureCutShort {
					t.Fatalf("got %v, want the reason in it", got)
				}
				onlyAdvises(t, got.Error(), tt.want, all)
			})
		})
	}
	t.Run("a job that refused for another reason", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			why := ended(t, nowMade, wire.FailureNewer, false)
			if got := planned(t, nowMade, false).NotDone(why); got.Error() != why.Error() || !errors.Is(got, why) {
				t.Errorf("got %v, want %v unchanged", got, why)
			}
		})
	})
}

func TestAPackWithNoSet(t *testing.T) {
	const (
		no  = "To make it first, answer no and follow " + pack.Runbook
		yes = "so answer yes, and make the set after it, by following " + pack.Runbook
	)
	lacking := pack.Packs{"shaders": {"1.21.11"}, "light": nil, "plain": {"26.4.1"}}
	for name, tt := range map[string]struct {
		packs pack.Packs
		held  bool
		want  string // empty for no warning
	}{
		"not held":             {lacking, false, no},
		"held":                 {lacking, true, yes},
		"every pack has a set": {pack.Packs{"plain": {"26.4.1"}}, false, ""},
		"every pack, held":     {pack.Packs{"plain": {"26.4.1"}}, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := planned(t, nowMade, tt.held).WithoutSets(tt.packs)
			if tt.want == "" {
				if got != "" {
					t.Errorf("got %q, want no warning", got)
				}
				return
			}
			if named := "packs with no set for Minecraft 26.4.1: light, shaders. "; !strings.HasPrefix(got, named) {
				t.Errorf("got %q, want it to start with %q", got, named)
			}
			onlyAdvises(t, got, tt.want, []string{no, yes})
		})
	}
}
