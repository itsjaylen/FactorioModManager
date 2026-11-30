//go:build darwin

package fsutil

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

var errReflinkUnsupported = errors.New("fd reflink unsupported on darwin; using clonefile")

// tryClonePath uses macOS's native APFS Copy-on-Write clonefile(2) via libSystem (zero CGO!).
func tryClonePath(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	// clonefile requires dst not to exist yet.
	_ = os.Remove(dst)
	return unix.Clonefile(src, dst, 0)
}

func tryReflink(_, _ *os.File) error {
	return errReflinkUnsupported
}
