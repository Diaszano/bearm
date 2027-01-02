package config_test

import (
	"testing"

	"github.com/Diaszano/bearm/internal/config"
)

func TestDefaultConfiguration(t *testing.T) {
	t.Parallel()

	got := config.Default()
	if got.Language != "pt-BR" {
		t.Fatalf("Language = %q", got.Language)
	}
	if got.CompatibilityProfile != "auto" {
		t.Fatalf("CompatibilityProfile = %q", got.CompatibilityProfile)
	}
	if !got.Trash.PerMount {
		t.Fatal("Trash.PerMount = false, want true")
	}
	if !got.Safety.PreserveRoot {
		t.Fatal("Safety.PreserveRoot = false, want true")
	}
	if got.Safety.InspectDescendants {
		t.Fatal("Safety.InspectDescendants = true, want false")
	}
	if got.Restore.CollisionPolicy != "fail" {
		t.Fatalf("CollisionPolicy = %q", got.Restore.CollisionPolicy)
	}
	if got.Logging.Level != "error" {
		t.Fatalf("Logging.Level = %q, want %q", got.Logging.Level, "error")
	}
	if got.Trash.MacOSMethod != "auto" {
		t.Fatalf("Trash.MacOSMethod = %q, want %q", got.Trash.MacOSMethod, "auto")
	}
}

func TestValidateRejectsUnknownLanguage(t *testing.T) {
	t.Parallel()

	value := config.Default()
	value.Language = "es"
	if err := value.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestValidateRejectsRelativeCustomTrash(t *testing.T) {
	t.Parallel()

	value := config.Default()
	value.Trash.CustomPath = "relative/trash"
	if err := value.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestValidateRejectsInvalidCollisionPolicy(t *testing.T) {
	t.Parallel()

	value := config.Default()
	value.Restore.CollisionPolicy = "replace"
	if err := value.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestValidateRejectsInvalidLoggingLevel(t *testing.T) {
	t.Parallel()

	value := config.Default()
	value.Logging.Level = "trace"
	if err := value.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestValidateRejectsInvalidMacOSMethod(t *testing.T) {
	t.Parallel()

	value := config.Default()
	value.Trash.MacOSMethod = "applescript-shell"
	if err := value.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestEnvironmentMacOSMethodOverride(t *testing.T) {
	t.Parallel()

	got, err := config.ApplyEnvironment(config.Default(), func(key string) string {
		if key == "BEARM_MACOS_TRASH_METHOD" {
			return "finder"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("ApplyEnvironment(BEARM_MACOS_TRASH_METHOD=finder) error = %v", err)
	}
	if got.Trash.MacOSMethod != "finder" {
		t.Fatalf("Trash.MacOSMethod = %q, want %q", got.Trash.MacOSMethod, "finder")
	}
}
