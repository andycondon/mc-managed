package hold_test

import (
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestOnlyTheSameCommandFinishesAnUnfinishedOne(t *testing.T) {
	release := hold.Command{Job: wire.RunProtect, To: "1.21.11"}
	accepting := hold.Command{Job: wire.RunProtect, To: "1.21.11", AcceptCutStop: true}
	undo := hold.Command{Job: wire.RunUndo, To: "old"}
	plainUndo := hold.Command{Job: wire.RunUndo}
	for _, tt := range []struct {
		command, unfinished hold.Command
		want                bool
	}{
		{release, release, true},
		{hold.Command{Job: wire.RunProtect, To: "26.3"}, release, false},
		{accepting, release, false},
		{release, accepting, false},
		{accepting, accepting, true},
		{undo, release, false},
		{plainUndo, release, false},
		{undo, undo, true},
		{plainUndo, undo, true},
		{hold.Command{Job: wire.RunUndo, To: "older"}, undo, false},
		{release, undo, false},
		{hold.Command{}, release, false}, // as a backup
		{hold.Command{}, undo, false},
	} {
		if got := tt.command.Finishes(tt.unfinished); got != tt.want {
			t.Errorf("%q finishes %q: got %v, want %v", tt.command, tt.unfinished, got, tt.want)
		}
	}
}

func TestACommandIsShownAsTheOwnerTypesIt(t *testing.T) {
	for want, c := range map[string]hold.Command{
		"mcsctl release 1.21.11":                   {Job: wire.RunProtect, To: "1.21.11"},
		"mcsctl release 1.21.11 --accept-cut-stop": {Job: wire.RunProtect, To: "1.21.11", AcceptCutStop: true},
		"mcsctl undo old":                          {Job: wire.RunUndo, To: "old"},
		"mcsctl undo":                              {Job: wire.RunUndo},
		"":                                         {},
	} {
		if got := c.String(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
