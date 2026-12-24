// Package disk reads how much room a disk has left.
package disk

import (
	"fmt"
	"syscall"
)

// Free returns the bytes that an ordinary user can still write to the disk that
// folder is on.
func Free(folder string) (int64, error) {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(folder, &disk); err != nil {
		return 0, fmt.Errorf("the free room on the disk of %s can't be read: %w", folder, err)
	}
	return int64(disk.Bavail) * int64(disk.Bsize), nil
}
