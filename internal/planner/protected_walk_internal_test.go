package planner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/safety"
)

func TestExpandTargetOneFileSystemBlocksSkippedMountAndAncestors(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	mnt := filepath.Join(root, "parent", "mnt")
	sibling := filepath.Join(root, "removable.txt")
	if err := os.MkdirAll(mnt, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sibling, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	policy, err := safety.NewPolicy(safety.Config{})
	if err != nil {
		t.Fatal(err)
	}

	fakeStat := func(path string) (os.FileInfo, uint64, error) {
		info, err := os.Lstat(path)
		if err != nil {
			return nil, 0, err
		}
		if path == mnt {
			return info, 2, nil
		}
		return info, 1, nil
	}

	targets, skipped, err := expandTarget(
		domain.PlannedTarget{
			InputPath:    root,
			AbsolutePath: root,
			Kind:         domain.TargetDir,
			DeviceID:     1,
		},
		domain.RemoveOptions{Recursive: true, OneFileSystem: true},
		policy,
		fakeStat,
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(skipped) != 1 || skipped[0].Status != domain.ItemFailed || !skipped[0].HasPath {
		t.Fatalf("skipped = %#v, want 1 ItemFailed with HasPath=true", skipped)
	}
	paths := map[string]bool{}
	for _, target := range targets {
		paths[target.AbsolutePath] = true
	}
	if paths[mnt] || paths[filepath.Dir(mnt)] || paths[root] {
		t.Fatalf("mount or ancestor was planned: %#v", paths)
	}
	if !paths[sibling] {
		t.Fatalf("sibling %q was not planned: %#v", sibling, paths)
	}
}
