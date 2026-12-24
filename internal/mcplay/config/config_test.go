package config

import (
	"reflect"
	"strings"
	"testing"
)

func decode(t *testing.T, data string) Values {
	t.Helper()
	v, err := Decode([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestNothingSetIsNoError(t *testing.T) {
	for name, v := range map[string]Values{"zero": {}, "empty file": decode(t, `{}`)} {
		if got, err := v.Config(); err != nil || got != (Config{}) {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
}

func TestSettingsAreInTheOrderToShow(t *testing.T) {
	var keys []string
	for _, s := range Settings() {
		keys = append(keys, s.Key)
		if got := (Values{}).Show(s); got != "" {
			t.Errorf("%s: shows %q when not set", s.Key, got)
		}
	}
	if got := strings.Join(keys, " "); got != "pack game-address game-memory" {
		t.Errorf("got %q", got)
	}
}

func TestEachSettingTakesAGoodValue(t *testing.T) {
	for _, tt := range []struct {
		key, value string
		want       Config
	}{
		{"pack", "Shaders 1.21 (heavy)", Config{Pack: "Shaders 1.21 (heavy)"}},
		{"game-address", "play.example.com", Config{GameAddress: "play.example.com"}},
		{"game-address", "[2001:db8::7]:25565", Config{GameAddress: "[2001:db8::7]:25565"}},
		{"game-address", "block", Config{GameAddress: "block"}},
		{"game-address", "192.0.2.7:25565", Config{GameAddress: "192.0.2.7:25565"}},
		{"game-address", "play.example.com:1", Config{GameAddress: "play.example.com:1"}},
		{"game-address", "[2001:db8::7]", Config{GameAddress: "[2001:db8::7]"}},
		{"game-address", "[2001:db8::7]:65535", Config{GameAddress: "[2001:db8::7]:65535"}},
		{"game-memory", "6G", Config{GameMemory: 6144}},
		{"game-memory", "6144M", Config{GameMemory: 6144}},
		{"game-memory", "1G", Config{GameMemory: 1024}},
		{"game-memory", "1024M", Config{GameMemory: 1024}},
		{"game-memory", "64G", Config{GameMemory: 65536}},
		{"game-memory", "65536M", Config{GameMemory: 65536}},
	} {
		v, err := Values{}.Set(tt.key, tt.value)
		if err != nil {
			t.Errorf("%s %q: %v", tt.key, tt.value, err)
			continue
		}
		if got, err := v.Config(); err != nil || got != tt.want {
			t.Errorf("%s %q: got %+v, %v, want %+v", tt.key, tt.value, got, err, tt.want)
		}
	}
}

// Each bad value is refused both when it is being set and when it is in the file
// already.
func TestABadValueIsRefusedByItsSettingsName(t *testing.T) {
	for _, tt := range []struct{ key, value, want string }{
		{"pack", "packs/light", "isn't a pack's name"},
		{"game-address", "play example.com", "isn't a server's address"},
		{"game-address", "play.example.com/x", "isn't a server's address"},
		{"game-address", "-play.example.com", "isn't a server's address"},
		{"game-address", ":25565", "isn't a server's address"},
		{"game-address", "play.example.com:", "isn't a server's address"},
		{"game-address", "play.example.com:0", "isn't a server's address"},
		{"game-address", "play.example.com:65536", "isn't a server's address"},
		{"game-address", "2001:db8::7", "isn't a server's address"},
		{"game-address", "[2001:db8::7", "isn't a server's address"},
		{"game-address", "[2001:db8::7]25565", "isn't a server's address"},
		{"game-address", "[2001:db8::7]:", "isn't a server's address"},
		{"game-address", "[192.0.2.7]", "isn't a server's address"},
		{"game-address", "[play.example.com]", "isn't a server's address"},
		{"game-memory", "lots", "isn't an amount of memory"},
		{"game-memory", "6", "isn't an amount of memory"},
		{"game-memory", "6.5G", "isn't an amount of memory"},
		{"game-memory", "-6G", "isn't an amount of memory"},
		{"game-memory", "99999999999999999999G", "isn't an amount of memory"},
		{"game-memory", "0G", "use 1G to 64G"},
		{"game-memory", "1023M", "use 1G to 64G"},
		{"game-memory", "65G", "use 1G to 64G"},
		{"game-memory", "65537M", "use 1G to 64G"},
		{"game-memory", "9223372036854775807G", "use 1G to 64G"},
	} {
		_, setting := Values{}.Set(tt.key, tt.value)
		_, reading := decode(t, `{"`+tt.key+`": "`+tt.value+`"}`).Config()
		for _, err := range []error{setting, reading} {
			if err == nil || !strings.HasPrefix(err.Error(), tt.key+" ") || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("%s %q: got error %v, want one that starts with the setting and has %q", tt.key, tt.value, err, tt.want)
			}
		}
	}
}

func TestFirstPackSetsThePackOnlyWhenNoneIsSet(t *testing.T) {
	for _, tt := range []struct {
		name, data, want string
		first            bool
	}{
		{"nothing set", `{}`, `{"pack": "shaders"}`, true},
		{"other values, good and bad", `{"game-memory": "lots"}`, `{"pack": "shaders", "game-memory": "lots"}`, true},
		{"a pack", `{"pack": "light"}`, `{"pack": "light"}`, false},
		{"a bad pack", `{"pack": "packs/light"}`, `{"pack": "packs/light"}`, false},
	} {
		changed, first, err := decode(t, tt.data).FirstPack("shaders")
		if err != nil || first != tt.first || !reflect.DeepEqual(changed, decode(t, tt.want)) {
			t.Errorf("%s: got %v, %t, %v, want %s, %t", tt.name, changed, first, err, tt.want, tt.first)
		}
	}
}

// A setting of mcsctl's isn't one of mcplay's.
func TestAnUnknownSettingIsRefused(t *testing.T) {
	if _, err := (Values{}).Set("ssh-name", "block"); err == nil || err.Error() != "ssh-name isn't a setting" {
		t.Errorf("setting: got %v", err)
	}
	want := "ssh-name isn't a setting, so take it out of the file by hand"
	if _, err := decode(t, `{"ssh-name": "block"}`).Config(); err == nil || err.Error() != want {
		t.Errorf("reading: got %v", err)
	}
}
