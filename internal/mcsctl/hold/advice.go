package hold

import (
	"errors"
	"fmt"
	"strings"

	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/runbook"
	"github.com/andycondon/mc-managed/internal/wire"
)

// anotherFirst is how the owner gives another version or flag for a server's first
// release, while an earlier try has the game held.
const anotherFirst = "Before you run it with another version or flag, set MCS_NEXT_VERSION back to \"\" in the infra repo, and commit and push that"

// beforeFirst reports whether, for advice, the server is before its first release:
// current has no Minecraft version, and the infra repo's check refuses to start a
// game without one. ReleaseWork goes by the release's ID instead, which is how
// mcs-guard tells. A server with a version and no ID can start its game.
func beforeFirst(current release.Release) bool { return current.Minecraft.Name == "" }

// notPlanned returns why, which kept a release from being worked out, with
// what the owner does next after it. current is what the infra repo pins now, and
// held whether the game is held. why must not be nil.
func notPlanned(why error, current release.Release, held bool) error {
	switch {
	case held && beforeFirst(current):
		return fmt.Errorf("%w\nThe game stays held until the server's first release, so leave its replicas at 0. %s", why, anotherFirst)
	case held:
		return fmt.Errorf("%w\nThe game stays held. If this release can't go ahead any more, lift the hold by hand, as %s says: the current release then comes back", why, runbook.StuckHold)
	}
	return why
}

// NotDone returns why, which kept the release from being done, with what the owner
// does next after it, when there is more to say than why does. why must not be nil.
func (p ReleasePlan) NotDone(why error) error {
	if job := (JobError{}); !errors.As(why, &job) || job.Failure != wire.FailureCutShort {
		return why
	}
	command := p.facts.Command
	command.AcceptCutStop = true
	stillHeld := errors.As(why, new(StillHeldError))
	if stillHeld && beforeFirst(p.facts.Current) { // nothing can lift that hold but a release
		return fmt.Errorf("%w\nThis is the server's first release, so the game can't come up before it. Stop the old server cleanly, copy its folder again, logs included, and run the same command. To go ahead without a backup instead, add --accept-cut-stop. %s", why, anotherFirst)
	}
	first := ""
	if stillHeld { // until then it would be refused, as another command
		first = "Once that has lifted the hold, "
	}
	return fmt.Errorf("%w\n%s`%s` goes ahead without a backup", why, first, command)
}

// WithoutSets returns the warning of the packs that have no set for the release's
// Minecraft version, or "" when there is none. While the game is held it doesn't advise
// a no, which would leave the game down.
func (p ReleasePlan) WithoutSets(packs pack.Packs) string {
	minecraft := p.Release.Minecraft.Name
	without := packs.Without(minecraft)
	switch {
	case len(without) == 0:
		return ""
	case p.facts.Report.Held:
		return fmt.Sprintf("packs with no set for Minecraft %s: %s. Nobody can play with a pack named here after the release until its set is made. The game is held and stays down until this release is done, so answer yes, and make the set after it, by following %s",
			minecraft, strings.Join(without, ", "), pack.Runbook)
	}
	return fmt.Sprintf("packs with no set for Minecraft %s: %s. Nobody can play with a pack named here after the release until its set is made. To make it first, answer no and follow %s",
		minecraft, strings.Join(without, ", "), pack.Runbook)
}
