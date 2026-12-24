//go:build slow

package test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// serveNewest serves files as those of the newest release, at version, the way
// GitHub does: the checksums redirect to the folder named for that version.
func serveNewest(t *testing.T, version string, files map[string][]byte) string {
	t.Helper()
	folder := "download/" + version + "/"
	published := map[string][]byte{}
	for name, content := range files {
		published[folder+name] = content
	}
	return serve(t, published, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/checksums.txt" {
			return false
		}
		http.Redirect(w, r, "/"+folder+"checksums.txt", http.StatusFound)
		return true
	})
}

// runCopy runs the program at path with home for its HOME and release in
// GitHub's place, and returns all it printed and its exit code.
func runCopy(t *testing.T, home, release, path string, args ...string) (string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "MC_MANAGED_RELEASE=" + release}
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		t.Fatalf("%s didn't run: %v", path, err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// olderVersion is the version of the programs that are updated from.
const olderVersion = "v0.1.0"

// makeOlder runs make once for all the tests that update from olderVersion, and
// returns the programs of that release by name.
var makeOlder = sync.OnceValues(func() (map[string][]byte, error) {
	dist, err := os.MkdirTemp("", "mc-managed-older-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dist)
	cmd := exec.Command("make", "release-files", "DIST="+dist, "VERSION="+olderVersion)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("make release-files: %w\n%s", err, out)
	}
	programs := map[string][]byte{}
	for _, program := range []string{"mcplay", "mcsctl"} {
		content, err := os.ReadFile(filepath.Join(dist, "release", program+"-darwin-"+runtime.GOARCH))
		if err != nil {
			return nil, err
		}
		programs[program] = content
	}
	return programs, nil
})

func TestUpdateOfARealRelease(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("a release's programs run only on a Mac")
	}
	_, newest := madeRelease(t)
	release := serveNewest(t, madeVersion, newest)
	older, err := makeOlder()
	if err != nil {
		t.Fatal(err)
	}

	for program, other := range map[string]string{"mcplay": "mcsctl", "mcsctl": "mcplay"} {
		t.Run(program, func(t *testing.T) {
			t.Parallel()
			folder, home := t.TempDir(), t.TempDir()
			settings := map[string]string{
				"mcplay": `{"pack": "shaders", "game-address": "play.example.com"}`,
				"mcsctl": `{"stack": "minecraft"}`,
			}
			for name, content := range older {
				if err := os.WriteFile(filepath.Join(folder, name), content, 0o700); err != nil {
					t.Fatal(err)
				}
				config := filepath.Join(home, "Library", "Application Support", name)
				if err := os.MkdirAll(config, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(config, "config.json"), []byte(settings[name]), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(folder, program)
			m := mac{t: t, home: home}
			before := m.holds()
			// does runs the program, which must work and print want.
			does := func(want string, args ...string) {
				t.Helper()
				if out, code := runCopy(t, home, release, path, args...); code != 0 || out != want+"\n" {
					t.Errorf("%s %s exited %d and printed %q, want %q", program, strings.Join(args, " "), code, out, want)
				}
			}

			does(program+" "+olderVersion, "--version")
			does(program+" went from "+olderVersion+" to "+madeVersion+".", "update")
			does(program+" "+madeVersion, "--version")
			if !bytes.Equal(readFile(t, filepath.Join(folder, other)), older[other]) {
				t.Errorf("updating %s changed %s", program, other)
			}
			if got := m.holds(); !maps.Equal(got, before) {
				t.Errorf("the home folder holds %q, want it as it was, %q", got, before)
			}

			updated := readFile(t, path)
			does(program+" is already the newest, "+madeVersion+".", "update")
			if !bytes.Equal(readFile(t, path), updated) {
				t.Errorf("a second update changed %s", program)
			}
			entries, err := os.ReadDir(folder)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			if want := []string{"mcplay", "mcsctl"}; !slices.Equal(names, want) {
				t.Errorf("the programs' folder holds %v, want %v", names, want)
			}
		})
	}
}

// The hourly job of a real release's mcsctl updates it. Its PATH is empty, so
// ssh isn't found and no server is reached.
func TestWatchUpdatesARealMcsctl(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("a release's programs run only on a Mac")
	}
	_, newest := madeRelease(t)
	release := serveNewest(t, madeVersion, newest)
	older, err := makeOlder()
	if err != nil {
		t.Fatal(err)
	}
	folder, home := t.TempDir(), t.TempDir()
	for name, content := range older {
		if err := os.WriteFile(filepath.Join(folder, name), content, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	settings := filepath.Join(home, "Library", "Application Support", "mcsctl")
	if err := os.MkdirAll(settings, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"config.json": `{
			"ssh-name": "block",
			"stack": "minecraft",
			"exchange-folder": "/srv/minecraft/exchange",
			"api-port": "8080",
			"infra-clone": "` + filepath.Join(home, "infra") + `",
			"compose-file": "compose.yaml",
			"allowed-licences": "MIT",
			"offsite-store": "` + filepath.Join(home, "store") + `",
			"offsite-store-id": "4f1c0a9be2d37586b0c1d2e3f4a5968778695a4b3c2d1e0ffedcba9876543210"
		}`,
		"doco-cd-api-key": "s3cret-key\n",
	} {
		if err := os.WriteFile(filepath.Join(settings, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(folder, "mcsctl")
	version := func() {
		t.Helper()
		if out, code := runCopy(t, home, release, path, "--version"); code != 0 || out != "mcsctl "+madeVersion+"\n" {
			t.Errorf("--version exited %d and printed %q, want %s", code, out, madeVersion)
		}
	}
	// run runs a command that can't reach the server, and returns what it printed.
	run := func(command string) string {
		t.Helper()
		out, code := runCopy(t, home, release, path, command)
		if code != 1 || !strings.Contains(out, "mcsctl can't reach the server") {
			t.Errorf("%s exited %d, want 1 saying the server can't be reached:\n%s", command, code, out)
		}
		return out
	}

	updated := regexp.MustCompile(`(?m)^mcsctl updated itself from ` + regexp.QuoteMeta(olderVersion+" to "+madeVersion) + ` at .+\.$`)
	line := updated.FindString(run("watch"))
	if line == "" {
		t.Errorf("watch didn't say that it updated from %s to %s", olderVersion, madeVersion)
	}
	version()
	if out := run("status"); !strings.Contains(out, line+"\n") {
		t.Errorf("status printed no %q:\n%s", line, out)
	}
	now := readFile(t, path)
	if out := run("watch"); strings.Contains(out, "updated") {
		t.Errorf("a second watch told of an update:\n%s", out)
	}
	version()
	if !bytes.Equal(readFile(t, path), now) {
		t.Error("a second watch changed mcsctl")
	}
	if !bytes.Equal(readFile(t, filepath.Join(folder, "mcplay")), older["mcplay"]) {
		t.Error("watch changed mcplay")
	}
}

func TestUpdateLeavesAProgramFromMakeBuild(t *testing.T) {
	t.Parallel()
	dist := t.TempDir()
	output(t, "make", "build", "DIST="+dist, "VERSION=v0.1.0")
	release := serveNewest(t, "v0.2.0", releaseOf(t, "v0.2.0"))

	for _, program := range []string{"mcplay", "mcsctl"} {
		t.Run(program, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(dist, program)
			built := readFile(t, path)
			out, code := runCopy(t, t.TempDir(), release, path, "update")
			if code != 1 || !strings.Contains(out, "was built from the code by hand") {
				t.Errorf("%s update exited %d, want 1 saying it was built by hand:\n%s", program, code, out)
			}
			if !bytes.Equal(readFile(t, path), built) {
				t.Errorf("%s update changed the program", program)
			}
			if program != "mcsctl" {
				return
			}
			// The hourly job leaves it too, and says nothing of an update.
			if out, _ := runCopy(t, t.TempDir(), release, path, "watch"); strings.Contains(out, "updated") {
				t.Errorf("watch told of an update:\n%s", out)
			}
			if !bytes.Equal(readFile(t, path), built) {
				t.Errorf("watch changed the program")
			}
		})
	}
}
