//go:build linux

package platform

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// DeviceID returns the mount ID (or filesystem device ID on kernels without
// STATX_MNT_ID) for path without following a final symlink. Using the VFS mount
// ID keeps directories and regular files consistent on overlayfs.
func DeviceID(path string) (uint64, error) {
	var stx unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_MNT_ID, &stx); err == nil && stx.Mask&unix.STATX_MNT_ID != 0 {
		return stx.Mnt_id, nil
	}

	var stat unix.Stat_t
	if err := unix.Lstat(path, &stat); err != nil {
		return 0, err
	}
	if (stat.Mode & unix.S_IFMT) != unix.S_IFDIR {
		var parentStat unix.Stat_t
		if err := unix.Lstat(filepath.Dir(path), &parentStat); err == nil {
			return parentStat.Dev, nil
		}
	}

	return stat.Dev, nil
}

func deviceIDFromInfo(path string, _ os.FileInfo) (uint64, error) {
	return DeviceID(path)
}
