//go:build windows

package fsutil

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// LinkDir links linkPath to targetDir on Windows.
// Tries a native symlink first; if unprivileged, creates an NTFS Directory Junction (`mklink /J`),
// which requires ZERO Administrator privileges or Developer Mode!
func LinkDir(targetDir, linkPath string) error {
	absTarget, err := filepath.Abs(targetDir)
	if err != nil {
		return err
	}
	absLink, err := filepath.Abs(linkPath)
	if err != nil {
		return err
	}
	if err := os.Symlink(absTarget, absLink); err == nil {
		return nil
	}
	cmd := exec.Command("cmd", "/C", "mklink", "/J", absLink, absTarget)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("create Windows directory junction: %w (%s)", err, string(out))
	}
	return nil
}

// IsLinkOrJunction reports whether path is a Windows symlink or NTFS reparse point (directory junction).
func IsLinkOrJunction(path string) (bool, error) {
	lstat, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	if lstat.Mode()&os.ModeSymlink != 0 {
		return true, nil
	}
	if data, ok := lstat.Sys().(*syscall.Win32FileAttributeData); ok {
		return data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0, nil
	}
	return false, nil
}

// RemoveLinkOrJunction safely unlinks a Windows symlink or NTFS junction without touching target contents.
func RemoveLinkOrJunction(path string) error {
	return os.Remove(path)
}
