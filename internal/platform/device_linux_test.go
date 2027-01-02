//go:build linux

package platform_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Diaszano/bearm/internal/platform"
)

func TestDeviceIDMatchesParentFilesystem(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	rootID, err := platform.DeviceID(root)
	if err != nil {
		t.Fatal(err)
	}
	fileID, err := platform.DeviceID(file)
	if err != nil {
		t.Fatal(err)
	}
	if rootID != fileID {
		t.Fatalf("root device = %d, file device = %d", rootID, fileID)
	}
}

func TestStatTargetMatchesDeviceIDAndSymlinkNoFollow(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "dangling")
	if err := os.Symlink(filepath.Join(root, "missing"), link); err != nil {
		t.Fatal(err)
	}

	dirInfo, dirDev, err := platform.StatTarget(root)
	if err != nil || !dirInfo.IsDir() {
		t.Fatalf("StatTarget(root) = %v, %d, %v", dirInfo, dirDev, err)
	}
	linkInfo, linkDev, err := platform.StatTarget(link)
	if err != nil || linkInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("StatTarget(link) = %v, %d, %v", linkInfo, linkDev, err)
	}
	if dirDev != linkDev {
		t.Fatalf("dirDev = %d, linkDev = %d, want equal on same mount", dirDev, linkDev)
	}

	dirID, err := platform.DeviceID(root)
	if err != nil {
		t.Fatalf("DeviceID(root) error = %v", err)
	}
	if dirDev != dirID {
		t.Fatalf("StatTarget(root) dev = %d, DeviceID(root) = %d", dirDev, dirID)
	}
	fileInfo, fileDev, err := platform.StatTarget(file)
	if err != nil || !fileInfo.Mode().IsRegular() {
		t.Fatalf("StatTarget(file) = %v, %d, %v", fileInfo, fileDev, err)
	}
	if dirDev != fileDev {
		t.Fatalf("dirDev = %d, fileDev = %d, want equal on same mount", dirDev, fileDev)
	}
}

func TestMountPointReturnsAbsoluteExistingDirectory(t *testing.T) {
	t.Parallel()

	got, err := platform.MountPoint(t.TempDir())
	if err != nil {
		t.Fatalf("MountPoint() error = %v", err)
	}
	info, err := os.Stat(got)
	if err != nil {
		t.Fatalf("Stat(%q) error = %v", got, err)
	}
	if !info.IsDir() {
		t.Fatalf("mount point %q is not a directory", got)
	}
}

func TestMountPointHandlesFilePath(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := platform.MountPoint(file)
	if err != nil {
		t.Fatalf("MountPoint() error = %v", err)
	}
	info, err := os.Stat(got)
	if err != nil {
		t.Fatalf("Stat(%q) error = %v", got, err)
	}
	if !info.IsDir() {
		t.Fatalf("mount point %q is not a directory", got)
	}
}
