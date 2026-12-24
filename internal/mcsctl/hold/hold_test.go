package hold_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold/holdtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/job/jobtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestTheFakeRepoKeepsTheContract(t *testing.T) {
	holdtest.TestRepo(t, func(*testing.T) (hold.Repo, func() []holdtest.Commit) {
		r := &holdtest.Repo{}
		return r, func() []holdtest.Commit { return r.Commits }
	})
}

// server is a job.Host whose jobs end as each of its turns says, and then all as
// the last one does. Each job takes a minute.
type server struct {
	turns []jobtest.Host
	ran   []wire.RunKind
	at    []time.Duration // when each job was started, from the first one
	first time.Time
}

func (s *server) RunJob(ctx context.Context, kind wire.RunKind) (job.Ended, error) {
	if s.first.IsZero() {
		s.first = time.Now()
	}
	turn := s.turns[min(len(s.ran), len(s.turns)-1)]
	s.ran, s.at = append(s.ran, kind), append(s.at, time.Since(s.first))
	select {
	case <-ctx.Done():
		return job.Ended{}, job.Unknown(ctx.Err().Error())
	case <-time.After(time.Minute):
	}
	return turn.RunJob(ctx, kind)
}

// over is a job that is over, with run as mcs-guard's record of it.
func over(kind wire.RunKind, succeeded bool, run wire.Run) jobtest.Host {
	started := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	run.At = started.Add(time.Minute)
	return jobtest.Host{Ended: job.Ended{Succeeded: succeeded, Started: started, Status: wire.Status{LastRun: map[wire.RunKind]wire.Run{kind: run}}}}
}

func refused(kind wire.RunKind, id string, f wire.Failure) jobtest.Host {
	return over(kind, false, wire.Run{For: id, Outcome: wire.OutcomeRefused, Failure: f})
}

func failed(kind wire.RunKind, id string, f wire.Failure) jobtest.Host {
	return over(kind, false, wire.Run{For: id, Outcome: wire.OutcomeFailed, Failure: f})
}

// lost is a job that nobody can say anything about.
var lost = jobtest.Host{Err: job.Unknown("contact was lost while the job ran")}

func done(kind wire.RunKind, id string) jobtest.Host {
	return over(kind, true, wire.Run{For: id, Outcome: wire.OutcomeDone})
}

var (
	release = hold.Work{Job: wire.RunProtect, For: "new", Command: "mcsctl release 1.21.11", Pin: holdtest.Pin}
	undo    = hold.Work{Job: wire.RunUndo, For: "undo-2", Command: "mcsctl undo", Pin: holdtest.Pin}
)

const poll = 3 * time.Minute

func finish(ctx context.Context, s *server, r *holdtest.Repo, w hold.Work) error {
	return hold.Finisher{Host: s, HostName: "Block Party", Repo: r, Poll: poll}.Finish(ctx, w)
}

// committed is the one commit of w's pins, and back the one of the current release.
func committed(w hold.Work) []holdtest.Commit {
	pinned, _ := holdtest.Pin([]byte(holdtest.Lifted))
	return []holdtest.Commit{{Message: w.Command + ": done, with the hold lifted", Compose: string(pinned)}}
}

func back(w hold.Work) []holdtest.Commit {
	return []holdtest.Commit{{Message: w.Command + ": not done, so the current release comes back", Compose: holdtest.Lifted}}
}

func TestAJobThatSucceedsIsCommitted(t *testing.T) {
	for name, tt := range map[string]struct {
		work  hold.Work
		turns []jobtest.Host
	}{
		"a release":                      {release, []jobtest.Host{done(wire.RunProtect, "new")}},
		"an undo":                        {undo, []jobtest.Host{done(wire.RunUndo, "undo-2")}},
		"after nothing was asked":        {release, []jobtest.Host{refused(wire.RunProtect, "", wire.FailureNotAsked), done(wire.RunProtect, "new")}},
		"after the game still ran":       {undo, []jobtest.Host{refused(wire.RunUndo, "undo-2", wire.FailureRunning), done(wire.RunUndo, "undo-2")}},
		"after an earlier release's job": {release, []jobtest.Host{done(wire.RunProtect, "older"), done(wire.RunProtect, "new")}},
		"after a job that names nothing": {release, []jobtest.Host{done(wire.RunProtect, ""), done(wire.RunProtect, "new")}},
		"after an earlier one refused":   {release, []jobtest.Host{refused(wire.RunProtect, "older", wire.FailureNewer), done(wire.RunProtect, "new")}},
		"after an earlier one failed":    {release, []jobtest.Host{failed(wire.RunProtect, "older", wire.FailureOther), done(wire.RunProtect, "new")}},
		"after an earlier undo":          {undo, []jobtest.Host{done(wire.RunUndo, "undo-1"), done(wire.RunUndo, "undo-2")}},
		"after a lost connection":        {release, []jobtest.Host{lost, done(wire.RunProtect, "new")}},
		"after an undo's was lost":       {undo, []jobtest.Host{lost, done(wire.RunUndo, "undo-2")}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, r := &server{turns: tt.turns}, &holdtest.Repo{}
				if err := finish(t.Context(), s, r, tt.work); err != nil {
					t.Errorf("got %v", err)
				}
				if want := committed(tt.work); !slices.Equal(r.Commits, want) {
					t.Errorf("pushed %q, want %q", r.Commits, want)
				}
				// A poll interval lies between the end of one job and the next.
				want := []time.Duration{0, time.Minute + poll}[:len(tt.turns)]
				if !slices.Equal(s.at, want) || slices.ContainsFunc(s.ran, func(k wire.RunKind) bool { return k != tt.work.Job }) {
					t.Errorf("ran %v at %v, want only %s, at %v", s.ran, s.at, tt.work.Job, want)
				}
			})
		})
	}
}

func TestAHoldThatIsNeverAppliedIsLifted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, r := &server{turns: []jobtest.Host{refused(wire.RunProtect, "", wire.FailureNotAsked)}}, &holdtest.Repo{}
		err := finish(t.Context(), s, r, release)
		if err == nil || !strings.Contains(err.Error(), "the hold wasn't applied in time: the protected backup on Block Party refused: nothing was asked of it\nThe hold is lifted, so the current release comes back") {
			t.Errorf("got %v", err)
		}
		if want := back(release); !slices.Equal(r.Commits, want) {
			t.Errorf("pushed %q, want %q", r.Commits, want)
		}
		if len(s.ran) != 11 { // the first, and one after each of ten polls in 30 minutes
			t.Errorf("ran the job %d times, want 11", len(s.ran))
		}
	})
}

func TestAJobThatDoesNotSucceed(t *testing.T) {
	again := undo
	again.Resumed = true
	releaseAgain := release
	releaseAgain.Resumed = true
	notStarted := jobtest.Host{Err: errors.New("no such job")}
	noRecord := func(succeeded bool) jobtest.Host {
		return jobtest.Host{Ended: job.Ended{Succeeded: succeeded, Started: time.Now()}}
	}
	for name, tt := range map[string]struct {
		work hold.Work
		ends jobtest.Host
		held bool
		want string
	}{
		"release: the world is newer":            {release, refused(wire.RunProtect, "new", wire.FailureNewer), false, "the protected backup on Block Party refused: a newer Minecraft saved the world"},
		"release: the last stop was cut short":   {release, refused(wire.RunProtect, "new", wire.FailureCutShort), false, "refused: the game's last stop was cut short"},
		"release: it refuses with no name":       {release, refused(wire.RunProtect, "", wire.FailureNoStore), false, "refused: the backup store is missing"},
		"release: it fails while backing up":     {release, failed(wire.RunProtect, "new", wire.FailureOther), false, "the protected backup on Block Party failed: the job's log there says why"},
		"release: done, but the job failed":      {release, over(wire.RunProtect, false, wire.Run{For: "new", Outcome: wire.OutcomeDone}), false, "is done, but Doco-CD there says that the job failed"},
		"release: it left no record":             {release, noRecord(false), false, "left no record of how it went"},
		"release: it succeeded without a record": {release, noRecord(true), false, "left no record of how it went"},
		"release: it never started":              {release, notStarted, false, "the protected backup on Block Party didn't start: no such job"},
		"release: it never started again":        {releaseAgain, notStarted, false, "didn't start: no such job"},
		"release: contact is lost":               {release, lost, true, "it isn't known how the protected backup on Block Party went: contact was lost while the job ran"},
		"undo: there isn't enough room":          {undo, refused(wire.RunUndo, "undo-2", wire.FailureOutOfRoom), false, "the undo on Block Party refused: there isn't enough free disk"},
		"undo: it never started":                 {undo, notStarted, false, "the undo on Block Party didn't start: no such job"},
		"undo: it never started again":           {again, notStarted, true, "the undo on Block Party didn't start again: no such job"},
		"undo: it fails part way":                {undo, failed(wire.RunUndo, "undo-2", wire.FailureUndoFailed), true, "the undo on Block Party failed part way: the job's log there says why"},
		"undo: an earlier one fails part way":    {undo, failed(wire.RunUndo, "undo-1", wire.FailureUndoFailed), true, "the undo on Block Party failed part way"},
		"undo: done, but the job failed":         {undo, over(wire.RunUndo, false, wire.Run{For: "undo-2", Outcome: wire.OutcomeDone}), true, "is done, but Doco-CD there says that the job failed"},
		"undo: it left no record":                {undo, noRecord(false), true, "left no record of how it went"},
		"undo: contact is lost":                  {undo, lost, true, "it isn't known how the undo on Block Party went: contact was lost while the job ran"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, r := &server{turns: []jobtest.Host{tt.ends}}, &holdtest.Repo{}
				commits, ending := back(tt.work), "The hold is lifted, so the current release comes back by itself"
				if tt.held {
					commits, ending = nil, "The game stays held. Run `"+tt.work.Command+"` again to finish it"
				}
				err := finish(t.Context(), s, r, tt.work)
				if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.HasSuffix(err.Error(), "\n"+ending) {
					t.Errorf("got %v, want %q and %q", err, tt.want, ending)
				}
				if held := errors.As(err, new(hold.StillHeldError)); held != tt.held {
					t.Errorf("the error says that the game stays held: %v, want %v", held, tt.held)
				}
				if !slices.Equal(r.Commits, commits) {
					t.Errorf("pushed %q, want %q", r.Commits, commits)
				}
				ran := 1
				if errors.Is(tt.ends.Err, job.ErrUnknown) {
					ran = 3 // one lost connection isn't the end
				}
				if len(s.ran) != ran {
					t.Errorf("ran the job %d times, want %d", len(s.ran), ran)
				}
			})
		})
	}
}

func TestAnEarlierUndoOrALostOneIsNotForgotten(t *testing.T) {
	earlier := done(wire.RunUndo, "undo-1")
	early := refused(wire.RunUndo, "", wire.FailureNotAsked)
	noRoom := refused(wire.RunUndo, "undo-2", wire.FailureOutOfRoom)
	notStarted := jobtest.Host{Err: errors.New("no such job")}
	const changed = "\nAn earlier undo has already changed the world, so the current release must not start on it"
	for name, tt := range map[string]struct {
		turns []jobtest.Host
		held  bool
		want  string
	}{
		"an earlier one, then a refusal":      {[]jobtest.Host{earlier, noRoom}, true, "refused: there isn't enough free disk" + changed},
		"an earlier one, then no start":       {[]jobtest.Host{earlier, notStarted}, true, "didn't start: no such job" + changed},
		"an earlier one every time":           {[]jobtest.Host{earlier}, true, "the hold wasn't applied in time: the undo on Block Party ran for an earlier attempt" + changed},
		"an earlier one, then never applied":  {[]jobtest.Host{earlier, early}, true, "the hold wasn't applied in time: the undo on Block Party refused: nothing was asked of it" + changed},
		"a lost one, then no start":           {[]jobtest.Host{lost, notStarted}, true, "didn't start again: no such job"},
		"a lost one, then a refusal":          {[]jobtest.Host{lost, noRoom}, false, "refused: there isn't enough free disk"},
		"lost ones, but never three in a row": {[]jobtest.Host{lost, lost, early, lost, lost, noRoom}, false, "refused: there isn't enough free disk"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, r := &server{turns: tt.turns}, &holdtest.Repo{}
				commits, ending := back(undo), "The hold is lifted, so the current release comes back by itself"
				if tt.held {
					commits, ending = nil, "The game stays held. Run `mcsctl undo` again to finish it"
				}
				err := finish(t.Context(), s, r, undo)
				if err == nil || !strings.HasSuffix(err.Error(), tt.want+"\n"+ending) {
					t.Errorf("got %v, want %q and %q", err, tt.want, ending)
				}
				if !slices.Equal(r.Commits, commits) {
					t.Errorf("pushed %q, want %q", r.Commits, commits)
				}
			})
		})
	}
}

func TestTheErrorSaysWhatMcsGuardRanInto(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &server{turns: []jobtest.Host{refused(wire.RunProtect, "new", wire.FailureCutShort)}}
		var got hold.JobError
		if err := finish(t.Context(), s, &holdtest.Repo{}, release); !errors.As(err, &got) || got.Failure != wire.FailureCutShort {
			t.Errorf("got %v with the failure %q, want %q", err, got.Failure, wire.FailureCutShort)
		}
	})
}

func TestStoppingLeavesTheGameHeld(t *testing.T) {
	early := refused(wire.RunProtect, "", wire.FailureNotAsked)
	for name, after := range map[string]time.Duration{
		"while the job runs":    30 * time.Second,
		"while it waits to try": 2 * time.Minute,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), after)
				defer cancel()
				s, r := &server{turns: []jobtest.Host{early, done(wire.RunProtect, "new")}}, &holdtest.Repo{}
				err := finish(ctx, s, r, release)
				if err == nil || !strings.Contains(err.Error(), "mcsctl was stopped before the job was done\nThe game stays held. Run `mcsctl release 1.21.11` again") {
					t.Errorf("got %v", err)
				}
				if len(r.Commits) != 0 || len(s.ran) != 1 {
					t.Errorf("pushed %q after %d jobs, want nothing after one", r.Commits, len(s.ran))
				}
			})
		})
	}
}

// stoppedRepo is a fake infra repo whose owner stops mcsctl during each Lift.
type stoppedRepo struct {
	*holdtest.Repo
	stop context.CancelFunc
}

func (r stoppedRepo) Lift(ctx context.Context, message string, pin func([]byte) ([]byte, error)) error {
	r.stop()
	return r.Repo.Lift(ctx, message, pin)
}

func TestStoppingDuringTheCommitLeavesTheGameHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		// Only the first Lift fails, so a second one would show in Commits.
		r := &holdtest.Repo{Errs: []error{errors.New("git push was stopped")}}
		s := &server{turns: []jobtest.Host{done(wire.RunProtect, "new")}}
		err := hold.Finisher{Host: s, HostName: "Block Party", Repo: stoppedRepo{r, cancel}, Poll: poll}.Finish(ctx, release)
		if err == nil || !strings.HasSuffix(err.Error(), "the release couldn't be committed: git push was stopped\nThe game stays held. Run `mcsctl release 1.21.11` again to finish it") {
			t.Errorf("got %v", err)
		}
		if len(r.Commits) != 0 {
			t.Errorf("pushed %q, want nothing", r.Commits)
		}
	})
}

func TestACommitThatFails(t *testing.T) {
	broken := errors.New("git push failed")
	for name, tt := range map[string]struct {
		work    hold.Work
		ends    jobtest.Host
		errs    []error
		commits []holdtest.Commit
		want    string
	}{
		"a release's":                  {release, done(wire.RunProtect, "new"), []error{broken}, back(release), "the release couldn't be committed: git push failed\nThe hold is lifted"},
		"a release's, and the next":    {release, done(wire.RunProtect, "new"), []error{broken, broken}, nil, "The current release couldn't be brought back: git push failed\nThe game stays held. Run `mcsctl release 1.21.11` again"},
		"a release's, left behind":     {release, done(wire.RunProtect, "new"), []error{errors.Join(broken, hold.ErrCommitLeft)}, nil, "not pushed\nThe game stays held. Run `mcsctl release 1.21.11` again"},
		"an undo's":                    {undo, done(wire.RunUndo, "undo-2"), []error{broken}, nil, "the undo on Block Party is done, but it couldn't be committed: git push failed\nThe game stays held. Run `mcsctl undo` again"},
		"the current release's return": {undo, refused(wire.RunUndo, "undo-2", wire.FailureOutOfRoom), []error{broken}, nil, "there isn't enough free disk\nThe current release couldn't be brought back: git push failed\nThe game stays held."},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &holdtest.Repo{Errs: tt.errs}
				err := finish(t.Context(), &server{turns: []jobtest.Host{tt.ends}}, r, tt.work)
				if !errors.Is(err, broken) || !strings.Contains(err.Error(), tt.want) {
					t.Errorf("got %v, want %q", err, tt.want)
				}
				if !slices.Equal(r.Commits, tt.commits) {
					t.Errorf("pushed %q, want %q", r.Commits, tt.commits)
				}
			})
		})
	}
}
