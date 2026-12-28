// Package prism reads and changes what Prism Launcher keeps on this Mac: the
// instances, each a copy of the game with its own versions, mods and settings.
package prism

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/run"
)

const (
	launcherFile   = "prismlauncher.cfg"
	instanceFile   = "instance.cfg"
	componentsFile = "mmc-pack.json"

	// leastMemory is Prism's own default for the memory a game starts with, in MiB.
	leastMemory = 512
)

// Launcher is Prism Launcher on this Mac.
type Launcher struct {
	Folder     string        // Prism's own folder
	Runner     run.Runner    // runs ps and open
	Pause      time.Duration // how long Start waits before it looks for the game again
	StartLimit time.Duration // how long a game may take to start
}

// Instance returns the instance that mcplay keeps for a pack, whether it is there
// yet or not.
func (l Launcher) Instance(pack string) (Instance, error) {
	return l.instance("mcplay-" + pack)
}

// TryInstance returns the instance in which mcplay tries a set in a file, for the
// pack it names, whether it is there yet or not. No pack's Instance has its folder.
func (l Launcher) TryInstance(pack string) (Instance, error) {
	return l.instance("try-mcplay-" + pack)
}

// instance returns the instance in the folder of that name among Prism's instances.
func (l Launcher) instance(name string) (Instance, error) {
	_, err := os.Stat(l.Folder)
	if errors.Is(err, fs.ErrNotExist) {
		return Instance{}, errors.New("Prism Launcher has no folder on this Mac: install it, open it once and sign in, then launch again")
	}
	if err != nil {
		return Instance{}, fmt.Errorf("Prism Launcher's folder can't be read: %w", err)
	}
	path := filepath.Join(l.Folder, launcherFile)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Instance{}, unusable(path, err)
	}
	cfg := parseSettings(data)
	return Instance{
		Folder: filepath.Join(l.folder(cfg, "InstanceDir", "instances"), name),
		Javas:  l.folder(cfg, "JavaDir", "java"),
	}, nil
}

// folder returns the folder that key sets, or the usual one when it sets none. Prism
// takes a path that isn't absolute from its own folder.
func (l Launcher) folder(cfg settings, key, usual string) string {
	path, _ := cfg.get(key)
	if path == "" {
		path = usual
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(l.Folder, path)
	}
	return path
}

// Instance is one of Prism's instances, in its folder.
type Instance struct {
	Folder string
	Javas  string // where Prism keeps the Javas it downloads, or "" when that isn't known
}

// Exists says whether anything is at the instance's folder.
func (i Instance) Exists() (bool, error) {
	_, err := os.Lstat(i.Folder)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("Prism Launcher's instance can't be looked for: %w", err)
	}
	return true, nil
}

// GameFolder returns the folder that the game runs in, as Prism chooses it.
func (i Instance) GameFolder() string {
	folder, dotted := filepath.Join(i.Folder, "minecraft"), filepath.Join(i.Folder, ".minecraft")
	if _, err := os.Stat(folder); err != nil {
		if _, err := os.Stat(dotted); err == nil {
			return dotted
		}
	}
	return folder
}

// Game is what an instance plays.
type Game struct {
	Minecraft    string
	FabricLoader string
	// JavaArgs is written as the function JavaArgs writes them. It is "" when the
	// instance has none of its own: it takes Prism's for every instance, or the
	// player turned them off for this one.
	JavaArgs string
	// Memory is the most memory the game may use, in MiB. Read, it is 0 when the
	// instance has no amount of its own, so Prism's for every instance counts. Set
	// or created with 0, the instance's memory is left as it is.
	Memory int
}

// Game reads what the instance plays. Its Minecraft is "" when the instance's
// Fabric mappings are for another version.
func (i Instance) Game() (Game, error) {
	cfg, parts, err := i.read()
	if err != nil {
		return Game{}, err
	}
	g := Game{FabricLoader: parts.version(loaderUID)}
	if v := parts.version(minecraftUID); v == parts.version(intermediaryUID) {
		g.Minecraft = v
	}
	g.JavaArgs = javaArgs(cfg)
	g.Memory = memory(cfg)
	return g, nil
}

// SetGame makes the instance play g. It writes only a file that has to change.
func (i Instance) SetGame(g Game) error {
	cfg, parts, err := i.read()
	if err != nil {
		return err
	}
	if parts.set(g.Minecraft, g.FabricLoader) {
		if err := writeComponents(filepath.Join(i.Folder, componentsFile), parts); err != nil {
			return err
		}
	}
	newArgs := javaArgs(cfg) != g.JavaArgs
	if newArgs {
		setJavaArgs(&cfg, g.JavaArgs)
	}
	newMemory := changeMemory(&cfg, g.Memory)
	if !newArgs && !newMemory {
		return nil
	}
	return write(filepath.Join(i.Folder, instanceFile), cfg.bytes())
}

// HasPrismsJava says whether the instance is set to one Java that is Prism's to choose:
// one that Prism found by itself, or one that it downloaded. Prism sets that before a
// start, and keeps to it when the instance moves to a Minecraft that needs another. A
// Java that the player set doesn't count.
func (i Instance) HasPrismsJava() (bool, error) {
	cfg, _, err := i.read()
	if err != nil {
		return false, err
	}
	return i.hasPrismsJava(cfg), nil
}

func (i Instance) hasPrismsJava(cfg settings) bool {
	if override, _ := cfg.get("OverrideJavaLocation"); override != "true" {
		return false
	}
	// Prism turns this off when the player types or picks another Java.
	if automatic, _ := cfg.get("AutomaticJava"); automatic == "true" {
		return true
	}
	java, _ := cfg.get("JavaPath")
	return i.Javas != "" && strings.HasPrefix(filepath.Clean(java), filepath.Clean(i.Javas)+string(filepath.Separator))
}

// LetPrismChooseJava has Prism choose the instance's Java again at the next start, when
// the one it is set to is Prism's to choose.
func (i Instance) LetPrismChooseJava() error {
	cfg, _, err := i.read()
	if err != nil || !i.hasPrismsJava(cfg) {
		return err
	}
	cfg.set("OverrideJavaLocation", "false")
	return write(filepath.Join(i.Folder, instanceFile), cfg.bytes())
}

// SetMemory gives the instance a limit of memory of its own, in MiB, or for 0 leaves
// its memory as it is. It changes nothing else, and writes only when it has to.
func (i Instance) SetMemory(limit int) error {
	cfg, _, err := i.read()
	if err != nil {
		return err
	}
	if !changeMemory(&cfg, limit) {
		return nil
	}
	return write(filepath.Join(i.Folder, instanceFile), cfg.bytes())
}

// SetUpCopy makes a copy of an instance one of its own: it sets the name that Prism
// shows for it, and turns off Prism's setting to join a server on launch. With that
// on, a game started with no address would join the server that the player set in
// Prism.
func (i Instance) SetUpCopy(name string) error {
	cfg, _, err := i.read()
	if err != nil {
		return err
	}
	cfg.set("name", name)
	cfg.set("JoinServerOnLaunch", "false")
	return write(filepath.Join(i.Folder, instanceFile), cfg.bytes())
}

// read reads the instance's two files, and checks that mcplay knows their formats.
func (i Instance) read() (settings, components, error) {
	path := filepath.Join(i.Folder, instanceFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return settings{}, components{}, unusable(path, err)
	}
	cfg := parseSettings(data)
	if version, _ := cfg.get("ConfigVersion"); version != "1.2" && version != "1.3" {
		return settings{}, components{}, unusable(path, fmt.Errorf("it is in format %q, and mcplay knows only 1.2 and 1.3, so run `mcplay update`", version))
	}
	path = filepath.Join(i.Folder, componentsFile)
	data, err = os.ReadFile(path)
	if err != nil {
		return settings{}, components{}, unusable(path, err)
	}
	parts, err := parseComponents(data)
	if err != nil {
		return settings{}, components{}, unusable(path, err)
	}
	return cfg, parts, nil
}

// Create makes an instance in folder, which Prism shows as name.
func Create(folder, name string, g Game) (Instance, error) {
	if err := os.MkdirAll(filepath.Join(folder, "minecraft"), 0o755); err != nil {
		return Instance{}, fmt.Errorf("Prism Launcher's instance can't be made: %w", err)
	}
	var parts components
	parts.set(g.Minecraft, g.FabricLoader)
	if err := writeComponents(filepath.Join(folder, componentsFile), parts); err != nil {
		return Instance{}, err
	}
	cfg := parseSettings(nil)
	// Each key is added straight after [General], so the last set here comes first.
	setJavaArgs(&cfg, g.JavaArgs)
	if g.Memory > 0 {
		setMemory(&cfg, g.Memory)
	}
	cfg.set("name", name)
	cfg.set("iconKey", "default")
	cfg.set("InstanceType", "OneSix")
	cfg.set("ConfigVersion", "1.3")
	// Prism takes a folder for an instance once it has this file, so it is last.
	if err := write(filepath.Join(folder, instanceFile), cfg.bytes()); err != nil {
		return Instance{}, err
	}
	return Instance{Folder: folder}, nil
}

// javaArgs returns the Java arguments of an instance's own, or "" for none.
func javaArgs(cfg settings) string {
	if override, _ := cfg.get("OverrideJavaArgs"); override != "true" {
		return ""
	}
	args, _ := cfg.get("JvmArgs")
	return args
}

// setJavaArgs gives an instance Java arguments of its own, or for "" none.
func setJavaArgs(cfg *settings, args string) {
	override := "false"
	if args != "" {
		override = "true"
	}
	cfg.set("OverrideJavaArgs", override)
	cfg.set("JvmArgs", args)
}

// memory returns the limit of an instance's own, in MiB, or 0 for none. Prism takes
// the larger of the two amounts, whichever key holds it.
func memory(cfg settings) int {
	if override, _ := cfg.get("OverrideMemory"); override != "true" {
		return 0
	}
	return max(amount(cfg, "MinMemAlloc"), amount(cfg, "MaxMemAlloc"))
}

// amount returns the number that key holds, or 0 when it holds none.
func amount(cfg settings, key string) int {
	value, _ := cfg.get(key)
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return n
}

// setMemory gives an instance a limit of its own, in MiB. It keeps the amount the
// game starts with when that is in force and not above the limit.
func setMemory(cfg *settings, limit int) {
	least := min(leastMemory, limit)
	if own := amount(*cfg, "MinMemAlloc"); memory(*cfg) > 0 && own > 0 && own <= limit {
		least = own
	}
	cfg.set("OverrideMemory", "true")
	cfg.set("MinMemAlloc", strconv.Itoa(least))
	cfg.set("MaxMemAlloc", strconv.Itoa(limit))
}

// changeMemory sets the limit, when there is one and it isn't the instance's
// already, and says whether it did.
func changeMemory(cfg *settings, limit int) bool {
	if limit <= 0 || memory(*cfg) == limit {
		return false
	}
	setMemory(cfg, limit)
	return true
}

func writeComponents(path string, parts components) error {
	data, err := parts.encode()
	if err != nil {
		return unusable(path, err)
	}
	return write(path, data)
}

func write(path string, data []byte) error {
	if err := atomicfile.Write(path, data); err != nil {
		return unusable(path, err)
	}
	return nil
}

func unusable(path string, err error) error {
	return fmt.Errorf("Prism Launcher's file %s can't be used: %w", path, err)
}
