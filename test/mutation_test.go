package test

import (
	"path/filepath"
	"regexp"
	"testing"
)

func TestNoCheckOrBuildStepRunsMutationTesting(t *testing.T) {
	scripts, err := filepath.Glob(filepath.Join(root, "tools", "*.sh"))
	if err != nil || len(scripts) == 0 {
		t.Fatalf("got the scripts %v, %v", scripts, err)
	}
	files := []string{"Makefile", "tools/go.mod"}
	for _, script := range scripts {
		files = append(files, filepath.Join("tools", filepath.Base(script)))
	}
	mutation := regexp.MustCompile(`(?i)mutat|mutest|gremlins`)
	for _, file := range files {
		if found := mutation.FindString(text(t, file)); found != "" {
			t.Errorf("%s has %q: no build step runs mutation testing", file, found)
		}
	}
}
