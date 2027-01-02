//go:build darwin

package darwin_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Diaszano/bearm/internal/domain"
	darwintrash "github.com/Diaszano/bearm/internal/trash/darwin"
)

var _ domain.TrashBackend = (*darwintrash.Backend)(nil)

func TestBackendMovesFileIntoHomeTrash(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	source := filepath.Join(home, "file.txt")
	if err := os.WriteFile(source, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	backend := darwintrash.NewBackend(
		darwintrash.NewRootResolver(home, os.Getuid()),
		func() time.Time { return time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC) },
		func() (string, error) { return "item-1", nil },
	)

	target := domain.PlannedTarget{
		InputPath:    source,
		AbsolutePath: source,
		Kind:         domain.TargetFile,
		DeviceID:     1,
	}

	destination, err := backend.Resolve(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	record, err := backend.Move(context.Background(), target, destination, "operation-1")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(source); !os.IsNotExist(err) {
		t.Fatalf("source still exists: %v", err)
	}
	if got, err := os.ReadFile(record.TrashedPath); err != nil || string(got) != "data" {
		t.Fatalf("trashed data = %q, error = %v", got, err)
	}
	if record.Backend != "darwin-system-trash" {
		t.Fatalf("Backend = %q", record.Backend)
	}
	if record.ItemID != "item-1" || record.OperationID != "operation-1" {
		t.Fatalf("record = %#v", record)
	}
}

func TestBackendResolveFailsWhenContextCancelled(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	source := filepath.Join(home, "file.txt")
	backend := darwintrash.NewBackend(
		darwintrash.NewRootResolver(home, os.Getuid()),
		time.Now,
		func() (string, error) { return "item-1", nil },
	)

	target := domain.PlannedTarget{
		InputPath:    source,
		AbsolutePath: source,
		Kind:         domain.TargetFile,
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := backend.Resolve(ctx, target); err == nil {
		t.Fatal("expected error for canceled context in Resolve(), got nil")
	}
}

func TestBackendMoveFailsWhenContextCancelled(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	source := filepath.Join(home, "file.txt")
	if err := os.WriteFile(source, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	backend := darwintrash.NewBackend(
		darwintrash.NewRootResolver(home, os.Getuid()),
		time.Now,
		func() (string, error) { return "item-1", nil },
	)

	target := domain.PlannedTarget{
		InputPath:    source,
		AbsolutePath: source,
		Kind:         domain.TargetFile,
	}
	destination := domain.Destination{
		Root:     filepath.Join(home, ".Trash"),
		FilesDir: filepath.Join(home, ".Trash"),
		InfoDir:  filepath.Join(home, ".Trash", ".bearm-info"),
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := backend.Move(ctx, target, destination, "op-1"); err == nil {
		t.Fatal("expected error for canceled context in Move(), got nil")
	}
}

func TestBackendMoveFailsWithEmptyOperationID(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	source := filepath.Join(home, "file.txt")
	if err := os.WriteFile(source, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	backend := darwintrash.NewBackend(
		darwintrash.NewRootResolver(home, os.Getuid()),
		time.Now,
		func() (string, error) { return "item-1", nil },
	)

	target := domain.PlannedTarget{
		InputPath:    source,
		AbsolutePath: source,
		Kind:         domain.TargetFile,
	}
	destination := domain.Destination{
		Root:     filepath.Join(home, ".Trash"),
		FilesDir: filepath.Join(home, ".Trash"),
		InfoDir:  filepath.Join(home, ".Trash", ".bearm-info"),
	}

	if _, err := backend.Move(context.Background(), target, destination, ""); err == nil {
		t.Fatal("expected error with empty operation ID, got nil")
	}
}

func TestBackendMoveRevertsOnIDGeneratorFailure(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	source := filepath.Join(home, "file.txt")
	if err := os.WriteFile(source, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	idErr := errors.New("id generation failed")
	backend := darwintrash.NewBackend(
		darwintrash.NewRootResolver(home, os.Getuid()),
		time.Now,
		func() (string, error) { return "", idErr },
	)

	target := domain.PlannedTarget{
		InputPath:    source,
		AbsolutePath: source,
		Kind:         domain.TargetFile,
	}
	destination := domain.Destination{
		Root:     filepath.Join(home, ".Trash"),
		FilesDir: filepath.Join(home, ".Trash"),
		InfoDir:  filepath.Join(home, ".Trash", ".bearm-info"),
	}

	if _, err := backend.Move(context.Background(), target, destination, "op-1"); !errors.Is(err, idErr) {
		t.Fatalf("expected error %v, got %v", idErr, err)
	}

	if _, err := os.Lstat(source); err != nil {
		t.Fatalf("source file was modified or deleted: %v", err)
	}

	entries, err := os.ReadDir(destination.InfoDir)
	if err == nil && len(entries) > 0 {
		t.Fatalf("metadata was not cleaned up: %d files remain", len(entries))
	}
}

func TestBackendMoveRollsBackMetadataWhenRenameFails(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	source := filepath.Join(home, "missing.txt")

	backend := darwintrash.NewBackend(
		darwintrash.NewRootResolver(home, os.Getuid()),
		time.Now,
		func() (string, error) { return "item-1", nil },
	)

	target := domain.PlannedTarget{
		InputPath:    source,
		AbsolutePath: source,
		Kind:         domain.TargetFile,
	}

	destination := domain.Destination{
		Root:     filepath.Join(home, ".Trash"),
		FilesDir: filepath.Join(home, ".Trash"),
		InfoDir:  filepath.Join(home, ".Trash", ".bearm-info"),
	}
	if err := os.MkdirAll(destination.InfoDir, 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := backend.Move(context.Background(), target, destination, "operation-1"); err == nil {
		t.Fatal("Move() error = nil, want non-nil")
	}

	entries, err := os.ReadDir(destination.InfoDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("metadata entries = %d, want 0", len(entries))
	}
}

func TestDarwinBackendRoutesSymlinksToDirectInFinderMode(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	trashRoot := filepath.Join(home, ".Trash")
	infoDir := filepath.Join(trashRoot, ".bearm-info")
	if err := os.MkdirAll(infoDir, 0o700); err != nil {
		t.Fatal(err)
	}
	targetFile := filepath.Join(home, "real.txt")
	if err := os.WriteFile(targetFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(home, "link.txt")
	if err := os.Symlink(targetFile, linkPath); err != nil {
		t.Fatal(err)
	}

	finderCalled := false
	backend := darwintrash.NewBackendWithOptions(
		darwintrash.NewRootResolver(home, os.Getuid()),
		func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC) },
		func() (string, error) { return "sym-1", nil },
		darwintrash.Options{
			Method: darwintrash.MethodFinder,
			CommandRunner: func(context.Context, string, string, ...string) ([]byte, []byte, error) {
				finderCalled = true
				return nil, nil, errors.New("finder must not be called for symlinks")
			},
			GUISessionProbe: func() bool { return true },
		},
	)

	dest := domain.Destination{Root: trashRoot, FilesDir: trashRoot, InfoDir: infoDir}
	outcomes := backend.MoveBatch(context.Background(), []domain.BatchMoveItem{{
		Target: domain.PlannedTarget{
			InputPath:    linkPath,
			AbsolutePath: linkPath,
			Kind:         domain.TargetSymlink,
			DeviceID:     1,
		},
		Destination: dest,
	}}, "op-sym")

	if finderCalled {
		t.Fatal("Finder command runner was called for a symlink target")
	}
	if len(outcomes) != 1 || outcomes[0].Err != nil {
		t.Fatalf("outcomes = %#v, want single success", outcomes)
	}
	if _, err := os.Lstat(targetFile); err != nil {
		t.Fatalf("symlink target was disturbed: %v", err)
	}
	if fi, err := os.Lstat(outcomes[0].Record.TrashedPath); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("trashed item is not symlink: info=%v err=%v", fi, err)
	}
}

func TestDarwinBackendAutoFallsBackOnTCCError1743(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	trashRoot := filepath.Join(home, ".Trash")
	infoDir := filepath.Join(trashRoot, ".bearm-info")
	if err := os.MkdirAll(infoDir, 0o700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(home, "doc.txt")
	if err := os.WriteFile(source, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	nativeCalled := false
	backend := darwintrash.NewBackendWithOptions(
		darwintrash.NewRootResolver(home, os.Getuid()),
		func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC) },
		func() (string, error) { return "item-tcc", nil },
		darwintrash.Options{
			Method: darwintrash.MethodAuto,
			CommandRunner: func(context.Context, string, string, ...string) ([]byte, []byte, error) {
				return nil, []byte("Not authorized to send Apple events to Finder. (-1743)"), errors.New("exit status 1")
			},
			NativeMover: func(_ context.Context, absPath string) (string, error) {
				nativeCalled = true
				dst := filepath.Join(trashRoot, filepath.Base(absPath))
				if err := os.Rename(absPath, dst); err != nil {
					return "", err
				}
				return dst, nil
			},
			GUISessionProbe: func() bool { return true },
		},
	)

	dest := domain.Destination{Root: trashRoot, FilesDir: trashRoot, InfoDir: infoDir}
	outcomes := backend.MoveBatch(context.Background(), []domain.BatchMoveItem{{
		Target: domain.PlannedTarget{
			InputPath:    source,
			AbsolutePath: source,
			Kind:         domain.TargetFile,
			DeviceID:     1,
		},
		Destination: dest,
	}}, "op-tcc")

	if !nativeCalled {
		t.Fatal("expected NativeMover fallback after TCC -1743")
	}
	if len(outcomes) != 1 || outcomes[0].Err != nil {
		t.Fatalf("outcomes = %#v, want success via native fallback", outcomes)
	}
	if _, err := os.Lstat(source); !os.IsNotExist(err) {
		t.Fatalf("source still exists: %v", err)
	}
	sidecar := filepath.Join(infoDir, filepath.Base(outcomes[0].Record.TrashedPath)+".json")
	if _, err := os.Lstat(sidecar); err != nil {
		t.Fatalf("expected sidecar %q: %v", sidecar, err)
	}
}

func TestDarwinBackendFinderBatchWritesSidecarAndRecordsResultingPaths(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	trashRoot := filepath.Join(home, ".Trash")
	infoDir := filepath.Join(trashRoot, ".bearm-info")
	if err := os.MkdirAll(infoDir, 0o700); err != nil {
		t.Fatal(err)
	}
	srcA := filepath.Join(home, "a.txt")
	srcB := filepath.Join(home, "b.txt")
	for _, p := range []string{srcA, srcB} {
		if err := os.WriteFile(p, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	seq := 0
	backend := darwintrash.NewBackendWithOptions(
		darwintrash.NewRootResolver(home, os.Getuid()),
		func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC) },
		func() (string, error) {
			seq++
			return fmt.Sprintf("id-%d", seq), nil
		},
		darwintrash.Options{
			Method: darwintrash.MethodFinder,
			CommandRunner: func(_ context.Context, _ string, _ string, args ...string) ([]byte, []byte, error) {
				paths := args[3:]
				out := make([]string, len(paths))
				for i, p := range paths {
					dst := filepath.Join(trashRoot, filepath.Base(p)+" 12-00-00")
					if err := os.Rename(p, dst); err != nil {
						return nil, nil, err
					}
					out[i] = dst
				}
				b, err := json.Marshal(out)
				return b, nil, err
			},
			GUISessionProbe: func() bool { return true },
		},
	)

	dest := domain.Destination{Root: trashRoot, FilesDir: trashRoot, InfoDir: infoDir}
	outcomes := backend.MoveBatch(context.Background(), []domain.BatchMoveItem{
		{
			Target:      domain.PlannedTarget{InputPath: srcA, AbsolutePath: srcA, Kind: domain.TargetFile, DeviceID: 1},
			Destination: dest,
		},
		{
			Target:      domain.PlannedTarget{InputPath: srcB, AbsolutePath: srcB, Kind: domain.TargetFile, DeviceID: 1},
			Destination: dest,
		},
	}, "op-finder")

	if len(outcomes) != 2 {
		t.Fatalf("len(outcomes) = %d, want 2", len(outcomes))
	}
	for i, o := range outcomes {
		if o.Err != nil {
			t.Fatalf("outcome[%d] err = %v", i, o.Err)
		}
		if o.Record.TrashedPath == "" {
			t.Fatalf("outcome[%d] empty TrashedPath", i)
		}
		sidecar := filepath.Join(infoDir, filepath.Base(o.Record.TrashedPath)+".json")
		if _, err := os.Lstat(sidecar); err != nil {
			t.Fatalf("outcome[%d] missing sidecar %q: %v", i, sidecar, err)
		}
	}
}
