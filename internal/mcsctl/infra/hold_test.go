package infra

import (
	"context"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold/holdtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// committing is the infra repo with that compose file as last committed.
func committing(compose string) Repo {
	return Repo{Runner: &gitSteps{compose: compose}, Clone: "/home/sam/infra", ComposeFile: "compose.yaml"}
}

func TestTheInfraRepoSaysWhatIsUnfinished(t *testing.T) {
	holdtest.TestUnfinished(t, func(t *testing.T, held bool, asked hold.Unfinished) func(context.Context) (hold.Unfinished, error) {
		var ask hold.Ask
		switch asked.Command.Job {
		case wire.RunProtect:
			to := next
			to.Minecraft.Name = asked.Command.To
			ask = hold.Ask{Job: wire.RunProtect, For: to.ID, Minecraft: to.Minecraft, AcceptCutStop: asked.Command.AcceptCutStop}
		case wire.RunUndo:
			ask = hold.Ask{Job: wire.RunUndo, For: asked.UndoID, To: asked.Command.To}
		}
		compose, err := holding([]byte(sample), string(asked.Command.Job), Settings(ask))
		if err != nil {
			t.Fatal(err)
		}
		if !held {
			compose = []byte(strings.Replace(string(compose), "replicas: 0", "replicas: 1", 1))
		}
		return committing(string(compose)).Unfinished
	})
}

func TestAFileThatAsksForBothIsAnUnfinishedUndo(t *testing.T) {
	compose, err := holding([]byte(sample), "undo", Settings(hold.Ask{Job: wire.RunUndo, For: "undo-1", To: "old"}))
	if err != nil {
		t.Fatal(err)
	}
	both := strings.Replace(string(compose), `MCS_NEXT_VERSION: ""`, `MCS_NEXT_VERSION: "26.10"`, 1)
	if both == string(compose) {
		t.Fatal("the sample has no empty MCS_NEXT_VERSION")
	}
	want := hold.Unfinished{Command: hold.Command{Job: wire.RunUndo, To: "old"}, UndoID: "undo-1"}
	if got, err := committing(both).Unfinished(t.Context()); err != nil || got != want {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
}

func TestNothingIsUnfinishedWithoutTheJobs(t *testing.T) {
	const compose = "services:\n  minecraft:\n    deploy:\n      replicas: 0\n"
	if got, err := committing(compose).Unfinished(t.Context()); err != nil || got != (hold.Unfinished{}) {
		t.Errorf("got %+v, %v, want none", got, err)
	}
}

func TestAHoldThatCannotBeReadIsAnError(t *testing.T) {
	const held = "services:\n  minecraft:\n    deploy:\n      replicas: 0\n"
	for _, compose := range []string{
		"services: [",
		held + "  protect:\n    environment:\n      - MCS_NEXT_VERSION=26.10\n",
		held + "  undo:\n    environment:\n      - MCS_UNDO_ID=undo-1\n",
	} {
		if got, err := committing(compose).Unfinished(t.Context()); err == nil {
			t.Errorf("got %+v, want an error for:\n%s", got, compose)
		}
	}
}
