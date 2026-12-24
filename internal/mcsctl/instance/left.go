package instance

import (
	"context"

	"github.com/andycondon/mc-managed/internal/mcsctl/prism"
)

// Installed returns the version of each file that the last launch installed in the
// named pack's everyday instance, by the project as the set named it. It comes from
// mcsctl's record alone, and is empty when there is no instance. After a launch that
// was stopped partway, a project may have had two versions; the map has either.
func (u Updater) Installed(name string) (map[string]string, error) {
	inst, err := u.Prism.Instance(name)
	if err != nil {
		return nil, err
	}
	exists, err := inst.Exists()
	if err != nil {
		return nil, err
	}
	versions := map[string]string{}
	if !exists {
		return versions, nil
	}
	rec, err := recordOf(inst)
	if err != nil {
		return nil, err
	}
	for _, f := range rec.Files {
		versions[f.Project] = f.Version
	}
	return versions, nil
}

// AsLeft returns the named pack's everyday instance, ready to be started as the last
// launch left it. launched is false when there is no instance, and none is made. Of
// what is in the instance it changes only the memory, to u.Memory when that is set.
func (u Updater) AsLeft(ctx context.Context, name string) (inst prism.Instance, launched bool, err error) {
	inst, err = u.Prism.Instance(name)
	if err != nil {
		return prism.Instance{}, false, err
	}
	exists, err := inst.Exists()
	if err != nil || !exists {
		return prism.Instance{}, false, err
	}
	// It refuses an instance that mcsctl didn't make.
	if _, err := recordOf(inst); err != nil {
		return prism.Instance{}, false, err
	}
	if err := u.idle(ctx, name, inst); err != nil {
		return prism.Instance{}, false, err
	}
	if err := u.giveMemory(ctx, name, inst); err != nil {
		return prism.Instance{}, false, err
	}
	return inst, true, nil
}

// giveMemory gives inst the Mac's amount of memory, when one is set and the instance
// has another.
func (u Updater) giveMemory(ctx context.Context, name string, inst prism.Instance) error {
	if u.Memory == 0 {
		return nil
	}
	have, err := inst.Game()
	if err != nil || have.Memory == u.Memory {
		return err
	}
	if err := u.waitForPrismToClose(ctx); err != nil {
		return err
	}
	// The player may have started the game while this waited.
	if err := u.idle(ctx, name, inst); err != nil {
		return err
	}
	// Not SetGame: what Game read has no Minecraft when the mappings are for another
	// version, and that would be written back.
	return inst.SetMemory(u.Memory)
}
