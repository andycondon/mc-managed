// Package config holds mcplay's settings: their names, what each may be, and
// how they are written in the config file. It reads and writes no file itself.
package config

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/settings"
)

// Config is every setting, read and checked. All of them may be left unset.
type Config struct {
	Pack        string // the pack mcplay starts when none is named, or ""
	GameAddress string // the server's game address, as a player types it, or ""
	GameMemory  int    // the most memory mcplay gives the game, in MiB, or 0
}

// Setting describes one setting to the player.
type Setting struct {
	Key     string // its name, in the config file and on the command line
	About   string // what it is; the word in backquotes stands for its value in help
	Default string // the value when it isn't set, or "" when there is none

	// read checks a value and puts it in c. Its error is what is wrong with
	// the value, worded to follow the setting's name.
	read func(c *Config, value string) error
}

// Settings returns every setting, in the order to show them.
func Settings() []Setting {
	return []Setting{
		{Key: "pack", About: "the `pack` that mcplay starts when none is named", read: readPack},
		{Key: "game-address", About: "the server's game `address`, as a player types it in Minecraft", read: readGameAddress},
		{Key: "game-memory", About: "the `amount` of memory the game may use, like 6G or 6144M; without it Prism Launcher's own setting counts", read: readGameMemory},
	}
}

// Values is what the config file says, good or bad, so that one bad value can
// be shown and put right without losing the others. The zero Values sets
// nothing.
type Values struct {
	byKey settings.Values
}

// Decode reads the config file's contents: a JSON object with a string for each
// setting. It fails only when the contents aren't an object, or aren't JSON at
// all; Config finds what is wrong inside an object.
func Decode(data []byte) (Values, error) {
	byKey, err := settings.Decode(data)
	return Values{byKey}, err
}

// Encode returns the config file's contents.
func (v Values) Encode() ([]byte, error) {
	return v.byKey.Encode()
}

// Show returns the setting's value for people to read: as it is written, good
// or bad, or its default when it isn't set.
func (v Values) Show(s Setting) string {
	return v.byKey.Show(s.Key, s.Default)
}

// Set returns v with one setting changed, and every other value as it was, good
// or bad. It refuses a setting that doesn't exist, and a bad value.
func (v Values) Set(key, value string) (Values, error) {
	byKey, err := rules().Set(v.byKey, key, value)
	return Values{byKey}, err
}

// FirstPack returns v with name as the pack, and first true, when v has no
// pack. When v has one, even a bad value, it returns v as it was, and first
// false. Every other value stays, good or bad.
func (v Values) FirstPack(name string) (changed Values, first bool, err error) {
	if _, ok := v.byKey["pack"]; ok {
		return v, false, nil
	}
	changed, err = v.Set("pack", name)
	if err != nil {
		return v, false, err
	}
	return changed, true, nil
}

// Config checks every value, and returns them as a Config. Its error has a line
// for each thing that is wrong, naming the setting.
func (v Values) Config() (Config, error) {
	return rules().Config(v.byKey)
}

// rules are the settings as the shared code checks them.
func rules() settings.Rules[Config] {
	var rules settings.Rules[Config]
	for _, s := range Settings() {
		rules = append(rules, settings.Rule[Config]{Key: s.Key, Default: s.Default, Read: s.read})
	}
	return rules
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
