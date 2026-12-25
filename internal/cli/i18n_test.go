package cli

import "testing"

func TestResolveLanguage(t *testing.T) {
	cases := map[string]Language{
		"zh_CN":   LanguageSimplifiedChinese,
		"zh-Hans": LanguageSimplifiedChinese,
		"zh_TW":   LanguageTraditionalChinese,
		"zh-Hant": LanguageTraditionalChinese,
		"en_US":   LanguageEnglish,
		"ja_JP":   LanguageJapanese,
		"ko_KR":   LanguageKorean,
		"":        LanguageEnglish,
		"fr_FR":   LanguageEnglish,
	}
	for input, want := range cases {
		if got := ResolveLanguage(input); got != want {
			t.Errorf("ResolveLanguage(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestLocalizedRootHelpNonEmpty(t *testing.T) {
	for _, lang := range []Language{LanguageEnglish, LanguageSimplifiedChinese, LanguageTraditionalChinese, LanguageJapanese, LanguageKorean} {
		if got := localizedRootHelp(lang); got == "" {
			t.Errorf("empty help for %s", lang)
		}
	}
}
