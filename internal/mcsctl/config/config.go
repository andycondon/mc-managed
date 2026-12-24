// Package config holds mcsctl's settings: their names, what each may be, and
// how they are written in the config file. It reads and writes no file itself.
//
// Doco-CD's API key isn't a setting. It is a secret, in a file of its own.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/andycondon/mc-managed/internal/duration"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
)

// PlayOnlyKey is the setting that says a Mac is set up only to play.
const PlayOnlyKey = "play-only"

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
	Pack            string        // the pack launch starts when none is named, or ""
	GameAddress     string        // the server's game address, as a player types it, or ""
	GameMemory      int           // the most memory launch gives the game, in MiB, or 0
	PlayOnly        bool          // whether this Mac only plays, and isn't the owner's
}

// OffsiteFolder returns the offsite store's folder, or "" when it isn't a folder on this
// machine.
func (c Config) OffsiteFolder() string {
	folder := strings.TrimPrefix(c.OffsiteStore, "local:")
	if !filepath.IsAbs(folder) {
		return ""
	}
	return folder
}

// Setting describes one setting to the owner.
type Setting struct {
	Key     string // its name, in the config file and on the command line
	About   string // what it is; the word in backquotes stands for its value in help
	Default string // the value when it isn't set, or "" when there is none
	// Optional is that the setting may be left unset on the owner's Mac though
	// it has no default. Config then has its zero value.
	Optional bool
	ToPlay   bool // a Mac set up only to play has to have this setting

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
		{Key: "copy-interval", About: "the `age` of the newest offsite copy at which another is due", Default: "1d", read: readCopyInterval},
		{Key: "pack", About: "the `pack` that launch starts when none is named; only launch needs it", Optional: true, ToPlay: true, read: readPack},
		{Key: "game-address", About: "the server's game `address`, as a player types it in Minecraft; only launch needs it", Optional: true, ToPlay: true, read: readGameAddress},
		{Key: "game-memory", About: "the `amount` of memory the game may use, like 6G or 6144M; only launch needs it, and without it Prism Launcher's own setting counts", Optional: true, read: readGameMemory},
		{Key: PlayOnlyKey, About: "set this machine up only to play: no hourly job, and only what launch needs has to be set", Default: "false", read: readPlayOnly},
	}
}

// check reads value into c, and names the setting when the value is bad.
func (s Setting) check(c *Config, value string) error {
	var err error
	switch {
	case value == "":
		err = errors.New("is empty")
	case strings.TrimSpace(value) != value || strings.ContainsFunc(value, unicode.IsControl):
		err = fmt.Errorf("is %q, which starts or ends with a space, or has a line break or control character", value)
	default:
		err = s.read(c, value)
	}
	if err != nil {
		return fmt.Errorf("%s %w", s.Key, err)
	}
	return nil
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

func readPack(c *Config, value string) error {
	if !pack.IsName(value) {
		return fmt.Errorf("is %q, which isn't a pack's name: use a name with no / in it, no space at either end, and no - or . at its start", value)
	}
	c.Pack = value
	return nil
}

var hostShape = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]*$`)

// The address is passed to another program as an argument, so its host can't
// start with -.
func readGameAddress(c *Config, value string) error {
	if !isGameAddress(value) {
		return fmt.Errorf("is %q, which isn't a server's address: write it like play.example.com, 192.0.2.7:25565 or [2001:db8::7]:25565", value)
	}
	c.GameAddress = value
	return nil
}

// The limits of the game's memory, in MiB. The upper one is there to catch a slip
// such as 6144G.
const (
	minGameMemory = 1024
	maxGameMemory = 64 * 1024
)

// memoryShape is how the compose file writes the server's memory.
var memoryShape = regexp.MustCompile(`^([0-9]+)([GM])$`)

func readGameMemory(c *Config, value string) error {
	var number int
	var err error
	parts := memoryShape.FindStringSubmatch(value)
	if parts != nil {
		number, err = strconv.Atoi(parts[1])
	}
	if parts == nil || err != nil {
		return fmt.Errorf("is %q, which isn't an amount of memory: write it like 6G or 6144M", value)
	}
	unit := 1
	if parts[2] == "G" {
		unit = 1024
	}
	// The division comes first, so a huge number can't wrap around.
	if number > maxGameMemory/unit || number*unit < minGameMemory {
		return fmt.Errorf("is %q: use 1G to 64G", value)
	}
	c.GameMemory = number * unit
	return nil
}

func readPlayOnly(c *Config, value string) error {
	if value != "true" && value != "false" {
		return fmt.Errorf("is %q, which isn't true or false", value)
	}
	c.PlayOnly = value == "true"
	return nil
}

// isGameAddress takes a host name, an IPv4 address or an IPv6 address in square
// brackets, each with or without a port.
func isGameAddress(value string) bool {
	if strings.ContainsFunc(value, unicode.IsSpace) || strings.Contains(value, "/") {
		return false
	}
	var port string
	var hasPort bool
	if rest, bracketed := strings.CutPrefix(value, "["); bracketed {
		host, after, closed := strings.Cut(rest, "]")
		ip, err := netip.ParseAddr(host)
		if !closed || err != nil || !ip.Is6() {
			return false
		}
		port, hasPort = strings.CutPrefix(after, ":")
		if !hasPort {
			return after == ""
		}
	} else {
		var host string
		host, port, hasPort = strings.Cut(value, ":")
		if !hostShape.MatchString(host) {
			return false
		}
	}
	return !hasPort || isPort(port)
}

func isPort(value string) bool {
	n, err := strconv.ParseUint(value, 10, 16)
	return err == nil && n > 0
}
