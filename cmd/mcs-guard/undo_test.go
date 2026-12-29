package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/wire"
)

// undoSettings are the settings of an undo that is asked for.
var undoSettings = map[string]string{
	"MCS_UNDO_ID": "undo-20261222-164500",
	"MCS_UNDO_TO": "1.21.9-20261101-0800",
}

// protectedBackup is what restic answers when its store has the protected backup of the
// release that undoSettings goes back to.
func protectedBackup() map[string]run.Result {
	return map[string]run.Result{
		"snapshots": {Stdout: []byte(fmt.Sprintf(`[{"id":"9d4e77b2","time":"2026-11-01T08:00:00Z","tags":["release=%s","protected"]}]`, undoSettings["MCS_UNDO_TO"]))},
	}
}

// undo runs mcs-guard undo.
func undo(out outside) (code int, stdout, stderr string) {
	var o, e strings.Builder
	code = newApp(out).Run([]string{"undo"}, &o, &e)
	return code, o.String(), e.String()
}

func TestUndoPutsTheBackupInTheWorldsPlaceAndRecordsIt(t *testing.T) {
	want, err := os.ReadFile("testdata/undo.txt")
	if err != nil {
		t.Fatal(err)
	}
	restic := &fakeRestic{answers: protectedBackup()}
	out := stopped(t, restic, undoSettings)
	// There is no such folder: the room is read on the world's disk, not the store's.
	out.store = filepath.Join(out.data, "no", "store")
	level := func(folder string) string {
		data, err := os.ReadFile(filepath.Join(out.data, "worlds", folder, "level.dat"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	old := level("main")

	if code, stdout, stderr := undo(out); code != 0 || stdout != string(want) || stderr != "" {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant testdata/undo.txt:\n%s", code, stderr, stdout, want)
	}
	ran := []string{"cat", "snapshots", "stats", "unlock", "restore"}
	if !slices.Equal(restic.ran, ran) {
		t.Errorf("restic ran %q, want %q", restic.ran, ran)
	}
	if got := level("main"); got != restored {
		t.Errorf("the world's level.dat is %q, want the restored one", got)
	}
	if got := level("main-before-" + undoSettings["MCS_UNDO_ID"]); got != old {
		t.Errorf("the level.dat set aside is %q, want the old one", got)
	}
	record := wire.Run{For: undoSettings["MCS_UNDO_ID"], At: night, Outcome: wire.OutcomeDone, Backup: "9d4e77b2"}
	if last, err := runs.In(out.data).Last(); err != nil || last[wire.RunUndo] != record {
		t.Errorf("recorded %+v, %v, want %+v", last[wire.RunUndo], err, record)
	}

	record.At = night.Add(time.Minute)
	out.now = func() time.Time { return record.At }
	if code, stdout, stderr := undo(out); code != 0 || stdout != "This undo was done already, so nothing was changed.\n" || stderr != "" {
		t.Errorf("run again: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if !slices.Equal(restic.ran, ran) {
		t.Errorf("run again: restic ran %q, want nothing more than %q", restic.ran, ran)
	}
	if last, err := runs.In(out.data).Last(); err != nil || last[wire.RunUndo] != record {
		t.Errorf("run again: recorded %+v, %v, want %+v", last[wire.RunUndo], err, record)
	}
}

func TestAnUndoThatCannotBeRecordedFails(t *testing.T) {
	out := stopped(t, &fakeRestic{answers: protectedBackup()}, undoSettings)
	worldtest.Write(t, `{"format": 99}`, filepath.Join(out.data, "mcs", "runs"))
	const says = "mcs-guard: undo failed: how this undo ended couldn't be recorded"
	if code, stdout, stderr := undo(out); code != 1 || stdout != "" || !strings.HasPrefix(stderr, says) {
		t.Errorf("exit %d, stdout %q, stderr %q, want exit 1 and %q", code, stdout, stderr, says)
	}
	if got, err := os.ReadFile(filepath.Join(out.data, "worlds", "main", "level.dat")); err != nil || string(got) != restored {
		t.Errorf("the world's level.dat is %q, %v, want the restored one", got, err)
	}
}
