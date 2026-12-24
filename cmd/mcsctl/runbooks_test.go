package main

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/runbooktest"
)

func TestTheDocsUseOnlyWhatMcsctlHas(t *testing.T) {
	pages := runbooktest.Pages(t)
	var keys []string
	for _, s := range config.Settings() {
		keys = append(keys, s.Key)
	}
	namedSetting := regexp.MustCompile("`([^`]+)`\\s+setting\\b")

	for _, name := range slices.Sorted(maps.Keys(pages)) {
		t.Run(name, func(t *testing.T) {
			hasKey := func(key string) {
				if !strings.HasPrefix(key, "<") && !slices.Contains(keys, key) {
					t.Errorf("mcsctl has no setting %q", key)
				}
			}
			for _, call := range runbooktest.Calls(pages[name], "mcsctl") {
				if slices.Equal(call, []string{"--version"}) {
					continue
				}
				code, help, _ := runOnEmpty(t, call[0], "--help")
				if code != 0 {
					t.Errorf("mcsctl has no command %q", call[0])
					continue
				}
				for _, flag := range runbooktest.UnknownFlags(call[1:], help) {
					t.Errorf("mcsctl %s has no flag %s", call[0], flag)
				}
				if len(call) > 2 && call[0] == "config" && call[1] == "set" {
					hasKey(call[2])
				}
			}
			// The launch page speaks of mcplay's settings, and mcplay's own
			// test holds it to them.
			if name == "design/launch" {
				return
			}
			for _, m := range namedSetting.FindAllStringSubmatch(pages[name], -1) {
				hasKey(m[1])
			}
		})
	}
}

func TestTheSkillFindsTheInfraRepoInMcsctlsConfig(t *testing.T) {
	skill := runbooktest.Pages(t)["skills/propose-set/SKILL"]
	text := section(t, skill, "### Where to start")
	says(t, text, "Run `mcsctl config`")
	var keys []string
	for _, s := range config.Settings() {
		keys = append(keys, s.Key)
	}
	for _, key := range []string{"infra-clone", "compose-file"} {
		says(t, text, "`"+key+"`")
		if !slices.Contains(keys, key) {
			t.Errorf("mcsctl has no setting %q", key)
		}
	}
}

// section returns the text under the heading of page, with each run of space as
// one space. It fails the test when page has no such heading.
func section(t *testing.T, page, heading string) string {
	t.Helper()
	text, found := runbooktest.Section(page, heading)
	if !found {
		t.Fatalf("there is no %q", heading)
	}
	return strings.Join(strings.Fields(text), " ")
}

// says fails the test when text lacks one of words.
func says(t *testing.T, text string, words ...string) {
	t.Helper()
	for _, w := range words {
		if !strings.Contains(text, w) {
			t.Errorf("nothing says %q in %q", w, text)
		}
	}
}
