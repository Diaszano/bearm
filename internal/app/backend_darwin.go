//go:build darwin

package app

import (
	"fmt"
	"os"
	"time"

	"github.com/Diaszano/bearm/internal/config"
	"github.com/Diaszano/bearm/internal/domain"
	"github.com/Diaszano/bearm/internal/pathutil"
	"github.com/Diaszano/bearm/internal/platform"
	darwintrash "github.com/Diaszano/bearm/internal/trash/darwin"
)

func newPlatformBackend(home string, dirs platform.Dirs, settings config.Config) domain.TrashBackend {
	_ = dirs
	method := settings.Trash.MacOSMethod
	if method == "" {
		method = darwintrash.MethodAuto
	}
	opts := darwintrash.Options{
		Method: method,
	}
	if settings.Logging.Level == "debug" {
		opts.DebugLog = func(msg string) {
			_, _ = fmt.Fprintf(os.Stderr, "bearm: debug: %s\n", msg)
		}
	}
	return darwintrash.NewBackendWithOptions(
		darwintrash.NewRootResolver(home, os.Getuid()),
		time.Now,
		pathutil.NewID,
		opts,
	)
}
