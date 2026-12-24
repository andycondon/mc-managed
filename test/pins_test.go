package test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// text reads one of the repo's files.
func text(t *testing.T, file string) string {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

// pinned finds a version in one of the repo's files.
func pinned(t *testing.T, file, pattern string) string {
	t.Helper()
	found := regexp.MustCompile(pattern).FindStringSubmatch(text(t, file))
	if found == nil {
		t.Fatalf("%s has nothing like %s", file, pattern)
	}
	return found[1]
}

// pinnedRestic is the version of restic that the slow tests use.
func pinnedRestic(t *testing.T) string {
	t.Helper()
	return pinned(t, "tools/restic/go.mod", `github\.com/restic/restic v([0-9.]+)`)
}

func TestTheSlowTestsUseTheImagesRestic(t *testing.T) {
	image := pinned(t, "image/Dockerfile", `FROM restic/restic:([0-9.]+)@`)
	tests := pinnedRestic(t)
	if image != tests {
		t.Errorf("the image has restic %s, and tools/restic/go.mod %s", image, tests)
	}
}
