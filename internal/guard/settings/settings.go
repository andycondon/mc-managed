// Package settings holds mcs-guard's own settings: their names, which jobs each is
// for, and what each may be. Each is an environment variable, set on the job in the
// host's compose file.
//
// It checks no value of the game's settings or of Doco-CD's, since those aren't ours.
// It only reads the two of the game's that a job shares, LEVEL and RCON_PASSWORD.
package settings

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/duration"
	"github.com/andycondon/mc-managed/internal/protection"
	"github.com/andycondon/mc-managed/internal/retention"
)

// Job is one of mcs-guard's jobs on the host, by the name of its command.
type Job string

const (
	Backup     Job = "backup"
	Protect    Job = "protect"
	Undo       Job = "undo"
	Status     Job = "status"
	RecordCopy Job = "record-copy"
	Restore    Job = "restore"
	// BackupTerrain backs up the world's terrain, in a store of its own.
	BackupTerrain Job = "backup-terrain"
)

// Settings is every setting of one job, read and checked. Only Read makes one. What
// is only for another job is left empty.
//
// A server makes terrain backups when TerrainStoreID is set.
type Settings struct {
	World             string        // the world's folder, as a path inside the folder that holds it
	StoreID           string        // the ID the backup store must have
	SkipPaths         []string      // what a backup leaves out, as paths inside the folder that holds the world
	MinFreeDisk       int64         // the room a job must leave on the disk, in bytes
	WarnIfNoBackupFor time.Duration // how old the newest backup may get before a warning
	WarnIfNoCopyFor   time.Duration // how old the newest offsite copy may get before a warning
	Release           string        // the ID of the release that is committed now, or "" before the first one
	DataVersion       int           // that release's data version, or 0 before the first one
	TerrainStoreID    string        // the ID of the terrain's store, or "" when nothing is said of terrain
	// How long ago the last good run of the terrain backup may be, and how long the
	// newest terrain backup may wait for its offsite copy, before a warning.
	WarnIfNoTerrainBackupFor time.Duration
	WarnIfNoTerrainCopyFor   time.Duration
	Retention                Retention // for backup
	NextRelease              string    // for protect: the ID of the release about to be committed, or "" when none is asked for
	NextVersion              string    // for protect: that release's Minecraft version
	NextDataVersion          int       // for protect: that version's data version
	AcceptCutStop            bool      // for protect: go ahead though the game's last stop was cut short
	UndoID                   string    // for undo: the ID of this undo, or "" when none is asked for
	UndoTo                   string    // for undo: the ID of the release to go back to
	ConsolePassword          string    // for record-copy: the password of the game's console
}

// Retention is which backups a trim of the store keeps.
type Retention struct {
	Daily, Weekly, Monthly int
	KeepReleases           int           // how many releases' backups stay protected
	ProtectFor             time.Duration // how long each of them does
}

// setting is one setting, and how to read it.
type setting struct {
	name  string
	jobs  []Job  // the jobs it is for
	needs []Job  // those of them that can't run without it
	with  string // another setting that, once it is set, can't do without this one, or ""
	unset string // the value when it isn't set, or ""

	// read checks a value and puts it in s. Its error is what is wrong with the
	// value, worded to follow the setting's name.
	read func(s *Settings, value string) error
}

var (
	everyJob   = []Job{Backup, Protect, Undo, Status, RecordCopy, Restore, BackupTerrain}
	useStore   = []Job{Backup, Protect, Undo, Status, Restore, BackupTerrain}
	fillDisk   = []Job{Backup, Protect, Undo, Restore, BackupTerrain}
	showAge    = []Job{Backup, Status}
	showCopy   = []Job{Backup, Status, RecordCopy}
	recordCopy = []Job{RecordCopy}
	backup     = []Job{Backup}
	protect    = []Job{Protect}
	undo       = []Job{Undo}
)

// all is every setting, in the order to name the bad ones.
var all = []setting{
	{name: "MCS_STORE_ID", jobs: everyJob, needs: useStore, read: readStoreID(func(s *Settings) *string { return &s.StoreID })},
	{name: "MCS_SKIP_PATHS", jobs: everyJob, read: readSkipPaths},
	{name: "MCS_MIN_FREE_DISK", jobs: everyJob, needs: fillDisk, read: readMinFreeDisk},
	{name: "MCS_WARN_IF_NO_BACKUP_FOR", jobs: everyJob, needs: showAge, read: length(time.Hour, "1h", func(s *Settings) *time.Duration { return &s.WarnIfNoBackupFor })},
	{name: "MCS_WARN_IF_NO_COPY_FOR", jobs: everyJob, needs: showCopy, read: length(time.Hour, "1h", func(s *Settings) *time.Duration { return &s.WarnIfNoCopyFor })},
	{name: "MCS_RELEASE", jobs: everyJob, read: id(func(s *Settings) *string { return &s.Release })},
	{name: "MCS_DATA_VERSION", jobs: everyJob, read: dataVersion(func(s *Settings) *int { return &s.DataVersion })},

	{name: "MCS_TERRAIN_STORE_ID", jobs: showAge, read: readStoreID(func(s *Settings) *string { return &s.TerrainStoreID })},
	{name: "MCS_WARN_IF_NO_TERRAIN_BACKUP_FOR", jobs: showAge, unset: "35d", read: length(time.Hour, "1h", func(s *Settings) *time.Duration { return &s.WarnIfNoTerrainBackupFor })},
	{name: "MCS_WARN_IF_NO_TERRAIN_COPY_FOR", jobs: showAge, unset: "72h", read: length(time.Hour, "1h", func(s *Settings) *time.Duration { return &s.WarnIfNoTerrainCopyFor })},

	{name: "MCS_KEEP_DAILY", jobs: backup, needs: backup, read: count(retention.LeastDaily, func(s *Settings) *int { return &s.Retention.Daily })},
	{name: "MCS_KEEP_WEEKLY", jobs: backup, needs: backup, read: count(retention.LeastWeekly, func(s *Settings) *int { return &s.Retention.Weekly })},
	{name: "MCS_KEEP_MONTHLY", jobs: backup, needs: backup, read: count(retention.LeastMonthly, func(s *Settings) *int { return &s.Retention.Monthly })},
	{name: "MCS_KEEP_RELEASES", jobs: backup, unset: protection.DefaultKeepReleases, read: count(retention.LeastReleases, func(s *Settings) *int { return &s.Retention.KeepReleases })},
	{name: "MCS_PROTECT_FOR", jobs: backup, unset: protection.DefaultProtectFor, read: length(retention.LeastProtectDays*24*time.Hour, fmt.Sprintf("%dd", retention.LeastProtectDays), func(s *Settings) *time.Duration { return &s.Retention.ProtectFor })},

	{name: "MCS_NEXT_RELEASE", jobs: protect, read: id(func(s *Settings) *string { return &s.NextRelease })},
	{name: "MCS_NEXT_VERSION", jobs: protect, with: "MCS_NEXT_RELEASE", read: id(func(s *Settings) *string { return &s.NextVersion })},
	{name: "MCS_NEXT_DATA_VERSION", jobs: protect, with: "MCS_NEXT_RELEASE", read: dataVersion(func(s *Settings) *int { return &s.NextDataVersion })},
	{name: "MCS_ACCEPT_CUT_STOP", jobs: protect, read: readAcceptCutStop},

	{name: "MCS_UNDO_ID", jobs: undo, read: id(func(s *Settings) *string { return &s.UndoID })},
	{name: "MCS_UNDO_TO", jobs: undo, with: "MCS_UNDO_ID", read: id(func(s *Settings) *string { return &s.UndoTo })},

	{name: "RCON_PASSWORD", jobs: recordCopy, needs: recordCopy, read: readConsolePassword},
}

// Read reads the settings of a job. getenv returns an environment variable's value,
// and "" when it isn't set: an empty setting is one that isn't set. The error has a
// line for each setting that is bad or missing, starting with its name.
func Read(job Job, getenv func(name string) string) (Settings, error) {
	var s Settings
	var problems []error
	for _, one := range all {
		if !slices.Contains(one.jobs, job) {
			continue
		}
		value := cmp.Or(getenv(one.name), one.unset)
		switch {
		case value != "":
			if err := one.read(&s, value); err != nil {
				problems = append(problems, fmt.Errorf("%s %w", one.name, err))
			}
		case slices.Contains(one.needs, job):
			problems = append(problems, fmt.Errorf("%s isn't set", one.name))
		case one.with != "" && getenv(one.with) != "":
			problems = append(problems, fmt.Errorf("%s isn't set, though %s is", one.name, one.with))
		}
	}
	// LEVEL is the world's folder. It is the game's setting, with the game's default.
	// The folder that holds the world is mounted at /data, so LEVEL may start with that.
	s.World = strings.TrimPrefix(path.Clean(cmp.Or(getenv("LEVEL"), "world")), "/data/")
	for _, skip := range s.SkipPaths {
		if skip == s.World || strings.HasPrefix(s.World, skip+"/") {
			problems = append(problems, fmt.Errorf("MCS_SKIP_PATHS has %q, which would leave the world out of its backups", skip))
		}
	}
	if len(problems) > 0 {
		return Settings{}, errors.Join(problems...)
	}
	return s, nil
}

var storeIDShape = regexp.MustCompile(`^[0-9a-f]{64}$`)

func readStoreID(field func(*Settings) *string) func(*Settings, string) error {
	return func(s *Settings, value string) error {
		if !storeIDShape.MatchString(value) {
			return fmt.Errorf("is %q, which isn't a store's ID: use the 64 digits and letters a to f that `restic cat config` shows as its id", value)
		}
		*field(s) = value
		return nil
	}
}

// A skipped path is one path and no pattern, so that it leaves out nothing else. Read
// refuses one that leaves out the whole world. One inside the world is allowed, even
// one the world can't do without, such as its level.dat: that is the owner's own risk.
func readSkipPaths(s *Settings, value string) error {
	var paths []string
	for skip := range strings.SplitSeq(value, ",") {
		skip = strings.TrimSpace(skip)
		if !filepath.IsLocal(skip) || path.Clean(skip) == "." || strings.ContainsAny(skip, `*?[\`) {
			return fmt.Errorf("has %q, which isn't a path inside the folder that holds the world: write them like logs,cache", skip)
		}
		paths = append(paths, path.Clean(skip))
	}
	s.SkipPaths = paths
	return nil
}

// sizeShape is a number and its unit. A number alone is refused, since 20 is more
// likely to be meant as 20G than as 20 bytes.
var sizeShape = regexp.MustCompile(`^([0-9]+)([MGT])$`)

func readMinFreeDisk(s *Settings, value string) error {
	unit := map[string]int64{"M": 1 << 20, "G": 1 << 30, "T": 1 << 40}
	if parts := sizeShape.FindStringSubmatch(value); parts != nil {
		n, err := strconv.ParseInt(parts[1], 10, 64)
		if err == nil && n > 0 && n <= math.MaxInt64/unit[parts[2]] {
			s.MinFreeDisk = n * unit[parts[2]]
			return nil
		}
	}
	return fmt.Errorf("is %q, which isn't an amount of disk: write it like 500M or 20G", value)
}

// readConsolePassword takes any password, since the game says whether it is the right
// one when record-copy asks it.
func readConsolePassword(s *Settings, value string) error {
	s.ConsolePassword = value
	return nil
}

func readAcceptCutStop(s *Settings, value string) error {
	if value != "true" {
		return fmt.Errorf("is %q: use true, or leave it empty", value)
	}
	s.AcceptCutStop = true
	return nil
}

// length reads a length of time of at least least, which people write as written.
func length(least time.Duration, written string, field func(*Settings) *time.Duration) func(*Settings, string) error {
	return func(s *Settings, value string) error {
		d, err := duration.Parse(value)
		if err != nil {
			return fmt.Errorf("is %q, which isn't a length of time: write it like 30d or 36h", value)
		}
		if d < least {
			return fmt.Errorf("is %q: use %s or more", value, written)
		}
		*field(s) = d
		return nil
	}
}

// count reads how many of something to keep, at least least.
func count(least int, field func(*Settings) *int) func(*Settings, string) error {
	return func(s *Settings, value string) error {
		n, err := retention.Count(value, least)
		if err != nil {
			return err
		}
		*field(s) = n
		return nil
	}
}

func dataVersion(field func(*Settings) *int) func(*Settings, string) error {
	return func(s *Settings, value string) error {
		n, err := strconv.ParseInt(value, 10, 32)
		if err != nil || n < 1 {
			return fmt.Errorf("is %q, which isn't a data version: use Minecraft's number for its world format, such as 4671", value)
		}
		*field(s) = int(n)
		return nil
	}
}

// idShape is what a release's ID, a Minecraft version and an undo's ID have in
// common. Each is safe as a folder's name and as a tag in the store.
var idShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func id(field func(*Settings) *string) func(*Settings, string) error {
	return func(s *Settings, value string) error {
		if !idShape.MatchString(value) {
			return fmt.Errorf("is %q: use letters, digits, ., _ and -, with a letter or digit first", value)
		}
		*field(s) = value
		return nil
	}
}
