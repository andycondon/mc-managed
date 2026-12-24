// Command mcsctl is the tool for the Minecraft server: its owner's, on the owner's
// machine, and the one a Mac that only plays starts the game with.
package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/disk"
	"github.com/andycondon/mc-managed/internal/mcsctl/catalog"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/gameserver"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/host"
	"github.com/andycondon/mc-managed/internal/mcsctl/hourly"
	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/mcsctl/prism"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/mcsctl/restic"
	"github.com/andycondon/mc-managed/internal/run"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() { os.Exit(newApp(realOutside(run.Exec{})).Run(os.Args[1:], os.Stdout, os.Stderr)) }

// jobPause is how long to wait before asking the host again how a job is.
const jobPause = 10 * time.Second

// prismPause is how long to wait before looking again which programs are running,
// to see whether Prism Launcher has closed or a game has started.
const prismPause = 2 * time.Second

// prismStartLimit is how long a game may take to start. Prism Launcher downloads
// the game on a pack's first start.
const prismStartLimit = 10 * time.Minute

// pollInterval is how often Doco-CD looks for new commits, about.
const pollInterval = time.Minute

// gameHost is all that mcsctl asks of the host.
type gameHost interface {
	report.Host
	job.Host
	offsite.Host
}

// infraRepo is all that mcsctl asks of the infra repo.
type infraRepo interface {
	hold.Repo
	// Release returns the release that is committed now.
	Release(ctx context.Context) (release.Release, error)
	// History returns each release that was ever committed, the oldest first. One
	// that an undo went back to is there again.
	History(ctx context.Context) ([]release.Release, error)
	// Unfinished returns the release or undo that has the game held, or the zero
	// Unfinished when neither does.
	Unfinished(ctx context.Context) (hold.Unfinished, error)
	// HostStore returns what the host's backup job is told of its store.
	HostStore(ctx context.Context) (offsite.HostStore, error)
}

// outside is everything mcsctl reaches beyond its own code. Tests put stand-ins
// in it. Each function is called only when a command needs it, so --help and
// --version work without a home folder.
type outside struct {
	places  func() (files.Places, error)
	host    func(c config.Config, apiKey string) gameHost
	infra   func(c config.Config) infraRepo
	stores  func(c config.Config, hostFolder string) offsite.Stores // the host's store is in hostFolder there
	catalog release.Catalog                                         // knows the newest versions
	// prism returns Prism Launcher on this machine.
	prism    func() (prism.Launcher, error)
	modrinth pack.Modrinth // where the files of a set come from
	// ask asks the game at an address what the server runs.
	ask   func(ctx context.Context, address string) (pack.Running, error)
	stdin io.Reader // the owner's answers
	now   func() time.Time
	zone  *time.Location // the time zone to show times in
	// setUpWatch sets up the hourly job that runs "mcsctl watch", with its output
	// going to log.
	setUpWatch func(ctx context.Context, log string) error
	// takeDownWatch takes that job away, when it is there.
	takeDownWatch func(ctx context.Context) error
}

// realOutside is the real thing, with runner to run ssh, git, make, restic,
// launchctl, ps and open.
func realOutside(runner run.Runner) outside {
	// watchJob is the hourly job, with what taking it away needs of it.
	watchJob := func() (hourly.Job, error) {
		home, err := os.UserHomeDir()
		if err != nil {
			return hourly.Job{}, err
		}
		return hourly.Job{Runner: runner, Folder: filepath.Join(home, "Library", "LaunchAgents"), UID: os.Getuid()}, nil
	}
	return outside{
		places: places,
		host: func(c config.Config, apiKey string) gameHost {
			return host.Host{Runner: runner, SSHName: c.SSHName, Stack: c.Stack, ExchangeFolder: c.ExchangeFolder, APIPort: c.APIPort, APIKey: apiKey, Pause: jobPause}
		},
		infra: func(c config.Config) infraRepo {
			return infra.Repo{Runner: runner, Clone: c.InfraClone, ComposeFile: c.ComposeFile}
		},
		stores: func(c config.Config, hostFolder string) offsite.Stores {
			from := restic.OnHost(runner, c.SSHName, hostFolder)
			stores := offsite.Stores{Host: from, Offsite: restic.Offsite{Store: restic.Store{Runner: runner, Location: c.OffsiteStore}, From: from}}
			if folder := c.OffsiteFolder(); folder != "" {
				stores.FreeDisk = func() (int64, error) { return disk.Free(folder) }
			}
			return stores
		},
		catalog: catalog.Sites{Client: http.DefaultClient},
		prism: func() (prism.Launcher, error) {
			folder, err := os.UserConfigDir()
			if err != nil {
				return prism.Launcher{}, err
			}
			return prism.Launcher{Folder: filepath.Join(folder, "PrismLauncher"), Runner: runner, Pause: prismPause, StartLimit: prismStartLimit}, nil
		},
		modrinth: catalog.Sites{Client: http.DefaultClient},
		ask:      gameserver.Asker{Dial: (&net.Dialer{}).DialContext, LookupSRV: net.DefaultResolver.LookupSRV}.Ask,
		stdin:    os.Stdin,
		now:      time.Now,
		zone:     time.Local,
		setUpWatch: func(ctx context.Context, log string) error {
			watch, err := watchJob()
			if err != nil {
				return err
			}
			// A link in the path is left as it is, so that the job runs what an
			// upgrade puts behind it.
			program, err := os.Executable()
			if err != nil {
				return err
			}
			watch.Program, watch.Path, watch.Log = program, os.Getenv("PATH"), log
			return watch.SetUp(ctx)
		},
		takeDownWatch: func(ctx context.Context) error {
			watch, err := watchJob()
			if err != nil {
				return err
			}
			return watch.TakeDown(ctx)
		},
	}
}

// places finds mcsctl's files in the folder where this machine keeps programs'
// settings: ~/Library/Application Support on a Mac, ~/.config on Linux.
func places() (files.Places, error) {
	folder, err := os.UserConfigDir()
	if err != nil {
		return files.Places{}, err
	}
	return files.In(filepath.Join(folder, "mcsctl")), nil
}

// newApp builds mcsctl.
func newApp(out outside) *cli.App {
	return &cli.App{
		Name:    "mcsctl",
		Version: version,
		Summary: "mcsctl looks after the Minecraft server from its owner's machine, and starts the game on a Mac that only plays.",
		Commands: []*cli.Command{
			releaseCommand(out),
			undoCommand(out),
			backupCommand(out),
			statusCommand(out),
			watchCommand(out),
			launchCommand(out),
			addSetCommand(out),
			configCommand(out),
			installCommand(out),
		},
	}
}
