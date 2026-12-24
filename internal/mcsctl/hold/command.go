package hold

import (
	"strings"

	"github.com/andycondon/mc-managed/internal/wire"
)

// Command is a release or an undo, as the owner asks mcsctl for it. The zero Command
// is neither.
type Command struct {
	Job           wire.RunKind // RunProtect for a release, RunUndo for an undo
	To            string       // the Minecraft version to release, or the ID of the release to go back to; "" for an undo that names none
	AcceptCutStop bool         // whether a release accepts a stop that is cut short
}

// Unfinished is the release or undo that has the game held. The zero Unfinished is
// neither, as when the game isn't held, or the owner held it by hand.
type Unfinished struct {
	Command Command // the one that finishes it
	UndoID  string  // the undo's ID, or "" for a release
}

// String is the command as the owner types it, or "" for the zero Command.
func (c Command) String() string {
	switch {
	case c.Job == wire.RunUndo:
		return strings.TrimSpace("mcsctl undo " + c.To)
	case c.Job == wire.RunProtect && c.AcceptCutStop:
		return "mcsctl release " + c.To + " --accept-cut-stop"
	case c.Job == wire.RunProtect:
		return "mcsctl release " + c.To
	}
	return ""
}

// Finishes says whether running c finishes the unfinished one. Only the same command
// does, but an undo that names no release finishes any undo.
func (c Command) Finishes(unfinished Command) bool {
	return c == unfinished || c == Command{Job: wire.RunUndo} && unfinished.Job == wire.RunUndo
}
