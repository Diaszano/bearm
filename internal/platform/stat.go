//go:build linux || darwin

package platform

import "os"

// StatTarget returns file metadata for path without following a final symlink,
// along with its mount-consistent device or VFS mount ID.
func StatTarget(path string) (os.FileInfo, uint64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	id, err := deviceIDFromInfo(path, info)
	if err != nil {
		return nil, 0, err
	}
	return info, id, nil
}
