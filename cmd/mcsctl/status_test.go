package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// unreached is a host's error for no answer.
var unreached = report.Unreached("ssh can't connect")

func at(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 30, 0, 0, time.UTC) }

// well is a report with nothing in it that needs attention.
func well() wire.Status {
	return wire.Status{
		At:    at(22, 21),
		Game:  wire.GameUp,
		World: wire.World{Version: &wire.GameVersion{Name: "1.21.11", DataVersion: 4671}, LastStop: wire.StopClean},
		// The newest isn't last.
		Snapshots:   []wire.Snapshot{{ID: "a", Time: at(21, 3)}, {ID: "b", Time: at(22, 3)}, {ID: "c", Time: at(20, 3)}},
		FreeDisk:    412_340_000_000,
		OffsiteCopy: &wire.Copied{At: at(21, 14), BackupAt: at(21, 3)},
	}
}

// ready is an owner's machine after a good install, with the API's key in place.
func ready(t *testing.T) owner {
	t.Helper()
	o := installed(t)
	if err := os.WriteFile(o.places.APIKey, []byte("s3cret-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	o.server.Status = well()
	return o
}

// status runs `mcsctl status`, and checks its exit code and that it wrote
// nothing to stderr.
func (o owner) status(code int) string {
	o.t.Helper()
	got, stdout, stderr := o.run("status")
	if got != code || stderr != "" {
		o.t.Errorf("status: exit %d, want %d, stderr %q", got, code, stderr)
	}
	return stdout
}

func TestStatusWhenAllIsWell(t *testing.T) {
	o := ready(t)
	before := o.read(o.places.Config)
	golden(t, "status-well.txt", o.status(0))
	if got := o.read(o.places.Config); got != before {
		t.Errorf("the config changed to:\n%s", got)
	}
	if o.read(o.places.LastReport) == "" {
		t.Error("the report wasn't kept")
	}
}

// Which problems raise a warning is package report's to test.
func TestStatusShowsEveryWarningAndFails(t *testing.T) {
	o := ready(t)
	o.server.Status = wire.Status{
		At: at(22, 21), Game: wire.GameDown, World: wire.World{LastStop: wire.StopCut},
		Warnings: []wire.Warning{{ID: wire.WarningBackupOld, Text: "the newest backup is too old"}, {ID: wire.WarningCopyOld, Text: "there is no offsite copy"}},
	}
	golden(t, "status-warnings.txt", o.status(1))
}

// Whatever is wrong with the infra repo, the host's own report still shows.
func TestStatusShowsTheReportWhenTheInfraRepoCannotBeRead(t *testing.T) {
	o := ready(t)
	o.server.heldErr = errors.New("git can't be run")
	well, err := testdata.ReadFile("testdata/status-well.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := "mcsctl can't tell whether the game is held: git can't be run\n" + string(well)
	if got := o.status(1); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestStatusWhileAJobRunsShowsTheLastReport(t *testing.T) {
	o := ready(t)
	o.status(0)
	kept := o.read(o.places.LastReport)
	o.server.Job, o.server.Status = "backup", wire.Status{}
	golden(t, "status-job.txt", o.status(0))
	if got := o.read(o.places.LastReport); got != kept {
		t.Errorf("the last report changed to:\n%s", got)
	}
}

func TestStatusWhenTheHostCannotBeReachedShowsTheLastReport(t *testing.T) {
	o := ready(t)
	o.server.Err = unreached
	if got, want := o.status(1), "mcsctl can't reach Block Party: ssh can't connect\nThere is no earlier report to show.\n"; got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	o.server.Err = nil
	o.status(0)
	o.server.Err = unreached
	golden(t, "status-unreached.txt", o.status(1))
}

// block is the host's ssh name in installArgs.
func TestStatusCallsTheHostByItsDisplayName(t *testing.T) {
	for _, tt := range []struct{ line, shown string }{
		{"  \"display-name\": \"Block Party\",\n", "Block Party"},
		{"", "the server"},
	} {
		for name, change := range map[string]func(*server){
			"a new report": func(*server) {},
			"a job":        func(s *server) { s.Job = "backup" },
			"unreached":    func(s *server) { s.Err = unreached },
			"no report":    func(s *server) { s.Err = errors.New("its status job failed") },
		} {
			o := ready(t)
			o.edit("  \"display-name\": \"Block Party\",\n", tt.line)
			change(o.server)
			_, stdout, stderr := o.run("status")
			if !strings.Contains(stdout, tt.shown) || strings.Contains(stdout+stderr, "block") {
				t.Errorf("%s, called %s: stdout:\n%s\nstderr:\n%s", name, tt.shown, stdout, stderr)
			}
		}
	}
}

func TestStatusSaysWhatToMendOnThisMachine(t *testing.T) {
	for name, tt := range map[string]struct {
		spoil func(owner) error
		want  string
	}{
		"no key":          {func(o owner) error { return os.Remove(o.places.APIKey) }, "mcsctl: there is no key for Doco-CD's API yet: "},
		"more than a key": {func(o owner) error { return os.WriteFile(o.places.APIKey, []byte("s3cret-key\ns3cret-too\n"), 0o600) }, "should hold the key for Doco-CD's API, and nothing else\n"},
	} {
		o := ready(t)
		if err := tt.spoil(o); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := o.run("status")
		if code != 1 || stdout != "" || !strings.Contains(stderr, tt.want) || strings.Contains(stderr, "s3cret") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want it to have %q", name, code, stdout, stderr, tt.want)
		}
	}
}

// fakeRunner stands in for ssh and git on this machine. It answers each command
// with the next output, and keeps the commands.
type fakeRunner struct {
	outputs []string
	ran     []run.Command
}

func (r *fakeRunner) Run(_ context.Context, c run.Command) (run.Result, error) {
	if len(r.ran) == len(r.outputs) {
		return run.Result{}, errors.New("no output left")
	}
	r.ran = append(r.ran, c)
	return run.Result{Stdout: []byte(r.outputs[len(r.ran)-1])}, nil
}

// Every setting from installArgs, and the key, reaches the command that needs it,
// and nothing run is Docker's. The commands in full are for the tests of packages
// host and infra.
func TestStatusReachesTheHostAndTheInfraRepoByTheConfig(t *testing.T) {
	o := ready(t)
	status, err := versioned.Encode(wire.StatusFormat, well())
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{outputs: []string{"{}\n200", "{}\n200", string(status), "services: {minecraft: {}}"}}
	out := realOutside(runner)
	out.places = func() (files.Places, error) { return o.places, nil }
	var stdout, stderr bytes.Buffer
	if code := newApp(out).Run([]string{"status"}, &stdout, &stderr); code != 0 {
		t.Errorf("exit %d, stdout:\n%s\nstderr:\n%s", code, &stdout, &stderr)
	}
	want := []struct {
		program string
		has     []string
	}{
		{"ssh", []string{" block ", ":8080/", "stack=minecraft", "s3cret-key"}},
		{"ssh", []string{" block ", ":8080/", "/minecraft-status-1/", "s3cret-key"}},
		{"ssh", []string{" block ", "/srv/minecraft/exchange/"}},
		{"git", []string{"/home/sam/infra", "hosts/block/minecraft/compose.yaml"}},
	}
	if len(runner.ran) != len(want) {
		t.Fatalf("ran %d commands, want %d:\n%q", len(runner.ran), len(want), runner.ran)
	}
	for i, c := range runner.ran {
		all := strings.Join(append([]string{c.Name}, c.Args...), " ") + "\n" + c.Stdin
		if c.Name != want[i].program || strings.Contains(strings.ToLower(all), "docker") {
			t.Errorf("command %d is %q, want %s and nothing of Docker's", i+1, all, want[i].program)
		}
		for _, has := range want[i].has {
			if !strings.Contains(all, has) {
				t.Errorf("command %d is %q, want it to have %q", i+1, all, has)
			}
		}
	}
}

func TestStatusWarnsWhenTheLastReportCannotBeRead(t *testing.T) {
	o := ready(t)
	o.status(0)
	if err := os.WriteFile(o.places.LastReport, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	o.server.Err = unreached
	code, stdout, stderr := o.run("status")
	if code != 1 || !strings.Contains(stdout, "There is no earlier report to show.") || !strings.Contains(stderr, "can't be read") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	o.server.Err = nil
	o.status(0) // a new one takes its place
}

func TestStatusSaysNothingOfAnOlderUpdate(t *testing.T) {
	o := ready(t)
	if err := writeLastUpdate(o.places.LastUpdate, lastUpdate{From: "0.1.0", To: "0.2.0", At: at(21, 3)}); err != nil {
		t.Fatal(err)
	}
	// As after `mcsctl update` brought a newer one still.
	o.self.Version = "0.3.0"
	golden(t, "status-well.txt", o.status(0))
}

func TestStatusOnlyWarnsOfAnUpdateItCannotRead(t *testing.T) {
	o := ready(t)
	if err := os.MkdirAll(filepath.Dir(o.places.LastUpdate), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.places.LastUpdate, []byte("not a record"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := o.run("status")
	want := "mcsctl: warning: the last update, in " + o.places.LastUpdate + ", can't be read, and deleting that file stops this warning: "
	if code != 0 || !strings.HasPrefix(stderr, want) {
		t.Errorf("exit %d, stderr %q, want %q", code, stderr, want)
	}
	golden(t, "status-well.txt", stdout)
}

func TestStatusWarnsOfTheTerrainAndFails(t *testing.T) {
	o := ready(t)
	o.server.Status.Terrain = &wire.Terrain{
		LastRun: &wire.Run{At: at(22, 4), Outcome: wire.OutcomeRefused, Failure: wire.FailureNoStore},
	}
	o.server.Status.Warnings = []wire.Warning{
		{ID: wire.WarningTerrainFailed, Text: "the last terrain backup failed: the terrain store is missing"},
		{ID: wire.WarningTerrainStoreMissing, Text: "the terrain store is missing"},
		{ID: wire.WarningTerrainCopyOld, Text: "the terrain's offsite copy is overdue"},
	}
	golden(t, "status-terrain.txt", o.status(1))
}

func TestStatusTellsOfAFailedTerrainCopy(t *testing.T) {
	o := ready(t)
	o.server.Status.Terrain = &wire.Terrain{}
	failed := report.FailedCopy{At: at(22, 14), Why: "the offsite copy of the terrain failed: the cloud refused it"}
	if err := writeTerrainFailure(o.places.TerrainCopy, failed); err != nil {
		t.Fatal(err)
	}
	want := "  - " + failed.Why + "\n    Put right what it says, then run `mcsctl watch` on the Mac that makes the copies: it tries again if a copy is due.\n"
	for _, err := range []error{nil, unreached} {
		o.server.Err = err
		if got := o.status(1); !strings.Contains(got, want) {
			t.Errorf("host error %v: got:\n%s\nwant in it:\n%s", err, got, want)
		}
	}
}

func TestStatusOnlyWarnsOfAFailedTerrainCopyItCannotRead(t *testing.T) {
	o := ready(t)
	if err := writeTerrainFailure(o.places.TerrainCopy, report.FailedCopy{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.places.TerrainCopy, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := o.run("status")
	if code != 0 || !strings.Contains(stderr, o.places.TerrainCopy) || !strings.Contains(stderr, "can't be read") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	golden(t, "status-well.txt", stdout)
}

func TestARemovedTerrainFailureIsGone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "terrain-copy.json")
	if err := removeTerrainFailure(path); err != nil {
		t.Fatalf("with none: %v", err)
	}
	failed := report.FailedCopy{At: at(22, 14), Why: "no room"}
	if err := writeTerrainFailure(path, failed); err != nil {
		t.Fatal(err)
	}
	if got, err := readTerrainFailure(path); err != nil || got == nil || *got != failed {
		t.Errorf("got %+v, %v", got, err)
	}
	if err := removeTerrainFailure(path); err != nil {
		t.Fatal(err)
	}
	if got, err := readTerrainFailure(path); err != nil || got != nil {
		t.Errorf("after removing it: got %+v, %v", got, err)
	}
}

func TestStatusOfAnOlderGuardSaysNothingOfTerrain(t *testing.T) {
	o := served(t, &olderGuard{report: frozen(t, "status.json")})
	failed := report.FailedCopy{At: at(22, 14), Why: "the offsite copy of the terrain failed: the cloud refused it"}
	if err := writeTerrainFailure(o.places.TerrainCopy, failed); err != nil {
		t.Fatal(err)
	}
	if got := o.status(1); strings.Contains(strings.ToLower(got), "terrain") {
		t.Errorf("got:\n%s", got)
	}
}
