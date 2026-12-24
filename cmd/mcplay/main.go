// Command mcplay is the player's program: it starts a pack's game in line with
// the server, keeps the mod sets of packs on a Mac, and the settings for playing
// with them.
package main

import (
	"cmp"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/mcplay/gameserver"
	"github.com/andycondon/mc-managed/internal/mcplay/modrinth"
	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/packfiles"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/selfupdate"
)

var version = "dev"

// released is set, the same way, by the build of a release. Only such a copy
// updates itself.
var released string

func main() {
	os.Exit(newApp(realOutside(run.Exec{})).Run(os.Args[1:], os.Stdout, os.Stderr))
}

// outside is everything mcplay reaches beyond its own code. Tests put stand-ins
// in it. Each function is called only when a command needs it, so --help and
// --version work without a home folder.
type outside struct {
	places func() (places, error)
	// prism returns Prism Launcher on this machine.
	prism    func() (prism.Launcher, error)
	modrinth pack.Modrinth // where the files of a set come from
	// ask asks the game at an address what the server runs.
	ask   func(ctx context.Context, address string) (pack.Running, error)
	stdin io.Reader // the player's answers, or nil where nobody can type one
	// self returns the copy of mcplay that is running.
	self     func() (selfupdate.Copy, error)
	releases selfupdate.Site // where new versions come from
	// lookLimit is how long a start looks for a new version, and updateLimit how
	// long it downloads one.
	lookLimit, updateLimit time.Duration
	// updated says that this process was started by an update, so it doesn't
	// look again.
	updated bool
	// restart replaces this process with the program at that path, with the same
	// arguments, folder, terminal and environment, and has it told that an update
	// started it. It returns only when it fails; a stand-in that returns nil has
	// done the whole start.
	restart func(program string) error
}

// How long a start waits between looks at Prism Launcher, and for the game to
// appear.
const (
	prismPause      = 2 * time.Second
	prismStartLimit = 10 * time.Minute
)

// How long a start looks for a new version, and downloads it with its
// checksums, before it goes on without.
const (
	lookLimit   = 3 * time.Second
	updateLimit = 30 * time.Second
)

// updatedVariable is set in the environment of a process that an update started.
// It isn't a flag, since the new version has to take the same command line.
const updatedVariable = "MC_MANAGED_UPDATED"

// realOutside is the real thing, with runner to run ps and open.
func realOutside(runner run.Runner) outside {
	updated := os.Getenv(updatedVariable) != ""
	// Kept from the programs that a start runs.
	os.Unsetenv(updatedVariable)
	return outside{
		self: func() (selfupdate.Copy, error) {
			return selfupdate.Running("mcplay", version, released != "")
		},
		// The install scripts take another address from the same variable.
		releases: selfupdate.Site{Client: http.DefaultClient, Address: cmp.Or(os.Getenv("MC_MANAGED_RELEASE"), selfupdate.GitHub)},
		places:   userPlaces,
		prism: func() (prism.Launcher, error) {
			folder, err := os.UserConfigDir()
			if err != nil {
				return prism.Launcher{}, err
			}
			return prism.Launcher{Folder: filepath.Join(folder, "PrismLauncher"), Runner: runner, Pause: prismPause, StartLimit: prismStartLimit}, nil
		},
		modrinth: modrinth.Site{Client: http.DefaultClient},
		ask:      gameserver.Asker{Dial: (&net.Dialer{}).DialContext, LookupSRV: net.DefaultResolver.LookupSRV}.Ask,
		stdin:    typedAnswers(os.Stdin),

		lookLimit:   lookLimit,
		updateLimit: updateLimit,
		updated:     updated,
		restart: func(program string) error {
			// Only the new process gets it: when Exec fails, this one goes on.
			return syscall.Exec(program, os.Args, append(os.Environ(), updatedVariable+"=1"))
		},
	}
}

// typedAnswers returns in when it is a character device, as a terminal is, and
// otherwise nil, so that a pipe that never ends can't leave a start waiting.
func typedAnswers(in *os.File) io.Reader {
	info, err := in.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return nil
	}
	return in
}

// places are mcplay's own files on this Mac.
type places struct {
	Config string // the config file
	Packs  string // the folder of packs, with a folder for each
}

// placesIn returns mcplay's files below settings, the folder where a machine
// keeps programs' settings. It touches no file.
func placesIn(settings string) places {
	return places{Config: filepath.Join(settings, "mcplay", "config.json"), Packs: string(packfiles.Under(settings))}
}

// userPlaces finds mcplay's files in the folder where this machine keeps
// programs' settings: ~/Library/Application Support on a Mac, ~/.config on
// Linux.
func userPlaces() (places, error) {
	folder, err := os.UserConfigDir()
	if err != nil {
		return places{}, err
	}
	return placesIn(folder), nil
}

func newApp(out outside) *cli.App {
	app := &cli.App{
		Name:    "mcplay",
		Version: version,
		Summary: "mcplay keeps the mods for playing on a Minecraft server.",
		Main:    playCommand(out),
	}
	commandNames := func() []string {
		var names []string
		for _, c := range app.Commands {
			names = append(names, c.Name)
		}
		return names
	}
	app.Commands = []*cli.Command{
		addCommand(out, commandNames),
		configCommand(out, commandNames),
		updateCommand(out),
	}
	return app
}
