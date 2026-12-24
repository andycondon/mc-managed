package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/wire"
)

// restoreBackup runs mcs-guard restore.
func restoreBackup(out outside, id string) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = newApp(out).Run([]string{"restore", id}, &o, &e)
	return code, o.String(), e.String()
}

func TestRestorePutsTheBackupBesideTheWorldAndTouchesNothingElse(t *testing.T) {
	want, err := os.ReadFile("testdata/restore.txt")
	if err != nil {
		t.Fatal(err)
	}
	restic := &fakeRestic{answers: map[string]run.Result{"snapshots": {Stdout: []byte(`[{"id":"1f0c2d3e4a5b6c7d"}]`)}}}
	out := stopped(t, restic, nil)
	if err := runs.In(out.data).Record(wire.RunBackup, wire.Run{At: night, Outcome: wire.OutcomeDone, Backup: "1f0c2d3e4a5b6c7d"}); err != nil {
		t.Fatal(err)
	}
	worlds := filepath.Join(out.data, "worlds")
	worldtest.Write(t, "☃", worlds, "main", "session.lock")
	kept := []string{filepath.Join(worlds, "main"), filepath.Join(out.data, "mcs"), out.store}
	before := filesIn(t, kept...)

	if code, stdout, stderr := restoreBackup(out, "1f0c"); code != 0 || stdout != string(want) || stderr != "" {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant testdata/restore.txt:\n%s", code, stderr, stdout, want)
	}
	if want := []string{"cat", "snapshots", "stats", "unlock", "restore"}; !slices.Equal(restic.ran, want) {
		t.Errorf("restic ran %q, want %q", restic.ran, want)
	}
	got, err := os.ReadFile(filepath.Join(worlds, "main-restored-1f0c2d3e", "level.dat"))
	if err != nil || string(got) != restored {
		t.Errorf("the restored level.dat is %q, %v, want %q", got, err, restored)
	}
	if after := filesIn(t, kept...); !maps.Equal(after, before) {
		t.Errorf("the restore changed the world, the mcs folder or the store:\n%q\nwas\n%q", after, before)
	}

	code, stdout, stderr := restoreBackup(out, "ffffffff")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "restore refused: the store has no backup") {
		t.Errorf("an unknown backup: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
