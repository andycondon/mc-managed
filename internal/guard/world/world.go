// Package world reads the world that the game plays, from the folder that holds it.
// It is a backup.World. It also swaps a restored world into the
// world's place, moving, renaming and deleting folders beside it, and makes and
// removes the folders beside it that backups are restored into by hand.
package world

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/wire"
)

// World is a world on disk.
type World struct {
	Data string // the folder that holds the world, and the game's logs
	Name string // the world's folder, as a path inside Data
}

// Folder returns the path of the world's own folder.
func (w World) Folder() string { return filepath.Join(w.Data, w.Name) }

// Lock is backup.World's. The lock is Minecraft's own, a POSIX lock on session.lock,
// which works across containers. The file stays after a stop, so only the lock says
// that the game is running.
//
// A process loses such a lock when it closes the file, however often it has it open.
// So nothing else in mcs-guard may open session.lock while the lock is held.
func (w World) Lock() (unlock func(), err error) {
	file, err := os.OpenFile(filepath.Join(w.Folder(), "session.lock"), os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return func() {}, nil // the game makes the file when it starts, so it isn't running
	}
	if err != nil {
		return nil, fmt.Errorf("the world's lock can't be opened: %w", err)
	}
	whole := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart}
	if err := syscall.FcntlFlock(file.Fd(), syscall.F_SETLK, &whole); err != nil {
		file.Close()
		if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EACCES) {
			return nil, backup.ErrRunning
		}
		return nil, fmt.Errorf("the world's lock can't be taken: %w", err)
	}
	return func() { file.Close() }, nil
}

// Held says whether something holds the world's lock, as the game does while it runs.
// It only asks. Taking the lock, even for a moment, could stop the game from starting,
// so the file is opened only to read, which can't take the game's kind of lock.
//
// Never call it in a process that holds the lock from Lock. Closing the file here would
// drop that lock, and the answer would be false anyway: a process never meets its own lock.
func (w World) Held() (bool, error) {
	file, err := os.Open(filepath.Join(w.Folder(), "session.lock"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil // the game makes the file when it starts, so it isn't running
	}
	if err != nil {
		return false, fmt.Errorf("the world's lock can't be opened: %w", err)
	}
	defer file.Close()
	lock := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart}
	if err := syscall.FcntlFlock(file.Fd(), syscall.F_GETLK, &lock); err != nil {
		return false, fmt.Errorf("the world's lock can't be asked about: %w", err)
	}
	return lock.Type != syscall.F_UNLCK, nil
}

// The game's own lines in its log when it stops. Fabric can put the name of the
// logger after the level. The whole line has to match, since a chat message can hold
// the same words.
var (
	stopBegan  = regexp.MustCompile(`^\[[^\]]+\] \[Server thread/INFO\](:| \([^)]*\)) Stopping (the )?server$`)
	worldSaved = regexp.MustCompile(`^\[[^\]]+\] \[Server thread/INFO\](:| \([^)]*\)) (\w+: )?All dimensions are saved$`)
	rconEnded  = regexp.MustCompile(`^\[[^\]]+\] \[Server thread/INFO\](:| \([^)]*\)) Thread RCON Listener stopped$`)
	saveFailed = regexp.MustCompile(`^\[[^\]]+\] \[.+/(WARN|ERROR)\](:| \([^)]*\)) (` +
		`Exception (stopping the server|closing the level)` +
		`|Failed to (store chunk|store entity chunk|save chunk|save level|save player data|close storage|synchronize chunks)` +
		`|Could not save data to|Couldn't save (stats|player advancements) to)`)
)

// LastStop is backup.World's. The stop is clean when the game's last log has the
// world saved anywhere after the stop began: mods can write more lines after that.
//
// Minecraft 26.3 and newer have no line for that. Theirs is the end of the RCON
// console, which the game stops only once its save step is over. It does so after a
// failed save too, so there a line about one, from any thread, makes the stop cut. With
// RCON off there is no such line, and every stop is cut.
func (w World) LastStop() (wire.StopKind, error) {
	file, err := os.Open(filepath.Join(w.Data, "logs", "latest.log"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("the game's log can't be opened: %w", err)
	}
	defer file.Close()
	var stopping, saved, ended, failed bool
	lines := bufio.NewReader(file) // not a Scanner, which refuses a very long line
	for {
		line, err := lines.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		switch {
		case stopBegan.MatchString(line):
			stopping, saved, ended, failed = true, false, false, false
		case !stopping:
		case worldSaved.MatchString(line):
			saved = true
		case rconEnded.MatchString(line):
			ended = true
		case saveFailed.MatchString(line):
			failed = true
		}
		if errors.Is(err, io.EOF) {
			if saved || ended && !failed {
				return wire.StopClean, nil
			}
			return wire.StopCut, nil
		}
		if err != nil {
			return "", fmt.Errorf("the game's log can't be read: %w", err)
		}
	}
}

// Version is backup.World's. It reads the world's level.dat.
func (w World) Version() (wire.GameVersion, error) {
	file, err := os.Open(filepath.Join(w.Folder(), "level.dat"))
	if errors.Is(err, fs.ErrNotExist) {
		return wire.GameVersion{}, w.noLevel()
	}
	if err != nil {
		return wire.GameVersion{}, err
	}
	defer file.Close()
	version, err := readVersion(file)
	if err != nil {
		return wire.GameVersion{}, fmt.Errorf("%s can't be read, and if it is damaged the world needs restoring from a backup: %w", file.Name(), err)
	}
	return version, nil
}

// TerrainFiles is backup.World's. They are the files whose name starts as Distant
// Horizons' database does, which takes in those the database keeps beside it. It only
// reads folders, so it leaves session.lock and its lock alone.
func (w World) TerrainFiles() ([]string, error) {
	var files []string
	err := fs.WalkDir(os.DirFS(w.Folder()), ".", func(path string, entry fs.DirEntry, err error) error {
		switch {
		case path == "." && errors.Is(err, fs.ErrNotExist):
			return nil // no world, so no terrain
		case err != nil:
			return err
		case entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), "DistantHorizons.sqlite"):
			files = append(files, filepath.FromSlash(path))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("the terrain files in %s can't be listed: %w", w.Folder(), err)
	}
	return files, nil
}

// noLevel says why there is no level.dat. There is no world only when its folder is
// missing or holds nothing but datapacks, where the join message goes, and the lock
// file. Any other folder has a damaged world.
func (w World) noLevel() error {
	entries, err := os.ReadDir(w.Folder())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the world's folder can't be read: %w", err)
	}
	for _, entry := range entries {
		if name := entry.Name(); name != "datapacks" && name != "session.lock" {
			return fmt.Errorf("level.dat is missing from %s, which isn't empty: check that it is the world's folder, and restore the world from a backup if it is", w.Folder())
		}
	}
	return fmt.Errorf("%w in %s", backup.ErrNoWorld, w.Folder())
}
