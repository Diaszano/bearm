package trash

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/Diaszano/bearm/internal/domain"
)

// RecordMetadataPath returns the sidecar path for a known Bearm backend record.
func RecordMetadataPath(record domain.TrashRecord) (string, error) {
	if !filepath.IsAbs(record.TrashedPath) {
		return "", errors.New("trashed path must be absolute")
	}
	base := filepath.Base(record.TrashedPath)
	if base == "." || base == string(filepath.Separator) {
		return "", errors.New("invalid trashed path")
	}
	switch record.Backend {
	case "linux-freedesktop":
		return filepath.Join(filepath.Dir(filepath.Dir(record.TrashedPath)), "info", base+".trashinfo"), nil
	case "custom-trash":
		return filepath.Join(filepath.Dir(filepath.Dir(record.TrashedPath)), "info", base+".json"), nil
	case "darwin-system-trash":
		return filepath.Join(filepath.Dir(record.TrashedPath), ".bearm-info", base+".json"), nil
	default:
		return "", errors.New("unknown trash backend")
	}
}

// RemoveRecordMetadata removes the known sidecar without following symlinks in trash-owned directories.
func RemoveRecordMetadata(record domain.TrashRecord) error {
	path, err := RecordMetadataPath(record)
	if err != nil {
		return err
	}
	dirs, err := metadataCheckDirs(record)
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("metadata path contains a symlink directory")
		}
		if !info.IsDir() {
			return errors.New("metadata directory path is not a directory")
		}
	}
	sidecarInfo, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if sidecarInfo.IsDir() {
		return errors.New("metadata sidecar path is a directory")
	}
	err = os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func metadataCheckDirs(record domain.TrashRecord) ([]string, error) {
	switch record.Backend {
	case "linux-freedesktop", "custom-trash":
		filesDir := filepath.Dir(record.TrashedPath)
		trashRoot := filepath.Dir(filesDir)
		return []string{trashRoot, filesDir, filepath.Join(trashRoot, "info")}, nil
	case "darwin-system-trash":
		trashRoot := filepath.Dir(record.TrashedPath)
		return []string{trashRoot, filepath.Join(trashRoot, ".bearm-info")}, nil
	default:
		return nil, errors.New("unknown trash backend")
	}
}
