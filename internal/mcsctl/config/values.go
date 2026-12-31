package config

import (
	"errors"
	"maps"
	"slices"

	"github.com/andycondon/mc-managed/internal/settings"
)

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

// encode writes one value as the config file has it.
var encode = settings.Marshal

// Show returns the setting's value for people to read: as it is written, good
// or bad, or its default when it isn't set. A value with a line break or
// control character is quoted, so that it stays on one line and can't reach the
// terminal.
func (v Values) Show(s Setting) string {
	return v.byKey.Show(s.Key, s.Default)
}

// Set returns v with one setting changed, and every other value as it was, good
// or bad. It refuses a setting that doesn't exist, and a bad value.
func (v Values) Set(key, value string) (Values, error) {
	byKey, err := rules().Set(v.byKey, key, value)
	return Values{byKey}, err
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

// Config checks every value, and returns them as a Config. Its error has a line
// for each thing that is wrong, naming the setting.
func (v Values) Config() (Config, error) {
	return rules().Config(v.byKey)
}

// rules are the settings as the shared code checks them.
func rules() settings.Rules[Config] {
	var rules settings.Rules[Config]
	for _, s := range Settings() {
		rules = append(rules, settings.Rule[Config]{Key: s.Key, Default: s.Default, Needed: !s.Optional, Read: s.read})
	}
	return rules
}
