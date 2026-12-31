package backup_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/wire"
)

var (
	monthBefore = time.Date(2026, 11, 22, 4, 0, 0, 0, time.UTC)
	thisMonth   = time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	listed      = time.Date(2026, 12, 22, 4, 5, 0, 0, time.UTC)
)

// recorded is the record after a good run a month before thisMonth.
func recorded() backup.TerrainRecord {
	return backup.TerrainRecord{
		LastRun: &wire.Run{At: monthBefore, Outcome: wire.OutcomeDone, Backup: "01d0"},
		Good:    &backup.GoodTerrain{RunAt: monthBefore, Backup: "01d0", MadeAt: monthBefore},
	}
}

func TestTheRecordOfTheTerrainBackupAfterARun(t *testing.T) {
	odd := errors.New("restic: exit 1")
	refused := &backup.Problem{Failure: wire.FailureNoTerrain, Err: errors.New("no terrain files")}
	good := func(id string, made time.Time) *backup.GoodTerrain {
		return &backup.GoodTerrain{RunAt: thisMonth, Backup: id, MadeAt: made}
	}
	done := func(id string) wire.Run { return wire.Run{At: thisMonth, Outcome: wire.OutcomeDone, Backup: id} }
	for name, tt := range map[string]struct {
		saved backup.Saved
		err   error
		run   wire.Run
		good  *backup.GoodTerrain
	}{
		"new": {backup.Saved{ID: "1f0c", New: true, MadeAt: listed}, nil,
			done("1f0c"), good("1f0c", listed)},
		"new, its time not known": {backup.Saved{ID: "1f0c", New: true}, nil,
			done("1f0c"), good("1f0c", thisMonth)},
		"unchanged": {backup.Saved{ID: "01d0", MadeAt: listed}, nil,
			done("01d0"), good("01d0", listed)},
		"unchanged, its time on record": {backup.Saved{ID: "01d0"}, nil,
			done("01d0"), good("01d0", monthBefore)},
		"unchanged, another backup on record": {backup.Saved{ID: "1f0c"}, nil,
			done("1f0c"), good("1f0c", thisMonth)},
		"refused": {backup.Saved{}, refused,
			wire.Run{At: thisMonth, Outcome: wire.OutcomeRefused, Failure: wire.FailureNoTerrain}, recorded().Good},
		"damaged": {backup.Saved{ID: "1f0c", New: true}, fmt.Errorf("%w: exit 1", backup.ErrDamaged),
			wire.Run{At: thisMonth, Outcome: wire.OutcomeFailed, Failure: wire.FailureDamaged, Backup: "1f0c"}, recorded().Good},
		"failed with nothing saved": {backup.Saved{}, odd,
			wire.Run{At: thisMonth, Outcome: wire.OutcomeFailed, Failure: wire.FailureOther}, recorded().Good},
		"failed after the save": {backup.Saved{ID: "1f0c", New: true, MadeAt: listed}, odd,
			wire.Run{At: thisMonth, Outcome: wire.OutcomeFailed, Failure: wire.FailureOther, Backup: "1f0c"}, good("1f0c", listed)},
	} {
		t.Run(name, func(t *testing.T) {
			want := backup.TerrainRecord{LastRun: &tt.run, Good: tt.good}
			if got := recorded().After(thisMonth, tt.saved, tt.err); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v and %+v, want %+v and %+v", got.LastRun, got.Good, want.LastRun, want.Good)
			}
		})
	}
}

// unkept is a record that can be read and not written.
type unkept struct{ err error }

func (unkept) Terrain() (backup.TerrainRecord, error)     { return backup.TerrainRecord{}, nil }
func (u unkept) RecordTerrain(backup.TerrainRecord) error { return u.err }

func TestATerrainRunIsRecorded(t *testing.T) {
	odd := errors.New("restic: exit 1")
	kept := runs.In(t.TempDir())
	if err := backup.RecordTerrain(kept, monthBefore, backup.Saved{ID: "01d0", New: true}, nil); err != nil {
		t.Fatal(err)
	}
	if err := backup.RecordTerrain(kept, thisMonth, backup.Saved{}, odd); !errors.Is(err, odd) || err.Error() != odd.Error() {
		t.Errorf("got %v, want the run's error alone", err)
	}
	want := recorded()
	want.LastRun = &wire.Run{At: thisMonth, Outcome: wire.OutcomeFailed, Failure: wire.FailureOther}
	if got, err := kept.Terrain(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
}

func TestATerrainRunThatCannotBeRecordedSaysSo(t *testing.T) {
	odd, full := errors.New("restic: exit 1"), errors.New("no space left")
	err := backup.RecordTerrain(unkept{full}, thisMonth, backup.Saved{}, odd)
	if !errors.Is(err, odd) || !errors.Is(err, full) {
		t.Errorf("got %v, want both errors", err)
	}
	if err := backup.RecordTerrain(unkept{full}, thisMonth, backup.Saved{ID: "1f0c"}, nil); !errors.Is(err, full) {
		t.Errorf("got %v, want why it couldn't be recorded", err)
	}
}
