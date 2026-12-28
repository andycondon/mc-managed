package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcsctl/config"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/offsite/offsitetest"
	"github.com/andycondon/mc-managed/internal/wire"
)

// frozen is one of the older mcs-guard's messages.
func frozen(t *testing.T, name string) []byte {
	t.Helper()
	data, err := testdata.ReadFile("testdata/older-guard/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// changed is a frozen message with one thing in it put another way.
func changed(t *testing.T, message []byte, from, to string) []byte {
	t.Helper()
	if !bytes.Contains(message, []byte(from)) {
		t.Fatalf("the message has no %s:\n%s", from, message)
	}
	return bytes.Replace(message, []byte(from), []byte(to), 1)
}

// served is an owner whose server runs the older mcs-guard.
func served(t *testing.T, guard *olderGuard) owner {
	t.Helper()
	o := ready(t)
	o.guard = guard
	return o
}

// olderGuardStatus runs `mcsctl status`, and says what is wrong when it doesn't
// exit as it should, writes to stderr, or leaves out one of the lines.
func olderGuardStatus(o owner, code int, lines ...string) error {
	got, stdout, stderr := o.run("status")
	missing := slices.DeleteFunc(slices.Clone(lines), func(line string) bool {
		return strings.Contains(stdout, line+"\n")
	})
	if got == code && stderr == "" && len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("%s: status: exit %d, want %d, stderr %q, missing %q in:\n%s",
		olderGuardFault, got, code, stderr, missing, stdout)
}

// olderGuardReadsWord asks the real host for the older mcs-guard's report, and
// says what is wrong when mcsctl doesn't read the word in it as the value it goes
// by. got picks that value from the report.
func olderGuardReadsWord(report []byte, word, value string, got func(wire.Status) string) error {
	c := config.Config{SSHName: "block", Stack: "minecraft", ExchangeFolder: "/srv/minecraft/exchange"}
	_, status, err := realOutside(&olderGuard{report: report}).host(c, "key").Ask(context.Background())
	if err != nil {
		return fmt.Errorf("%s: a report with the word %q: %w", olderGuardFault, word, err)
	}
	if read := got(status); read != value {
		return fmt.Errorf("%s: it reads the word %q as %q, not as %q", olderGuardFault, word, read, value)
	}
	return nil
}

// olderGuardReadsWords says what is wrong when mcsctl doesn't know one of the
// words that the older mcs-guard writes.
func olderGuardReadsWords(t *testing.T) error {
	t.Helper()
	up, down := frozen(t, "status.json"), frozen(t, "status-down.json")
	game := func(s wire.Status) string { return string(s.Game) }
	lastStop := func(s wire.Status) string { return string(s.World.LastStop) }
	outcome := func(s wire.Status) string { return string(s.LastRun[wire.RunUndo].Outcome) }
	var faults []error
	for _, tt := range []struct {
		report      []byte
		from        string // what the report has where the word goes
		word, value string
		got         func(wire.Status) string
	}{
		{up, `"game": "up"`, "up", string(wire.GameUp), game},
		{up, `"game": "up"`, "down", string(wire.GameDown), game},
		{up, `"game": "up"`, "silent", string(wire.GameSilent), game},
		{down, `"lastStop": "cut"`, "clean", string(wire.StopClean), lastStop},
		{down, `"lastStop": "cut"`, "cut", string(wire.StopCut), lastStop},
		{up, `"outcome": "refused"`, "done", string(wire.OutcomeDone), outcome},
		{up, `"outcome": "refused"`, "refused", string(wire.OutcomeRefused), outcome},
		{up, `"outcome": "refused"`, "failed", string(wire.OutcomeFailed), outcome},
	} {
		key, _, _ := strings.Cut(tt.from, ": ")
		report := changed(t, tt.report, tt.from, key+`: "`+tt.word+`"`)
		faults = append(faults, olderGuardReadsWord(report, tt.word, tt.value, tt.got))
	}
	return errors.Join(faults...)
}

func TestOlderGuardStatus(t *testing.T) {
	if err := olderGuardReadsWords(t); err != nil {
		t.Error(err)
	}
	report := frozen(t, "status.json")
	o := served(t, &olderGuard{report: report})
	if err := olderGuardStatus(o, 1,
		"  game                up",
		"  world               Minecraft 1.21.11",
		"  last backup         Dec 19, 2026 22:30",
		"  last offsite copy   Dec 19, 2026 09:30",
		"  free disk           412.3 GB",
		"  - the last undo failed: the release to go back to has no protected backup",
		"  - the newest backup is too old",
		"  - the newest offsite copy is too old",
	); err != nil {
		t.Error(err)
	}

	down := frozen(t, "status-down.json")
	for _, tt := range []struct {
		name   string
		report []byte
		lines  []string
	}{
		{"silent", changed(t, report, `"game": "up"`, `"game": "silent"`), []string{"  game                not answering"}},
		{"cut", down, []string{
			"  - the game is down, and its last stop was cut short, as after a crash",
			"  last backup         none",
			"  - the backup store is missing",
		}},
		{"down", changed(t, down, `"lastStop": "cut"`, `"lastStop": "clean"`), []string{
			"  game                down",
			"  - the game is down",
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o := served(t, &olderGuard{report: tt.report})
			if err := olderGuardStatus(o, 1, tt.lines...); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestOlderGuardRunsAJob(t *testing.T) {
	// A release or an undo waits minutes for a game that is up, so with a word
	// that mcsctl doesn't know, no job is started.
	if err := olderGuardReadsWords(t); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, after, outcome string
		succeeded            bool
		run                  wire.Run
		code                 int
	}{
		{"backup done", "backup-done.json", "succeeded", true,
			wire.Run{At: after, Outcome: wire.OutcomeDone, Backup: "new"}, 0},
		{"backup refused", "backup-refused.json", "failed", false,
			wire.Run{At: after, Outcome: wire.OutcomeRefused, Failure: wire.FailureCutShort}, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			newer := ready(t)
			newer.server.jobs.Ended = ended(tt.succeeded, tt.run)
			wantCode, wantOut, wantErr := newer.run("backup")

			o := served(t, &olderGuard{report: frozen(t, "backup-before.json"), after: frozen(t, tt.after), outcome: tt.outcome})
			code, stdout, stderr := o.run("backup")

			if wantCode != tt.code {
				t.Errorf("against a new mcs-guard: exit %d, want %d, stderr %q", wantCode, tt.code, wantErr)
			}
			if code != wantCode || stdout != wantOut || stderr != wantErr {
				t.Errorf("%s: backup: exit %d, stdout %q, stderr %q, want %d, %q, %q",
					olderGuardFault, code, stdout, stderr, wantCode, wantOut, wantErr)
			}
			if tt.succeeded {
				golden(t, "backup.txt", stdout)
			}
		})
	}

	release := func(o owner) (int, string, string) { return o.release("y\n", "26.4.1") }
	accepting := func(o owner) (int, string, string) { return o.release("y\n", "26.4.1", "--accept-cut-stop") }
	undo := func(o owner) (int, string, string) { return o.undo("y\n") }
	released := olderAsk{id: newID, version: "26.4.1", dataVersion: 5012}
	accepted := released
	accepted.acceptCutStop = true
	undone := olderAsk{id: newUndo, to: older}
	for _, tt := range []struct {
		name, job, before, after string
		owner                    func(*testing.T) owner // whose job ends as after says
		command                  func(owner) (int, string, string)
		code                     int
		golden                   string   // what stdout is, when the job is done
		says                     string   // what stderr has, when it isn't
		ask                      olderAsk // what the owner said yes to
		pin                      string   // the release whose pins are committed, when the job is done
		dataVersion              int
	}{
		{"release done", "protect", "release-before.json", "release-done.json",
			func(t *testing.T) owner { return releasing(t, wire.OutcomeDone, "") },
			release, 0, "release.txt", "", released, newID, 5012},
		{"release done with --accept-cut-stop", "protect", "release-before.json", "release-done.json",
			func(t *testing.T) owner { return releasing(t, wire.OutcomeDone, "") },
			accepting, 0, "release-accept-cut-stop.txt", "", accepted, newID, 5012},
		{"release refused", "protect", "release-before.json", "release-refused.json",
			func(t *testing.T) owner { return releasing(t, wire.OutcomeRefused, wire.FailureCutShort) },
			release, 1, "", "--accept-cut-stop", released, "", 0},
		{"undo done", "undo", "undo-before.json", "undo-done.json",
			func(t *testing.T) owner { return undoing(t, newUndo) },
			undo, 0, "undo.txt", "", undone, older, 4671},
		{"undo refused", "undo", "undo-before.json", "undo-refused.json",
			func(t *testing.T) owner {
				o := undoing(t, newUndo)
				o.server.jobs.Ended.Succeeded = false
				o.server.jobs.Ended.Status.LastRun[wire.RunUndo] = wire.Run{For: newUndo, At: after, Outcome: wire.OutcomeRefused, Failure: wire.FailureNothingToUndo}
				return o
			},
			undo, 1, "", "the release to go back to has no protected backup", undone, "", 0},
		{"undo failed", "undo", "undo-before.json", "undo-failed.json",
			func(t *testing.T) owner {
				o := undoing(t, newUndo)
				o.server.jobs.Ended.Succeeded = false
				o.server.jobs.Ended.Status.LastRun[wire.RunUndo] = wire.Run{For: newUndo, At: after, Outcome: wire.OutcomeFailed, Failure: wire.FailureUndoFailed, Backup: "a"}
				return o
			},
			undo, 1, "", "failed part way: the job's log there says why. ", undone, "", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			newer := tt.owner(t)
			wantCode, wantOut, wantErr := tt.command(newer)

			o := tt.owner(t)
			outcome := "succeeded"
			if tt.code != 0 {
				outcome = "failed"
			}
			o.guard = &olderGuard{
				report: frozen(t, tt.before), after: frozen(t, tt.after), outcome: outcome,
				asked: func() map[string]string { return o.server.repo.Asked },
			}
			code, stdout, stderr := tt.command(o)

			if wantCode != tt.code || !strings.Contains(wantErr, tt.says) {
				t.Errorf("against a new mcs-guard: exit %d, want %d, stderr %q, want %q", wantCode, tt.code, wantErr, tt.says)
			}
			if code != wantCode || stdout != wantOut || stderr != wantErr {
				t.Errorf("%s: exit %d, stdout %q, stderr %q, want %d, %q, %q",
					olderGuardFault, code, stdout, stderr, wantCode, wantOut, wantErr)
			}
			if ask, err := olderGuardReadsAsk(tt.job, o.server.repo.Asked); err != nil || ask != tt.ask {
				t.Errorf("%s: it was asked %+v, %v, want %+v", olderGuardFault, ask, err, tt.ask)
			}
			if tt.golden == "" {
				return
			}
			golden(t, tt.golden, stdout)
			if id, data, err := olderGuardReadsPins(o.server.pinned); err != nil || id != tt.pin || data != tt.dataVersion {
				t.Errorf("%s: it reads the pins %q and %d, %v, want %q and %d", olderGuardFault, id, data, err, tt.pin, tt.dataVersion)
			}
		})
	}
}

func TestOlderGuardThatCannotReadTheWorldKeepsTheGameHeld(t *testing.T) {
	newer := releasing(t, wire.OutcomeRefused, wire.FailureUnknown)
	wantCode, wantOut, wantErr := newer.release("y\n", "26.4.1")

	o := releasing(t, wire.OutcomeRefused, wire.FailureUnknown)
	o.guard = &olderGuard{
		report:  frozen(t, "release-before.json"),
		after:   changed(t, frozen(t, "release-refused.json"), `"cut-short"`, `"unknown"`),
		outcome: "failed",
		asked:   func() map[string]string { return o.server.repo.Asked },
	}
	code, stdout, stderr := o.release("y\n", "26.4.1")

	if wantCode != 1 || !strings.Contains(wantErr, "Look at the world before the game starts on it") {
		t.Errorf("against a new mcs-guard: exit %d, want 1, stderr %q", wantCode, wantErr)
	}
	if code != wantCode || stdout != wantOut || stderr != wantErr {
		t.Errorf("%s: release: exit %d, stdout %q, stderr %q, want %d, %q, %q",
			olderGuardFault, code, stdout, stderr, wantCode, wantOut, wantErr)
	}
	if want := []string{held}; !slices.Equal(o.messages(), want) {
		t.Errorf("%s: pushed %q, want %q", olderGuardFault, o.messages(), want)
	}
}

func TestOlderGuardReadsTheOffsiteCopy(t *testing.T) {
	newer := copying(t)
	wantCode, wantOut, wantErr := newer.run("watch")

	guard := &olderGuard{report: frozen(t, "backup-before.json")}
	o := copying(t)
	o.guard = guard
	code, stdout, stderr := o.run("watch")

	if code != wantCode || stdout != wantOut || stderr != wantErr {
		t.Errorf("%s: watch: exit %d, stdout %q, stderr %q, want %d, %q, %q",
			olderGuardFault, code, stdout, stderr, wantCode, wantOut, wantErr)
	}
	golden(t, "watch.txt", stdout)
	if guard.shown != "Dec 22" {
		t.Errorf("%s: players would see the offsite copy of %q, want Dec 22, from the record %s", olderGuardFault, guard.shown, guard.copied)
	}
}

func TestOlderGuardSaysWhyAJobDidNotSucceed(t *testing.T) {
	const inTheLog = "the job's log there says why"
	refused := frozen(t, "backup-refused.json")
	for word, tt := range map[string]struct{ outcome, why string }{
		"cut-short":       {"refused", "the game's last stop was cut short, so the world may be only half saved"},
		"damaged":         {"failed", "the backup store is damaged"},
		"newer":           {"refused", "a newer Minecraft saved the world"},
		"no-store":        {"refused", "the backup store is missing"},
		"not-asked":       {"refused", "nothing was asked of it"},
		"nothing-to-undo": {"refused", "the release to go back to has no protected backup"},
		"other":           {"failed", inTheLog},
		"out-of-room":     {"refused", "there isn't enough free disk"},
		"running":         {"refused", "the game was still running"},
		"undo-failed":     {"failed", inTheLog},
		"unknown":         {"refused", "it can't tell which Minecraft saved the world"},
		"wrong-store":     {"refused", "the backup store isn't the expected one"},
	} {
		t.Run(word, func(t *testing.T) {
			after := changed(t, refused, `"outcome": "refused"`, `"outcome": "`+tt.outcome+`"`)
			o := served(t, &olderGuard{
				report:  frozen(t, "backup-before.json"),
				after:   changed(t, after, `"cut-short"`, `"`+word+`"`),
				outcome: "failed",
			})
			code, _, stderr := o.run("backup")
			want := "the backup on Block Party " + tt.outcome + ": " + tt.why + ". " // what to do about it follows
			if code != 1 || !strings.Contains(stderr, want) {
				t.Errorf("%s: backup: exit %d, stderr %q, want 1 and %q", olderGuardFault, code, stderr, want)
			}
		})
	}
}

func TestOlderGuardsBackupsAreRead(t *testing.T) {
	guard := &olderGuard{snapshots: frozen(t, "snapshots.json")}
	stores := realOutside(guard).stores(config.Config{SSHName: "block"}, "/srv/minecraft/backups")
	backups, err := stores.Host.Backups(context.Background())
	if err != nil {
		t.Fatalf("%s: %v", olderGuardFault, err)
	}
	protection, releases := map[string]offsite.Protection{}, map[string]string{}
	for _, backup := range backups {
		protection[backup.Origin], releases[backup.Origin] = backup.Protection, backup.Release
	}
	want := map[string]offsite.Protection{"1f0c2d3e": offsitetest.Protection("2026-12-21"), "9a8b7c6d": {}}
	if !maps.Equal(protection, want) {
		t.Errorf("%s: backups protected as %+v, want %+v", olderGuardFault, protection, want)
	}
	played := map[string]string{"1f0c2d3e": "1.21.11-20261201-1530", "9a8b7c6d": "1.21.11-20261221-1530"}
	if !maps.Equal(releases, played) {
		t.Errorf("%s: backups last played on %q, want %q", olderGuardFault, releases, played)
	}
}

func TestOlderGuardFaultsAreNamed(t *testing.T) {
	t.Run("a report mcsctl can't read", func(t *testing.T) {
		o := served(t, &olderGuard{report: changed(t, frozen(t, "status.json"), `"format": 1`, `"format": 99`)})
		err := olderGuardStatus(o, 1, "  game                up")
		if err == nil || !strings.Contains(err.Error(), "the mcs-guard on the server wouldn't work with this mcsctl") {
			t.Errorf("a report in format 99: %v", err)
		}
	})
	t.Run("a word mcsctl doesn't know", func(t *testing.T) {
		report := changed(t, frozen(t, "status.json"), `"game": "up"`, `"game": "running"`)
		err := olderGuardReadsWord(report, "running", string(wire.GameUp), func(s wire.Status) string { return string(s.Game) })
		olderGuardNames(t, "a word of the game", err, `"running"`)
	})
	t.Run("a record the older one can't read", func(t *testing.T) {
		const record = `{"format": 1, "body": {"at": "2026-12-22T16:45:00-05:00", "backupAt": "2026-12-22T03:30:00Z"}}`
		for _, tt := range []struct{ name, from, to, part string }{
			{"a newer format", `"format": 1`, `"format": 2`, "format 2"},
			{"a renamed time", `"backupAt"`, `"newestAt"`, "`backupAt`"},
		} {
			_, err := olderGuardReadsCopy(changed(t, []byte(record), tt.from, tt.to))
			olderGuardNames(t, tt.name, err, tt.part)
		}
	})
	t.Run("a setting the older one doesn't know", func(t *testing.T) {
		for _, tt := range []struct {
			name, part string
			settings   map[string]string
		}{
			{"another name", "MCS_UNDO_BACK_TO", map[string]string{"MCS_UNDO_ID": newUndo, "MCS_UNDO_BACK_TO": older}},
			{"an ID with a space", "MCS_UNDO_TO", map[string]string{"MCS_UNDO_ID": newUndo, "MCS_UNDO_TO": "1.21.10 again"}},
		} {
			_, err := olderGuardReadsAsk("undo", tt.settings)
			olderGuardNames(t, tt.name, err, tt.part)
		}
	})
}

// olderGuardNames checks that the fault says it is one with the older mcs-guard,
// and which part of what mcsctl wrote it is about.
func olderGuardNames(t *testing.T, name string, err error, part string) {
	t.Helper()
	const sentence = "the mcs-guard on the server wouldn't work with this mcsctl"
	if err == nil || !strings.Contains(err.Error(), sentence) || !strings.Contains(err.Error(), part) {
		t.Errorf("%s: %v, want a fault about %s", name, err, part)
	}
}
