package update

import "golang.org/x/sys/unix"

func renameInstall(staged, path string) error {
	// Swap the entire signed bundle or CLI in one operation on the same volume.
	return unix.RenamexNp(staged, path, unix.RENAME_SWAP)
}
