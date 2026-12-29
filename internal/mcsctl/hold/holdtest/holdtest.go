// Package holdtest has what tests need in place of a real infra repo whose game
// is held: a fake hold.Repo, and the contracts that a fake and the real one both
// keep.
package holdtest

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Commit is one commit pushed since the hold.
type Commit struct {
	Message string
	Held    bool            // whether the game is held in it
	Pins    release.Release // the release that it pins
}

// Repo is the infra repo in memory, whose game is held, or lifted when Free. A
// Hold pushes a commit that holds the game and pins the current release.
type Repo struct {
	Current          release.Release // what it pins now
	Free             bool
	HeldErr, HoldErr error
	Errs             []error // what the next lifts return, in order
	Commits          []Commit
	Asked            hold.Ask // what the last Hold was asked
}

var _ hold.Repo = (*Repo)(nil)

// Held says whether the game is held.
func (r *Repo) Held(context.Context) (bool, error) { return !r.Free, r.HeldErr }

// Hold holds the game, or returns HoldErr.
func (r *Repo) Hold(_ context.Context, message string, ask hold.Ask) error {
	if r.HoldErr != nil {
		return r.HoldErr
	}
	r.Free, r.Asked = false, ask
	r.Commits = append(r.Commits, Commit{message, true, r.Current})
	return nil
}

// Lift lifts the hold and pins pin, unless it is nil, or returns the next of Errs.
func (r *Repo) Lift(_ context.Context, message string, pin *release.Release) error {
	if len(r.Errs) > 0 {
		err := r.Errs[0]
		r.Errs = r.Errs[1:]
		if err != nil {
			return err
		}
	}
	if pin != nil {
		r.Current = *pin
	}
	r.Free = true
	r.Commits = append(r.Commits, Commit{message, false, r.Current})
	return nil
}

// TestRepo checks that a hold.Repo keeps its contract. in returns a repo whose game
// is held, the release that it pins, and what lists the commits pushed to it since.
func TestRepo(t *testing.T, in func(t *testing.T) (repo hold.Repo, current release.Release, pushed func() []Commit)) {
	another := release.Release{
		ID:             "26.4.1-20261223-0905",
		Minecraft:      wire.GameVersion{Name: "26.4.1", DataVersion: 5012},
		Image:          release.Image{Tag: "2026.12.1-java25", Digest: "sha256:" + strings.Repeat("2", 64)},
		FabricLoader:   "0.19.0",
		FabricLauncher: "1.1.1",
		Mods:           []release.ModPin{{Project: "stairs", Version: "stNew001"}},
	}
	check := func(t *testing.T, pushed func() []Commit, want ...Commit) {
		t.Helper()
		if got := pushed(); !reflect.DeepEqual(got, want) {
			t.Errorf("pushed %+v, want %+v", got, want)
		}
	}
	for name, pin := range map[string]*release.Release{
		"the current release": nil,
		"another release":     &another,
	} {
		t.Run(name, func(t *testing.T) {
			repo, want, pushed := in(t)
			if pin != nil {
				want = *pin
			}
			if err := repo.Lift(t.Context(), "Lift it", pin); err != nil {
				t.Error(err)
			}
			check(t, pushed, Commit{"Lift it", false, want})
		})
	}
	t.Run("a new hold", func(t *testing.T) {
		repo, current, pushed := in(t)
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
		check(t, pushed, Commit{"Lift it", false, current}, Commit{"Hold it", true, current}, Commit{"Hold it again", true, current})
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
