package exchange

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

var noon = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// A new report never touches the file of the earlier one, so wherever the writing of it
// is cut off, the earlier one is still whole.
func TestAReaderNeverSeesHalfAReport(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "status")
	if err := In(folder).Report(wire.Status{At: noon, Game: wire.GameUp}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := In(folder).Report(wire.Status{At: noon.Add(time.Hour), Game: wire.GameDown}); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(reader); err != nil || string(got) != string(before) {
		t.Errorf("who was reading the earlier report got %q, %v, want %q", got, err, before)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got wire.Status
	if err := versioned.Decode(after, wire.StatusFormat, &got); err != nil || !got.At.Equal(noon.Add(time.Hour)) || got.Game != wire.GameDown {
		t.Errorf("the new report is %+v, %v", got, err)
	}
}

func TestEveryLoginMayReadTheReport(t *testing.T) {
	folder := t.TempDir()
	if err := In(folder).Report(wire.Status{At: noon}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(folder, "status")); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("got %v, %v, want the permissions 0644", info, err)
	}
}

func TestTheNewestOffsiteCopyIsReadBack(t *testing.T) {
	folder := t.TempDir()
	if copied, err := In(folder).Copied(); err != nil || copied != nil {
		t.Errorf("before any copy: got %+v, %v, want none", copied, err)
	}
	path := filepath.Join(folder, "copied")
	want := wire.Copied{At: noon, BackupAt: noon.Add(-8 * time.Hour)}
	data, err := versioned.Encode(wire.CopiedFormat, want)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if copied, err := In(folder).Copied(); err != nil || copied == nil || *copied != want {
		t.Errorf("got %+v, %v, want %+v", copied, err, want)
	}
	if err := os.WriteFile(path, []byte(`{"format": 99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if copied, err := In(folder).Copied(); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("from a newer mcsctl: got %+v, %v, want an error that names the file", copied, err)
	}
}

func TestTheTerrainsOffsiteCopyIsReadBack(t *testing.T) {
	folder := t.TempDir()
	if copied, err := In(folder).TerrainCopied(); err != nil || copied != nil {
		t.Errorf("before any copy: got %+v, %v, want none", copied, err)
	}
	path := filepath.Join(folder, "terrain-copied")
	want := wire.Copied{At: noon, BackupAt: noon.Add(-8 * time.Hour)}
	data, err := versioned.Encode(wire.CopiedFormat, want)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if copied, err := In(folder).TerrainCopied(); err != nil || copied == nil || *copied != want {
		t.Errorf("got %+v, %v, want %+v", copied, err, want)
	}
	if copied, err := In(folder).Copied(); err != nil || copied != nil {
		t.Errorf("the world's: got %+v, %v, want none", copied, err)
	}
	if err := os.WriteFile(path, []byte(`{"format": 99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	copied, err := In(folder).TerrainCopied()
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "copy of the terrain") {
		t.Errorf("from a newer mcsctl: got %+v, %v, want an error that names the file and the terrain", copied, err)
	}
}
