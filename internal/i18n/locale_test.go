package i18n_test

import (
	"testing"

	"github.com/Diaszano/bearm/internal/i18n"
)

func TestResolveNativeLanguageDefaultsToBrazilianPortuguese(t *testing.T) {
	t.Parallel()

	got := i18n.ResolveNativeLanguage(func(string) string { return "" })
	if got != i18n.LanguagePTBR {
		t.Fatalf("language = %q", got)
	}
}

func TestResolveNativeLanguageHonorsBearmLanguage(t *testing.T) {
	t.Parallel()

	env := map[string]string{"BEARM_LANG": "en"}
	got := i18n.ResolveNativeLanguage(func(key string) string { return env[key] })
	if got != i18n.LanguageEN {
		t.Fatalf("language = %q", got)
	}
}

func TestResolveCompatibilityLanguageUsesLocalePrecedence(t *testing.T) {
	t.Parallel()

	env := map[string]string{
		"LANG":        "en_US.UTF-8",
		"LC_MESSAGES": "pt_BR.UTF-8",
		"LC_ALL":      "",
	}
	got := i18n.ResolveCompatibilityLanguage(func(key string) string { return env[key] })
	if got != i18n.LanguagePTBR {
		t.Fatalf("language = %q", got)
	}
}

func TestResolveConfiguredNativeLanguageHonorsConfigWhenEnvUnset(t *testing.T) {
	t.Parallel()

	if got := i18n.ResolveConfiguredNativeLanguage("en", func(string) string { return "" }); got != i18n.LanguageEN {
		t.Fatalf("ResolveConfiguredNativeLanguage(en, empty) = %q, want %q", got, i18n.LanguageEN)
	}
	if got := i18n.ResolveConfiguredNativeLanguage("en", func(key string) string {
		if key == "BEARM_LANG" {
			return "pt-BR"
		}
		return ""
	}); got != i18n.LanguagePTBR {
		t.Fatalf("ResolveConfiguredNativeLanguage(en, BEARM_LANG=pt-BR) = %q, want %q", got, i18n.LanguagePTBR)
	}
	if got := i18n.ResolveConfiguredNativeLanguage("", func(string) string { return "" }); got != i18n.LanguagePTBR {
		t.Fatalf("ResolveConfiguredNativeLanguage(empty, empty) = %q, want %q", got, i18n.LanguagePTBR)
	}
}
