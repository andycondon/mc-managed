package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold/holdtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/job/jobtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite/offsitetest"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack/packtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/prism"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/release/releasetest"
	"github.com/andycondon/mc-managed/internal/mcsctl/report/reporttest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/wire"
)

// owner is an owner's machine with nothing on it: no config, no world, no store.
type owner struct {
	t      *testing.T
	places files.Places
	server *server
}

// server stands in for the host, and for the infra repo that may hold the game.
type server struct {
	reporttest.Host
	jobs    jobtest.Host // how a job run on it ends
	held    bool
	heldErr error             // why the infra repo can't be read
	repo    holdtest.Repo     // what is committed to the infra repo, and what the hold asks
	pins    release.Release   // the release that is committed now
	pinsErr error             // why it can't be read
	history []release.Release // every release that was committed, the oldest first
	asked   hold.Unfinished   // the release or undo that a job is asked for
	askErr  error             // why it can't be read which one has the game held
	pinned  string            // package infra's sample file, once the pins of a release are put in it
	answer  string            // what the owner types

	hostStore    offsite.HostStore // what the infra repo says of the host's store
	hostStoreErr error             // why it can't say, or nil
	backups      offsitetest.Store // the host's store
	away         offsitetest.Store // the offsite one
	askedFolder  string            // the folder on the host that its store was looked for in
	copies       offsitetest.Host  // what it is told of the offsite copies

	watchLogs []string // the log of each hourly watch that was set up, on the owner's machine
	watchErr  error    // why it can't be set up, or nil
	// takeDowns counts how often the watch was taken away there, and takeDownErr
	// is why it can't be, or nil.
	takeDowns   int
	takeDownErr error

	// warnedByAnswer is what stderr held when the owner's answer was first read.
	warnedByAnswer string
	// modrinth is what Modrinth has, and ps what ps prints on the owner's machine.
	modrinth packtest.Modrinth
	ps       string
	// ran is each command that was run there for Prism Launcher, and noGame has
	// open start no game.
	ran    []run.Command
	noGame bool
	// hostAsked and storesAsked say whether mcsctl ever asked for the host or its
	// stores.
	hostAsked, storesAsked bool
	// running is what the server's game says it runs, and silent why it gives no
	// answer. realAsk, when set, asks in their place. serverAsked and infraAsked
	// say whether mcsctl ever asked the game or for the infra repo.
	running                 pack.Running
	silent                  error
	realAsk                 func(ctx context.Context, address string) (pack.Running, error)
	serverAsked, infraAsked bool
	// realInfra, when set, is the infra repo to use in place of this stand-in.
	realInfra func(config.Config) infraRepo
}

// sample is package infra's sample of the game's compose file. It is read at once,
// since the tests run in another folder.
var sample, errSample = os.ReadFile("../../internal/mcsctl/infra/testdata/compose.yaml")

// infraOf is the infra repo of a server.
type infraOf struct{ *server }

func (r infraOf) Held(context.Context) (bool, error) { return r.held, r.heldErr }

func (r infraOf) Release(context.Context) (release.Release, error) { return r.pins, r.pinsErr }

func (r infraOf) History(context.Context) ([]release.Release, error) { return r.history, nil }

func (r infraOf) Unfinished(context.Context) (hold.Unfinished, error) {
	if !r.held {
		return hold.Unfinished{}, nil // what a job is asked then is only left over
	}
	return r.asked, r.askErr
}

func (r infraOf) Hold(ctx context.Context, message string, job wire.RunKind, ask map[string]string) error {
	return r.repo.Hold(ctx, message, job, ask)
}

// Lift puts the pins in package infra's sample file, since holdtest's has no place
// for them.
func (r infraOf) Lift(ctx context.Context, message string, pin func([]byte) ([]byte, error)) error {
	if pin != nil {
		pinned, err := pin(sample)
		if err = errors.Join(errSample, err); err != nil {
			return err
		}
		r.pinned = string(pinned)
	}
	return r.repo.Lift(ctx, message, nil)
}

func (r infraOf) HostStore(context.Context) (offsite.HostStore, error) {
	return r.hostStore, r.hostStoreErr
}

// RecordCopy is offsite.Host's.
func (s *server) RecordCopy(ctx context.Context, copied wire.Copied) error {
	return s.copies.RecordCopy(ctx, copied)
}

// RunJob is job.Host's. What the host answers after the job is a minute newer than
// the job's own report.
func (s *server) RunJob(ctx context.Context, kind wire.RunKind) (job.Ended, error) {
	ended, err := s.jobs.RunJob(ctx, kind)
	if err == nil {
		s.Status.At = ended.Status.At.Add(time.Minute)
	}
	return ended, err
}

func TestTheFakeInfraRepoSaysWhatIsUnfinishedAsTheRealOneDoes(t *testing.T) {
	holdtest.TestUnfinished(t, func(_ *testing.T, held bool, asked hold.Unfinished) func(context.Context) (hold.Unfinished, error) {
		return infraOf{&server{held: held, asked: asked}}.Unfinished
	})
}

// aRelease and anUndo are what has the game held when one of them is unfinished.
func aRelease(minecraft string, acceptCutStop bool) hold.Unfinished {
	return hold.Unfinished{Command: hold.Command{Job: wire.RunProtect, To: minecraft, AcceptCutStop: acceptCutStop}}
}

func anUndo(id, to string) hold.Unfinished {
	return hold.Unfinished{Command: hold.Command{Job: wire.RunUndo, To: to}, UndoID: id}
}

// zone is the owner's. It isn't UTC, so a time shown as the host wrote it is seen.
var zone = time.FixedZone("test", -5*60*60)

func newOwner(t *testing.T) owner {
	t.Helper()
	empty := t.TempDir()
	t.Chdir(empty)
	t.Setenv("HOME", empty)
	return owner{t, files.In(filepath.Join(empty, "mcsctl")), &server{}}
}

func (o owner) run(args ...string) (code int, stdout, stderr string) {
	o.t.Helper()
	var out, errOut bytes.Buffer
	code = newApp(outside{
		places: func() (files.Places, error) { return o.places, nil },
		host: func(config.Config, string) gameHost {
			o.server.hostAsked = true
			return o.server
		},
		infra: func(c config.Config) infraRepo {
			o.server.infraAsked = true
			if o.server.realInfra != nil {
				return o.server.realInfra(c)
			}
			return infraOf{o.server}
		},
		stores: func(_ config.Config, hostFolder string) offsite.Stores {
			o.server.storesAsked = true
			o.server.askedFolder = hostFolder
			return offsite.Stores{Host: &o.server.backups, Offsite: &o.server.away}
		},
		catalog: releasetest.Known(),
		prism: func() (prism.Launcher, error) {
			return prism.Launcher{
				Folder: o.prismFolder(), Runner: psOf{o.server, o.prismFolder()},
				Pause: time.Millisecond, StartLimit: 50 * time.Millisecond,
			}, nil
		},
		modrinth: &o.server.modrinth,
		ask: func(ctx context.Context, address string) (pack.Running, error) {
			o.server.serverAsked = true
			if o.server.realAsk != nil {
				return o.server.realAsk(ctx, address)
			}
			return o.server.running, o.server.silent
		},
		stdin: &typed{strings.NewReader(o.server.answer), sync.OnceFunc(func() {
			o.server.warnedByAnswer = errOut.String()
		})},
		now:  func() time.Time { return time.Date(2026, 12, 22, 21, 45, 0, 0, time.UTC) },
		zone: zone,
		setUpWatch: func(_ context.Context, log string) error {
			o.server.watchLogs = append(o.server.watchLogs, log)
			return o.server.watchErr
		},
		takeDownWatch: func(context.Context) error {
			o.server.takeDowns++
			return o.server.takeDownErr
		},
	}).Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// typed is what the owner types. It calls first before each read.
type typed struct {
	answer io.Reader
	first  func()
}

func (r *typed) Read(p []byte) (int, error) {
	r.first()
	return r.answer.Read(p)
}

// prismFolder is Prism Launcher's folder on the owner's machine, which is in the
// test's temp folder. It isn't there until withPrism makes it.
func (o owner) prismFolder() string {
	return filepath.Join(filepath.Dir(filepath.Dir(o.places.Config)), "PrismLauncher")
}

// withPrism puts Prism Launcher's folder on the owner's machine.
func (o owner) withPrism() {
	o.t.Helper()
	if err := os.Mkdir(o.prismFolder(), 0o700); err != nil {
		o.t.Fatal(err)
	}
}

// psOf is the ps and the open of the owner's machine, where Prism Launcher's folder
// is folder. It runs no other program. Once open has asked for an instance's game,
// ps shows it, unless the server has noGame.
type psOf struct {
	*server
	folder string
}

func (r psOf) Run(_ context.Context, c run.Command) (run.Result, error) {
	r.ran = append(r.ran, c)
	switch c.Name {
	case "ps":
		return run.Result{Stdout: []byte(r.ps)}, nil
	case "open":
		at := slices.Index(c.Args, "--launch")
		if at < 0 || at+1 == len(c.Args) {
			return run.Result{}, fmt.Errorf("open names no instance to launch: %v", c.Args)
		}
		if !r.noGame {
			r.ps += "\n/usr/bin/java -Djava.library.path=" + filepath.Join(r.folder, "instances", c.Args[at+1], "natives")
		}
		return run.Result{}, nil
	}
	return run.Result{}, fmt.Errorf("%s isn't run in this test", c.Name)
}

// runOnEmpty runs mcsctl with args on an empty machine.
func runOnEmpty(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return newOwner(t).run(args...)
}

func TestPlacesAreInTheOwnersSettingsFolder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	folder, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	got, err := places()
	if want := filepath.Join(folder, "mcsctl", "config.json"); err != nil || got.Config != want {
		t.Errorf("the config is at %q, %v, want %q", got.Config, err, want)
	}
}

// The golden file is the whole list of mcsctl's commands, so one that does
// what itzg does, or that builds something, can't be added unseen.
func TestHelpListsTheCommandsAndWhatEachIsFor(t *testing.T) {
	want, err := os.ReadFile("testdata/help.txt")
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runOnEmpty(t, "--help")
	if code != 0 || stderr != "" || stdout != string(want) {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant testdata/help.txt:\n%s", code, stderr, stdout, want)
	}
}

func TestVersion(t *testing.T) {
	if code, stdout, _ := runOnEmpty(t, "--version"); code != 0 || stdout != "mcsctl dev\n" {
		t.Errorf("exit %d, stdout %q", code, stdout)
	}
}
