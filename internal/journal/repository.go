// Package journal persists Bearm lifecycle events.
package journal

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/Diaszano/bearm/internal/domain"
)

// ReadResult contains decoded events and recoverable parse state.
type ReadResult struct {
	Events                 []domain.JournalEvent
	IncompleteTrailingLine bool
}

// Repository stores append-only lifecycle events.
type Repository struct {
	path  string
	clock func() time.Time
}

// New creates a journal repository.
func New(path string, clock func() time.Time) *Repository {
	return &Repository{path: path, clock: clock}
}

// Append implements removal.Journal for completed trash records.
func (r *Repository) Append(ctx context.Context, records []domain.TrashRecord) error {
	events := make([]domain.JournalEvent, 0, len(records))
	now := r.clock()
	for _, record := range records {
		events = append(events, record.Event(domain.JournalTrashed, now))
	}
	return r.AppendEvents(ctx, events)
}

// AppendEvents atomically appends complete JSONL events under a process lock.
func (r *Repository) AppendEvents(ctx context.Context, events []domain.JournalEvent) error {
	if len(events) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	for _, event := range events {
		if err := event.Validate(); err != nil {
			return err
		}
		if err := encoder.Encode(event); err != nil {
			return err
		}
	}

	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(r.path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if err := lockExclusive(file); err != nil {
		return err
	}
	defer func() { _ = unlock(file) }()

	if info, err := file.Stat(); err != nil {
		return err
	} else if size := info.Size(); size > 0 {
		last := []byte{0}
		if _, err := file.ReadAt(last, size-1); err != nil && err != io.EOF {
			return err
		}
		if last[0] != '\n' {
			return errors.New("cannot append to journal with an incomplete trailing line")
		}
	}

	if _, err := file.Write(buffer.Bytes()); err != nil {
		return err
	}
	return file.Sync()
}

// ReadAll reads all complete valid events and detects a partial final line.
func (r *Repository) ReadAll(ctx context.Context) (ReadResult, error) {
	file, err := os.Open(r.path)
	if os.IsNotExist(err) {
		return ReadResult{}, nil
	}
	if err != nil {
		return ReadResult{}, err
	}
	defer func() {
		_ = file.Close()
	}()

	if err := lockShared(file); err != nil {
		return ReadResult{}, err
	}
	defer func() {
		_ = unlock(file)
	}()

	reader := bufio.NewReader(file)
	result := ReadResult{}
	for {
		if err := ctx.Err(); err != nil {
			return ReadResult{}, err
		}

		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			if line[len(line)-1] != '\n' {
				result.IncompleteTrailingLine = true
				break
			}

			var event domain.JournalEvent
			if err := json.Unmarshal(bytes.TrimSpace(line), &event); err != nil {
				return ReadResult{}, err
			}
			if err := event.Validate(); err != nil {
				return ReadResult{}, err
			}
			result.Events = append(result.Events, event)
		}

		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return ReadResult{}, readErr
		}
	}

	return result, nil
}

// ActiveItemsFromEvents derives active trash records from an ordered slice of
// lifecycle events, sorted by DeletedAt descending with sequence number
// descending as deterministic tie-breaker.
func ActiveItemsFromEvents(events []domain.JournalEvent) []domain.TrashRecord {
	type indexedRecord struct {
		record domain.TrashRecord
		seq    int
	}
	active := make(map[string]indexedRecord)
	for seq, event := range events {
		switch event.Action {
		case domain.JournalTrashed:
			active[event.Record.ItemID] = indexedRecord{record: event.Record, seq: seq}
		case domain.JournalRestored, domain.JournalPurged:
			delete(active, event.Record.ItemID)
		}
	}

	indexed := make([]indexedRecord, 0, len(active))
	for _, entry := range active {
		indexed = append(indexed, entry)
	}
	sort.Slice(indexed, func(i, j int) bool {
		if indexed[i].record.DeletedAt.After(indexed[j].record.DeletedAt) {
			return true
		}
		if indexed[j].record.DeletedAt.After(indexed[i].record.DeletedAt) {
			return false
		}
		return indexed[i].seq > indexed[j].seq
	})

	records := make([]domain.TrashRecord, len(indexed))
	for i, entry := range indexed {
		records[i] = entry.record
	}
	return records
}

// ActiveItems returns the latest active trash record for each item.
func (r *Repository) ActiveItems(ctx context.Context) ([]domain.TrashRecord, error) {
	result, err := r.ReadAll(ctx)
	if err != nil {
		return nil, err
	}
	return ActiveItemsFromEvents(result.Events), nil
}

// FindItems returns active records matching item IDs.
func (r *Repository) FindItems(ctx context.Context, ids []string) ([]domain.TrashRecord, error) {
	active, err := r.ActiveItems(ctx)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]struct{}, len(ids))
	for _, itemID := range ids {
		wanted[itemID] = struct{}{}
	}

	records := make([]domain.TrashRecord, 0, len(ids))
	for _, record := range active {
		if _, ok := wanted[record.ItemID]; ok {
			records = append(records, record)
		}
	}
	if len(records) != len(wanted) {
		return nil, errors.New("one or more active items were not found")
	}
	return records, nil
}

// LatestOperation returns active records from the latest operation.
func (r *Repository) LatestOperation(ctx context.Context) ([]domain.TrashRecord, error) {
	result, err := r.ReadAll(ctx)
	if err != nil {
		return nil, err
	}

	type indexedRecord struct {
		record domain.TrashRecord
		seq    int
	}
	active := make(map[string]indexedRecord)
	for seq, event := range result.Events {
		switch event.Action {
		case domain.JournalTrashed:
			active[event.Record.ItemID] = indexedRecord{record: event.Record, seq: seq}
		case domain.JournalRestored, domain.JournalPurged:
			delete(active, event.Record.ItemID)
		}
	}
	if len(active) == 0 {
		return nil, errors.New("no active trash operation found")
	}

	latestSeq := -1
	operationID := ""
	for _, entry := range active {
		if entry.seq > latestSeq {
			latestSeq = entry.seq
			operationID = entry.record.OperationID
		}
	}

	sorted := ActiveItemsFromEvents(result.Events)
	records := make([]domain.TrashRecord, 0)
	for _, record := range sorted {
		if record.OperationID == operationID {
			records = append(records, record)
		}
	}
	return records, nil
}

// RepairIncompleteTail truncates an incomplete trailing line from the journal
// after writing and fsyncing a 0o600 .bak.<unixNano> backup.
func (r *Repository) RepairIncompleteTail(ctx context.Context) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}

	file, err := os.OpenFile(r.path, os.O_RDWR, 0o600)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer func() { _ = file.Close() }()

	if err := lockExclusive(file); err != nil {
		return "", false, err
	}
	defer func() { _ = unlock(file) }()

	data, err := io.ReadAll(file)
	if err != nil {
		return "", false, err
	}
	if len(data) == 0 || data[len(data)-1] == '\n' {
		return "", false, nil
	}

	lastNewline := bytes.LastIndexByte(data, '\n')
	truncateAt := int64(0)
	if lastNewline >= 0 {
		truncateAt = int64(lastNewline + 1)
	}

	backupPath, err := writeBackup(r.path, data)
	if err != nil {
		return "", false, err
	}

	if err := file.Truncate(truncateAt); err != nil {
		return backupPath, false, err
	}
	if err := file.Sync(); err != nil {
		return backupPath, false, err
	}
	return backupPath, true, nil
}

// Compact rewrites the journal to contain only active trashed events after
// writing and fsyncing a 0o600 .bak.<unixNano> backup. It refuses to run if
// the journal contains an incomplete trailing line.
func (r *Repository) Compact(ctx context.Context) (string, int, int, error) {
	if err := ctx.Err(); err != nil {
		return "", 0, 0, err
	}

	file, err := os.OpenFile(r.path, os.O_RDWR, 0o600)
	if os.IsNotExist(err) {
		return "", 0, 0, nil
	}
	if err != nil {
		return "", 0, 0, err
	}
	defer func() { _ = file.Close() }()

	if err := lockExclusive(file); err != nil {
		return "", 0, 0, err
	}
	defer func() { _ = unlock(file) }()

	raw, err := io.ReadAll(file)
	if err != nil {
		return "", 0, 0, err
	}
	if len(raw) == 0 {
		return "", 0, 0, nil
	}

	type indexedEvent struct {
		event domain.JournalEvent
		seq   int
	}
	reader := bufio.NewReader(bytes.NewReader(raw))
	active := make(map[string]indexedEvent)
	beforeLines := 0
	for {
		if err := ctx.Err(); err != nil {
			return "", 0, 0, err
		}
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			if line[len(line)-1] != '\n' {
				return "", 0, 0, errors.New("journal has an incomplete trailing line; run 'bearm doctor --repair' first")
			}
			var event domain.JournalEvent
			if err := json.Unmarshal(bytes.TrimSpace(line), &event); err != nil {
				return "", 0, 0, err
			}
			if err := event.Validate(); err != nil {
				return "", 0, 0, err
			}
			switch event.Action {
			case domain.JournalTrashed:
				active[event.Record.ItemID] = indexedEvent{event: event, seq: beforeLines}
			case domain.JournalRestored, domain.JournalPurged:
				delete(active, event.Record.ItemID)
			}
			beforeLines++
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return "", 0, 0, readErr
		}
	}

	kept := make([]indexedEvent, 0, len(active))
	for _, entry := range active {
		kept = append(kept, entry)
	}
	sort.Slice(kept, func(i, j int) bool {
		return kept[i].seq < kept[j].seq
	})
	afterLines := len(kept)

	if beforeLines == afterLines {
		return "", beforeLines, afterLines, nil
	}

	backupPath, err := writeBackup(r.path, raw)
	if err != nil {
		return "", beforeLines, afterLines, err
	}

	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	for _, entry := range kept {
		if err := encoder.Encode(entry.event); err != nil {
			return backupPath, beforeLines, afterLines, err
		}
	}

	if err := file.Truncate(0); err != nil {
		return backupPath, beforeLines, afterLines, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return backupPath, beforeLines, afterLines, err
	}
	if _, err := file.Write(buffer.Bytes()); err != nil {
		return backupPath, beforeLines, afterLines, err
	}
	if err := file.Sync(); err != nil {
		return backupPath, beforeLines, afterLines, err
	}
	return backupPath, beforeLines, afterLines, nil
}

func writeBackup(journalPath string, data []byte) (string, error) {
	backupPath := fmt.Sprintf("%s.bak.%s", journalPath, strconv.FormatInt(time.Now().UnixNano(), 10))
	backupFile, err := os.OpenFile(backupPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := backupFile.Write(data); err != nil {
		_ = backupFile.Close()
		return "", err
	}
	if err := backupFile.Sync(); err != nil {
		_ = backupFile.Close()
		return "", err
	}
	if err := backupFile.Close(); err != nil {
		return "", err
	}
	return backupPath, nil
}

// Path returns the journal path.
func (r *Repository) Path() string {
	return r.path
}
