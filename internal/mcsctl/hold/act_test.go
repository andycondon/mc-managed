package hold_test

import (
	"errors"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestNothingIsDoneOnAHostThatCannotBeReached(t *testing.T) {
	unreached := report.Unreached("no route to it")
	const refusal = "mcsctl can't reach the mini, so nothing was changed: no route to it"
	for name, now := range map[string]report.Report{
		"no report was kept":       {Err: unreached},
		"an older report was kept": {Err: unreached, Guard: &wire.Status{}},
	} {
		err := hold.Reached(now, "the mini")
		if err == nil || err.Error() != refusal || !errors.Is(err, report.ErrUnreached) {
			t.Errorf("%s: got %v, want %q", name, err, refusal)
		}
	}
	for name, now := range map[string]report.Report{
		"a new report":                 {New: true, Guard: &wire.Status{}},
		"another error from the host":  {Err: errors.New("it gave the last one again")},
		"a job is running on the host": {Job: "backup"},
	} {
		if err := hold.Reached(now, "the mini"); err != nil {
			t.Errorf("%s: got %v, want it to go on", name, err)
		}
	}
}

func TestNothingIsDoneWhenAHoldCannotBeRead(t *testing.T) {
	heldErr := errors.New("the infra repo can't be read")
	unfinishedErr := errors.New("its last commits can't be read")
	const prefix = "mcsctl can't tell whether a release or undo is unfinished, so nothing was changed: "
	commands := []hold.Command{
		{Job: wire.RunProtect, To: "26.4.1"},
		{Job: wire.RunUndo},
		{}, // as a backup
	}
	for _, tt := range []struct {
		name          string
		now           report.Report
		unfinishedErr error
		cause         error
	}{
		{"whether the game is held", report.Report{HeldErr: heldErr}, nil, heldErr},
		{"what has it held", report.Report{Held: true}, unfinishedErr, unfinishedErr},
		{"both", report.Report{HeldErr: heldErr}, unfinishedErr, heldErr},
	} {
		for _, c := range commands {
			err := c.MayAct(tt.now, hold.Unfinished{}, tt.unfinishedErr)
			want := prefix + tt.cause.Error()
			if err == nil || err.Error() != want || !errors.Is(err, tt.cause) {
				t.Errorf("%q, %s: got %v, want %q", c, tt.name, err, want)
			}
		}
	}
}

func TestNothingIsDoneBeforeAnUnfinishedOneIsFinished(t *testing.T) {
	release := hold.Command{Job: wire.RunProtect, To: "26.4.1"}
	accepting := hold.Command{Job: wire.RunProtect, To: "26.4.1", AcceptCutStop: true}
	undo := hold.Command{Job: wire.RunUndo, To: "old"}
	releaseUnfinished := "`mcsctl release 26.4.1` is unfinished and has the game held, so nothing was changed: run it again to finish it"
	undoUnfinished := "`mcsctl undo old` is unfinished and has the game held, so nothing was changed: run it again to finish it"
	for _, tt := range []struct {
		command, unfinished hold.Command
		want                string
	}{
		{hold.Command{Job: wire.RunProtect, To: "26.4.2"}, release, releaseUnfinished},
		{accepting, release, releaseUnfinished},
		{hold.Command{Job: wire.RunUndo}, release, releaseUnfinished},
		{hold.Command{}, undo, undoUnfinished}, // as a backup
		{release, accepting, "`mcsctl release 26.4.1 --accept-cut-stop` is unfinished and has the game held, so nothing was changed: run it again to finish it"},
		{hold.Command{Job: wire.RunUndo, To: "older"}, undo, undoUnfinished},
	} {
		err := tt.command.MayAct(report.Report{Held: true}, hold.Unfinished{Command: tt.unfinished}, nil)
		if err == nil || err.Error() != tt.want {
			t.Errorf("%q while %q is unfinished: got %v, want %q", tt.command, tt.unfinished, err, tt.want)
		}
	}
}

func TestACommandMayGoOn(t *testing.T) {
	release := hold.Command{Job: wire.RunProtect, To: "26.4.1"}
	plainUndo := hold.Command{Job: wire.RunUndo}
	held := report.Report{Held: true}
	for _, tt := range []struct {
		name       string
		command    hold.Command
		now        report.Report
		unfinished hold.Unfinished
	}{
		{"the same release again", release, held, hold.Unfinished{Command: release}},
		{"an undo while one to a named release is unfinished", plainUndo, held,
			hold.Unfinished{Command: hold.Command{Job: wire.RunUndo, To: "old"}, UndoID: "u1"}},
		{"a backup while the game is held by hand", hold.Command{}, held, hold.Unfinished{}},
		{"a release while the game isn't held", release, report.Report{}, hold.Unfinished{}},
		{"an undo while the game isn't held", plainUndo, report.Report{}, hold.Unfinished{}},
		{"a backup while the game isn't held", hold.Command{}, report.Report{}, hold.Unfinished{}},
	} {
		if err := tt.command.MayAct(tt.now, tt.unfinished, nil); err != nil {
			t.Errorf("%s: got %v, want it to go on", tt.name, err)
		}
	}
}
