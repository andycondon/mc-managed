package status

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/exchangefile"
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
}

func (d *deadlines) check(ctx context.Context) {
	d.t.Helper()
	d.calls++
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 20*time.Second {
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
	if _, err := Backups(context.Background(), store, "ab12"); err != nil {
		t.Fatal(err)
	}
	if store.calls != 2 {
		t.Errorf("the store was called %d times, want 2", store.calls)
	}
}
