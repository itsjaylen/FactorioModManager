//go:build !windows

package fsutil

import "os"

// LinkDir creates a directory symlink at linkPath pointing to targetDir.
func LinkDir(targetDir, linkPath string) error {
	return os.Symlink(targetDir, linkPath)
}

// IsLinkOrJunction reports whether path is a symlink.
func IsLinkOrJunction(path string) (bool, error) {
	lstat, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	return lstat.Mode()&os.ModeSymlink != 0, nil
}

// RemoveLinkOrJunction safely removes a symlink without deleting the target directory contents.
func RemoveLinkOrJunction(path string) error {
	return os.Remove(path)
}
