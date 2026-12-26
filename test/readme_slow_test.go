//go:build slow

package test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// builtRelease is the files of a release for the chip of the machine the test
// runs on, whose programs are the real ones, built at version.
func builtRelease(t *testing.T, version string) map[string][]byte {
	t.Helper()
	dist := t.TempDir()
	output(t, "make", "build", "DIST="+dist, "VERSION="+version)
	programs := map[string][]byte{}
	for _, program := range []string{"mcplay", "mcsctl"} {
		built, err := os.ReadFile(filepath.Join(dist, program))
		if err != nil {
			t.Fatal(err)
		}
		programs[program+"-darwin-"+runtime.GOARCH] = built
	}
	return releaseWith(t, programs)
}

// readmeLine returns the first sh line of the README's section under heading.
func readmeLine(t *testing.T, heading string) string {
	t.Helper()
	_, section, found := strings.Cut(text(t, "README.md"), "\n"+heading+"\n")
	section, _, _ = strings.Cut(section, "\n## ")
	_, block, inSh := strings.Cut(section, "```sh\n")
	line, _, _ := strings.Cut(block, "\n")
	if !found || !inSh || line == "" {
		t.Fatalf("README.md has no line to paste under %q", heading)
	}
	return line
}

// pasteReadme pastes the README's line under heading, which must be the line for
// that program's script, and returns what it printed.
func pasteReadme(t *testing.T, m mac, heading, program, release string) string {
	t.Helper()
	line := readmeLine(t, heading)
	// Any other line could reach GitHub.
	if want := lineFor(program); line != want {
		t.Fatalf("the line under %q is %q, want %q", heading, line, want)
	}
	out, err := m.paste(line, release)
	if err != nil {
		t.Fatalf("pasting %q: %v\n%s", line, err, out)
	}
	return out
}

// freshStartup is the startup file a line names for a Mac that has none.
func freshStartup(m mac) string {
	if filepath.Base(m.shell) == "bash" {
		return ".bash_profile"
	}
	return ".zprofile"
}

// followPath does what a line's output says about the PATH, which must name the
// startup file: it adds the line to the end of that file.
func followPath(t *testing.T, m mac, out, startup string) {
	t.Helper()
	var add string
	for line := range strings.Lines(out) {
		if strings.HasPrefix(strings.TrimSpace(line), "export PATH=") {
			add = strings.TrimSpace(line)
		}
	}
	if add == "" || !strings.Contains(out, "~/"+startup) {
		t.Fatalf("it doesn't say what to add to ~/%s:\n%s", startup, out)
	}
	file, err := os.OpenFile(filepath.Join(m.home, startup), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteString(add + "\n")
	if err := errors.Join(err, file.Close()); err != nil {
		t.Fatal(err)
	}
}

// inTerminal runs a command in a new terminal, which must work, and returns what
// it printed.
func inTerminal(t *testing.T, m mac, command string) string {
	t.Helper()
	out, err := m.terminal(command)
	if err != nil {
		t.Fatalf("%s: %v\n%s", command, err, out)
	}
	return out
}

// wantVersions checks that a new terminal finds each program where the line put
// it, at version.
func wantVersions(t *testing.T, m mac, version string, programs ...string) {
	t.Helper()
	for _, program := range programs {
		found := strings.TrimSpace(inTerminal(t, m, "command -v "+program))
		if want := filepath.Join(m.home, ".local", "bin", program); found != want {
			t.Errorf("a new terminal finds %q for %s, want %s", found, program, want)
		}
		got := strings.TrimSpace(inTerminal(t, m, program+" --version"))
		if want := program + " " + version; got != want {
			t.Errorf("%s --version printed %q, want %q", program, got, want)
		}
	}
}

func TestTheReadmesLineForPlayingInstallsMcplay(t *testing.T) {
	t.Parallel()
	release := serveRelease(t, builtRelease(t, "v0.2.0"))
	m := newMac(t, runtime.GOARCH)
	followPath(t, m, pasteReadme(t, m, "## Play on a server", "mcplay", release), freshStartup(m))
	wantVersions(t, m, "v0.2.0", "mcplay")
	for path := range m.holds() {
		if strings.Contains(path, "mcsctl") {
			t.Errorf("the line for playing left %s", path)
		}
	}
}

func TestTheReadmesLineForRunningAServerInstallsBoth(t *testing.T) {
	t.Parallel()
	release := serveRelease(t, builtRelease(t, "v0.2.0"))
	m := newMac(t, runtime.GOARCH)
	followPath(t, m, pasteReadme(t, m, "## Run a server", "mcsctl", release), freshStartup(m))
	wantVersions(t, m, "v0.2.0", "mcsctl", "mcplay")
}

func TestPastingTheReadmesLineAgainKeepsSettingsAndPacks(t *testing.T) {
	// The programs are built before HOME changes, which go goes by.
	older := serveRelease(t, builtRelease(t, "v0.1.0"))
	newer := serveRelease(t, builtRelease(t, "v0.2.0"))
	m := newMac(t, runtime.GOARCH)
	followPath(t, m, pasteReadme(t, m, "## Run a server", "mcsctl", older), freshStartup(m))
	wantVersions(t, m, "v0.1.0", "mcsctl", "mcplay")

	// Where the programs look, under the stand-in Mac's home folder.
	t.Setenv("HOME", m.home)
	t.Setenv("XDG_CONFIG_HOME", "")
	settings, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	// Written by hand: `mcsctl install` would set up a real hourly job.
	for file, content := range map[string]string{
		"mcsctl/config.json": `{
			"ssh-name": "host",
			"stack": "minecraft",
			"exchange-folder": "/srv/exchange",
			"api-port": "8080",
			"infra-clone": "/srv/infra",
			"compose-file": "host/minecraft/compose.yaml",
			"allowed-licences": "MIT",
			"offsite-store": "/srv/offsite",
			"offsite-store-id": "` + strings.Repeat("a", 64) + `"
		}`,
		"mcplay/config.json":                `{"pack": "shaders", "game-address": "play.example.com"}`,
		"mcplay/packs/shaders/1.21.11.json": `{"minecraft": "1.21.11"}`,
	} {
		file = filepath.Join(settings, file)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	under, err := filepath.Rel(m.home, settings)
	if err != nil {
		t.Fatal(err)
	}
	kept := func() map[string]string {
		found := m.holds()
		maps.DeleteFunc(found, func(path, _ string) bool { return !strings.HasPrefix(path, filepath.ToSlash(under)+"/") })
		return found
	}
	owners, players := inTerminal(t, m, "mcsctl config"), inTerminal(t, m, "mcplay config")
	for printed, want := range map[string]string{owners: "minecraft", players: "play.example.com"} {
		if !strings.Contains(printed, want) {
			t.Fatalf("the settings written by hand aren't read, so %q isn't in:\n%s", want, printed)
		}
	}
	before := kept()

	pasteReadme(t, m, "## Run a server", "mcsctl", newer)

	wantVersions(t, m, "v0.2.0", "mcsctl", "mcplay")
	if got := inTerminal(t, m, "mcsctl config"); got != owners {
		t.Errorf("mcsctl config printed\n%s\nafter the line, want\n%s", got, owners)
	}
	if got := inTerminal(t, m, "mcplay config"); got != players {
		t.Errorf("mcplay config printed\n%s\nafter the line, want\n%s", got, players)
	}
	if got := kept(); !maps.Equal(got, before) {
		t.Errorf("the settings and packs are %q after the line, want %q", got, before)
	}
}
