//go:build slow

package main

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/slowtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// contentsOf returns every path in folder, from folder, with what each file holds.
func contentsOf(t *testing.T, folder string) map[string]string {
	t.Helper()
	all := map[string]string{}
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		from, err := filepath.Rel(folder, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			all[from+"/"] = ""
			return nil
		}
		text, err := os.ReadFile(path)
		all[from] = string(text)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestRestoreGivesBackWhatWasBackedUp(t *testing.T) {
	t.Parallel()
	out := stopped(t, run.Exec{}, nil)
	level := filepath.Join(out.data, "worlds", "main")
	lock := filepath.Join(level, "session.lock")
	mixed := make([]byte, 300_000)
	for i := range mixed {
		mixed[i] = byte(i*7 + i>>8)
	}
	worldtest.Write(t, "☃", lock)
	worldtest.Write(t, "a region", level, "region", "r.0.0.mca")
	worldtest.Write(t, "", level, "empty")
	worldtest.Write(t, string(mixed), level, "mixed")
	worldtest.Write(t, "a sign", level, "the café sign")
	noted := contentsOf(t, level)

	realStore(t, &out, out.store)

	if code, stdout, stderr := backUp(out); code != 0 {
		t.Fatalf("backup: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	last, err := runs.In(out.data).Last()
	if err != nil {
		t.Fatal(err)
	}
	id := last[wire.RunBackup].Backup
	if len(id) < 8 {
		t.Fatalf("the backup's ID is %q", id)
	}

	worldtest.Write(t, "a later world", level, "level.dat")
	stop := slowtest.Play(t, lock)
	defer stop()
	kept := []string{level, filepath.Join(out.data, "mcs"), out.store}
	before := filesIn(t, kept...)

	if code, stdout, stderr := restoreBackup(out, id[:8]); code != 0 || !strings.Contains(stdout, "main-restored-"+id[:8]) || stderr != "" {
		t.Fatalf("restore: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	restoredTo := filepath.Join(out.data, "worlds", "main-restored-"+id[:8])
	if got := contentsOf(t, restoredTo); !maps.Equal(got, noted) {
		for path := range maps.Keys(noted) {
			if text, ok := got[path]; !ok || text != noted[path] {
				t.Errorf("%s is missing or differs", path)
			}
		}
		for path := range maps.Keys(got) {
			if _, ok := noted[path]; !ok {
				t.Errorf("%s wasn't backed up", path)
			}
		}
	}
	after := filesIn(t, kept...)
	// Restic takes and drops its lock, which changes the time of this folder.
	locks := filepath.Join(out.store, "locks")
	delete(before, locks)
	delete(after, locks)
	if !maps.Equal(after, before) {
		for path := range maps.Keys(after) {
			if after[path] != before[path] {
				t.Errorf("the restore changed %s", path)
			}
		}
		t.Errorf("the restore changed the world, the mcs folder or the store: %d paths, was %d", len(after), len(before))
	}
}

// restoredBeside restores the backup with this ID from out's store, and returns the
// folder beside the world that the output names.
func restoredBeside(t *testing.T, out outside, id string) string {
	t.Helper()
	name := "main-restored-" + id[:8]
	if code, stdout, stderr := restoreBackup(out, id); code != 0 || !strings.Contains(stdout, name) || stderr != "" {
		t.Fatalf("restore: exit %d, stdout %q, stderr %q, want the folder %s named", code, stdout, stderr, name)
	}
	return filepath.Join(out.data, "worlds", name)
}

func TestATerrainBackupIsRestoredBesideTheWorld(t *testing.T) {
	t.Parallel()
	var every []string
	for _, name := range terrainNames {
		every = append(every, "worlds/main/"+name)
	}
	server, held := terrainServer(t, map[string]string{"MCS_SKIP_PATHS": strings.Join(every, ",")})
	level := filepath.Join(server.data, "worlds", "main")
	terrain, terrainRestic := terrainStore(t, server)
	id := onlyBackup(t, terrain, terrainRestic)

	// The world is lost, and comes back from the nightly backup.
	restic := realStore(t, &server, server.store)
	if code, stdout, stderr := backUp(server); code != 0 {
		t.Fatalf("the nightly backup: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	nightly := backups(t, restic)
	if len(nightly) != 1 {
		t.Fatalf("the world's store holds %v, want one backup", nightly)
	}
	fromNightly := filepath.Join(t.TempDir(), "world")
	restic("restore", "--target="+fromNightly, nightly[0].ID)
	if err := os.RemoveAll(level); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(fromNightly, level); err != nil {
		t.Fatal(err)
	}
	for path := range contentsOf(t, level) {
		if strings.Contains(path, "DistantHorizons") {
			t.Fatalf("the world from the nightly backup holds %s, want no terrain file", path)
		}
	}
	before := filesIn(t, level)

	folder := restoredBeside(t, terrain, id)
	if got := contentsOf(t, folder); !maps.Equal(got, held) {
		t.Errorf("the folder holds %q, want the terrain files as they were and no other", slices.Sorted(maps.Keys(got)))
	}
	if after := filesIn(t, level); !maps.Equal(after, before) {
		t.Errorf("the restore changed the world: it holds %q, and held %q", slices.Sorted(maps.Keys(after)), slices.Sorted(maps.Keys(before)))
	}
}

func TestALostTerrainStoreComesBackFromTheOffsiteOne(t *testing.T) {
	t.Parallel()
	server, held := terrainServer(t, nil)
	lost, lostRestic := terrainStore(t, server)
	onlyBackup(t, lost, lostRestic)
	offsite, offsiteRestic := terrainStore(t, server)
	offsiteRestic("copy", "--from-repo="+lost.store, "--from-insecure-no-password")
	if err := os.RemoveAll(lost.store); err != nil {
		t.Fatal(err)
	}

	brought, restic := terrainStore(t, server)
	restic("copy", "--from-repo="+offsite.store, "--from-insecure-no-password")
	all := backups(t, restic)
	if len(all) != 1 {
		t.Fatalf("the new store holds %v, want the one copied backup", all)
	}
	id := all[0].ID
	folder := restoredBeside(t, brought, id)
	if got := contentsOf(t, folder); !maps.Equal(got, held) {
		t.Errorf("the folder holds %q, want the terrain files of the lost backup", slices.Sorted(maps.Keys(got)))
	}

	// The view has changed since, so that a backup would have something to save.
	newTerrain(t, server)
	stale := lost
	stale.store = brought.store
	if code, stdout, stderr := backUpTerrain(stale); code != 1 || !strings.Contains(stderr, "the store isn't the expected one") {
		t.Errorf("the lost store's ID: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if all := backups(t, restic); len(all) != 1 || all[0].ID != id {
		t.Errorf("the lost store's ID: the new store holds %v, want only %s", all, id)
	}
	if next := onlyBackup(t, brought, restic); next == id {
		t.Errorf("the new store's ID: the backup is still %s, want a new one", id)
	}
}
