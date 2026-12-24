package infra

import (
	"slices"
	"strings"
	"testing"
)

func TestAnUndosHoldChangesOnlyWhatItAsksUntilItIsLifted(t *testing.T) {
	after, err := holding([]byte(sample), "undo", UndoAsk("undo-1", "old"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := changed(t, sample, string(after)), []string{"replicas: 0 # 0 holds the game", `MCS_UNDO_ID: "undo-1"`, `MCS_UNDO_TO: "old"`}; !slices.Equal(got, want) {
		t.Errorf("changed %q, want %q", got, want)
	}
	back, err := lifted(after)
	if err != nil || string(back) != sample {
		t.Errorf("lifted, it differs in %q, %v", changed(t, sample, string(back)), err)
	}

	release, err := holding([]byte(sample), "protect", ProtectAsk(next, false))
	if err != nil {
		t.Fatal(err)
	}
	letGo := func(held []byte) []byte {
		return []byte(strings.Replace(string(held), "replicas: 0", "replicas: 1", 1))
	}
	if got, err := holding(letGo(after), "protect", ProtectAsk(next, false)); err != nil || string(got) != string(release) {
		t.Errorf("a release's hold after an undo's was let go of by hand: it differs in %q, %v, want only the release's settings", changed(t, string(release), string(got)), err)
	}
	if got, err := holding(letGo(release), "undo", UndoAsk("undo-1", "old")); err != nil || string(got) != string(after) {
		t.Errorf("an undo's hold after a release's was let go of by hand: it differs in %q, %v, want only the undo's settings", changed(t, string(after), string(got)), err)
	}
}
