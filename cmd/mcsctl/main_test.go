package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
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
	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/job/jobtest"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite/offsitetest"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/release/releasetest"
	"github.com/andycondon/mc-managed/internal/mcsctl/report/reporttest"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/packfiles"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/selfupdate"
	"github.com/andycondon/mc-managed/internal/selfupdate/selfupdatetest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// owner is an owner's machine with nothing on it: no config, no world, no store.
type owner struct {
	t      *testing.T
	places files.Places
	server *server
	mcplay packfiles.Folder // mcplay's packs on the same machine
	// self is the copy of mcsctl that is running, and releases is what is there
	// to update it from.
	self     selfupdate.Copy
	releases *selfupdatetest.GitHub
	guard    run.Runner // when set, the host is the real one, reached through it
	clone    run.Runner // when set, the infra repo is the real one, reached through it
}

// heldRepo is a holdtest.Repo that keeps the settings the last hold gives its job.
type heldRepo struct {
	holdtest.Repo
	Asked map[string]string
}

// server stands in for the host, and for the infra repo that may hold the game.
type server struct {
	reporttest.Host
	jobs    jobtest.Host // how a job run on it ends
	held    bool
	heldErr error             // why the infra repo can't be read
	repo    heldRepo          // what is committed to the infra repo, and what the hold asks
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

	// The infra repo has a job for the terrain when hasTerrain is true.
	hasTerrain      bool
	terrainStore    offsite.TerrainStore // what the infra repo says of the host's terrain store
	terrainStoreErr error                // why it can't say, or nil
	terrain         offsitetest.Store    // the host's terrain store
	terrainAway     offsitetest.Store    // the offsite one
	askedTerrain    string               // the folder on the host that the terrain store was looked for in

	watchLogs []string // the log of each hourly watch that was set up, on the owner's machine
	watchErr  error    // why it can't be set up, or nil

	// warnedByAnswer is what stderr held when the owner's answer was first read.
	warnedByAnswer string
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

func (r infraOf) Hold(ctx context.Context, message string, ask hold.Ask) error {
	if err := r.repo.Repo.Hold(ctx, message, ask); err != nil {
		return err
	}
	r.repo.Asked = infra.Settings(ask)
	return nil
}

// Lift puts the pins in package infra's sample file, since holdtest's repo has no
// file.
func (r infraOf) Lift(ctx context.Context, message string, pin *release.Release) error {
	if pin != nil {
		pinned, err := infra.Pin(*pin)(sample)
		if err = errors.Join(errSample, err); err != nil {
			return err
		}
		r.pinned = string(pinned)
	}
	return r.repo.Lift(ctx, message, pin)
}

func (r infraOf) HostStore(context.Context) (offsite.HostStore, error) {
	return r.hostStore, r.hostStoreErr
}

func (r infraOf) TerrainStore(context.Context) (offsite.TerrainStore, bool, error) {
	return r.terrainStore, r.hasTerrain, r.terrainStoreErr
}

// RecordCopy is offsite.Host's.
func (s *server) RecordCopy(ctx context.Context, copied wire.Copied) error {
	return s.copies.RecordCopy(ctx, copied)
}

// RecordTerrainCopy is offsite.TerrainHost's.
func (s *server) RecordTerrainCopy(ctx context.Context, copied wire.Copied) error {
	return s.copies.RecordTerrainCopy(ctx, copied)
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
	// A copy built by hand and no release: no test can reach GitHub, or replace
	// the test's own program.
	return owner{t, files.In(filepath.Join(empty, "mcsctl")), &server{}, packfiles.Under(empty),
		selfupdate.Copy{Program: "mcsctl", Version: "dev"}, selfupdatetest.Release("", map[string][]byte{}), nil, nil}
}

func (o owner) run(args ...string) (code int, stdout, stderr string) {
	o.t.Helper()
	var out, errOut bytes.Buffer
	host := func(config.Config, string) gameHost { return o.server }
	if o.guard != nil {
		host = realOutside(o.guard).host
	}
	repo := func(config.Config) infraRepo { return infraOf{o.server} }
	if o.clone != nil {
		repo = realOutside(o.clone).infra
	}
	code = newApp(outside{
		places: func() (files.Places, error) { return o.places, nil },
		host:   host,
		infra:  repo,
		packs:  o.mcplay.Packs,
		stores: func(_ config.Config, hostFolder string) offsite.Stores {
			o.server.askedFolder = hostFolder
			return offsite.Stores{Host: &o.server.backups, Offsite: &o.server.away}
		},
		terrainStores: func(_ config.Config, hostFolder string) offsite.Stores {
			o.server.askedTerrain = hostFolder
			return offsite.Stores{Host: &o.server.terrain, Offsite: &o.server.terrainAway}
		},
		catalog: releasetest.Known(),
		stdin: &typed{strings.NewReader(o.server.answer), sync.OnceFunc(func() {
			o.server.warnedByAnswer = errOut.String()
		})},
		now:      func() time.Time { return time.Date(2026, 12, 22, 21, 45, 0, 0, time.UTC) },
		zone:     zone,
		self:     func() (selfupdate.Copy, error) { return o.self, nil },
		releases: o.releases.Site(),
		setUpWatch: func(_ context.Context, log string) error {
			o.server.watchLogs = append(o.server.watchLogs, log)
			return o.server.watchErr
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

func TestPacksAreTheOnesThatMcplayKeeps(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	settings, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	// mcplay's folder, and one of mcsctl's own, which nothing reads.
	for _, set := range []string{"mcplay/packs/kept/26.4.1.json", "mcsctl/packs/old/26.4.1.json"} {
		file := filepath.Join(settings, set)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := realOutside(nil).packs()
	if want := (pack.Packs{"kept": {"26.4.1"}}); err != nil || !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("the packs are %v, %v, want %v", got, err, want)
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
