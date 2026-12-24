// Package pack holds what a pack plays with: a set of mods, shaders and resource
// packs for each Minecraft version, and which set a launch uses.
package pack

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/andycondon/mc-managed/internal/versioned"
)

// SetFormat is the format of a set's file.
const SetFormat = 1

// Kind is what sort of thing an item of a set is.
type Kind string

// The kinds of item.
const (
	Mod          Kind = "mod"
	Shader       Kind = "shader"
	ResourcePack Kind = "resource-pack"
)

// ServerVersion is the Version of an item that takes the server's version.
const ServerVersion = "server"

// Set is what a pack plays with on one Minecraft version.
type Set struct {
	Minecraft     string        `json:"minecraft"`
	PickedAgainst PickedAgainst `json:"pickedAgainst"`
	JavaArgs      []string      `json:"javaArgs"`
	Items         []Item        `json:"items"`
	LeftOut       []LeftOut     `json:"leftOut"`
	// StartingSettings are for a game that is being made. From then on they are
	// the player's.
	StartingSettings []Setting `json:"startingSettings"`
}

// Setting is a settings file that a new game starts with.
type Setting struct {
	Path string `json:"path"` // in the game's config folder, with / between its parts
	Text string `json:"text"`
}

// PickedAgainst is what the set's versions were picked to work with.
type PickedAgainst struct {
	FabricLoader string            `json:"fabricLoader"`
	Mods         map[string]string `json:"mods"` // the version of each shared mod by its project
}

// Item is one mod, shader or resource pack at one version.
type Item struct {
	Kind     Kind   `json:"kind"`
	Project  string `json:"project"` // what Modrinth calls it in its address, or its ID there
	Version  string `json:"version"` // the version's ID on Modrinth, or ServerVersion
	SHA512   string `json:"sha512"`
	FileName string `json:"fileName"`
}

// Shared reports whether the item takes the server's version.
func (i Item) Shared() bool {
	return i.Version == ServerVersion
}

// LeftOut is something the pack would have, but this set doesn't.
type LeftOut struct {
	Project string `json:"project"`
	Why     string `json:"why"`
}

var (
	projectShape = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	versionShape = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)
	sha512Shape  = regexp.MustCompile(`^[0-9a-f]{128}$`)
)

// ownMacArgs are the parts of a Java argument that say how much memory the game
// has, or which Java runs it.
var ownMacArgs = []string{"-Xmx", "-Xms", "-XX:MaxHeapSize", "-XX:InitialHeapSize", "-XX:PermSize=", "-version:"}

// unknownError is a mistake that may only be something a newer program knows. It
// reads as the mistake it wraps.
type unknownError struct{ error }

func (e unknownError) Unwrap() error { return e.error }

// MayNeedNewer reports whether err, from ReadSet or DecodeSet, is about
// something that a newer program may know: a newer format, a key that a set's
// file doesn't have, or a kind of item that isn't one of the three.
func MayNeedNewer(err error) bool {
	var newer *versioned.NewerError
	var unknown unknownError
	return errors.As(err, &newer) || errors.As(err, &unknown)
}

// ReadSet reads a set's file that can be called anything, such as one that was
// sent. Its error has a line for each mistake in the set.
func ReadSet(data []byte) (Set, error) {
	set, problems, err := checkSet(data)
	if err != nil {
		return Set{}, err
	}
	if len(problems) > 0 {
		return Set{}, errors.Join(problems...)
	}
	return set, nil
}

// DecodeSet is ReadSet for a set's file that is named for a Minecraft version,
// minecraft, which the set has to be for.
func DecodeSet(data []byte, minecraft string) (Set, error) {
	set, others, err := checkSet(data)
	if err != nil {
		return Set{}, err
	}
	var problems []error
	if set.Minecraft != minecraft {
		problems = append(problems, fmt.Errorf("it is for Minecraft %q, and its file is named for %s", set.Minecraft, minecraft))
	}
	if problems = append(problems, others...); len(problems) > 0 {
		return Set{}, errors.Join(problems...)
	}
	return set, nil
}

// checkSet reads a set's file, and returns each mistake in the set. Its error is
// for a file that can't be read as a set at all.
func checkSet(data []byte) (Set, []error, error) {
	var raw json.RawMessage
	if err := versioned.Decode(data, SetFormat, &raw); err != nil {
		return Set{}, nil, err
	}
	var set Set
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&set); err != nil {
		// A file that can be read once unknown keys are allowed has one.
		if json.Unmarshal(raw, &Set{}) == nil {
			err = unknownError{err}
		}
		return Set{}, nil, err
	}

	var problems []error
	if !minecraftVersion(set.Minecraft) {
		problems = append(problems, errors.New("it doesn't say which Minecraft version it is for, such as 1.21.11"))
	}
	if !versionShape.MatchString(set.PickedAgainst.FabricLoader) {
		problems = append(problems, errors.New("it doesn't say which Fabric loader it was picked against"))
	}
	for _, arg := range set.JavaArgs {
		if strings.TrimSpace(arg) == "" {
			problems = append(problems, errors.New("it has an empty Java argument"))
		}
		if slices.ContainsFunc(ownMacArgs, func(part string) bool { return strings.Contains(arg, part) }) {
			problems = append(problems, fmt.Errorf("it has the Java argument %q, which a set can't have: the game's memory and its Java are each Mac's own", arg))
		}
	}
	projects := map[string]bool{}
	fileNames := map[Kind]map[string]bool{}
	for n, item := range set.Items {
		if !projectShape.MatchString(item.Project) {
			problems = append(problems, fmt.Errorf("item %d has the project %q, which isn't a name or an ID on Modrinth", n+1, item.Project))
			continue
		}
		if item.Kind != Mod && item.Kind != Shader && item.Kind != ResourcePack {
			problems = append(problems, unknownError{fmt.Errorf("%s has the kind %q: use mod, shader or resource-pack", item.Project, item.Kind)})
		}
		if projects[item.Project] {
			problems = append(problems, fmt.Errorf("%s is in the set twice", item.Project))
		}
		projects[item.Project] = true
		if item.Shared() {
			if item.Kind != Mod || item.SHA512 != "" || item.FileName != "" {
				problems = append(problems, fmt.Errorf("%s takes the server's version, so it has to be a mod, and has no sha512 or fileName of its own", item.Project))
			}
			if !versionShape.MatchString(set.PickedAgainst.Mods[item.Project]) {
				problems = append(problems, fmt.Errorf("%s takes the server's version, and pickedAgainst doesn't say which that was", item.Project))
			}
			continue
		}
		if !versionShape.MatchString(item.Version) {
			problems = append(problems, fmt.Errorf("%s has the version %q, which isn't a version's ID on Modrinth", item.Project, item.Version))
		}
		if !sha512Shape.MatchString(item.SHA512) {
			problems = append(problems, fmt.Errorf("%s needs a sha512 of 128 digits and small letters a to f", item.Project))
		}
		if !plainFileName(item.FileName) {
			problems = append(problems, fmt.Errorf("%s has the fileName %q, which isn't a plain file name", item.Project, item.FileName))
			continue
		}
		// A Mac's disk ignores case.
		name := strings.ToLower(item.FileName)
		if fileNames[item.Kind][name] {
			problems = append(problems, fmt.Errorf("%s has the same fileName as another %s", item.Project, item.Kind))
		}
		if fileNames[item.Kind] == nil {
			fileNames[item.Kind] = map[string]bool{}
		}
		fileNames[item.Kind][name] = true
	}
	for _, out := range set.LeftOut {
		if strings.TrimSpace(out.Project) == "" || strings.TrimSpace(out.Why) == "" {
			problems = append(problems, errors.New("what is left out needs both a project and a why"))
		}
	}
	paths := map[string]bool{}
	for n, setting := range set.StartingSettings {
		if !plainPath(setting.Path) {
			problems = append(problems, fmt.Errorf("starting setting %d has the path %q, which isn't a plain path inside the game's config folder", n+1, setting.Path))
			continue
		}
		// A Mac's disk ignores case.
		lower := strings.ToLower(setting.Path)
		if paths[lower] {
			problems = append(problems, fmt.Errorf("%s is in the starting settings twice", setting.Path))
		}
		paths[lower] = true
		if strings.TrimSpace(setting.Text) == "" {
			problems = append(problems, fmt.Errorf("the starting setting %s has no text", setting.Path))
		}
	}
	return set, problems, nil
}

// minecraftVersion reports whether a set can be for the Minecraft version v. It
// becomes a file's name, so it can't be a path or a hidden file.
func minecraftVersion(v string) bool {
	return versionShape.MatchString(v) && !strings.HasPrefix(v, ".")
}

// plainPath reports whether path leads from a folder to a file inside it, by
// plain file names with / between them.
func plainPath(path string) bool {
	for part := range strings.SplitSeq(path, "/") {
		if !plainFileName(part) {
			return false
		}
	}
	return true
}

// plainFileName reports whether name is a file in the folder it is put in, and
// one that shows there.
func plainFileName(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, `/\`) &&
		!strings.ContainsFunc(name, unicode.IsControl)
}
