//go:build slow

package infra_test

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/andycondon/mc-managed/internal/listping"
	"github.com/andycondon/mc-managed/internal/mcsctl/infra"
	"github.com/andycondon/mc-managed/internal/mcsctl/pack"
	"github.com/andycondon/mc-managed/internal/mcsctl/release"
	"github.com/andycondon/mc-managed/internal/slowtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// The game is the real image, started from the compose file that Pin wrote.
func TestTheRealGameAnswersWithTheDescriptionThatPinWrote(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, project string
		motd          string // the line of the compose file before the release, or "" for none
		first         string
	}{
		{"a first line with characters YAML treats specially", "special", `MOTD: "Ann's \"block\" # 1: §a world"`, `Ann's "block" # 1: §a world`},
		{"no description before", "none", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sample, to := madeUp(t, c.motd)
			compose, err := infra.Pin(to)(sample)
			if err != nil {
				t.Fatal(err)
			}
			description := ask(t, start(t, c.project, compose, to.Image.Tag))

			lines := strings.Split(description, "\n")
			if len(lines) != 2 || lines[0] != c.first {
				t.Fatalf("the description is %q, want the line %q and then the versions", description, c.first)
			}
			running, err := pack.ReadRunning("1.21.11", description)
			want := pack.Running{Minecraft: "1.21.11", FabricLoader: to.FabricLoader, Mods: []string{to.Mods[0].Version, to.Mods[1].Version}}
			if err != nil || running.FabricLoader != want.FabricLoader || !slices.Equal(running.Mods, want.Mods) {
				t.Errorf("the description %q reads as %+v, %v, want %+v", description, running, err, want)
			}
		})
	}
}

// motdLine is the sample compose file's description, with the end of its line.
var motdLine = regexp.MustCompile(`(?m)^( *)MOTD: .*\n`)

// madeUp returns the sample compose file with motd as its description, or with none
// when motd is "", and a release to put in it.
func madeUp(t *testing.T, motd string) ([]byte, release.Release) {
	t.Helper()
	sample, err := os.ReadFile("testdata/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !motdLine.Match(sample) {
		t.Fatal("the sample compose file has no MOTD line to replace")
	}
	line := ""
	if motd != "" {
		line = "${1}" + strings.ReplaceAll(motd, "$", "$$") + "\n"
	}
	sample = motdLine.ReplaceAll(sample, []byte(line))

	var file struct {
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(sample, &file); err != nil {
		t.Fatal(err)
	}
	var image release.Image
	image.Tag, image.Digest, _ = strings.Cut(file.Services["minecraft"].Image, "@")
	return sample, release.Release{
		ID:             "1.21.11-20261223-1200",
		Minecraft:      wire.GameVersion{Name: "1.21.11", DataVersion: 4671},
		Image:          image,
		FabricLoader:   "0.18.5",
		FabricLauncher: "1.1.0",
		Mods:           []release.ModPin{{Project: "distanthorizons", Version: "dhNew002"}, {Project: "stairs", Version: "stNew002"}},
	}
}

// start starts the game's service of that compose file in a project of the test's
// own, waits until it is healthy, and returns the address of its port on this
// machine. It removes the project and its volumes when the test ends.
func start(t *testing.T, name string, compose []byte, image string) string {
	t.Helper()
	folder := t.TempDir()
	// What the made-up release can't run with. The volumes are replaced so that
	// nothing of this machine is mounted: the sample's is the live world.
	write(t, filepath.Join(folder, "override.yaml"), `services:
  minecraft:
    image: `+image+`
    ports: !override ["127.0.0.1::25565"]
    volumes: !override ["/data"]
    environment:
      VERSION: "1.21.11"
      TYPE: VANILLA
      MODRINTH_PROJECTS: ""
      MEMORY: 1G
`)
	write(t, filepath.Join(folder, "compose.yaml"), string(compose))
	write(t, filepath.Join(folder, "env"), "RCON_PASSWORD=of-this-test\n")
	project := []string{
		"compose", "--project-name", "mcs-description-test-" + name + "-" + strconv.FormatInt(time.Now().UnixNano(), 10),
		"--env-file", "env", "--file", "compose.yaml", "--file", "override.yaml",
	}
	docker := func(args ...string) string {
		t.Helper()
		out, err := slowtest.Run(t, folder, "docker", append(slices.Clip(project), args...)...)
		if err != nil {
			t.Fatalf("docker compose %s: %v\n%s", args[0], err, out)
		}
		return out
	}

	var config struct {
		Services map[string]struct {
			Volumes []struct{ Type, Source, Target string }
		}
	}
	printed := docker("config", "--format", "json", "minecraft")
	if err := json.Unmarshal([]byte(printed), &config); err != nil {
		t.Fatalf("docker compose config: %v\n%s", err, printed)
	}
	volumes := config.Services["minecraft"].Volumes
	if len(volumes) != 1 || volumes[0].Type != "volume" || volumes[0].Source != "" || volumes[0].Target != "/data" {
		t.Fatalf("the game would mount %+v, want only a fresh volume at /data", volumes)
	}

	t.Cleanup(func() {
		// The test's own context has ended by now. With no time to stop, the game
		// doesn't announce it for five minutes first.
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		down := exec.CommandContext(ctx, "docker", append(slices.Clip(project), "down", "--volumes", "--timeout", "0")...)
		down.Dir = folder
		if out, err := down.CombinedOutput(); err != nil {
			t.Errorf("docker compose down: %v\n%s", err, out)
		}
	})
	if out, err := slowtest.Run(t, folder, "docker", append(slices.Clip(project), "up", "--detach", "--wait", "--wait-timeout", "420", "minecraft")...); err != nil {
		logs, _ := slowtest.Run(t, folder, "docker", append(slices.Clip(project), "logs", "--tail", "50", "minecraft")...)
		t.Fatalf("docker compose up: %v\n%s\n%s", err, out, logs)
	}
	return strings.TrimSpace(docker("port", "minecraft", "25565"))
}

// ask returns the text of the description that the game at address answers with.
func ask(t *testing.T, address string) string {
	t.Helper()
	host, written, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.ParseUint(written, 10, 16)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(t.Context(), "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	answer, err := listping.Ask(conn, host, uint16(port))
	if err != nil {
		t.Fatal(err)
	}
	var said struct{ Description any }
	if err := json.Unmarshal(answer, &said); err != nil {
		t.Fatal(err)
	}
	return textOf(said.Description)
}

// textOf is the text of a description: a string, a text object or a list of these.
func textOf(part any) string {
	var text string
	switch part := part.(type) {
	case string:
		text = part
	case []any:
		for _, one := range part {
			text += textOf(one)
		}
	case map[string]any:
		text = textOf(part["text"]) + textOf(part["extra"])
	}
	return text
}
