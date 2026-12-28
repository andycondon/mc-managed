package instance

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/andycondon/mc-managed/internal/mcplay/prism"
	"github.com/andycondon/mc-managed/internal/pack"
)

// Try brings the named pack's try instance in line with want and returns it. The
// first try makes it as a copy of the everyday instance, when there is one, and
// later tries keep it. The everyday instance is only read.
func (u Updater) Try(ctx context.Context, name string, want pack.Want) (prism.Instance, error) {
	inst, err := u.Prism.TryInstance(name)
	if err != nil {
		return prism.Instance{}, err
	}
	exists, err := inst.Exists()
	if err != nil {
		return prism.Instance{}, err
	}
	shown := name + " (try)"
	if !exists {
		if err := u.copyEveryday(ctx, name, shown, inst); err != nil {
			return prism.Instance{}, err
		}
	}
	if err := u.bring(ctx, name, shown, inst, want); err != nil {
		return prism.Instance{}, err
	}
	return inst, nil
}

// copyEveryday makes inst as a copy of the named pack's everyday instance, which
// Prism shows as shown. It does nothing when there is no everyday instance.
func (u Updater) copyEveryday(ctx context.Context, name, shown string, inst prism.Instance) error {
	everyday, err := u.Prism.Instance(name)
	if err != nil {
		return err
	}
	exists, err := everyday.Exists()
	if err != nil || !exists {
		return err
	}
	if _, err := recordOf(everyday); err != nil {
		return err
	}
	// Prism's files are checked before the copy, which takes time, and their errors
	// name the everyday instance's.
	if _, err := everyday.Game(); err != nil {
		return err
	}
	if err := u.idle(ctx, name, everyday); err != nil {
		return err
	}
	u.Tell("making a copy of the instance of %s to try the set in, which can take a while", name)

	staging := stagingOf(inst)
	// A try that was stopped may have left it.
	if err := os.RemoveAll(staging); err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return err
	}
	// A link that leads to staging would have the copy copy itself.
	info, err := os.Stat(staging)
	if err != nil {
		return err
	}
	made := prism.Instance{Folder: filepath.Join(staging, "instance")}
	if err := copyFollowing(ctx, everyday.Folder, made.Folder, []fs.FileInfo{info}); err != nil {
		return fmt.Errorf("the instance of %s can't be copied: %w", name, err)
	}
	if err := made.SetUpCopy(shown); err != nil {
		return err
	}
	// The copy took time.
	if err := u.idle(ctx, name, everyday); err != nil {
		return err
	}
	return os.Rename(made.Folder, inst.Folder)
}

// copyFollowing copies the file or folder at from to to, which isn't there yet. A
// symbolic link is copied as what it points to, so that the copy shares nothing with
// the original. above are the folders that are being copied or written: a link that
// leads back into one of them is an error.
func copyFollowing(ctx context.Context, from, to string, above []fs.FileInfo) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Stat(from) // of what a link points to
	if err != nil {
		return err
	}
	switch {
	case info.Mode().IsRegular():
		return copyFile(from, to, info.Mode().Perm())
	case !info.IsDir():
		return fmt.Errorf("%s is neither a file nor a folder: remove it, then launch again", from)
	case slices.ContainsFunc(above, func(a fs.FileInfo) bool { return os.SameFile(a, info) }):
		return fmt.Errorf("%s is a link that leads back into a folder that is being copied: remove it, then launch again", from)
	}
	// The owner can always write in it, so that the copy can be filled and changed.
	if err := os.Mkdir(to, info.Mode().Perm()|0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	above = append(above, info)
	for _, entry := range entries {
		if err := copyFollowing(ctx, filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name()), above); err != nil {
			return err
		}
	}
	return nil
}

// copyFile copies the content of the file at from to a new file at to.
func copyFile(from, to string, perm fs.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	defer out.Close() // does nothing once closed
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}
