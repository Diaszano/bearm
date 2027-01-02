package trash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/Diaszano/bearm/internal/pathutil"
)

const (
	linearCollisionWindow  = 16
	maxReservationAttempts = 32
)

// Reservation owns one exclusively reserved metadata name.
type Reservation struct {
	TargetPath   string
	MetadataPath string
	active       bool
}

// ReserveName reserves a destination by exclusively creating matching metadata.
func ReserveName(
	filesDir string,
	metadataDir string,
	base string,
	metadataSuffix string,
	metadata []byte,
) (Reservation, error) {
	if err := validateReservationInputs(base, metadataSuffix); err != nil {
		return Reservation{}, err
	}

	return reserveWithAttempts(filesDir, metadataDir, base, "", metadataSuffix, metadata, nil)
}

// ReserveAndMove reserves a destination name, invokes moveFn to move the target
// into place, retries on EEXIST races after rolling back orphan metadata, and
// commits the reservation on success.
func ReserveAndMove(
	filesDir string,
	metadataDir string,
	base string,
	fallbackToken string,
	metadataSuffix string,
	metadata []byte,
	moveFn func(targetPath string) error,
) (Reservation, error) {
	if err := validateReservationInputs(base, metadataSuffix); err != nil {
		return Reservation{}, err
	}
	if moveFn == nil {
		return Reservation{}, errors.New("move function must not be nil")
	}
	if fallbackToken != "" && (fallbackToken == "." || fallbackToken == ".." || fallbackToken == "/" || filepath.Base(fallbackToken) != fallbackToken) {
		return Reservation{}, errors.New("invalid fallback token")
	}

	return reserveWithAttempts(filesDir, metadataDir, base, fallbackToken, metadataSuffix, metadata, moveFn)
}

func validateReservationInputs(base, metadataSuffix string) error {
	if base == "" || base == "." || base == ".." || base == "/" || filepath.Base(base) != base {
		return errors.New("invalid trash base name")
	}
	if metadataSuffix == "" || filepath.Base(metadataSuffix) != metadataSuffix {
		return errors.New("invalid metadata suffix")
	}
	return nil
}

func reserveWithAttempts(
	filesDir string,
	metadataDir string,
	base string,
	fallbackToken string,
	metadataSuffix string,
	metadata []byte,
	moveFn func(targetPath string) error,
) (Reservation, error) {
	for attempt := 0; attempt < maxReservationAttempts; attempt++ {
		candidate, err := reservationCandidate(base, attempt, fallbackToken)
		if err != nil {
			return Reservation{}, err
		}

		targetPath := filepath.Join(filesDir, candidate)
		metadataPath := filepath.Join(metadataDir, candidate+metadataSuffix)
		if pathExists(targetPath) {
			continue
		}

		file, err := os.OpenFile(metadataPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return Reservation{}, err
		}

		writeErr := writeAndSync(file, metadata)
		closeErr := file.Close()
		if writeErr != nil {
			_ = os.Remove(metadataPath)
			return Reservation{}, writeErr
		}
		if closeErr != nil {
			_ = os.Remove(metadataPath)
			return Reservation{}, closeErr
		}

		reservation := Reservation{
			TargetPath:   targetPath,
			MetadataPath: metadataPath,
			active:       true,
		}
		if moveFn == nil {
			return reservation, nil
		}

		err = moveFn(reservation.TargetPath)
		if err == nil {
			reservation.Commit()
			return reservation, nil
		}
		_ = reservation.Rollback()
		if errors.Is(err, syscall.EEXIST) || os.IsExist(err) {
			continue
		}
		return Reservation{}, err
	}

	return Reservation{}, errors.New("trash name reservation limit exceeded")
}

func reservationCandidate(base string, attempt int, fallbackToken string) (string, error) {
	if attempt == 0 {
		return base, nil
	}
	if attempt < linearCollisionWindow {
		return fmt.Sprintf("%s.%d", base, attempt), nil
	}
	token := fallbackToken
	if attempt > linearCollisionWindow || token == "" {
		id, err := pathutil.NewID()
		if err != nil {
			return "", err
		}
		token = id
	}
	return fmt.Sprintf("%s.%s", base, token), nil
}

// Commit marks the reservation as completed.
func (r *Reservation) Commit() {
	r.active = false
}

// Rollback removes metadata owned by an incomplete reservation.
func (r *Reservation) Rollback() error {
	if !r.active {
		return nil
	}
	r.active = false
	err := os.Remove(r.MetadataPath)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil || !os.IsNotExist(err)
}

func writeAndSync(file *os.File, data []byte) error {
	if _, err := file.Write(data); err != nil {
		return err
	}
	return file.Sync()
}
