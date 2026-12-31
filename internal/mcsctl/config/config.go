// Package config holds mcsctl's settings: their names, what each may be, and
// how they are written in the config file. It reads and writes no file itself.
//
// Doco-CD's API key isn't a setting. It is a secret, in a file of its own.
package config

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/andycondon/mc-managed/internal/duration"
)

// Config is every setting, read and checked. Only Values.Config makes one.
type Config struct {
	SSHName         string        // what ssh calls the host
	DisplayName     string        // what messages call the host
	Stack           string        // the game's stack on the host, as Doco-CD names it
	ExchangeFolder  string        // the host's folder that mcs-guard and mcsctl pass files through
	APIPort         string        // the port of Doco-CD's API on the host's loopback
	InfraClone      string        // the folder with the infra repo's clone, a full path
	ComposeFile     string        // the game's compose file, a path inside InfraClone
	AllowedLicences []string      // the licences a mod may have, as Modrinth names them
	OffsiteStore    string        // where the offsite store is, as restic takes it
	OffsiteStoreID  string        // the ID the offsite store must have
	CopyInterval    time.Duration // how old the newest offsite copy may be before another is due

	// The terrain backup's own offsite store, apart from the world's. Each is ""
	// when it isn't set: see CheckTerrainOffsite.
	TerrainOffsiteStore   string // where it is, as restic takes it
	TerrainOffsiteStoreID string // the ID it must have
}

// OffsiteFolder returns the offsite store's folder, or "" when it isn't a folder on this
// machine.
func (c Config) OffsiteFolder() string {
	return localFolder(c.OffsiteStore)
}

// TerrainOffsiteFolder is OffsiteFolder for the terrain's offsite store.
func (c Config) TerrainOffsiteFolder() string {
	return localFolder(c.TerrainOffsiteStore)
}

// localFolder returns the folder a restic location names, or "" when it isn't a
// folder on this machine.
func localFolder(location string) string {
	folder := strings.TrimPrefix(location, "local:")
	if !filepath.IsAbs(folder) {
		return ""
	}
	return folder
}

// CheckTerrainOffsite says whether the terrain's offsite store is set, for a
// server that backs up its terrain. Its error names each setting that isn't,
// and the command that sets it.
func (c Config) CheckTerrainOffsite() error {
	var unset, commands []string
	for _, s := range []struct{ key, stands, value string }{
		{"terrain-offsite-store", "<location>", c.TerrainOffsiteStore},
		{"terrain-offsite-store-id", "<ID>", c.TerrainOffsiteStoreID},
	} {
		if s.value == "" {
			unset = append(unset, s.key+" isn't set")
			commands = append(commands, fmt.Sprintf("`mcsctl config set %s %s`", s.key, s.stands))
		}
	}
	if len(unset) == 0 {
		return nil
	}
	return fmt.Errorf("the server backs up its terrain, but %s: run %s", strings.Join(unset, " and "), strings.Join(commands, " and "))
}

// Setting describes one setting to the owner.
type Setting struct {
	Key     string // its name, in the config file and on the command line
	About   string // what it is; the word in backquotes stands for its value in help
	Default string // the value when it isn't set, or "" when there is none
	// Optional says that a config is good without it, though it has no default.
	Optional bool

	// read checks a value and puts it in c. Its error is what is wrong with
	// the value, worded to follow the setting's name.
	read func(c *Config, value string) error
}

// Settings returns every setting, in the order to show them. No default names
// a host, a network or a cloud service: those differ from owner to owner.
func Settings() []Setting {
	return []Setting{
		{Key: "ssh-name", About: "the `name` ssh reaches the host by", read: readSSHName},
		{Key: "display-name", About: "the `name` messages call the host by", Default: "the server", read: readDisplayName},
		{Key: "stack", About: "the `name` of the game's stack on the host, as in Doco-CD", read: readStack},
		{Key: "exchange-folder", About: "the `folder` on the host that mcs-guard leaves its report in", read: readExchangeFolder},
		{Key: "api-port", About: "the `port` Doco-CD's API has on the host itself", read: readAPIPort},
		{Key: "infra-clone", About: "the `folder` with this machine's clone of the infra repo", read: readInfraClone},
		{Key: "compose-file", About: "the game's compose `file`, as a path inside the clone", read: readComposeFile},
		{Key: "allowed-licences", About: "the `licences` a mod may have, separated by commas", read: readAllowedLicences},
		{Key: "offsite-store", About: "the `location` of the offsite store, as restic takes it; it is shown in full, so leave out any password", read: readOffsiteStore},
		{Key: "offsite-store-id", About: "the `ID` the offsite store must have", read: readOffsiteStoreID},
		{Key: "terrain-offsite-store", About: "the `location` of the offsite store for the terrain's backup, the terrain's own and not the world's, as restic takes it; needed only when the server backs up its terrain; it is shown in full, so leave out any password", Optional: true, read: readTerrainOffsiteStore},
		{Key: "terrain-offsite-store-id", About: "the `ID` the terrain's own offsite store, not the world's, must have; needed only when the server backs up its terrain", Optional: true, read: readTerrainOffsiteStoreID},
		{Key: "copy-interval", About: "the `age` of the newest offsite copy at which another is due", Default: "1d", read: readCopyInterval},
	}
}

func readSSHName(c *Config, value string) error {
	if strings.HasPrefix(value, "-") || strings.ContainsFunc(value, unicode.IsSpace) {
		return fmt.Errorf("is %q, which isn't an ssh name: it can't have a space or start with -", value)
	}
	c.SSHName = value
	return nil
}

func readDisplayName(c *Config, value string) error {
	c.DisplayName = value
	return nil
}

// stackShape is Docker Compose's rule for a project's name.
var stackShape = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

func readStack(c *Config, value string) error {
	if !stackShape.MatchString(value) {
		return fmt.Errorf("is %q, which isn't a stack's name: use small letters, digits, - and _, with a letter or digit first", value)
	}
	c.Stack = value
	return nil
}

// The host's paths are Linux's, whatever this machine's are.
func readExchangeFolder(c *Config, value string) error {
	if !path.IsAbs(value) {
		return fmt.Errorf("is %q, which isn't a full path on the host: start it with /", value)
	}
	c.ExchangeFolder = value
	return nil
}

func readAPIPort(c *Config, value string) error {
	if !isPort(value) {
		return fmt.Errorf("is %q, which isn't a port: use a number from 1 to 65535", value)
	}
	c.APIPort = value
	return nil
}

func readInfraClone(c *Config, value string) error {
	if !filepath.IsAbs(value) {
		return fmt.Errorf("is %q, which isn't a full path: start it with /", value)
	}
	c.InfraClone = value
	return nil
}

func readComposeFile(c *Config, value string) error {
	if !filepath.IsLocal(value) {
		return fmt.Errorf("is %q, which isn't a path inside the infra repo's clone", value)
	}
	if ext := filepath.Ext(value); ext != ".yaml" && ext != ".yml" {
		return fmt.Errorf("is %q, which isn't a .yaml or .yml file", value)
	}
	c.ComposeFile = value
	return nil
}

var licenceShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+-]*$`)

func readAllowedLicences(c *Config, value string) error {
	var licences []string
	for licence := range strings.SplitSeq(value, ",") {
		licence = strings.TrimSpace(licence)
		if !licenceShape.MatchString(licence) {
			return fmt.Errorf("has %q, which isn't a licence's ID: write them like MIT,Apache-2.0", licence)
		}
		licences = append(licences, licence)
	}
	c.AllowedLicences = licences
	return nil
}

// remoteShape is a restic location that isn't a folder: one of restic's kinds,
// and what follows. A kind that restic gains has to be added here.
var remoteShape = regexp.MustCompile(`^(azure|b2|gs|rclone|rest|s3|sftp|swift):.`)

// A folder may have restic's local: before it. A relative one is refused
// because the hourly job runs in another folder than the owner does.
func readOffsiteStore(c *Config, value string) error {
	if (Config{OffsiteStore: value}).OffsiteFolder() == "" && !remoteShape.MatchString(value) {
		return fmt.Errorf("is %q, which is neither a folder's full path nor a restic location with its kind first, like sftp:", value)
	}
	c.OffsiteStore = value
	return nil
}

var storeIDShape = regexp.MustCompile(`^[0-9a-f]{64}$`)

func readOffsiteStoreID(c *Config, value string) error {
	if !storeIDShape.MatchString(value) {
		return fmt.Errorf("is %q, which isn't a store's ID: use the 64 digits and letters a to f that `restic cat config` shows as its id", value)
	}
	c.OffsiteStoreID = value
	return nil
}

// The terrain's store takes what the world's takes.
func readTerrainOffsiteStore(c *Config, value string) error {
	var world Config
	err := readOffsiteStore(&world, value)
	c.TerrainOffsiteStore = world.OffsiteStore
	return err
}

func readTerrainOffsiteStoreID(c *Config, value string) error {
	var world Config
	err := readOffsiteStoreID(&world, value)
	c.TerrainOffsiteStoreID = world.OffsiteStoreID
	return err
}

// The limits of the copy interval. A copy is looked for about hourly, so less
// than an hour means nothing.
const (
	minCopyInterval = time.Hour
	maxCopyInterval = 30 * 24 * time.Hour
)

func readCopyInterval(c *Config, value string) error {
	interval, err := duration.Parse(value)
	if err != nil {
		return fmt.Errorf("is %q, which isn't a length of time: write it like 1d or 36h", value)
	}
	if interval < minCopyInterval || interval > maxCopyInterval {
		return fmt.Errorf("is %q: use 1h to 30d", value)
	}
	c.CopyInterval = interval
	return nil
}

func isPort(value string) bool {
	n, err := strconv.ParseUint(value, 10, 16)
	return err == nil && n > 0
}
