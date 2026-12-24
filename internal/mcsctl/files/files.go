// Package files is where mcsctl keeps its files on the owner's machine, and how
// it replaces one. What is in each file is for the package that owns it to say.
package files

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/andycondon/mc-managed/internal/atomicfile"
)

// Places are mcsctl's files. Each holds one kind of thing, so that the owner can
// read and edit the config without meeting mcsctl's records or a secret.
type Places struct {
	Config     string // the owner's settings; only `install` and `config set` write it
	LastReport string // the last report from the host, a record mcsctl writes as it works
	APIKey     string // Doco-CD's API key, a secret the owner puts there; mcsctl never writes it
	Log        string // the hourly watch's log, which launchd writes; mcsctl only cuts it down
	Packs      string // the folder of each pack's sets, one file for each Minecraft version
}

// In returns the places in mcsctl's own folder. It touches no file.
func In(folder string) Places {
	return Places{
		Config:     filepath.Join(folder, "config.json"),
		LastReport: filepath.Join(folder, "records", "last-report.json"),
		APIKey:     filepath.Join(folder, "doco-cd-api-key"),
		Log:        filepath.Join(folder, "watch.log"),
		Packs:      filepath.Join(folder, "packs"),
	}
}

// Replace writes a file as atomicfile.Write does. When path is a link to a file, as
// in a dotfiles folder, that file is replaced and the link stays. A link that leads
// to no file is refused, and left as it is.
func Replace(path string, data []byte) error {
	linked, err := filepath.EvalSymlinks(path)
	if err == nil {
		path = linked
	} else if info, statErr := os.Lstat(path); statErr == nil && info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s is a link that leads to no file; remove it, or point it at a file that is there: %w", path, err)
	}
	return atomicfile.Write(path, data)
}

// KeepNewest cuts a log down when it is larger than most bytes, leaving only the
// newest whole lines that fit in most. A smaller file, or none, is left alone.
//
// It changes the file in place: the job writing the log has it open, so what it
// writes after a new file was renamed over this one would be lost. A log can have
// grown large, so only its end is read.
func KeepNewest(path string, most int64) (err error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil || info.Size() <= most {
		return err
	}
	// One byte more than fits shows whether what fits starts at a whole line.
	end := make([]byte, most+1)
	if _, err := f.ReadAt(end, info.Size()-int64(len(end))); err != nil {
		return err
	}
	var kept []byte
	if _, after, found := bytes.Cut(end, []byte("\n")); found {
		kept = after
	}
	if _, err := f.WriteAt(kept, 0); err != nil {
		return err
	}
	return f.Truncate(int64(len(kept)))
}
