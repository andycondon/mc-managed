package test

import (
	"strings"
	"testing"
)

func TestOnlyAReleasesProgramsAreMarked(t *testing.T) {
	// The lines of each target's recipe, which are those that start with a tab.
	recipes := map[string]string{}
	target := ""
	for line := range strings.Lines(text(t, "Makefile")) {
		switch {
		case strings.HasPrefix(line, "\t"):
			recipes[target] += line
		case strings.HasPrefix(line, "#"):
		default:
			target, _, _ = strings.Cut(line, ":")
		}
	}
	if !strings.Contains(recipes["release-files"], "-X main.released=yes") {
		t.Error("make release-files doesn't mark its programs as a release's")
	}
	for target, recipe := range recipes {
		if target != "release-files" && strings.Contains(recipe, "main.released") {
			t.Errorf("make %s marks what it builds as a release's", target)
		}
	}
}
