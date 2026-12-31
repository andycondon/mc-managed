//go:build slow

package world_test

import (
	"path/filepath"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/backup/backuptest"
	"github.com/andycondon/mc-managed/internal/guard/world"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/slowtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestMain(m *testing.M) {
	slowtest.PlayWhenAsked()
	m.Run()
}

func TestAWorldKeepsTheContract(t *testing.T) {
	t.Parallel()
	backuptest.TestWorld(t, func(t *testing.T, is backuptest.World) backup.World {
		data := t.TempDir()
		worldtest.Write(t, "☃", data, "world", "session.lock")
		if is.SavedBy != (wire.GameVersion{}) {
			worldtest.Write(t, worldtest.LevelDat(t, is.SavedBy), data, "world", "level.dat")
		} else if !is.Missing {
			worldtest.Write(t, "damaged", data, "world", "level.dat")
		}
		for _, file := range is.Terrain {
			worldtest.Write(t, "terrain", data, "world", file)
		}
		switch is.Stop {
		case wire.StopClean:
			worldtest.Write(t, worldtest.Stopping+worldtest.Saved, data, "logs", "latest.log")
		case wire.StopCut:
			worldtest.Write(t, worldtest.Stopping, data, "logs", "latest.log")
		}
		if is.Running {
			slowtest.Play(t, filepath.Join(data, "world", "session.lock"))
		}
		return world.World{Data: data, Name: "world"}
	})
}

func TestHeldSaysWhetherTheGameHasTheLock(t *testing.T) {
	t.Parallel()
	w := world.World{Data: t.TempDir(), Name: "world"}
	lock := filepath.Join(w.Folder(), "session.lock")
	worldtest.Write(t, "☃", lock)
	held := func(want bool) {
		t.Helper()
		if got, err := w.Held(); err != nil || got != want {
			t.Errorf("got %t, %v, want %t", got, err, want)
		}
	}
	held(false)
	stop := slowtest.Play(t, lock)
	held(true)
	stop()
	held(false)
}

// The game starts over and over while Held is asked all the time. It can't start when it
// finds the lock taken, even for a moment, and Play then fails the test.
func TestAskingNeverKeepsTheGameFromStarting(t *testing.T) {
	t.Parallel()
	w := world.World{Data: t.TempDir(), Name: "world"}
	lock := filepath.Join(w.Folder(), "session.lock")
	worldtest.Write(t, "☃", lock)
	over, asked := make(chan struct{}), make(chan error)
	go func() {
		for {
			select {
			case <-over:
				asked <- nil
				return
			default:
			}
			if _, err := w.Held(); err != nil {
				asked <- err
				return
			}
		}
	}()
	for range 5 {
		slowtest.Play(t, lock)()
	}
	close(over)
	if err := <-asked; err != nil {
		t.Error(err)
	}
}
