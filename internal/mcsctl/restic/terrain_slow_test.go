//go:build slow

package restic_test

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/restic"
	"github.com/andycondon/mc-managed/internal/resticcli"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/slowtest"
)

// terrainStores returns a host's terrain store and a terrain's offsite store, both real
// and empty, and a run of the offsite copy between them.
func terrainStores(t *testing.T) (from restic.Store, to restic.Offsite, copying offsite.TerrainRun) {
	t.Helper()
	folder := t.TempDir()
	from = restic.Store{Runner: noCache{}, Location: filepath.Join(folder, "terrain")}
	to = restic.Offsite{Store: restic.Store{Runner: noCache{}, Location: filepath.Join(folder, "away")}, From: from}
	for _, at := range []string{from.Location, to.Location} {
		if err := os.CopyFS(at, os.DirFS(awayMade)); err != nil {
			t.Fatal(err)
		}
	}
	id := idOf(t, from) // both are copies of one store
	return from, to, offsite.TerrainRun{
		Stores:         offsite.Stores{Host: from, Offsite: to},
		From:           offsite.TerrainStore{ID: id},
		OffsiteID:      id,
		WorldOffsiteID: "the world's",
		HostName:       "the server",
		When:           func(at time.Time) string { return at.UTC().Format(time.DateOnly) },
		Say:            func(line string) { t.Log(line) },
	}
}

// backUpTerrain makes a terrain backup of a few files of its own in the store in folder,
// and returns the folder that has those files.
func backUpTerrain(t *testing.T, folder string, at time.Time) string {
	t.Helper()
	files := t.TempDir()
	if err := os.Mkdir(filepath.Join(files, "region"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"level.dat", filepath.Join("region", "r.0.0.mca"), filepath.Join("region", "r.0.1.mca")} {
		data := make([]byte, 1<<20)
		_, _ = rand.Read(data) // it never fails
		if err := os.WriteFile(filepath.Join(files, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Run in the folder, so that the backup has the files at its top.
	out, err := slowtest.Run(t, files, "restic", "--repo="+folder, "--insecure-no-password", "--no-cache", "backup", "--quiet", "--group-by=",
		"--tag="+resticcli.Terrain, "--time="+at.Local().Format(time.DateTime), ".")
	if err != nil {
		t.Fatalf("restic backup: %v\n%s", err, out)
	}
	return files
}

// wantOnly fails the test unless the store has one backup alone, the one made at that
// time, and every file of it restores as it is in files.
func wantOnly(t *testing.T, to restic.Offsite, at time.Time, files string) {
	t.Helper()
	there := terrain(t, to, 1)
	if len(there) != 1 || !there[0].Time.Equal(at) {
		t.Fatalf("the offsite store has %+v, want the terrain backup made at %s", there, at)
	}
	restored := t.TempDir()
	if err := runRestic(to.Location, "restore", "--quiet", there[0].ID, "--target", restored); err != nil {
		t.Fatal(err)
	}
	if got, want := contents(t, restored), contents(t, files); !reflect.DeepEqual(got, want) {
		t.Errorf("restoring gave the files %q, not as they were: %q", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
}

// contents returns what each file under folder holds, by its path there.
func contents(t *testing.T, folder string) map[string]string {
	t.Helper()
	all := map[string]string{}
	err := fs.WalkDir(os.DirFS(folder), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(filepath.Join(folder, path))
		all[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestARealTerrainCopyIsWholeAndTheOnlyOne(t *testing.T) {
	t.Parallel()
	from, to, copying := terrainStores(t)
	for _, night := range []int{1, 22} {
		at := time.Date(2026, 12, night, 12, 0, 0, 0, time.UTC)
		files := backUpTerrain(t, from.Location, at)
		if _, err := copying.Do(t.Context()); err != nil {
			t.Fatal(err)
		}
		wantOnly(t, to, at, files)
	}
}

func TestATerrainCopyThatIsCutOffKeepsTheLast(t *testing.T) {
	t.Parallel()
	from, to, copying := terrainStores(t)
	last := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	lastFiles := backUpTerrain(t, from.Location, last)
	if _, err := copying.Do(t.Context()); err != nil {
		t.Fatal(err)
	}

	// restic can't finish copying the new backup: the pack with its files is a pipe
	// that nothing is written to.
	before := contents(t, filepath.Join(from.Location, "data"))
	next := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	nextFiles := backUpTerrain(t, from.Location, next)
	var pack string
	var size int
	for path, data := range contents(t, filepath.Join(from.Location, "data")) {
		if _, old := before[path]; !old && len(data) > size {
			pack, size = filepath.Join(from.Location, "data", path), len(data)
		}
	}
	aside := filepath.Join(t.TempDir(), "pack")
	if err := os.Rename(pack, aside); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(pack, 0o600); err != nil {
		t.Fatal(err)
	}
	cut := copying
	away := to
	away.Runner = killedReading{pipe: pack}
	cut.Stores.Offsite = away
	if _, err := cut.Do(t.Context()); err == nil || !strings.Contains(err.Error(), errKilled.Error()) {
		t.Fatalf("got %v, want that restic was killed", err)
	}
	wantOnly(t, to, last, lastFiles)

	if err := os.Rename(aside, pack); err != nil {
		t.Fatal(err)
	}
	if _, err := copying.Do(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantOnly(t, to, next, nextFiles)
}

var errKilled = errors.New("restic was killed while it copied")

// killedReading runs programs as noCache does, but kills a copy once it has opened the
// pipe to read from it, which leaves no time to tidy up.
type killedReading struct {
	noCache
	pipe string
}

func (k killedReading) Run(ctx context.Context, c run.Command) (run.Result, error) {
	if !slices.Contains(c.Args, "copy") {
		return k.noCache.Run(ctx, c)
	}
	cmd := exec.CommandContext(ctx, c.Name, append([]string{"--no-cache"}, c.Args...)...)
	if err := cmd.Start(); err != nil {
		return run.Result{}, err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	opened := make(chan *os.File, 1)
	go func() {
		held, _ := os.OpenFile(k.pipe, os.O_WRONLY, 0) // waits until restic opens it
		opened <- held
	}()
	select {
	case held := <-opened:
		defer held.Close()
		if err := cmd.Process.Kill(); err != nil {
			return run.Result{}, err
		}
		<-ended
		return run.Result{}, errKilled
	case err := <-ended:
		// Open the other end, so that the wait to write ends.
		if read, openErr := os.OpenFile(k.pipe, os.O_RDONLY|syscall.O_NONBLOCK, 0); openErr == nil {
			defer read.Close()
			(<-opened).Close()
		}
		return run.Result{}, errors.Join(errors.New("restic ended before it read the pipe"), err)
	}
}
