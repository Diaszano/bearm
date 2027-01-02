//go:build linux

package linux_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diaszano/bearm/internal/platform"
	linuxtrash "github.com/Diaszano/bearm/internal/trash/linux"
	"golang.org/x/sys/unix"
)

func TestRootResolverUsesHomeTrashOnSameDevice(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	target := filepath.Join(root, "target.txt")
	if err := os.WriteFile(target, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	resolver := linuxtrash.RootResolver{
		HomeTrash: filepath.Join(root, "home-trash"),
		UID:       1000,
		PerMount:  true,
	}

	got, err := resolver.Resolve(target)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if got.Path != resolver.HomeTrash {
		t.Fatalf("Path = %q, want %q", got.Path, resolver.HomeTrash)
	}
	if got.RelativeInfoPath {
		t.Fatal("RelativeInfoPath = true, want false")
	}
}

func TestRootEnsureCreatesFilesAndInfo(t *testing.T) {
	t.Parallel()

	root := linuxtrash.Root{Path: filepath.Join(t.TempDir(), "Trash")}
	if err := root.Ensure(); err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}

	for _, name := range []string{"files", "info"} {
		info, err := os.Stat(filepath.Join(root.Path, name))
		if err != nil {
			t.Fatalf("Stat(%q) error = %v", name, err)
		}
		if !info.IsDir() {
			t.Fatalf("%q is not a directory", name)
		}
	}
}

func TestRootResolverUsesHomeTrashWhenPerMountIsDisabled(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	target := filepath.Join(root, "target.txt")
	if err := os.WriteFile(target, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	resolver := linuxtrash.RootResolver{
		HomeTrash: filepath.Join(root, "home-trash"),
		UID:       1000,
		PerMount:  false,
	}

	got, err := resolver.Resolve(target)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if got.Path != resolver.HomeTrash {
		t.Fatalf("Path = %q, want %q", got.Path, resolver.HomeTrash)
	}
}

func TestRootResolverFailsClearlyOnUnwritableCrossDeviceMount(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("Skipping test because root can write to /")
	}

	root := t.TempDir()
	homeDev, err := platform.DeviceID(root)
	if err != nil {
		t.Fatal(err)
	}
	var target string
	for _, candidate := range []string{"/usr/bin", "/mnt/disks/gcloud", "/proc"} {
		dev, devErr := platform.DeviceID(candidate)
		if devErr != nil || dev == homeDev {
			continue
		}
		mp, mpErr := platform.MountPoint(candidate)
		if mpErr != nil || unix.Access(mp, unix.W_OK) == nil {
			continue
		}
		target = candidate
		break
	}
	if target == "" {
		t.Skipf("no unwritable cross-device target found relative to %s (dev %d)", root, homeDev)
	}

	resolver := linuxtrash.RootResolver{
		HomeTrash: filepath.Join(root, "home-trash"),
		UID:       os.Getuid(),
		PerMount:  true,
	}

	_, err = resolver.Resolve(target)
	if err == nil {
		t.Fatalf("Resolve(%q) succeeded, want error for unwritable cross-device mount", target)
	}
	if !strings.Contains(err.Error(), "per-mount trash") {
		t.Fatalf("Resolve(%q) error = %q, want substring %q", target, err.Error(), "per-mount trash")
	}
}

func TestRootResolverFailsWhenPerMountDisabledAcrossDevices(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	homeDev, err := platform.DeviceID(root)
	if err != nil {
		t.Fatal(err)
	}
	target := "/usr/bin"
	targetDev, err := platform.DeviceID(target)
	if err != nil {
		t.Fatal(err)
	}
	if homeDev == targetDev {
		target = "/dev/shm"
		targetDev, err = platform.DeviceID(target)
		if err != nil || homeDev == targetDev {
			t.Skipf("no cross-device target found relative to %s (dev %d)", root, homeDev)
		}
	}

	resolver := linuxtrash.RootResolver{
		HomeTrash: filepath.Join(root, "home-trash"),
		UID:       os.Getuid(),
		PerMount:  false,
	}

	_, err = resolver.Resolve(target)
	if err == nil {
		t.Fatalf("Resolve(%q) succeeded with PerMount=false across devices, want error", target)
	}
	if !strings.Contains(err.Error(), "trash.per_mount is disabled") {
		t.Fatalf("Resolve(%q) error = %q, want substring %q", target, err.Error(), "trash.per_mount is disabled")
	}
}

func TestRootEnsureRejectsSymlink(t *testing.T) {
	t.Parallel()

	rootPath := filepath.Join(t.TempDir(), "TrashSymlink")
	targetDir := t.TempDir()
	if err := os.Symlink(targetDir, rootPath); err != nil {
		t.Fatal(err)
	}

	root := linuxtrash.Root{Path: rootPath}
	if err := root.Ensure(); err == nil {
		t.Fatal("Ensure() succeeded, want error for symlink")
	}
}
