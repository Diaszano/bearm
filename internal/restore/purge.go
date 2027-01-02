package restore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/pathutil"
	"github.com/Diaszano/bearm/internal/trash"
)

// Purger permanently removes explicitly selected trash items.
type Purger struct {
	journal  domain.EventAppender
	clock    func() time.Time
	validate func(domain.TrashRecord) error
}

// NewPurger creates a permanent purge service.
func NewPurger(journal domain.EventAppender, clock func() time.Time, trashRoots []string) *Purger {
	return NewPurgerWithValidator(journal, clock, func(record domain.TrashRecord) error {
		if !isInsideTrash(record.TrashedPath, trashRoots) {
			return errors.New("trashed path is outside known trash roots")
		}
		return nil
	})
}

// NewPurgerWithValidator creates a permanent purge service with a per-record validation callback.
func NewPurgerWithValidator(
	journal domain.EventAppender,
	clock func() time.Time,
	validate func(domain.TrashRecord) error,
) *Purger {
	return &Purger{journal: journal, clock: clock, validate: validate}
}

// Purge permanently removes records only when confirmed is true.
func (p *Purger) Purge(
	ctx context.Context,
	records []domain.TrashRecord,
	confirmed bool,
) []domain.ItemResult {
	if !confirmed {
		results := make([]domain.ItemResult, 0, len(records))
		for _, record := range records {
			results = append(results, failed(record.TrashedPath, errors.New("purge confirmation required")))
		}
		return results
	}

	results := make([]domain.ItemResult, 0, len(records))
	events := make([]domain.JournalEvent, 0, len(records))
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			results = append(results, failed(record.TrashedPath, err))
			break
		}
		if p.validate == nil {
			results = append(results, failed(record.TrashedPath, errors.New("trashed path validator is not configured")))
			continue
		}
		if err := p.validate(record); err != nil {
			results = append(results, failed(record.TrashedPath, err))
			continue
		}
		if err := os.RemoveAll(record.TrashedPath); err != nil {
			results = append(results, failed(record.TrashedPath, err))
			continue
		}

		metadataErr := trash.RemoveRecordMetadata(record)
		purged := record
		purged.Status = "purged"
		events = append(events, purged.Event(domain.JournalPurged, p.clock()))
		results = append(results, domain.ItemResult{
			Path: record.TrashedPath, Status: domain.ItemPurged, Record: &purged,
		})
		if metadataErr != nil {
			results = append(results, failed(record.TrashedPath, fmt.Errorf("remove trash metadata: %w", metadataErr)))
		}
	}

	if len(events) > 0 {
		if err := p.journal.AppendEvents(context.WithoutCancel(ctx), events); err != nil {
			results = append(results, failed("", fmt.Errorf("append purge journal: %w", err)))
		}
	}

	return results
}

func isInsideTrash(path string, roots []string) bool {
	if len(roots) == 0 {
		return false
	}
	for _, root := range roots {
		if path != root && pathutil.IsEqualOrDescendant(path, root) {
			return true
		}
	}
	return false
}
