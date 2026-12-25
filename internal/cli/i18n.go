package cli

import (
	"os"
	"strings"
)

// Language identifies a supported user-facing CLI locale.
type Language string

const (
	LanguageEnglish            Language = "en"
	LanguageSimplifiedChinese  Language = "zh-Hans"
	LanguageTraditionalChinese Language = "zh-Hant"
	LanguageJapanese           Language = "ja"
	LanguageKorean             Language = "ko"
)

// SupportedLanguages lists all supported CLI display variants.
var SupportedLanguages = []Language{
	LanguageSimplifiedChinese,
	LanguageTraditionalChinese,
	LanguageEnglish,
	LanguageJapanese,
	LanguageKorean,
}

// ResolveLanguage maps common BCP 47 and POSIX locale strings to a supported language.
// Encoding suffixes (e.g. ".UTF-8") and modifiers (e.g. "@euro") are stripped before matching.
// Empty, POSIX/C, or unsupported values safely fall back to English.
func ResolveLanguage(value string) Language {
	value = strings.TrimSpace(value)
	if value == "" {
		return LanguageEnglish
	}
	if idx := strings.IndexByte(value, '@'); idx >= 0 {
		value = value[:idx]
	}
	if idx := strings.IndexByte(value, '.'); idx >= 0 {
		value = value[:idx]
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return LanguageEnglish
	}
	if strings.EqualFold(value, "C") || strings.EqualFold(value, "POSIX") {
		return LanguageEnglish
	}

	normalized := strings.ReplaceAll(value, "_", "-")
	parts := strings.Split(normalized, "-")
	lang := strings.ToLower(parts[0])
	switch lang {
	case "zh":
		for _, part := range parts[1:] {
			switch strings.ToLower(part) {
			case "hant", "tw", "hk", "mo":
				return LanguageTraditionalChinese
			case "hans", "cn", "sg":
				return LanguageSimplifiedChinese
			}
		}
		return LanguageSimplifiedChinese
	case "ja":
		return LanguageJapanese
	case "ko":
		return LanguageKorean
	case "en":
		return LanguageEnglish
	default:
		return LanguageEnglish
	}
}

// CurrentLanguage resolves the active CLI locale for the current process without persisting it.
// Precedence: LID_AWAKE_LANG -> LC_ALL -> LC_MESSAGES -> LANG -> fallback English.
func CurrentLanguage() Language {
	for _, key := range []string{"LID_AWAKE_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if val := strings.TrimSpace(os.Getenv(key)); val != "" {
			return ResolveLanguage(val)
		}
	}
	return LanguageEnglish
}

func currentCatalog() *cliCatalog {
	return catalogFor(CurrentLanguage())
}

func catalogFor(lang Language) *cliCatalog {
	if c, ok := cliCatalogs[lang]; ok {
		return c
	}
	return cliCatalogs[LanguageEnglish]
}
