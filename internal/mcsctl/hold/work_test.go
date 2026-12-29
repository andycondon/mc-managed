package hold_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold/holdtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/job/jobtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/wire"
)

// game is a report.Host whose game is up after a while: from the start when up is
// -1, and never when it is 0. err is why it gives no answer until then, if it gives none.
type game struct {
	up    time.Duration
	err   error
	began time.Time
}

func (g *game) Ask(context.Context) (string, wire.Status, error) {
	switch {
	case g.up != 0 && time.Since(g.began) >= g.up:
		return "", wire.Status{Game: wire.GameUp}, nil
	case g.err != nil:
		return "", wire.Status{}, g.err
	}
	return "", wire.Status{Game: wire.GameSilent}, nil
}

// timedRepo is a holdtest.Repo that keeps when the game was held.
type timedRepo struct {
	*holdtest.Repo
	began time.Time
	held  time.Duration
}

func (r *timedRepo) Hold(ctx context.Context, message string, ask hold.Ask) error {
	r.held = time.Since(r.began)
	return r.Repo.Hold(ctx, message, ask)
}

// do does w on a host with that game and those turns of its job. It returns what
// the owner was told, and when the game was held.
func do(ctx context.Context, g *game, r *holdtest.Repo, w hold.Work, turns ...jobtest.Host) (said []string, held time.Duration, err error) {
	g.began = time.Now()
	timed := &timedRepo{Repo: r, began: g.began}
	err = hold.Worker{
		Finisher: hold.Finisher{Host: &server{turns: turns}, HostName: "Block Party", Repo: timed, Poll: poll},
		Game:     g,
		Say:      func(line string) { said = append(said, line) },
	}.Do(ctx, w)
	return said, timed.held, err
}

var holdCommit = holdtest.Commit{Message: "mcsctl release 1.21.11: hold the game for new", Held: true, Pins: current}

func TestAReleaseIsHeldThenBackedUpThenCommitted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, r := &game{up: -1}, &holdtest.Repo{Current: current, Free: true}
		_, held, err := do(t.Context(), g, r, releasing, done(wire.RunProtect, "new"))
		if err != nil || held != 0 {
			t.Errorf("got %v, held after %s, want it done, held at once", err, held)
		}
		if want := append([]holdtest.Commit{holdCommit}, committed(releasing)...); !reflect.DeepEqual(r.Commits, want) {
			t.Errorf("pushed %+v, want %+v", r.Commits, want)
		}
	})
}

func TestAHoldAsksItsJobWhatTheWorkAsks(t *testing.T) {
	release, undone := releasing, undo
	release.Minecraft = wire.GameVersion{Name: "1.21.11", DataVersion: 4671}
	release.AcceptCutStop = true
	undone.To = "old"
	for name, tt := range map[string]struct {
		work hold.Work
		want hold.Ask
	}{
		"a release": {release, hold.Ask{
			Job:           wire.RunProtect,
			For:           "new",
			Minecraft:     wire.GameVersion{Name: "1.21.11", DataVersion: 4671},
			AcceptCutStop: true,
		}},
		"an undo": {undone, hold.Ask{Job: wire.RunUndo, For: "undo-2", To: "old"}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &holdtest.Repo{Current: current, Free: true}
				if _, _, err := do(t.Context(), &game{up: -1}, r, tt.work, done(tt.want.Job, tt.want.For)); err != nil {
					t.Errorf("got %v, want it done", err)
				}
				if r.Asked != tt.want {
					t.Errorf("asked %+v, want %+v", r.Asked, tt.want)
				}
			})
		})
	}
}

func TestAGameThatIsStillStartingIsWaitedFor(t *testing.T) {
	busy := errors.New("Doco-CD may be busy with a deploy")
	for name, tt := range map[string]struct {
		game game
		held time.Duration
		up   bool // whether it is ever up
	}{
		"it starts":                     {game{up: 5 * time.Minute}, 6 * time.Minute, true},
		"it starts during a deploy":     {game{up: 5 * time.Minute, err: busy}, 6 * time.Minute, true},
		"contact is lost for a moment":  {game{up: 5 * time.Minute, err: report.Unreached("it is off")}, 6 * time.Minute, true},
		"it keeps crashing":             {game{}, 15 * time.Minute, false},
		"it crashes and a deploy waits": {game{err: busy}, 15 * time.Minute, false},
		"its deploy takes 35 minutes":   {game{up: 50 * time.Minute}, 15 * time.Minute, true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &holdtest.Repo{Current: current, Free: true}
				said, held, err := do(t.Context(), &tt.game, r, releasing, done(wire.RunProtect, "new"))
				if held != tt.held || !strings.HasPrefix(said[0], "Waiting for the game to be up before it is held") {
					t.Errorf("held after %s, want %s; said %q", held, tt.held, said)
				}
				if tt.up != (err == nil) || len(r.Commits) != 2 {
					t.Errorf("got %v, and pushed %+v, want the release committed", err, r.Commits)
				}
				if err != nil && !strings.Contains(err.Error(), "`mcsctl release 1.21.11` is committed, but the game isn't known to be up") {
					t.Errorf("got %v", err)
				}
			})
		})
	}
}

func TestAnInterruptedReleaseIsTakenOver(t *testing.T) {
	for name, tt := range map[string]struct {
		turns []jobtest.Host
		last  holdtest.Commit
	}{
		"it is finished":               {[]jobtest.Host{done(wire.RunProtect, "old try"), done(wire.RunProtect, "new")}, committed(releasing)[0]},
		"the current one is back":      {[]jobtest.Host{refused(wire.RunProtect, "new", wire.FailureNewer)}, back(releasing)[0]},
		"its stop was cut short again": {[]jobtest.Host{refused(wire.RunProtect, "new", wire.FailureCutShort)}, back(releasing)[0]},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g, r := &game{up: 20 * time.Second}, &holdtest.Repo{Current: current} // down for now, since it is held
				said, held, _ := do(t.Context(), g, r, releasing, tt.turns...)
				if held != 0 || !strings.HasPrefix(said[0], "Holding the game") {
					t.Errorf("held after %s, and said %q, want no wait", held, said)
				}
				if want := []holdtest.Commit{holdCommit, tt.last}; !reflect.DeepEqual(r.Commits, want) {
					t.Errorf("pushed %+v, want %+v", r.Commits, want)
				}
			})
		})
	}
}

// The job of the interrupted run may have stopped part way through the world.
func TestAnInterruptedUndoWhoseJobCannotStartAgainStaysHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &holdtest.Repo{Current: current} // held, by the earlier run
		_, _, err := do(t.Context(), &game{}, r, undo, jobtest.Host{Err: errors.New("Doco-CD said 500")})
		if err == nil || !strings.Contains(err.Error(), "The game stays held. Run `mcsctl undo` again") {
			t.Errorf("got %v, want the game to stay held", err)
		}
		if len(r.Commits) != 1 || r.Commits[0].Message != "mcsctl undo: hold the game for undo-2" {
			t.Errorf("pushed %+v, want only the hold", r.Commits)
		}
	})
}

func TestAHoldThatIsNotMade(t *testing.T) {
	no := errors.New("the infra repo's own check says no")
	lost := hold.PushError{Err: errors.New("git push was stopped")}
	for name, tt := range map[string]struct {
		game game
		repo holdtest.Repo
		want []string
		not  string // what it must not say, or ""
	}{
		"the check refuses":        {game{up: -1}, holdtest.Repo{Current: current, Free: true, HoldErr: no}, []string{"nothing was committed, and the game isn't held: the infra repo's own check says no"}, ""},
		"it refuses a second hold": {game{}, holdtest.Repo{Current: current, HoldErr: no}, []string{no.Error(), "The game stays held. Run `mcsctl release 1.21.11` again"}, ""},
		"its push loses contact": {game{up: -1}, holdtest.Repo{Current: current, Free: true, HoldErr: lost}, []string{
			"it isn't known whether the game is held: git push was stopped",
			"If the game stops, run `git pull` in the infra repo's clone, then `mcsctl release 1.21.11` again",
		}, "nothing was committed"},
		"a second hold's push loses contact": {game{}, holdtest.Repo{Current: current, HoldErr: lost}, []string{
			"git push was stopped", "run `git pull` in the infra repo's clone first", "The game stays held. Run `mcsctl release 1.21.11` again",
		}, "nothing was committed"},
		"the clone is behind":        {game{up: -1}, holdtest.Repo{Current: current, Free: true, HoldErr: hold.ErrBehind}, []string{"nothing was committed, and the game isn't held: nothing was pushed", "run `git pull` in the clone first"}, "all the same"},
		"it is behind a second hold": {game{}, holdtest.Repo{Current: current, HoldErr: hold.ErrBehind}, []string{"run `git pull` in the clone first", "The game stays held. Run `mcsctl release 1.21.11` again"}, "all the same"},
		"it can't be taken back":     {game{up: -1}, holdtest.Repo{Current: current, Free: true, HoldErr: hold.ErrCommitLeft}, []string{hold.ErrCommitLeft.Error(), "Run `mcsctl release 1.21.11` again: it pushes the hold"}, "stays held"},
		"nor after its push":         {game{up: -1}, holdtest.Repo{Current: current, Free: true, HoldErr: errors.Join(lost, hold.ErrCommitLeft)}, []string{"Run `mcsctl release 1.21.11` again: it pushes the hold"}, "stays held"},
		"nobody knows if it's held":  {game{up: -1}, holdtest.Repo{Current: current, HeldErr: errors.New("git can't be run")}, []string{"nothing was committed: git can't be run"}, ""},
		"the host is off":            {game{err: report.Unreached("it is off")}, holdtest.Repo{Current: current, Free: true}, []string{"nothing was committed, and the game isn't held: it is off"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, _, err := do(t.Context(), &tt.game, &tt.repo, releasing, done(wire.RunProtect, "new"))
				for _, want := range tt.want {
					if err == nil || !strings.Contains(err.Error(), want) {
						t.Errorf("got %v, want %q", err, want)
					}
				}
				if err != nil && tt.not != "" && strings.Contains(err.Error(), tt.not) {
					t.Errorf("got %v, want no %q", err, tt.not)
				}
				if tt.repo.Commits != nil {
					t.Errorf("pushed %+v, want nothing", tt.repo.Commits)
				}
			})
		})
	}
}

func TestStoppingWhileTheGameStartsHoldsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
		defer cancel()
		r := &holdtest.Repo{Current: current, Free: true}
		_, _, err := do(ctx, &game{}, r, releasing, done(wire.RunProtect, "new"))
		if want := "nothing was committed, and the game isn't held: mcsctl was stopped"; err == nil || err.Error() != want || r.Commits != nil {
			t.Errorf("got %v, and pushed %+v, want %q", err, r.Commits, want)
		}
	})
}

// The game is held, since an earlier run of the release found no world, or couldn't read
// it. The job checks other things before the world, so it can refuse for one of those.
// Its report still says that no world can be read, and the game would make a new one.
func TestAReleaseThatIsRunAgainWithoutAWorldNeverLiftsTheHold(t *testing.T) {
	unseen := releasing
	unseen.NoWorld = true
	first := releasing
	first.First = true
	noStore := refused(wire.RunProtect, "new", wire.FailureNoStore)
	early := refused(wire.RunProtect, "", wire.FailureNotAsked)
	notStarted := jobtest.Host{Err: errors.New("no such job")}
	const (
		alsoNoWorld = "\nThe host also says that there is no world, or that it can't be read\n" + putBackOrLook
		reported    = "\nBefore that, the host said that there is no world, or that it can't be read\n" + putBackOrLook
		lifted      = "\nThe hold is lifted, so the current release comes back by itself"
	)
	for name, tt := range map[string]struct {
		work  hold.Work
		turns []jobtest.Host
		held  bool
		want  string // how the error ends
	}{
		"the backup store is missing":                       {releasing, []jobtest.Host{noWorld(noStore)}, true, "refused: " + job.Why(wire.FailureNoStore) + alsoNoWorld},
		"the job failed":                                    {releasing, []jobtest.Host{noWorld(failed(wire.RunProtect, "new", wire.FailureOther))}, true, "failed: " + job.Why(wire.FailureOther) + alsoNoWorld},
		"the hold is never applied":                         {releasing, []jobtest.Host{noWorld(early)}, true, "refused: " + job.Why(wire.FailureNotAsked) + alsoNoWorld},
		"the job doesn't start":                             {unseen, []jobtest.Host{notStarted}, true, "didn't start: no such job" + reported},
		"it is too early, then doesn't start":               {releasing, []jobtest.Host{noWorld(early), notStarted}, true, "didn't start: no such job\nBefore that, the protected backup on Block Party refused: " + job.Why(wire.FailureNotAsked) + alsoNoWorld},
		"an earlier refusal over the world, then too early": {releasing, []jobtest.Host{refused(wire.RunProtect, "older", wire.FailureUnknown), noWorld(early)}, true, "\nThe host also says that there is no world, or that it can't be read\nBefore that, the protected backup on Block Party ran for an earlier attempt, and refused: it can't tell which Minecraft saved the world\n" + lookFirst},
		"the world is back, the store isn't":                {unseen, []jobtest.Host{noStore}, false, "refused: " + job.Why(wire.FailureNoStore) + lifted},
		"the server never had a release":                    {first, []jobtest.Host{noWorld(noStore)}, false, "refused: " + job.Why(wire.FailureNoStore) + lifted},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &holdtest.Repo{Current: current} // held, by the earlier run
				_, _, err := do(t.Context(), &game{}, r, tt.work, tt.turns...)
				if err == nil || !strings.HasSuffix(err.Error(), tt.want) {
					t.Errorf("got %v, want %q", err, tt.want)
				}
				want := []holdtest.Commit{{Message: "mcsctl release 1.21.11: hold the game for new", Held: true, Pins: current}}
				if !tt.held {
					want = append(want, back(releasing)...)
				}
				if len(r.Commits) != len(want) || r.Commits[len(want)-1].Message != want[len(want)-1].Message {
					t.Errorf("pushed %+v, want %+v", r.Commits, want)
				}
			})
		})
	}
}
