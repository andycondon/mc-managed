// Package atomicfile writes a file in one step, so that a crash or a full disk
// leaves the old file or the new one, never half of either.
package atomicfile

import (
	"os"
	"path/filepath"
)

// Write makes or replaces the file at path, and makes its folder when there is
// none. Only its owner can read what it makes.
func Write(path string, data []byte) error { return write(path, data, 0o600, 0o700) }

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
