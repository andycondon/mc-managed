//go:build slow

package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/runs"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/slowtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestMain(m *testing.M) {
	slowtest.PlayWhenAsked()
	if err := slowtest.ResticOnPath(); err != nil {
		log.Fatal(err)
	}
	m.Run()
}

// realStore makes a restic store in folder, and makes it the one out expects. The
// restic it returns runs on that store, in the world's folder.
func realStore(t *testing.T, out *outside, folder string) (restic func(args ...string) string) {
	t.Helper()
	level := filepath.Join(out.data, "worlds", "main")
	restic = func(args ...string) string {
		t.Helper()
		text, err := slowtest.Run(t, level, "restic", append([]string{"--repo=" + folder, "--insecure-no-password", "--no-cache", "--json"}, args...)...)
		if err != nil {
			t.Fatalf("restic %s: %v\n%s", args[0], err, text)
		}
		return text
	}
	var made struct{ ID string }
	if err := json.Unmarshal([]byte(restic("init")), &made); err != nil {
		t.Fatal(err)
	}
	getenv := out.getenv
	out.getenv = func(name string) string {
		if name == "MCS_STORE_ID" {
			return made.ID
		}
		return getenv(name)
	}
	return restic
}

func TestNightsOnARealStore(t *testing.T) {
	t.Parallel()
	out := stopped(t, run.Exec{}, map[string]string{"MCS_RELEASE": "1.21.11-20261201-1200",
		"MCS_SKIP_PATHS": "worlds/main/maps", "MCS_KEEP_DAILY": "1", "MCS_KEEP_WEEKLY": "0", "MCS_KEEP_MONTHLY": "0"})
	level := filepath.Join(out.data, "worlds", "main")
	worldtest.Write(t, "a picture", level, "maps", "1.png")
	getenv := out.getenv
	restic := realStore(t, &out, out.store)
	restic("backup", "--time=2026-01-01 04:00:00", ".")

	// A good night: a new backup, and the old one is trimmed.
	if code, stdout, stderr := backUp(out); code != 0 || !strings.HasPrefix(stdout, "The world is backed up, in backup ") {
		t.Fatalf("a good night: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	last, err := runs.In(out.data).Last()
	if err != nil {
		t.Fatal(err)
	}
	first := last[wire.RunBackup].Backup
	if all := restic("snapshots"); strings.Count(all, `"short_id"`) != 1 || !strings.Contains(all, first) || !strings.Contains(all, `["version=1.21.11","data-version=4671","release=1.21.11-20261201-1200"]`) {
		t.Errorf("the store holds %s, want only %s with its version and release", all, first)
	}
	if held := restic("ls", first); !strings.Contains(held, `"path":"/level.dat"`) || strings.Contains(held, `"path":"/maps`) {
		t.Errorf("the backup holds %s, want the world without its maps", held)
	}

	// The first night made the folder of the join message in the world, so the world
	// has changed at the second.
	out.now = func() time.Time { return night.Add(24 * time.Hour) }
	if code, stdout, stderr := backUp(out); code != 0 || !strings.HasPrefix(stdout, "The world is backed up, in backup ") {
		t.Fatalf("the second night: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if last, err = runs.In(out.data).Last(); err != nil {
		t.Fatal(err)
	}
	first = last[wire.RunBackup].Backup
	if held := restic("ls", first); strings.Contains(held, `"path":"/datapacks/mcs`) {
		t.Errorf("the backup holds %s, want the world without the join message", held)
	}

	// The next night, nobody has played. The date in the join message has changed
	// since, which is no change of the world.
	out.now = func() time.Time { return night.Add(48 * time.Hour) }
	if code, stdout, stderr := backUp(out); code != 0 || !strings.HasPrefix(stdout, "The world hasn't changed since backup "+first) {
		t.Errorf("an unchanged world: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	// Another store, and then none, are refused, and none is made.
	out.getenv = getenv
	if code, _, stderr := backUp(out); code != 1 || !strings.Contains(stderr, "the store isn't the expected one") {
		t.Errorf("another store: exit %d, stderr %q", code, stderr)
	}
	if all := restic("snapshots"); strings.Count(all, `"short_id"`) != 1 || !strings.Contains(all, first) {
		t.Errorf("another store: it now holds %s, want only %s", all, first)
	}
	out.store = filepath.Join(t.TempDir(), "missing")
	if code, _, stderr := backUp(out); code != 1 || !strings.Contains(stderr, "the store is missing") {
		t.Errorf("no store: exit %d, stderr %q", code, stderr)
	}
	if _, err := os.Stat(out.store); !os.IsNotExist(err) {
		t.Errorf("no store: got %v, want none made", err)
	}
}
