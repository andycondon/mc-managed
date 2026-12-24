//go:build slow

package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/listping/listpingtest"
	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
	"github.com/andycondon/mc-managed/internal/slowtest"
)

// The built program runs with a PATH that holds only stand-ins for ps and open,
// so it can find no git, and no other program.
func TestAMacWithNoGitIsSetUpAndPlays(t *testing.T) {
	// The program is built before HOME changes, which go goes by.
	program := filepath.Join(t.TempDir(), "mcplay")
	if out, err := slowtest.Run(t, ".", "go", "build", "-o", program, "."); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	m := newMac(t)

	// setFile picks against a Fabric version that isn't the server's.
	file := filepath.Join(t.TempDir(), "1.21.11.json")
	write(t, file, setFile(t, pack.Set{Minecraft: "1.21.11"}))

	mcplay := func(args ...string) string {
		t.Helper()
		stdout, stderr, err := m.run(t, program, "", nil, args...)
		if err != nil {
			t.Fatalf("mcplay %s: %v\n%s%s", strings.Join(args, " "), err, stdout, stderr)
		}
		return stdout + stderr
	}

	mcplay("config", "set", "pack", "light")
	mcplay("add", "light", file)

	// That the question is printed tells this from a program that has nobody to ask.
	stdout, stderr, err := m.run(t, program, "", nil)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 ||
		!strings.Contains(stdout, question) || !strings.Contains(stderr, noGameAddress) {
		t.Errorf("mcplay with no game address: %v, stdout %q, stderr %q", err, stdout, stderr)
	}

	mcplay("config", "set", "game-address", m.address)

	mcplay()
	// The player quits.
	if err := os.Remove(m.playing); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	mcplay("light", "--try", file)

	want := opening("mcplay-light", m.address) + opening("try-mcplay-light", m.address)
	if calls := m.opened(t); calls != want {
		t.Errorf("opened:\n%s\nwant:\n%s", calls, want)
	}
	launcher := prism.Launcher{Folder: m.prismFolder}
	for name, instance := range map[string]func(string) (prism.Instance, error){
		"mcplay-light": launcher.Instance, "try-mcplay-light": launcher.TryInstance,
	} {
		i, err := instance("light")
		if err != nil {
			t.Fatal(err)
		}
		game, err := i.Game()
		if err != nil || game.Minecraft != "1.21.11" || game.FabricLoader != "0.18.4" {
			t.Errorf("%s plays %+v, %v, want Minecraft 1.21.11 and Fabric 0.18.4", name, game, err)
		}
	}
}

// What a start prints when it asks for the game's address, and when nobody
// gives one.
const (
	question      = "Type the server's address, as you type it in Minecraft: "
	noGameAddress = "this Mac has no game address to join"
)

// mac is a home folder with Prism Launcher's folder, stand-ins for ps and open,
// and a listener that answers as the game.
type mac struct {
	home, bin, prismFolder string
	// calls has a line for each call of open. playing names the instance whose game
	// is running, and is there only while one is.
	calls, playing string
	address        string // the game's
}

// newMac sets HOME, which go goes by, so programs are built before it.
func newMac(t *testing.T) mac {
	t.Helper()
	home, bin, state := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	settings, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	m := mac{
		home: home, bin: bin, prismFolder: filepath.Join(settings, "PrismLauncher"),
		calls: filepath.Join(state, "opened"), playing: filepath.Join(state, "playing"),
	}
	if err := os.MkdirAll(m.prismFolder, 0o700); err != nil {
		t.Fatal(err)
	}

	// The stand-ins use only what the shell has built in.
	for name, script := range map[string]string{
		"open": "printf '%s\\n' \"$*\" >> '" + m.calls + "'\n" +
			"while [ $# -gt 0 ] && [ \"$1\" != --launch ]; do shift; done\n" +
			"printf '%s\\n' \"$2\" > '" + m.playing + "'\n",
		"ps": "if [ -f '" + m.playing + "' ]; then\n" +
			"read -r instance < '" + m.playing + "'\n" +
			"printf '%s\\n' \"/usr/bin/java -Djava.library.path=" + filepath.Join(m.prismFolder, "instances") + "/$instance/natives \"\n" +
			"fi\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return // the test is over
			}
			go func() {
				defer conn.Close()
				if _, _, err := listpingtest.Read(conn); err != nil {
					return
				}
				conn.Write(listpingtest.Answer(`{"version":{"name":"1.21.11"},"description":"Block\nmcs1:0.18.4:"}`))
			}()
		}
	}()
	m.address = listener.Addr().String()
	return m
}

// run runs a program in folder, or in the test's own when that is empty, with env
// added to this Mac's environment. With no Stdin, exec gives the program the
// null device, a character device as a terminal is, so it asks, and the answers
// end at once.
func (m mac) run(t *testing.T, program, folder string, env []string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = folder
	cmd.Env = append([]string{"HOME=" + m.home, "PATH=" + m.bin}, env...)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	return out.String(), errOut.String(), err
}

// opened is what open was called with, a line for each call.
func (m mac) opened(t *testing.T) string {
	t.Helper()
	calls, err := os.ReadFile(m.calls)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(calls)
}

// opening is the line that open is called with to start instance and join the
// game at address.
func opening(instance, address string) string {
	return "-n -b org.prismlauncher.PrismLauncher --args --launch " + instance + " --server " + address + "\n"
}

// releasedCopy builds mcplay as a release of version has it, as the Makefile's
// release-files does, and returns the program's bytes.
func releasedCopy(t *testing.T, version string) []byte {
	t.Helper()
	program := filepath.Join(t.TempDir(), "mcplay")
	if out, err := slowtest.Run(t, ".", "go", "build", "-trimpath", "-ldflags",
		"-X main.version="+version+" -X main.released=yes", "-o", program, "."); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	data, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// standInRelease stands in for GitHub, with program as mcplay of a newest release
// called version. It returns the setting that points mcplay at it, and the count
// of the times the program was asked for.
func standInRelease(t *testing.T, version string, program []byte) (setting string, asked *atomic.Int32) {
	t.Helper()
	asked = new(atomic.Int32)
	file, folder := "mcplay-darwin-"+runtime.GOARCH, "/download/"+version+"/"
	mux := http.NewServeMux()
	mux.Handle("/checksums.txt", http.RedirectHandler(folder+"checksums.txt", http.StatusFound))
	mux.HandleFunc(folder+"checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(program), file)
	})
	mux.HandleFunc(folder+file, func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.Write(program)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return "MC_MANAGED_RELEASE=" + server.URL, asked
}

// macWithPack is a Mac with v0.1.0 in place and the pack "light" added and set as
// its own, and no game address. It returns the Mac, the program, and the folder
// that has the set's file, 1.21.11.json.
func macWithPack(t *testing.T, old []byte) (m mac, program, folder string) {
	t.Helper()
	m = newMac(t)
	program, folder = filepath.Join(t.TempDir(), "mcplay"), t.TempDir()
	if err := os.WriteFile(program, old, 0o700); err != nil {
		t.Fatal(err)
	}
	// setFile picks against a Fabric version that isn't the server's.
	write(t, filepath.Join(folder, "1.21.11.json"), setFile(t, pack.Set{Minecraft: "1.21.11"}))
	// Neither command looks for a new version.
	for _, args := range [][]string{{"config", "set", "pack", "light"}, {"add", "light", "1.21.11.json"}} {
		if stdout, stderr, err := m.run(t, program, folder, nil, args...); err != nil {
			t.Fatalf("mcplay %s: %v\n%s%s", strings.Join(args, " "), err, stdout, stderr)
		}
	}
	return m, program, folder
}

func (m mac) setAddress(t *testing.T, program string) {
	t.Helper()
	if stdout, stderr, err := m.run(t, program, "", nil, "config", "set", "game-address", m.address); err != nil {
		t.Fatalf("mcplay config set game-address: %v\n%s%s", err, stdout, stderr)
	}
}

const (
	updatedLine  = "mcplay updated itself from v0.1.0 to v0.2.0.\n"
	notRestarted = "the new mcplay couldn't be started"
)

// The new version has the same command line, folder and environment as the old
// one, which it replaces.
func TestAStartGoesOnInTheNewVersion(t *testing.T) {
	old, newer := releasedCopy(t, "v0.1.0"), releasedCopy(t, "v0.2.0")
	for _, tc := range []struct {
		name     string
		args     []string
		instance string
	}{
		{"mcplay", nil, "mcplay-light"},
		{"mcplay light", []string{"light"}, "mcplay-light"},
		{"mcplay light --try <file>", []string{"light", "--try", "1.21.11.json"}, "try-mcplay-light"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, program, folder := macWithPack(t, old)
			m.setAddress(t, program)
			release, _ := standInRelease(t, "v0.2.0", newer)

			stdout, stderr, err := m.run(t, program, folder, []string{release}, tc.args...)
			if err != nil || strings.Count(stdout, updatedLine) != 1 || strings.Contains(stderr, notRestarted) {
				t.Errorf("%v, stdout %q, stderr %q", err, stdout, stderr)
			}
			if got, want := m.opened(t), opening(tc.instance, m.address); got != want {
				t.Errorf("opened:\n%s\nwant:\n%s", got, want)
			}
			if stdout, stderr, err := m.run(t, program, "", nil, "--version"); err != nil || stdout != "mcplay v0.2.0\n" {
				t.Errorf("--version: %v, stdout %q, stderr %q", err, stdout, stderr)
			}
		})
	}

	t.Run("the first question", func(t *testing.T) {
		m, program, _ := macWithPack(t, old)
		release, _ := standInRelease(t, "v0.2.0", newer)

		stdout, stderr, err := m.run(t, program, "", []string{release})
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(stderr, noGameAddress) ||
			strings.Contains(stderr, notRestarted) || strings.Count(stdout, updatedLine) != 1 ||
			strings.Count(stdout, question) != 1 || strings.Index(stdout, question) < strings.Index(stdout, updatedLine) {
			t.Errorf("%v, stdout %q, stderr %q", err, stdout, stderr)
		}
	})
}

func TestAReleaseThatShowsTheWrongVersionUpdatesOnce(t *testing.T) {
	old, newer := releasedCopy(t, "v0.1.0"), releasedCopy(t, "v0.2.0")
	m, program, _ := macWithPack(t, old)
	m.setAddress(t, program)
	release, asked := standInRelease(t, "v0.3.0", newer)

	stdout, stderr, err := m.run(t, program, "", []string{release})
	if err != nil || strings.Count(stdout, "mcplay updated itself") != 1 || strings.Contains(stderr, notRestarted) {
		t.Errorf("%v, stdout %q, stderr %q", err, stdout, stderr)
	}
	if got := asked.Load(); got != 1 {
		t.Errorf("the program was asked for %d times, want once", got)
	}
	if got, want := m.opened(t), opening("mcplay-light", m.address); got != want {
		t.Errorf("opened:\n%s\nwant:\n%s", got, want)
	}
}
