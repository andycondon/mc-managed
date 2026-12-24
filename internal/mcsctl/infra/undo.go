package infra

import (
	"context"
	"strings"

	"github.com/andycondon/mc-managed/internal/mcsctl/release"
)

// History returns each release that was ever committed in the clone, the oldest
// first, with its pins as in the commit that set its ID. A pin changed by hand
// later, under the same ID, isn't in it. A release that an undo went back to is
// there again. One whose pins Release couldn't read is left out.
func (r Repo) History(ctx context.Context) ([]release.Release, error) {
	// -G lists the commits that change a line with the setting in it, and
	// --diff-filter=d leaves out one that deletes the file.
	ids, err := r.git(ctx, gitLimit, "log", "--reverse", "--format=%H", "--no-show-signature", "--diff-filter=d", "-GMCS_RELEASE", "--", "./"+r.ComposeFile)
	if err != nil {
		return nil, err
	}
	var history []release.Release
	for _, id := range strings.Fields(ids) {
		compose, err := r.git(ctx, gitLimit, "show", id+":./"+r.ComposeFile)
		if err != nil {
			return nil, err
		}
		if was, err := pinned([]byte(compose)); err == nil {
			history = append(history, was)
		}
	}
	return history, nil
}

// The settings by which a hold tells the undo job what to do.
const (
	undoID = "MCS_UNDO_ID"
	undoTo = "MCS_UNDO_TO"
)

// UndoAsk returns what a hold for the undo with that ID, back to the release to,
// asks of the undo job.
func UndoAsk(id, to string) map[string]string { return map[string]string{undoID: id, undoTo: to} }
