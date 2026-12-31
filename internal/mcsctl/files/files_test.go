package files

import (
	"os"
	"path/filepath"
	"testing"
)

// The config, mcsctl's records and the secret are never the same file, so
// writing a fetched report can't change the config.
func TestSettingsRecordsAndTheSecretAreInFilesOfTheirOwn(t *testing.T) {
	p := In("/home/sam/.config/mcsctl")
	seen := map[string]bool{}
	for _, path := range []string{p.Config, p.LastReport, p.LastUpdate, p.TerrainCopy, p.APIKey, p.Log} {
		if seen[path] {
			t.Errorf("two of these are one file: %+v", p)
		}
		seen[path] = true
	}
}

func TestKeepNewest(t *testing.T) {
	for _, c := range []struct {
		name, had string
		most      int64
		want      string
	}{
		{"over the limit", "first\nsecond\nthird\n", 10, "third\n"},
		{"the lines that fit fill the limit", "first\nsecond\nthird\n", 13, "second\nthird\n"},
		{"the newest line alone is over the limit", "first\nsecond\n", 3, ""},
		{"at the limit", "first\n", 6, "first\n"},
		{"smaller than the limit", "first\n", 100, "first\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "watch.log")
			if err := os.WriteFile(path, []byte(c.had), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := KeepNewest(path, c.most); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != c.want {
				t.Errorf("got %q, %v, want %q", got, err, c.want)
			}
		})
	}
}

// launchd has the log open while mcsctl cuts it down.
func TestKeepNewestLeavesAnOpenLogInUse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "watch.log")
	job, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = job.Close() }()
	if _, err := job.WriteString("first\nsecond\n"); err != nil {
		t.Fatal(err)
	}
	if err := KeepNewest(path, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := job.WriteString("third\n"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "second\nthird\n" {
		t.Errorf("got %q, %v, want %q", got, err, "second\nthird\n")
	}
}

func TestKeepNewestMakesNoMissingLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "watch.log")
	if err := KeepNewest(path, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("got %v, want no file", err)
	}
}
