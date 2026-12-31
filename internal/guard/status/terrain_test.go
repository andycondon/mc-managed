package status

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/wire"
)

const day = 24 * time.Hour

func ago(d time.Duration) time.Time { return noon.Add(-d) }

// terrainWell is what is read of a terrain that needs no attention: a day ago it was
// backed up, and the backup copied.
func terrainWell() *Terrain {
	return &Terrain{
		Record: backup.TerrainRecord{
			LastRun: &wire.Run{At: ago(day), Outcome: wire.OutcomeDone, Backup: "7e44a111"},
			Good:    &backup.GoodTerrain{RunAt: ago(day), Backup: "7e44a111", MadeAt: ago(day)},
		},
		Copy:      &wire.Copied{At: ago(time.Hour), BackupAt: ago(day)},
		Snapshots: []wire.Snapshot{{ID: "7e44a111", Time: ago(day)}},
	}
}

func TestTerrainWarnings(t *testing.T) {
	failed := func(text string) wire.Warning { return wire.Warning{ID: wire.WarningTerrainFailed, Text: text} }
	store := func(text string) wire.Warning { return wire.Warning{ID: wire.WarningTerrainStoreMissing, Text: text} }
	old := func(text string) wire.Warning { return wire.Warning{ID: wire.WarningTerrainOld, Text: text} }
	none := old("there is no terrain backup")
	overdue := old("the terrain backup is overdue")
	uncopied := wire.Warning{ID: wire.WarningTerrainCopyOld, Text: "the terrain's offsite copy is overdue"}
	lastRun := func(outcome wire.Outcome, failure wire.Failure, id string) func(*Terrain) {
		return func(t *Terrain) {
			t.Record.LastRun = &wire.Run{At: ago(time.Hour), Outcome: outcome, Failure: failure, Backup: id}
		}
	}
	notAsked := func(t *Terrain) { t.Snapshots, t.StoreErr = nil, ErrStoreNotAsked }
	broken := func(err error) func(*Terrain) {
		return func(t *Terrain) { t.Snapshots, t.StoreErr = nil, err }
	}
	// ran sets when the last good run was, and made when the only backup was.
	ran := func(at time.Time) func(*Terrain) { return func(t *Terrain) { t.Record.Good.RunAt = at } }
	made := func(at time.Time) func(*Terrain) {
		return func(t *Terrain) { t.Snapshots[0].Time, t.Record.Good.MadeAt = at, at }
	}
	noGood := func(t *Terrain) { t.Record.Good = nil }
	noCopy := func(t *Terrain) { t.Copy = nil }

	for _, tt := range []struct {
		name  string
		facts []func(*Terrain)
		want  []wire.Warning
	}{
		{name: "all is well"},
		{"the game was running", []func(*Terrain){lastRun(wire.OutcomeRefused, wire.FailureRunning, "")},
			[]wire.Warning{failed("the last terrain backup failed: the game was still running")}},
		{"no terrain files", []func(*Terrain){lastRun(wire.OutcomeRefused, wire.FailureNoTerrain, "")},
			[]wire.Warning{failed("the last terrain backup failed: the world has no terrain files")}},
		{"the run found no store", []func(*Terrain){lastRun(wire.OutcomeRefused, wire.FailureNoStore, "")},
			[]wire.Warning{failed("the last terrain backup failed: the terrain store is missing")}},
		{"the run found another store", []func(*Terrain){lastRun(wire.OutcomeRefused, wire.FailureWrongStore, "")},
			[]wire.Warning{failed("the last terrain backup failed: the terrain store isn't the expected one")}},
		{"the run found damage", []func(*Terrain){lastRun(wire.OutcomeFailed, wire.FailureDamaged, "")},
			[]wire.Warning{failed("the last terrain backup failed: the terrain store is damaged")}},
		{"saved, then the check failed", []func(*Terrain){lastRun(wire.OutcomeFailed, wire.FailureOther, "7e44a111")},
			[]wire.Warning{failed("the last terrain backup saved the terrain, but cleaning up or checking the store after it failed: its log says why")}},
		{"the store is missing", []func(*Terrain){broken(&backup.Problem{Failure: wire.FailureNoStore, Err: backup.ErrNoStore}), ran(ago(100 * day))},
			[]wire.Warning{store("the terrain store is missing")}},
		{"another store", []func(*Terrain){broken(&backup.Problem{Failure: wire.FailureWrongStore, Err: errors.New("secret")})},
			[]wire.Warning{store("the terrain store isn't the expected one")}},
		{"a store that can't be read", []func(*Terrain){broken(errors.New("secret"))},
			[]wire.Warning{store("the terrain store can't be read")}},
		{"an empty store", []func(*Terrain){func(t *Terrain) { t.Snapshots = nil }}, []wire.Warning{none}},
		{"not asked, and no good run", []func(*Terrain){notAsked, noGood}, []wire.Warning{none}},
		{"not asked, with a good run", []func(*Terrain){notAsked}, nil},
		{"the good run at the limit", []func(*Terrain){ran(ago(35 * day))}, nil},
		{"the good run past it", []func(*Terrain){ran(ago(35*day + time.Second))}, []wire.Warning{overdue}},
		{"not asked, the good run past it", []func(*Terrain){notAsked, ran(ago(35*day + time.Second))}, []wire.Warning{overdue}},
		{"no good run, the backup at the limit", []func(*Terrain){made(ago(35 * day)), noGood, func(t *Terrain) { t.Copy.BackupAt = ago(35 * day) }}, nil},
		{"no good run, the backup past it", []func(*Terrain){made(ago(35*day + time.Second)), noGood, func(t *Terrain) { t.Copy.BackupAt = ago(35*day + time.Second) }},
			[]wire.Warning{overdue}},
		{"no copy, at the limit", []func(*Terrain){made(ago(72 * time.Hour)), noCopy}, nil},
		{"no copy, past it", []func(*Terrain){made(ago(72*time.Hour + time.Second)), noCopy}, []wire.Warning{uncopied}},
		{"a backup after the copy, at the limit", []func(*Terrain){made(ago(72 * time.Hour)), func(t *Terrain) { t.Copy.BackupAt = ago(80 * time.Hour) }}, nil},
		{"a backup after the copy, past it", []func(*Terrain){made(ago(73 * time.Hour)), func(t *Terrain) { t.Copy.BackupAt = ago(80 * time.Hour) }},
			[]wire.Warning{uncopied}},
		{"not asked, the record's backup uncopied", []func(*Terrain){notAsked, noCopy, func(t *Terrain) { t.Record.Good.MadeAt = ago(73 * time.Hour) }},
			[]wire.Warning{uncopied}},
		{"everything at once", []func(*Terrain){lastRun(wire.OutcomeFailed, wire.FailureOther, ""), made(ago(40 * day)), ran(ago(40 * day)), noCopy},
			[]wire.Warning{failed("the last terrain backup failed: its log says why"), overdue, uncopied}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := well()
			f.Terrain = terrainWell()
			for _, change := range tt.facts {
				change(f.Terrain)
			}
			got := Report(f, limits).Warnings
			if !slices.Equal(got, tt.want) {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
			for _, w := range got {
				if strings.Contains(w.Text, "the backup store") || strings.Contains(w.Text, "secret") {
					t.Errorf("players would see %q", w.Text)
				}
			}
		})
	}
}

func TestAGoodTerrainBackupEndsItsWarnings(t *testing.T) {
	f := well()
	f.Terrain = terrainWell()
	f.Terrain.Record.LastRun = &wire.Run{At: ago(day), Outcome: wire.OutcomeFailed, Failure: wire.FailureOther}
	f.Terrain.Record.Good.RunAt = ago(40 * day)
	if got := Report(f, limits).Warnings; len(got) != 2 {
		t.Fatalf("before the backup: got %q, want 2 warnings", got)
	}
	f.Terrain = terrainWell()
	if got := Report(f, limits).Warnings; len(got) != 0 {
		t.Errorf("after it: got %q", got)
	}
}

func TestAnUnchangedTerrainIsNotOverdue(t *testing.T) {
	f := well()
	f.Terrain = terrainWell()
	f.Terrain.Snapshots[0].Time = ago(60 * day)
	f.Terrain.Record.Good = &backup.GoodTerrain{RunAt: ago(7 * day), Backup: "7e44a111", MadeAt: ago(60 * day)}
	f.Terrain.Copy = &wire.Copied{At: ago(59 * day), BackupAt: ago(60 * day)}
	if got := Report(f, limits).Warnings; len(got) != 0 {
		t.Errorf("got %q", got)
	}
}

func TestTroubleWithTheTerrainIsNotTheWorlds(t *testing.T) {
	f := well()
	want := Report(f, limits)
	f.Terrain = &Terrain{
		Record:   backup.TerrainRecord{LastRun: &wire.Run{At: ago(day), Outcome: wire.OutcomeFailed, Failure: wire.FailureOther}},
		StoreErr: errors.New("no"),
	}
	got := Report(f, limits)
	for _, w := range got.Warnings {
		if w.ID != wire.WarningTerrainFailed && w.ID != wire.WarningTerrainStoreMissing {
			t.Errorf("got the world's warning %q", w)
		}
	}
	if got.Terrain == nil || got.Terrain.LastRun != f.Terrain.Record.LastRun {
		t.Errorf("got the terrain %+v", got.Terrain)
	}
	got.Terrain, got.Warnings = nil, nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestAServerWithoutTerrainBackupsHasNoTerrainWarnings(t *testing.T) {
	got := Report(well(), limits)
	if got.Terrain != nil || len(got.Warnings) != 0 {
		t.Errorf("got the terrain %+v and the warnings %q", got.Terrain, got.Warnings)
	}
}
