//go:build slow

package main

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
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
