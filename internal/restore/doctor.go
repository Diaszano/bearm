package restore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/journal"
	"github.com/Diaszano/bearm/internal/trash"
)

// Finding is one non-destructive doctor diagnostic.
type Finding struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

// TrashScanRoot identifies a trash root to scan for orphan Bearm entries.
type TrashScanRoot struct {
	Backend  string
	Root     string
	FilesDir string
	InfoDir  string
}

// DoctorOptions configures optional doctor scans and platform checks.
type DoctorOptions struct {
	TrashRoots  []TrashScanRoot
	ExtraChecks []func(context.Context) []Finding
}

// Check returns diagnostics without mutating journal or trash.
func Check(ctx context.Context, repository *journal.Repository) ([]Finding, error) {
	return CheckWithOptions(ctx, repository, DoctorOptions{})
}

// CheckWithOptions returns diagnostics without mutating journal or trash,
// reading the journal once and optionally scanning trash roots and extra checks.
func CheckWithOptions(ctx context.Context, repository *journal.Repository, opts DoctorOptions) ([]Finding, error) {
	readResult, err := repository.ReadAll(ctx)
	if err != nil {
		return nil, err
	}

	findings := make([]Finding, 0)
	if readResult.IncompleteTrailingLine {
		findings = append(findings, Finding{
			Code:    "incomplete-journal-line",
			Message: "journal contains an incomplete trailing line",
			Path:    repository.Path(),
		})
	}

	active := journal.ActiveItemsFromEvents(readResult.Events)
	referencedFiles := make(map[string]struct{}, len(active))
	referencedInfo := make(map[string]struct{}, len(active))

	for _, record := range active {
		if record.TrashedPath != "" {
			referencedFiles[filepath.Clean(record.TrashedPath)] = struct{}{}
		}
		if metaPath, pathErr := trash.RecordMetadataPath(record); pathErr == nil {
			referencedInfo[filepath.Clean(metaPath)] = struct{}{}
		}

		_, err := os.Lstat(record.TrashedPath)
		if os.IsNotExist(err) {
			findings = append(findings, Finding{
				Code:    "missing-trash-item",
				Message: "active journal record points to a missing trash item",
				Path:    record.TrashedPath,
			})
		} else if err != nil {
			findings = append(findings, Finding{
				Code:    "unreadable-trash-item",
				Message: fmt.Sprintf("unable to stat trash item: %v", err),
				Path:    record.TrashedPath,
			})
		}
	}

	for _, root := range opts.TrashRoots {
		findings = append(findings, scanTrashRootOrphans(root, referencedFiles, referencedInfo)...)
	}

	for _, extra := range opts.ExtraChecks {
		if extra == nil {
			continue
		}
		findings = append(findings, extra(ctx)...)
	}

	return findings, nil
}

func scanTrashRootOrphans(root TrashScanRoot, referencedFiles, referencedInfo map[string]struct{}) []Finding {
	var findings []Finding
	switch root.Backend {
	case "custom-trash":
		if root.FilesDir != "" {
			if entries, err := os.ReadDir(root.FilesDir); err == nil {
				for _, entry := range entries {
					fullPath := filepath.Join(root.FilesDir, entry.Name())
					if _, ok := referencedFiles[filepath.Clean(fullPath)]; !ok {
						findings = append(findings, Finding{
							Code:    "orphan-trash-item",
							Message: "unreferenced item in trash files directory",
							Path:    fullPath,
						})
					}
				}
			}
		}
		if root.InfoDir != "" {
			if entries, err := os.ReadDir(root.InfoDir); err == nil {
				for _, entry := range entries {
					if !strings.HasSuffix(entry.Name(), ".json") {
						continue
					}
					fullPath := filepath.Join(root.InfoDir, entry.Name())
					if _, ok := referencedInfo[filepath.Clean(fullPath)]; !ok {
						findings = append(findings, Finding{
							Code:    "orphan-trash-item",
							Message: "unreferenced Bearm metadata sidecar",
							Path:    fullPath,
						})
					}
				}
			}
		}
	case "darwin-system-trash":
		if root.InfoDir != "" {
			if entries, err := os.ReadDir(root.InfoDir); err == nil {
				for _, entry := range entries {
					if !strings.HasSuffix(entry.Name(), ".json") {
						continue
					}
					fullPath := filepath.Join(root.InfoDir, entry.Name())
					if _, ok := referencedInfo[filepath.Clean(fullPath)]; !ok {
						findings = append(findings, Finding{
							Code:    "orphan-trash-item",
							Message: "unreferenced Bearm metadata sidecar",
							Path:    fullPath,
						})
					}
				}
			}
		}
	case "linux-freedesktop":
		if root.InfoDir != "" {
			if entries, err := os.ReadDir(root.InfoDir); err == nil {
				for _, entry := range entries {
					if !strings.HasSuffix(entry.Name(), ".trashinfo") {
						continue
					}
					base := strings.TrimSuffix(entry.Name(), ".trashinfo")
					filePath := filepath.Join(root.FilesDir, base)
					if _, err := os.Lstat(filePath); os.IsNotExist(err) {
						findings = append(findings, Finding{
							Code:    "orphan-trash-item",
							Message: "trashinfo sidecar has no matching item in files directory",
							Path:    filepath.Join(root.InfoDir, entry.Name()),
						})
					}
				}
			}
		}
	}
	return findings
}

// Reconcile synchronizes active journal records whose trash items are missing
// (for example after Finder Put Back or emptying the system trash).
func Reconcile(ctx context.Context, repository *journal.Repository, clock func() time.Time) ([]domain.ItemResult, error) {
	if clock == nil {
		clock = time.Now
	}

	readResult, err := repository.ReadAll(ctx)
	if err != nil {
		return nil, err
	}
	if readResult.IncompleteTrailingLine {
		return nil, errors.New("journal has an incomplete trailing line; run 'bearm doctor --repair' first")
	}

	active := journal.ActiveItemsFromEvents(readResult.Events)
	var events []domain.JournalEvent
	var results []domain.ItemResult

	for _, record := range active {
		if _, err := os.Lstat(record.TrashedPath); !os.IsNotExist(err) {
			continue
		}

		rec := record
		_, origErr := os.Lstat(record.OriginalPath)
		if origErr != nil && !os.IsNotExist(origErr) {
			results = append(results, domain.ItemResult{
				Path:    rec.OriginalPath,
				HasPath: true,
				Status:  domain.ItemFailed,
				Record:  &rec,
				Err:     origErr,
			})
			continue
		}

		if _, pathErr := trash.RecordMetadataPath(record); pathErr == nil {
			if rmErr := trash.RemoveRecordMetadata(record); rmErr != nil {
				results = append(results, domain.ItemResult{
					Path:    record.TrashedPath,
					HasPath: true,
					Status:  domain.ItemFailed,
					Record:  &rec,
					Err:     rmErr,
				})
				continue
			}
		}

		if origErr == nil {
			rec.Status = "restored-external"
			events = append(events, rec.Event(domain.JournalRestored, clock()))
			results = append(results, domain.ItemResult{
				Path:    rec.OriginalPath,
				HasPath: true,
				Status:  domain.ItemStatus("restored-external"),
				Record:  &rec,
			})
		} else {
			rec.Status = "purged-external"
			events = append(events, rec.Event(domain.JournalPurged, clock()))
			results = append(results, domain.ItemResult{
				Path:    rec.TrashedPath,
				HasPath: true,
				Status:  domain.ItemStatus("purged-external"),
				Record:  &rec,
			})
		}
	}

	if len(events) > 0 {
		if err := repository.AppendEvents(ctx, events); err != nil {
			return nil, err
		}
	}
	return results, nil
}
