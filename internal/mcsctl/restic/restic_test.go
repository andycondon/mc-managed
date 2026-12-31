package restic_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/mcsctl/offsite"
	"github.com/andycondon/mc-managed/internal/mcsctl/restic"
	"github.com/andycondon/mc-managed/internal/run"
)

// answer is a run.Runner that gives every call the same result, and keeps the last one.
type answer struct {
	result run.Result
	ran    run.Command
}

func (a *answer) Run(_ context.Context, c run.Command) (run.Result, error) {
	a.ran = c
	return a.result, nil
}

func stores(a *answer) restic.Offsite {
	return restic.Offsite{
		Store: restic.Store{Runner: a, Location: "/home/sam/away/store"},
		From:  restic.OnHost(a, "block", "/srv/minecraft/backups"),
	}
}

// mcs-guard writes none of the odd ones, but a change of tags that was cut off, or a hand, can.
func TestABackupsTagsSayHowItIsProtected(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	for name, tt := range map[string]struct {
		tags string
		want offsite.Protection
	}{
		"protected since a day":    {`"protected","protected-on=2026-12-20"`, offsite.Protection{On: true, Since: day(20)}},
		"not protected":            {`"release=1.21.11"`, offsite.Protection{}},
		"a day alone":              {`"protected-on=2026-12-20"`, offsite.Protection{}},
		"no day":                   {`"protected"`, offsite.Protection{On: true}},
		"a day that can't be read": {`"protected","protected-on=yesterday"`, offsite.Protection{On: true}},
		"two days":                 {`"protected-on=2026-12-22","protected","protected-on=2026-12-20"`, offsite.Protection{On: true, Since: day(22)}},
	} {
		a := &answer{result: run.Result{Stdout: []byte(`[{"id":"1f0c","tags":[` + tt.tags + `]}]`)}}
		if got, err := stores(a).Backups(t.Context()); err != nil || len(got) != 1 || got[0].Protection != tt.want {
			t.Errorf("%s: got %+v, %v, want the protection %+v", name, got, err, tt.want)
		}
	}
}

// A lock taken just before restic copy is too short a moment for a slow test to hit.
func TestACopyThatMeetsALockDoesNotWaitForIt(t *testing.T) {
	a := &answer{result: run.Result{ExitCode: 11, Stderr: []byte(`{"message_type":"exit_error","code":11,"message":"unable to create lock"}`)}}
	if err := stores(a).Copy(t.Context(), []string{"1f0c"}); !errors.Is(err, offsite.ErrInUse) {
		t.Errorf("got %v, want ErrInUse", err)
	}
	if args := strings.Join(a.ran.Args, " "); strings.Contains(args, "--retry-lock") {
		t.Errorf("ran restic %s, which waits for the lock", args)
	}
}

// A lock that is let go while restic waits is too short a moment for a slow test to hit.
func TestRemoveAndPruneWaitForTheLock(t *testing.T) {
	for name, call := range map[string]func(context.Context, restic.Offsite) error{
		"remove": func(ctx context.Context, s restic.Offsite) error { return s.Remove(ctx, []string{"1f0c"}) },
		"prune":  func(ctx context.Context, s restic.Offsite) error { return s.Prune(ctx) },
	} {
		a := &answer{}
		if err := call(t.Context(), stores(a)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !slices.Contains(a.ran.Args, "--retry-lock=5m") {
			t.Errorf("%s ran restic %q, which doesn't wait for the lock", name, a.ran.Args)
		}
	}
}

// With no ID, restic forget would have nothing but its flags to go by.
func TestRemovingNoBackupRunsNothing(t *testing.T) {
	a := &answer{}
	if err := stores(a).Remove(t.Context(), nil); err != nil || a.ran.Name != "" {
		t.Errorf("got %v after running %s %q, want nothing run", err, a.ran.Name, a.ran.Args)
	}
}

func TestTheHostsStoreIsReadOverSSHWithoutAskingForAPassword(t *testing.T) {
	a := &answer{}
	if err := stores(a).Copy(t.Context(), []string{"1f0c", "2e3d"}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"--repo=/home/sam/away/store", "--insecure-no-password", "--json", "--option=sftp.args=-o BatchMode=yes -o ConnectTimeout=10",
		"copy", "--quiet", "--from-repo=sftp:block:/srv/minecraft/backups", "--from-insecure-no-password", "1f0c", "2e3d",
	}
	if a.ran.Name != "restic" || !slices.Equal(a.ran.Args, want) {
		t.Errorf("ran %s %q, want restic %q", a.ran.Name, a.ran.Args, want)
	}
}

// block is the host's ssh name.
func TestAFailureNeverHasTheHostsSSHName(t *testing.T) {
	a := &answer{result: run.Result{ExitCode: 1, Stderr: []byte("subprocess ssh: ssh: Could not resolve hostname block\n" +
		`{"message_type":"exit_error","code":1,"message":"Fatal: unable to open repository at sftp:block:/srv/minecraft/backups: unable to start the sftp session"}`)}}
	const why = " failed with exit code 1: Fatal: unable to open repository at the host's store: unable to start the sftp session"
	if _, err := stores(a).From.ID(t.Context()); err == nil || err.Error() != "restic cat"+why {
		t.Errorf("reading the host's store: got %v, want %q", err, "restic cat"+why)
	}
	if err := stores(a).Copy(t.Context(), []string{"1f0c"}); err == nil || err.Error() != "restic copy"+why {
		t.Errorf("copying from it: got %v, want %q", err, "restic copy"+why)
	}
}

// Real restic gives no such answer, and reading one as "nothing is kept" would be wrong.
func TestAnAnswerAboutWhatIsKeptThatCantBeReadIsAnError(t *testing.T) {
	for name, stdout := range map[string]string{
		"nothing, where there may be backups": "",
		"no JSON":                             "keep 1 snapshots:",
		"no groups":                           "[]",
		"a group that keeps none":             `[{"keep":null}]`,
		"a backup with no ID":                 `[{"keep":[{"short_id":"1f0c"}]}]`,
	} {
		t.Run(name, func(t *testing.T) {
			a := &answer{result: run.Result{Stdout: []byte(stdout)}}
			if ids, err := stores(a).KeptByCounts(t.Context(), offsite.Retention{Daily: 1}); err == nil {
				t.Errorf("got %q, want an error", ids)
			}
		})
	}
}
