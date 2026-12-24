package infra_test

import (
	"os"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/run"
)

func TestTheHostsStoreIsTheBackupJobs(t *testing.T) {
	sample, err := os.ReadFile("testdata/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const long = "- &store {type: bind, source: /srv/minecraft/backups, target: /backups, bind: {create_host_path: false}}"
	want := offsite.HostStore{
		Folder: "/srv/minecraft/backups",
		ID:     "4f1c0a9be2d37586b0c1d2e3f4a5968778695a4b3c2d1e0ffedcba9876543210",
		Keep:   offsite.Retention{Daily: 7, Weekly: 4, Monthly: 6},
	}
	for name, tt := range map[string]struct{ before, after, fails string }{
		"as the sample has it":      {"", "", ""},
		"mounted by the short form": {long, "- &store /srv/minecraft/backups:/backups:rw", ""},
		"a count that isn't quoted": {`MCS_KEEP_DAILY: "7"`, "MCS_KEEP_DAILY: 7", ""},
		"another service's list":    {"  status:\n", "  tunnel:\n    environment:\n      - TOKEN=abc\n    volumes: tunnel\n\n  status:\n", ""},
		"not mounted":               {long, "- &store /srv/minecraft/backups:/elsewhere", "has to mount the store at /backups"},
		"mounted by a variable":     {long, "- &store ${STORE}:/backups", "written as its full path"},
		"no ID":                     {"MCS_STORE_ID: 4f1c", "MCS_OTHER_ID: 4f1c", "doesn't set MCS_STORE_ID"},
		"a count that isn't set":    {`MCS_KEEP_WEEKLY: "4"`, "", `MCS_KEEP_WEEKLY of the backup service in the game's compose file in the infra repo is ""`},
		"all of them":               {`MCS_KEEP_MONTHLY: "6"`, `MCS_KEEP_MONTHLY: "-1"`, `is "-1": use a whole number from 0 to 65535`},
		"no daily one":              {`MCS_KEEP_DAILY: "7"`, `MCS_KEEP_DAILY: "0"`, `is "0": use a whole number from 1 to 65535`},
		"a file that can't be read": {"services:", "services: [", "can't be read"},
	} {
		if !strings.Contains(string(sample), tt.before) {
			t.Fatalf("%s: the sample has no %s", name, tt.before)
		}
		g := &fakeGit{result: run.Result{Stdout: []byte(strings.Replace(string(sample), tt.before, tt.after, 1))}}
		got, err := repo(g).HostStore(t.Context())
		if tt.fails == "" && (err != nil || got != want) {
			t.Errorf("%s: got %+v, %v, want %+v", name, got, err, want)
		}
		if tt.fails != "" && (err == nil || !strings.Contains(err.Error(), tt.fails)) {
			t.Errorf("%s: got %+v, %v, want an error with %q", name, got, err, tt.fails)
		}
	}
}
