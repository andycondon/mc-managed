package runs

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/wire"
)

var night = time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)

func TestTheLastRunOfEachKindIsKept(t *testing.T) {
	data := t.TempDir()
	if last, err := In(data).Last(); err != nil || len(last) != 0 {
		t.Fatalf("before any run: got %v, %v, want none", last, err)
	}
	protect := wire.Run{For: "26.3-20261220-1000", At: night.Add(-48 * time.Hour), Outcome: wire.OutcomeDone, Backup: "1f0c"}
	refused := wire.Run{At: night.Add(24 * time.Hour), Outcome: wire.OutcomeRefused, Failure: wire.FailureCutShort}
	for _, one := range []struct {
		kind wire.RunKind
		run  wire.Run
	}{
		{wire.RunProtect, protect},
		{wire.RunBackup, wire.Run{At: night, Outcome: wire.OutcomeDone, Backup: "2e3d"}},
		{wire.RunBackup, refused},
	} {
		if err := In(data).Record(one.kind, one.run); err != nil {
			t.Fatal(err)
		}
	}
	want := map[wire.RunKind]wire.Run{wire.RunProtect: protect, wire.RunBackup: refused}
	if last, err := In(data).Last(); err != nil || !reflect.DeepEqual(last, want) {
		t.Errorf("got %+v, %v, want %+v", last, err, want)
	}
	entries, err := os.ReadDir(filepath.Join(data, "mcs"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "runs" {
		t.Errorf("the mcs folder has %v, %v, want only runs", entries, err)
	}
	if text, err := os.ReadFile(filepath.Join(data, "mcs", "runs")); err != nil || !strings.Contains(string(text), `"format": 3`) {
		t.Errorf("got %s, %v, want a format number", text, err)
	}
}

// Every server has a file in format 1 until a newer mcs-guard records a run.
func TestAFileInTheOlderFormatIsReadAndKept(t *testing.T) {
	data := t.TempDir()
	path := filepath.Join(data, "mcs", "runs")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const older = `{"format": 1, "body": {"protect": {"for": "26.3-20261220-1000", "at": "2026-12-22T04:00:00Z", "outcome": "done", "backup": "1f0c"}}}`
	if err := os.WriteFile(path, []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	protect := wire.Run{For: "26.3-20261220-1000", At: night, Outcome: wire.OutcomeDone, Backup: "1f0c"}
	want := map[wire.RunKind]wire.Run{wire.RunProtect: protect}
	if last, err := In(data).Last(); err != nil || !reflect.DeepEqual(last, want) {
		t.Fatalf("got %+v, %v, want %+v", last, err, want)
	}
	backup := wire.Run{At: night.Add(time.Hour), Outcome: wire.OutcomeRefused, Failure: wire.FailureNoWorld}
	if err := In(data).Record(wire.RunBackup, backup); err != nil {
		t.Fatal(err)
	}
	want[wire.RunBackup] = backup
	if last, err := In(data).Last(); err != nil || !reflect.DeepEqual(last, want) {
		t.Errorf("got %+v, %v, want %+v", last, err, want)
	}
}

// terrain is the record after a good terrain backup.
func terrain() backup.TerrainRecord {
	return backup.TerrainRecord{
		LastRun: &wire.Run{At: night, Outcome: wire.OutcomeDone, Backup: "0e11"},
		Good:    &backup.GoodTerrain{RunAt: night, Backup: "0e11", MadeAt: night},
	}
}

func TestEachWriterKeepsWhatTheOtherWrote(t *testing.T) {
	kept := In(t.TempDir())
	protect := wire.Run{For: "26.3-20261220-1000", At: night, Outcome: wire.OutcomeDone, Backup: "1f0c"}
	nightly := wire.Run{At: night.Add(time.Hour), Outcome: wire.OutcomeDone, Backup: "2e3d"}
	if err := kept.Record(wire.RunProtect, protect); err != nil {
		t.Fatal(err)
	}
	if got, err := kept.Terrain(); err != nil || got != (backup.TerrainRecord{}) {
		t.Fatalf("before a terrain run: got %+v, %v, want none", got, err)
	}
	if err := kept.RecordTerrain(terrain()); err != nil {
		t.Fatal(err)
	}
	if err := kept.Record(wire.RunBackup, nightly); err != nil {
		t.Fatal(err)
	}
	if got, err := kept.Terrain(); err != nil || !reflect.DeepEqual(got, terrain()) {
		t.Errorf("got %+v, %v, want %+v", got, err, terrain())
	}
	// Last is the runs alone, with no terrain among them.
	want := map[wire.RunKind]wire.Run{wire.RunProtect: protect, wire.RunBackup: nightly}
	if last, err := kept.Last(); err != nil || !reflect.DeepEqual(last, want) {
		t.Errorf("got %+v, %v, want %+v", last, err, want)
	}
}

func TestAFileInFormat2KeepsItsRunsWhenATerrainRunIsRecorded(t *testing.T) {
	data := t.TempDir()
	path := filepath.Join(data, "mcs", "runs")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const older = `{"format": 2, "body": {"backup": {"at": "2026-12-22T04:00:00Z", "outcome": "done", "backup": "1f0c"}}}`
	if err := os.WriteFile(path, []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := In(data).Terrain(); err != nil || got != (backup.TerrainRecord{}) {
		t.Fatalf("got %+v, %v, want no terrain record", got, err)
	}
	if err := In(data).RecordTerrain(terrain()); err != nil {
		t.Fatal(err)
	}
	want := map[wire.RunKind]wire.Run{wire.RunBackup: {At: night, Outcome: wire.OutcomeDone, Backup: "1f0c"}}
	if last, err := In(data).Last(); err != nil || !reflect.DeepEqual(last, want) {
		t.Errorf("got %+v, %v, want %+v", last, err, want)
	}
}

func TestAFileThatCannotBeReadIsLeftAsItIs(t *testing.T) {
	for name, text := range map[string]string{
		"from a newer mcs-guard": `{"format": 4, "body": {}}`,
		"damaged":                `{"format`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "mcs", "runs")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			kept := In(filepath.Dir(filepath.Dir(path)))
			for writer, err := range map[string]error{
				"Record":        kept.Record(wire.RunBackup, wire.Run{At: night, Outcome: wire.OutcomeDone}),
				"RecordTerrain": kept.RecordTerrain(terrain()),
			} {
				if err == nil || !strings.Contains(err.Error(), path) {
					t.Errorf("%s: got %v, want an error that names the file", writer, err)
				}
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != text {
				t.Errorf("the file now has %q, %v", got, err)
			}
		})
	}
}
