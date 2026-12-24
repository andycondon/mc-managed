package disk

import (
	"path/filepath"
	"testing"
)

func TestFreeReadsARealDisk(t *testing.T) {
	folder := t.TempDir()
	if free, err := Free(folder); err != nil || free <= 0 {
		t.Errorf("got %d, %v, want the room there is", free, err)
	}
	if free, err := Free(filepath.Join(folder, "missing")); err == nil {
		t.Errorf("got %d for a folder that isn't there, want an error", free)
	}
}
