package main

import (
	"bytes"
	"embed"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/files"
)

// installArgs is `mcsctl install` with a good value for every setting.
var installArgs = []string{
	"install",
	"--ssh-name", "block",
	"--display-name", "Block Party",
	"--stack", "minecraft",
	"--exchange-folder", "/srv/minecraft/exchange",
	"--api-port", "8080",
	"--infra-clone", "/home/sam/infra",
	"--compose-file", "hosts/block/minecraft/compose.yaml",
	"--allowed-licences", "MIT,LGPL-3.0-only",
	"--terrain-offsite-store", "/home/sam/away/terrain",
	"--terrain-offsite-store-id", "9b2e7d05c4a1386fe0d9c8b7a6f5e4d3c2b1a0998877665544332211ffeeddcc",
	"--offsite-store", "/home/sam/away/store",
	"--offsite-store-id", "4f1c0a9be2d37586b0c1d2e3f4a5968778695a4b3c2d1e0ffedcba9876543210",
	"--copy-interval", "36h",
}

// installed is an owner's machine after a good install.
func installed(t *testing.T) owner {
	t.Helper()
	o := newOwner(t)
	if code, _, stderr := o.run(installArgs...); code != 0 {
		t.Fatalf("install: exit %d, stderr %q", code, stderr)
	}
	return o
}

// read returns a file's contents, or "" when there is no such file.
func (o owner) read(path string) string {
	o.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		o.t.Fatal(err)
	}
	return string(data)
}

// edit changes the config file by hand.
func (o owner) edit(before, after string) {
	o.t.Helper()
	config := o.read(o.places.Config)
	if !strings.Contains(config, before) {
		o.t.Fatalf("the config has no %s:\n%s", before, config)
	}
	if err := os.WriteFile(o.places.Config, []byte(strings.Replace(config, before, after, 1)), 0o600); err != nil {
		o.t.Fatal(err)
	}
}

// testdata holds the golden files. They are embedded because each test runs in
// an empty folder of its own.
//
//go:embed testdata
var testdata embed.FS

func golden(t *testing.T, name, got string) {
	t.Helper()
	want, err := testdata.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("got:\n%s\nwant testdata/%s:\n%s", got, name, want)
	}
}

// The golden file shows every setting's default too, so one that names an
// owner's host, network or cloud service can't be added unseen.
func TestInstallHelpListsEverySetting(t *testing.T) {
	code, stdout, stderr := runOnEmpty(t, "install", "--help")
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "install-help.txt", stdout)
}

func TestInstallWritesTheFirstConfig(t *testing.T) {
	o := newOwner(t)
	code, stdout, stderr := o.run(installArgs...)
	want := "The config is in " + o.places.Config + "\n" +
		"mcsctl watch runs now, and about once an hour from now on. Its log is in " + o.places.Log + "\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Errorf("exit %d, stdout %q, want %q, stderr %q", code, stdout, want, stderr)
	}
	if !slices.Equal(o.server.watchLogs, []string{o.places.Log}) {
		t.Errorf("the watch was set up with the logs %q, want %q once", o.server.watchLogs, o.places.Log)
	}
	golden(t, "config.json", o.read(o.places.Config))
	code, stdout, stderr = o.run("config")
	if code != 0 || stderr != "" {
		t.Errorf("config: exit %d, stderr %q", code, stderr)
	}
	golden(t, "config.txt", stdout)
}

func TestConfigNeedsNoHost(t *testing.T) {
	o := installed(t)
	o.server.Err = unreached
	code, stdout, stderr := o.run("config")
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "config.txt", stdout)
}

func TestInstallRefusesABadValueAndWritesNothing(t *testing.T) {
	for name, tt := range map[string]struct{ args, want []string }{
		"one bad value":  {append(installArgs[:len(installArgs):len(installArgs)], "--copy-interval", "often"), []string{"\ncopy-interval is \"often\", which isn't a length of time"}},
		"some not given": {installArgs[:len(installArgs)-6], []string{"\noffsite-store isn't set", "\noffsite-store-id isn't set"}},
	} {
		o := newOwner(t)
		code, stdout, stderr := o.run(tt.args...)
		if code != 1 || stdout != "" {
			t.Errorf("%s: exit %d, stdout %q", name, code, stdout)
		}
		for _, want := range tt.want {
			if !strings.Contains(stderr, want) {
				t.Errorf("%s: stderr %q, want it to have %q", name, stderr, want)
			}
		}
		if got := o.read(o.places.Config); got != "" {
			t.Errorf("%s: a config was written:\n%s", name, got)
		}
		if len(o.server.watchLogs) != 0 {
			t.Errorf("%s: the watch was set up", name)
		}
	}
}

// An owner whose server doesn't back up its terrain gives no store for it, and
// a config written before there were these settings is as good.
func TestInstallDoesNotAskForTheTerrainsStore(t *testing.T) {
	var args []string
	for i := 0; i < len(installArgs); i++ {
		if strings.HasPrefix(installArgs[i], "--terrain-") {
			i++ // its value too
			continue
		}
		args = append(args, installArgs[i])
	}
	o := newOwner(t)
	if code, _, stderr := o.run(args...); code != 0 || stderr != "" {
		t.Fatalf("install: exit %d, stderr %q", code, stderr)
	}
	code, stdout, stderr := o.run("config")
	if code != 0 || stderr != "" {
		t.Errorf("config: exit %d, stderr %q", code, stderr)
	}
	for _, want := range []string{"\nterrain-offsite-store      (not set)\n", "\nterrain-offsite-store-id   (not set)\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout %q, want it to have %q", stdout, want)
		}
	}
}

func TestInstallingAgainKeepsWhatTheOwnerChanged(t *testing.T) {
	o := installed(t)
	o.run("config", "set", "copy-interval", "3d")
	want := o.read(o.places.Config)
	if !strings.Contains(want, `"copy-interval": "3d"`) {
		t.Fatalf("the change wasn't made:\n%s", want)
	}
	const kept = "mcsctl: already set, and left as they are: allowed-licences, api-port, compose-file, copy-interval, display-name, " +
		"exchange-folder, infra-clone, offsite-store, offsite-store-id, ssh-name, stack, terrain-offsite-store, terrain-offsite-store-id; change one with `mcsctl config set <key> <value>`\n"
	for _, tt := range []struct {
		args []string
		says string
	}{
		{[]string{"install"}, ""},
		{installArgs, kept},
	} {
		if code, _, stderr := o.run(tt.args...); code != 0 || stderr != tt.says {
			t.Errorf("%v: exit %d, stderr %q, want %q", tt.args, code, stderr, tt.says)
		}
		if got := o.read(o.places.Config); got != want {
			t.Errorf("after %v the config is:\n%s\nwant:\n%s", tt.args, got, want)
		}
	}
	if got := len(o.server.watchLogs); got != 3 {
		t.Errorf("three installs set up the watch %d times", got)
	}
}

func TestInstallSaysWhenTheHourlyWatchIsNotSetUp(t *testing.T) {
	o := newOwner(t)
	o.server.watchErr = errors.New("launchctl says no")
	code, stdout, stderr := o.run(installArgs...)
	want := "mcsctl: the config is written, but the hourly watch isn't set up; run mcsctl install again once this is put right: launchctl says no\n"
	if code != 1 || stdout != "The config is in "+o.places.Config+"\n" || stderr != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	golden(t, "config.json", o.read(o.places.Config))
}

// Only places is replaced, so what install gives the job is what main reads.
func TestInstallSetsUpTheHourlyWatch(t *testing.T) {
	o := newOwner(t)
	const path = "/opt/homebrew/bin:/usr/bin"
	t.Setenv("PATH", path)
	runner := &fakeRunner{outputs: []string{"", ""}}
	out := realOutside(runner)
	out.places = func() (files.Places, error) { return o.places, nil }
	var stdout, stderr bytes.Buffer
	if code := newApp(out).Run(installArgs, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stdout:\n%s\nstderr:\n%s", code, &stdout, &stderr)
	}
	jobs, err := filepath.Glob(filepath.Join(os.Getenv("HOME"), "Library", "LaunchAgents", "*"))
	if err != nil || len(jobs) != 1 {
		t.Fatalf("the LaunchAgents folder has %q, %v, want one file", jobs, err)
	}
	job := o.read(jobs[0])
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var escaped bytes.Buffer
	if err := xml.EscapeText(&escaped, []byte(program)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<string>" + o.places.Log + "</string>", "<string>" + path + "</string>", "<string>" + escaped.String() + "</string>"} {
		if !strings.Contains(job, want) {
			t.Errorf("the job has no %s:\n%s", want, job)
		}
	}
	if len(runner.ran) != 2 || runner.ran[0].Name != "launchctl" || runner.ran[1].Name != "launchctl" {
		t.Fatalf("ran %q, want launchctl twice and nothing else", runner.ran)
	}
	if want := []string{"bootstrap", "gui/" + strconv.Itoa(os.Getuid()), jobs[0]}; !slices.Equal(runner.ran[1].Args, want) {
		t.Errorf("launchctl bootstrap got %q, want %q", runner.ran[1].Args, want)
	}
}

func TestConfigShowsWhatIsNotSet(t *testing.T) {
	o := installed(t)
	o.edit("  \"ssh-name\": \"block\",\n", "")
	code, stdout, stderr := o.run("config")
	if code != 1 || !strings.HasPrefix(stdout, "ssh-name                   (not set)\n") || !strings.HasSuffix(stderr, "\nssh-name isn't set\n") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestConfigSetChangesOneValue(t *testing.T) {
	o := installed(t)
	_, before, _ := o.run("config")
	code, stdout, stderr := o.run("config", "set", "copy-interval", "2d")
	if code != 0 || stdout != "copy-interval is now 2d\n" || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if _, after, _ := o.run("config"); after != strings.Replace(before, "36h", "2d", 1) {
		t.Errorf("before:\n%s\nafter:\n%s", before, after)
	}
}

func TestConfigSetRefusesABadValue(t *testing.T) {
	o := installed(t)
	want := o.read(o.places.Config)
	code, stdout, stderr := o.run("config", "set", "copy-interval", "often")
	says := "mcsctl: copy-interval is \"often\", which isn't a length of time: write it like 1d or 36h\n"
	if code != 1 || stdout != "" || stderr != says {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, says)
	}
	if got := o.read(o.places.Config); got != want {
		t.Errorf("the config changed to:\n%s", got)
	}
}

func TestConfigRefusesOtherArguments(t *testing.T) {
	for _, args := range [][]string{{"get"}, {"set"}, {"set", "stack"}, {"set", "display-name", "Block", "Party"}} {
		code, _, stderr := runOnEmpty(t, append([]string{"config"}, args...)...)
		if code != 2 || !strings.Contains(stderr, "`set <key> <value>`") {
			t.Errorf("config %v: exit %d, stderr %q", args, code, stderr)
		}
	}
}

// Every command but config and install uses the config. Each refuses a bad one
// before its own work starts.
func TestABadValueInTheFileStopsEachCommandThatUsesIt(t *testing.T) {
	o := installed(t)
	o.edit(`"36h"`, `"often"`)
	for _, args := range [][]string{{"release", "1.21.11"}, {"undo"}, {"backup"}, {"status"}, {"watch"}, {"install"}, {"config"}} {
		code, _, stderr := o.run(args...)
		if code != 1 || !strings.Contains(stderr, "\ncopy-interval is \"often\"") {
			t.Errorf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
	if got := len(o.server.watchLogs); got != 1 {
		t.Errorf("the watch was set up %d times, want only by the good install", got)
	}
	if code, _, stderr := o.run("config", "set", "copy-interval", "1d"); code != 0 || stderr != "" {
		t.Errorf("config set: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := o.run("config"); code != 0 || stderr != "" {
		t.Errorf("config, once put right: exit %d, stderr %q", code, stderr)
	}
}

// Without its quotes a value isn't JSON, so config set can't put it right
// either. The owner is told the setting and the line, and the file is left alone.
func TestAFileThatIsNotJSONNamesTheSettingToMendByHand(t *testing.T) {
	o := installed(t)
	o.edit(`"36h"`, `often`)
	want := o.read(o.places.Config)
	says := "mcsctl: the config in " + o.places.Config + " can't be read, and has to be mended by hand: line 5, at copy-interval, isn't JSON: "
	for _, args := range [][]string{{"status"}, {"config"}, {"install"}, {"config", "set", "copy-interval", "1d"}} {
		if code, stdout, stderr := o.run(args...); code != 1 || stdout != "" || !strings.HasPrefix(stderr, says) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want it to start with %q", args, code, stdout, stderr, says)
		}
	}
	if got := o.read(o.places.Config); got != want {
		t.Errorf("the config changed to:\n%s", got)
	}
	if got := len(o.server.watchLogs); got != 1 {
		t.Errorf("the watch was set up %d times, want only by the good install", got)
	}
}

func TestConfigSetPutsOneBadValueRightAndWarnsOfAnother(t *testing.T) {
	o := installed(t)
	o.edit(`"36h"`, `"often"`)
	o.edit(`"minecraft"`, `"Mine Craft"`)
	code, _, stderr := o.run("config", "set", "copy-interval", "1d")
	if code != 0 || !strings.Contains(stderr, "\nstack is \"Mine Craft\"") || strings.Contains(stderr, "copy-interval") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestWithoutAConfigCommandsPointAtInstall(t *testing.T) {
	for _, args := range [][]string{{"config"}, {"config", "set", "stack", "minecraft"}, {"status"}} {
		code, _, stderr := runOnEmpty(t, args...)
		if want := "mcsctl: there is no config yet; write it with `mcsctl install`\n"; code != 1 || stderr != want {
			t.Errorf("%v: exit %d, stderr %q, want %q", args, code, stderr, want)
		}
	}
}

func TestTheAPIKeyIsNotInTheConfig(t *testing.T) {
	const key = "s3cret-key"
	o := installed(t)
	if err := os.WriteFile(o.places.APIKey, []byte(key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Put in the config by mistake, it is refused, and not repeated.
	_, _, refused := o.run("config", "set", "doco-cd-api-key", key)
	code, stdout, stderr := o.run("config")
	if code != 0 {
		t.Errorf("exit %d", code)
	}
	for name, text := range map[string]string{
		"config set's refusal": refused, "config's output": stdout + stderr, "the config file": o.read(o.places.Config),
	} {
		if strings.Contains(text, key) {
			t.Errorf("%s has the key:\n%s", name, text)
		}
	}
}
