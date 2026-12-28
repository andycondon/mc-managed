package world_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/world"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestLastStopReadsTheGamesOwnLines(t *testing.T) {
	const line = "[04:05:03] [Server thread/INFO]: "
	fabric := func(log string) string { return strings.ReplaceAll(log, "/INFO]:", "/INFO] (Minecraft)") }
	for name, tt := range map[string]struct {
		log  string
		want wire.StopKind
	}{
		"saved, then 32 more lines":           {worldtest.Stopping + worldtest.Saved + strings.Repeat(line+"[DistantHorizons] closing\n", 32), wire.StopClean},
		"saved, in the last line, cut off":    {worldtest.Stopping + strings.TrimSuffix(worldtest.Saved, "\n"), wire.StopClean},
		"saved, with Windows line ends":       {strings.ReplaceAll(worldtest.Stopping+worldtest.Saved, "\n", "\r\n"), wire.StopClean},
		"saved, in Fabric's form":             {fabric(worldtest.Stopping + worldtest.Saved), wire.StopClean},
		"saved, after a very long line":       {worldtest.Stopping + strings.Repeat("x", 1<<20) + "\n" + worldtest.Saved, wire.StopClean},
		"never saved":                         {worldtest.Stopping, wire.StopCut},
		"killed with no stop":                 {line + "Sam joined the game\n", wire.StopCut},
		"saved only before the stop":          {worldtest.Saved + worldtest.Stopping, wire.StopCut},
		"saved by hand, then killed":          {worldtest.Saved, wire.StopCut},
		"saved, then a second stop cut short": {worldtest.Stopping + worldtest.Saved + worldtest.Stopping, wire.StopCut},
		"a player types the saved line":       {worldtest.Stopping + line + "<Sam> All dimensions are saved\n", wire.StopCut},
		"a player types the stop line":        {worldtest.Stopping + worldtest.Saved + line + "<Sam> Stopping server\n", wire.StopClean},
		"an empty log":                        {"", wire.StopCut},
	} {
		t.Run(name, func(t *testing.T) {
			data := t.TempDir()
			worldtest.Write(t, tt.log, data, "logs", "latest.log")
			if got, err := (world.World{Data: data, Name: "world"}).LastStop(); err != nil || got != tt.want {
				t.Errorf("got %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestVersionSaysWhyItCannotBeRead(t *testing.T) {
	good := worldtest.LevelDat(t, wire.GameVersion{Name: "26.3", DataVersion: 5000})
	for name, tt := range map[string]struct{ level, want string }{
		"no level.dat":     {"", "there is no world in "},
		"not a level.dat":  {"hello", "level.dat can't be read"},
		"half a level.dat": {good[:len(good)/2], "level.dat can't be read"},
		"no name":          {worldtest.LevelDat(t, wire.GameVersion{DataVersion: 5000}), "doesn't say which version"},
		"no number":        {worldtest.LevelDat(t, wire.GameVersion{Name: "26.3"}), "doesn't say which version"},
	} {
		t.Run(name, func(t *testing.T) {
			w := world.World{Data: t.TempDir(), Name: "worlds/main"}
			if tt.level != "" {
				worldtest.Write(t, tt.level, w.Folder(), "level.dat")
			}
			if got, err := w.Version(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %+v, %v, want an error with %q", got, err, tt.want)
			}
		})
	}
}

func TestTakingTheLockLeavesTheFileAsItWas(t *testing.T) {
	w := world.World{Data: t.TempDir(), Name: "world"}
	path := filepath.Join(w.Folder(), "session.lock")
	unlock, err := w.Lock() // the game never ran
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("got %v, want no lock file made", err)
	}
	worldtest.Write(t, "☃", path)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if unlock, err = w.Lock(); err != nil {
		t.Fatal(err)
	}
	unlock()
	after, err := os.Stat(path)
	if text, readErr := os.ReadFile(path); err != nil || readErr != nil || string(text) != "☃" || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("the lock file changed: %q, %v, %v", text, err, readErr)
	}
}

// Held is proven on a lock that is held in world_slow_test.go, since that takes another
// process.
func TestAWorldWhoseLockIsFreeIsNotHeld(t *testing.T) {
	w := world.World{Data: t.TempDir(), Name: "world"}
	if held, err := w.Held(); err != nil || held {
		t.Errorf("no session.lock: got %t, %v, want false", held, err)
	}
	lock := filepath.Join(w.Folder(), "session.lock")
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Errorf("no session.lock: got %v, want none made", err)
	}
	worldtest.Write(t, "☃", lock)
	if err := os.Chmod(lock, 0o400); err != nil { // the game's kind of lock can't be taken on it now
		t.Fatal(err)
	}
	if held, err := w.Held(); err != nil || held {
		t.Errorf("a free lock: got %t, %v, want false", held, err)
	}
}

func TestOnlyAnEmptyWorldFolderIsNoWorld(t *testing.T) {
	for name, tt := range map[string]struct {
		files [][]string // the files in the world's folder; nil when there is no folder
		none  bool
	}{
		"no folder":                 {nil, true},
		"an empty folder":           {[][]string{}, true},
		"only the join message":     {[][]string{{"datapacks", "join", "pack.mcmeta"}}, true},
		"the message and a lock":    {[][]string{{"datapacks", "join", "pack.mcmeta"}, {"session.lock"}}, true},
		"regions, but no level.dat": {[][]string{{"region", "r.0.0.mca"}, {"session.lock"}}, false},
		"only the old level.dat":    {[][]string{{"level.dat_old"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := world.World{Data: t.TempDir(), Name: "world"}
			if tt.files != nil {
				if err := os.MkdirAll(w.Folder(), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for _, file := range tt.files {
				worldtest.Write(t, "☃", append([]string{w.Folder()}, file...)...)
			}
			want := "there is no world in " + w.Folder()
			if !tt.none {
				want = "level.dat is missing"
			}
			_, err := w.Version()
			if err == nil || errors.Is(err, backup.ErrNoWorld) != tt.none || !strings.Contains(err.Error(), want) {
				t.Errorf("got %v, want an error with %q, and ErrNoWorld: %t", err, want, tt.none)
			}
		})
	}
}
