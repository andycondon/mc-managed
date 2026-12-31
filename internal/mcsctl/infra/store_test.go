package infra_test

import (
	"os"
	"strings"
	"testing"
	"time"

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

		KeepReleases: 3,
		ProtectFor:   30 * 24 * time.Hour,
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

func TestTheHostsProtectionIsTheBackupJobs(t *testing.T) {
	sample, err := os.ReadFile("testdata/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const releases, length = `MCS_KEEP_RELEASES: "3"`, "MCS_PROTECT_FOR: 30d"
	const day = 24 * time.Hour
	for name, tt := range map[string]struct {
		before, after string
		releases      int
		protectFor    time.Duration
		fails         string
	}{
		"other releases than the default": {releases, `MCS_KEEP_RELEASES: "5"`, 5, 30 * day, ""},
		"another time than the default":   {length, "MCS_PROTECT_FOR: 36h", 3, 36 * time.Hour, ""},
		"no releases set":                 {releases, "", 3, 30 * day, ""},
		"empty releases":                  {releases, `MCS_KEEP_RELEASES: ""`, 3, 30 * day, ""},
		"no time set":                     {length, "", 3, 30 * day, ""},
		"an empty time":                   {length, `MCS_PROTECT_FOR: ""`, 3, 30 * day, ""},
		"too many releases":               {releases, `MCS_KEEP_RELEASES: "65536"`, 0, 0, `is "65536": use a whole number from 1 to 65535`},
		"a time that is none":             {length, "MCS_PROTECT_FOR: a month", 0, 0, `MCS_PROTECT_FOR of the backup service in the game's compose file in the infra repo is "a month": use a length of time of 1d or more`},
	} {
		if !strings.Contains(string(sample), tt.before) {
			t.Fatalf("%s: the sample has no %s", name, tt.before)
		}
		g := &fakeGit{result: run.Result{Stdout: []byte(strings.Replace(string(sample), tt.before, tt.after, 1))}}
		got, err := repo(g).HostStore(t.Context())
		if tt.fails == "" && (err != nil || got.KeepReleases != tt.releases || got.ProtectFor != tt.protectFor) {
			t.Errorf("%s: got %+v, %v, want %d releases for %s", name, got, err, tt.releases, tt.protectFor)
		}
		if tt.fails != "" && (err == nil || !strings.Contains(err.Error(), tt.fails)) {
			t.Errorf("%s: got %+v, %v, want an error with %q", name, got, err, tt.fails)
		}
	}
}

func TestTheLimitsOfWhichBackupsTheHostKeeps(t *testing.T) {
	sample, err := os.ReadFile("testdata/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// The sample's line for each setting.
	lines := map[string]string{
		"MCS_KEEP_DAILY":    `MCS_KEEP_DAILY: "7"`,
		"MCS_KEEP_WEEKLY":   `MCS_KEEP_WEEKLY: "4"`,
		"MCS_KEEP_MONTHLY":  `MCS_KEEP_MONTHLY: "6"`,
		"MCS_KEEP_RELEASES": `MCS_KEEP_RELEASES: "3"`,
		"MCS_PROTECT_FOR":   "MCS_PROTECT_FOR: 30d",
	}
	const of = " of the backup service in the game's compose file in the infra repo is "
	for _, tt := range []struct {
		setting, value string
		field          func(offsite.HostStore) any
		want           any
		fails          string
	}{
		{"MCS_KEEP_DAILY", "0", nil, nil, "MCS_KEEP_DAILY" + of + `"0": use a whole number from 1 to 65535`},
		{"MCS_KEEP_DAILY", "1", func(s offsite.HostStore) any { return s.Keep.Daily }, 1, ""},
		{"MCS_KEEP_DAILY", "65535", func(s offsite.HostStore) any { return s.Keep.Daily }, 65535, ""},
		{"MCS_KEEP_DAILY", "65536", nil, nil, "MCS_KEEP_DAILY" + of + `"65536": use a whole number from 1 to 65535`},
		{"MCS_KEEP_WEEKLY", "0", func(s offsite.HostStore) any { return s.Keep.Weekly }, 0, ""},
		{"MCS_KEEP_WEEKLY", "-1", nil, nil, "MCS_KEEP_WEEKLY" + of + `"-1": use a whole number from 0 to 65535`},
		{"MCS_KEEP_MONTHLY", "0", func(s offsite.HostStore) any { return s.Keep.Monthly }, 0, ""},
		{"MCS_KEEP_MONTHLY", "65536", nil, nil, "MCS_KEEP_MONTHLY" + of + `"65536": use a whole number from 0 to 65535`},
		{"MCS_KEEP_RELEASES", "0", nil, nil, "MCS_KEEP_RELEASES" + of + `"0": use a whole number from 1 to 65535`},
		{"MCS_KEEP_RELEASES", "1", func(s offsite.HostStore) any { return s.KeepReleases }, 1, ""},
		{"MCS_PROTECT_FOR", "23h", nil, nil, "MCS_PROTECT_FOR" + of + `"23h": use a length of time of 1d or more, written like 30d or 36h`},
		{"MCS_PROTECT_FOR", "1d", func(s offsite.HostStore) any { return s.ProtectFor }, 24 * time.Hour, ""},
	} {
		t.Run(tt.setting+"="+tt.value, func(t *testing.T) {
			line := lines[tt.setting]
			if !strings.Contains(string(sample), line) {
				t.Fatalf("the sample has no %s", line)
			}
			compose := strings.Replace(string(sample), line, tt.setting+`: "`+tt.value+`"`, 1)
			got, err := repo(&fakeGit{result: run.Result{Stdout: []byte(compose)}}).HostStore(t.Context())
			switch {
			case tt.fails != "":
				if err == nil || err.Error() != tt.fails {
					t.Errorf("got %v, want %s", err, tt.fails)
				}
			case err != nil || tt.field(got) != tt.want:
				t.Errorf("got %+v, %v, want %v", got, err, tt.want)
			}
		})
	}
}

func TestTheTerrainsStoreIsTheTerrainJobs(t *testing.T) {
	sample, err := os.ReadFile("testdata/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const (
		next  = "  protect:\n"
		long  = "- {type: bind, source: /srv/minecraft/terrain-backups, target: /backups, bind: {create_host_path: false}}"
		own   = "MCS_STORE_ID: 9e8d"
		mount = "has to mount the store at /backups from a folder on the host, written as its full path"
		noID  = "doesn't set MCS_STORE_ID"
		of    = "the backup-terrain service in the game's compose file in the infra repo "
		job   = `  backup-terrain:
    <<: *job
    command: [backup-terrain]
    environment:
      <<: *job-settings
      ` + own + `
    volumes:
      - *world
      ` + long + "\n\n"
	)
	if !strings.Contains(string(sample), next) {
		t.Fatalf("the sample has no %s", next)
	}
	with := strings.Replace(string(sample), next, job+next, 1)
	of1 := func(compose string) *fakeGit { return &fakeGit{result: run.Result{Stdout: []byte(compose)}} }
	want := offsite.TerrainStore{Folder: "/srv/minecraft/terrain-backups", ID: "9e8d"}
	for name, tt := range map[string]struct{ before, after, fails string }{
		"mounted by the long form":  {"", "", ""},
		"mounted by the short form": {long, "- /srv/minecraft/terrain-backups:/backups:rw", ""},
		"not mounted":               {long, "- /srv/minecraft/terrain-backups:/elsewhere", of + mount},
		"mounted by a variable":     {long, "- ${STORE}:/backups", of + mount},
		"an empty ID":               {own, `MCS_STORE_ID: ""`, of + noID},
		"an ID with no value":       {own, "MCS_STORE_ID:", of + noID},
	} {
		if !strings.Contains(job, tt.before) {
			t.Fatalf("%s: the terrain job has no %s", name, tt.before)
		}
		compose := strings.Replace(with, job, strings.Replace(job, tt.before, tt.after, 1), 1)
		got, found, err := repo(of1(compose)).TerrainStore(t.Context())
		if tt.fails == "" && (err != nil || !found || got != want) {
			t.Errorf("%s: got %+v, %v, %v, want %+v", name, got, found, err, want)
		}
		if tt.fails != "" && (err == nil || err.Error() != tt.fails) {
			t.Errorf("%s: got %+v, %v, %v, want %s", name, got, found, err, tt.fails)
		}
	}

	// An ID that is set nowhere: the shared settings have the world's.
	const shared = "MCS_STORE_ID: 4f1c"
	if !strings.Contains(with, shared) {
		t.Fatalf("the sample has no %s", shared)
	}
	unset := strings.Replace(strings.Replace(with, own, "", 1), shared, "MCS_OTHER_ID: 4f1c", 1)
	if got, found, err := repo(of1(unset)).TerrainStore(t.Context()); err == nil || err.Error() != of+noID {
		t.Errorf("no ID: got %+v, %v, %v, want %s", got, found, err, of+noID)
	}

	if got, found, err := repo(of1(string(sample))).TerrainStore(t.Context()); err != nil || found || got != (offsite.TerrainStore{}) {
		t.Errorf("no terrain job: got %+v, %v, %v, want none found", got, found, err)
	}
	if got, found, err := repo(of1("services: [")).TerrainStore(t.Context()); err == nil || found {
		t.Errorf("a file that can't be read: got %+v, %v, %v, want an error", got, found, err)
	}

	before, err := repo(of1(string(sample))).HostStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if after, err := repo(of1(with)).HostStore(t.Context()); err != nil || after != before {
		t.Errorf("with the terrain job the host's store is %+v, %v, want %+v", after, err, before)
	}
}
