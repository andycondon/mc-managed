// Package files is where mcsctl keeps its files on the owner's machine. What is in
// each file is for the package that owns it to say.
package files

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Places are mcsctl's files. Each holds one kind of thing, so that the owner can
// read and edit the config without meeting mcsctl's records or a secret.
type Places struct {
	Config     string // the owner's settings; only `install` and `config set` write it
	LastReport string // the last report from the host, a record mcsctl writes as it works
	LastUpdate string // the last update that watch made, a record mcsctl writes
	// TerrainCopy is the last try at the terrain's offsite copy that failed, a record
	// mcsctl writes.
	TerrainCopy string
	APIKey      string // Doco-CD's API key, a secret the owner puts there; mcsctl never writes it
	Log         string // the hourly watch's log, which launchd writes; mcsctl only cuts it down
}

// In returns the places in mcsctl's own folder. It touches no file.
func In(folder string) Places {
	return Places{
		Config:      filepath.Join(folder, "config.json"),
		LastReport:  filepath.Join(folder, "records", "last-report.json"),
		LastUpdate:  filepath.Join(folder, "records", "last-update.json"),
		TerrainCopy: filepath.Join(folder, "records", "terrain-copy.json"),
		APIKey:      filepath.Join(folder, "doco-cd-api-key"),
		Log:         filepath.Join(folder, "watch.log"),
	}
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
