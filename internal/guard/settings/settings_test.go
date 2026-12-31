package settings

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const storeID = "4f1c0a9be2d37586b0c1d2e3f4a5968778695a4b3c2d1e0ffedcba9876543210"

// good is a job's environment with every setting that some job can't do without, and
// no other.
var good = map[string]string{
	"MCS_STORE_ID":              storeID,
	"MCS_MIN_FREE_DISK":         "20G",
	"MCS_WARN_IF_NO_BACKUP_FOR": "36h",
	"MCS_WARN_IF_NO_COPY_FOR":   "3d",
	"MCS_KEEP_DAILY":            "7",
	"MCS_KEEP_WEEKLY":           "4",
	"MCS_KEEP_MONTHLY":          "0",
	"RCON_PASSWORD":             "a password",
}

// with returns good's getenv, with the changes laid over it.
func with(changes map[string]string) func(string) string {
	env := maps.Clone(good)
	maps.Copy(env, changes)
	return func(name string) string { return env[name] }
}

func TestReadFillsInTheDefaults(t *testing.T) {
	got, err := Read(Backup, with(nil))
	want := Settings{
		World:             "world",
		StoreID:           storeID,
		MinFreeDisk:       20 << 30,
		WarnIfNoBackupFor: 36 * time.Hour,
		WarnIfNoCopyFor:   72 * time.Hour,
		Retention:         Retention{Daily: 7, Weekly: 4, KeepReleases: 3, ProtectFor: 30 * 24 * time.Hour},

		WarnIfNoTerrainBackupFor: 35 * 24 * time.Hour,
		WarnIfNoTerrainCopyFor:   72 * time.Hour,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v, %v\nwant %+v", got, err, want)
	}
}

func TestReadGivesEachJobItsOwnSettings(t *testing.T) {
	env := with(map[string]string{
		"MCS_SKIP_PATHS":        "logs, cache/,world/data/old",
		"MCS_RELEASE":           "1.21.11-20261201-1200",
		"MCS_DATA_VERSION":      "4671",
		"MCS_KEEP_RELEASES":     "2",
		"MCS_PROTECT_FOR":       "10d",
		"MCS_NEXT_RELEASE":      "26.10-rc1-20261223-0905",
		"MCS_NEXT_VERSION":      "26.10-rc1",
		"MCS_NEXT_DATA_VERSION": "5012",
		"MCS_ACCEPT_CUT_STOP":   "true",
		"MCS_UNDO_ID":           "undo-20261222-164500",
		"MCS_UNDO_TO":           "1.21.9-20261101-0800",
	})
	shared := Settings{
		World:             "world",
		StoreID:           storeID,
		SkipPaths:         []string{"logs", "cache", "world/data/old"},
		MinFreeDisk:       20 << 30,
		WarnIfNoBackupFor: 36 * time.Hour,
		WarnIfNoCopyFor:   72 * time.Hour,
		Release:           "1.21.11-20261201-1200",
		DataVersion:       4671,
	}
	want := map[Job]Settings{Backup: shared, Protect: shared, Undo: shared, Status: shared, RecordCopy: shared, Restore: shared, BackupTerrain: shared}
	withTerrain := shared
	withTerrain.WarnIfNoTerrainBackupFor, withTerrain.WarnIfNoTerrainCopyFor = 35*24*time.Hour, 72*time.Hour
	want[Status] = withTerrain
	forBackup, forProtect, forUndo, forRecordCopy := withTerrain, shared, shared, shared
	forRecordCopy.ConsolePassword = "a password"
	forBackup.Retention = Retention{Daily: 7, Weekly: 4, KeepReleases: 2, ProtectFor: 10 * 24 * time.Hour}
	forProtect.NextRelease, forProtect.NextVersion, forProtect.NextDataVersion = "26.10-rc1-20261223-0905", "26.10-rc1", 5012
	forProtect.AcceptCutStop = true
	forUndo.UndoID, forUndo.UndoTo = "undo-20261222-164500", "1.21.9-20261101-0800"
	want[Backup], want[Protect], want[Undo], want[RecordCopy] = forBackup, forProtect, forUndo, forRecordCopy
	for job, want := range want {
		if got, err := Read(job, env); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\ngot  %+v, %v\nwant %+v", job, got, err, want)
		}
	}
}

func TestOnlyTheBackupAndStatusJobsReadTheTerrainsSettings(t *testing.T) {
	terrainID := strings.Repeat("9e8d", 16)
	env := with(map[string]string{
		"MCS_TERRAIN_STORE_ID":              terrainID,
		"MCS_WARN_IF_NO_TERRAIN_BACKUP_FOR": "40d",
		"MCS_WARN_IF_NO_TERRAIN_COPY_FOR":   "1h",
	})
	for _, job := range []Job{Backup, Protect, Undo, Status, RecordCopy, Restore, BackupTerrain} {
		want := Settings{}
		if job == Backup || job == Status {
			want = Settings{TerrainStoreID: terrainID, WarnIfNoTerrainBackupFor: 40 * 24 * time.Hour, WarnIfNoTerrainCopyFor: time.Hour}
		}
		s, err := Read(job, env)
		got := Settings{TerrainStoreID: s.TerrainStoreID, WarnIfNoTerrainBackupFor: s.WarnIfNoTerrainBackupFor, WarnIfNoTerrainCopyFor: s.WarnIfNoTerrainCopyFor}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got  %+v, %v\nwant %+v", job, got, err, want)
		}
	}
}

func TestABadValueIsRefusedByItsSettingsName(t *testing.T) {
	for _, tt := range []struct {
		job                  Job
		setting, value, want string
	}{
		{Backup, "MCS_KEEP_DAILY", "many", `is "many": use a whole number from 1 to 65535`},
		{Backup, "MCS_KEEP_RELEASES", "-1", `is "-1": use a whole number from 1 to 65535`},
		{Backup, "MCS_PROTECT_FOR", "a month", `is "a month", which isn't a length of time`},
		{Backup, "MCS_MIN_FREE_DISK", "lots", `is "lots", which isn't an amount of disk`},
		{Backup, "MCS_WARN_IF_NO_BACKUP_FOR", "soon", `is "soon", which isn't a length of time`},
		{Backup, "MCS_DATA_VERSION", "1.21.11", `is "1.21.11", which isn't a data version`},

		{Backup, "MCS_TERRAIN_STORE_ID", "4f1c0a9b", "isn't a store's ID"},
		{Status, "MCS_TERRAIN_STORE_ID", "4f1c0a9b", "isn't a store's ID"},
		{Backup, "MCS_WARN_IF_NO_TERRAIN_BACKUP_FOR", "monthly", "isn't a length of time"},
		{Status, "MCS_WARN_IF_NO_TERRAIN_BACKUP_FOR", "59m", "use 1h or more"},
		{Backup, "MCS_WARN_IF_NO_TERRAIN_COPY_FOR", "59m", "use 1h or more"},
		{Status, "MCS_WARN_IF_NO_TERRAIN_COPY_FOR", "soon", "isn't a length of time"},
		{Backup, "MCS_STORE_ID", "4f1c0a9b", "isn't a store's ID"},
		{RecordCopy, "MCS_STORE_ID", "4f1c0a9b", "isn't a store's ID"},
		{Backup, "MCS_SKIP_PATHS", "/data/logs", "isn't a path inside"},
		{Backup, "MCS_SKIP_PATHS", "logs,../backups", "isn't a path inside"},
		{Backup, "MCS_SKIP_PATHS", "logs,,cache", `has "", which isn't a path inside`},
		{Backup, "MCS_SKIP_PATHS", ".", "isn't a path inside"},
		{Backup, "MCS_SKIP_PATHS", "*.log", "isn't a path inside"},
		{Backup, "MCS_SKIP_PATHS", "log?", "isn't a path inside"},
		{Backup, "MCS_SKIP_PATHS", "[ab]", "isn't a path inside"},
		{Backup, "MCS_SKIP_PATHS", `logs\old`, "isn't a path inside"},
		{Backup, "MCS_SKIP_PATHS", "logs,world/", `has "world", which would leave the world out`},
		{Backup, "MCS_MIN_FREE_DISK", "20", "isn't an amount of disk"},
		{Backup, "MCS_MIN_FREE_DISK", "0G", "isn't an amount of disk"},
		{Backup, "MCS_MIN_FREE_DISK", "9000000T", "isn't an amount of disk"},
		{Status, "MCS_WARN_IF_NO_BACKUP_FOR", "59m", "use 1h or more"},
		{Status, "MCS_WARN_IF_NO_COPY_FOR", "59m", "use 1h or more"},
		{Backup, "MCS_RELEASE", "../world", "use letters, digits"},
		{Backup, "MCS_DATA_VERSION", "0", "isn't a data version"},
		{Backup, "MCS_DATA_VERSION", "2147483648", "isn't a data version"},
		{Protect, "MCS_NEXT_RELEASE", "26.10,26.11", "use letters, digits"},
		{Protect, "MCS_NEXT_VERSION", "-rc1", "use letters, digits"},
		{Protect, "MCS_NEXT_DATA_VERSION", "new", "isn't a data version"},
		{Protect, "MCS_ACCEPT_CUT_STOP", "false", "use true, or leave it empty"},
		{Undo, "MCS_UNDO_ID", "../world", "use letters, digits"},
		{Undo, "MCS_UNDO_TO", "the last one", "use letters, digits"},
	} {
		got, err := Read(tt.job, with(map[string]string{tt.setting: tt.value}))
		if err == nil || !strings.HasPrefix(err.Error(), tt.setting+" ") || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s, %s=%q: got error %v, want one that starts with the setting and has %q", tt.job, tt.setting, tt.value, err, tt.want)
		}
		if !reflect.DeepEqual(got, Settings{}) {
			t.Errorf("%s, %s=%q: got the settings %+v with the error", tt.job, tt.setting, tt.value, got)
		}
	}
}

func TestTheLimitsOfWhichBackupsToKeep(t *testing.T) {
	const day = 24 * time.Hour
	for _, tt := range []struct {
		setting, value string
		field          func(Retention) any
		want           any
		fails          string
	}{
		{"MCS_KEEP_DAILY", "0", nil, nil, `MCS_KEEP_DAILY is "0": use a whole number from 1 to 65535`},
		{"MCS_KEEP_DAILY", "1", func(r Retention) any { return r.Daily }, 1, ""},
		{"MCS_KEEP_DAILY", "65535", func(r Retention) any { return r.Daily }, 65535, ""},
		{"MCS_KEEP_DAILY", "65536", nil, nil, `MCS_KEEP_DAILY is "65536": use a whole number from 1 to 65535`},
		{"MCS_KEEP_WEEKLY", "0", func(r Retention) any { return r.Weekly }, 0, ""},
		{"MCS_KEEP_WEEKLY", "-1", nil, nil, `MCS_KEEP_WEEKLY is "-1": use a whole number from 0 to 65535`},
		{"MCS_KEEP_MONTHLY", "0", func(r Retention) any { return r.Monthly }, 0, ""},
		{"MCS_KEEP_MONTHLY", "65536", nil, nil, `MCS_KEEP_MONTHLY is "65536": use a whole number from 0 to 65535`},
		{"MCS_KEEP_RELEASES", "0", nil, nil, `MCS_KEEP_RELEASES is "0": use a whole number from 1 to 65535`},
		{"MCS_KEEP_RELEASES", "1", func(r Retention) any { return r.KeepReleases }, 1, ""},
		{"MCS_PROTECT_FOR", "23h", nil, nil, `MCS_PROTECT_FOR is "23h": use 1d or more`},
		{"MCS_PROTECT_FOR", "1d", func(r Retention) any { return r.ProtectFor }, day, ""},
	} {
		t.Run(tt.setting+"="+tt.value, func(t *testing.T) {
			got, err := Read(Backup, with(map[string]string{tt.setting: tt.value}))
			switch {
			case tt.fails != "":
				if err == nil || err.Error() != tt.fails {
					t.Errorf("got %v, want %s", err, tt.fails)
				}
			case err != nil || tt.field(got.Retention) != tt.want:
				t.Errorf("got %+v, %v, want %v", got.Retention, err, tt.want)
			}
		})
	}
}

func TestTheWorldsFolderCannotBeSkippedWhateverItIsCalled(t *testing.T) {
	for _, level := range []string{"worlds/main", "./worlds/main/", "/data/worlds/main"} {
		for skip, refused := range map[string]bool{"worlds": true, "worlds/main": true, "worlds/other": false, "world": false} {
			s, err := Read(Backup, with(map[string]string{"LEVEL": level, "MCS_SKIP_PATHS": skip}))
			if (err != nil) != refused {
				t.Errorf("LEVEL=%s, %s: got %v, want it refused: %t", level, skip, err, refused)
			}
			if err == nil && s.World != "worlds/main" {
				t.Errorf("LEVEL=%s: got the world's folder %q", level, s.World)
			}
		}
	}
}

func TestASettingAJobCannotDoWithoutIsMissing(t *testing.T) {
	for setting, jobs := range map[string][]Job{
		"MCS_STORE_ID":              {Backup, Protect, Undo, Status, Restore, BackupTerrain},
		"MCS_MIN_FREE_DISK":         {Backup, Protect, Undo, Restore, BackupTerrain},
		"MCS_WARN_IF_NO_BACKUP_FOR": {Backup, Status},
		"MCS_WARN_IF_NO_COPY_FOR":   {Backup, Status, RecordCopy},
		"MCS_KEEP_DAILY":            {Backup},
		"MCS_KEEP_WEEKLY":           {Backup},
		"MCS_KEEP_MONTHLY":          {Backup},
		"RCON_PASSWORD":             {RecordCopy},
	} {
		for _, job := range []Job{Backup, Protect, Undo, Status, RecordCopy, Restore, BackupTerrain} {
			_, err := Read(job, with(map[string]string{setting: ""}))
			switch needed := slices.Contains(jobs, job); {
			case needed && (err == nil || err.Error() != setting+" isn't set"):
				t.Errorf("%s without %s: got %v, want it refused as not set", job, setting, err)
			case !needed && err != nil:
				t.Errorf("%s without %s: %v", job, setting, err)
			}
		}
	}
}

func TestEveryBadSettingIsNamed(t *testing.T) {
	_, err := Read(Backup, with(map[string]string{"MCS_KEEP_DAILY": "many", "MCS_PROTECT_FOR": "a month", "MCS_STORE_ID": ""}))
	want := `MCS_STORE_ID isn't set
MCS_KEEP_DAILY is "many": use a whole number from 1 to 65535
MCS_PROTECT_FOR is "a month", which isn't a length of time: write it like 30d or 36h`
	if err == nil || err.Error() != want {
		t.Errorf("got:\n%v\nwant:\n%s", err, want)
	}
}

// The job itself refuses to run with nothing asked of it, for that reason.
func TestNothingAskedForIsNoBadSetting(t *testing.T) {
	empty := with(map[string]string{
		"MCS_NEXT_RELEASE": "", "MCS_NEXT_VERSION": "", "MCS_NEXT_DATA_VERSION": "", "MCS_ACCEPT_CUT_STOP": "",
		"MCS_UNDO_ID": "", "MCS_UNDO_TO": "",
	})
	for _, job := range []Job{Protect, Undo} {
		if s, err := Read(job, empty); err != nil || s.NextRelease != "" || s.UndoID != "" {
			t.Errorf("%s: got %+v, %v", job, s, err)
		}
	}
}

func TestHalfAnAskIsRefused(t *testing.T) {
	_, err := Read(Protect, with(map[string]string{"MCS_NEXT_RELEASE": "new"}))
	want := "MCS_NEXT_VERSION isn't set, though MCS_NEXT_RELEASE is\nMCS_NEXT_DATA_VERSION isn't set, though MCS_NEXT_RELEASE is"
	if err == nil || err.Error() != want {
		t.Errorf("protect: got:\n%v\nwant:\n%s", err, want)
	}
	_, err = Read(Undo, with(map[string]string{"MCS_UNDO_ID": "undo-1"}))
	if want := "MCS_UNDO_TO isn't set, though MCS_UNDO_ID is"; err == nil || err.Error() != want {
		t.Errorf("undo: got %v, want %s", err, want)
	}
}
