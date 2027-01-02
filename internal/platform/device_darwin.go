//go:build darwin

package platform

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// DeviceID returns the filesystem device ID for path without following a final symlink.
func DeviceID(path string) (uint64, error) {
	var stat unix.Stat_t
	if err := unix.Lstat(path, &stat); err != nil {
		return 0, err
	}

	return uint64(stat.Dev), nil
}

func deviceIDFromInfo(path string, info os.FileInfo) (uint64, error) {
	if sys, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(sys.Dev), nil
	}
	return DeviceID(path)
}
