package config

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const storeID = "4f1c0a9be2d37586b0c1d2e3f4a5968778695a4b3c2d1e0ffedcba9876543210"

// good is a config file with every setting that has to be set, and no other.
const good = `{
  "allowed-licences": "MIT, LGPL-3.0-only",
  "api-port": "8080",
  "compose-file": "hosts/block/minecraft/compose.yaml",
  "exchange-folder": "/srv/minecraft/exchange",
  "infra-clone": "/home/sam/infra",
  "offsite-store": "sftp:sam@away:/backups",
  "offsite-store-id": "` + storeID + `",
  "ssh-name": "block",
  "stack": "minecraft"
}
`

func decode(t *testing.T, data string) Values {
	t.Helper()
	v, err := Decode([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestConfigReadsEverySettingAndFillsInTheDefaults(t *testing.T) {
	got, err := decode(t, good).Config()
	want := Config{
		SSHName:         "block",
		DisplayName:     "the server",
		Stack:           "minecraft",
		ExchangeFolder:  "/srv/minecraft/exchange",
		APIPort:         "8080",
		InfraClone:      "/home/sam/infra",
		ComposeFile:     "hosts/block/minecraft/compose.yaml",
		AllowedLicences: []string{"MIT", "LGPL-3.0-only"},
		OffsiteStore:    "sftp:sam@away:/backups",
		OffsiteStoreID:  storeID,
		CopyInterval:    24 * time.Hour,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v, %v\nwant %+v", got, err, want)
	}
}

func TestConfigReadsTheSettingsOfLaunch(t *testing.T) {
	v, _, err := decode(t, good).Fill(map[string]string{"pack": "light", "game-address": "play.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := v.Config()
	if err != nil || got.Pack != "light" || got.GameAddress != "play.example.com" {
		t.Errorf("got pack %q and game address %q, %v", got.Pack, got.GameAddress, err)
	}
}

// player is a config file with what a Mac set up only to play has to have, and
// no other.
const player = `{
  "game-address": "play.example.com",
  "pack": "light",
  "play-only": "true"
}
`

func TestConfigOfAMacThatOnlyPlaysNeedsOnlyWhatLaunchNeeds(t *testing.T) {
	got, err := decode(t, player).Config()
	want := Config{
		DisplayName:  "the server",
		CopyInterval: 24 * time.Hour,
		Pack:         "light",
		GameAddress:  "play.example.com",
		PlayOnly:     true,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v, %v\nwant %+v", got, err, want)
	}
}

func TestConfigNamesWhatIsMissingForTheKindOfMac(t *testing.T) {
	const owners = "ssh-name isn't set\nstack isn't set\nexchange-folder isn't set\napi-port isn't set\n"
	const rest = "allowed-licences isn't set\noffsite-store isn't set\noffsite-store-id isn't set"
	const unset = owners + "infra-clone isn't set\ncompose-file isn't set\n" + rest
	for data, want := range map[string]string{
		`{"play-only": "true"}`:  "pack isn't set\ngame-address isn't set",
		`{"play-only": "false"}`: unset,
		`{}`:                     unset,
	} {
		if _, err := decode(t, data).Config(); err == nil || err.Error() != want {
			t.Errorf("%s: got:\n%v\nwant:\n%s", data, err, want)
		}
	}
}

func TestAMacThatOnlyPlaysStillHasTheOwnersSettingsChecked(t *testing.T) {
	v := decode(t, player)
	v.byKey["stack"] = []byte(`"Mine Craft"`)
	_, err := v.Config()
	refusedByName(t, "reading", "stack", "Mine Craft", "isn't a stack's name", err)
}

func TestConfigReadsTheGameMemoryInMiB(t *testing.T) {
	for value, want := range map[string]int{"6G": 6144, "6144M": 6144, "1G": 1024, "1024M": 1024, "64G": 65536, "65536M": 65536} {
		v, err := decode(t, good).Set("game-memory", value)
		if err != nil {
			t.Errorf("%q: %v", value, err)
			continue
		}
		if got, err := v.Config(); err != nil || got.GameMemory != want {
			t.Errorf("%q: got %d, %v, want %d", value, got.GameMemory, err, want)
		}
	}
}

func TestSetTakesAGoodValue(t *testing.T) {
	for _, tt := range []struct{ key, value string }{
		{"ssh-name", "sam@block.example"},
		{"display-name", `Sam & Jo's "Block" <3`},
		{"stack", "mc_2-test"},
		{"exchange-folder", "/srv/my exchange"},
		{"api-port", "65535"},
		{"infra-clone", "/Users/sam/My Repos/infra"},
		{"compose-file", "compose.yml"},
		{"allowed-licences", "MIT"},
		{"allowed-licences", "MIT,Apache-2.0,LicenseRef-Custom"},
		{"offsite-store", "/Volumes/Away Disk/store"},
		{"offsite-store", "local:/Volumes/Away Disk/store"},
		{"offsite-store", "rest:https://away.example/store"},
		{"offsite-store", "rclone:away:store"},
		{"copy-interval", "1h"},
		{"copy-interval", "36h"},
		{"copy-interval", "30d"},
		{"pack", "light"},
		{"pack", "Shaders 1.21 (heavy)"},
		{"game-address", "play.example.com"},
		{"game-address", "block"},
		{"game-address", "192.0.2.7:25565"},
		{"game-address", "play.example.com:1"},
		{"game-address", "[2001:db8::7]"},
		{"game-address", "[2001:db8::7]:65535"},
	} {
		v, err := decode(t, good).Set(tt.key, tt.value)
		if err != nil {
			t.Errorf("%s %q: %v", tt.key, tt.value, err)
			continue
		}
		if _, err := v.Config(); err != nil {
			t.Errorf("%s %q was set, then refused: %v", tt.key, tt.value, err)
		}
	}
}

// Each bad value is refused in both places: when it is being set, and when it is
// in the file already.
func TestABadValueIsRefusedByItsSettingsName(t *testing.T) {
	for _, tt := range []struct{ key, value, want string }{
		{"ssh-name", "", "is empty"},
		{"ssh-name", "-oProxyCommand=x", "isn't an ssh name"},
		{"ssh-name", "my host", "isn't an ssh name"},
		{"display-name", "Block\nParty", "line break"},
		{"display-name", " Block Party", "starts or ends with a space"},
		{"stack", "Mine Craft", "isn't a stack's name"},
		{"stack", "-mc", "isn't a stack's name"},
		{"exchange-folder", "exchange", "isn't a full path on the host"},
		{"api-port", "http", "isn't a port"},
		{"api-port", "0", "isn't a port"},
		{"api-port", "65536", "isn't a port"},
		{"infra-clone", "infra", "isn't a full path"},
		{"infra-clone", "~/infra", "isn't a full path"},
		{"compose-file", "/etc/compose.yaml", "isn't a path inside"},
		{"compose-file", "../compose.yaml", "isn't a path inside"},
		{"compose-file", "hosts/block", "isn't a .yaml or .yml file"},
		{"allowed-licences", "MIT,,Apache-2.0", "isn't a licence's ID"},
		{"allowed-licences", "MIT Apache-2.0", "isn't a licence's ID"},
		{"offsite-store", "backups", "neither a folder's full path nor a restic location"},
		{"offsite-store", "sftp:", "neither a folder's full path nor a restic location"},
		{"offsite-store", "local:backups", "neither a folder's full path nor a restic location"},
		{"offsite-store", "stfp:sam@away:/backups", "neither a folder's full path nor a restic location"},
		{"offsite-store-id", "4f1c0a9b", "isn't a store's ID"},
		{"copy-interval", "often", "isn't a length of time"},
		{"copy-interval", "1.5d", "isn't a length of time"},
		{"copy-interval", "-1d", "isn't a length of time"},
		{"copy-interval", "59m", "use 1h to 30d"},
		{"copy-interval", "31d", "use 1h to 30d"},
		{"copy-interval", "99999999999999d", "isn't a length of time"},
		{"pack", "", "is empty"},
		{"pack", "packs/light", "isn't a pack's name"},
		{"pack", "-light", "isn't a pack's name"},
		{"game-address", "", "is empty"},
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
		{"game-memory", "", "is empty"},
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
		{"play-only", "", "is empty"},
		{"play-only", "yes", "isn't true or false"},
		{"play-only", "True", "isn't true or false"},
	} {
		v := decode(t, good)
		_, err := v.Set(tt.key, tt.value)
		refusedByName(t, "setting", tt.key, tt.value, tt.want, err)

		raw, err := encode(tt.value)
		if err != nil {
			t.Fatal(err)
		}
		v.byKey[tt.key] = raw
		_, err = v.Config()
		refusedByName(t, "reading", tt.key, tt.value, tt.want, err)
	}
}

func refusedByName(t *testing.T, doing, key, value, want string, err error) {
	t.Helper()
	if err == nil || !strings.HasPrefix(err.Error(), key+" ") || !strings.Contains(err.Error(), want) {
		t.Errorf("%s %s %q: got error %v, want one that starts with the setting and has %q", doing, key, value, err, want)
	}
}

func TestConfigNamesEverythingWrongInTheFile(t *testing.T) {
	_, err := decode(t, `{
		"ssh-name": "block", "stack": "minecraft", "exchange-folder": "/exchange", "api-port": "8080", "infra-clone": "/infra", "allowed-licences": ["MIT"],
		"offsite-store": "/store", "offsite-store-id": null, "copy-intervl": "secret", "copy-interval": 5
	}`).Config()
	want := strings.Join([]string{
		"compose-file isn't set",
		`allowed-licences is ["MIT"], which isn't text: put it in double quotes`,
		"offsite-store-id is empty",
		"copy-interval is 5, which isn't text: put it in double quotes",
		"copy-intervl isn't a setting, so take it out of the file by hand; did you mean `copy-interval`?",
	}, "\n")
	if err == nil || err.Error() != want {
		t.Errorf("got:\n%v\nwant:\n%s", err, want)
	}
}

func TestSetRefusesASettingThatDoesNotExist(t *testing.T) {
	_, err := decode(t, good).Set("doco-cd-api-key", "s3cret")
	if err == nil || err.Error() != "doco-cd-api-key isn't a setting" {
		t.Errorf("got %v", err)
	}
}

func TestSetLeavesTheOthersAsTheyWere(t *testing.T) {
	const before = `{"copy-interval": 5, "display-name": "A & B", "stack": "Bad Stack", "unknown": [1]}`
	changed, err := decode(t, before).Set("copy-interval", "2d")
	if err != nil {
		t.Fatal(err)
	}
	got, err := changed.Encode()
	want := `{
  "copy-interval": "2d",
  "display-name": "A & B",
  "stack": "Bad Stack",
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
	v := decode(t, `{"stack": "Bad Stack", "ssh-name": 5, "infra-clone": "x\ny\tz\u001b[31m", "allowed-licences": ["MIT",
		"X"]}`)
	want := map[string]string{
		"stack":            "Bad Stack",
		"ssh-name":         "5",
		"infra-clone":      `"x\ny\tz\x1b[31m"`,
		"allowed-licences": `"[\"MIT\",\n\t\t\"X\"]"`,
		"copy-interval":    "1d", // its default
		"compose-file":     "",   // not set, and has no default
	}
	for _, s := range Settings() {
		if text, ok := want[s.Key]; ok && v.Show(s) != text {
			t.Errorf("%s: got %q, want %q", s.Key, v.Show(s), text)
		}
	}
}

func TestFillSetsOnlyWhatIsNotSet(t *testing.T) {
	v := decode(t, `{"copy-interval": "3d", "stack": "Bad Stack"}`)
	filled, kept, err := v.Fill(map[string]string{"stack": "minecraft", "copy-interval": "36h", "ssh-name": "block"})
	if err != nil || !slices.Equal(kept, []string{"copy-interval", "stack"}) {
		t.Errorf("kept %v, %v", kept, err)
	}
	got, err := filled.Encode()
	want := "{\n  \"copy-interval\": \"3d\",\n  \"ssh-name\": \"block\",\n  \"stack\": \"Bad Stack\"\n}\n"
	if err != nil || string(got) != want {
		t.Errorf("got %s, %v\nwant %s", got, err, want)
	}
}

// A bad value is refused even for a setting that is set already, so a mistake
// in the command isn't passed over.
func TestFillNamesEveryBadValue(t *testing.T) {
	_, _, err := decode(t, `{"copy-interval": "3d"}`).Fill(map[string]string{"ssh-name": "my host", "copy-interval": "often", "stack": "minecraft"})
	want := "copy-interval is \"often\", which isn't a length of time: write it like 1d or 36h\n" +
		"ssh-name is \"my host\", which isn't an ssh name: it can't have a space or start with -"
	if err == nil || err.Error() != want {
		t.Errorf("got:\n%v\nwant:\n%s", err, want)
	}
}

func TestDecodeRefusesWhatIsNotAnObject(t *testing.T) {
	for _, data := range []string{"null", "[]", `"stack"`} {
		if _, err := Decode([]byte(data)); err == nil || err.Error() != "it isn't a JSON object" {
			t.Errorf("%q: got error %v", data, err)
		}
	}
}

// A hand edit can leave something that isn't JSON. The error says where, and
// which setting it is when the mistake is in a setting's value.
func TestDecodeSaysWhereTheFileIsNotJSON(t *testing.T) {
	for _, tt := range []struct{ name, data, want string }{
		{"no quotes", "{\n  \"stack\": \"minecraft\",\n  \"copy-interval\": often\n}\n", "line 3, at copy-interval, isn't JSON: "},
		{"no closing quote", "{\n  \"copy-interval\": \"36h,\n  \"stack\": \"minecraft\"\n}\n", "line 2, at copy-interval, isn't JSON: "},
		{"two settings on a line", `{"stack": "minecraft", "copy-interval": often}`, "line 1, at copy-interval, isn't JSON: "},
		{"no comma", "{\n  \"copy-interval\": \"36h\"\n  \"stack\": \"minecraft\"\n}\n", "line 3, isn't JSON: "},
		{"no closing brace", "{\n  \"stack\": \"minecraft\"\n", "line 2, at stack, isn't JSON: "},
		{"two objects", "{}\n{}\n", "line 2, isn't JSON: "},
		{"empty", "", "line 1, isn't JSON: "},
	} {
		_, err := Decode([]byte(tt.data))
		if err == nil || !strings.HasPrefix(err.Error(), tt.want) {
			t.Errorf("%s: got error %v, want one that starts with %q", tt.name, err, tt.want)
		}
	}
}
