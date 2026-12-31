// Package join is the join message: the one line each player who joins is shown. It
// is a datapack in the world, whose load functions put the dates in the game's command
// storage at each start, and whose mcs:join function shows them from there.
package join

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/andycondon/mc-managed/internal/atomicfile"
	"github.com/andycondon/mc-managed/internal/guard/backup"
	"github.com/andycondon/mc-managed/internal/wire"
)

// The pack's files, each as a path inside its folder. The first three never change.
const (
	metaFile   = "pack.mcmeta"
	loadFile   = "data/minecraft/tags/function/load.json"
	joinFile   = "data/mcs/function/join.mcfunction"
	backupFile = "data/mcs/function/backup.mcfunction"
	copyFile   = "data/mcs/function/copy.mcfunction"
)

// What the three fixed files hold. Without interpret, Minecraft 26.4.1 shows each value
// from the storage in quotes. 1.21.11 shows the same text with it or without, but 1.21.4
// shows no value with it.
const (
	meta = `{"pack":{"description":"mcs-guard's join message","pack_format":48,"supported_formats":[48,9999],"min_format":48,"max_format":9999}}` + "\n"
	load = `{"values":[{"id":"mcs:backup","required":false},{"id":"mcs:copy","required":false}]}` + "\n"
	show = `tellraw @a [{"text":"Last backup: "},{"nbt":"backup","storage":"mcs:join","interpret":true},{"text":". Offsite copy: "},{"nbt":"copy","storage":"mcs:join","interpret":true},{"text":"."},{"nbt":"warnings","storage":"mcs:join","interpret":true},{"nbt":"copyWarning","storage":"mcs:join","interpret":true}]` + "\n"
)

// merge is the command that puts values in the game's command storage, before them.
const merge = "data merge storage mcs:join "

// dateLayout is how the message writes a day.
const dateLayout = "Jan 2"

// backupValues is what a backup puts in the storage.
type backupValues struct {
	Backup   string `json:"backup"`
	Warnings string `json:"warnings"`
}

// copyValues is what an offsite copy puts in the storage.
type copyValues struct {
	Copy        string `json:"copy"`
	CopyWarning string `json:"copyWarning"`
}

// Pack is the datapack of one world.
type Pack struct{ world string }

// In returns the pack of the world in the folder world. It touches no file.
func In(world string) Pack { return Pack{world: world} }

// Folder returns the pack's folder. The backups leave this folder out, since the date
// in it changes each night though nobody played.
func (p Pack) Folder() string { return filepath.Join(p.world, "datapacks", "mcs") }

// Written says whether the pack is there.
func (p Pack) Written() (bool, error) {
	_, err := os.Stat(filepath.Join(p.Folder(), metaFile))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// LastGood returns when the last good backup was made, of run and the backup before it,
// or the zero time when neither saved the world.
func LastGood(run, before wire.Run) time.Time {
	switch {
	case backup.SavedWorld(run):
		return run.At
	case backup.SavedWorld(before):
		return before.At // the world may have been put back since, with an older message or none
	}
	return time.Time{}
}

// WriteBackup writes the pack, with the date of the last good backup and the warnings
// other than the one about the world's offsite copy. good is LastGood's answer: for
// the zero time, the date that the pack has is kept.
func (p Pack) WriteBackup(good time.Time, warnings []wire.Warning) error {
	date := good.Format(dateLayout)
	if good.IsZero() {
		var err error
		if date, err = p.lastGood(); err != nil {
			return err
		}
	}
	command, err := command(backupValues{Backup: date, Warnings: sentences(warnings, false)})
	if err != nil {
		return err
	}
	for _, file := range []struct{ name, data string }{
		{metaFile, meta}, {loadFile, load}, {joinFile, show}, {backupFile, command + "\n"},
	} {
		if err := p.write(file.name, file.data); err != nil {
			return err
		}
	}
	return nil
}

// WriteCopy writes the date of the world's newest offsite copy and its warning.
// copied is nil when there has never been one. The game ignores the folder until
// WriteBackup has written the rest.
func (p Pack) WriteCopy(copied *wire.Copied, warnings []wire.Warning) error {
	command, err := command(valuesOf(copied, warnings))
	if err != nil {
		return err
	}
	return p.write(copyFile, command+"\n")
}

// Tell puts in the running game what WriteCopy writes for its next start. ask runs a
// command on the game's console and returns its reply.
func Tell(ctx context.Context, ask func(ctx context.Context, command string) (string, error), copied *wire.Copied, warnings []wire.Warning) error {
	values := valuesOf(copied, warnings)
	set, err := command(values)
	if err != nil {
		return err
	}
	if _, err := ask(ctx, set); err != nil {
		return err
	}
	reply, err := ask(ctx, "data get storage mcs:join copy")
	if err != nil {
		return err
	}
	if !strings.Contains(reply, `"`+values.Copy+`"`) {
		return fmt.Errorf("the game's console answered %.100q", reply)
	}
	return nil
}

// valuesOf returns what an offsite copy puts in the storage. With no copy, "none"
// already says what its warning would.
func valuesOf(copied *wire.Copied, warnings []wire.Warning) copyValues {
	if copied == nil {
		return copyValues{Copy: "none"}
	}
	return copyValues{Copy: copied.At.Format(dateLayout), CopyWarning: sentences(warnings, true)}
}

// sentences returns, each as a sentence after a space, the warning that the world's
// offsite copy is too old when ofCopy, and every other warning when not.
func sentences(warnings []wire.Warning, ofCopy bool) string {
	var all strings.Builder
	for _, w := range warnings {
		if (w.ID == wire.WarningCopyOld) != ofCopy {
			continue
		}
		first, size := utf8.DecodeRuneInString(w.Text)
		all.WriteString(" " + string(unicode.ToUpper(first)) + w.Text[size:] + ".")
	}
	return all.String()
}

// command returns the command that puts values in the storage.
func command(values any) (string, error) {
	data, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	return merge + string(data), nil
}

// lastGood returns the backup's date that the pack has, or "not known".
func (p Pack) lastGood() (string, error) {
	const unknown = "not known"
	data, err := os.ReadFile(filepath.Join(p.Folder(), backupFile))
	if errors.Is(err, fs.ErrNotExist) {
		return unknown, nil
	}
	if err != nil {
		return "", err
	}
	text, found := strings.CutPrefix(string(data), merge)
	var values backupValues
	if !found || json.Unmarshal([]byte(text), &values) != nil || values.Backup == "" {
		return unknown, nil
	}
	return values.Backup, nil
}

// write puts one of the pack's files in place. It never makes the world's folder.
func (p Pack) write(name, data string) error {
	if _, err := os.Stat(p.world); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("there is no world in %s to put the join message in", p.world)
	} else if err != nil {
		return err
	}
	return atomicfile.WriteShared(filepath.Join(p.Folder(), name), []byte(data))
}
