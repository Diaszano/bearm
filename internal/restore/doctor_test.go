package restore_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/journal"
	"github.com/Diaszano/bearm/internal/restore"
)

func TestDoctorReportsMissingTrashedPath(t *testing.T) {
	t.Parallel()

	repository := journal.New(filepath.Join(t.TempDir(), "journal.jsonl"), time.Now)
	record := domain.TrashRecord{
		SchemaVersion: 1,
		ItemID:        "item-1",
		OperationID:   "operation-1",
		OriginalPath:  "/work/file",
		TrashedPath:   filepath.Join(t.TempDir(), "missing"),
		Backend:       "fake",
		DeletedAt:     time.Now(),
		Status:        "trashed",
	}
	if err := repository.Append(context.Background(), []domain.TrashRecord{record}); err != nil {
		t.Fatal(err)
	}

	findings, err := restore.Check(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "missing-trash-item" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestDoctorReportsIncompleteTrailingLine(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "journal.jsonl")
	if err := os.WriteFile(path, []byte(`{"schema_version":1`), 0o600); err != nil {
		t.Fatal(err)
	}

	findings, err := restore.Check(context.Background(), journal.New(path, time.Now))
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "incomplete-journal-line" {
		t.Fatalf("findings = %#v", findings)
	}
}

func TestDoctorDetectsOrphanBearmMetadataAndReconcilesExternalPutBack(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	trashRoot := filepath.Join(root, "custom-trash")
	filesDir := filepath.Join(trashRoot, "files")
	infoDir := filepath.Join(trashRoot, "info")
	workDir := filepath.Join(root, "work")
	for _, dir := range []string{filesDir, infoDir, workDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	// Item 1: missing from trash, exists at OriginalPath -> restored-external.
	orig1 := filepath.Join(workDir, "putback.txt")
	if err := os.WriteFile(orig1, []byte("back"), 0o600); err != nil {
		t.Fatal(err)
	}
	trashed1 := filepath.Join(filesDir, "putback.txt")
	meta1 := filepath.Join(infoDir, "putback.txt.json")
	if err := os.WriteFile(meta1, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Item 2: missing from both trash and OriginalPath -> purged-external.
	orig2 := filepath.Join(workDir, "gone.txt")
	trashed2 := filepath.Join(filesDir, "gone.txt")
	meta2 := filepath.Join(infoDir, "gone.txt.json")
	if err := os.WriteFile(meta2, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Orphan sidecar with no journal record.
	orphanMeta := filepath.Join(infoDir, "orphan.txt.json")
	if err := os.WriteFile(orphanMeta, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC)
	repository := journal.New(filepath.Join(root, "journal.jsonl"), func() time.Time { return now })
	records := []domain.TrashRecord{
		{
			SchemaVersion: 1,
			ItemID:        "item-1",
			OperationID:   "op-1",
			OriginalPath:  orig1,
			TrashedPath:   trashed1,
			Backend:       "custom-trash",
			DeletedAt:     now,
			Status:        "trashed",
		},
		{
			SchemaVersion: 1,
			ItemID:        "item-2",
			OperationID:   "op-2",
			OriginalPath:  orig2,
			TrashedPath:   trashed2,
			Backend:       "custom-trash",
			DeletedAt:     now,
			Status:        "trashed",
		},
	}
	if err := repository.Append(context.Background(), records); err != nil {
		t.Fatal(err)
	}

	findings, err := restore.CheckWithOptions(context.Background(), repository, restore.DoctorOptions{
		TrashRoots: []restore.TrashScanRoot{
			{
				Backend:  "custom-trash",
				Root:     trashRoot,
				FilesDir: filesDir,
				InfoDir:  infoDir,
			},
		},
	})
	if err != nil {
		t.Fatalf("CheckWithOptions() error = %v", err)
	}
	var foundOrphan bool
	for _, f := range findings {
		if f.Code == "orphan-trash-item" && f.Path == orphanMeta {
			foundOrphan = true
		}
	}
	if !foundOrphan {
		t.Fatalf("expected orphan-trash-item for %s, got %#v", orphanMeta, findings)
	}

	results, err := restore.Reconcile(context.Background(), repository, func() time.Time { return now.Add(time.Minute) })
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("Reconcile() len = %d, want 2: %#v", len(results), results)
	}
	statuses := make(map[string]domain.ItemStatus)
	for _, res := range results {
		statuses[res.Record.ItemID] = res.Status
	}
	if statuses["item-1"] != "restored-external" {
		t.Fatalf("item-1 status = %q, want restored-external", statuses["item-1"])
	}
	if statuses["item-2"] != "purged-external" {
		t.Fatalf("item-2 status = %q, want purged-external", statuses["item-2"])
	}

	if _, err := os.Stat(meta1); !os.IsNotExist(err) {
		t.Fatalf("expected meta1 removed, err = %v", err)
	}
	if _, err := os.Stat(meta2); !os.IsNotExist(err) {
		t.Fatalf("expected meta2 removed, err = %v", err)
	}

	active, err := repository.ActiveItems(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 {
		t.Fatalf("expected 0 active items after reconcile, got %#v", active)
	}
}

func TestReconcilePreservesMetadataWhenOriginalPathUnreadable(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("skipping permission test running as root")
	}

	root := t.TempDir()
	trashRoot := filepath.Join(root, "custom-trash")
	filesDir := filepath.Join(trashRoot, "files")
	infoDir := filepath.Join(trashRoot, "info")
	lockedDir := filepath.Join(root, "locked")
	for _, dir := range []string{filesDir, infoDir, lockedDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	orig := filepath.Join(lockedDir, "secret.txt")
	if err := os.WriteFile(orig, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockedDir, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(lockedDir, 0o700)
	})

	trashed := filepath.Join(filesDir, "secret.txt")
	meta := filepath.Join(infoDir, "secret.txt.json")
	if err := os.WriteFile(meta, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC)
	repository := journal.New(filepath.Join(root, "journal.jsonl"), func() time.Time { return now })
	record := domain.TrashRecord{
		SchemaVersion: 1,
		ItemID:        "item-locked",
		OperationID:   "op-locked",
		OriginalPath:  orig,
		TrashedPath:   trashed,
		Backend:       "custom-trash",
		DeletedAt:     now,
		Status:        "trashed",
	}
	if err := repository.Append(context.Background(), []domain.TrashRecord{record}); err != nil {
		t.Fatal(err)
	}

	results, err := restore.Reconcile(context.Background(), repository, func() time.Time { return now.Add(time.Minute) })
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if len(results) != 1 || results[0].Status != domain.ItemFailed {
		t.Fatalf("Reconcile() results = %#v, want single ItemFailed", results)
	}
	if _, err := os.Stat(meta); err != nil {
		t.Fatalf("expected metadata sidecar %s to remain after EACCES on OriginalPath, err = %v", meta, err)
	}

	active, err := repository.ActiveItems(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].ItemID != "item-locked" {
		t.Fatalf("expected item-locked to remain active, got %#v", active)
	}
}
