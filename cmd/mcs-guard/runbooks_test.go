package main

import (
	"maps"
	"regexp"
	"slices"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/settings"
	"github.com/andycondon/mc-managed/internal/runbooktest"
)

// settingNames returns every name that some job reads.
func settingNames() map[string]bool {
	names := map[string]bool{}
	for _, job := range []settings.Job{
		settings.Backup, settings.Protect, settings.Undo,
		settings.Status, settings.RecordCopy, settings.Restore,
	} {
		// With nothing set the settings are refused, but every name is still asked for.
		_, _ = settings.Read(job, func(name string) string {
			names[name] = true
			return ""
		})
	}
	return names
}

func TestTheDocsUseOnlyWhatMcsGuardHas(t *testing.T) {
	pages := runbooktest.Pages(t)
	names := settingNames()
	settingName := regexp.MustCompile(`MCS_[A-Z0-9_]+`)

	for _, name := range slices.Sorted(maps.Keys(pages)) {
		t.Run(name, func(t *testing.T) {
			// The image runs mcs-guard, so a call of the image is one too.
			calls := append(runbooktest.Calls(pages[name], "mcs-guard"), runbooktest.Calls(pages[name], "<guard-image>")...)
			restores := false
			for _, call := range calls {
				restores = restores || call[0] == "restore"
				code, help, _ := mcsGuard(t, nil, call[0], "--help")
				if code != 0 {
					t.Errorf("mcs-guard has no command %q", call[0])
					continue
				}
				for _, flag := range runbooktest.UnknownFlags(call[1:], help) {
					t.Errorf("mcs-guard %s has no flag %s", call[0], flag)
				}
			}
			if name == "restore" && !restores {
				t.Error("the page never runs mcs-guard restore")
			}
			for _, setting := range settingName.FindAllString(pages[name], -1) {
				if !names[setting] {
					t.Errorf("mcs-guard reads no setting %s", setting)
				}
			}
		})
	}
}
