package prism

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/run"
)

const psLimit = 10 * time.Second // for the ps call

// Open says whether Prism Launcher is running.
func (l Launcher) Open(ctx context.Context) (bool, error) {
	lines, err := l.commands(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(lines, func(line string) bool {
		return strings.Contains(line, "/Contents/MacOS/prismlauncher")
	}), nil
}

// Playing says whether the instance's game is running: Prism gives each game the
// argument -Djava.library.path with the natives folder of its instance.
func (l Launcher) Playing(ctx context.Context, i Instance) (bool, error) {
	lines, err := l.commands(ctx)
	if err != nil {
		return false, err
	}
	folders := []string{i.Folder}
	// Prism resolves the links in the path of its instances folder, then adds the instance's name.
	resolved, err := filepath.EvalSymlinks(filepath.Dir(i.Folder))
	if err == nil {
		folders = append(folders, filepath.Join(resolved, filepath.Base(i.Folder)))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return slices.ContainsFunc(lines, func(line string) bool {
		return slices.ContainsFunc(folders, func(folder string) bool {
			// The space keeps a longer folder name from passing for this one.
			return strings.Contains(line+" ", "-Djava.library.path="+folder+"/natives ")
		})
	}), nil
}

// commands returns the command line of each program that is running.
func (l Launcher) commands(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, psLimit)
	defer cancel()
	got, err := l.Runner.Run(ctx, run.Command{Name: "ps", Args: []string{"-axww", "-o", "command="}})
	if err == nil && got.ExitCode != 0 {
		err = fmt.Errorf("ps failed with exit code %d", got.ExitCode)
	}
	if err != nil {
		return nil, fmt.Errorf("mcplay can't tell which programs are running, so launch again: %w", err)
	}
	return strings.Split(string(got.Stdout), "\n"), nil
}
