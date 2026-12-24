package prism

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/andycondon/mc-managed/internal/run"
)

const openLimit = 30 * time.Second // for the open call

// Start asks Prism Launcher to start the instance's game and join the server at
// address, and returns once that game is running. With address "", the game joins
// no server. It looks for the game itself: Prism reports success even when no game
// started.
func (l Launcher) Start(ctx context.Context, i Instance, address string) error {
	args := []string{"--launch", filepath.Base(i.Folder)}
	if address != "" {
		args = append(args, "--server", address)
	}
	if err := l.askPrism(ctx, args...); err != nil {
		return err
	}
	wait, cancel := context.WithTimeout(ctx, l.StartLimit)
	defer cancel()
	seen := false // whether Prism has been seen open
	for {
		// Prism is looked for first, so a game that it starts as it closes is still seen.
		open, err := l.Open(wait)
		playing := false
		if err == nil {
			playing, err = l.Playing(wait, i)
		}
		switch {
		case err != nil && wait.Err() != nil:
			return stoppedWaiting(wait)
		case err != nil:
			return err
		case playing:
			return nil
		case seen && !open:
			return errors.New("the game didn't start, and Prism Launcher has closed: open it and look at its window for why")
		}
		seen = seen || open
		select {
		case <-wait.Done():
			return stoppedWaiting(wait)
		case <-time.After(l.Pause):
		}
	}
}

// askPrism starts Prism Launcher with args. The program open hands them over and ends
// at once, and -n makes it do so when Prism is open already.
func (l Launcher) askPrism(ctx context.Context, args ...string) error {
	limited, cancel := context.WithTimeout(ctx, openLimit)
	defer cancel()
	args = append([]string{"-n", "-b", "org.prismlauncher.PrismLauncher", "--args"}, args...)
	got, err := l.Runner.Run(limited, run.Command{Name: "open", Args: args})
	if err == nil && got.ExitCode != 0 {
		err = fmt.Errorf("open failed with exit code %d", got.ExitCode)
	}
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return stoppedWaiting(ctx)
	}
	return fmt.Errorf("Prism Launcher can't be opened, so install it and launch again: %w", err)
}

// stoppedWaiting is the error of a start whose ctx has ended: at a deadline the
// game didn't start in time, and otherwise the caller gave up.
func stoppedWaiting(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("the game didn't start: look at Prism Launcher's window for why")
	}
	return ctx.Err()
}
