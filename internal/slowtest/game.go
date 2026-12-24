//go:build slow

package slowtest

import (
	"bufio"
	"io"
	"log"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"testing"
)

// playOn names the lock that this test program holds, when it stands in for the game. A
// process never meets its own lock, so the game has to be another process.
const playOn = "SLOWTEST_PLAY_ON"

// PlayWhenAsked is the other half of Play. A package that uses Play calls it first thing
// in its TestMain. In the process that stands in for the game it never returns.
func PlayWhenAsked() {
	path := os.Getenv(playOn)
	if path == "" {
		return
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		log.Fatal(err)
	}
	lock := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart}
	if err := syscall.FcntlFlock(file.Fd(), syscall.F_SETLK, &lock); err != nil {
		log.Fatalf("the game can't start: its world's lock is taken: %v", err)
	}
	os.Stdout.WriteString("held\n")
	_, _ = io.Copy(io.Discard, os.Stdin) // until the game is stopped
	os.Exit(0)
}

// Play holds the lock of a world as a running game does, on the world's session.lock,
// until stop is called or the test ends. The test fails when the lock is taken.
func Play(t *testing.T, sessionLock string) (stop func()) {
	t.Helper()
	game := exec.Command(os.Args[0])
	game.Env = append(os.Environ(), playOn+"="+sessionLock)
	game.Stderr = os.Stderr
	stdin, err := game.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := game.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := game.Start(); err != nil {
		t.Fatal(err)
	}
	stop = sync.OnceFunc(func() {
		stdin.Close()
		if err := game.Wait(); err != nil {
			t.Errorf("the stand-in for the game: %v", err)
		}
	})
	t.Cleanup(stop)
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "held\n" {
		t.Fatalf("the stand-in for the game says %q, %v", line, err)
	}
	return stop
}
