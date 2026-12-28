package prism_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/run"
)

// fakePS keeps the command it is given, and answers with the lines, the exit code
// and the error it holds.
type fakePS struct {
	ran      run.Command
	lines    []string
	exitCode int
	err      error
}

func (f *fakePS) Run(_ context.Context, c run.Command) (run.Result, error) {
	f.ran = c
	return run.Result{ExitCode: f.exitCode, Stdout: []byte(strings.Join(f.lines, "\n") + "\n")}, f.err
}

const (
	instances  = "/Users/sam/Library/Application Support/PrismLauncher/instances"
	prismOpen  = "/Applications/Prism Launcher.app/Contents/MacOS/prismlauncher"
	newLaunch  = "/usr/bin/java -jar /Applications/Prism Launcher.app/Contents/MacOS/jars/NewLaunch.jar"
	unrelated  = "/sbin/launchd"
	gameOfPack = "/usr/bin/java -Djava.library.path=" + instances + "/mcplay-shaders/natives"
)

func TestPrismOpenWithNoGame(t *testing.T) {
	ps := &fakePS{lines: []string{unrelated, prismOpen}}
	l := prism.Launcher{Runner: ps}
	open, err := l.Open(t.Context())
	if err != nil || !open {
		t.Errorf("Open is %v, %v, want true", open, err)
	}
	playing, err := l.Playing(t.Context(), prism.Instance{Folder: instances + "/mcplay-shaders"})
	if err != nil || playing {
		t.Errorf("Playing is %v, %v, want false", playing, err)
	}
	want := run.Command{Name: "ps", Args: []string{"-axww", "-o", "command="}}
	if !reflect.DeepEqual(ps.ran, want) {
		t.Errorf("ran %v, want %v", ps.ran, want)
	}
}

func TestPlayingIsOfOneInstance(t *testing.T) {
	// The argument is found before another one and at the end of its line.
	for _, line := range []string{gameOfPack, gameOfPack + " -cp client.jar"} {
		l := prism.Launcher{Runner: &fakePS{lines: []string{unrelated, line}}}
		for pack, want := range map[string]bool{"shaders": true, "shader": false, "shaders-2": false} {
			playing, err := l.Playing(t.Context(), prism.Instance{Folder: instances + "/mcplay-" + pack})
			if err != nil || playing != want {
				t.Errorf("Playing for %s in %q is %v, %v, want %v", pack, line, playing, err, want)
			}
		}
	}
}

func TestPlayingSeesAGameWhenTheInstancesFolderIsALink(t *testing.T) {
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "instances")
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}
	game := "/usr/bin/java -Djava.library.path=" + folder + "/mcplay-shaders/natives -cp client.jar"
	l := prism.Launcher{Runner: &fakePS{lines: []string{unrelated, game}}}
	for pack, want := range map[string]bool{"shaders": true, "shader": false} {
		playing, err := l.Playing(t.Context(), prism.Instance{Folder: filepath.Join(link, "mcplay-"+pack)})
		if err != nil || playing != want {
			t.Errorf("Playing for %s is %v, %v, want %v", pack, playing, err, want)
		}
	}
}

func TestTheGamesLauncherIsNotPrismOpen(t *testing.T) {
	l := prism.Launcher{Runner: &fakePS{lines: []string{newLaunch}}}
	open, err := l.Open(t.Context())
	if err != nil || open {
		t.Errorf("Open is %v, %v, want false", open, err)
	}
}

func TestPSFailingIsAnError(t *testing.T) {
	gone := errors.New("ps can't be run: not found")
	for name, c := range map[string]struct {
		ps   *fakePS
		says string
	}{
		"it can't be run": {&fakePS{err: gone}, gone.Error()},
		"it fails":        {&fakePS{exitCode: 1, lines: []string{prismOpen}}, "ps failed with exit code 1"},
	} {
		t.Run(name, func(t *testing.T) {
			l := prism.Launcher{Runner: c.ps}
			_, openErr := l.Open(t.Context())
			_, playingErr := l.Playing(t.Context(), prism.Instance{Folder: instances + "/mcplay-shaders"})
			want := "mcplay can't tell which programs are running, so launch again: " + c.says
			for _, err := range []error{openErr, playingErr} {
				if err == nil || err.Error() != want {
					t.Errorf("error is %v, want %q", err, want)
				}
			}
		})
	}
}
