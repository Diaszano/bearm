// Package i18n owns Bearm message catalogs and locale selection.
package i18n

import "strings"

// Language identifies a supported Bearm language.
type Language string

const (
	// LanguagePTBR selects Brazilian Portuguese.
	LanguagePTBR Language = "pt-BR"
	// LanguageEN selects English.
	LanguageEN Language = "en"
)

// ResolveNativeLanguage resolves the language for Bearm-native commands.
func ResolveNativeLanguage(getenv func(string) string) Language {
	return ResolveConfiguredNativeLanguage("", getenv)
}

// ResolveConfiguredNativeLanguage resolves the native language using BEARM_LANG,
// then configured, falling back to Brazilian Portuguese.
func ResolveConfiguredNativeLanguage(configured string, getenv func(string) string) Language {
	if getenv != nil {
		if value := normalizeLanguage(getenv("BEARM_LANG")); value != "" {
			return value
		}
	}
	if value := normalizeLanguage(configured); value != "" {
		return value
	}
	return LanguagePTBR
}

// ResolveCompatibilityLanguage resolves the locale for compatibility diagnostics.
func ResolveCompatibilityLanguage(getenv func(string) string) Language {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := normalizeLanguage(getenv(key)); value != "" {
			return value
		}
	}
	return LanguageEN
}

func normalizeLanguage(value string) Language {
	normalized := strings.ToLower(strings.ReplaceAll(value, "_", "-"))
	switch {
	case strings.HasPrefix(normalized, "pt-br"), normalized == "pt":
		return LanguagePTBR
	case strings.HasPrefix(normalized, "en"), normalized == "c", normalized == "posix":
		return LanguageEN
	default:
		return ""
	}
}
