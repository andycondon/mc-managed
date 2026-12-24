//go:build slow

package run_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/andycondon/mc-managed/internal/run"
)

func sh(script, stdin string) run.Command {
	return run.Command{Name: "sh", Args: []string{"-c", script}, Stdin: stdin}
}

func TestAProgramsOutputAndExitCodeComeBack(t *testing.T) {
	t.Parallel()
	got, err := run.Exec{}.Run(t.Context(), sh("cat; echo no >&2; exit 3", "in"))
	if err != nil || got.ExitCode != 3 || string(got.Stdout) != "in" || string(got.Stderr) != "no\n" {
		t.Errorf("got exit %d, stdout %q, stderr %q, %v", got.ExitCode, got.Stdout, got.Stderr, err)
	}
}

func TestAProgramRunsInTheFolderItIsGiven(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "here"), []byte("found"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := run.Exec{}.Run(t.Context(), run.Command{Name: "cat", Args: []string{"here"}, Dir: folder})
	if err != nil || string(got.Stdout) != "found" {
		t.Errorf("got %q, %v", got.Stdout, err)
	}
}

func TestAProgramThatIsNotThereIsAnError(t *testing.T) {
	t.Parallel()
	_, err := run.Exec{}.Run(t.Context(), run.Command{Name: "no-such-program", Args: []string{"secret"}})
	if err == nil || !strings.HasPrefix(err.Error(), "no-such-program can't be run: ") || strings.Contains(err.Error(), "secret") {
		t.Errorf("got %v", err)
	}
}

func TestAProgramIsStoppedWhenItsTimeIsUp(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := (run.Exec{}).Run(ctx, sh("exec sleep 60", "")); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
}

// The time is bounded because the wait for the output is what is cut short: the
// error is the same when Run waits for the sleep to end.
func TestAStoppedProgramsChildDoesNotHoldRunUp(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	began := time.Now()
	_, err := run.Exec{}.Run(ctx, sh("sleep 30 & wait", ""))
	if took := time.Since(began); !errors.Is(err, context.DeadlineExceeded) || took > 20*time.Second {
		t.Errorf("got %v after %s", err, took)
	}
}

func TestAStoppedProgramCanCleanUp(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	started, lock := filepath.Join(folder, "started"), filepath.Join(folder, "lock")
	if err := syscall.Mkfifo(started, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		_, _ = os.ReadFile(started) // waits for the program to open it
		cancel()
	}()
	script := "cd '" + folder + "'; : > lock; trap 'rm lock; exit 0' TERM; : > started; sleep 30 >/dev/null 2>&1 & wait"
	if _, err := (run.Exec{}).Run(ctx, sh(script, "")); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the lock is still there: %v", err)
	}
}

func TestAProgramEndedByASignalIsAnError(t *testing.T) {
	t.Parallel()
	if _, err := (run.Exec{}).Run(t.Context(), sh("kill -9 $$", "")); err == nil {
		t.Error("got no error")
	}
}
