// Package holdtest has what tests need in place of a real infra repo whose game
// is held: a fake hold.Repo, and the contracts that a fake and the real one both
// keep.
package holdtest

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/wire"
)

// The game's compose file while it is held for the release "new", asked with no
// Minecraft and no cut stop accepted, and with that hold lifted.
const (
	Held = `services:
  minecraft:
    environment:
      MCS_RELEASE: old
    deploy:
      replicas: 0
  protect:
    environment:
      MCS_NEXT_RELEASE: "new"
      MCS_NEXT_VERSION: ""
      MCS_NEXT_DATA_VERSION: "0"
      MCS_ACCEPT_CUT_STOP: ""
`
	Lifted = `services:
  minecraft:
    environment:
      MCS_RELEASE: old
    deploy:
      replicas: 1
  protect:
    environment:
      MCS_NEXT_RELEASE: ""
      MCS_NEXT_VERSION: ""
      MCS_NEXT_DATA_VERSION: ""
      MCS_ACCEPT_CUT_STOP: ""
`
)

// Commit is one commit pushed since the hold.
type Commit struct {
	Message string
	Compose string // the whole compose file, as committed
}

// Repo is a fake hold.Repo, whose compose file is Held, or Lifted when Free. A
// Hold commits Held with its ask's For as the release, and nothing else of the ask.
type Repo struct {
	Free    bool     // the game isn't held now
	HeldErr error    // why nobody can say whether it is, or nil
	HoldErr error    // what Hold fails with, or nil
	Errs    []error  // what each Lift in turn fails with; nil, or none left, for one that works
	Commits []Commit // what was pushed, the oldest first
	Asked   hold.Ask // what the last Hold asked of its job
}

// Held is hold.Repo's.
func (r *Repo) Held(context.Context) (bool, error) { return !r.Free, r.HeldErr }

// Hold is hold.Repo's.
func (r *Repo) Hold(_ context.Context, message string, ask hold.Ask) error {
	if r.HoldErr != nil {
		return r.HoldErr
	}
	r.Free, r.Asked = false, ask
	r.Commits = append(r.Commits, Commit{message, strings.Replace(Held, `"new"`, strconv.Quote(ask.For), 1)})
	return nil
}

// Lift is hold.Repo's.
func (r *Repo) Lift(_ context.Context, message string, pin func([]byte) ([]byte, error)) error {
	if len(r.Errs) > 0 {
		err := r.Errs[0]
		r.Errs = r.Errs[1:]
		if err != nil {
			return err
		}
	}
	compose := []byte(Lifted)
	if pin != nil {
		var err error
		if compose, err = pin(compose); err != nil {
			return err
		}
	}
	r.Free = true
	r.Commits = append(r.Commits, Commit{message, string(compose)})
	return nil
}

// Pin puts the release "new" in the game's compose file.
func Pin(compose []byte) ([]byte, error) {
	return bytes.Replace(compose, []byte("MCS_RELEASE: old"), []byte("MCS_RELEASE: new"), 1), nil
}

// TestRepo checks that a hold.Repo keeps its contract. in returns one whose
// compose file is Held, and what lists the commits pushed to it since.
func TestRepo(t *testing.T, in func(t *testing.T) (repo hold.Repo, pushed func() []Commit)) {
	pinned, _ := Pin([]byte(Lifted))
	broken := errors.New("no such pin")
	for name, tt := range map[string]struct {
		pin  func([]byte) ([]byte, error)
		err  error
		want []Commit
	}{
		"the current release": {nil, nil, []Commit{{"Lift it", Lifted}}},
		"another release":     {Pin, nil, []Commit{{"Lift it", string(pinned)}}},
		"pins that fail":      {func([]byte) ([]byte, error) { return nil, broken }, broken, nil},
	} {
		t.Run(name, func(t *testing.T) {
			repo, pushed := in(t)
			if err := repo.Lift(t.Context(), "Lift it", tt.pin); !errors.Is(err, tt.err) {
				t.Errorf("got %v, want %v", err, tt.err)
			}
			if got := pushed(); !slices.Equal(got, tt.want) {
				t.Errorf("pushed %q, want %q", got, tt.want)
			}
		})
	}
	t.Run("a new hold", func(t *testing.T) {
		repo, pushed := in(t)
		held := func(want bool) {
			t.Helper()
			if got, err := repo.Held(t.Context()); err != nil || got != want {
				t.Errorf("held is %v, %v, want %v", got, err, want)
			}
		}
		hold := func(message, id string) {
			t.Helper()
			if err := repo.Hold(t.Context(), message, hold.Ask{Job: wire.RunProtect, For: id}); err != nil {
				t.Error(err)
			}
		}
		held(true)
		if err := repo.Lift(t.Context(), "Lift it", nil); err != nil {
			t.Fatal(err)
		}
		held(false)
		hold("Hold it", "new")
		held(true)
		hold("Hold it again", "newer") // for another attempt
		held(true)
		want := []Commit{{"Lift it", Lifted}, {"Hold it", Held}, {"Hold it again", strings.Replace(Held, `"new"`, `"newer"`, 1)}}
		if got := pushed(); !slices.Equal(got, want) {
			t.Errorf("pushed %q, want %q", got, want)
		}
	})
}

// TestUnfinished checks that what says which release or undo has the game held keeps
// its contract. in returns one whose compose file asks a job for asked, and holds the
// game or not.
func TestUnfinished(t *testing.T, in func(t *testing.T, held bool, asked hold.Unfinished) func(context.Context) (hold.Unfinished, error)) {
	release := hold.Unfinished{Command: hold.Command{Job: wire.RunProtect, To: "26.10"}}
	accepting := hold.Unfinished{Command: hold.Command{Job: wire.RunProtect, To: "26.10", AcceptCutStop: true}}
	undo := hold.Unfinished{Command: hold.Command{Job: wire.RunUndo, To: "old"}, UndoID: "undo-1"}
	for name, tt := range map[string]struct {
		held        bool
		asked, want hold.Unfinished
	}{
		"held by a release":                {true, release, release},
		"held by one that accepts a cut":   {true, accepting, accepting},
		"held by an undo":                  {true, undo, undo},
		"held by hand":                     {true, hold.Unfinished{}, hold.Unfinished{}},
		"not held":                         {false, hold.Unfinished{}, hold.Unfinished{}},
		"a release's hold, lifted by hand": {false, release, hold.Unfinished{}},
		"an undo's hold, lifted by hand":   {false, undo, hold.Unfinished{}},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := in(t, tt.held, tt.asked)(t.Context()); err != nil || got != tt.want {
				t.Errorf("got %+v, %v, want %+v", got, err, tt.want)
			}
		})
	}
}
