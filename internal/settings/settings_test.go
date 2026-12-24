package settings

import (
	"fmt"
	"strings"
	"testing"
)

type made struct{ name, size string }

var rules = Rules[made]{
	{Key: "name", Needed: true, Read: func(c *made, value string) error { c.name = value; return nil }},
	{Key: "size", Default: "small", Needed: true, Read: func(c *made, value string) error {
		if value != "small" && value != "big" {
			return fmt.Errorf("is %q, which isn't a size", value)
		}
		c.size = value
		return nil
	}},
}

func decode(t *testing.T, data string) Values {
	t.Helper()
	v, err := Decode([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestConfigNeedsWhatHasNoDefault(t *testing.T) {
	if _, err := rules.Config(nil); err == nil || err.Error() != "name isn't set" {
		t.Errorf("got %v", err)
	}
	v, err := rules.Set(nil, "name", "block")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := rules.Config(v); err != nil || got != (made{"block", "small"}) {
		t.Errorf("got %+v, %v", got, err)
	}
}

// What sets nothing is still written as a file that can be read back.
func TestNothingSetEncodesAsAnObject(t *testing.T) {
	data, err := Values(nil).Encode()
	if err != nil || string(data) != "{}\n" {
		t.Fatalf("got %q, %v", data, err)
	}
	if _, err := Decode(data); err != nil {
		t.Error(err)
	}
}

// refused checks a value both when it is being set and when it is in the file
// already.
func refused(t *testing.T, key, value, want string) {
	t.Helper()
	if _, err := rules.Set(nil, key, value); err == nil || err.Error() != want {
		t.Errorf("setting %s %q: got error %v, want %q", key, value, err, want)
	}
	raw, err := Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	v := decode(t, `{"name": "block"}`)
	v[key] = raw
	if _, err := rules.Config(v); err == nil || err.Error() != want {
		t.Errorf("reading %s %q: got error %v, want %q", key, value, err, want)
	}
}

func TestAnEmptyOrPaddedValueIsRefused(t *testing.T) {
	refused(t, "name", "", "name is empty")
	for _, value := range []string{" block", "block ", "blo\nck", "blo\tck", "blo\x1bck"} {
		refused(t, "name", value, fmt.Sprintf("name is %q, which starts or ends with a space, or has a line break or control character", value))
	}
}

func TestABadValueIsRefusedByItsSettingsName(t *testing.T) {
	refused(t, "size", "huge", `size is "huge", which isn't a size`)
}

// The value is left out, since it could be a secret put in the wrong place.
func TestAnUnknownKeyIsRefusedWithoutItsValue(t *testing.T) {
	for key, hint := range map[string]string{"sise": "; did you mean `size`?", "api-key": ""} {
		want := key + " isn't a setting" + hint
		if _, err := rules.Set(nil, key, "s3cret"); err == nil || err.Error() != want {
			t.Errorf("setting %s: got error %v, want %q", key, err, want)
		}
		want = key + " isn't a setting, so take it out of the file by hand" + hint
		v := decode(t, `{"name": "block", "`+key+`": "s3cret"}`)
		if _, err := rules.Config(v); err == nil || err.Error() != want {
			t.Errorf("reading %s: got error %v, want %q", key, err, want)
		}
	}
}

func TestConfigNamesEverythingWrong(t *testing.T) {
	_, err := rules.Config(decode(t, `{"name": ["block"], "size": 5, "sise": "s3cret"}`))
	want := strings.Join([]string{
		`name is ["block"], which isn't text: put it in double quotes`,
		"size is 5, which isn't text: put it in double quotes",
		"sise isn't a setting, so take it out of the file by hand; did you mean `size`?",
	}, "\n")
	if err == nil || err.Error() != want {
		t.Errorf("got:\n%v\nwant:\n%s", err, want)
	}
}

func TestSetLeavesTheOthersAsTheyWere(t *testing.T) {
	const before = `{"name": 5, "note": "A & B", "size": "Bad Size", "unknown": [1]}`
	changed, err := rules.Set(decode(t, before), "name", "block")
	if err != nil {
		t.Fatal(err)
	}
	got, err := changed.Encode()
	want := `{
  "name": "block",
  "note": "A & B",
  "size": "Bad Size",
  "unknown": [
    1
  ]
}
`
	if err != nil || string(got) != want {
		t.Errorf("got %s, %v\nwant %s", got, err, want)
	}
}

func TestShowIsForPeopleToRead(t *testing.T) {
	v := decode(t, `{"text": "Bad Text", "number": 5, "control": "x\ny\tz\u001b[31m", "list": ["MIT",
		"X"]}`)
	for _, tt := range []struct{ key, fallback, want string }{
		{"text", "", "Bad Text"},
		{"number", "", "5"},
		{"control", "", `"x\ny\tz\x1b[31m"`},
		{"list", "", `"[\"MIT\",\n\t\t\"X\"]"`},
		{"unset", "small", "small"},
		{"unset", "", ""},
	} {
		if got := v.Show(tt.key, tt.fallback); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.key, got, tt.want)
		}
	}
}

func TestDecodeRefusesWhatIsNotAnObject(t *testing.T) {
	for _, data := range []string{"null", "[]", `"name"`} {
		if _, err := Decode([]byte(data)); err == nil || err.Error() != "it isn't a JSON object" {
			t.Errorf("%q: got error %v", data, err)
		}
	}
}

// A hand edit can leave something that isn't JSON. The error says where, and
// which setting it is when the mistake is in a setting's value.
func TestDecodeSaysWhereTheFileIsNotJSON(t *testing.T) {
	for _, tt := range []struct{ name, data, want string }{
		{"no quotes", "{\n  \"name\": \"block\",\n  \"size\": big\n}\n", "line 3, at size, isn't JSON: "},
		{"no closing quote", "{\n  \"size\": \"big,\n  \"name\": \"block\"\n}\n", "line 2, at size, isn't JSON: "},
		{"two settings on a line", `{"name": "block", "size": big}`, "line 1, at size, isn't JSON: "},
		{"no comma", "{\n  \"size\": \"big\"\n  \"name\": \"block\"\n}\n", "line 3, isn't JSON: "},
		{"no closing brace", "{\n  \"name\": \"block\"\n", "line 2, at name, isn't JSON: "},
		{"two objects", "{}\n{}\n", "line 2, isn't JSON: "},
		{"empty", "", "line 1, isn't JSON: "},
	} {
		_, err := Decode([]byte(tt.data))
		if err == nil || !strings.HasPrefix(err.Error(), tt.want) {
			t.Errorf("%s: got error %v, want one that starts with %q", tt.name, err, tt.want)
		}
	}
}
