package restic_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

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
