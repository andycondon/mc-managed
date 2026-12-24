package main

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/pack/packtest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/selfupdate"
	"github.com/andycondon/mc-managed/internal/selfupdate/selfupdatetest"
)

// The golden files are embedded because tests run in empty folders.
//
//go:embed testdata
var testdata embed.FS

func golden(t *testing.T, name, got string) {
	t.Helper()
	want, err := testdata.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s: got\n%s\nwant\n%s", name, got, want)
	}
}

// player is a player's Mac, in a temp folder.
type player struct {
	t      *testing.T
	places places
	server *server
	// answers is what the player types, or nil where nobody can type.
	answers io.Reader
	// self is the copy of mcplay that is running, and releases is what is there
	// to update it from.
	self     selfupdate.Copy
	releases *selfupdatetest.GitHub
	// lookLimit and updateLimit are how long a start gives each, updated says
	// that an update started this process, and restart is what starts a new
	// version. With no restart, one that is asked for fails the test.
	lookLimit, updateLimit time.Duration
	updated                bool
	restart                func(program string) error
}

// server is what a start reaches: the game, Modrinth, and the Mac's programs.
type server struct {
	modrinth    packtest.Modrinth
	ps          string        // what ps says
	ran         []run.Command // every program that was run
	noGame      bool          // open starts no game
	running     pack.Running  // what the game says it runs
	silent      error         // why the game doesn't answer, or nil
	realAsk     func(ctx context.Context, address string) (pack.Running, error)
	serverAsked bool
}

func newPlayer(t *testing.T) player {
	t.Helper()
	empty := t.TempDir()
	t.Chdir(empty)
	t.Setenv("HOME", empty)
	// A copy built by hand and no release: no test can reach GitHub, or replace
	// the test's own program.
	return player{t: t, places: placesIn(empty), server: &server{},
		self: selfupdate.Copy{Program: "mcplay", Version: "dev"}, releases: selfupdatetest.Release("", map[string][]byte{}),
		// Long enough that only a request with no answer reaches them.
		lookLimit: 10 * time.Second, updateLimit: 10 * time.Second}
}

func (p player) run(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	restart := p.restart
	if restart == nil {
		restart = func(program string) error {
			p.t.Errorf("mcplay %v was started again, as %s", args, program)
			return errors.New("no restart in this test")
		}
	}
	app := newApp(outside{
		places: func() (places, error) { return p.places, nil },
		prism: func() (prism.Launcher, error) {
			return prism.Launcher{
				Folder: p.prismFolder(), Runner: psOf{p.server, p.prismFolder()},
				Pause: time.Millisecond, StartLimit: 50 * time.Millisecond,
			}, nil
		},
		modrinth: &p.server.modrinth,
		stdin:    p.answers,
		self:     func() (selfupdate.Copy, error) { return p.self, nil },
		releases: p.releases.Site(),

		lookLimit:   p.lookLimit,
		updateLimit: p.updateLimit,
		updated:     p.updated,
		restart:     restart,

		ask: func(ctx context.Context, address string) (pack.Running, error) {
			p.server.serverAsked = true
			if p.server.realAsk != nil {
				return p.server.realAsk(ctx, address)
			}
			return p.server.running, p.server.silent
		},
	})
	code = app.Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func (p player) prismFolder() string {
	return filepath.Join(filepath.Dir(filepath.Dir(p.places.Config)), "PrismLauncher")
}

// withPrism puts Prism Launcher's folder on the player's Mac.
func (p player) withPrism() {
	p.t.Helper()
	if err := os.Mkdir(p.prismFolder(), 0o700); err != nil {
		p.t.Fatal(err)
	}
}

// psOf is the ps and the open of the player's Mac, where Prism Launcher's folder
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

// read returns a file's contents, or "" when there is no such file.
func (p player) read(path string) string {
	p.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		p.t.Fatal(err)
	}
	return string(data)
}

func TestPlacesAreInThePlayersSettingsFolder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	folder, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	got, err := realOutside(nil).places()
	if err != nil {
		t.Fatal(err)
	}
	want := places{Config: filepath.Join(folder, "mcplay", "config.json"), Packs: filepath.Join(folder, "mcplay", "packs")}
	if got != want {
		t.Errorf("places() = %+v, want %+v", got, want)
	}
}

func TestAnUpdatedProcessIsToldOnce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(updatedVariable, "1")
	out := realOutside(nil)
	if !out.updated || os.Getenv(updatedVariable) != "" {
		t.Errorf("updated %v, and the programs that a start runs get %q", out.updated, os.Getenv(updatedVariable))
	}
	if realOutside(nil).updated {
		t.Error("a process that no update started counts as updated")
	}
}

func TestAFailedRestartLeavesTheEnvironmentAlone(t *testing.T) {
	// So that the variable is as it was after the test, whatever restart does.
	t.Setenv(updatedVariable, "")
	out := realOutside(nil)
	// No file is there: a restart that worked would replace the test's process.
	if err := out.restart(filepath.Join(t.TempDir(), "mcplay")); err == nil {
		t.Fatal("restart of a missing program returned no error")
	}
	if got, set := os.LookupEnv(updatedVariable); set {
		t.Errorf("after a failed restart, the programs that a start runs get %q", got)
	}
}

func TestAnswersComeOnlyFromWhereSomeoneCanType(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	defer write.Close()
	if got := typedAnswers(read); got != nil {
		t.Errorf("a pipe gives answers from %v, want none", got)
	}
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if typedAnswers(null) == nil {
		t.Error("a character device gives no answers")
	}
}

func TestVersion(t *testing.T) {
	code, stdout, stderr := newPlayer(t).run("--version")
	if code != 0 || stdout != "mcplay dev\n" || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestHelpListsTheCommandsAndWhatEachIsFor(t *testing.T) {
	code, stdout, stderr := newPlayer(t).run("--help")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "help.txt", stdout)
}
