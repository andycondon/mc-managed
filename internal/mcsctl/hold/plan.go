package hold

import (
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/wire"
)

// ReleaseWork is the work of the release next, for the command that the owner ran.
// current is what the infra repo pins now, history every release that was committed,
// the oldest first, and last the newest report from before the release.
//
// It is the first release when current has no ID, which is how mcs-guard tells. Only
// a report can say that there is no world, so no report at all isn't one without a
// world.
func ReleaseWork(command Command, next, current release.Release, history []release.Release, last report.Report) Work {
	before := WorldDue
	switch {
	case current.ID == "":
		before = WorldNotDue
	case last.Guard != nil && last.Guard.World.Version == nil:
		before = WorldNotSeen
	}
	return Work{
		Ask:     Ask{Job: wire.RunProtect, For: next.ID, Minecraft: next.Minecraft, AcceptCutStop: command.AcceptCutStop},
		Command: command.String(),
		Pin:     &next,
		World:   before,
		Back:    editTakenBack(current, history),
	}
}

// UndoWork is the work of the undo with that ID, back to the release to. current
// and history are as for ReleaseWork.
//
// Its command names to, also when the owner named no release, so that running it
// again never goes back a release further: once the undo is committed, it refuses.
// A plain `mcsctl undo` finishes an unfinished undo too, so it counts as the same command.
func UndoWork(id string, to, current release.Release, history []release.Release) Work {
	return Work{
		Ask:     Ask{Job: wire.RunUndo, For: id, To: to.ID},
		Command: Command{Job: wire.RunUndo, To: to.ID}.String(),
		Pin:     &to,
		Back:    editTakenBack(current, history),
	}
}

// editTakenBack returns current with the mods that it was made with, or nil when
// they weren't edited.
func editTakenBack(current release.Release, history []release.Release) *release.Release {
	made, edited := current.WithModsAsMade(history)
	if !edited {
		return nil
	}
	return &made
}
