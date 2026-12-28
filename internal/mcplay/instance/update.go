// Package instance brings a pack's instance in Prism Launcher in line with what its
// game is to have, and leaves the player's own files alone.
package instance

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
)

// Updater brings instances in line.
type Updater struct {
	Prism    prism.Launcher
	Modrinth pack.Modrinth
	Tell     func(format string, args ...any) // tells the player how it goes
	Pause    time.Duration                    // before it looks again whether Prism has closed
	// Memory is how much memory every pack's game gets on this Mac, in MiB, or 0 to
	// leave Prism's own setting alone.
	Memory int
}

// Update brings the instance of the named pack in line with want, making it when
// there is none, and returns it.
func (u Updater) Update(ctx context.Context, name string, want pack.Want) (prism.Instance, error) {
	inst, err := u.Prism.Instance(name)
	if err != nil {
		return prism.Instance{}, err
	}
	if err := u.bring(ctx, name, name, inst, want); err != nil {
		return prism.Instance{}, err
	}
	return inst, nil
}

// bring brings inst, an instance of the named pack, in line with want. When there is
// none it is made, and Prism shows it as shown.
func (u Updater) bring(ctx context.Context, name, shown string, inst prism.Instance, want pack.Want) error {
	exists, err := inst.Exists()
	if err != nil {
		return err
	}
	staging := stagingOf(inst)
	// A launch that was stopped may have left it.
	if err := os.RemoveAll(staging); err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	if exists {
		return u.change(ctx, name, inst, want, staging)
	}
	return u.make(ctx, name, shown, inst, want, staging)
}

// stagingOf returns the folder in which inst is prepared. It is beside the instance,
// so on the same disk and a rename is enough, and no two instances have the same one.
// Prism shows no folder there that has no instance.cfg.
func stagingOf(inst prism.Instance) string {
	return filepath.Join(filepath.Dir(inst.Folder), "."+filepath.Base(inst.Folder))
}

// make makes the instance whole in staging, and then moves it to its folder. Prism
// takes an instance that is moved in complete even while it is open.
//
// Only here are the starting settings written. The instance is in its folder with
// them or not at all, so a launch that stops partway leaves them to the next one.
func (u Updater) make(ctx context.Context, name, shown string, inst prism.Instance, want pack.Want, staging string) error {
	var targets []target
	for _, item := range want.Items {
		t, err := u.find(ctx, item)
		if err != nil {
			return err
		}
		targets = append(targets, t)
	}
	if err := distinct(targets); err != nil {
		return err
	}
	if err := u.download(ctx, staging, targets); err != nil {
		return err
	}
	javaArgs := prism.JavaArgs(want.JavaArgs)
	made, err := prism.Create(filepath.Join(staging, "instance"), shown,
		prism.Game{Minecraft: want.Minecraft, FabricLoader: want.FabricLoader, JavaArgs: javaArgs, Memory: u.Memory})
	if err != nil {
		return err
	}
	if err := place(made, staging, targets); err != nil {
		return err
	}
	if err := writeStartingSettings(made, want.StartingSettings); err != nil {
		return err
	}
	installed := record{Pack: name, JavaArgs: javaArgs, Minecraft: want.Minecraft}
	for _, t := range targets {
		installed.Files = append(installed.Files, t.file)
	}
	if err := installed.save(made.Folder); err != nil {
		return err
	}
	return os.Rename(made.Folder, inst.Folder)
}

// writeStartingSettings writes each setting's file into the config folder of the
// game of inst, which is new and so has none of the player's. The record doesn't
// list them, so no launch takes them for its own.
func writeStartingSettings(inst prism.Instance, settings []pack.Setting) error {
	for _, s := range settings {
		file := gamePath(inst, path.Join("config", s.Path))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(s.Text), 0o644); err != nil {
			return err
		}
	}
	return nil
}
