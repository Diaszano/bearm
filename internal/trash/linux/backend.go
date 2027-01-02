//go:build linux

// Package linux implements the FreeDesktop Trash backend.
package linux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/trash"
)

// Backend moves Linux targets into FreeDesktop trash.
type Backend struct {
	resolver    RootResolver
	clock       func() time.Time
	idGenerator func() (string, error)
}

// NewBackend creates a Linux trash backend.
func NewBackend(resolver RootResolver, clock func() time.Time, idGenerator func() (string, error)) *Backend {
	return &Backend{
		resolver:    resolver,
		clock:       clock,
		idGenerator: idGenerator,
	}
}

// Name returns the backend identifier.
func (b *Backend) Name() string {
	return "linux-freedesktop"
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
		Root:             root.Path,
		FilesDir:         filepath.Join(root.Path, "files"),
		InfoDir:          filepath.Join(root.Path, "info"),
		MountPoint:       root.MountPoint,
		RelativeInfoPath: root.RelativeInfoPath,
	}, nil
}

// Move atomically moves target into its resolved trash root.
func (b *Backend) Move(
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

	root := Root{
		Path:          destination.Root,
		UID:           b.resolver.UID,
		CheckSecurity: destination.Root != b.resolver.HomeTrash,
	}
	filesDir := destination.FilesDir
	infoDir := destination.InfoDir
	ensured := false
	if filesDir == "" {
		if err := root.Ensure(); err != nil {
			return domain.TrashRecord{}, err
		}
		ensured = true
		filesDir = filepath.Join(root.Path, "files")
		infoDir = filepath.Join(root.Path, "info")
	} else if infoDir == "" {
		infoDir = filepath.Join(root.Path, "info")
	}

	deletedAt := b.clock()
	infoPathValue := target.AbsolutePath
	if destination.RelativeInfoPath {
		relative, relErr := filepath.Rel(destination.MountPoint, target.AbsolutePath)
		if relErr != nil {
			return domain.TrashRecord{}, relErr
		}
		infoPathValue = relative
	}

	metadata := RenderTrashInfo(infoPathValue, deletedAt.Local())
	base := filepath.Base(target.AbsolutePath)
	moveFn := func(dst string) error {
		return trash.RenameNoReplace(target.AbsolutePath, dst)
	}
	reservation, err := trash.ReserveAndMove(filesDir, infoDir, base, itemID, ".trashinfo", metadata, moveFn)
	if err != nil && !ensured && os.IsNotExist(err) {
		if ensureErr := root.Ensure(); ensureErr != nil {
			return domain.TrashRecord{}, ensureErr
		}
		reservation, err = trash.ReserveAndMove(filesDir, infoDir, base, itemID, ".trashinfo", metadata, moveFn)
	}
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
