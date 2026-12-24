// Package settings is what the config files of the programs share: how a file is
// read and written, and how its values are shown, changed and checked. Each
// program brings its own list of settings and its own config type. It reads and
// writes no file itself.
package settings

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

// Values is what a config file says for each key, as written, good or bad, since
// a hand edit may leave anything. That way one bad value can be shown and put
// right without losing the others. The nil Values sets nothing.
type Values map[string]json.RawMessage

// Decode reads a config file's contents: a JSON object with a string for each
// setting. It fails only when the contents aren't an object, or aren't JSON at
// all; Rules.Config finds what is wrong inside an object.
func Decode(data []byte) (Values, error) {
	var v Values
	err := json.Unmarshal(data, &v)
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		return nil, fmt.Errorf("%s: %w", mistakeAt(data, syntax.Offset), err)
	}
	if err != nil || v == nil {
		return nil, errors.New("it isn't a JSON object")
	}
	return v, nil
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
	if v == nil {
		v = Values{}
	}
	return Marshal(v)
}

// Marshal writes a value as a config file has it: it is json.MarshalIndent, but
// leaves &, < and > readable.
func Marshal(value any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(value)
	return out.Bytes(), err
}

// Show returns a setting's value for people to read: as it is written, good or
// bad, or fallback when it isn't set. A value with a line break or control
// character is quoted, so that it stays on one line and can't reach the
// terminal.
func (v Values) Show(key, fallback string) string {
	raw, ok := v[key]
	if !ok {
		return fallback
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

// Rule is what one setting may be, in a program whose config is a C.
type Rule[C any] struct {
	Key     string // its name, in the config file and on the command line
	Default string // the value when it isn't set, or "" when there is none
	Needed  bool   // it has to be set, when it has no default

	// Read checks a value and puts it in c. Its error is what is wrong with
	// the value, worded to follow the setting's name. It isn't given a value
	// that is empty, has a space at either end or has a control character.
	Read func(c *C, value string) error
}

// Rules is every setting of a program, in the order to check them.
type Rules[C any] []Rule[C]

// Set returns v with one setting changed, and every other value as it was, good
// or bad. It refuses a setting that doesn't exist, and a bad value.
func (r Rules[C]) Set(v Values, key, value string) (Values, error) {
	i := slices.IndexFunc(r, func(rule Rule[C]) bool { return rule.Key == key })
	if i < 0 {
		return nil, r.unknown(key, "")
	}
	if err := r[i].check(new(C), value); err != nil {
		return nil, err
	}
	raw, err := Marshal(value)
	if err != nil {
		return nil, err
	}
	changed := Values{}
	maps.Copy(changed, v)
	changed[key] = bytes.TrimSpace(raw)
	return changed, nil
}

// Config checks every value, and returns them as a C. Its error has a line for
// each thing that is wrong, naming the setting.
func (r Rules[C]) Config(v Values) (C, error) {
	var c, none C
	var problems []error
	known := map[string]bool{}
	for _, rule := range r {
		known[rule.Key] = true
		raw, ok := v[rule.Key]
		var text string
		switch {
		case !ok && rule.Default != "":
			text = rule.Default
		case !ok:
			if rule.Needed {
				problems = append(problems, fmt.Errorf("%s isn't set", rule.Key))
			}
			continue
		case json.Unmarshal(raw, &text) != nil:
			problems = append(problems, fmt.Errorf("%s is %s, which isn't text: put it in double quotes", rule.Key, raw))
			continue
		}
		if err := rule.check(&c, text); err != nil {
			problems = append(problems, err)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(v)) {
		if !known[key] {
			problems = append(problems, r.unknown(key, ", so take it out of the file by hand"))
		}
	}
	if len(problems) > 0 {
		return none, errors.Join(problems...)
	}
	return c, nil
}

// check reads value into c, and names the setting when the value is bad.
func (r Rule[C]) check(c *C, value string) error {
	var err error
	switch {
	case value == "":
		err = errors.New("is empty")
	case strings.TrimSpace(value) != value || strings.ContainsFunc(value, unicode.IsControl):
		err = fmt.Errorf("is %q, which starts or ends with a space, or has a line break or control character", value)
	default:
		err = r.Read(c, value)
	}
	if err != nil {
		return fmt.Errorf("%s %w", r.Key, err)
	}
	return nil
}

// unknown is the error for a setting that doesn't exist. It leaves the value
// out, which could be a secret put in the wrong place. advice follows the
// statement, and may be "".
func (r Rules[C]) unknown(key, advice string) error {
	var keys []string
	for _, rule := range r {
		keys = append(keys, rule.Key)
	}
	return fmt.Errorf("%s isn't a setting%s%s", key, advice, suggest.Hint(suggest.Near(key, keys)))
}
