//go:build slow

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/run"
)

// terrainNames are the terrain files of a world with terrain in two dimensions, one of
// them with a log that isn't written into it yet.
var terrainNames = []string{"data/DistantHorizons.sqlite", "data/DistantHorizons.sqlite-wal", "DIM-1/data/DistantHorizons.sqlite"}

// noise returns size bytes that don't compress.
func noise(t *testing.T, size int) string {
	t.Helper()
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// newTerrain puts new terrain in out's world, and returns what a backup of it holds, as
// contentsOf reads it once restored.
func newTerrain(t *testing.T, out outside) map[string]string {
	t.Helper()
	held := map[string]string{"./": "", "data/": "", "DIM-1/": "", "DIM-1/data/": ""}
	for _, name := range terrainNames {
		held[name] = noise(t, 2<<20)
		worldtest.Write(t, held[name], out.data, "worlds", "main", filepath.FromSlash(name))
	}
	return held
}

// terrainStore is out beside a real terrain store, and the restic that runs on it.
func terrainStore(t *testing.T, out outside) (outside, func(args ...string) string) {
	t.Helper()
	out.store = t.TempDir()
	restic := realStore(t, &out, out.store)
	return out, restic
}

// real is a backup as restic lists it.
type real struct {
	ID   string    `json:"id"`
	Time time.Time `json:"time"`
	Tags []string  `json:"tags"`
}

// backups returns the backups in restic's store.
func backups(t *testing.T, restic func(args ...string) string) []real {
	t.Helper()
	var all []real
	if err := json.Unmarshal([]byte(restic("snapshots")), &all); err != nil {
		t.Fatal(err)
	}
	return all
}

// restoredFrom returns what restoring the backup with this ID gives.
func restoredFrom(t *testing.T, restic func(args ...string) string, id string) map[string]string {
	t.Helper()
	folder := t.TempDir()
	restic("restore", "--target="+folder, id)
	return contentsOf(t, folder)
}

// onlyBackup runs a good terrain backup and returns the ID of the one backup that is
// then in the store.
func onlyBackup(t *testing.T, out outside, restic func(args ...string) string) string {
	t.Helper()
	code, stdout, stderr := backUpTerrain(out)
	if code != 0 || !strings.HasPrefix(stdout, "The terrain is backed up, in backup ") {
		t.Fatalf("a terrain backup: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	all := backups(t, restic)
	if len(all) != 1 || !strings.Contains(stdout, all[0].ID) {
		t.Fatalf("the store holds %v, want only the backup that %q names", all, stdout)
	}
	return all[0].ID
}

// sizeOf returns how many bytes the finished files in folder take. It leaves out those
// with -tmp- in their name, which restic is still writing, at their full size from the
// start: one stays when restic is killed, and no prune removes it.
func sizeOf(t *testing.T, folder string) (size int64) {
	t.Helper()
	err := filepath.WalkDir(folder, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.Contains(entry.Name(), "-tmp-") {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		size += info.Size()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return size
}

// terrainServer is a stopped server whose world has terrain and more, and whose
// settings leave one terrain file out of the backups of the world.
func terrainServer(t *testing.T, settings map[string]string) (outside, map[string]string) {
	t.Helper()
	env := map[string]string{"MCS_SKIP_PATHS": "worlds/main/data/DistantHorizons.sqlite"}
	maps.Copy(env, settings)
	out := stopped(t, run.Exec{}, env)
	worldtest.Write(t, "land", out.data, "worlds", "main", "region", "r.0.0.mca")
	worldtest.Write(t, "raids", out.data, "worlds", "main", "data", "raids.dat")
	return out, newTerrain(t, out)
}

func TestTheFirstTerrainBackupHoldsOnlyTheTerrain(t *testing.T) {
	t.Parallel()
	server, held := terrainServer(t, nil)
	out, restic := terrainStore(t, server)
	id := onlyBackup(t, out, restic)
	if got := restoredFrom(t, restic, id); !maps.Equal(got, held) {
		t.Errorf("the backup holds %q, want the terrain files as they are and no other", slices.Sorted(maps.Keys(got)))
	}
}

func TestANewTerrainBackupTakesThePlaceOfTheLast(t *testing.T) {
	t.Parallel()
	server, _ := terrainServer(t, nil)
	out, restic := terrainStore(t, server)
	first := onlyBackup(t, out, restic)
	withOne := sizeOf(t, out.store)
	held := newTerrain(t, out)
	second := onlyBackup(t, out, restic)
	if second == first {
		t.Errorf("the backup is still %s, want a new one", first)
	}
	if got := restoredFrom(t, restic, second); !maps.Equal(got, held) {
		t.Errorf("the backup holds %q, want the new terrain", slices.Sorted(maps.Keys(got)))
	}
	if size := sizeOf(t, out.store); size > withOne*5/4 {
		t.Errorf("the store takes %d bytes, and took %d with one backup", size, withOne)
	}
}

// killed is run.Exec, except that restic is killed during its backup: it is given more
// to store, and killed once the store has grown by at least 10 MiB of finished files,
// counted as sizeOf counts them. Its lock is then cleared at once, or the job's check
// of the store would wait minutes for it.
type killed struct {
	run.Exec
	store string
}

func (k killed) Run(ctx context.Context, c run.Command) (run.Result, error) {
	at := slices.Index(c.Args, "backup")
	if at < 0 || slices.Contains(c.Args, "--dry-run") {
		return k.Exec.Run(ctx, c)
	}
	script := `size() { find "$0" -type f ! -name '*-tmp-*' -exec du -k {} + 2>/dev/null | awk '{ kib += $1 } END { print kib + 0 }'; }
		full=$(($(size) + 10240))
		head -c 50000000 /dev/urandom
		until [ "$(size)" -ge "$full" ]; do sleep 0.1; done
		kill -9 $PPID`
	unlock := c
	unlock.Args = append(slices.Clone(c.Args[:at]), "unlock")
	c.Args = append(slices.Clone(c.Args[:at+1]), "--stdin-from-command", "--", "sh", "-c", script, k.store)
	got, err := k.Exec.Run(ctx, c)
	if _, unlockErr := k.Exec.Run(ctx, unlock); unlockErr != nil {
		return got, unlockErr
	}
	return got, err
}

func TestAKilledTerrainBackupKeepsTheLast(t *testing.T) {
	t.Parallel()
	server, held := terrainServer(t, nil)
	out, restic := terrainStore(t, server)
	first := onlyBackup(t, out, restic)
	withOne := sizeOf(t, out.store)

	newTerrain(t, out)
	out.runner = killed{store: out.store}
	if code, _, stderr := backUpTerrain(out); code != 1 || !strings.Contains(stderr, "killed") {
		t.Fatalf("a killed backup: exit %d, stderr %q", code, stderr)
	}
	if size := sizeOf(t, out.store); size < withOne+10<<20 {
		t.Fatalf("the store takes %d bytes after %d, so restic was killed before it stored anything", size, withOne)
	}
	if got := restoredFrom(t, restic, first); !maps.Equal(got, held) {
		t.Errorf("the last backup gives %q, want all of it", slices.Sorted(maps.Keys(got)))
	}

	out.runner = run.Exec{}
	if second := onlyBackup(t, out, restic); second == first {
		t.Errorf("the backup is still %s, want a new one", first)
	}
	if size := sizeOf(t, out.store); size > withOne*5/4 {
		t.Errorf("the store takes %d bytes, and took %d with one backup", size, withOne)
	}
}

func TestATerrainBackupLeavesTheBackupsOfTheWorldAlone(t *testing.T) {
	t.Parallel()
	// kept makes a server with three nights of backups of the world, and a terrain backup
	// when asked, then runs the nightly job and returns the backups of the world that it
	// keeps, each by its day and tags.
	kept := func(withTerrain bool) (all []string) {
		out, _ := terrainServer(t, map[string]string{"MCS_KEEP_DAILY": "3", "MCS_KEEP_WEEKLY": "0", "MCS_KEEP_MONTHLY": "0"})
		restic := realStore(t, &out, out.store)
		for _, day := range []string{"01", "02", "03"} {
			worldtest.Write(t, "land on day "+day, out.data, "worlds", "main", "region", "r.0.0.mca")
			restic("backup", "--time=2026-01-"+day+" 04:00:00", ".")
		}
		if withTerrain {
			terrain, store := terrainStore(t, out)
			onlyBackup(t, terrain, store)
		}
		if code, _, stderr := backUp(out); code != 0 {
			t.Fatalf("the nightly job: exit %d, stderr %q", code, stderr)
		}
		for _, one := range backups(t, restic) {
			day := one.Time.Format(time.DateOnly)
			if one.Time.After(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)) {
				day = "tonight"
			}
			all = append(all, day+" "+strings.Join(one.Tags, ","))
		}
		slices.Sort(all)
		return all
	}
	without, with := kept(false), kept(true)
	if len(without) != 3 || !slices.Equal(with, without) {
		t.Errorf("after a terrain backup the nightly job keeps %q, and without one %q, want the same three", with, without)
	}
}
