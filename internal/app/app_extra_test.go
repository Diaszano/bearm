package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"runtime"

	"github.com/Diaszano/bearm/internal/buildinfo"
	"github.com/Diaszano/bearm/internal/config"
	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/journal"
	"github.com/Diaszano/bearm/internal/pathutil"
	"github.com/Diaszano/bearm/internal/platform"
	"github.com/Diaszano/bearm/internal/safety"
	"github.com/Diaszano/bearm/internal/trash"
	customtrash "github.com/Diaszano/bearm/internal/trash/custom"
)

func setupTestJournal(t *testing.T) (*journal.Repository, string, string, string) {
	t.Helper()
	root := t.TempDir()
	trashed := filepath.Join(root, "trash", "files", "file.txt")
	original := filepath.Join(root, "work", "file.txt")
	if err := os.MkdirAll(filepath.Dir(trashed), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(original), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trashed, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	repoPath := filepath.Join(root, "journal.jsonl")
	repo := journal.New(repoPath, time.Now)
	record := domain.TrashRecord{
		SchemaVersion: 1,
		ItemID:        "item-123",
		OperationID:   "op-456",
		OriginalPath:  original,
		TrashedPath:   trashed,
		Backend:       "custom-trash",
		DeletedAt:     time.Now(),
		Status:        "trashed",
	}
	if err := repo.Append(context.Background(), []domain.TrashRecord{record}); err != nil {
		t.Fatal(err)
	}
	return repo, original, trashed, root
}

func TestRunPurgeRejectsPathOutsideResolvedTrash(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(root, "outside.txt")
	trash := filepath.Join(root, "trash")
	if err := os.MkdirAll(trash, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	repo := journal.New(filepath.Join(root, "journal.jsonl"), time.Now)
	rec := domain.TrashRecord{ItemID: "item", OperationID: "op", OriginalPath: filepath.Join(root, "work", "item"), TrashedPath: outside, Backend: "fake", DeletedAt: time.Now(), Status: "trashed"}
	if err := repo.Append(context.Background(), []domain.TrashRecord{rec}); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	inst := NewWithDependencies(strings.NewReader(""), &out, &stderr, buildinfo.Current(), Dependencies{Repository: repo, Backend: &purgeTestBackend{files: trash}})
	if code := inst.Run(context.Background(), []string{"bearm", "purge", "--last", "--yes"}); code == 0 {
		t.Fatal("purge unexpectedly succeeded")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file removed: %v", err)
	}
}

type purgeTestBackend struct{ files string }

func (b *purgeTestBackend) Name() string { return "custom-trash" }
func (b *purgeTestBackend) Resolve(context.Context, domain.PlannedTarget) (domain.Destination, error) {
	return domain.Destination{Root: filepath.Dir(b.files), FilesDir: b.files}, nil
}
func (b *purgeTestBackend) Move(context.Context, domain.PlannedTarget, domain.Destination, string) (domain.TrashRecord, error) {
	panic("unused")
}

func TestRunPurge_LastWithYes(t *testing.T) {
	t.Parallel()

	repo, _, trashed, _ := setupTestJournal(t)
	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo, Backend: &purgeTestBackend{files: filepath.Dir(trashed)}},
	)

	code := instance.Run(context.Background(), []string{"bearm", "purge", "--last", "--yes"})
	if code != 0 {
		t.Fatalf("Run() code = %d, stderr = %q", code, stderr.String())
	}
	if _, err := os.Stat(trashed); !os.IsNotExist(err) {
		t.Fatalf("expected trashed file to be purged, got err: %v", err)
	}
}

func TestRunPurge_InteractiveConfirm(t *testing.T) {
	t.Parallel()

	repo, _, trashed, _ := setupTestJournal(t)
	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader("y\n"),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo, Backend: &purgeTestBackend{files: filepath.Dir(trashed)}},
	)

	code := instance.Run(context.Background(), []string{"bearm", "purge", "--last"})
	if code != 0 {
		t.Fatalf("Run() code = %d, stderr = %q", code, stderr.String())
	}
	if _, err := os.Stat(trashed); !os.IsNotExist(err) {
		t.Fatalf("expected trashed file to be purged, got err: %v", err)
	}
}

func TestRunPurge_InteractiveDecline(t *testing.T) {
	t.Parallel()

	repo, _, trashed, _ := setupTestJournal(t)
	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader("n\n"),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo},
	)

	code := instance.Run(context.Background(), []string{"bearm", "purge", "--last"})
	if code != 1 {
		t.Fatalf("Run() code = %d, want 1", code)
	}
	if _, err := os.Stat(trashed); err != nil {
		t.Fatalf("expected file to remain, got: %v", err)
	}
}

func TestRunPurge_ByOperation(t *testing.T) {
	t.Parallel()

	repo, _, trashed, _ := setupTestJournal(t)
	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo, Backend: &purgeTestBackend{files: filepath.Dir(trashed)}},
	)

	code := instance.Run(context.Background(), []string{"bearm", "purge", "--operation", "op-456", "--yes"})
	if code != 0 {
		t.Fatalf("Run() code = %d, stderr = %q", code, stderr.String())
	}
	if _, err := os.Stat(trashed); !os.IsNotExist(err) {
		t.Fatalf("expected trashed file to be purged, got err: %v", err)
	}
}

func TestRunPurge_OperationNotFound(t *testing.T) {
	t.Parallel()

	repo, _, _, _ := setupTestJournal(t)
	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo},
	)

	code := instance.Run(context.Background(), []string{"bearm", "purge", "--operation", "non-existent", "--yes"})
	if code != 1 {
		t.Fatalf("Run() code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "não encontrada") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRunDoctor_Clean(t *testing.T) {
	t.Parallel()

	repo, _, _, _ := setupTestJournal(t)
	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo},
	)

	code := instance.Run(context.Background(), []string{"bearm", "doctor"})
	if code != 0 {
		t.Fatalf("Run() code = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Nenhum problema encontrado") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRunDoctor_JSON(t *testing.T) {
	t.Parallel()

	repo, _, _, _ := setupTestJournal(t)
	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo},
	)

	code := instance.Run(context.Background(), []string{"bearm", "doctor", "--json"})
	if code != 0 {
		t.Fatalf("Run() code = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "[]") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRunDoctor_WithFindings(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	repoPath := filepath.Join(root, "journal.jsonl")
	repo := journal.New(repoPath, time.Now)
	// Missing file in trashed path
	record := domain.TrashRecord{
		SchemaVersion: 1,
		ItemID:        "item-corrupt",
		OperationID:   "op-corrupt",
		OriginalPath:  "/tmp/original",
		TrashedPath:   filepath.Join(root, "non-existent-trash-file"),
		Backend:       "fake",
		DeletedAt:     time.Now(),
		Status:        "trashed",
	}
	if err := repo.Append(context.Background(), []domain.TrashRecord{record}); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo},
	)

	code := instance.Run(context.Background(), []string{"bearm", "doctor"})
	if code != 1 {
		t.Fatalf("Run() code = %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "item-corrupt") && !strings.Contains(stdout.String(), "non-existent-trash-file") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRunList_Tabular(t *testing.T) {
	t.Parallel()

	repo, original, _, _ := setupTestJournal(t)
	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo},
	)

	code := instance.Run(context.Background(), []string{"bearm", "list"})
	if code != 0 {
		t.Fatalf("Run() code = %d, stderr = %q", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "item-123") || !strings.Contains(out, original) {
		t.Fatalf("stdout = %q", out)
	}
}

func TestRunRestore_ByOperation(t *testing.T) {
	t.Parallel()

	repo, original, _, _ := setupTestJournal(t)
	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo},
	)

	code := instance.Run(context.Background(), []string{"bearm", "restore", "--operation", "op-456"})
	if code != 0 {
		t.Fatalf("Run() code = %d, stderr = %q", code, stderr.String())
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatalf("expected restored file: %v", err)
	}
}

func TestRunRestore_CollisionOverwritePolicyRejected(t *testing.T) {
	t.Parallel()

	repo, _, _, _ := setupTestJournal(t)
	cfg := config.Default()
	cfg.Restore.CollisionPolicy = "overwrite"

	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo, Config: cfg},
	)

	code := instance.Run(context.Background(), []string{"bearm", "restore", "--last"})
	if code != 2 {
		t.Fatalf("Run() code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "overwrite exige confirmação explícita") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestResolveConfiguredProfile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		configured string
		env        string
		goos       string
		want       domain.CompatibilityProfile
	}{
		{"gnu", "", "linux", domain.ProfileGNU},
		{"bsd", "", "linux", domain.ProfileBSD},
		{"posix", "", "linux", domain.ProfilePOSIX},
		{"auto", "gnu", "darwin", domain.ProfileGNU},
		{"auto", "bsd", "linux", domain.ProfileBSD},
		{"auto", "posix", "linux", domain.ProfilePOSIX},
		{"auto", "", "darwin", domain.ProfileBSD},
		{"auto", "", "linux", domain.ProfileGNU},
		{"", "", "darwin", domain.ProfileBSD},
		{"", "", "linux", domain.ProfileGNU},
	}

	for _, tt := range tests {
		getenv := func(key string) string {
			if key == "BEARM_COMPAT" {
				return tt.env
			}
			return ""
		}
		got := resolveConfiguredProfile(tt.configured, getenv, tt.goos)
		if got != tt.want {
			t.Errorf("resolveConfiguredProfile(%q, %q, %q) = %v, want %v", tt.configured, tt.env, tt.goos, got, tt.want)
		}
	}
}

func TestUsageCode(t *testing.T) {
	t.Parallel()

	if got := usageCode(domain.ProfileBSD); got != 64 {
		t.Errorf("usageCode(ProfileBSD) = %d, want 64", got)
	}
	if got := usageCode(domain.ProfileGNU); got != 1 {
		t.Errorf("usageCode(ProfileGNU) = %d, want 1", got)
	}
	if got := usageCode(domain.ProfilePOSIX); got != 1 {
		t.Errorf("usageCode(ProfilePOSIX) = %d, want 1", got)
	}
}

func TestNewConfiguredBackend(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dirs, err := platform.ResolveDirs(func(string) string { return "" }, dir, runtime.GOOS)
	if err != nil {
		t.Fatalf("ResolveDirs() error = %v", err)
	}
	cfg := config.Default()
	cfg.Trash.CustomPath = filepath.Join(dir, "custom-trash")

	backend, err := NewConfiguredBackend(dir, dirs, cfg)
	if err != nil {
		t.Fatalf("NewConfiguredBackend() error = %v", err)
	}
	if backend == nil {
		t.Fatal("expected non-nil backend")
	}

	cfgDefault := config.Default()
	platBackend, err := NewConfiguredBackend(dir, dirs, cfgDefault)
	if err != nil {
		t.Fatalf("NewConfiguredBackend() default error = %v", err)
	}
	if platBackend == nil {
		t.Fatal("expected non-nil platform backend")
	}
}

func TestRunPurgeWorksWithRealCustomAndPlatformBackendAfterSourceRemoved(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		makeBE func(t *testing.T, root string, dirs platform.Dirs) domain.TrashBackend
	}{
		{
			name: "custom",
			makeBE: func(t *testing.T, root string, _ platform.Dirs) domain.TrashBackend {
				t.Helper()
				be, err := customtrash.NewBackend(filepath.Join(root, "custom-trash"), time.Now, pathutil.NewID)
				if err != nil {
					t.Fatalf("customtrash.NewBackend() error = %v", err)
				}
				return be
			},
		},
		{
			name: "platform",
			makeBE: func(t *testing.T, root string, dirs platform.Dirs) domain.TrashBackend {
				t.Helper()
				cfg := config.Default()
				// Keep isolated temp-dir tests from invoking macOS Finder/NSFileManager against the real user ~/.Trash.
				cfg.Trash.MacOSMethod = "direct"
				be, err := NewConfiguredBackend(root, dirs, cfg)
				if err != nil {
					t.Fatalf("NewConfiguredBackend() error = %v", err)
				}
				return be
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			dirs, err := platform.ResolveDirs(func(string) string { return "" }, root, runtime.GOOS)
			if err != nil {
				t.Fatalf("ResolveDirs() error = %v", err)
			}
			repo := journal.New(filepath.Join(dirs.StateRoot, "journal.jsonl"), time.Now)
			policy, err := safety.NewPolicy(safety.Config{
				HardProtectedRoots: []string{dirs.ConfigRoot, dirs.StateRoot, dirs.DataRoot},
			})
			if err != nil {
				t.Fatalf("NewPolicy() error = %v", err)
			}
			backend := tc.makeBE(t, root, dirs)

			workDir := filepath.Join(root, "work")
			if err := os.MkdirAll(workDir, 0o700); err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(workDir, "note.txt")
			if err := os.WriteFile(source, []byte("hello"), 0o600); err != nil {
				t.Fatal(err)
			}

			var stdout, stderr bytes.Buffer
			instance := NewWithDependencies(
				strings.NewReader(""),
				&stdout,
				&stderr,
				buildinfo.Current(),
				Dependencies{
					Backend:    backend,
					Repository: repo,
					Policy:     policy,
					Config:     config.Default(),
					ConfigPath: filepath.Join(dirs.ConfigRoot, "config.toml"),
				},
			)

			if code := instance.Run(context.Background(), []string{"rm", source}); code != 0 {
				t.Fatalf("rm code = %d, stderr = %q", code, stderr.String())
			}
			if _, err := os.Stat(source); !os.IsNotExist(err) {
				t.Fatalf("source should be removed after rm, err = %v", err)
			}

			records, err := repo.LatestOperation(context.Background())
			if err != nil || len(records) != 1 {
				t.Fatalf("LatestOperation() = %v, %v; want 1 record", records, err)
			}
			metaPath, err := trash.RecordMetadataPath(records[0])
			if err != nil {
				t.Fatalf("RecordMetadataPath() error = %v", err)
			}
			if _, err := os.Stat(metaPath); err != nil {
				t.Fatalf("metadata should exist before purge: %v", err)
			}

			stdout.Reset()
			stderr.Reset()
			if code := instance.Run(context.Background(), []string{"bearm", "purge", "--last", "--yes"}); code != 0 {
				t.Fatalf("purge code = %d, stderr = %q", code, stderr.String())
			}
			if _, err := os.Stat(records[0].TrashedPath); !os.IsNotExist(err) {
				t.Fatalf("trashed file should be deleted after purge, err = %v", err)
			}
			if _, err := os.Stat(metaPath); !os.IsNotExist(err) {
				t.Fatalf("metadata should be deleted after purge, err = %v", err)
			}
		})
	}
}

func TestRunPurgeValidItemsSucceedWhenBatchContainsInvalidRecord(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	trashRoot := filepath.Join(root, "custom-trash")
	filesDir := filepath.Join(trashRoot, "files")
	infoDir := filepath.Join(trashRoot, "info")
	for _, dir := range []string{filesDir, infoDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	outside := filepath.Join(root, "outside.txt")
	if err := os.WriteFile(outside, []byte("keep-me"), 0o600); err != nil {
		t.Fatal(err)
	}
	validTrashed := filepath.Join(filesDir, "valid.txt")
	if err := os.WriteFile(validTrashed, []byte("delete-me"), 0o600); err != nil {
		t.Fatal(err)
	}

	backend, err := customtrash.NewBackend(trashRoot, time.Now, pathutil.NewID)
	if err != nil {
		t.Fatal(err)
	}

	repo := journal.New(filepath.Join(root, "journal.jsonl"), time.Now)
	now := time.Now().UTC()
	records := []domain.TrashRecord{
		{
			SchemaVersion: 1,
			ItemID:        "item-outside",
			OperationID:   "op-mixed",
			OriginalPath:  filepath.Join(root, "work", "outside.txt"),
			TrashedPath:   outside,
			Backend:       backend.Name(),
			DeletedAt:     now,
			Status:        "trashed",
		},
		{
			SchemaVersion: 1,
			ItemID:        "item-valid",
			OperationID:   "op-mixed",
			OriginalPath:  filepath.Join(root, "work", "valid.txt"),
			TrashedPath:   validTrashed,
			Backend:       backend.Name(),
			DeletedAt:     now,
			Status:        "trashed",
		},
	}
	if err := repo.Append(context.Background(), records); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo, Backend: backend},
	)

	code := instance.Run(context.Background(), []string{"bearm", "purge", "--operation", "op-mixed", "--yes"})
	if code != 1 {
		t.Fatalf("Run() code = %d, want 1; stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file should remain untouched, err = %v", err)
	}
	if _, err := os.Stat(validTrashed); !os.IsNotExist(err) {
		t.Fatalf("valid trashed item should be purged, err = %v", err)
	}
}

func TestRunListFiltersByOperationID(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	repo := journal.New(filepath.Join(root, "journal.jsonl"), time.Now)
	now := time.Now().UTC()
	records := []domain.TrashRecord{
		{
			SchemaVersion: 1,
			ItemID:        "item-1",
			OperationID:   "op-1",
			OriginalPath:  filepath.Join(root, "work", "one.txt"),
			TrashedPath:   filepath.Join(root, "trash", "one.txt"),
			Backend:       "custom-trash",
			DeletedAt:     now,
			Status:        "trashed",
		},
		{
			SchemaVersion: 1,
			ItemID:        "item-2",
			OperationID:   "op-2",
			OriginalPath:  filepath.Join(root, "work", "two.txt"),
			TrashedPath:   filepath.Join(root, "trash", "two.txt"),
			Backend:       "custom-trash",
			DeletedAt:     now.Add(time.Second),
			Status:        "trashed",
		},
	}
	if err := repo.Append(context.Background(), records); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo},
	)

	code := instance.Run(context.Background(), []string{"bearm", "list", "--operation", "op-1"})
	if code != 0 {
		t.Fatalf("Run() code = %d, stderr = %q", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "item-1") || strings.Contains(out, "item-2") {
		t.Fatalf("stdout = %q, want only item-1", out)
	}
}

func TestRunDoctorDetectsOrphanInConfiguredCustomTrash(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	customTrash := filepath.Join(root, "custom-trash")
	filesDir := filepath.Join(customTrash, "files")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(filesDir, "orphan.txt")
	if err := os.WriteFile(orphan, []byte("orphan"), 0o600); err != nil {
		t.Fatal(err)
	}

	repo := journal.New(filepath.Join(root, "journal.jsonl"), time.Now)
	cfg := config.Default()
	cfg.Trash.CustomPath = customTrash

	var stdout, stderr bytes.Buffer
	instance := NewWithDependencies(
		strings.NewReader(""),
		&stdout,
		&stderr,
		buildinfo.Current(),
		Dependencies{Repository: repo, Config: cfg},
	)

	code := instance.Run(context.Background(), []string{"bearm", "doctor"})
	if code != 1 {
		t.Fatalf("Run() code = %d, want 1; stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "orphan-trash-item") || !strings.Contains(stdout.String(), orphan) {
		t.Fatalf("stdout = %q, want orphan-trash-item for %q", stdout.String(), orphan)
	}
}
