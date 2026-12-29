package disk

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestFreeReadsARealDisk(t *testing.T) {
	folder := t.TempDir()
	// The room changes as other programs write, so Free has to land between a
	// reading before it and one after it, in one of several tries.
	var before, got, after int64
	for range 100 {
		before = room(t, folder)
		var err error
		if got, err = Free(folder); err != nil {
			t.Fatal(err)
		}
		after = room(t, folder)
		if got >= min(before, after) && got <= max(before, after) {
			break
		}
	}
	if got < min(before, after) || got > max(before, after) {
		t.Errorf("got %d, want the room there is, between %d and %d", got, before, after)
	}
	if free, err := Free(filepath.Join(folder, "missing")); err == nil {
		t.Errorf("got %d for a folder that isn't there, want an error", free)
	}
}

// room is what the system says an ordinary user can still write, in bytes.
func room(t *testing.T, folder string) int64 {
	t.Helper()
	var disk syscall.Statfs_t
	if err := syscall.Statfs(folder, &disk); err != nil {
		t.Fatal(err)
	}
	// The fields' types differ between macOS and Linux.
	return int64(disk.Bavail) * int64(disk.Bsize)
}
