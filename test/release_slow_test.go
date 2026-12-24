//go:build slow

package test

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/macho"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/andycondon/mc-managed/internal/slowtest"
)

// madeVersion is a version that couldn't be in a program by chance, so finding
// it in one shows that the program was built at it.
const madeVersion = "v9.8.7-made-3f9c1e7a"

// madeDist is the DIST that madeRelease makes into, once it has run.
var madeDist string

func TestMain(m *testing.M) {
	m.Run()
	if madeDist != "" {
		os.RemoveAll(madeDist)
	}
}

// makeRelease runs make once for all the tests that only read what it makes,
// into a DIST that already holds a file in the release's folder and one beside
// it.
var makeRelease = sync.OnceValue(func() error {
	dist, err := os.MkdirTemp("", "mc-managed-release-")
	if err != nil {
		return err
	}
	madeDist = dist
	if err := os.Mkdir(filepath.Join(dist, "release"), 0o755); err != nil {
		return err
	}
	for _, file := range []string{filepath.Join("release", "mcplay-from-before"), "kept"} {
		if err := os.WriteFile(filepath.Join(dist, file), []byte("from an earlier run\n"), 0o600); err != nil {
			return err
		}
	}
	cmd := exec.Command("make", "release-files", "DIST="+dist, "VERSION="+madeVersion)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("make release-files: %w\n%s", err, out)
	}
	return nil
})

// madeRelease returns the folder of a release made at madeVersion, and its files
// by name.
func madeRelease(t *testing.T) (string, map[string][]byte) {
	t.Helper()
	if err := makeRelease(); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(madeDist, "release")
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(folder, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = content
	}
	return folder, files
}

func TestAMadeReleaseIsWhole(t *testing.T) {
	t.Parallel()
	folder, files := madeRelease(t)

	if got, want := slices.Sorted(maps.Keys(files)), slices.Sorted(slices.Values(releaseFiles)); !slices.Equal(got, want) {
		t.Fatalf("the release holds %v, want %v", got, want)
	}
	if _, err := os.Stat(filepath.Join(madeDist, "kept")); err != nil {
		t.Errorf("a file beside the release's folder is gone: %v", err)
	}

	var sums []string
	for _, program := range []string{"mcplay", "mcsctl"} {
		for chip, cpu := range map[string]macho.Cpu{"arm64": macho.CpuArm64, "amd64": macho.CpuAmd64} {
			name := program + "-darwin-" + chip
			path := filepath.Join(folder, name)
			sums = append(sums, fmt.Sprintf("%x  %s\n", sha256.Sum256(files[name]), name))

			info, err := buildinfo.ReadFile(path)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			settings := map[string]string{}
			for _, setting := range info.Settings {
				settings[setting.Key] = setting.Value
			}
			for key, want := range map[string]string{"GOOS": "darwin", "GOARCH": chip, "CGO_ENABLED": "0", "-trimpath": "true"} {
				if settings[key] != want {
					t.Errorf("%s was built with %s %q, want %q", name, key, settings[key], want)
				}
			}
			if want := "/cmd/" + program; !strings.HasSuffix(info.Path, want) {
				t.Errorf("%s is built from %s, want ...%s", name, info.Path, want)
			}
			file, err := macho.Open(path)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if file.Cpu != cpu {
				t.Errorf("%s is for %v, want %v", name, file.Cpu, cpu)
			}
			file.Close()

			if !bytes.Contains(files[name], []byte(madeVersion)) {
				t.Errorf("%s doesn't hold the version %s", name, madeVersion)
			}
			if runtime.GOOS == "darwin" && runtime.GOARCH == chip {
				if got, want := output(t, path, "--version"), program+" "+madeVersion+"\n"; got != want {
					t.Errorf("%s --version printed %q, want %q", name, got, want)
				}
			}
		}
	}

	got := slices.Sorted(strings.Lines(string(files["checksums.txt"])))
	if want := slices.Sorted(slices.Values(sums)); !slices.Equal(got, want) {
		t.Errorf("checksums.txt has the lines %q, want %q", got, want)
	}
	for _, script := range []string{"install-mcplay.sh", "install-mcsctl.sh"} {
		if string(files[script]) != text(t, "install/"+script) {
			t.Errorf("%s isn't the one in install/", script)
		}
	}
}

func TestTheInstallLinesTakeAMadeRelease(t *testing.T) {
	t.Parallel()
	_, files := madeRelease(t)
	release := serveRelease(t, files)
	for _, chip := range []string{"arm64", "amd64"} {
		for heading, script := range map[string]string{"## Play on a server": "mcplay", "## Run a server": "mcsctl"} {
			t.Run(chip+"/"+script, func(t *testing.T) {
				t.Parallel()
				m := newMac(t, chip)
				pasteReadme(t, m, heading, script, release)
				want := map[string]string{".local/": "", ".local/bin/": ""}
				for _, program := range installed[script] {
					want[".local/bin/"+program] = string(files[program+"-darwin-"+chip])
				}
				if got := m.holds(); !maps.Equal(got, want) {
					t.Fatalf("the home folder holds %q, want the release's programs for %s, %q",
						slices.Sorted(maps.Keys(got)), chip, slices.Sorted(maps.Keys(want)))
				}
				if runtime.GOOS != "darwin" || runtime.GOARCH != chip {
					return
				}
				for _, program := range installed[script] {
					got := inTerminal(t, m, `"$HOME/.local/bin/`+program+`" --version`)
					if want := program + " " + madeVersion; strings.TrimSpace(got) != want {
						t.Errorf("%s --version printed %q, want %q", program, got, want)
					}
				}
			})
		}
	}
}

func TestAReleaseThatCantBeWholeIsNotMade(t *testing.T) {
	// Not parallel: it changes the PATH.
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	// Not the last program built, so that a later build's success can't hide it.
	const failing = "mcplay-darwin-amd64"
	standIns := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *" + failing + "*) echo 'stand-in go fails' >&2; exit 1 ;; esac\nexec '" + goPath + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(standIns, "go"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", standIns+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := slowtest.Run(t, root, "make", "release-files", "DIST="+t.TempDir(), "VERSION="+madeVersion)
	if err == nil {
		t.Errorf("make release-files didn't fail:\n%s", out)
	}
	if !strings.Contains(out, "stand-in go fails") {
		t.Errorf("the stand-in go wasn't asked for %s:\n%s", failing, out)
	}
}
