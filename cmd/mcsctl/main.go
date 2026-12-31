// Command mcsctl is the tool for the Minecraft server: its owner's, on the owner's
// machine.
package main

import (
	"cmp"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/andycondon/mc-managed/internal/cli"
	"github.com/andycondon/mc-managed/internal/disk"
	"github.com/andycondon/mc-managed/internal/mcsctl/catalog"
	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/mcsctl/host"
	"github.com/andycondon/mc-managed/internal/mcsctl/hourly"
	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/mcsctl/job"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/mcsctl/restic"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/packfiles"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/selfupdate"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// released is set, the same way, by the build of a release. Only such a copy
// updates itself.
var released string

func main() { os.Exit(newApp(realOutside(run.Exec{})).Run(os.Args[1:], os.Stdout, os.Stderr)) }

// jobPause is how long to wait before asking the host again how a job is.
const jobPause = 10 * time.Second

// pollInterval is how often Doco-CD looks for new commits, about.
const pollInterval = time.Minute

// gameHost is all that mcsctl asks of the host.
type gameHost interface {
	report.Host
	job.Host
	offsite.Host
	offsite.TerrainHost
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
	// TerrainStore returns what the job that backs up the terrain is told of its
	// store, when the infra repo has one.
	TerrainStore(ctx context.Context) (offsite.TerrainStore, bool, error)
}

// outside is everything mcsctl reaches beyond its own code. Tests put stand-ins
// in it. Each function is called only when a command needs it, so --help and
// --version work without a home folder.
type outside struct {
	places func() (files.Places, error)
	host   func(c config.Config, apiKey string) gameHost
	infra  func(c config.Config) infraRepo
	packs  func() (pack.Packs, error)                              // reads mcplay's packs on this Mac
	stores func(c config.Config, hostFolder string) offsite.Stores // the host's store is in hostFolder there
	// terrainStores is stores for the terrain's backups.
	terrainStores func(c config.Config, hostFolder string) offsite.Stores
	catalog       release.Catalog // knows the newest versions
	stdin         io.Reader       // the owner's answers
	now           func() time.Time
	zone          *time.Location // the time zone to show times in
	// setUpWatch sets up the hourly job that runs "mcsctl watch", with its output
	// going to log.
	setUpWatch func(ctx context.Context, log string) error
	// self returns the copy of mcsctl that is running.
	self     func() (selfupdate.Copy, error)
	releases selfupdate.Site // where new versions come from
}

// realOutside is the real thing, with runner to run ssh, git, make, restic,
// launchctl.
func realOutside(runner run.Runner) outside {
	return outside{
		self: func() (selfupdate.Copy, error) {
			return selfupdate.Running("mcsctl", version, released != "")
		},
		// The install scripts take another address from the same variable.
		releases: selfupdate.Site{Client: http.DefaultClient, Address: cmp.Or(os.Getenv("MC_MANAGED_RELEASE"), selfupdate.GitHub)},
		places:   places,
		packs: func() (pack.Packs, error) {
			settings, err := os.UserConfigDir()
			if err != nil {
				return nil, err
			}
			return packfiles.Under(settings).Packs()
		},
		host: func(c config.Config, apiKey string) gameHost {
			return host.Host{Runner: runner, SSHName: c.SSHName, Stack: c.Stack, ExchangeFolder: c.ExchangeFolder, APIPort: c.APIPort, APIKey: apiKey, Pause: jobPause}
		},
		infra: func(c config.Config) infraRepo {
			return infra.Repo{Runner: runner, Clone: c.InfraClone, ComposeFile: c.ComposeFile}
		},
		stores: func(c config.Config, hostFolder string) offsite.Stores {
			return storesOf(runner, restic.OnHost(runner, c.SSHName, hostFolder), c.OffsiteStore, c.OffsiteFolder())
		},
		terrainStores: func(c config.Config, hostFolder string) offsite.Stores {
			from := restic.OnHost(runner, c.SSHName, hostFolder)
			from.Name = "the host's terrain store"
			return storesOf(runner, from, c.TerrainOffsiteStore, c.TerrainOffsiteFolder())
		},
		catalog: catalog.Sites{Client: http.DefaultClient},
		stdin:   os.Stdin,
		now:     time.Now,
		zone:    time.Local,
		setUpWatch: func(ctx context.Context, log string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			// A link in the path is left as it is, so that the job runs what an
			// upgrade puts behind it.
			program, err := os.Executable()
			if err != nil {
				return err
			}
			watch := hourly.Job{Runner: runner, Folder: filepath.Join(home, "Library", "LaunchAgents"), UID: os.Getuid(),
				Program: program, Path: os.Getenv("PATH"), Log: log}
			return watch.SetUp(ctx)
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
		Summary: "mcsctl looks after the Minecraft server from its owner's machine.",
		Commands: []*cli.Command{
			releaseCommand(out),
			undoCommand(out),
			backupCommand(out),
			statusCommand(out),
			watchCommand(out),
			configCommand(out),
			installCommand(out),
			updateCommand(out),
		},
	}
}

// storesOf returns the host's store from and the offsite store at location. folder is
// the folder on this machine that location names, or empty when it names none.
func storesOf(runner run.Runner, from restic.Store, location, folder string) offsite.Stores {
	stores := offsite.Stores{Host: from, Offsite: restic.Offsite{Store: restic.Store{Runner: runner, Location: location}, From: from}}
	if folder != "" {
		stores.FreeDisk = func() (int64, error) { return disk.Free(folder) }
	}
	return stores
}
