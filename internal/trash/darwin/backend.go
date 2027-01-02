//go:build darwin

// Package darwin implements the macOS system Trash backend.
package darwin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/pathutil"
	"github.com/Diaszano/bearm/internal/trash"
	"github.com/Diaszano/bearm/internal/trash/macosputback"
)

// Method constants select how macOS Trash moves are performed.
const (
	MethodAuto   = "auto"
	MethodFinder = "finder"
	MethodNative = "native"
	MethodDirect = "direct"
)

// NativeMoveFunc moves an absolute path via macOS NSFileManager trashItemAtURL.
type NativeMoveFunc func(ctx context.Context, absPath string) (string, error)

// Options configures a multi-tier macOS Trash backend.
type Options struct {
	Method          string
	CommandRunner   macosputback.CommandFunc
	NativeMover     NativeMoveFunc
	GUISessionProbe func() bool
	DebugLog        func(string)
}

// Backend moves macOS targets into system-visible Trash directories.
type Backend struct {
	resolver    RootResolver
	clock       func() time.Time
	idGenerator func() (string, error)
	opts        Options
}

var _ domain.BatchTrashBackend = (*Backend)(nil)

// NewBackend creates a macOS trash backend defaulting to MethodDirect for deterministic isolated behavior.
func NewBackend(resolver RootResolver, clock func() time.Time, idGenerator func() (string, error)) *Backend {
	return NewBackendWithOptions(resolver, clock, idGenerator, Options{Method: MethodDirect})
}

// NewBackendWithOptions creates a macOS trash backend with explicit Finder/native/direct options.
func NewBackendWithOptions(
	resolver RootResolver,
	clock func() time.Time,
	idGenerator func() (string, error),
	opts Options,
) *Backend {
	if opts.Method == "" {
		opts.Method = MethodDirect
	}
	if opts.CommandRunner == nil {
		opts.CommandRunner = macosputback.DefaultCommandFunc
	}
	if opts.NativeMover == nil {
		opts.NativeMover = MoveViaNativeTrash
	}
	if opts.GUISessionProbe == nil {
		opts.GUISessionProbe = func() bool { return HasGUISession(os.Getenv) }
	}
	return &Backend{
		resolver:    resolver,
		clock:       clock,
		idGenerator: idGenerator,
		opts:        opts,
	}
}

// Name returns the backend identifier.
func (b *Backend) Name() string {
	return "darwin-system-trash"
}

// Resolve selects and prepares the trash root for target.
func (b *Backend) Resolve(ctx context.Context, target domain.PlannedTarget) (domain.Destination, error) {
	if err := ctx.Err(); err != nil {
		return domain.Destination{}, err
	}
	root, err := b.resolver.Resolve(target.AbsolutePath)
	if err != nil {
		return domain.Destination{}, err
	}

	return domain.Destination{
		Root:     root.Path,
		FilesDir: root.Path,
		InfoDir:  filepath.Join(root.Path, ".bearm-info"),
	}, nil
}

// Move moves a single target into its resolved macOS Trash directory.
func (b *Backend) Move(
	ctx context.Context,
	target domain.PlannedTarget,
	destination domain.Destination,
	operationID string,
) (domain.TrashRecord, error) {
	outcomes := b.MoveBatch(ctx, []domain.BatchMoveItem{{
		Target:      target,
		Destination: destination,
	}}, operationID)
	return outcomes[0].Record, outcomes[0].Err
}

// MoveBatch moves multiple targets using the configured macOS trash method.
// Symlinks are always routed to moveDirect so Finder never dereferences targets or fails on dangling links.
func (b *Backend) MoveBatch(
	ctx context.Context,
	items []domain.BatchMoveItem,
	operationID string,
) []domain.BatchItemOutcome {
	outcomes := make([]domain.BatchItemOutcome, len(items))
	if len(items) == 0 {
		return outcomes
	}
	if err := ctx.Err(); err != nil {
		for i := range outcomes {
			outcomes[i].Err = err
		}
		return outcomes
	}
	if operationID == "" {
		err := errors.New("operation ID is required")
		for i := range outcomes {
			outcomes[i].Err = err
		}
		return outcomes
	}

	method := b.opts.Method
	if method == MethodDirect {
		for i, item := range items {
			rec, err := b.moveDirect(ctx, item.Target, item.Destination, operationID)
			outcomes[i] = domain.BatchItemOutcome{Record: rec, Err: err}
		}
		return outcomes
	}

	// Partition symlinks directly to moveDirect in ALL modes.
	var nonSymlinkIndices []int
	for i, item := range items {
		if item.Target.Kind == domain.TargetSymlink {
			b.debugf("darwin trash: routing symlink %q directly to RenameNoReplace", item.Target.AbsolutePath)
			rec, err := b.moveDirect(ctx, item.Target, item.Destination, operationID)
			outcomes[i] = domain.BatchItemOutcome{Record: rec, Err: err}
			continue
		}
		nonSymlinkIndices = append(nonSymlinkIndices, i)
	}
	if len(nonSymlinkIndices) == 0 {
		return outcomes
	}

	switch method {
	case MethodFinder:
		b.moveFinderBatch(ctx, items, nonSymlinkIndices, operationID, outcomes, false)
	case MethodNative:
		for _, idx := range nonSymlinkIndices {
			rec, err := b.moveNative(ctx, items[idx].Target, items[idx].Destination, operationID)
			outcomes[idx] = domain.BatchItemOutcome{Record: rec, Err: err}
		}
	case MethodAuto:
		if b.opts.GUISessionProbe() {
			b.moveFinderBatch(ctx, items, nonSymlinkIndices, operationID, outcomes, true)
			return outcomes
		}
		b.debugf("darwin trash: no Aqua GUI session detected; falling back to native/direct")
		for _, idx := range nonSymlinkIndices {
			rec, err := b.moveNativeOrDirect(ctx, items[idx].Target, items[idx].Destination, operationID)
			outcomes[idx] = domain.BatchItemOutcome{Record: rec, Err: err}
		}
	default:
		err := fmt.Errorf("unsupported macOS trash method %q", method)
		for _, idx := range nonSymlinkIndices {
			outcomes[idx].Err = err
		}
	}
	return outcomes
}

func (b *Backend) moveFinderBatch(
	ctx context.Context,
	items []domain.BatchMoveItem,
	indices []int,
	operationID string,
	outcomes []domain.BatchItemOutcome,
	allowFallback bool,
) {
	paths := make([]string, len(indices))
	for i, idx := range indices {
		paths[i] = items[idx].Target.AbsolutePath
	}

	trashedPaths, err := macosputback.MoveViaFinderJXA(ctx, b.opts.CommandRunner, paths)
	if err != nil {
		if allowFallback && macosputback.IsFinderUnavailable(err) {
			b.debugf("darwin trash: Finder unavailable (%v); falling back to native/direct", err)
			for _, idx := range indices {
				item := items[idx]
				if _, lerr := os.Lstat(item.Target.AbsolutePath); os.IsNotExist(lerr) {
					outcomes[idx].Err = fmt.Errorf("source vanished after failed Finder attempt: %w", err)
					continue
				}
				rec, fallbackErr := b.moveNativeOrDirect(ctx, item.Target, item.Destination, operationID)
				outcomes[idx] = domain.BatchItemOutcome{Record: rec, Err: fallbackErr}
			}
			return
		}
		if macosputback.IsTCCAutomationDenied(err) {
			err = fmt.Errorf(
				"macOS Automation permission denied for Finder; enable System Settings > Privacy & Security > Automation > <Terminal> > Finder, or set trash.macos_method = \"native\": %w",
				err,
			)
		}
		for _, idx := range indices {
			outcomes[idx].Err = err
		}
		return
	}

	for i, idx := range indices {
		item := items[idx]
		trashedPath := trashedPaths[i]
		if verifyErr := verifyTrashedMove(item.Target.AbsolutePath, trashedPath, item.Destination.Root); verifyErr != nil {
			outcomes[idx].Err = verifyErr
			continue
		}
		rec, recErr := b.recordMovedItem(item.Target, item.Destination, trashedPath, operationID)
		outcomes[idx] = domain.BatchItemOutcome{Record: rec, Err: recErr}
	}
}

func (b *Backend) moveNativeOrDirect(
	ctx context.Context,
	target domain.PlannedTarget,
	destination domain.Destination,
	operationID string,
) (domain.TrashRecord, error) {
	rec, err := b.moveNative(ctx, target, destination, operationID)
	if err == nil {
		return rec, nil
	}
	if _, lerr := os.Lstat(target.AbsolutePath); os.IsNotExist(lerr) {
		return domain.TrashRecord{}, err
	}
	b.debugf("darwin trash: native trash failed for %q (%v); falling back to direct rename", target.AbsolutePath, err)
	return b.moveDirect(ctx, target, destination, operationID)
}

func (b *Backend) moveNative(
	ctx context.Context,
	target domain.PlannedTarget,
	destination domain.Destination,
	operationID string,
) (domain.TrashRecord, error) {
	if err := ctx.Err(); err != nil {
		return domain.TrashRecord{}, err
	}
	trashedPath, err := b.opts.NativeMover(ctx, target.AbsolutePath)
	if err != nil {
		return domain.TrashRecord{}, err
	}
	if err := verifyTrashedMove(target.AbsolutePath, trashedPath, destination.Root); err != nil {
		return domain.TrashRecord{}, err
	}
	return b.recordMovedItem(target, destination, trashedPath, operationID)
}

func (b *Backend) moveDirect(
	ctx context.Context,
	target domain.PlannedTarget,
	destination domain.Destination,
	operationID string,
) (domain.TrashRecord, error) {
	if err := ctx.Err(); err != nil {
		return domain.TrashRecord{}, err
	}
	if operationID == "" {
		return domain.TrashRecord{}, errors.New("operation ID is required")
	}

	itemID, err := b.idGenerator()
	if err != nil {
		return domain.TrashRecord{}, err
	}

	deletedAt := b.clock()
	metadata, err := trash.RenderMetadata(target.AbsolutePath, deletedAt)
	if err != nil {
		return domain.TrashRecord{}, err
	}

	reservation, err := trash.ReserveAndMove(
		destination.FilesDir,
		destination.InfoDir,
		filepath.Base(target.AbsolutePath),
		itemID,
		".json",
		metadata,
		func(dst string) error {
			return trash.RenameNoReplace(target.AbsolutePath, dst)
		},
	)
	if err != nil {
		return domain.TrashRecord{}, err
	}

	return domain.TrashRecord{
		SchemaVersion: 1,
		ItemID:        itemID,
		OperationID:   operationID,
		OriginalPath:  target.AbsolutePath,
		TrashedPath:   reservation.TargetPath,
		Backend:       b.Name(),
		DeviceID:      target.DeviceID,
		DeletedAt:     deletedAt.UTC(),
		Status:        "trashed",
	}, nil
}

func (b *Backend) recordMovedItem(
	target domain.PlannedTarget,
	destination domain.Destination,
	trashedPath string,
	operationID string,
) (domain.TrashRecord, error) {
	itemID, err := b.idGenerator()
	if err != nil {
		return domain.TrashRecord{}, err
	}
	deletedAt := b.clock()

	// Best-effort .bearm-info sidecar so Bearm restore/doctor keep metadata parity with direct mode.
	if destination.InfoDir != "" {
		if metadata, merr := trash.RenderMetadata(target.AbsolutePath, deletedAt); merr == nil {
			sidecarPath := filepath.Join(destination.InfoDir, filepath.Base(trashedPath)+".json")
			if err := os.MkdirAll(destination.InfoDir, 0o700); err == nil {
				file, err := os.OpenFile(sidecarPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
				if err != nil {
					b.debugf("darwin trash: best-effort sidecar write failed for %q: %v", sidecarPath, err)
				} else {
					_, writeErr := file.Write(metadata)
					closeErr := file.Close()
					if writeErr != nil {
						b.debugf("darwin trash: best-effort sidecar write failed for %q: %v", sidecarPath, writeErr)
					} else if closeErr != nil {
						b.debugf("darwin trash: best-effort sidecar close failed for %q: %v", sidecarPath, closeErr)
					}
				}
			}
		}
	}

	return domain.TrashRecord{
		SchemaVersion: 1,
		ItemID:        itemID,
		OperationID:   operationID,
		OriginalPath:  target.AbsolutePath,
		TrashedPath:   trashedPath,
		Backend:       b.Name(),
		DeviceID:      target.DeviceID,
		DeletedAt:     deletedAt.UTC(),
		Status:        "trashed",
	}, nil
}

func verifyTrashedMove(sourcePath, trashedPath, trashRoot string) error {
	if _, err := os.Lstat(sourcePath); err == nil {
		return fmt.Errorf("source still exists after trash move: %q", sourcePath)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("verify source removed %q: %w", sourcePath, err)
	}
	if _, err := os.Lstat(trashedPath); err != nil {
		return fmt.Errorf("verify trashed destination %q: %w", trashedPath, err)
	}
	if trashRoot != "" && !isTrashedWithinRoot(trashedPath, trashRoot) {
		return fmt.Errorf("trashed destination %q is outside resolved trash root %q", trashedPath, trashRoot)
	}
	return nil
}

func isTrashedWithinRoot(trashedPath, trashRoot string) bool {
	if pathutil.IsEqualOrDescendant(trashedPath, trashRoot) {
		return true
	}
	canonTrashed := trashedPath
	if resolved, err := pathutil.CanonicalizeKeepFinalSymlink(trashedPath); err == nil {
		canonTrashed = resolved
	}
	canonRoot := trashRoot
	if resolved, err := pathutil.CanonicalizeKeepFinalSymlink(trashRoot); err == nil {
		canonRoot = resolved
	}
	return pathutil.IsEqualOrDescendant(canonTrashed, trashRoot) ||
		pathutil.IsEqualOrDescendant(trashedPath, canonRoot) ||
		pathutil.IsEqualOrDescendant(canonTrashed, canonRoot)
}

func (b *Backend) debugf(format string, args ...any) {
	if b.opts.DebugLog != nil {
		b.opts.DebugLog(fmt.Sprintf(format, args...))
	}
}
