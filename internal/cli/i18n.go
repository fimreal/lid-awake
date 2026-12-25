package cli

import (
	"os"
	"strings"
)

// Language identifies the supported user-facing CLI locale.
type Language string

const (
	LanguageEnglish            Language = "en"
	LanguageSimplifiedChinese  Language = "zh-Hans"
	LanguageTraditionalChinese Language = "zh-Hant"
	LanguageJapanese           Language = "ja"
	LanguageKorean             Language = "ko"
)

// ResolveLanguage maps common BCP 47 and legacy locale forms to a supported language.
// Unsupported or empty values safely fall back to English.
func ResolveLanguage(value string) Language {
	value = strings.TrimSpace(strings.ReplaceAll(value, "_", "-"))
	if value == "" {
		return LanguageEnglish
	}
	parts := strings.Split(value, "-")
	lang := strings.ToLower(parts[0])
	switch lang {
	case "zh":
		for _, part := range parts[1:] {
			p := strings.ToLower(part)
			if p == "hant" || p == "tw" || p == "hk" || p == "mo" {
				return LanguageTraditionalChinese
			}
			if p == "hans" || p == "cn" || p == "sg" {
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

// CurrentLanguage honors LID_AWAKE_LANG, then the process locale, without persisting it.
func CurrentLanguage() Language {
	if override := os.Getenv("LID_AWAKE_LANG"); override != "" {
		return ResolveLanguage(override)
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := os.Getenv(key); value != "" {
			if strings.EqualFold(value, "C") || strings.EqualFold(value, "C.UTF-8") || strings.EqualFold(value, "POSIX") {
				return LanguageSimplifiedChinese
			}
			return ResolveLanguage(strings.TrimSuffix(value, ".UTF-8"))
		}
	}
	return LanguageEnglish
}

var translations = map[Language]map[string]string{
	LanguageEnglish:            {"name": "lid-awake - keep your Mac running with the lid closed", "fallback": "Unsupported system language; using English.", "mandatory": "--for 不传 = 一直生效直到 disable\nrun 不能带 --for\n不含温度保护"},
	LanguageSimplifiedChinese:  {"name": "lid-awake - 让 MacBook 合上盖子后保持运行、不进入睡眠"},
	LanguageTraditionalChinese: {"name": "lid-awake - 合上 MacBook 螢幕後保持運作、不進入睡眠"},
	LanguageJapanese:           {"name": "lid-awake - MacBook を閉じても動作を継続します"},
	LanguageKorean:             {"name": "lid-awake - MacBook 덮개를 닫아도 계속 실행"},
}

func localizedRootHelp(lang Language) string {
	if lang == LanguageSimplifiedChinese {
		return rootHelp
	}
	name := translations[lang]["name"]
	if name == "" {
		name = translations[LanguageEnglish]["name"]
	}
	return name + `

Usage / 用法 / 使い方 / 사용법:
  lid-awake <command> [flags]

Commands / 命令 / コマンド / 명령:
  enable, disable, run, lease, status, config, install, uninstall,
  version, upgrade, help

Examples / 示例 / 例 / 예:
  lid-awake enable
  lid-awake status

Language is selected from LID_AWAKE_LANG, then LC_ALL, LC_MESSAGES, LANG.
Unknown or empty values fall back to English.
` + translations[LanguageEnglish]["mandatory"] + "\n"
}

func localizedHelp(lang Language, cmd, text string) string {
	if lang == LanguageSimplifiedChinese || lang == LanguageEnglish {
		return text
	}
	name := translations[lang]["name"]
	if name == "" {
		name = translations[LanguageEnglish]["name"]
	}
	return name + "\n\n" + text + "\n"
}

func localizedText(lang Language, key, english string) string {
	if text := translations[lang][key]; text != "" {
		return text
	}
	return english
}
