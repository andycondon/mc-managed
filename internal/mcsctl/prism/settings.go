package prism

import (
	"slices"
	"strings"
	"unicode"
)

// general is the section of Prism's INI files that holds what mcsctl reads and sets.
const general = "[General]"

// settings is one of Prism's INI files, which Qt's QSettings writes. It keeps every
// line, so that setting one key leaves the rest as they are.
type settings struct{ lines []string }

func parseSettings(data []byte) settings {
	return settings{lines: strings.Split(string(data), "\n")}
}

// find returns the line that holds key, or -1. A key counts before the first section
// and in the section [General].
func (s settings) find(key string) int {
	inGeneral := true
	for i, line := range s.lines {
		if section := strings.TrimSpace(line); strings.HasPrefix(section, "[") && strings.HasSuffix(section, "]") {
			inGeneral = section == general
			continue
		}
		if k, _, found := strings.Cut(line, "="); inGeneral && found && k == key {
			return i
		}
	}
	return -1
}

func (s settings) get(key string) (string, bool) {
	i := s.find(key)
	if i < 0 {
		return "", false
	}
	_, value, _ := strings.Cut(s.lines[i], "=")
	return unquoted(value), true
}

func (s *settings) set(key, value string) {
	line := key + "=" + quoted(value)
	if i := s.find(key); i >= 0 {
		s.lines[i] = line
		return
	}
	i := slices.IndexFunc(s.lines, func(l string) bool { return strings.TrimSpace(l) == general })
	if i < 0 {
		s.lines = slices.Insert(s.lines, 0, general)
		i = 0
	}
	s.lines = slices.Insert(s.lines, i+1, line)
}

func (s settings) bytes() []byte { return []byte(strings.Join(s.lines, "\n")) }

// quoted writes a value as a line of an INI file holds it. Without quotes, Qt cuts a
// value at a ; and reads one with a , as a list.
func quoted(value string) string {
	plain := !strings.HasPrefix(value, " ") && !strings.HasSuffix(value, " ") &&
		strings.IndexFunc(value, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" _+:.-/", r)
		}) < 0
	if plain {
		return value
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(value) + `"`
}

// unquoted reads the value that a line of an INI file holds.
func unquoted(raw string) string {
	var value strings.Builder
	escaped := false
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case escaped:
			switch r {
			case 'n':
				r = '\n'
			case 't':
				r = '\t'
			case 'r':
				r = '\r'
			}
			value.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r != '"':
			value.WriteRune(r)
		}
	}
	return value.String()
}

// JavaArgs writes Java arguments as one value that Prism splits into them again.
func JavaArgs(args []string) string {
	written := make([]string, len(args))
	for i, arg := range args {
		if strings.ContainsFunc(arg, func(r rune) bool { return unicode.IsSpace(r) || r == '\'' || r == '"' }) {
			arg = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(arg) + `"`
		}
		written[i] = arg
	}
	return strings.Join(written, " ")
}
