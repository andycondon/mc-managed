package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/wire"
)

// playArgs is `mcsctl install --play-only` with what launch needs, and no more.
var playArgs = []string{
	"install", "--play-only",
	"--pack", "light",
	"--game-address", "play.example.com",
}

// playing is a Mac after a good install that set it up only to play.
func playing(t *testing.T) owner {
	t.Helper()
	o := newOwner(t)
	if code, _, stderr := o.run(playArgs...); code != 0 {
		t.Fatalf("install: exit %d, stderr %q", code, stderr)
	}
	return o
}

// ownersSettings are some of the lines only the owner's install writes.
var ownersSettings = []string{`"ssh-name": "block"`, `"stack": "minecraft"`, `"offsite-store": "/home/sam/away/store"`}

func (o owner) showsPlayOnly(value string) {
	o.t.Helper()
	code, stdout, stderr := o.run("config")
	if code != 0 || stderr != "" || !strings.HasSuffix(stdout, "\nplay-only          "+value+"\n") {
		o.t.Errorf("config: exit %d, stderr %q, stdout:\n%s\nwant play-only %s", code, stderr, stdout, value)
	}
}

func TestInstallOnlyToPlayAsksOnlyForWhatLaunchNeeds(t *testing.T) {
	o := newOwner(t)
	code, stdout, stderr := o.run(playArgs...)
	want := "The config is in " + o.places.Config + "\nThis Mac is set up only to play\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Errorf("exit %d, stdout %q, want %q, stderr %q", code, stdout, want, stderr)
	}
	if len(o.server.watchLogs) != 0 {
		t.Error("the watch was set up")
	}
	o.showsPlayOnly("true")
	_, shown, _ := o.run("config")
	for _, line := range []string{"\ninfra-clone        (not set)\n", "\ncompose-file       (not set)\n"} {
		if !strings.Contains(shown, line) {
			t.Errorf("config:\n%s\nwant the line %q", shown, line)
		}
	}
}

func TestAnOwnersMacWithoutTheInfraSettingsIsSetToOnlyPlayWithNoWarning(t *testing.T) {
	o := installed(t)
	o.edit("  \"infra-clone\": \"/home/sam/infra\",\n", "")
	o.edit("  \"compose-file\": \"hosts/block/minecraft/compose.yaml\",\n", "")
	if code, _, stderr := o.run("config", "set", "play-only", "true"); code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	o.showsPlayOnly("true")
}

func TestInstallOnlyToPlayNamesOnlyWhatLaunchLacks(t *testing.T) {
	o := newOwner(t)
	code, stdout, stderr := o.run(playArgs[:len(playArgs)-2]...)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "\ngame-address isn't set") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	for _, s := range config.Settings() {
		if !s.ToPlay && strings.Contains(stderr, s.Key) {
			t.Errorf("stderr names %s, which launch doesn't need: %q", s.Key, stderr)
		}
	}
	if got := o.read(o.places.Config); got != "" {
		t.Errorf("a config was written:\n%s", got)
	}
	if len(o.server.watchLogs) != 0 || o.server.takeDowns != 0 {
		t.Errorf("the watch was set up %d times and taken away %d times", len(o.server.watchLogs), o.server.takeDowns)
	}
}

// Only places is replaced, so the job taken away is the one main would take away.
func TestAMacThatOnlyPlaysHasNoHourlyJob(t *testing.T) {
	o := newOwner(t)
	folder := filepath.Join(os.Getenv("HOME"), "Library", "LaunchAgents")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "mcsctl.watch.plist"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{outputs: []string{"", ""}}
	out := realOutside(runner)
	out.places = func() (files.Places, error) { return o.places, nil }
	bootout := []string{"bootout", "gui/" + strconv.Itoa(os.Getuid()) + "/mcsctl.watch"}
	for i, args := range [][]string{playArgs, {"install"}} {
		var stdout, stderr bytes.Buffer
		if code := newApp(out).Run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("%v: exit %d, stdout:\n%s\nstderr:\n%s", args, code, &stdout, &stderr)
		}
		if len(runner.ran) != i+1 {
			t.Fatalf("%v: ran %q, want %d commands in all", args, runner.ran, i+1)
		}
		if c := runner.ran[i]; c.Name != "launchctl" || !slices.Equal(c.Args, bootout) {
			t.Errorf("%v: ran %q, want launchctl %q", args, c, bootout)
		}
		jobs, err := filepath.Glob(filepath.Join(folder, "*"))
		if err != nil || len(jobs) != 0 {
			t.Errorf("%v: the LaunchAgents folder has %q, %v, want none", args, jobs, err)
		}
	}
}

func TestAMacSetUpOnlyToPlayLosesItsHourlyJob(t *testing.T) {
	for _, args := range [][]string{{"install", "--play-only"}, {"config", "set", "play-only", "true"}} {
		t.Run(strings.Join(append([]string{"mcsctl"}, args...), " "), func(t *testing.T) {
			o := installed(t)
			// The second time it is true already.
			for i := 1; i <= 2; i++ {
				if code, _, stderr := o.run(args...); code != 0 || stderr != "" {
					t.Fatalf("exit %d, stderr %q", code, stderr)
				}
				if o.server.takeDowns != i || len(o.server.watchLogs) != 1 {
					t.Errorf("run %d: the watch was taken away %d times and set up %d times", i, o.server.takeDowns, len(o.server.watchLogs))
				}
			}
			o.showsPlayOnly("true")
			got := o.read(o.places.Config)
			for _, want := range ownersSettings {
				if !strings.Contains(got, want) {
					t.Errorf("the config has no %s:\n%s", want, got)
				}
			}
		})
	}
}

func TestSayingWhenTheHourlyJobCanNotBeTakenAway(t *testing.T) {
	for _, tt := range []struct {
		args  []string
		again string
	}{
		{[]string{"install", "--play-only"}, "mcsctl install"},
		{[]string{"config", "set", "play-only", "true"}, "`mcsctl config set play-only true`"},
	} {
		o := installed(t)
		o.server.takeDownErr = errors.New("launchctl says no")
		code, _, stderr := o.run(tt.args...)
		want := "mcsctl: the config is written, but this Mac may still have the hourly job; run " + tt.again +
			" again once this is put right: launchctl says no\n"
		if code != 1 || stderr != want {
			t.Errorf("%v: exit %d, stderr %q, want %q", tt.args, code, stderr, want)
		}
		o.showsPlayOnly("true")
	}
}

func TestASettingLaunchLacksDoesNotKeepTheHourlyJob(t *testing.T) {
	o := installed(t)
	o.edit("  \"game-address\": \"play.example.com\",\n", "")
	code, _, stderr := o.run("config", "set", "play-only", "true")
	if code != 0 || !strings.Contains(stderr, "\ngame-address isn't set") || o.server.takeDowns != 1 {
		t.Errorf("exit %d, stderr %q, taken away %d times", code, stderr, o.server.takeDowns)
	}
}

func TestSettingPlayOnlyFalseStartsNoHourlyJob(t *testing.T) {
	for name, mac := range map[string]func(*testing.T) owner{"a Mac that only plays": playing, "the owner's Mac": installed} {
		t.Run(name, func(t *testing.T) {
			o := mac(t)
			takeDowns, setUps := o.server.takeDowns, len(o.server.watchLogs)
			code, _, stderr := o.run("config", "set", "play-only", "false")
			if code != 0 || !strings.Contains(stderr, "this doesn't set the hourly job up; `mcsctl install` does") {
				t.Errorf("exit %d, stderr %q", code, stderr)
			}
			// The owner's Mac has the job, so the note can't say there is none.
			if strings.Contains(stderr, "no hourly job") {
				t.Errorf("stderr says there is no job: %q", stderr)
			}
			if o.server.takeDowns != takeDowns || len(o.server.watchLogs) != setUps {
				t.Errorf("the watch was taken away %d more times and set up %d more", o.server.takeDowns-takeDowns, len(o.server.watchLogs)-setUps)
			}
		})
	}
}

func TestInstallOnlyToPlayOnAnOwnersMacThatLacksALaunchSetting(t *testing.T) {
	o := installed(t)
	o.edit("  \"game-address\": \"play.example.com\",\n", "")
	before := o.read(o.places.Config)
	code, _, stderr := o.run("install", "--play-only")
	if code != 1 || !strings.Contains(stderr, "nothing was written, so play-only is as it was") || !strings.Contains(stderr, "\ngame-address isn't set") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if o.read(o.places.Config) != before || o.server.takeDowns != 0 || len(o.server.watchLogs) != 1 {
		t.Errorf("the watch was taken away %d times and set up %d times; the config is\n%s", o.server.takeDowns, len(o.server.watchLogs), o.read(o.places.Config))
	}
	code, _, stderr = o.run("install", "--play-only", "--game-address", "play.example.com")
	if code != 0 || o.server.takeDowns != 1 || len(o.server.watchLogs) != 1 {
		t.Errorf("exit %d, stderr %q, taken away %d times and set up %d times", code, stderr, o.server.takeDowns, len(o.server.watchLogs))
	}
	o.showsPlayOnly("true")
}

func TestInstallPlayOnlyFalseSetsUpTheWatchOnceTheOwnersSettingsAreThere(t *testing.T) {
	o := playing(t)
	before := o.read(o.places.Config)
	code, _, stderr := o.run("install", "--play-only=false")
	if code != 1 || !strings.Contains(stderr, "nothing was written, so play-only is as it was") ||
		!strings.Contains(stderr, "\nssh-name isn't set") || o.read(o.places.Config) != before {
		t.Errorf("without the owner's settings: exit %d, stderr %q", code, stderr)
	}
	code, _, stderr = o.run(append(installArgs[:len(installArgs):len(installArgs)], "--play-only=false")...)
	if code != 0 || strings.Contains(stderr, "play-only") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if len(o.server.watchLogs) != 1 {
		t.Errorf("the watch was set up %d times, want once", len(o.server.watchLogs))
	}
	o.showsPlayOnly("false")
}

// refusal is all that an owner's command says on a Mac set up only to play.
const refusal = "mcsctl: this Mac is set up only to play, so it doesn't run the owner's commands\n"

// refuses runs one of the owner's commands, with a yes to any question, and
// checks that it refuses without reaching anything or changing anything.
func (o owner) refuses(args ...string) {
	o.t.Helper()
	infraAsked := false
	o.server.answer = "y\n"
	o.server.realInfra = func(config.Config) infraRepo {
		infraAsked = true
		return infraOf{o.server}
	}
	wantOut := ""
	if args[0] == "watch" {
		wantOut = watchStarted
	}
	code, stdout, stderr := o.run(args...)
	if code != 1 || stdout != wantOut || stderr != refusal {
		o.t.Errorf("%v: exit %d, stdout %q, want %q, stderr %q, want %q", args, code, stdout, wantOut, stderr, refusal)
	}
	if o.server.hostAsked || o.server.storesAsked || infraAsked {
		o.t.Errorf("%v: asked for the host %t, its stores %t and the infra repo %t", args, o.server.hostAsked, o.server.storesAsked, infraAsked)
	}
	o.changedNothing(strings.Join(args, " "))
}

var ownersCommands = [][]string{{"release", "1.21.12"}, {"undo"}, {"backup"}, {"status"}, {"watch"}}

func TestTheOwnersCommandsRefuseOnAMacThatOnlyPlays(t *testing.T) {
	for _, args := range ownersCommands {
		t.Run("mcsctl "+strings.Join(args, " "), func(t *testing.T) {
			playing(t).refuses(args...)
		})
	}
}

func TestBackupRefusesOnAnOwnersMacSetUpOnlyToPlay(t *testing.T) {
	o := ready(t)
	o.server.jobs.Ended = ended(true, wire.Run{At: after, Outcome: wire.OutcomeDone, Backup: "new"})
	if code, _, stderr := o.run("install", "--play-only"); code != 0 {
		t.Fatalf("install: exit %d, stderr %q", code, stderr)
	}
	o.refuses("backup")
}

func TestAMacThatOnlyPlaysHearsNothingOfAWrongSetting(t *testing.T) {
	const address = "  \"game-address\": \"play.example.com\",\n"
	for name, after := range map[string]string{"a bad value": "  \"game-address\": \"\",\n", "a missing one": ""} {
		t.Run(name, func(t *testing.T) {
			o := playing(t)
			o.edit(address, after)
			for _, args := range ownersCommands {
				o.refuses(args...)
			}
		})
	}
}
