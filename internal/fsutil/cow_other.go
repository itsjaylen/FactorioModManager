//go:build !linux && !darwin

package fsutil

import (
	"errors"
	"os"
)

var errReflinkUnsupported = errors.New("reflink unsupported on this platform")

func tryClonePath(_, _ string) error {
	return errReflinkUnsupported
}

func tryReflink(_, _ *os.File) error {
	return errReflinkUnsupported
}
