//go:build slow

package main

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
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
	// realStore sets the world's store ID, so the terrain's is made through a copy of out.
	out.hostTerrainStore = t.TempDir()
	other := out
	realStore(t, &other, out.hostTerrainStore)("backup", "--time=2026-12-21 04:00:00", "--tag=terrain", ".")
	terrainID := other.getenv("MCS_STORE_ID")
	restic := realStore(t, &out, out.hostStore)
	getenv := out.getenv
	out.getenv = func(name string) string {
		if name == "MCS_TERRAIN_STORE_ID" {
			return terrainID
		}
		return getenv(name)
	}
	restic("backup", "--time=2026-12-21 04:00:00", "--tag=protected", "--tag=protected-on=2026-12-21", ".")

	stop := slowtest.Play(t, lock)
	before := filesIn(t, out.data, out.hostStore, out.hostTerrainStore)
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
		for _, w := range got.Warnings {
			if strings.HasPrefix(string(w.ID), "terrain-") {
				t.Errorf("got the warning %q of a terrain that was backed up a day ago", w)
			}
		}
		if got.Terrain == nil {
			t.Error("the report says nothing of the terrain")
		}
	}
	stop()
	if code, stdout, stderr := report(out); code != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := readReport(t, out); got.Game != wire.GameDown || got.World.LastStop != wire.StopClean {
		t.Errorf("once the game has stopped: got %+v", got)
	}
	if after := filesIn(t, out.data, out.hostStore, out.hostTerrainStore); !reflect.DeepEqual(after, before) {
		t.Errorf("the world or a store was changed: got %d files, want the %d there were, as they were", len(after), len(before))
	}

	out.hostStore = filepath.Join(t.TempDir(), "missing")
	if code, stdout, stderr := report(out); code != 0 {
		t.Fatalf("no store: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := readReport(t, out).Warnings; len(got) == 0 || got[0] != (wire.Warning{ID: wire.WarningStoreMissing, Text: "the backup store is missing"}) {
		t.Errorf("no store: got the warnings %+v", got)
	}
}
