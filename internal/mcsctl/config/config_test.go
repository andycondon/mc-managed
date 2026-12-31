package config

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const storeID = "4f1c0a9be2d37586b0c1d2e3f4a5968778695a4b3c2d1e0ffedcba9876543210"

const terrainID = "9b2e7d05c4a1386fe0d9c8b7a6f5e4d3c2b1a0998877665544332211ffeeddcc"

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

// The terrain's settings are needed only by a server that backs up its terrain,
// so a config is good with neither, one or both.
func TestTheTerrainOffsiteStoreIsOptional(t *testing.T) {
	const needs = "the server backs up its terrain, but "
	const setStore = "`mcsctl config set terrain-offsite-store <location>`"
	const setID = "`mcsctl config set terrain-offsite-store-id <ID>`"
	for name, tt := range map[string]struct {
		set           map[string]string
		folder, wants string
	}{
		"neither": {nil, "", needs + "terrain-offsite-store isn't set and terrain-offsite-store-id isn't set: run " + setStore + " and " + setID},
		"only the store": {map[string]string{"terrain-offsite-store": "local:/away/terrain"}, "/away/terrain",
			needs + "terrain-offsite-store-id isn't set: run " + setID},
		"only the ID": {map[string]string{"terrain-offsite-store-id": terrainID}, "",
			needs + "terrain-offsite-store isn't set: run " + setStore},
		"both": {map[string]string{"terrain-offsite-store": "sftp:sam@away:/terrain", "terrain-offsite-store-id": terrainID}, "", ""},
	} {
		v, _, err := decode(t, good).Fill(tt.set)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		c, err := v.Config()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if c.TerrainOffsiteStore != tt.set["terrain-offsite-store"] || c.TerrainOffsiteStoreID != tt.set["terrain-offsite-store-id"] {
			t.Errorf("%s: got the store %q with ID %q", name, c.TerrainOffsiteStore, c.TerrainOffsiteStoreID)
		}
		if got := c.TerrainOffsiteFolder(); got != tt.folder {
			t.Errorf("%s: got the folder %q, want %q", name, got, tt.folder)
		}
		got := ""
		if err := c.CheckTerrainOffsite(); err != nil {
			got = err.Error()
		}
		if got != tt.wants {
			t.Errorf("%s: got %q, want %q", name, got, tt.wants)
		}
	}
}

func TestConfigNamesEachSettingThatIsMissing(t *testing.T) {
	want := "ssh-name isn't set\nstack isn't set\nexchange-folder isn't set\napi-port isn't set\n" +
		"infra-clone isn't set\ncompose-file isn't set\n" +
		"allowed-licences isn't set\noffsite-store isn't set\noffsite-store-id isn't set"
	if _, err := decode(t, `{}`).Config(); err == nil || err.Error() != want {
		t.Errorf("got:\n%v\nwant:\n%s", err, want)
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
		{"terrain-offsite-store", "local:/Volumes/Away Disk/terrain"},
		{"terrain-offsite-store", "sftp:sam@away:/terrain"},
		{"terrain-offsite-store-id", terrainID},
		{"copy-interval", "1h"},
		{"copy-interval", "36h"},
		{"copy-interval", "30d"},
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
		{"ssh-name", "-oProxyCommand=x", "isn't an ssh name"},
		{"ssh-name", "my host", "isn't an ssh name"},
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
		{"terrain-offsite-store", "local:terrain", "neither a folder's full path nor a restic location"},
		{"terrain-offsite-store-id", "4f1c0a9b", "isn't a store's ID"},
		{"copy-interval", "often", "isn't a length of time"},
		{"copy-interval", "1.5d", "isn't a length of time"},
		{"copy-interval", "-1d", "isn't a length of time"},
		{"copy-interval", "59m", "use 1h to 30d"},
		{"copy-interval", "31d", "use 1h to 30d"},
		{"copy-interval", "99999999999999d", "isn't a length of time"},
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
