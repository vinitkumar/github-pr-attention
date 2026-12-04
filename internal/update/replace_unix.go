//go:build darwin || linux

package update

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func replace(original *os.File, staged, path string) error {
	// Concurrent updaters must compare and replace under the same inode lock.
	if err := unix.Flock(int(original.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	before, err := original.Stat()
	if err != nil {
		return err
	}
	now, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(before, now) {
		return errors.New("installation changed during update")
	}
	return renameInstall(staged, path)
}
