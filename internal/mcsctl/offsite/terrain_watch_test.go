package offsite_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite/offsitetest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// terrainJob is a fake offsite.TerrainJob, of a job for the terrain unless it is gone.
type terrainJob struct {
	gone bool
	err  error
}

func (j *terrainJob) TerrainStore(context.Context) (offsite.TerrainStore, bool, error) {
	return offsite.TerrainStore{Folder: "/srv/terrain", ID: hostID}, !j.gone, j.err
}

// terrainWatch is a watch over a terrainCopy that has a newer backup to copy.
type terrainWatch struct {
	*terrainCopy
	job    terrainJob
	failed offsitetest.FailedCopies
	warned []string
	watch  offsite.TerrainWatch
}

func newTerrainWatch(kept *offsite.FailedCopy) *terrainWatch {
	w := &terrainWatch{terrainCopy: newTerrainCopy("t1"), failed: offsitetest.FailedCopies{Kept: kept}}
	stores := w.run.Stores
	w.run.Stores, w.run.From, w.run.Server = offsite.Stores{}, offsite.TerrainStore{}, &wire.Terrain{}
	w.watch = offsite.TerrainWatch{
		Job: &w.job,
		StoresAt: func(folder string) offsite.Stores {
			if folder != "/srv/terrain" {
				panic("the stores were asked for with the folder " + folder)
			}
			return stores
		},
		Failed: &w.failed,
		Warn:   func(text string) { w.warned = append(w.warned, text) },
		Run:    w.run,
	}
	return w
}

const terrainFailed = "the offsite copy of the terrain failed: "

// earlier is a failure of an earlier run.
func earlier() *offsite.FailedCopy {
	return &offsite.FailedCopy{At: offsitetest.Night(21), Why: terrainFailed + "the cloud refused it"}
}

func TestTheFakeFailedCopiesKeepTheContract(t *testing.T) {
	offsitetest.TestFailedCopies(t, func(*testing.T) offsite.FailedCopies { return &offsitetest.FailedCopies{} })
}

func TestAFailedTerrainCopyIsKeptUntilARunIsWell(t *testing.T) {
	w := newTerrainWatch(earlier())
	w.away.CopyErr = errors.New("the cloud\nrefused it")
	err := w.watch.Do(t.Context())
	if err == nil {
		t.Fatal("got no error")
	}
	want := &offsite.FailedCopy{At: copiedAt, Why: strings.ReplaceAll(err.Error(), "\n", " ")}
	if !reflect.DeepEqual(w.failed.Kept, want) || !strings.HasPrefix(want.Why, terrainFailed+"the cloud refused it. ") {
		t.Errorf("kept %+v, want %+v", w.failed.Kept, want)
	}

	w.away.CopyErr = nil
	if err := w.watch.Do(t.Context()); err != nil || w.failed.Kept != nil || w.warned != nil {
		t.Errorf("a good run: got %v, kept %+v and warned %q, want nothing", err, w.failed.Kept, w.warned)
	}
	if ids := w.offsiteIDs(); !slices.Equal(ids, []string{"copy-of-t2"}) {
		t.Errorf("the offsite store has %q, want only the new backup", ids)
	}
}

func TestATerrainRunThatWaitsLeavesTheFailedCopyAsItIs(t *testing.T) {
	for name, busy := range map[string]func(*terrainWatch){
		"the host's store is in use": func(w *terrainWatch) { w.host.Busy = true },
		"at the removal":             func(w *terrainWatch) { w.away.RemoveErr = offsite.ErrInUse },
		"at the removal, and the date can't be left": func(w *terrainWatch) {
			w.away.RemoveErr, w.server.TerrainErr = offsite.ErrInUse, errors.New("it is off")
		},
	} {
		for _, kept := range []*offsite.FailedCopy{nil, earlier()} {
			w := newTerrainWatch(kept)
			busy(w)
			err := w.watch.Do(t.Context())
			if notLeft := errors.As(err, new(*offsite.DateNotLeft)); (err != nil) != (w.server.TerrainErr != nil) || err != nil && !notLeft {
				t.Errorf("%s: got %v", name, err)
			}
			if !reflect.DeepEqual(w.failed.Kept, kept) {
				t.Errorf("%s: kept %+v, want %+v still", name, w.failed.Kept, kept)
			}
		}
	}
}

func TestAGoodTerrainCopyWhoseDateCantBeLeftEndsTheFailure(t *testing.T) {
	w := newTerrainWatch(earlier())
	w.server.TerrainErr = errors.New("it is off")
	if err := w.watch.Do(t.Context()); !errors.As(err, new(*offsite.DateNotLeft)) || w.failed.Kept != nil {
		t.Errorf("got %v, and kept %+v, want that the date wasn't left, and nothing kept", err, w.failed.Kept)
	}
}

func TestATerrainCopyThatCantStartFailsUntilTheJobIsGone(t *testing.T) {
	why := errors.New("it isn't set")
	for name, broken := range map[string]func(*terrainWatch){
		"the infra repo can't say": func(w *terrainWatch) { w.job.err = why },
		"the settings won't do":    func(w *terrainWatch) { w.watch.Unset = why },
	} {
		w := newTerrainWatch(nil)
		broken(w)
		err := w.watch.Do(t.Context())
		want := &offsite.FailedCopy{At: copiedAt, Why: terrainFailed + "it isn't set"}
		if !errors.Is(err, why) || !reflect.DeepEqual(w.failed.Kept, want) {
			t.Errorf("%s: got %v, and kept %+v, want %+v", name, err, w.failed.Kept, want)
		}

		w.job = terrainJob{gone: true}
		if err := w.watch.Do(t.Context()); err != nil || w.failed.Kept != nil {
			t.Errorf("%s: without the job: got %v, and kept %+v, want nothing", name, err, w.failed.Kept)
		}
		if w.away.Calls != nil || w.said != nil {
			t.Errorf("%s: the offsite store had the calls %q, and it said %q, want none", name, w.away.Calls, w.said)
		}
	}
}

func TestAFailedTerrainCopyThatCantBeKeptOrForgottenIsOnlyWarnedOf(t *testing.T) {
	inTheWay, full := errors.New("a folder is in the way"), errors.New("the disk is full")

	w := newTerrainWatch(nil)
	w.away.CopyErr, w.failed.KeepErr = full, inTheWay
	err := w.watch.Do(t.Context())
	if want := []string{"the failed offsite copy of the terrain wasn't kept for mcsctl status: a folder is in the way"}; !errors.Is(err, full) || errors.Is(err, inTheWay) || !slices.Equal(w.warned, want) {
		t.Errorf("a failed run: got %v and the warnings %q, want why the copy failed and %q", err, w.warned, want)
	}

	w = newTerrainWatch(earlier())
	w.failed.ForgetErr = inTheWay
	err = w.watch.Do(t.Context())
	if want := []string{"the failed offsite copy of the terrain is over, but its record couldn't be removed: a folder is in the way"}; err != nil || !slices.Equal(w.warned, want) {
		t.Errorf("a good run: got %v and the warnings %q, want %q", err, w.warned, want)
	}
}

// With nothing to copy and the date on the server, only an earlier failure has the
// offsite store checked. One that can't be read may be of damage.
func TestAnEarlierFailureHasTheTerrainsOffsiteStoreChecked(t *testing.T) {
	for name, tt := range map[string]struct {
		failed offsitetest.FailedCopies
		calls  []string
	}{
		"none":                   {offsitetest.FailedCopies{}, []string{"prune"}},
		"one":                    {offsitetest.FailedCopies{Kept: earlier()}, []string{"check", "prune"}},
		"one that can't be read": {offsitetest.FailedCopies{LastErr: errors.New("it is no record")}, []string{"check", "prune"}},
	} {
		w := newTerrainWatch(nil)
		w.failed = tt.failed
		w.away.All = offsitetest.TerrainBackups()[1:]
		w.watch.Run.Server = &wire.Terrain{Copy: &wire.Copied{BackupAt: offsitetest.Night(22)}}
		if err := w.watch.Do(t.Context()); err != nil || !slices.Equal(w.away.Calls, tt.calls) {
			t.Errorf("%s: got %v and the calls %q, want %q", name, err, w.away.Calls, tt.calls)
		}
	}
}
