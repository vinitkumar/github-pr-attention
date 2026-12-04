package update

import "os"

func renameInstall(staged, path string) error {
	return os.Rename(staged, path)
}
