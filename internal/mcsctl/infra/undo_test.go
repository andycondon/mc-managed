package infra

import (
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestAnUndosHoldChangesOnlyWhatItAsksUntilItIsLifted(t *testing.T) {
	undo := hold.Ask{Job: wire.RunUndo, For: "undo-1", To: "old"}
	protect := hold.Ask{Job: wire.RunProtect, For: next.ID, Minecraft: next.Minecraft}
	after, err := holding([]byte(sample), "undo", Settings(undo))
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

	release, err := holding([]byte(sample), "protect", Settings(protect))
	if err != nil {
		t.Fatal(err)
	}
	letGo := func(held []byte) []byte {
		return []byte(strings.Replace(string(held), "replicas: 0", "replicas: 1", 1))
	}
	if got, err := holding(letGo(after), "protect", Settings(protect)); err != nil || string(got) != string(release) {
		t.Errorf("a release's hold after an undo's was let go of by hand: it differs in %q, %v, want only the release's settings", changed(t, string(release), string(got)), err)
	}
	if got, err := holding(letGo(release), "undo", Settings(undo)); err != nil || string(got) != string(after) {
		t.Errorf("an undo's hold after a release's was let go of by hand: it differs in %q, %v, want only the undo's settings", changed(t, string(after), string(got)), err)
	}
}
