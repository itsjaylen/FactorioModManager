//go:build linux

package fsutil

import (
	"errors"
	"os"
	"syscall"
)

// ficloneIoctl is Linux's FICLONE ioctl number (_IOW(0x94, 9, int) = 0x40049409)
// supported on Btrfs, XFS (reflink=1), bcachefs, OCFS2, and overlayfs-over-reflink.
const ficloneIoctl = 0x40049409

var errClonePathUnsupported = errors.New("path clonefile unsupported on linux; using FICLONE")

func tryClonePath(_, _ string) error {
	return errClonePathUnsupported
}

// tryReflink attempts an O(1) kernel copy-on-write clone from src to dst.
func tryReflink(src, dst *os.File) error {
	var ioctlErr syscall.Errno
	srcConn, err := src.SyscallConn()
	if err != nil {
		return err
	}
	dstConn, err := dst.SyscallConn()
	if err != nil {
		return err
	}
	err = dstConn.Control(func(dstFD uintptr) {
		_ = srcConn.Control(func(srcFD uintptr) {
			_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, dstFD, ficloneIoctl, srcFD)
			ioctlErr = errno
		})
	})
	if err != nil {
		return err
	}
	if ioctlErr != 0 {
		return ioctlErr
	}
	return nil
}
