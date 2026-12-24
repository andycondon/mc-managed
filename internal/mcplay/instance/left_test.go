package instance_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const running = "the game of shaders is already running, so nothing was changed: quit it, then launch again"

// playing is what ps gives while the game of the instance in folder runs.
func playing(folder string) string {
	return "java -Djava.library.path=" + folder + "/natives -cp x\n"
}

// withoutMemory returns an instance.cfg without its memory lines.
func withoutMemory(cfg string) string {
	var kept []string
	for line := range strings.Lines(cfg) {
		key, _, _ := strings.Cut(line, "=")
		if !slices.Contains([]string{"OverrideMemory", "MinMemAlloc", "MaxMemAlloc"}, key) {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "")
}

func TestAsLeftLeavesEveryFile(t *testing.T) {
	for name, memory := range map[string]int{"no amount of memory is set": 0, "the instance has the amount": 6144} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			m.memory = memory
			want := m.want()
			inst, err := m.launch(want)
			if err != nil {
				t.Fatal(err)
			}
			write(t, inst.GameFolder(), "options.txt", "key_jump:x")
			write(t, inst.GameFolder(), "mods/mine.jar", "added by hand")
			write(t, inst.GameFolder(), "mods/sodium.jar", "the player's build of it")
			before := files(t, inst.Folder)
			m.said, m.modrinth.Downloaded = nil, nil
			m.modrinth.Down = errors.New("Modrinth was asked")
			got, launched, err := m.updater().AsLeft(t.Context(), "shaders")
			if err != nil || !launched || got != inst {
				t.Fatalf("got %v, %v, %v, want %v", got, launched, err, inst)
			}
			checkFiles(t, inst.Folder, before)
			if len(m.said) != 0 || len(m.modrinth.Downloaded) != 0 {
				t.Errorf("said %q and downloaded %v", m.said, m.modrinth.Downloaded)
			}
		})
	}
}

func TestAsLeftWithPrismOpenDoesNotWaitWithoutANewAmount(t *testing.T) {
	for name, memory := range map[string]int{"no amount of memory is set": 0, "the amount is the instance's own": 6144} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			m.memory = memory
			inst, err := m.launch(m.want())
			if err != nil {
				t.Fatal(err)
			}
			m.said = nil
			// The first answer is for the look for a running game. A wait for Prism
			// would find it open once, say so, and then find it closed.
			m.ps = []string{prismOpen, prismOpen, ""}
			before := files(t, inst.Folder)
			if _, launched, err := m.updater().AsLeft(t.Context(), "shaders"); err != nil || !launched {
				t.Fatalf("got %v, %v", launched, err)
			}
			if len(m.said) != 0 {
				t.Errorf("said %q", m.said)
			}
			checkFiles(t, inst.Folder, before)
		})
	}
}

func TestAsLeftMakesNothingForAPackNeverLaunched(t *testing.T) {
	m := newMac(t)
	m.memory = 6144
	_, launched, err := m.updater().AsLeft(t.Context(), "shaders")
	if err != nil || launched {
		t.Errorf("got %v, %v, want not launched", launched, err)
	}
	if found, err := os.ReadDir(m.launcher.Folder); err != nil || len(found) != 0 {
		t.Errorf("Prism's folder has %v, %v, want nothing", found, err)
	}
}

func TestAsLeftGivesTheMemory(t *testing.T) {
	for name, otherMappings := range map[string]bool{"the mappings are the game's": false, "the mappings are for another Minecraft": true} {
		t.Run(name, func(t *testing.T) {
			m, _, inst := launched(t)
			if otherMappings {
				// The mappings come after the game, so theirs is the last of its version.
				parts := files(t, inst.Folder)["mmc-pack.json"]
				at := strings.LastIndex(parts, `"26.4"`)
				write(t, inst.Folder, "mmc-pack.json", parts[:at]+`"26.3"`+parts[at+len(`"26.4"`):])
				if game, err := inst.Game(); err != nil || game.Minecraft != "" {
					t.Fatalf("got %+v, %v, want mappings for another Minecraft", game, err)
				}
			}
			before := files(t, inst.Folder)
			m.memory, m.ps = 8192, []string{"", prismOpen, prismOpen, ""}
			if _, launched, err := m.updater().AsLeft(t.Context(), "shaders"); err != nil || !launched {
				t.Fatalf("got %v, %v", launched, err)
			}
			if !slices.Equal(m.said, []string{quitPrism}) {
				t.Errorf("said %q", m.said)
			}
			if len(m.ps) != 1 {
				t.Errorf("ps wasn't asked until Prism was closed: %q is left", m.ps)
			}
			if game, err := inst.Game(); err != nil || game.Memory != 8192 {
				t.Errorf("got %+v, %v, want 8192 MiB", game, err)
			}
			after := files(t, inst.Folder)
			if got, want := withoutMemory(after["instance.cfg"]), withoutMemory(before["instance.cfg"]); got != want {
				t.Errorf("more than the memory changed in instance.cfg:\n%s", got)
			}
			delete(before, "instance.cfg")
			delete(after, "instance.cfg")
			if !maps.Equal(after, before) {
				t.Errorf("other files changed: %v, want %v", after, before)
			}
		})
	}
}

func TestAsLeftRefusesARunningGame(t *testing.T) {
	tests := []struct {
		name string
		ps   func(folder string) []string
	}{
		{"it is running", func(folder string) []string { return []string{playing(folder)} }},
		{"it was started while Prism was waited for", func(folder string) []string {
			return []string{"", prismOpen, "", playing(folder)}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m, _, inst := launched(t)
			m.memory, m.ps = 8192, test.ps(inst.Folder)
			before := files(t, inst.Folder)
			_, launched, err := m.updater().AsLeft(t.Context(), "shaders")
			if launched || err == nil || err.Error() != running {
				t.Errorf("got %v, %v, want %s", launched, err, running)
			}
			checkFiles(t, inst.Folder, before)
		})
	}
}

func TestAnInstanceWithoutARecordIsNotStartedOrRead(t *testing.T) {
	m := newMac(t)
	m.memory = 6144
	folder := filepath.Join(m.launcher.Folder, "instances", "mcplay-shaders")
	write(t, folder, "instance.cfg", "the player's")
	refusal := folder + " is in the way: mcplay didn't make that instance"

	_, launched, err := m.updater().AsLeft(t.Context(), "shaders")
	if launched || err == nil || !strings.HasPrefix(err.Error(), refusal) {
		t.Errorf("AsLeft gave %v, %v", launched, err)
	}
	if got, err := m.updater().Installed("shaders"); got != nil || err == nil || !strings.HasPrefix(err.Error(), refusal) {
		t.Errorf("Installed gave %v, %v", got, err)
	}
	checkFiles(t, folder, map[string]string{"instance.cfg": "the player's"})
}

func TestInstalled(t *testing.T) {
	m := newMac(t)
	got, err := m.updater().Installed("shaders")
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("got %v, %v with no instance, want an empty map", got, err)
	}
	want := m.want()
	if _, err := m.launch(want); err != nil {
		t.Fatal(err)
	}
	versions := map[string]string{}
	for _, item := range want.Items {
		versions[item.Project] = item.Version
	}
	m.modrinth.Down = errors.New("Modrinth was asked")
	if got, err := m.updater().Installed("shaders"); err != nil || !maps.Equal(got, versions) {
		t.Errorf("got %v, %v, want %v", got, err, versions)
	}
}
