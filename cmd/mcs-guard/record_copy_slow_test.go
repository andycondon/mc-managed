//go:build slow

package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/guard/join/jointest"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/slowtest"
)

func TestRecordCopyTellsARunningGame(t *testing.T) {
	t.Parallel()
	out := stopped(t, &fakeRestic{}, nil)
	offsiteCopy(t, out, night.Add(-73*time.Hour))
	if code, _, stderr := backUp(out); code != 0 {
		t.Fatalf("a good backup: exit %d, stderr %q", code, stderr)
	}
	level := filepath.Join(out.data, "worlds", "main")
	lock := filepath.Join(level, "session.lock")
	worldtest.Write(t, "☃", lock)
	slowtest.Play(t, lock)
	game := jointest.Start(t, level)
	out.ping = func(context.Context) error { return nil }
	out.console = func(ctx context.Context, password, command string) (string, error) {
		if password != good["RCON_PASSWORD"] {
			t.Errorf("the console was given the password %q", password)
		}
		return game.Ask(ctx, command)
	}

	offsiteCopy(t, out, night)
	if code, stdout, stderr := recordCopy(out); code != 0 || stdout != "The join message has the offsite copy's new date.\n" || stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got, want := game.Joined(t), "Last backup: Dec 22. Offsite copy: Dec 22."; got != want {
		t.Errorf("a player is shown %q, want %q", got, want)
	}

	out.console = func(context.Context, string, string) (string, error) {
		return "", errors.New("the game's console can't be reached")
	}
	if code, stdout, stderr := recordCopy(out); code != 1 || stdout != "" || !strings.Contains(stderr, "the running game couldn't be told") {
		t.Errorf("a console that fails: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	out.ping = func(context.Context) error { return errors.New("the game doesn't answer") }
	out.console = func(context.Context, string, string) (string, error) {
		t.Error("the console of a silent game was asked")
		return "", nil
	}
	if code, stdout, stderr := recordCopy(out); code != 0 || !strings.Contains(stdout, "doesn't answer") || stderr != "" {
		t.Errorf("a silent game: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
