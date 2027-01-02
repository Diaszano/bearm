package domain

import (
	"context"
	"time"
)

// Destination is a reserved trash destination.
type Destination struct {
	Root             string
	FilesDir         string
	InfoDir          string
	MountPoint       string // populated by Resolve for backends that need it
	RelativeInfoPath bool   // true when .trashinfo paths should be relative to mount
}

// TrashRecord describes one completed trash move.
type TrashRecord struct {
	SchemaVersion int       `json:"schema_version"`
	ItemID        string    `json:"item_id"`
	OperationID   string    `json:"operation_id"`
	OriginalPath  string    `json:"original_path"`
	TrashedPath   string    `json:"trashed_path"`
	Backend       string    `json:"backend"`
	DeviceID      uint64    `json:"device_id"`
	DeletedAt     time.Time `json:"deleted_at"`
	Status        string    `json:"status"`
}

// TrashBackend moves planned targets into a platform trash.
type TrashBackend interface {
	// Name returns the name of the trash backend implementation.
	Name() string
	// Resolve determines the destination paths under the trash directory for a planned target.
	Resolve(context.Context, PlannedTarget) (Destination, error)
	// Move moves the planned target into the reserved trash destination and returns a TrashRecord.
	Move(context.Context, PlannedTarget, Destination, string) (TrashRecord, error)
}

// BatchMoveItem pairs a planned target with its resolved destination for batched trash backends.
type BatchMoveItem struct {
	Target      PlannedTarget
	Destination Destination
}

// BatchItemOutcome is the per-item result returned by BatchTrashBackend.MoveBatch.
type BatchItemOutcome struct {
	Record TrashRecord
	Err    error
}

// BatchTrashBackend moves multiple targets in a single backend call when non-interactive.
type BatchTrashBackend interface {
	TrashBackend
	MoveBatch(ctx context.Context, items []BatchMoveItem, operationID string) []BatchItemOutcome
}

// Event converts a trash record into a versioned journal event.
func (r TrashRecord) Event(action JournalAction, occurredAt time.Time) JournalEvent {
	return JournalEvent{
		SchemaVersion: 1,
		Action:        action,
		OccurredAt:    occurredAt.UTC(),
		Record:        r,
	}
}
