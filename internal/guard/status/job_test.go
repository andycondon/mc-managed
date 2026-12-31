package status

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/exchangefile"
	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/backup/backuptest"
	"github.com/andycondon/mc-managed/internal/guard/exchange"
	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

const storeFolder = "/backups/store"

// job is a status job where everything can be read: the game is down, and the store has
// no backups. said takes what the job says.
type job struct {
	Job
	world           *backuptest.World
	store           *backuptest.Store
	data, exchanged string // the folders of the runs' record and of the exchange
	said            []string
}

func newJob(t *testing.T) *job {
	t.Helper()
	j := &job{
		world:     &backuptest.World{Stop: wire.StopClean, SavedBy: wire.GameVersion{Name: "1.21.11", DataVersion: 4671}},
		store:     &backuptest.Store{StoreID: "ab12"},
		data:      t.TempDir(),
		exchanged: t.TempDir(),
	}
	j.Job = Job{
		At:          noon,
		Held:        func() (bool, error) { return false, nil },
		Ping:        func(context.Context) error { return nil },
		World:       j.world,
		Store:       j.store,
		StoreID:     "ab12",
		StoreFolder: storeFolder,
		Runs:        runs.In(j.data),
		FreeDisk:    func(string) (int64, error) { return 1000, nil },
		Exchange:    exchange.In(j.exchanged),
		Limits:      limits,
		Say:         func(line string) { j.said = append(j.said, line) },
	}
	return j
}

func (j *job) reportFile() string { return filepath.Join(j.exchanged, exchangefile.Status) }

// run runs the job, which has to succeed, and returns the report it left.
func (j *job) run(t *testing.T) wire.Status {
	t.Helper()
	if err := j.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(j.reportFile())
	if err != nil {
		t.Fatal(err)
	}
	var s wire.Status
	if err := versioned.Decode(data, wire.StatusFormat, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func warns(s wire.Status, warning wire.Warning) bool { return slices.Contains(s.Warnings, warning) }

func TestAReportCallsTheseUnknown(t *testing.T) {
	for name, tt := range map[string]struct {
		given func(*job)
		check func(wire.Status) bool
		says  string
	}{
		"the world's version": {
			given: func(j *job) { j.world.SavedBy = wire.GameVersion{} },
			check: func(s wire.Status) bool { return s.World.Version == nil },
			says:  "The world's version isn't known: its level.dat is damaged.",
		},
		"the store": {
			given: func(j *job) { j.store.StoreID = "" },
			check: func(s wire.Status) bool {
				return warns(s, wire.Warning{ID: wire.WarningStoreMissing, Text: "the backup store is missing"})
			},
			says: "The backups aren't known: the store is missing.",
		},
		"a silent game": {
			given: func(j *job) {
				j.Held = func() (bool, error) { return true, nil }
				j.Ping = func(context.Context) error { return errors.New("it gave no answer") }
			},
			check: func(s wire.Status) bool { return s.Game == wire.GameSilent },
			says:  "The game holds its world's lock, but it gave no answer.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			j := newJob(t)
			tt.given(j)
			if got := j.run(t); !got.At.Equal(noon) || !tt.check(got) {
				t.Errorf("got %+v", got)
			}
			if want := []string{tt.says}; !slices.Equal(j.said, want) {
				t.Errorf("said %q, want %q", j.said, want)
			}
		})
	}
}

type noLastStop struct {
	World
	err error
}

func (w noLastStop) LastStop() (wire.StopKind, error) { return "", w.err }

func TestNoReportIsMadeWithoutTheseFacts(t *testing.T) {
	broken := errors.New("it can't be read")
	for name, given := range map[string]func(*testing.T, *job){
		"the record of the last runs": func(t *testing.T, j *job) {
			write(t, filepath.Join(j.data, "mcs", "runs"), `{"format": 99}`)
		},
		"the record of the offsite copy": func(t *testing.T, j *job) {
			write(t, filepath.Join(j.exchanged, exchangefile.Copied), `{"format": 99}`)
		},
		"the world's lock": func(_ *testing.T, j *job) { j.Held = func() (bool, error) { return false, broken } },
		"the last stop":    func(_ *testing.T, j *job) { j.World = noLastStop{j.world, broken} },
		"the free disk": func(t *testing.T, j *job) {
			j.FreeDisk = func(folder string) (int64, error) {
				if folder != storeFolder {
					t.Errorf("asked for the free disk of %s too", folder)
				}
				return 0, broken
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			j := newJob(t)
			given(t, j)
			write(t, j.reportFile(), "the earlier report")
			// The records' own errors name the file.
			want := map[string]string{
				"the record of the last runs":    filepath.Join(j.data, "mcs", "runs"),
				"the record of the offsite copy": filepath.Join(j.exchanged, exchangefile.Copied),
			}[name]
			err := j.Run(context.Background())
			if want == "" && !errors.Is(err, broken) || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Errorf("got %v, want the error of %s", err, name)
			}
			if got, err := os.ReadFile(j.reportFile()); err != nil || string(got) != "the earlier report" {
				t.Errorf("the report is now %q, %v", got, err)
			}
		})
	}
}

func TestAMissingStoreStillGetsAReport(t *testing.T) {
	j := newJob(t)
	j.store.StoreID = ""
	j.FreeDisk = func(folder string) (int64, error) {
		switch folder {
		case storeFolder:
			return 0, fmt.Errorf("the free disk can't be read: %w", fs.ErrNotExist)
		case filepath.Dir(storeFolder):
			return 2000, nil
		}
		return 0, errors.New("another folder")
	}
	if got := j.run(t); got.FreeDisk != 2000 {
		t.Errorf("got %d free, want that of the folder above the store", got.FreeDisk)
	}
}

// deadlines is a store that fails the test when a call may take longer than the status
// job has for the store.
type deadlines struct {
	t *testing.T
	*backuptest.Store
	calls int
	last  time.Time // the deadline of the last call
}

func (d *deadlines) check(ctx context.Context) {
	d.t.Helper()
	d.calls++
	deadline, ok := ctx.Deadline()
	d.last = deadline
	if !ok || time.Until(deadline) > 20*time.Second {
		d.t.Error("a call to the store should have to end within 20s")
	}
}

func (d *deadlines) ID(ctx context.Context) (string, error) {
	d.check(ctx)
	return d.Store.ID(ctx)
}

func (d *deadlines) Snapshots(ctx context.Context) ([]wire.Snapshot, error) {
	d.check(ctx)
	return d.Store.Snapshots(ctx)
}

func TestBackupsGivesTheStoreADeadline(t *testing.T) {
	store := &deadlines{t: t, Store: &backuptest.Store{StoreID: "ab12"}}
	if _, err := Backups(context.Background(), store, "ab12", backup.WorldStoreSetting); err != nil {
		t.Fatal(err)
	}
	if store.calls != 2 {
		t.Errorf("the store was called %d times, want 2", store.calls)
	}
}

// terrain gives j a terrain store that holds one backup, two days old.
func (j *job) terrain() *backuptest.Store {
	store := &backuptest.Store{StoreID: "cd34", Backups: []wire.Snapshot{{ID: "7e44a111", Time: ago(2 * day)}}}
	j.Terrain = &TerrainJob{Store: store, StoreID: "cd34"}
	return store
}

func TestTheJobReadsTheTerrain(t *testing.T) {
	j := newJob(t)
	j.terrain()
	run := wire.Run{At: ago(day), Outcome: wire.OutcomeFailed, Failure: wire.FailureOther}
	if err := runs.In(j.data).RecordTerrain(backup.TerrainRecord{LastRun: &run}); err != nil {
		t.Fatal(err)
	}
	copied := wire.Copied{At: ago(time.Hour), BackupAt: ago(3 * day)}
	data, err := versioned.Encode(wire.CopiedFormat, copied)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(j.exchanged, exchangefile.TerrainCopied), string(data))

	s := j.run(t)
	if want := (&wire.Terrain{LastRun: &run, Copy: &copied}); !reflect.DeepEqual(s.Terrain, want) {
		t.Errorf("got the terrain %+v, want %+v", s.Terrain, want)
	}
	if !warns(s, wire.Warning{ID: wire.WarningTerrainFailed, Text: "the last terrain backup failed: its log says why"}) {
		t.Errorf("got the warnings %q", s.Warnings)
	}
	if warns(s, wire.Warning{ID: wire.WarningTerrainOld, Text: "there is no terrain backup"}) {
		t.Errorf("the terrain's store wasn't read: got %q", s.Warnings)
	}
}

func TestATerrainCopyThatCannotBeReadStillGetsAReport(t *testing.T) {
	j := newJob(t)
	j.terrain()
	write(t, filepath.Join(j.exchanged, exchangefile.TerrainCopied), "{")
	s := j.run(t)
	if s.Terrain == nil || s.Terrain.Copy != nil || len(j.said) != 1 || !strings.HasPrefix(j.said[0], "The terrain's offsite copy isn't known: ") {
		t.Errorf("got the terrain %+v and the lines %q", s.Terrain, j.said)
	}
}

func TestATerrainStoreThatIsMissingIsSaidAndWarnedOf(t *testing.T) {
	j := newJob(t)
	j.terrain().StoreID = ""
	s := j.run(t)
	if !warns(s, wire.Warning{ID: wire.WarningTerrainStoreMissing, Text: "the terrain store is missing"}) {
		t.Errorf("got the warnings %q", s.Warnings)
	}
	if len(j.said) != 1 || !strings.HasPrefix(j.said[0], "The terrain's backups aren't known: ") {
		t.Errorf("got the lines %q", j.said)
	}
}

func TestATerrainStoreWithAnotherIDIsSaidWithTheTerrainsSetting(t *testing.T) {
	j := newJob(t)
	j.terrain().StoreID = "9e04"
	j.run(t)
	want := "The terrain's backups aren't known: the store isn't the expected one: its ID is 9e04, and MCS_TERRAIN_STORE_ID, which the terrain job's MCS_STORE_ID repeats, is cd34. "
	if len(j.said) != 1 || !strings.HasPrefix(j.said[0], want) {
		t.Errorf("got the lines %q, want one that starts %q", j.said, want)
	}
}

func TestBothStoresAreReadWithinTheOneLimit(t *testing.T) {
	j := newJob(t)
	of := &deadlines{t: t, Store: j.store}
	ofTerrain := &deadlines{t: t, Store: j.terrain()}
	j.Store, j.Terrain.Store = of, ofTerrain
	j.run(t)
	if of.calls != 2 || ofTerrain.calls != 2 {
		t.Fatalf("the stores were called %d and %d times, want 2 each", of.calls, ofTerrain.calls)
	}
	if !of.last.Equal(ofTerrain.last) {
		t.Errorf("the terrain's store had until %v, the world's until %v", ofTerrain.last, of.last)
	}
}

// stuck is a store that answers nothing until its time is up.
type stuck struct{ *backuptest.Store }

func (stuck) ID(ctx context.Context) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

func TestATerrainStoreThatThereIsNoTimeForCountsAsNotAsked(t *testing.T) {
	j := newJob(t)
	j.Terrain = &TerrainJob{Store: stuck{j.terrain()}, StoreID: "cd34"}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := j.Run(ctx); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(j.reportFile())
	if err != nil {
		t.Fatal(err)
	}
	var s wire.Status
	if err := versioned.Decode(data, wire.StatusFormat, &s); err != nil {
		t.Fatal(err)
	}
	for _, w := range s.Warnings {
		if w.ID == wire.WarningTerrainStoreMissing {
			t.Errorf("got the warning %q", w)
		}
	}
	want := "The terrain's backups aren't known: there was no time left to read its store."
	if !slices.Contains(j.said, want) {
		t.Errorf("got the lines %q, want %q", j.said, want)
	}
}
