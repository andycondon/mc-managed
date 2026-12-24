package infra

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
)

// Release returns the release that the game's compose file pins, as last committed
// in the clone. It is an error when Pin couldn't change one of its pins, or the
// server's description.
func (r Repo) Release(ctx context.Context) (release.Release, error) {
	compose, err := r.committed(ctx)
	if err != nil {
		return release.Release{}, err
	}
	is, err := pinned(compose)
	if err != nil {
		return release.Release{}, err
	}
	// No release has this Fabric version, so this tries to change the description.
	if _, err := describe(compose, pack.VersionsLine("0", nil)); err != nil {
		return release.Release{}, err
	}
	return is, nil
}

// ProtectAsk returns what a hold for that release asks of the protect job.
// acceptCutStop lets it go ahead though the game's stop is cut short.
func ProtectAsk(next release.Release, acceptCutStop bool) map[string]string {
	ask := map[string]string{
		"MCS_NEXT_RELEASE":      next.ID,
		nextVersion:             next.Minecraft.Name,
		"MCS_NEXT_DATA_VERSION": strconv.Itoa(next.Minecraft.DataVersion),
		acceptCut:               "", // an earlier attempt may have set it
	}
	if acceptCutStop {
		ask[acceptCut] = "true"
	}
	return ask
}

// The settings by which a hold tells the protect job which Minecraft the release is
// of, and that its stop may be cut short.
const (
	nextVersion = "MCS_NEXT_VERSION"
	acceptCut   = "MCS_ACCEPT_CUT_STOP"
)

// Pin returns what puts the pins of a release in the game's compose file, and its
// versions on the second line of the server's description. Every other byte of it
// stays as it is.
func Pin(to release.Release) func(compose []byte) ([]byte, error) {
	var mods, versions []string
	for _, mod := range to.Mods {
		mods = append(mods, mod.Project+":"+mod.Version)
		versions = append(versions, mod.Version)
	}
	pins := []struct{ setting, value string }{
		{"", to.Image.String()},
		{"MCS_RELEASE", to.ID},
		{"VERSION", to.Minecraft.Name},
		{"MCS_DATA_VERSION", strconv.Itoa(to.Minecraft.DataVersion)},
		{"FABRIC_LOADER_VERSION", to.FabricLoader},
		{"FABRIC_LAUNCHER_VERSION", to.FabricLauncher},
		{"MODRINTH_PROJECTS", strings.Join(mods, ",")},
	}
	return func(compose []byte) ([]byte, error) {
		for _, pin := range pins {
			// Each put moves what follows it, so each value is looked up afresh.
			value, err := pinAt(compose, pin.setting)
			if err != nil {
				return nil, err
			}
			// A version such as 26.10 is a number unless it is in quotes, and loses its zero.
			if value.Tag == "!!str" && value.Value == pin.value {
				continue
			}
			if compose, err = put(compose, value, `"`+pin.value+`"`); err != nil {
				return nil, err
			}
		}
		return describe(compose, pack.VersionsLine(to.FabricLoader, versions))
	}
}

// description is the setting that holds the server's description.
const description = "MOTD"

// describe returns the compose file with versions as the second and last line of the
// server's description. The first line stays as the owner wrote it. A file without
// a description gets one, beside the game's Fabric pins. It is an error when the
// description can't be changed without harm.
func describe(compose []byte, versions string) ([]byte, error) {
	environment, err := find(compose, "services", game, "environment")
	if err != nil {
		return nil, err
	}
	section, key, value := entry(environment, description)
	// A setting that uses its anchor would change with it.
	if value != nil && value.Anchor != "" {
		return nil, cantChange(value.Line)
	}
	var first string
	if value != nil && value.Tag != "!!null" {
		// The game's image makes a line break of a backslash and an n too.
		first, _, _ = strings.Cut(value.Value, `\n`)
		if end := strings.IndexAny(first, "\r\n"); end >= 0 {
			first = first[:end]
		}
		// Compose refuses a file with a ${ that nothing closes.
		if endsInExpression(first) {
			return nil, cantChange(value.Line)
		}
	}
	want := first + "\n" + versions
	if value != nil && value.Tag == "!!str" && value.Value == want {
		return compose, nil
	}
	// Go's escapes in a quoted string are all YAML's too.
	text := strconv.Quote(want)
	var after []byte
	if value == nil {
		const beside = "FABRIC_LOADER_VERSION"
		if _, err := pinAt(compose, beside); err != nil {
			return nil, err
		}
		section, key, value = entry(environment, beside)
		after = added(compose, section, key, value, description+": "+text)
	} else {
		after = replaced(compose, section, key, value, text)
	}
	if after != nil {
		if environment, err = find(after, "services", game, "environment"); err == nil {
			if now := lookUp(environment, description); now != nil && now.Tag == "!!str" && now.Value == want {
				return after, nil
			}
		}
	}
	return nil, cantChange(value.Line)
}

// endsInExpression says whether text ends inside a ${...} that Compose would fill
// in. To Compose, $$ is a plain $.
func endsInExpression(text string) bool {
	open := 0
	for i := 0; i < len(text); i++ {
		switch {
		case strings.HasPrefix(text[i:], "$$"):
			i++
		case strings.HasPrefix(text[i:], "${"):
			open++
			i++
		case text[i] == '}' && open > 0:
			open--
		}
	}
	return open > 0
}

// added returns the compose file with the line "key: value" added to section: in
// its braces, or on a line of its own after that of its setting key, whose value is
// on one line.
func added(compose []byte, section, key, value *yaml.Node, line string) []byte {
	file := string(compose)
	if section.Style&yaml.FlowStyle != 0 {
		from := offset(file, section)
		brace := strings.IndexByte(file[from:], '{')
		if brace < 0 {
			return nil
		}
		at := from + brace + 1
		line += ","
		if !strings.HasPrefix(file[at:], "\n") && !strings.HasPrefix(file[at:], "\r") {
			line += " "
		}
		return []byte(file[:at] + line + file[at:])
	}
	lines := strings.SplitAfter(file, "\n")
	end := "\n"
	if strings.Contains(file, "\r\n") {
		end = "\r\n"
	}
	if !strings.HasSuffix(lines[value.Line-1], "\n") {
		lines[value.Line-1] += end
	}
	lines = slices.Insert(lines, value.Line, strings.Repeat(" ", key.Column-1)+line+end)
	return []byte(strings.Join(lines, ""))
}

// replaced returns the compose file with text in the place of value, however many
// lines it is written on, or nil when it can't be told where it is. Unlike put, it
// doesn't need the value written as it reads.
func replaced(compose []byte, section, key, value *yaml.Node, text string) []byte {
	if value.Kind != yaml.ScalarNode {
		return nil
	}
	file := string(compose)
	const written = yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle | yaml.LiteralStyle | yaml.FoldedStyle
	if value.Value == "" && value.Style&written == 0 { // nothing after the colon
		from := offset(file, key)
		colon := strings.IndexByte(file[from:], ':')
		if colon < 0 {
			return nil
		}
		at := from + colon + 1
		return []byte(file[:at] + " " + text + file[at:])
	}
	at := offset(file, value)
	for at < len(file) && file[at] == '!' { // its tag stays
		space := strings.IndexAny(file[at:], " \t\r\n")
		if space < 0 {
			return nil
		}
		at = len(file) - len(strings.TrimLeft(file[at+space:], " \t\r\n"))
	}
	if at >= len(file) {
		return nil
	}
	var end int
	switch file[at] {
	case '"', '\'':
		end = quotedEnd(file, at)
	case '|', '>':
		var comment string
		end, comment = blockEnd(file, at, key.Column-1)
		text += comment
	default:
		end = plainEnd(file, at, value.Value, section.Style&yaml.FlowStyle != 0)
	}
	if end < 0 {
		return nil
	}
	return []byte(file[:at] + text + file[end:])
}

// offset returns the byte at which node starts in the file.
func offset(file string, node *yaml.Node) int {
	lines := strings.SplitAfter(file, "\n")
	line := []rune(lines[node.Line-1]) // yaml counts columns in characters, not bytes
	return len(strings.Join(lines[:node.Line-1], "")) + len(string(line[:node.Column-1]))
}

// quotedEnd returns the byte after the quoted value that starts at at, or -1.
func quotedEnd(file string, at int) int {
	quote := file[at]
	for i := at + 1; i < len(file); i++ {
		switch {
		case quote == '"' && file[i] == '\\':
			i++
		case file[i] != quote:
		case quote == '\'' && i+1 < len(file) && file[i+1] == quote:
			i++
		default:
			return i + 1
		}
	}
	return -1
}

// blockEnd returns the byte after the last line with text of the block (| or >)
// that starts at at, under a key indented by parent, and the comment on its first
// line, with the space before it.
func blockEnd(file string, at, parent int) (end int, comment string) {
	header, body, _ := strings.Cut(file[at:], "\n")
	indicators := len(header) - len(strings.TrimLeft(header, "|>+-0123456789"))
	comment = strings.TrimRight(header[indicators:], " \t\r")
	end = at + len(strings.TrimRight(header, "\r"))
	indent := 0 // that of the first line with text, unless the header gives it
	if i := strings.IndexAny(header[:indicators], "123456789"); i >= 0 {
		indent = parent + int(header[i]-'0')
	}
	next := at + len(header) + 1
	for line := range strings.Lines(body) {
		text := strings.TrimRight(line, "\r\n")
		if strings.Trim(text, " \t") != "" {
			spaces := len(text) - len(strings.TrimLeft(text, " "))
			if indent == 0 {
				indent = spaces
			}
			if spaces <= parent || spaces < indent {
				break
			}
			end = next + len(text)
		}
		next += len(line)
	}
	return end, comment
}

// plainEnd returns the byte after the plain value that starts at at and reads as
// value, or -1. Its lines are joined as YAML joins them.
func plainEnd(file string, at int, value string, inBraces bool) int {
	got, empty, next := "", 0, at
	for line := range strings.Lines(file[at:]) {
		text := strings.TrimRight(line, "\r\n")
		part := strings.TrimLeft(text, " \t")
		start := next + len(text) - len(part)
		next += len(line)
		if part == "" {
			empty++
			continue
		}
		for _, comment := range []string{" #", "\t#"} {
			part, _, _ = strings.Cut(part, comment)
		}
		if i := strings.IndexAny(part, ",[]{}"); inBraces && i >= 0 {
			part = part[:i]
		}
		part = strings.TrimRight(part, " \t")
		switch {
		case got == "":
		case empty == 0:
			got += " "
		default:
			got += strings.Repeat("\n", empty)
		}
		got, empty = got+part, 0
		if got == value {
			return start + len(part)
		}
		if !strings.HasPrefix(value, got) {
			break
		}
	}
	return -1
}

// modShape is a mod in MODRINTH_PROJECTS: its project, and its version once it is
// pinned. itzg takes other forms too, which name no one version.
var modShape = regexp.MustCompile(`^([A-Za-z0-9._-]+)(?::([A-Za-z0-9._+-]+))?$`)

// pinned reads the release that the compose file pins. A pin that is "" isn't made
// yet, as before the first release.
func pinned(compose []byte) (release.Release, error) {
	var problem error
	read := func(setting string) string {
		value, err := pinAt(compose, setting)
		if err == nil {
			_, err = put(compose, value, "") // whether Pin could change it
		}
		if err != nil {
			problem = errors.Join(problem, err)
			return ""
		}
		return value.Value
	}
	var is release.Release
	is.Image.Tag, is.Image.Digest, _ = strings.Cut(read(""), "@")
	is.ID, is.Minecraft.Name = read("MCS_RELEASE"), read("VERSION")
	data := read("MCS_DATA_VERSION")
	is.FabricLoader, is.FabricLauncher = read("FABRIC_LOADER_VERSION"), read("FABRIC_LAUNCHER_VERSION")
	mods := read("MODRINTH_PROJECTS")
	if problem != nil {
		return release.Release{}, problem
	}

	var err error
	if is.Minecraft.DataVersion, err = strconv.Atoi(cmp.Or(data, "0")); err != nil {
		return release.Release{}, fmt.Errorf("MCS_DATA_VERSION in the game's compose file in the infra repo is %q, which isn't a number", data)
	}
	isSet := func(setting, want string) bool {
		value, err := pinAt(compose, setting)
		return err == nil && value.Value == want
	}
	// Otherwise what runs isn't what is pinned.
	if !isSet("TYPE", "FABRIC") || !isSet("MODRINTH_DOWNLOAD_DEPENDENCIES", "none") {
		return release.Release{}, errors.New("the game's compose file in the infra repo has to set TYPE to FABRIC, and MODRINTH_DOWNLOAD_DEPENDENCIES to none")
	}
	for mod := range strings.SplitSeq(mods, ",") {
		mod = strings.TrimSpace(mod)
		if mod == "" {
			continue
		}
		parts := modShape.FindStringSubmatch(mod)
		if parts == nil {
			return release.Release{}, fmt.Errorf("MODRINTH_PROJECTS in the game's compose file in the infra repo has %q: write each mod as project:version, or as project alone to have it pinned, with commas between", mod)
		}
		is.Mods = append(is.Mods, release.ModPin{Project: parts[1], Version: parts[2]})
	}
	return is, nil
}

// pinAt returns the value of one of the game's settings, or of its image when
// setting is "". A setting may be in the game's own environment section, or in one
// that it merges in with <<, as those it shares with the jobs are.
func pinAt(compose []byte, setting string) (*yaml.Node, error) {
	if setting == "" {
		image, err := find(compose, "services", game, "image")
		if err == nil && image == nil {
			err = errors.New("the game's compose file in the infra repo has no image for the game")
		}
		return image, err
	}
	environment, err := find(compose, "services", game, "environment")
	if err != nil {
		return nil, err
	}
	value := lookUp(environment, setting)
	if value == nil || value.Tag == "!!null" {
		return nil, fmt.Errorf("the game's compose file in the infra repo doesn't set %s for the game: write it as `%s: \"\"`, and `mcsctl release` fills it in", setting, setting)
	}
	return value, nil
}

// lookUp returns the value of key in a list of keys and values, or in one that it
// merges in, or nil.
func lookUp(in *yaml.Node, key string) *yaml.Node {
	_, _, value := entry(in, key)
	return value
}

// entry is lookUp, and also returns the list that has the key, and the key in it.
func entry(in *yaml.Node, name string) (section, key, value *yaml.Node) {
	if in == nil {
		return nil, nil, nil
	}
	switch in.Kind {
	case yaml.AliasNode:
		return entry(in.Alias, name)
	case yaml.SequenceNode: // <<: [*a, *b], where the first that has it counts
		for _, one := range in.Content {
			if section, key, value = entry(one, name); value != nil {
				return section, key, value
			}
		}
	case yaml.MappingNode:
		var merged *yaml.Node
		for i := 0; i < len(in.Content); i += 2 {
			switch in.Content[i].Value {
			case name:
				return in, in.Content[i], in.Content[i+1]
			case "<<":
				merged = in.Content[i+1]
			}
		}
		return entry(merged, name)
	}
	return nil, nil, nil
}
