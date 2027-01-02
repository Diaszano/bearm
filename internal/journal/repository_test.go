package journal_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/journal"
)

func TestAppendAndReadAll(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "journal.jsonl")
	clock := func() time.Time {
		return time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC)
	}
	repository := journal.New(path, clock)

	records := []domain.TrashRecord{
		{
			SchemaVersion: 1,
			ItemID:        "item-1",
			OperationID:   "operation-1",
			OriginalPath:  "/work/a",
			TrashedPath:   "/trash/a",
			Backend:       "fake",
			DeletedAt:     clock(),
			Status:        "trashed",
		},
		{
			SchemaVersion: 1,
			ItemID:        "item-2",
			OperationID:   "operation-1",
			OriginalPath:  "/work/b",
			TrashedPath:   "/trash/b",
			Backend:       "fake",
			DeletedAt:     clock(),
			Status:        "trashed",
		},
	}

	if err := repository.Append(context.Background(), records); err != nil {
		t.Fatalf("Append() error = %v", err)
	}

	result, err := repository.ReadAll(context.Background())
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if len(result.Events) != 2 || result.IncompleteTrailingLine {
		t.Fatalf("result = %#v", result)
	}
}

func TestActiveItemsAppliesLifecycleEvents(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "journal.jsonl")
	clock := func() time.Time {
		return time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC)
	}
	repository := journal.New(path, clock)

	record := domain.TrashRecord{
		SchemaVersion: 1,
		ItemID:        "item-1",
		OperationID:   "operation-1",
		OriginalPath:  "/work/a",
		TrashedPath:   "/trash/a",
		Backend:       "fake",
		DeletedAt:     clock(),
		Status:        "trashed",
	}
	events := []domain.JournalEvent{
		record.Event(domain.JournalTrashed, clock()),
		record.Event(domain.JournalRestored, clock().Add(time.Second)),
	}

	if err := repository.AppendEvents(context.Background(), events); err != nil {
		t.Fatal(err)
	}

	active, err := repository.ActiveItems(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 {
		t.Fatalf("active = %#v, want empty", active)
	}
}

func TestConcurrentAppendPreservesCompleteLines(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "journal.jsonl")
	repository := journal.New(path, time.Now)

	const count = 25
	errs := make(chan error, count)
	for index := 0; index < count; index++ {
		index := index
		go func() {
			record := domain.TrashRecord{
				SchemaVersion: 1,
				ItemID:        fmt.Sprintf("item-%d", index),
				OperationID:   fmt.Sprintf("operation-%d", index),
				OriginalPath:  fmt.Sprintf("/work/%d", index),
				TrashedPath:   fmt.Sprintf("/trash/%d", index),
				Backend:       "fake",
				DeletedAt:     time.Now(),
				Status:        "trashed",
			}
			errs <- repository.Append(context.Background(), []domain.TrashRecord{record})
		}()
	}

	for index := 0; index < count; index++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}

	result, err := repository.ReadAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Events) != count {
		t.Fatalf("events = %d, want %d", len(result.Events), count)
	}
}

func TestActiveItemsAndLatestOperationAreDeterministicOnTimestampTie(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "journal.jsonl")
	sameTime := time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC)
	repository := journal.New(path, func() time.Time { return sameTime })

	op1 := []domain.TrashRecord{
		{
			SchemaVersion: 1,
			ItemID:        "item-1",
			OperationID:   "op-1",
			OriginalPath:  "/work/1",
			TrashedPath:   "/trash/1",
			Backend:       "fake",
			DeletedAt:     sameTime,
			Status:        "trashed",
		},
	}
	op2 := []domain.TrashRecord{
		{
			SchemaVersion: 1,
			ItemID:        "item-2",
			OperationID:   "op-2",
			OriginalPath:  "/work/2",
			TrashedPath:   "/trash/2",
			Backend:       "fake",
			DeletedAt:     sameTime,
			Status:        "trashed",
		},
	}

	if err := repository.Append(context.Background(), op1); err != nil {
		t.Fatal(err)
	}
	if err := repository.Append(context.Background(), op2); err != nil {
		t.Fatal(err)
	}

	for attempt := 0; attempt < 20; attempt++ {
		active, err := repository.ActiveItems(context.Background())
		if err != nil {
			t.Fatalf("attempt %d ActiveItems() error = %v", attempt, err)
		}
		if len(active) != 2 {
			t.Fatalf("attempt %d len(ActiveItems()) = %d, want 2", attempt, len(active))
		}
		if active[0].ItemID != "item-2" || active[1].ItemID != "item-1" {
			t.Fatalf("attempt %d ActiveItems() = [%s, %s], want [item-2, item-1]", attempt, active[0].ItemID, active[1].ItemID)
		}

		latest, err := repository.LatestOperation(context.Background())
		if err != nil {
			t.Fatalf("attempt %d LatestOperation() error = %v", attempt, err)
		}
		if len(latest) != 1 || latest[0].OperationID != "op-2" {
			t.Fatalf("attempt %d LatestOperation() = %#v, want op-2", attempt, latest)
		}
	}
}

func TestRepositoryRepairCreatesBackupBeforeTruncatingIncompleteTail(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "journal.jsonl")
	now := time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC)
	repository := journal.New(path, func() time.Time { return now })

	record1 := domain.TrashRecord{
		SchemaVersion: 1,
		ItemID:        "item-1",
		OperationID:   "op-1",
		OriginalPath:  "/work/1",
		TrashedPath:   "/trash/1",
		Backend:       "fake",
		DeletedAt:     now,
		Status:        "trashed",
	}
	if err := repository.Append(context.Background(), []domain.TrashRecord{record1}); err != nil {
		t.Fatal(err)
	}

	tail := []byte(`{"schema_version":1`)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(tail); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	backupPath, repaired, err := repository.RepairIncompleteTail(context.Background())
	if err != nil {
		t.Fatalf("RepairIncompleteTail() error = %v", err)
	}
	if !repaired {
		t.Fatal("RepairIncompleteTail() repaired = false, want true")
	}
	info, err := os.Stat(backupPath)
	if err != nil {
		t.Fatalf("backup Stat() error = %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode = %o, want 0600", info.Mode().Perm())
	}
	backupData, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(backupData, tail) {
		t.Fatalf("backup missing truncated tail bytes: %q", backupData)
	}

	record2 := record1
	record2.ItemID = "item-2"
	record2.OperationID = "op-2"
	if err := repository.Append(context.Background(), []domain.TrashRecord{record2}); err != nil {
		t.Fatalf("Append() after repair error = %v", err)
	}

	result, err := repository.ReadAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.IncompleteTrailingLine {
		t.Fatal("expected IncompleteTrailingLine = false after repair")
	}
	if len(result.Events) != 2 || result.Events[0].Record.ItemID != "item-1" || result.Events[1].Record.ItemID != "item-2" {
		t.Fatalf("events after repair = %#v", result.Events)
	}
}

func TestRepositoryCompactPreservesActiveRecordsAndWritesBackup(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "journal.jsonl")
	now := time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC)
	repository := journal.New(path, func() time.Time { return now })

	makeRecord := func(id string) domain.TrashRecord {
		return domain.TrashRecord{
			SchemaVersion: 1,
			ItemID:        id,
			OperationID:   "op-" + id,
			OriginalPath:  "/work/" + id,
			TrashedPath:   "/trash/" + id,
			Backend:       "fake",
			DeletedAt:     now,
			Status:        "trashed",
		}
	}

	r1 := makeRecord("item-1")
	r2 := makeRecord("item-2")
	r3 := makeRecord("item-3")
	events := []domain.JournalEvent{
		r1.Event(domain.JournalTrashed, now),
		r2.Event(domain.JournalTrashed, now.Add(time.Second)),
		r3.Event(domain.JournalTrashed, now.Add(2*time.Second)),
		r1.Event(domain.JournalRestored, now.Add(3*time.Second)),
		r2.Event(domain.JournalPurged, now.Add(4*time.Second)),
	}
	if err := repository.AppendEvents(context.Background(), events); err != nil {
		t.Fatal(err)
	}

	backupPath, beforeLines, afterLines, err := repository.Compact(context.Background())
	if err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	if beforeLines != 5 || afterLines != 1 {
		t.Fatalf("Compact() lines = %d -> %d, want 5 -> 1", beforeLines, afterLines)
	}
	info, err := os.Stat(backupPath)
	if err != nil {
		t.Fatalf("backup Stat() error = %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode = %o, want 0600", info.Mode().Perm())
	}

	active, err := repository.ActiveItems(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].ItemID != "item-3" {
		t.Fatalf("active after compact = %#v, want item-3", active)
	}

	// Appending an incomplete trailing line must cause Compact to refuse.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte(`{"schema_version":1`)); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := repository.Compact(context.Background()); err == nil {
		t.Fatal("Compact() error = nil on incomplete trailing line, want non-nil")
	}
}
