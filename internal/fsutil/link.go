package fsutil

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// LinkFile places src into dst according to linkMode:
//   - "copy": copies the file (automatically using CoW reflink if the filesystem supports FICLONE!)
//   - "reflink": tries kernel CoW reflink -> hardlink -> symlink -> copy
//   - "hardlink": creates a hard link (falls back to CoW copy if cross-device)
//   - "symlink": creates a symlink (falls back to hardlink on Windows, then CoW copy)
//   - "auto" (or ""): symlink on Unix, hardlink -> symlink -> copy on Windows (zero admin rights required!)
func LinkFile(src, dst, linkMode string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	_ = os.RemoveAll(dst)

	switch linkMode {
	case "copy":
		_, err := CopyFileCoW(src, dst)
		return err
	case "reflink":
		if used, err := CopyFileCoW(src, dst); err == nil && used {
			return nil
		} else if err == nil {
			// CopyFileCoW succeeded via standard copy; reflink wasn't available, which is fine.
			return nil
		}
		if err := os.Link(src, dst); err == nil {
			return nil
		}
		if err := os.Symlink(src, dst); err == nil {
			return nil
		}
		return CopyFile(src, dst)
	case "hardlink":
		if err := os.Link(src, dst); err == nil {
			return nil
		}
		_, err := CopyFileCoW(src, dst)
		return err
	case "symlink":
		if err := os.Symlink(src, dst); err == nil {
			return nil
		}
		if err := os.Link(src, dst); err == nil {
			return nil
		}
		_, err := CopyFileCoW(src, dst)
		return err
	default: // "auto"
		if runtime.GOOS == "windows" {
			// On Windows, NTFS hardlinks require zero elevated privileges and use zero extra disk space.
			if err := os.Link(src, dst); err == nil {
				return nil
			}
			if err := os.Symlink(src, dst); err == nil {
				return nil
			}
			return CopyFile(src, dst)
		}
		if err := os.Symlink(src, dst); err == nil {
			return nil
		}
		if err := os.Link(src, dst); err == nil {
			return nil
		}
		_, err := CopyFileCoW(src, dst)
		return err
	}
}

// CopyFileCoW copies src to dst using a kernel Copy-on-Write reflink
// (FICLONE on Linux Btrfs/XFS/bcachefs, or APFS clonefile on macOS)
// when supported by the filesystem, transparently falling back to a regular byte copy otherwise.
// Returns usedCoW=true if the kernel reflink succeeded (zero extra disk blocks allocated!).
func CopyFileCoW(src, dst string) (usedCoW bool, err error) {
	// Fast path for macOS APFS clonefile(2).
	if err := tryClonePath(src, dst); err == nil {
		return true, nil
	}

	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, err
	}
	out, err := os.Create(dst)
	if err != nil {
		return false, err
	}

	if err := tryReflink(in, out); err == nil {
		if closeErr := out.Close(); closeErr != nil {
			_ = os.Remove(dst)
			return false, closeErr
		}
		return true, nil
	}

	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return false, err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return false, err
	}
	return false, nil
}

// CopyFile copies a single file from src to dst (using CoW reflink automatically if available).
func CopyFile(src, dst string) error {
	_, err := CopyFileCoW(src, dst)
	return err
}

// CopyDirCoW recursively copies a directory tree, using kernel CoW reflinks for regular files where
// supported and preserving symlinks. Returns counts of CoW-cloned files and regular copied files.
func CopyDirCoW(src, dst string) (cowFiles int, regularFiles int, err error) {
	err = filepath.Walk(src, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)

		lstat, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if lstat.Mode()&os.ModeSymlink != 0 {
			linkDest, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(linkDest, target); err == nil {
				return nil
			}
			if resolved, statErr := os.Stat(path); statErr == nil && !resolved.IsDir() {
				used, cpErr := CopyFileCoW(path, target)
				if cpErr != nil {
					return cpErr
				}
				if used {
					cowFiles++
				} else {
					regularFiles++
				}
			}
			return nil
		}
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode())
		}
		used, cpErr := CopyFileCoW(path, target)
		if cpErr != nil {
			return cpErr
		}
		if used {
			cowFiles++
		} else {
			regularFiles++
		}
		return nil
	})
	return cowFiles, regularFiles, err
}

// CopyDirPreserveSymlinks recursively copies a directory tree, preserving symlinks and using CoW reflinks where supported.
func CopyDirPreserveSymlinks(src, dst string) error {
	_, _, err := CopyDirCoW(src, dst)
	return err
}
