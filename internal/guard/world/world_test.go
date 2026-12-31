package world_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/guard/world"
	"github.com/andycondon/mc-managed/internal/guard/world/worldtest"
	"github.com/andycondon/mc-managed/internal/wire"
)

func TestLastStopReadsTheGamesOwnLines(t *testing.T) {
	const ioWorker = "[04:05:01] [IO-Worker-5/ERROR]: "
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

		// Minecraft 26.3 and newer
		"the console ended":                       {worldtest.Stopping + worldtest.RCONEnded, wire.StopClean},
		"the console ended, in Fabric's form":     {fabric(worldtest.Stopping + worldtest.RCONEnded), wire.StopClean},
		"killed during the save, or RCON off":     {worldtest.Stopping + line + "Saving chunks for level 'ServerLevel[world]'/minecraft:overworld\n", wire.StopCut},
		"the console ended only before the stop":  {worldtest.RCONEnded + worldtest.Stopping, wire.StopCut},
		"a player types the console's line":       {worldtest.Stopping + line + "<Sam> Thread RCON Listener stopped\n", wire.StopCut},
		"the stop failed":                         {worldtest.Stopping + "[04:05:01] [Server thread/ERROR]: Exception stopping the server\njava.io.IOException: No space left on device\n" + worldtest.RCONEnded, wire.StopCut},
		"a level didn't close":                    {worldtest.Stopping + "[04:05:01] [Server thread/ERROR]: Exception closing the level\n" + worldtest.RCONEnded, wire.StopCut},
		"a chunk wasn't stored":                   {worldtest.Stopping + ioWorker + "Failed to store chunk [6, 39]\n" + worldtest.RCONEnded, wire.StopCut},
		"a chunk wasn't saved, in Fabric's form":  {worldtest.Stopping + "[04:05:01] [IO-Worker-5/ERROR] (Minecraft) Failed to save chunk 6,39\n" + worldtest.RCONEnded, wire.StopCut},
		"level.dat wasn't saved":                  {worldtest.Stopping + "[04:05:01] [Server thread/ERROR]: Failed to save level ./world\n" + worldtest.RCONEnded, wire.StopCut},
		"the world's data wasn't saved":           {worldtest.Stopping + ioWorker + "Could not save data to raids.dat\n" + worldtest.RCONEnded, wire.StopCut},
		"a player wasn't saved":                   {worldtest.Stopping + "[04:05:01] [Server thread/WARN]: Failed to save player data for Sam\n" + worldtest.RCONEnded, wire.StopCut},
		"a failed save after the console ended":   {worldtest.Stopping + worldtest.RCONEnded + ioWorker + "Failed to save chunk 6,39\n", wire.StopCut},
		"a failed save, then a second clean stop": {worldtest.Stopping + ioWorker + "Failed to save chunk 6,39\n" + worldtest.Stopping + worldtest.RCONEnded, wire.StopClean},
		"an error that isn't about a save":        {worldtest.Stopping + "[04:05:01] [Server thread/ERROR]: A mod has a problem\n" + worldtest.RCONEnded, wire.StopClean},
		"an older game with a failed save":        {worldtest.Stopping + ioWorker + "Failed to save chunk 6,39\n" + worldtest.Saved + worldtest.RCONEnded, wire.StopClean},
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

func TestTerrainFilesAreTheDistantHorizonsFilesAtAnyDepth(t *testing.T) {
	w := world.World{Data: t.TempDir(), Name: "world"}
	if got, err := w.TerrainFiles(); err != nil || len(got) != 0 {
		t.Errorf("with no world: got %q, %v, want none", got, err)
	}
	want := []string{
		"DistantHorizons.sqlite",
		filepath.Join("data", "DistantHorizons.sqlite-shm"),
		filepath.Join("data", "DistantHorizons.sqlite-wal"),
		filepath.Join("dimensions", "minecraft", "the_end", "data", "DistantHorizons.sqlite"),
	}
	for _, file := range want {
		worldtest.Write(t, "terrain", w.Folder(), file)
	}
	for _, other := range []string{"level.dat", "session.lock", filepath.Join("data", "old-DistantHorizons.sqlite"), filepath.Join("DistantHorizons.sqlite.d", "notes")} {
		worldtest.Write(t, "other", w.Folder(), other)
	}
	worldtest.Write(t, "beside", w.Data, "DistantHorizons.sqlite")
	if got, err := w.TerrainFiles(); err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

func TestVersionIsReadPastEveryOtherKindOfValue(t *testing.T) {
	version := wire.GameVersion{Name: "26.3", DataVersion: 5000}
	w := world.World{Data: t.TempDir(), Name: "world"}
	worldtest.Write(t, worldtest.LevelDat(t, version), w.Folder(), "level.dat")
	if got, err := w.Version(); err != nil || got != version {
		t.Errorf("got %+v, %v, want %+v", got, err, version)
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
