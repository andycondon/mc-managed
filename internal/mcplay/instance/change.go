package instance

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
)

// notAFile is the sum of what is there but isn't a regular file.
const notAFile = "not a file"

// change brings an instance that is already there in line with want, and only one
// that mcplay made. Nothing in it changes until every file to add is in staging.
func (u Updater) change(ctx context.Context, name string, inst prism.Instance, want pack.Want, staging string) error {
	rec, err := recordOf(inst)
	if err != nil {
		return err
	}
	if err := u.idle(ctx, name, inst); err != nil {
		return err
	}
	have, err := inst.Game()
	if err != nil {
		return err
	}
	targets, err := u.targets(ctx, rec, want.Items)
	if err != nil {
		return err
	}
	get, err := missing(name, inst, rec, targets)
	if err != nil {
		return err
	}
	javaArgs := prism.JavaArgs(want.JavaArgs)
	args := javaArgs
	if args == "" && have.JavaArgs != rec.JavaArgs {
		args = have.JavaArgs // the player chose them
	}
	game := prism.Game{Minecraft: want.Minecraft, FabricLoader: want.FabricLoader, JavaArgs: args, Memory: u.Memory}
	newMemory := u.Memory > 0 && u.Memory != have.Memory
	if u.Memory == 0 {
		have.Memory = 0 // Prism's own setting is the player's
	}
	newJava, err := inst.HasPrismsJava()
	if err != nil {
		return err
	}
	newJava = newJava && (rec.Minecraft != want.Minecraft || have.Minecraft != want.Minecraft)
	installed := record{Pack: name, JavaArgs: javaArgs, Minecraft: want.Minecraft, Files: installedFiles(rec, targets, get)}
	if len(get) == 0 && !newJava && game == have && installed.JavaArgs == rec.JavaArgs && slices.Equal(installed.Files, rec.Files) {
		return nil
	}

	var fetch []target
	for _, i := range get {
		// A file that the record knows was not asked for yet.
		if targets[i].from == (pack.File{}) {
			if targets[i], err = u.find(ctx, targets[i].item); err != nil {
				return err
			}
		}
		fetch = append(fetch, targets[i])
	}
	if err := u.download(ctx, staging, fetch); err != nil {
		return err
	}
	if args != have.JavaArgs || newMemory || newJava {
		if err := u.waitForPrismToClose(ctx); err != nil {
			return err
		}
	}
	// The downloads took time.
	if err := u.idle(ctx, name, inst); err != nil {
		return err
	}
	if _, err := missing(name, inst, rec, fetch); err != nil {
		return err
	}
	installed.Files = installedFiles(rec, targets, get)

	if err := apply(inst, staging, rec, installed, targets, fetch, game, newJava); err != nil {
		return fmt.Errorf("the game of %s is only partly updated: launch again to finish it: %w", name, err)
	}
	return nil
}

// recordOf reads mcplay's record of the instance, and refuses one that has none.
func recordOf(inst prism.Instance) (record, error) {
	rec, err := load(inst.Folder)
	if errors.Is(err, fs.ErrNotExist) {
		return record{}, fmt.Errorf("%s is in the way: mcplay didn't make that instance, so it isn't changed. Rename or remove its folder, then launch again", inst.Folder)
	}
	return rec, err
}

// idle refuses an instance whose game is running.
func (u Updater) idle(ctx context.Context, name string, inst prism.Instance) error {
	playing, err := u.Prism.Playing(ctx, inst)
	if err != nil {
		return err
	}
	if playing {
		return fmt.Errorf("the game of %s is already running, so nothing was changed: quit it, then launch again", name)
	}
	return nil
}

// targets returns the target of each item. One that the record has already comes
// from there, with no from, so that Modrinth isn't asked about it.
func (u Updater) targets(ctx context.Context, rec record, items []pack.Item) ([]target, error) {
	var targets []target
	for _, item := range items {
		n := slices.IndexFunc(rec.Files, func(f file) bool {
			return f.Project == item.Project && f.Version == item.Version && path.Dir(f.Path) == folders[item.Kind] &&
				(item.SHA512 == "" || f.SHA512 == item.SHA512 && path.Base(f.Path) == item.FileName)
		})
		if n >= 0 {
			targets = append(targets, target{item: item, file: rec.Files[n]})
			continue
		}
		t, err := u.find(ctx, item)
		if err != nil {
			return nil, err
		}
		targets = append(targets, t)
	}
	return targets, distinct(targets)
}

// missing returns the index of each target whose file is to get. It fails when a
// file of the player's is where one would go.
func missing(name string, inst prism.Instance, rec record, targets []target) ([]int, error) {
	var get []int
	var inTheWay []error
	for i, t := range targets {
		full := gamePath(inst, t.file.Path)
		s, err := sum(full)
		if err != nil {
			return nil, err
		}
		switch {
		case s == t.file.SHA512:
		case s == "" || rec.owns(t.file.Path, s):
			get = append(get, i)
		default:
			inTheWay = append(inTheWay, fmt.Errorf("%s is in the way: mcplay didn't install it, and the set of %s has a file of that name. Move or rename yours, then launch again", full, name))
		}
	}
	return get, errors.Join(inTheWay...)
}

// installedFiles returns what the record is to hold: each target that is to get or
// that rec owns. A file of the player's that is the same as a target isn't one.
func installedFiles(rec record, targets []target, get []int) []file {
	var files []file
	for i, t := range targets {
		if slices.Contains(get, i) || rec.owns(t.file.Path, t.file.SHA512) {
			files = append(files, t.file)
		}
	}
	return files
}

// waitForPrismToClose returns once Prism Launcher isn't running.
func (u Updater) waitForPrismToClose(ctx context.Context) error {
	told := false
	for {
		open, err := u.Prism.Open(ctx)
		if err != nil || !open {
			return err
		}
		if !told {
			u.Tell("the game's Java settings or memory have to change, and Prism Launcher can write the old ones back: quit Prism Launcher, and this goes on by itself")
			told = true
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(u.Pause):
		}
	}
}

// apply changes the instance from what old records to what installed does. fetched
// are the targets that are in staging. newJava says whether Prism is to choose the
// game's Java again.
func apply(inst prism.Instance, staging string, old, installed record, targets, fetched []target, game prism.Game, newJava bool) error {
	// The record has the old files and the new ones while they change, so that a
	// launch that is stopped here still knows its own.
	both := record{Pack: installed.Pack, JavaArgs: installed.JavaArgs, Minecraft: old.Minecraft}
	if both.JavaArgs == "" {
		both.JavaArgs = old.JavaArgs
	}
	for _, f := range slices.Concat(old.Files, installed.Files) {
		if !slices.Contains(both.Files, f) {
			both.Files = append(both.Files, f)
		}
	}
	if err := both.save(inst.Folder); err != nil {
		return err
	}
	if err := place(inst, staging, fetched); err != nil {
		return err
	}
	for _, f := range old.Files {
		if slices.ContainsFunc(targets, func(t target) bool { return strings.EqualFold(t.file.Path, f.Path) }) {
			continue
		}
		full := gamePath(inst, f.Path)
		s, err := sum(full)
		if err != nil {
			return err
		}
		if !old.owns(f.Path, s) {
			continue
		}
		if err := os.Remove(full); err != nil {
			return err
		}
	}
	if newJava {
		if err := inst.LetPrismChooseJava(); err != nil {
			return err
		}
	}
	if err := inst.SetGame(game); err != nil {
		return err
	}
	return installed.save(inst.Folder)
}

// gamePath returns where a file with that path in the game's folder is.
func gamePath(inst prism.Instance, path string) string {
	return filepath.Join(inst.GameFolder(), filepath.FromSlash(path))
}

// sum returns the sha512, in small hex, of the regular file at path. It is "" when
// nothing is there, and notAFile for anything else.
func sum(path string) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return notAFile, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha512.New()
	if _, err := io.Copy(hash, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// owns says whether a launch installed, at path, a file with that hash. A file on
// the disk is a launch's own only when this holds for the hash it has now; any
// other is the player's, and is never replaced or removed.
func (r record) owns(path, sha512 string) bool {
	return slices.ContainsFunc(r.Files, func(f file) bool {
		return strings.EqualFold(f.Path, path) && f.SHA512 == sha512
	})
}
