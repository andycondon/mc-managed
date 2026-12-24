package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/andycondon/mc-managed/internal/suggest"
)

// Values is what the config file says, good or bad, so that one bad value can
// be shown and put right without losing the others. The zero Values sets
// nothing.
type Values struct {
	byKey map[string]json.RawMessage // as written, since a hand edit may leave anything
}

// Decode reads the config file's contents: a JSON object with a string for each
// setting. It fails only when the contents aren't an object, or aren't JSON at
// all; Config finds what is wrong inside an object.
func Decode(data []byte) (Values, error) {
	var byKey map[string]json.RawMessage
	err := json.Unmarshal(data, &byKey)
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		return Values{}, fmt.Errorf("%s: %w", mistakeAt(data, syntax.Offset), err)
	}
	if err != nil || byKey == nil {
		return Values{}, errors.New("it isn't a JSON object")
	}
	return Values{byKey}, nil
}

// keyShape is a key in the config file, up to its value.
var keyShape = regexp.MustCompile(`"([a-z-]+)"\s*:`)

// mistakeAt says which line of the config file has a mistake, and which setting
// that line gives when the mistake is in its value. read is how many bytes were
// read when the mistake was found. The value is left out, since it could be a
// secret put in the wrong place.
func mistakeAt(data []byte, read int64) string {
	before := data[:max(read-1, 0)]
	line := before[bytes.LastIndexByte(before, '\n')+1:]
	where := fmt.Sprintf("line %d", bytes.Count(before, []byte("\n"))+1)
	if keys := keyShape.FindAllSubmatch(line, -1); len(keys) > 0 {
		where += fmt.Sprintf(", at %s", keys[len(keys)-1][1])
	}
	return where + ", isn't JSON"
}

// Encode returns the config file's contents.
func (v Values) Encode() ([]byte, error) {
	return encode(v.byKey)
}

// encode is json.MarshalIndent, but leaves &, < and > readable.
func encode(value any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(value)
	return out.Bytes(), err
}

// Show returns the setting's value for people to read: as it is written, good
// or bad, or its default when it isn't set. A value with a line break or
// control character is quoted, so that it stays on one line and can't reach the
// terminal.
func (v Values) Show(s Setting) string {
	raw, ok := v.byKey[s.Key]
	if !ok {
		return s.Default
	}
	var text string
	if json.Unmarshal(raw, &text) != nil {
		text = string(raw)
	}
	if strings.ContainsFunc(text, unicode.IsControl) {
		return strconv.Quote(text)
	}
	return text
}

// Set returns v with one setting changed, and every other value as it was, good
// or bad. It refuses a setting that doesn't exist, and a bad value.
func (v Values) Set(key, value string) (Values, error) {
	i := slices.IndexFunc(Settings(), func(s Setting) bool { return s.Key == key })
	if i < 0 {
		return Values{}, unknown(key, "")
	}
	if err := Settings()[i].check(new(Config), value); err != nil {
		return Values{}, err
	}
	raw, err := encode(value)
	if err != nil {
		return Values{}, err
	}
	changed := Values{map[string]json.RawMessage{}}
	maps.Copy(changed.byKey, v.byKey)
	changed.byKey[key] = bytes.TrimSpace(raw)
	return changed, nil
}

// Fill returns v with each given value whose setting isn't set yet, and the keys
// it left alone because they are set, even to a bad value. Its error has a line
// for each bad value given, whether or not the setting is set already.
func (v Values) Fill(given map[string]string) (filled Values, kept []string, err error) {
	filled = v
	var bad []error
	for _, key := range slices.Sorted(maps.Keys(given)) {
		changed, err := filled.Set(key, given[key])
		_, set := v.byKey[key]
		switch {
		case err != nil:
			bad = append(bad, err)
		case set:
			kept = append(kept, key)
		default:
			filled = changed
		}
	}
	if len(bad) > 0 {
		return Values{}, nil, errors.Join(bad...)
	}
	return filled, kept, nil
}

// PlayOnly reports whether the values set the Mac up only to play, whatever else
// is wrong with them. Anything but a good true is the owner's Mac.
func (v Values) PlayOnly() bool {
	var text string
	return json.Unmarshal(v.byKey[PlayOnlyKey], &text) == nil && text == "true"
}

// Config checks every value, and returns them as a Config. Its error has a line
// for each thing that is wrong, naming the setting. Which settings have to be
// set depends on PlayOnly.
func (v Values) Config() (Config, error) {
	var c Config
	var problems []error
	known := map[string]bool{}
	playOnly := v.PlayOnly()
	for _, s := range Settings() {
		known[s.Key] = true
		raw, ok := v.byKey[s.Key]
		var text string
		switch {
		case !ok && s.Default != "":
			text = s.Default
		case !ok:
			needed := !s.Optional
			if playOnly {
				needed = s.ToPlay
			}
			if needed {
				problems = append(problems, fmt.Errorf("%s isn't set", s.Key))
			}
			continue
		case json.Unmarshal(raw, &text) != nil:
			problems = append(problems, fmt.Errorf("%s is %s, which isn't text: put it in double quotes", s.Key, raw))
			continue
		}
		if err := s.check(&c, text); err != nil {
			problems = append(problems, err)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(v.byKey)) {
		if !known[key] {
			problems = append(problems, unknown(key, ", so take it out of the file by hand"))
		}
	}
	if len(problems) > 0 {
		return Config{}, errors.Join(problems...)
	}
	return c, nil
}

// unknown is the error for a setting that doesn't exist. It leaves the value
// out, which could be a secret put in the wrong place. advice follows the
// statement, and may be "".
func unknown(key, advice string) error {
	var keys []string
	for _, s := range Settings() {
		keys = append(keys, s.Key)
	}
	return fmt.Errorf("%s isn't a setting%s%s", key, advice, suggest.Hint(suggest.Near(key, keys)))
}
