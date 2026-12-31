package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/files"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite/offsitetest"
	"github.com/andycondon/mc-managed/internal/mcsctl/report"
	"github.com/andycondon/mc-managed/internal/mcsctl/restic"
	"github.com/andycondon/mc-managed/internal/run"
	"github.com/andycondon/mc-managed/internal/versioned"
	"github.com/andycondon/mc-managed/internal/wire"
)

// watchStarted is the first line of a run of watch: when it is, in the owner's zone.
const watchStarted = "mcsctl watch, Dec 22, 2026 16:45\n"

// awayID is the offsite store's ID in installArgs.
const awayID = "4f1c0a9be2d37586b0c1d2e3f4a5968778695a4b3c2d1e0ffedcba9876543210"

// copying is an owner's machine where an offsite copy can be made: the host's store has
// offsitetest's backups, and the offsite store has only the oldest.
func copying(t *testing.T) owner {
	t.Helper()
	o := ready(t)
	o.server.hostStore = offsite.HostStore{Folder: "/srv/minecraft/backups", ID: "1f0c", Keep: offsite.Retention{Daily: 7}}
	o.server.backups = offsitetest.Store{StoreID: "1f0c", All: offsitetest.Backups()}
	o.server.away = offsitetest.Store{StoreID: awayID, From: &o.server.backups, All: offsitetest.Backups()[:1]}
	return o
}

// terrainAwayID is the terrain's offsite store's ID in installArgs.
const terrainAwayID = "9b2e7d05c4a1386fe0d9c8b7a6f5e4d3c2b1a0998877665544332211ffeeddcc"

// copyingTerrain is copying with a job for the terrain: the host's terrain store has
// offsitetest's terrain backups, and the offsite one has only the older.
func copyingTerrain(t *testing.T) owner {
	t.Helper()
	o := copying(t)
	o.server.hasTerrain = true
	o.server.terrainStore = offsite.TerrainStore{Folder: "/srv/minecraft/terrain", ID: "7e4a"}
	o.server.terrain = offsitetest.Store{StoreID: "7e4a", All: offsitetest.TerrainBackups()}
	o.server.terrainAway = offsitetest.Store{StoreID: terrainAwayID, From: &o.server.terrain, All: offsitetest.TerrainBackups()[:1]}
	return o
}

// noTerrainSettings unsets the two settings of the terrain's offsite store.
func noTerrainSettings(o owner) {
	o.edit(",\n  \"terrain-offsite-store\": \"/home/sam/away/terrain\"", "")
	o.edit(",\n  \"terrain-offsite-store-id\": \""+terrainAwayID+"\"", "")
}

// hasOnlyTheNewTerrain reports whether the terrain's offsite store has only the new
// backup.
func hasOnlyTheNewTerrain(o owner) bool {
	all := o.server.terrainAway.All
	return len(all) == 1 && all[0].Origin == "t2"
}

func TestWatchCopiesTheTerrainBesideTheWorld(t *testing.T) {
	alone := copying(t)
	alone.run("watch")
	o := copyingTerrain(t)
	code, stdout, stderr := o.run("watch")
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "watch-terrain.txt", stdout)
	if !hasOnlyTheNewTerrain(o) {
		t.Errorf("the terrain's offsite store has %+v, want only the new backup", o.server.terrainAway.All)
	}
	if !reflect.DeepEqual(o.server.away.All, alone.server.away.All) {
		t.Errorf("the world's offsite store has %+v, want %+v", o.server.away.All, alone.server.away.All)
	}
	if !reflect.DeepEqual(o.server.copies.Recorded, alone.server.copies.Recorded) {
		t.Errorf("the host was told of %+v, want only the world's copy, %+v", o.server.copies.Recorded, alone.server.copies.Recorded)
	}
	if o.server.askedTerrain != "/srv/minecraft/terrain" {
		t.Errorf("the terrain's store was looked for in %q, want the folder that the infra repo names", o.server.askedTerrain)
	}
}

func TestOneCopyDoesNotHoldUpTheOther(t *testing.T) {
	broken := errors.New("git can't be run")
	full := errors.New("the disk is full")
	for name, tt := range map[string]struct {
		change       func(*server)
		world        bool // whether the world is copied, and else the terrain
		stderrPrefix string
		reason       error
	}{
		"the infra repo can't say of the terrain": {func(s *server) { s.terrainStoreErr = broken }, true, "mcsctl: the offsite copy of the terrain failed: ", broken},
		"the terrain can't be copied":             {func(s *server) { s.terrainAway.CopyErr = full }, true, "mcsctl: the offsite copy of the terrain failed: ", full},
		"the infra repo can't say of the world":   {func(s *server) { s.hostStoreErr = broken }, false, "mcsctl: the offsite copy failed: ", broken},
		"the world can't be copied":               {func(s *server) { s.away.CopyErr = full }, false, "mcsctl: the offsite copy failed: ", full},
	} {
		o := copyingTerrain(t)
		tt.change(o.server)
		code, stdout, stderr := o.run("watch")
		if code != 1 || !strings.HasPrefix(stderr, tt.stderrPrefix) || !strings.Contains(stderr, tt.reason.Error()) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want exit 1, %q and %q", name, code, stdout, stderr, tt.stderrPrefix, tt.reason)
		}
		world := len(o.server.away.All) == 4 && len(o.server.copies.Recorded) == 1
		if world != tt.world || hasOnlyTheNewTerrain(o) == tt.world {
			t.Errorf("%s: the offsite stores have %+v and %+v, want only the other one copied", name, o.server.away.All, o.server.terrainAway.All)
		}
	}
}

func TestWatchSaysNothingOfTerrainWithoutATerrainJob(t *testing.T) {
	for name, change := range map[string]func(owner){
		"with the terrain settings":    func(owner) {},
		"without the terrain settings": noTerrainSettings,
	} {
		t.Run(name, func(t *testing.T) {
			o := copying(t)
			change(o)
			code, stdout, stderr := o.run("watch")
			if code != 0 || stderr != "" {
				t.Errorf("exit %d, stderr %q", code, stderr)
			}
			golden(t, "watch.txt", stdout)
			if o.server.askedTerrain != "" {
				t.Errorf("a terrain store was asked for, in %q", o.server.askedTerrain)
			}
		})
	}
}

func TestWatchNamesTheSettingsThatATerrainJobNeeds(t *testing.T) {
	o := copyingTerrain(t)
	noTerrainSettings(o)
	code, stdout, stderr := o.run("watch")
	want := "mcsctl: the offsite copy of the terrain failed: "
	if code != 1 || !strings.HasPrefix(stderr, want) || !strings.Contains(stderr, "terrain-offsite-store ") || !strings.Contains(stderr, "terrain-offsite-store-id") {
		t.Errorf("exit %d, stdout %q, stderr %q, want exit 1, %q and both settings", code, stdout, stderr, want)
	}
	if len(o.server.copies.Recorded) != 1 || o.server.askedTerrain != "" {
		t.Errorf("the host was told of %+v, and the terrain's store looked for in %q, want the world's copy alone", o.server.copies.Recorded, o.server.askedTerrain)
	}
}

// terrainFailed is how a failure of the terrain's copy starts, also in status.
const terrainFailed = "the offsite copy of the terrain failed: "

// keptFailure returns what watch has kept of a failed try at the terrain's copy, or nil.
func keptFailure(t *testing.T, o owner) *report.FailedCopy {
	t.Helper()
	failed, err := readTerrainFailure(o.places.TerrainCopy)
	if err != nil {
		t.Fatal(err)
	}
	return failed
}

func TestATerrainCopyThatIsMadeEndsItsWarning(t *testing.T) {
	o := copyingTerrain(t)
	o.server.Status.Terrain = &wire.Terrain{}
	o.server.terrainAway.CopyErr = errors.New("the cloud\nrefused it")
	o.run("watch")
	if failed := keptFailure(t, o); failed == nil || !failed.At.Equal(time.Date(2026, 12, 22, 21, 45, 0, 0, time.UTC)) || !strings.HasPrefix(failed.Why, terrainFailed+"the cloud refused it. ") {
		t.Errorf("kept %+v, want why it failed, on one line, and when", failed)
	}
	if _, stdout, _ := o.run("status"); !strings.Contains(stdout, terrainFailed) {
		t.Errorf("status said:\n%s\nwant a warning of the failed copy", stdout)
	}

	o.server.terrainAway.CopyErr = nil
	if code, stdout, stderr := o.run("watch"); code != 0 || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if _, stdout, _ := o.run("status"); strings.Contains(stdout, terrainFailed) {
		t.Errorf("status said:\n%s\nwant no warning of a failed copy", stdout)
	}
	if told := o.server.copies.Terrain; len(told) != 1 || !told[0].BackupAt.Equal(offsitetest.Night(22)) {
		t.Errorf("the server was told of %+v, want the newest terrain backup", told)
	}
}

func TestATerrainCopyThatWaitsIsNoFailure(t *testing.T) {
	earlier := report.FailedCopy{At: at(22, 14), Why: terrainFailed + "the cloud refused it"}
	for name, busy := range map[string]func(*server){
		"the host's store":  func(s *server) { s.terrain.Busy = true },
		"the offsite store": func(s *server) { s.terrainAway.Busy = true },
		"the check":         func(s *server) { s.terrainAway.Damage = offsite.ErrInUse },
		"the removal":       func(s *server) { s.terrainAway.RemoveErr = offsite.ErrInUse },
	} {
		o := copyingTerrain(t)
		o.server.Status.Terrain = &wire.Terrain{}
		busy(o.server)
		code, stdout, stderr := o.run("watch")
		if failed := keptFailure(t, o); code != 0 || stderr != "" || failed != nil {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, kept %+v, want no failure", name, code, stdout, stderr, failed)
		}
		if _, stdout, _ := o.run("status"); strings.Contains(stdout, terrainFailed) {
			t.Errorf("%s: status said:\n%s\nwant no warning of a failed copy", name, stdout)
		}

		if err := writeTerrainFailure(o.places.TerrainCopy, earlier); err != nil {
			t.Fatal(err)
		}
		o.run("watch")
		if failed := keptFailure(t, o); failed == nil || *failed != earlier {
			t.Errorf("%s: kept %+v, want the earlier failure as it was", name, failed)
		}
	}
}

func TestATerrainDateThatCantBeLeftByARunThatWaitsIsNotKept(t *testing.T) {
	earlier := report.FailedCopy{At: at(22, 14), Why: terrainFailed + "the cloud refused it"}
	for name, before := range map[string]*report.FailedCopy{"nothing kept": nil, "an earlier failure": &earlier} {
		o := copyingTerrain(t)
		o.server.Status.Terrain = &wire.Terrain{}
		o.server.terrainAway.RemoveErr = offsite.ErrInUse
		o.server.copies.TerrainErr = errors.New("it is off")
		if before != nil {
			if err := writeTerrainFailure(o.places.TerrainCopy, *before); err != nil {
				t.Fatal(err)
			}
		}
		code, stdout, stderr := o.run("watch")
		if code != 1 || !strings.Contains(stderr, "the server couldn't be told of it: it is off") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want exit 1 and why the date wasn't left", name, code, stdout, stderr)
		}
		if failed := keptFailure(t, o); (failed == nil) != (before == nil) || failed != nil && *failed != *before {
			t.Errorf("%s: kept %+v, want %+v", name, failed, before)
		}
	}
}

func TestWatchKeepsAFailureToStartTheTerrainCopyUntilTheJobIsGone(t *testing.T) {
	for name, change := range map[string]func(owner){
		"the infra repo can't say": func(o owner) { o.server.terrainStoreErr = errors.New("git can't be run") },
		"the settings are unset":   noTerrainSettings,
	} {
		o := copyingTerrain(t)
		change(o)
		o.run("watch")
		if failed := keptFailure(t, o); failed == nil || !strings.HasPrefix(failed.Why, terrainFailed) {
			t.Errorf("%s: kept %+v, want the failure", name, failed)
		}
		o.server.hasTerrain, o.server.terrainStoreErr = false, nil
		if code, stdout, stderr := o.run("watch"); code != 0 || keptFailure(t, o) != nil {
			t.Errorf("%s: without the job: exit %d, stdout %q, stderr %q, kept %+v, want nothing kept", name, code, stdout, stderr, keptFailure(t, o))
		}
	}
}

// A folder that isn't empty, where the record should be, can't be read, written or
// removed.
func TestWatchOnlyWarnsOfATerrainRecordItCannotKeep(t *testing.T) {
	for name, tt := range map[string]struct {
		copyErr error
		code    int
		want    string
	}{
		"it can't be removed": {nil, 0, "its record couldn't be removed"},
		"it can't be written": {errors.New("the disk is full"), 1, "wasn't kept for mcsctl status"},
	} {
		o := copyingTerrain(t)
		o.server.terrainAway.CopyErr = tt.copyErr
		if err := os.MkdirAll(filepath.Join(o.places.TerrainCopy, "in-the-way"), 0o700); err != nil {
			t.Fatal(err)
		}
		if code, stdout, stderr := o.run("watch"); code != tt.code || !strings.Contains(stderr, tt.want) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want exit %d and %q", name, code, stdout, stderr, tt.code, tt.want)
		}
	}
}

// A record that can't be read may be of damage, so the offsite store is checked.
func TestWatchTakesAnUnreadableTerrainRecordForAFailure(t *testing.T) {
	o := copyingTerrain(t)
	o.run("watch")
	checked := o.server.terrainAway.Checked
	if err := os.MkdirAll(filepath.Dir(o.places.TerrainCopy), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.places.TerrainCopy, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	o.run("watch")
	if got := o.server.terrainAway.Checked; got != checked+1 || keptFailure(t, o) != nil {
		t.Errorf("checked %d times more, and kept %+v, want one check, and nothing kept", got-checked, keptFailure(t, o))
	}
}

func TestWatchMakesACopyAndTellsTheHost(t *testing.T) {
	o := copying(t)
	code, stdout, stderr := o.run("watch")
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	golden(t, "watch.txt", stdout)
	if want := []offsite.Retention{{Daily: 7}}; len(o.server.away.All) != 4 || !slices.Equal(o.server.away.Trims, want) {
		t.Errorf("the offsite store has %+v, trimmed to %+v, want 4 backups and one trim to %+v", o.server.away.All, o.server.away.Trims, want)
	}
	if o.server.askedFolder != "/srv/minecraft/backups" {
		t.Errorf("the host's store was looked for in %q, want the folder that the infra repo names", o.server.askedFolder)
	}
	told := o.server.copies.Recorded
	if len(told) != 1 || told[0].At.Format("2006-01-02 15:04 -0700") != "2026-12-22 16:45 -0500" || !told[0].BackupAt.Equal(offsitetest.Night(22)) {
		t.Errorf("the host was told of %+v, want one copy, made now in the owner's time zone, with the newest backup", told)
	}
}

func TestWatchMakesNoCopyWhenNoneIsDue(t *testing.T) {
	o := copying(t)
	o.edit(`"36h"`, `"3d"`)
	// The newest backup is over 36 hours old, so only the config's 3 days make no copy due.
	o.server.away.All = offsitetest.Backups()[:3]
	code, stdout, stderr := o.run("watch")
	want := watchStarted + "No offsite copy is due. The newest backup in the offsite store was made at Dec 20, 2026 23:00.\n"
	if code != 0 || stderr != "" || stdout != want {
		t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	if len(o.server.away.Trims) != 0 || len(o.server.copies.Recorded) != 0 {
		t.Errorf("trimmed to %+v, and told the host %+v, want neither", o.server.away.Trims, o.server.copies.Recorded)
	}
}

func TestWatchKeepsItsLogSmall(t *testing.T) {
	const newest = "the newest line\n"
	for name, tt := range map[string]struct {
		change func(owner)
		code   int
	}{
		"a good config": {func(owner) {}, 0},
		"a bad config":  {func(o owner) { o.edit(`"36h"`, `"often"`) }, 1},
	} {
		o := copying(t)
		tt.change(o)
		old := strings.Repeat("an old line\n", 100_000) + newest
		if err := os.WriteFile(o.places.Log, []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := o.run("watch")
		if code != tt.code || !strings.HasPrefix(stdout, watchStarted) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want exit %d after the time", name, code, stdout, stderr, tt.code)
		}
		if log := o.read(o.places.Log); len(log) > logLimit/2 || !strings.HasSuffix(log, newest) {
			t.Errorf("%s: the log is %d bytes, want at most %d, the newest line last", name, len(log), logLimit/2)
		}
	}
}

// keepingRunner keeps every command, the failed ones too. It answers with outputs in
// turn, and fails after the last.
type keepingRunner struct {
	outputs []string
	ran     []run.Command
}

func (r *keepingRunner) Run(_ context.Context, c run.Command) (run.Result, error) {
	r.ran = append(r.ran, c)
	if len(r.ran) > len(r.outputs) {
		return run.Result{}, errors.New("no output left")
	}
	return run.Result{Stdout: []byte(r.outputs[len(r.ran)-1])}, nil
}

// Nothing tells the owner of a problem but what watch prints: no Mac notification, and
// no record for one.
func TestWatchNotifiesNobody(t *testing.T) {
	warnings := well()
	warnings.Warnings = []wire.Warning{{ID: wire.WarningBackupOld, Text: "the newest backup is too old"}, {ID: wire.WarningCopyOld, Text: "there is no offsite copy"}}
	// answers is what ssh and git say when the host has that status, followed by restic's.
	answers := func(t *testing.T, status wire.Status, restic ...string) []string {
		t.Helper()
		encoded, err := versioned.Encode(wire.StatusFormat, status)
		if err = errors.Join(errSample, err); err != nil {
			t.Fatal(err)
		}
		// The last answer is git's for the terrain's job, which the sample doesn't have.
		outputs := append([]string{"{}\n200", "{}\n200", string(encoded), string(sample), string(sample)}, restic...)
		return append(outputs, string(sample))
	}
	storeID := `{"id":"` + awayID + `"}`
	backup := `[{"id":"d","time":"2026-12-22T04:00:00Z"}]`
	for name, tt := range map[string]struct {
		outputs []string
		code    int
		stdout  string
		stderr  string
		ssh     int
		report  bool // whether the last report is kept
	}{
		"two warnings":              {answers(t, warnings, storeID, backup), 0, "Needs attention:", "", 3, true},
		"the copy fails":            {answers(t, well(), storeID, `[]`, "{}"), 1, "Copying the backups", "the offsite copy failed", 3, true},
		"the host can't be reached": {nil, 1, "mcsctl watch, ", "can't reach Block Party", 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			o := ready(t)
			runner := &keepingRunner{outputs: tt.outputs}
			out := realOutside(runner)
			out.places = func() (files.Places, error) { return o.places, nil }
			out.now = func() time.Time { return time.Date(2026, 12, 22, 21, 45, 0, 0, time.UTC) }
			var stdout, stderr bytes.Buffer
			code := newApp(out).Run([]string{"watch"}, &stdout, &stderr)
			if code != tt.code || !strings.Contains(stdout.String(), tt.stdout) || !strings.Contains(stderr.String(), tt.stderr) {
				t.Errorf("exit %d, stdout:\n%s\nstderr:\n%s\nwant exit %d, %q and %q", code, &stdout, &stderr, tt.code, tt.stdout, tt.stderr)
			}
			ssh := 0
			for _, c := range runner.ran {
				switch c.Name {
				case "ssh":
					ssh++
				case "git", "restic":
				default:
					t.Errorf("ran %q, want only ssh, git and restic", c.Name)
				}
			}
			if ssh != tt.ssh {
				t.Errorf("ran ssh %d times, want %d:\n%q", ssh, tt.ssh, runner.ran)
			}
			want := []string{o.places.APIKey, o.places.Config}
			if tt.report {
				want = append(want, o.places.LastReport)
			}
			var got []string
			err := filepath.WalkDir(os.Getenv("HOME"), func(path string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					got = append(got, path)
				}
				return err
			})
			slices.Sort(got)
			slices.Sort(want)
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("got the files %q, %v, want %q", got, err, want)
			}
		})
	}
}

// lossWarning is what watch warns of when the host's store has lost one backup.
const lossWarning = "mcsctl: warning: nothing was taken away from the offsite store since the host's store has lost 1 of the backups that should still be in it. Find out why soon, since a later copy trims them once they are old enough: see docs/runbooks/backup-store.md in the mc-managed repo\n"

// The protection of the oldest backup had ended by the last backup job, and not yet when
// the newest backup on the host was made.
func TestWatchTakesTheHostsLastTrimFromItsLastGoodBackupJob(t *testing.T) {
	for name, tt := range map[string]struct {
		outcome wire.Outcome
		stderr  string
		trims   int
	}{
		"the job was done": {wire.OutcomeDone, "", 1},
		"the job failed":   {wire.OutcomeFailed, lossWarning, 0},
	} {
		o := copying(t)
		o.server.hostStore.Keep = offsite.Retention{Daily: 2}
		o.server.hostStore.KeepReleases = 3
		o.server.hostStore.ProtectFor = 20 * 24 * time.Hour
		o.server.backups.All = offsitetest.Backups()[1:3]
		o.server.Status.LastRun = map[wire.RunKind]wire.Run{wire.RunBackup: {At: at(22, 4), Outcome: tt.outcome}}
		code, stdout, stderr := o.run("watch")
		if code != 0 || stderr != tt.stderr || len(o.server.away.Trims) != tt.trims {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, trimmed to %+v, want %q and %d trims", name, code, stdout, stderr, o.server.away.Trims, tt.stderr, tt.trims)
		}
	}
}

func TestWatchFailsWhenThereIsNoGoodCopy(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*server)
		want   string
	}{
		"the host can't be reached": {func(s *server) { s.Err = unreached }, "mcsctl can't reach Block Party, so nothing was changed: ssh can't connect"},
		"the infra repo can't say":  {func(s *server) { s.hostStoreErr = errors.New("git can't be run") }, "the offsite copy failed: git can't be run"},
	} {
		o := copying(t)
		tt.change(o.server)
		if code, stdout, stderr := o.run("watch"); code != 1 || !strings.Contains(stderr, tt.want) || len(o.server.copies.Recorded) != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want %q, and the host not told", name, code, stdout, stderr, tt.want)
		}
		if errors.Is(o.server.Err, unreached) && len(o.server.away.All) != 1 {
			t.Errorf("%s: the offsite store has %+v, want only its one backup", name, o.server.away.All)
		}
	}
}

// Which problems raise a warning is package report's to test.
func TestWatchShowsTheHostsWarningsFirst(t *testing.T) {
	o := copying(t)
	o.server.Status.Warnings = []wire.Warning{{ID: wire.WarningBackupOld, Text: "the newest backup is too old"}, {ID: wire.WarningCopyOld, Text: "there is no offsite copy"}}
	if code, stdout, stderr := o.run("watch"); code != 0 || stderr != "" || !strings.HasPrefix(stdout, watchStarted+warned+"Copying the backups") {
		t.Errorf("exit %d, stdout %q, stderr %q, want the copy after %q", code, stdout, stderr, warned)
	}
}

func TestTheStoresAreTheConfigs(t *testing.T) {
	folder := t.TempDir()
	for location, isFolder := range map[string]bool{folder: true, "local:" + folder: true, "sftp:sam@away:/store": false} {
		stores := realOutside(&fakeRunner{}).stores(config.Config{SSHName: "block", OffsiteStore: location}, "/srv/minecraft/backups")
		away, ok := stores.Offsite.(restic.Offsite)
		if !ok || away.Location != location || away.From.Location != "sftp:block:/srv/minecraft/backups" || stores.Host != offsite.Store(away.From) {
			t.Errorf("%s: got %+v, want a copy to it from the host's store over ssh", location, stores)
		}
		if (stores.FreeDisk != nil) != isFolder {
			t.Errorf("%s: whether its free room is looked at is %v, want %v", location, stores.FreeDisk != nil, isFolder)
		} else if isFolder {
			if free, err := stores.FreeDisk(); err != nil || free <= 0 {
				t.Errorf("%s: got %d, %v, want the room there is", location, free, err)
			}
		}
	}
}

func TestTheTerrainStoresAreTheConfigs(t *testing.T) {
	folder := t.TempDir()
	for location, isFolder := range map[string]bool{folder: true, "local:" + folder: true, "sftp:sam@away:/terrain": false} {
		stores := realOutside(&fakeRunner{}).terrainStores(config.Config{SSHName: "block", TerrainOffsiteStore: location}, "/srv/minecraft/terrain")
		away, ok := stores.Offsite.(restic.Offsite)
		if !ok || away.Location != location || away.From.Location != "sftp:block:/srv/minecraft/terrain" || away.From.Name != "the host's terrain store" || stores.Host != offsite.Store(away.From) {
			t.Errorf("%s: got %+v, want a copy to it from the host's terrain store over ssh", location, stores)
		}
		if (stores.FreeDisk != nil) != isFolder {
			t.Errorf("%s: whether its free room is looked at is %v, want %v", location, stores.FreeDisk != nil, isFolder)
		} else if isFolder {
			if free, err := stores.FreeDisk(); err != nil || free <= 0 {
				t.Errorf("%s: got %d, %v, want the room there is", location, free, err)
			}
		}
	}
}
