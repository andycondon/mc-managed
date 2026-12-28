package instance

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
)

// folders is where in the game's folder each kind of item goes.
var folders = map[pack.Kind]string{
	pack.Mod:          "mods",
	pack.Shader:       "shaderpacks",
	pack.ResourcePack: "resourcepacks",
}

// target is a file that the game is to have, and where it comes from.
type target struct {
	item pack.Item
	file file
	from pack.File
}

// find asks Modrinth where the item's file comes from.
func (u Updater) find(ctx context.Context, item pack.Item) (target, error) {
	name := item.FileName
	if name == "" {
		name = item.Project
	}
	files, err := u.Modrinth.Files(ctx, item.Version)
	if err != nil {
		return target{}, unobtainable(name, err)
	}
	from, err := item.Pick(files)
	if err != nil {
		return target{}, unobtainable(name, err)
	}
	return target{
		item: item,
		file: file{Path: path.Join(folders[item.Kind], from.Name), Project: item.Project, Version: item.Version, SHA512: from.SHA512},
		from: from,
	}, nil
}

func unobtainable(name string, err error) error {
	return fmt.Errorf("%s can't be had from Modrinth, so nothing in the game was changed. Launch again, and if that fails too, ask whoever made the set for a corrected file: %w", name, err)
}

// distinct checks that no two targets would be one file. A Mac's disk ignores case.
func distinct(targets []target) error {
	for i, t := range targets {
		for _, earlier := range targets[:i] {
			if strings.EqualFold(earlier.file.Path, t.file.Path) {
				return fmt.Errorf("%s and %s would both be the file %s, so nothing in the game was changed: ask whoever made the set for a file without one of them", earlier.file.Project, t.file.Project, t.file.Path)
			}
		}
	}
	return nil
}

// download writes each target's file to staging, named by its index, and checks
// its hash.
func (u Updater) download(ctx context.Context, staging string, targets []target) error {
	if len(targets) == 0 {
		return nil
	}
	u.Tell("files to get from Modrinth: %d", len(targets))
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return err
	}
	for i, t := range targets {
		if err := u.downloadTo(ctx, staged(staging, i), t.from); err != nil {
			return err
		}
	}
	return nil
}

// staged is where download puts the file of the target with that index.
func staged(staging string, index int) string {
	return filepath.Join(staging, strconv.Itoa(index))
}

// place moves the file of each target from staging to where it goes in the game.
func place(inst prism.Instance, staging string, targets []target) error {
	for i, t := range targets {
		to := gamePath(inst, t.file.Path)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := os.Rename(staged(staging, i), to); err != nil {
			return err
		}
	}
	return nil
}

func (u Updater) downloadTo(ctx context.Context, to string, from pack.File) error {
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	defer out.Close() // does nothing once closed
	hash := sha512.New()
	if err := u.Modrinth.Download(ctx, from, io.MultiWriter(out, hash)); err != nil {
		return unobtainable(from.Name, err)
	}
	if hex.EncodeToString(hash.Sum(nil)) != from.SHA512 {
		return fmt.Errorf("%s doesn't match its hash, so nothing in the game was changed. Launch again, and if that fails too, ask whoever made the set for a corrected file", from.Name)
	}
	return out.Close()
}
