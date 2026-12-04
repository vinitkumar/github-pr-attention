//go:build !darwin && !linux

package update

import (
	"errors"
	"os"
)

func replace(_ *os.File, _, _ string) error {
	return errors.New("no release for this platform")
}
