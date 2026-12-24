// Package run runs other programs and waits for them. It is the only package
// that imports os/exec, outside tests.
package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Command is a program to run.
type Command struct {
	Name  string
	Args  []string
	Dir   string // the folder it runs in, or "" for this program's own
	Stdin string // what the program reads
}

// Result is what a program that ran to its end left behind.
type Result struct {
	ExitCode int // 0 is success; a program that fails still gives a Result
	Stdout   []byte
	Stderr   []byte
}

// Runner runs a program and waits for it.
type Runner interface {
	// Run returns an error only when the program couldn't be run, or was
	// stopped. A non-zero exit code is not an error.
	Run(ctx context.Context, c Command) (Result, error)
}

// Exec is the Runner that runs programs on this machine, in this program's
// environment.
type Exec struct{}

// outputWait is how long a stopped program has to end before it is killed, and how
// long to wait for its output, which something it started may still hold open.
const outputWait = 5 * time.Second

// Run runs c, and stops it when ctx ends. It asks first, with SIGTERM, so that a
// program such as git can take its lock files away. Its error has the program's
// name, and never its arguments.
func (Exec) Run(ctx context.Context, c Command) (Result, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Dir = c.Dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(c.Stdin), &stdout, &stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = outputWait
	err := cmd.Run()
	result := Result{ExitCode: cmd.ProcessState.ExitCode(), Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	var exit *exec.ExitError
	var start *exec.Error
	switch {
	case err == nil:
		return result, nil
	case ctx.Err() != nil:
		return Result{}, fmt.Errorf("%s was stopped: %w", c.Name, ctx.Err())
	case errors.As(err, &exit) && exit.Exited():
		return result, nil
	case errors.As(err, &start):
		return Result{}, fmt.Errorf("%s can't be run: %w", c.Name, start.Err)
	default:
		return Result{}, fmt.Errorf("%s: %w", c.Name, err)
	}
}
