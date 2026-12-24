//go:build slow

package prism_test

import (
	"os/exec"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/run"
)

func TestPlayingSeesAProgramWithTheArgument(t *testing.T) {
	t.Parallel()
	l := prism.Launcher{Runner: run.Exec{}}
	i := prism.Instance{Folder: t.TempDir()}
	playing := func() bool {
		t.Helper()
		got, err := l.Playing(t.Context(), i)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	// A shell that waits for a line stands for the game.
	cmd := exec.Command("sh", "-c", "read line", "sh", "-Djava.library.path="+i.Folder+"/natives")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if !playing() {
		t.Error("Playing is false while the program runs")
	}
	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait() // read fails at the end of its input
	if playing() {
		t.Error("Playing is true after the program ended")
	}
}
