// Package atomicfile writes a file in one step, so that a crash or a full disk
// leaves the old file or the new one, never half of either.
package atomicfile

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Write makes or replaces the file at path, and makes its folder when there is
// none. Only its owner can read what it makes.
func Write(path string, data []byte) error { return write(path, data, 0o600, 0o700) }

// Replace writes a file as Write does. When path is a link to a file, as
// in a dotfiles folder, that file is replaced and the link stays. A link that leads
// to no file is refused, and left as it is.
func Replace(path string, data []byte) error {
	path, err := followed(path)
	if err != nil {
		return err
	}
	return Write(path, data)
}

// ReplaceProgram is Replace for a program, which every login may run. A folder
// that it makes is open to them too.
func ReplaceProgram(path string, data []byte) error {
	path, err := followed(path)
	if err != nil {
		return err
	}
	return write(path, data, 0o755, 0o755)
}

// followed returns the file that path leads to, which is path itself when it is no
// link. A link that leads to no file is refused.
func followed(path string) (string, error) {
	linked, err := filepath.EvalSymlinks(path)
	if err == nil {
		return linked, nil
	}
	if info, statErr := os.Lstat(path); statErr == nil && info.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%s is a link that leads to no file; remove it, or point it at a file that is there: %w", path, err)
	}
	return path, nil
}

// WriteShared is Write for a file that every login on the machine may read. A folder
// that it makes is open to them too.
func WriteShared(path string, data []byte) error { return write(path, data, 0o644, 0o755) }

// write is Write for a file with the permissions perm, in a folder that gets folderPerm
// when it has to be made.
func write(path string, data []byte, perm, folderPerm os.FileMode) error {
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, folderPerm); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(folder, filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // does nothing once renamed
	defer tmp.Close()           // does nothing once closed
	if err := tmp.Chmod(perm); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
