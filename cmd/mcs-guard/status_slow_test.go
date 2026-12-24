//go:build slow

package main

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/slowtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestStatusOfARunningGameAndARealStore(t *testing.T) {
	t.Parallel()
	out := reporting(t, run.Exec{})
	level := filepath.Join(out.data, "worlds", "main")
	lock := filepath.Join(level, "session.lock")
	worldtest.Write(t, "☃", lock)
	restic := realStore(t, &out, out.hostStore)
	restic("backup", "--time=2026-12-21 04:00:00", "--tag=protected", "--tag=protected-on=2026-12-21", ".")

	stop := slowtest.Play(t, lock)
	before := filesIn(t, out.data, out.hostStore)
	for _, tt := range []struct {
		ping error
		want wire.GameState
	}{{nil, wire.GameUp}, {errors.New("the game doesn't answer"), wire.GameSilent}} {
		out.ping = func(context.Context) error { return tt.ping }
		if code, stdout, stderr := report(out); code != 0 {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
		got := readReport(t, out)
		if got.Game != tt.want || got.World.LastStop != "" || len(got.Snapshots) != 1 || !got.Snapshots[0].Protected {
			t.Errorf("got %+v, want the game %s and the protected backup", got, tt.want)
		}
	}
	stop()
	if code, stdout, stderr := report(out); code != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := readReport(t, out); got.Game != wire.GameDown || got.World.LastStop != wire.StopClean {
		t.Errorf("once the game has stopped: got %+v", got)
	}
	if after := filesIn(t, out.data, out.hostStore); !reflect.DeepEqual(after, before) {
		t.Errorf("the world or the store was changed: got %d files, want the %d there were, as they were", len(after), len(before))
	}

	out.hostStore = filepath.Join(t.TempDir(), "missing")
	if code, stdout, stderr := report(out); code != 0 {
		t.Fatalf("no store: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := readReport(t, out).Warnings; len(got) == 0 || got[0] != (wire.Warning{ID: wire.WarningStoreMissing, Text: "the backup store is missing"}) {
		t.Errorf("no store: got the warnings %+v", got)
	}
}
