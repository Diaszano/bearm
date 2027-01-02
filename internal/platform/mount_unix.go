//go:build linux || darwin

package platform

import (
	"path/filepath"
)

// MountPoint returns the top directory on the same device as path.
func MountPoint(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}

	info, device, err := StatTarget(absolute)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		absolute = filepath.Dir(absolute)
	}

	current := filepath.Clean(absolute)
	for {
		parent := filepath.Dir(current)
		if parent == current {
			return current, nil
		}

		parentDevice, err := DeviceID(parent)
		if err != nil {
			return "", err
		}
		if parentDevice != device {
			return current, nil
		}

		current = parent
	}
}
