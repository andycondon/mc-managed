//go:build slow

package test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// githubRelease is where the pasted lines and the scripts find the newest
// release.
const githubRelease = "https://github.com/andycondon/mc-managed/releases/latest/download"

// serveRelease serves a release's files on the loopback, and returns the address
// that stands for GitHub's.
func serveRelease(t *testing.T, files map[string][]byte) string {
	t.Helper()
	return serve(t, files, nil)
}

// serve is serveRelease with a say over each request: when first returns true,
// it has answered the request itself.
func serve(t *testing.T, files map[string][]byte, first func(http.ResponseWriter, *http.Request) bool) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if first != nil && first(w, r) {
			return
		}
		body, found := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !found {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// mac is a stand-in for a Mac: a home folder of its own, and stand-ins for the
// programs that say what the machine is.
type mac struct {
	t *testing.T
	// home is the home folder, empty at first.
	home string
	// standIns comes first on the PATH.
	standIns string
	// shell is the user's shell, which a new terminal runs.
	shell string
}

// newMac returns a Mac with an Apple chip for arm64, or an Intel one for amd64.
func newMac(t *testing.T, chip string) mac {
	t.Helper()
	m := mac{t: t, home: t.TempDir(), standIns: t.TempDir(), shell: "/bin/zsh"}
	if _, err := os.Stat(m.shell); err != nil {
		m.shell = "/bin/bash"
	}
	// An Intel chip's sysctl doesn't know of translation.
	machine, sysctl := "arm64", "echo 0"
	switch chip {
	case "arm64":
	case "amd64":
		machine, sysctl = "x86_64", "exit 1"
	default:
		t.Fatalf("no Mac has a %s chip", chip)
	}
	m.standIn("uname", unameSaying("Darwin", machine))
	m.standIn("sysctl", sysctl)
	return m
}

// unameSaying is a stand-in for uname on a machine of that system and chip.
func unameSaying(system, machine string) string {
	return `case $1 in -s) echo ` + system + ` ;; -m) echo ` + machine + ` ;; *) exit 1 ;; esac`
}

// standIn puts a shell script in the place of a program.
func (m mac) standIn(name, script string) {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.standIns, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		m.t.Fatal(err)
	}
}

// command is a shell's run of args on this Mac, with release for MC_MANAGED_RELEASE.
func (m mac) command(ctx context.Context, release, shell string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.Dir = m.home
	cmd.Env = []string{
		"HOME=" + m.home,
		"SHELL=" + m.shell,
		"PATH=" + m.standIns + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"MC_MANAGED_RELEASE=" + release,
	}
	return cmd
}

// paste runs a line as someone pasting it would, with release in GitHub's place,
// and returns all it printed.
func (m mac) paste(line, release string) (string, error) {
	ctx, cancel := context.WithTimeout(m.t.Context(), time.Minute)
	defer cancel()
	line = strings.ReplaceAll(line, githubRelease, release)
	out, err := m.command(ctx, release, "/bin/sh", "-c", line).CombinedOutput()
	return string(out), err
}

// terminal runs a command in a new login shell, and returns all it printed.
func (m mac) terminal(command string) (string, error) {
	ctx, cancel := context.WithTimeout(m.t.Context(), time.Minute)
	defer cancel()
	out, err := m.command(ctx, "", m.shell, "-l", "-c", command).CombinedOutput()
	return string(out), err
}

// lineFor is a line that installs what the script of that program installs.
func lineFor(program string) string {
	return "curl -fsSL " + githubRelease + "/install-" + program + ".sh | sh"
}

// installed is what the line for each script puts on a Mac.
var installed = map[string][]string{"mcplay": {"mcplay"}, "mcsctl": {"mcplay", "mcsctl"}}

// releaseOf is the files of a release, whose programs are shell scripts that say
// their name, version and chip.
func releaseOf(t *testing.T, version string) map[string][]byte {
	t.Helper()
	programs := map[string][]byte{}
	for _, program := range []string{"mcplay", "mcsctl"} {
		for _, chip := range []string{"arm64", "amd64"} {
			programs[program+"-darwin-"+chip] = []byte("#!/bin/sh\necho " + program + " " + version + " " + chip + "\n")
		}
	}
	return releaseWith(t, programs)
}

// releaseWith is the files of a release with these programs, by file name: the
// programs, their checksums and the two scripts.
func releaseWith(t *testing.T, programs map[string][]byte) map[string][]byte {
	t.Helper()
	files := maps.Clone(programs)
	var sums strings.Builder
	for _, name := range slices.Sorted(maps.Keys(programs)) {
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(programs[name]), name)
	}
	files["checksums.txt"] = []byte(sums.String())
	for _, program := range []string{"mcplay", "mcsctl"} {
		script := "install-" + program + ".sh"
		files[script] = []byte(text(t, "install/"+script))
	}
	return files
}

// holds returns every file and folder under the home folder, with what each file
// holds.
func (m mac) holds() map[string]string {
	m.t.Helper()
	found := map[string]string{}
	err := fs.WalkDir(os.DirFS(m.home), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == "." {
			return err
		}
		if entry.IsDir() {
			found[path+"/"] = ""
			return nil
		}
		content, err := os.ReadFile(filepath.Join(m.home, path))
		found[path] = string(content)
		return err
	})
	if err != nil {
		m.t.Fatal(err)
	}
	return found
}

// install pastes the line for a script, which must work.
func (m mac) install(program, release string) string {
	m.t.Helper()
	out, err := m.paste(lineFor(program), release)
	if err != nil {
		m.t.Fatalf("installing %s: %v\n%s", program, err, out)
	}
	return out
}

// wantPrograms checks that the home folder holds the programs of a release for a
// chip, that they run, and that there is nothing else.
func (m mac) wantPrograms(files map[string][]byte, chip string, programs []string) {
	m.t.Helper()
	want := map[string]string{".local/": "", ".local/bin/": ""}
	for _, program := range programs {
		want[".local/bin/"+program] = string(files[program+"-darwin-"+chip])
		out, err := m.terminal(`"$HOME/.local/bin/` + program + `" --version`)
		if err != nil || !strings.HasSuffix(strings.TrimSpace(out), " "+chip) {
			m.t.Errorf("%s --version: %v, printed %q, want the program for %s", program, err, out, chip)
		}
	}
	if got := m.holds(); !maps.Equal(got, want) {
		m.t.Errorf("the home folder holds %q, want %q", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
}

func TestInstallTakesTheProgramsForTheMacsChip(t *testing.T) {
	t.Parallel()
	files := releaseOf(t, "1.2.3")
	release := serveRelease(t, files)
	for _, c := range []struct {
		name, chip string
		rosetta    bool
	}{
		{name: "an Apple chip", chip: "arm64"},
		{name: "an Intel chip", chip: "amd64"},
		{name: "an Apple chip whose terminal runs as Intel", chip: "arm64", rosetta: true},
	} {
		for script, programs := range installed {
			t.Run(c.name+"/"+script, func(t *testing.T) {
				t.Parallel()
				m := newMac(t, c.chip)
				if c.rosetta {
					m.standIn("uname", unameSaying("Darwin", "x86_64"))
					m.standIn("sysctl", `[ "$*" = "-n sysctl.proc_translated" ] && echo 1`)
				}
				out := m.install(script, release)
				for _, program := range programs {
					if !strings.Contains(out, program) {
						t.Errorf("it doesn't say it installed %s:\n%s", program, out)
					}
				}
				if !strings.Contains(out, filepath.Join(m.home, ".local", "bin")) {
					t.Errorf("it doesn't say where it installed:\n%s", out)
				}
				m.wantPrograms(files, c.chip, programs)
			})
		}
	}
}

func TestInstallAsksForNoPasswordAndNoAccount(t *testing.T) {
	t.Parallel()
	files := releaseOf(t, "1.2.3")
	var lock sync.Mutex
	var signedIn []string
	release := serve(t, files, func(_ http.ResponseWriter, r *http.Request) bool {
		lock.Lock()
		defer lock.Unlock()
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.URL.User != nil {
			signedIn = append(signedIn, r.URL.Path)
		}
		return false
	})
	for script, programs := range installed {
		m := newMac(t, "arm64")
		asked := filepath.Join(t.TempDir(), "sudo")
		m.standIn("sudo", "echo \"$*\" >> '"+asked+"'; exit 1")
		m.install(script, release)
		m.wantPrograms(files, "arm64", programs)
		if _, err := os.Stat(asked); !os.IsNotExist(err) {
			t.Errorf("installing %s ran sudo", script)
		}
	}
	lock.Lock()
	defer lock.Unlock()
	if len(signedIn) > 0 {
		t.Errorf("these requests carried a sign-in: %v", signedIn)
	}
}

// cutOff answers a request for a file with its first half, after saying that all
// of it is coming.
func cutOff(files map[string][]byte, file string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/"+file {
			return false
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(files[file])))
		w.Write(files[file][:len(files[file])/2])
		return true
	}
}

// sumLine returns the line of a release's checksums for a file.
func sumLine(files map[string][]byte, file string) string {
	for line := range strings.Lines(string(files["checksums.txt"])) {
		if strings.HasSuffix(line, "  "+file+"\n") {
			return line
		}
	}
	return ""
}

func TestInstallOfABadDownloadChangesNothing(t *testing.T) {
	t.Parallel()
	older, newer := releaseOf(t, "1.0.0"), releaseOf(t, "2.0.0")
	olderAt := serveRelease(t, older)

	// Each problem spoils the release for one file.
	problems := map[string]func(t *testing.T, file string) string{
		"doesn't match the checksum": func(t *testing.T, file string) string {
			files := maps.Clone(newer)
			files[file] = []byte("#!/bin/sh\necho another\n")
			return serveRelease(t, files)
		},
		"was cut off": func(t *testing.T, file string) string {
			return serve(t, newer, cutOff(newer, file))
		},
		"has no checksum": func(t *testing.T, file string) string {
			files := maps.Clone(newer)
			files["checksums.txt"] = []byte(strings.Replace(string(newer["checksums.txt"]), sumLine(newer, file), "", 1))
			return serveRelease(t, files)
		},
		"has two checksums": func(t *testing.T, file string) string {
			files := maps.Clone(newer)
			files["checksums.txt"] = []byte(string(newer["checksums.txt"]) + sumLine(newer, file))
			return serveRelease(t, files)
		},
		"isn't in the release": func(t *testing.T, file string) string {
			files := maps.Clone(newer)
			delete(files, file)
			return serveRelease(t, files)
		},
	}

	// fails pastes the script's line, which must fail, name what it couldn't
	// install and leave the home folder as it was.
	fails := func(t *testing.T, m mac, script, release string, says ...string) {
		t.Helper()
		before := m.holds()
		// A failed run may make the folder it installs in.
		before[".local/"], before[".local/bin/"] = "", ""
		out, err := m.paste(lineFor(script), release)
		if err == nil {
			t.Errorf("it didn't fail:\n%s", out)
		}
		for _, want := range append(slices.Clone(installed[script]), append(says, "Nothing was changed")...) {
			if !strings.Contains(out, want) {
				t.Errorf("it doesn't say %q:\n%s", want, out)
			}
		}
		after := m.holds()
		after[".local/"], after[".local/bin/"] = "", ""
		if !maps.Equal(after, before) {
			t.Errorf("the home folder holds %q, want it as it was, %q", after, before)
		}
	}

	for problem, spoil := range problems {
		for script, programs := range installed {
			for _, bad := range programs {
				for _, hadOlder := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s %s/%s/older %t", bad, problem, script, hadOlder), func(t *testing.T) {
						t.Parallel()
						m := newMac(t, "arm64")
						if hadOlder {
							m.install("mcsctl", olderAt)
						}
						fails(t, m, script, spoil(t, bad+"-darwin-arm64"), bad)
					})
				}
			}
		}
	}

	for script := range installed {
		for _, hadOlder := range []bool{false, true} {
			t.Run(fmt.Sprintf("mcplay can't be renamed/%s/older %t", script, hadOlder), func(t *testing.T) {
				t.Parallel()
				m := newMac(t, "arm64")
				if hadOlder {
					m.install("mcsctl", olderAt)
				}
				m.standIn("mv", `case $2 in */mcplay-darwin-*) exit 1 ;; esac; exec /bin/mv "$@"`)
				fails(t, m, script, serveRelease(t, newer), "can't put mcplay")
			})
		}
		t.Run("no checksums at all/"+script, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, "arm64")
			m.install("mcsctl", olderAt)
			files := maps.Clone(newer)
			delete(files, "checksums.txt")
			fails(t, m, script, serveRelease(t, files))
		})
		t.Run("a folder where mcplay goes/"+script, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, "arm64")
			m.install("mcsctl", olderAt)
			mcplay := filepath.Join(m.home, ".local", "bin", "mcplay")
			if err := os.Remove(mcplay); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(mcplay, 0o755); err != nil {
				t.Fatal(err)
			}
			fails(t, m, script, serveRelease(t, newer), "is a folder")
		})
		t.Run("not a Mac/"+script, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, "amd64")
			m.standIn("uname", unameSaying("Linux", "x86_64"))
			fails(t, m, script, serveRelease(t, newer), "not a Mac")
		})
		t.Run("an unknown chip/"+script, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, "amd64")
			m.standIn("uname", unameSaying("Darwin", "ppc"))
			fails(t, m, script, serveRelease(t, newer), "ppc")
		})
		t.Run("the script cut off/"+script, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, "arm64")
			release := serveRelease(t, newer)
			whole := newer["install-"+script+".sh"]
			// Short of the last line, at several places.
			for _, length := range []int{len(whole) / 4, len(whole) / 2, len(whole) * 3 / 4, len(whole) - len("main\n")} {
				line := fmt.Sprintf("curl -fsSL %s/install-%s.sh | head -c %d | sh", githubRelease, script, length)
				out, _ := m.paste(line, release)
				if got := m.holds(); len(got) > 0 {
					t.Errorf("the first %d bytes changed the home folder to %q:\n%s", length, got, out)
				}
			}
		})
		t.Run("stopped with Ctrl-C/"+script, func(t *testing.T) {
			t.Parallel()
			if signal.Ignored(syscall.SIGINT) {
				t.Skip("this test run ignores Ctrl-C, and so would the script")
			}
			m := newMac(t, "arm64")
			m.install("mcsctl", olderAt)
			before := m.holds()
			// The download of mcplay stays open until the script is stopped.
			asked := make(chan struct{})
			release := serve(t, newer, func(_ http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != "/mcplay-darwin-arm64" {
					return false
				}
				close(asked)
				<-r.Context().Done()
				return true
			})
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			// The command runs in the home folder, so the script needs its whole path.
			file, err := filepath.Abs(filepath.Join(root, "install", "install-"+script+".sh"))
			if err != nil {
				t.Fatal(err)
			}
			cmd := m.command(ctx, release, "/bin/sh", file)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			select {
			case <-asked:
			case <-ctx.Done():
				t.Fatal("it never asked for mcplay")
			}
			// A terminal sends Ctrl-C to the script and what it runs.
			if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil {
				t.Error("it didn't fail")
			}
			if got := m.holds(); !maps.Equal(got, before) {
				t.Errorf("the home folder holds %q, want it as it was, %q", got, before)
			}
		})
	}
}

func TestInstallFinishesWhenToldToStopWhileItRenames(t *testing.T) {
	t.Parallel()
	newer := releaseOf(t, "2.0.0")
	olderAt, newerAt := serveRelease(t, releaseOf(t, "1.0.0")), serveRelease(t, newer)
	for script, programs := range installed {
		t.Run(script, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, "arm64")
			m.install(script, olderAt)
			// TERM rather than Ctrl-C, which a test run may itself ignore.
			sent := filepath.Join(t.TempDir(), "sent")
			m.standIn("mv", `/bin/mv "$@" || exit; [ -e '`+sent+`' ] || { : > '`+sent+`'; kill -TERM $PPID; }`)
			m.install(script, newerAt)
			if _, err := os.Stat(sent); err != nil {
				t.Fatalf("the script was never told to stop: %v", err)
			}
			m.wantPrograms(newer, "arm64", programs)
		})
	}
}

func TestInstallDoesNotWriteOverAProgramItReplaces(t *testing.T) {
	t.Parallel()
	older, newer := releaseOf(t, "1.0.0"), releaseOf(t, "2.0.0")
	olderAt, newerAt := serveRelease(t, older), serveRelease(t, newer)
	for script, programs := range installed {
		t.Run(script, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, "arm64")
			m.install(script, olderAt)
			// Each stays open, since a freed inode can be used again.
			open := map[string]*os.File{}
			for _, program := range programs {
				file, err := os.Open(filepath.Join(m.home, ".local", "bin", program))
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				open[program] = file
			}
			m.install(script, newerAt)
			for program, file := range open {
				got, err := io.ReadAll(file)
				if want := older[program+"-darwin-arm64"]; err != nil || !bytes.Equal(got, want) {
					t.Errorf("the open %s reads %q (%v), want the older %q", program, got, err, want)
				}
			}
			m.wantPrograms(newer, "arm64", programs)
		})
	}
}

func TestInstallSaysWhatToAddToThePath(t *testing.T) {
	t.Parallel()
	release := serveRelease(t, releaseOf(t, "1.2.3"))
	// The startup files there are before the line is pasted, and the one it
	// should name.
	cases := []struct {
		name, shell string
		there       []string
		startup     string
	}{
		{name: "zsh", shell: "/bin/zsh", startup: ".zprofile"},
		{name: "bash", shell: "/bin/bash", startup: ".bash_profile"},
		{name: "bash with .profile", shell: "/bin/bash", there: []string{".profile"}, startup: ".profile"},
		{name: "bash with .bash_login", shell: "/bin/bash", there: []string{".bash_login"}, startup: ".bash_login"},
		{name: "bash with .bash_profile and .profile", shell: "/bin/bash", there: []string{".bash_profile", ".profile"}, startup: ".bash_profile"},
	}
	for script, programs := range installed {
		for _, c := range cases {
			t.Run("not on it/"+script+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				m := newMac(t, "arm64")
				m.shell = c.shell
				for _, file := range c.there {
					if err := os.WriteFile(filepath.Join(m.home, file), []byte("export KEPT='"+file+"'\n"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				before := m.holds()
				out := m.install(script, release)
				after := m.holds()
				maps.DeleteFunc(after, func(path, _ string) bool { return strings.HasPrefix(path, ".local/") })
				if !maps.Equal(after, before) {
					t.Errorf("the script left %q beside ~/.local, want %q", after, before)
				}
				followPath(t, m, out, c.startup)
				if _, err := os.Stat(c.shell); err != nil {
					t.Skipf("there is no %s for a new terminal", c.shell)
				}
				for _, program := range programs {
					got, err := m.terminal("command -v " + program)
					if want := filepath.Join(m.home, ".local", "bin", program); err != nil || strings.TrimSpace(got) != want {
						t.Errorf("a new terminal finds %q for %s (%v), want %s", got, program, err, want)
					}
				}
				if len(c.there) > 0 {
					got, err := m.terminal(`echo "$KEPT"`)
					if err != nil || strings.TrimSpace(got) != c.startup {
						t.Errorf("a new terminal has %q for KEPT (%v), want %q", got, err, c.startup)
					}
				}
			})
		}
		t.Run("not on it, another shell/"+script, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, "arm64")
			m.shell = "/usr/local/bin/fish"
			out := m.install(script, release)
			if !strings.Contains(out, "PATH in your shell's startup file") || !strings.Contains(out, ".local/bin") {
				t.Errorf("it doesn't say what to add, and where:\n%s", out)
			}
		})
		t.Run("on it/"+script, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, "arm64")
			line := `PATH="$HOME/.local/bin:$PATH"; export PATH; ` + lineFor(script)
			out, err := m.paste(line, release)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if strings.Contains(out, "PATH") {
				t.Errorf("it speaks of the PATH:\n%s", out)
			}
		})
	}
}
