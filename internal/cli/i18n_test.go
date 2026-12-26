package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
)

func TestResolveLanguage(t *testing.T) {
	cases := map[string]Language{
		"zh":              LanguageSimplifiedChinese,
		"ZH":              LanguageSimplifiedChinese,
		"zh_CN":           LanguageSimplifiedChinese,
		"zh_CN.UTF-8":     LanguageSimplifiedChinese,
		"zh_CN.utf8":      LanguageSimplifiedChinese,
		"zh-CN":           LanguageSimplifiedChinese,
		"zh-Hans":         LanguageSimplifiedChinese,
		"zh-Hans-CN":      LanguageSimplifiedChinese,
		"zh_SG":           LanguageSimplifiedChinese,
		"zh_TW":           LanguageTraditionalChinese,
		"zh_TW.UTF-8":     LanguageTraditionalChinese,
		"zh_TW.Big5":      LanguageTraditionalChinese,
		"zh-TW":           LanguageTraditionalChinese,
		"zh-Hant":         LanguageTraditionalChinese,
		"zh-Hant-TW":      LanguageTraditionalChinese,
		"zh_HK":           LanguageTraditionalChinese,
		"zh_HK.UTF-8":     LanguageTraditionalChinese,
		"zh_MO":           LanguageTraditionalChinese,
		"en":              LanguageEnglish,
		"en_US":           LanguageEnglish,
		"en_US.UTF-8":     LanguageEnglish,
		"en-GB":           LanguageEnglish,
		"en_IE.UTF-8@eur": LanguageEnglish,
		"ja":              LanguageJapanese,
		"ja_JP":           LanguageJapanese,
		"ja_JP.UTF-8":     LanguageJapanese,
		"ja-JP":           LanguageJapanese,
		"ko":              LanguageKorean,
		"ko_KR":           LanguageKorean,
		"ko_KR.UTF-8":     LanguageKorean,
		"ko-KR":           LanguageKorean,
		"C":               LanguageEnglish,
		"C.UTF-8":         LanguageEnglish,
		"POSIX":           LanguageEnglish,
		"":                LanguageEnglish,
		"   ":             LanguageEnglish,
		"fr_FR":           LanguageEnglish,
		"fr_FR.UTF-8":     LanguageEnglish,
		"de_DE":           LanguageEnglish,
		"invalid":         LanguageEnglish,
	}
	for input, want := range cases {
		if got := ResolveLanguage(input); got != want {
			t.Errorf("ResolveLanguage(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCurrentLanguagePrecedence(t *testing.T) {
	clearLocaleEnv := func(t *testing.T) {
		t.Helper()
		for _, k := range []string{"LID_AWAKE_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
			t.Setenv(k, "")
		}
	}

	t.Run("all_empty_falls_back_to_english", func(t *testing.T) {
		clearLocaleEnv(t)
		if got := CurrentLanguage(); got != LanguageEnglish {
			t.Fatalf("got %q, want %q", got, LanguageEnglish)
		}
	})

	t.Run("LANG_used_when_others_empty", func(t *testing.T) {
		clearLocaleEnv(t)
		t.Setenv("LANG", "ja_JP.UTF-8")
		if got := CurrentLanguage(); got != LanguageJapanese {
			t.Fatalf("got %q, want %q", got, LanguageJapanese)
		}
	})

	t.Run("LC_MESSAGES_overrides_LANG", func(t *testing.T) {
		clearLocaleEnv(t)
		t.Setenv("LANG", "ja_JP.UTF-8")
		t.Setenv("LC_MESSAGES", "ko_KR.UTF-8")
		if got := CurrentLanguage(); got != LanguageKorean {
			t.Fatalf("got %q, want %q", got, LanguageKorean)
		}
	})

	t.Run("LC_ALL_overrides_LC_MESSAGES_and_LANG", func(t *testing.T) {
		clearLocaleEnv(t)
		t.Setenv("LANG", "ja_JP.UTF-8")
		t.Setenv("LC_MESSAGES", "ko_KR.UTF-8")
		t.Setenv("LC_ALL", "zh_TW.UTF-8")
		if got := CurrentLanguage(); got != LanguageTraditionalChinese {
			t.Fatalf("got %q, want %q", got, LanguageTraditionalChinese)
		}
	})

	t.Run("LC_ALL_C_overrides_LANG_to_english", func(t *testing.T) {
		clearLocaleEnv(t)
		t.Setenv("LANG", "zh_CN.UTF-8")
		t.Setenv("LC_ALL", "C")
		if got := CurrentLanguage(); got != LanguageEnglish {
			t.Fatalf("got %q, want %q", got, LanguageEnglish)
		}
	})

	t.Run("LID_AWAKE_LANG_overrides_all_including_unsupported_fallback", func(t *testing.T) {
		clearLocaleEnv(t)
		t.Setenv("LC_ALL", "zh_CN.UTF-8")
		t.Setenv("LID_AWAKE_LANG", "ko")
		if got := CurrentLanguage(); got != LanguageKorean {
			t.Fatalf("got %q, want %q", got, LanguageKorean)
		}
		t.Setenv("LID_AWAKE_LANG", "fr_FR")
		if got := CurrentLanguage(); got != LanguageEnglish {
			t.Fatalf("unsupported LID_AWAKE_LANG got %q, want %q", got, LanguageEnglish)
		}
	})

	t.Run("whitespace_override_ignored", func(t *testing.T) {
		clearLocaleEnv(t)
		t.Setenv("LID_AWAKE_LANG", "   ")
		t.Setenv("LANG", "zh_CN.UTF-8")
		if got := CurrentLanguage(); got != LanguageSimplifiedChinese {
			t.Fatalf("got %q, want %q", got, LanguageSimplifiedChinese)
		}
	})
}

func TestCatalogCompletenessAndFormatVerbParity(t *testing.T) {
	verbRe := regexp.MustCompile(`%(?:\[\d+\])?[+#\-0 ]*[0-9.*]*[bcdeEfFgGoOpqstTxUvX%]`)
	extractVerbs := func(s string) []string {
		matches := verbRe.FindAllString(s, -1)
		out := make([]string, 0, len(matches))
		for _, m := range matches {
			if m == "%%" {
				continue
			}
			// Keep final verb letter (e.g. s, d, q, v, t) for signature parity.
			out = append(out, m[len(m)-1:])
		}
		return out
	}

	base := reflect.ValueOf(*catalogFor(LanguageSimplifiedChinese))
	baseType := base.Type()

	for _, lang := range SupportedLanguages {
		cat := catalogFor(lang)
		if cat == nil {
			t.Fatalf("nil catalog for %s", lang)
		}
		v := reflect.ValueOf(*cat)
		for i := 0; i < v.NumField(); i++ {
			name := baseType.Field(i).Name
			val := v.Field(i).String()
			if strings.TrimSpace(val) == "" {
				t.Errorf("catalog[%s].%s is empty", lang, name)
			}
			if !utf8.ValidString(val) {
				t.Errorf("catalog[%s].%s contains invalid UTF-8", lang, name)
			}
			if strings.Contains(val, `\n`) {
				t.Errorf("catalog[%s].%s contains literal backslash-n: %q", lang, name, val)
			}

			baseVerbs := extractVerbs(base.Field(i).String())
			gotVerbs := extractVerbs(val)
			if len(baseVerbs) != len(gotVerbs) {
				t.Errorf("catalog[%s].%s verb count mismatch: got %v, base %v", lang, name, gotVerbs, baseVerbs)
			}
		}
	}
}

func TestAllCommandsHelpAcrossAllLanguages(t *testing.T) {
	cmds := []string{"enable", "disable", "run", "lease", "status", "config", "install", "uninstall", "completion", "version", "upgrade", "update", "daemon", "reset"}
	langMarkers := map[Language]struct {
		rootMust    []string
		enableMust  []string
		runMust     []string
		forbidden   string
		exampleWord string
	}{
		LanguageSimplifiedChinese: {
			rootMust:    []string{"可用命令:", "--for 不传 = 一直生效直到 disable", "run 不能带 --for", "温度护栏：热压力达到 trapping 及以上"},
			enableMust:  []string{"插电和电池供电都生效", "--for 不传 = 一直生效直到 disable", "run 不能带 --for", "温度护栏"},
			runMust:     []string{"不修改 ~/.lid-awake/state.json", "run 不能带 --for", "温度护栏"},
			forbidden:   "不含温度保护",
			exampleWord: "示例:",
		},
		LanguageTraditionalChinese: {
			rootMust:    []string{"可用命令:", "--for 不傳 = 一直生效直到 disable", "run 不能帶 --for", "溫度護欄：熱壓力達到 trapping 及以上"},
			enableMust:  []string{"插電和電池供電都生效", "--for 不傳 = 一直生效直到 disable", "run 不能帶 --for", "溫度護欄"},
			runMust:     []string{"不修改 ~/.lid-awake/state.json", "run 不能帶 --for", "溫度護欄"},
			forbidden:   "不含溫度保護",
			exampleWord: "範例:",
		},
		LanguageEnglish: {
			rootMust:    []string{"Commands:", "Omitting --for stays active indefinitely until disable", "run cannot take --for", "Thermal guardrail: when thermal pressure reaches trapping or above"},
			enableMust:  []string{"Active on both AC and battery power", "Omitting --for stays active indefinitely until disable", "run cannot take --for", "Thermal guardrail"},
			runMust:     []string{"never modifies persistent policy in ~/.lid-awake/state.json", "run cannot take --for", "thermal guardrail"},
			forbidden:   "Temperature protection is not included",
			exampleWord: "Examples:",
		},
		LanguageJapanese: {
			rootMust:    []string{"利用可能なコマンド:", "--for を省略すると disable するまで継続して有効", "run には --for を指定できません", "温度ガードレール: 熱負荷が trapping 以上"},
			enableMust:  []string{"AC 電源・バッテリー駆動の両方で有効", "--for を省略すると disable するまで継続して有効", "run には --for を指定できません", "温度ガードレール"},
			runMust:     []string{"~/.lid-awake/state.json", "run には --for を指定できません", "温度ガードレール"},
			forbidden:   "温度保護は含まれていません",
			exampleWord: "例:",
		},
		LanguageKorean: {
			rootMust:    []string{"사용 가능한 명령:", "--for 를 생략하면 disable 할 때까지 계속 유지", "run 에는 --for 를 사용할 수 없습니다", "온도 가드레일: 발열 압력이 trapping 이상"},
			enableMust:  []string{"AC 전원과 배터리 구동 모두에서 적용", "--for 를 생략하면 disable 할 때까지 계속 유지", "run 에는 --for 를 사용할 수 없습니다", "온도 가드레일"},
			runMust:     []string{"~/.lid-awake/state.json", "run 에는 --for 를 사용할 수 없습니다", "온도 가드레일"},
			forbidden:   "온도 보호 기능이 포함되어 있지 않습니다",
			exampleWord: "예시:",
		},
	}

	app := &App{}
	for _, lang := range SupportedLanguages {
		t.Run(string(lang), func(t *testing.T) {
			t.Setenv("LID_AWAKE_LANG", string(lang))
			markers := langMarkers[lang]

			c0, out0, _ := runCLI(app)
			c1, out1, _ := runCLI(app, "help")
			c2, out2, _ := runCLI(app, "--help")
			c3, out3, _ := runCLI(app, "-h")
			if c0 != ExitOK || c1 != ExitOK || c2 != ExitOK || c3 != ExitOK {
				t.Fatalf("root help exit codes = %d %d %d %d", c0, c1, c2, c3)
			}
			if out0 != out1 || out1 != out2 || out2 != out3 {
				t.Fatalf("root help variants differ for %s", lang)
			}
			if !utf8.ValidString(out0) || strings.Contains(out0, `\n`) {
				t.Fatalf("malformed root help for %s", lang)
			}
			for _, want := range markers.rootMust {
				if !strings.Contains(out0, want) {
					t.Errorf("[%s] root help missing %q", lang, want)
				}
			}
			if strings.Contains(out0, markers.forbidden) {
				t.Errorf("[%s] root help must not contain obsolete %q", lang, markers.forbidden)
			}

			for _, cmd := range cmds {
				ch, outH, _ := runCLI(app, "help", cmd)
				cf, outF, _ := runCLI(app, cmd, "--help")
				cs, outS, _ := runCLI(app, cmd, "-h")
				if ch != ExitOK || cf != ExitOK || cs != ExitOK {
					t.Fatalf("[%s] %s help exit codes = %d %d %d", lang, cmd, ch, cf, cs)
				}
				if outH != outF || outF != outS {
					t.Fatalf("[%s] %s help mismatch between help/%s --help/-h", lang, cmd, cmd)
				}
				if !utf8.ValidString(outH) || strings.TrimSpace(outH) == "" {
					t.Fatalf("[%s] %s help empty or invalid UTF-8", lang, cmd)
				}
				if !strings.Contains(outH, markers.exampleWord) {
					t.Errorf("[%s] %s help missing example heading %q", lang, cmd, markers.exampleWord)
				}
				if strings.Contains(outH, markers.forbidden) {
					t.Errorf("[%s] %s help must not contain obsolete %q", lang, cmd, markers.forbidden)
				}
			}

			_, enHelp, _ := runCLI(app, "enable", "--help")
			for _, want := range markers.enableMust {
				if !strings.Contains(enHelp, want) {
					t.Errorf("[%s] enable --help missing %q", lang, want)
				}
			}

			_, rHelp, _ := runCLI(app, "run", "--help")
			for _, want := range markers.runMust {
				if !strings.Contains(rHelp, want) {
					t.Errorf("[%s] run --help missing %q", lang, want)
				}
			}

			_, stHelp, _ := runCLI(app, "status", "--help")
			if !strings.Contains(stHelp, "--verbose") || !strings.Contains(stHelp, "--json") {
				t.Errorf("[%s] status --help missing --verbose or --json", lang)
			}

			_, cfgHelp, _ := runCLI(app, "config", "--help")
			if !strings.Contains(cfgHelp, "thermal-guardrail") {
				t.Errorf("[%s] config --help missing thermal-guardrail", lang)
			}
		})
	}
}

func TestLocalizedStatusFullParityAcrossAllLanguages(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	exp := now.Add(95 * time.Minute)
	triggered := now.Add(-5 * time.Minute)
	extFalse := false
	extTrue := true
	curDisp := 1
	childPID := 22222
	logPath := "/Users/alice/.lid-awake/logs/run-lease-2.log"
	onBatt := core.OnBattery
	dsZero := 0
	lockOff := false
	dispErr := "pmset error"
	fallbackWarn := "screen lock is off"
	outcomeLocked := core.LockOutcomeLocked
	outcomeFallback := core.LockOutcomeFallbackLocked
	outcomeFailed := core.LockOutcomeFailed
	outcomeNoUser := core.LockOutcomeSkippedNoConsoleUser
	outcomeCooldown := core.LockOutcomeSkippedCooldown

	reasonDaemon := core.ReasonDaemonStopped
	reasonThermal := core.ReasonThermal
	reasonBatt := core.ReasonOnBattery
	reasonLow := core.ReasonLowBattery
	reasonExp := core.ReasonExpired
	reasonDrift := core.ReasonConfigDrift

	reports := []struct {
		name   string
		report core.StatusReport
	}{
		{
			name: "active_with_policy_leases_drift_and_display",
			report: core.StatusReport{
				SchemaVersion:       1,
				WillSleepOnLidClose: false,
				Effective: core.EffectiveStatus{
					Awake:         true,
					DriftDetected: true,
					DisplaySleep: core.EffectiveDisplaySleep{
						Managed:       true,
						TargetMinutes: 1,
						State:         core.DisplaySleepActive,
						DriftDetected: true,
					},
					LockOnLidClose: core.EffectiveLockOnLidClose{
						State:           core.LockStateArmed,
						LastTriggeredAt: &triggered,
						LastOutcome:     &outcomeLocked,
					},
				},
				Desired: core.DesiredStatus{
					Enabled:        true,
					On:             core.OnAC,
					MinBattery:     20,
					ResumeBattery:  25,
					DisplaySleep:   1,
					LockOnLidClose: true,
					ExpiresAt:      &exp,
					ActiveLeases: []core.Lease{
						{
							ID:        "lease-2",
							PID:       22220,
							ChildPID:  &childPID,
							Command:   "make -j8",
							Detached:  true,
							LogPath:   &logPath,
							StartedAt: now,
							Policy: core.LeasePolicy{
								On:             &onBatt,
								DisplaySleep:   &dsZero,
								LockOnLidClose: &lockOff,
							},
						},
					},
				},
				Actual: core.ActualStatus{
					DaemonRunning:        true,
					StateLoaded:          false,
					SleepDisabled:        true,
					DisplaySleepMinutes:  &curDisp,
					OriginalDisplaySleep: &core.DisplaySleepProfile{AC: 10, Battery: 5},
					PowerSource:          core.PowerAC,
					BatteryPercent:       92,
					LidState:             core.LidClosed,
					ExternalDisplay:      &extFalse,
					ScreenLockPolicy:     core.ScreenLockPolicy{Mode: core.ScreenLockImmediate},
				},
			},
		},
		{
			name: "low_battery_and_warnings",
			report: core.StatusReport{
				SchemaVersion:       1,
				WillSleepOnLidClose: true,
				Effective: core.EffectiveStatus{
					Awake:         false,
					Reason:        &reasonLow,
					DriftDetected: true,
					DisplaySleep: core.EffectiveDisplaySleep{
						TargetMinutes: 1,
						State:         core.DisplaySleepError,
						LastError:     &dispErr,
					},
					LockOnLidClose: core.EffectiveLockOnLidClose{
						State:           core.LockStateArmed,
						FallbackWarning: &fallbackWarn,
						LastOutcome:     &outcomeFailed,
						LastError:       &dispErr,
					},
				},
				Desired: core.DesiredStatus{
					Enabled:        true,
					On:             core.OnBattery,
					MinBattery:     20,
					ResumeBattery:  25,
					DisplaySleep:   1,
					LockOnLidClose: true,
				},
				Actual: core.ActualStatus{
					DaemonRunning:    true,
					StateLoaded:      true,
					PowerSource:      core.PowerBattery,
					BatteryPercent:   18,
					LidState:         core.LidOpen,
					ExternalDisplay:  &extTrue,
					ScreenLockPolicy: core.ScreenLockPolicy{Mode: core.ScreenLockDelay, DelaySeconds: 60},
				},
				Guardrails: core.GuardrailsStatus{LowBatteryPaused: true},
			},
		},
		{
			name: "all_reasons_and_lock_outcomes",
			report: core.StatusReport{
				SchemaVersion:       1,
				WillSleepOnLidClose: true,
				Effective: core.EffectiveStatus{
					Awake:  false,
					Reason: &reasonBatt,
					DisplaySleep: core.EffectiveDisplaySleep{
						TargetMinutes: 1,
						State:         core.DisplaySleepSkippedExternal,
					},
					LockOnLidClose: core.EffectiveLockOnLidClose{
						State:           core.LockStateArmed,
						LastTriggeredAt: &triggered,
						LastOutcome:     &outcomeFallback,
					},
				},
				Desired: core.DesiredStatus{Enabled: false, On: core.OnAC, MinBattery: 20, ResumeBattery: 25},
				Actual: core.ActualStatus{
					DaemonRunning:    true,
					StateLoaded:      true,
					PowerSource:      core.PowerBattery,
					BatteryPercent:   68,
					LidState:         core.LidOpen,
					ScreenLockPolicy: core.ScreenLockPolicy{Mode: core.ScreenLockOff},
				},
			},
		},
	}

	// Extra reason variants to verify every branch renders cleanly with zero %! formatting errors.
	extraReasons := []*core.Reason{&reasonDaemon, &reasonThermal, &reasonExp, &reasonDrift}
	extraOutcomes := []*core.LockOutcome{&outcomeNoUser, &outcomeCooldown}

	for _, lang := range SupportedLanguages {
		t.Run(string(lang), func(t *testing.T) {
			for _, tc := range reports {
				concise := FormatStatusTextFor(tc.report, now, lang)
				verbose := FormatStatusTextVerboseFor(tc.report, now, lang)
				for modeName, out := range map[string]string{"concise": concise, "verbose": verbose} {
					if strings.TrimSpace(out) == "" || !utf8.ValidString(out) {
						t.Fatalf("[%s/%s/%s] empty or invalid UTF-8 output", lang, tc.name, modeName)
					}
					if strings.Contains(out, `\n`) || strings.Contains(out, "%!") {
						t.Fatalf("[%s/%s/%s] formatting defect in status output:\n%s", lang, tc.name, modeName, out)
					}
					if !strings.Contains(out, "92%") && tc.name == "active_with_policy_leases_drift_and_display" {
						t.Fatalf("[%s/%s/%s] missing battery detail:\n%s", lang, tc.name, modeName, out)
					}
					if tc.name == "active_with_policy_leases_drift_and_display" {
						if modeName == "concise" {
							assertNoParens(t, string(lang)+"/"+tc.name+"/concise", out)
							m := catalogFor(lang)
							for _, must := range []string{"lease-2", m.LeasePowerBattery} {
								if !strings.Contains(out, must) {
									t.Errorf("[%s/%s/%s] missing %q in:\n%s", lang, tc.name, modeName, must, out)
								}
							}
						} else {
							for _, must := range []string{"lease-2", "--on battery, --display-sleep 0, --lock-on-lid-close off", "lid-awake lease stop lease-2", "config-drift"} {
								if !strings.Contains(out, must) {
									t.Errorf("[%s/%s/%s] missing %q in:\n%s", lang, tc.name, modeName, must, out)
								}
							}
						}
					}
					if tc.name == "low_battery_and_warnings" {
						if modeName == "concise" {
							if !strings.Contains(out, "18%") {
								t.Errorf("[%s/%s/%s] missing low-battery percent in:\n%s", lang, tc.name, modeName, out)
							}
							assertNoParens(t, string(lang)+"/"+tc.name+"/concise", out)
						} else if !strings.Contains(out, "low-battery") || !strings.Contains(out, "18%") {
							t.Errorf("[%s/%s/%s] missing low-battery details:\n%s", lang, tc.name, modeName, out)
						}
					}
				}
				if tc.name == "low_battery_and_warnings" {
					warnings := StatusWarningsFor(tc.report, lang)
					if len(warnings) < 5 {
						t.Errorf("[%s/%s] expected >=5 warnings, got %d: %v", lang, tc.name, len(warnings), warnings)
					}
					for _, w := range warnings {
						if strings.Contains(w, "%!") || strings.Contains(w, `\n`) {
							t.Errorf("[%s/%s] malformed warning: %q", lang, tc.name, w)
						}
					}
				}
			}

			for _, r := range extraReasons {
				rep := reports[1].report
				rep.Effective.Reason = r
				concise := FormatStatusTextFor(rep, now, lang)
				verbose := FormatStatusTextVerboseFor(rep, now, lang)
				if strings.Contains(concise, "%!") || strings.Contains(concise, `\n`) {
					t.Errorf("[%s] reason %s concise formatting issue:\n%s", lang, *r, concise)
				}
				assertNoParens(t, string(lang)+"/reason_"+string(*r), concise)
				if strings.Contains(verbose, "%!") || strings.Contains(verbose, `\n`) || !strings.Contains(verbose, string(*r)) {
					t.Errorf("[%s] reason %s verbose formatting issue:\n%s", lang, *r, verbose)
				}
			}
			for _, o := range extraOutcomes {
				rep := reports[0].report
				rep.Effective.LockOnLidClose.LastOutcome = o
				for _, out := range []string{FormatStatusTextFor(rep, now, lang), FormatStatusTextVerboseFor(rep, now, lang)} {
					if strings.Contains(out, "%!") || strings.Contains(out, `\n`) {
						t.Errorf("[%s] outcome %s formatting issue:\n%s", lang, *o, out)
					}
				}
			}

			// Thermal guardrail branches: normal states hidden in concise mode (shown in --verbose);
			// triggered/locked, degraded (unknown), and high pressure (trapping) shown in both.
			thermalCases := []struct {
				name                  string
				daemonRunning         bool
				guardrailMode         core.ThermalGuardrailMode
				pressure              core.ThermalPressure
				active                bool
				wantInConcise         bool
				wantVerboseSubstrings []string
				wantConciseSubstrings []string
				wantWarnCount         int
			}{
				{
					name:                  "thermal_trapping_locked",
					daemonRunning:         true,
					guardrailMode:         core.ThermalGuardrailOn,
					pressure:              core.ThermalTrapping,
					active:                true,
					wantInConcise:         true,
					wantVerboseSubstrings: []string{"thermal", "trapping", "lid-awake enable"},
					wantConciseSubstrings: []string{"lid-awake enable"},
					wantWarnCount:         1,
				},
				{
					name:                  "thermal_cooled_locked",
					daemonRunning:         true,
					guardrailMode:         core.ThermalGuardrailOn,
					pressure:              core.ThermalNominal,
					active:                true,
					wantInConcise:         true,
					wantVerboseSubstrings: []string{"thermal", "nominal", "lid-awake enable"},
					wantConciseSubstrings: []string{"lid-awake enable"},
					wantWarnCount:         1,
				},
				{
					name:                  "thermal_heavy_silent_on",
					daemonRunning:         true,
					guardrailMode:         core.ThermalGuardrailOn,
					pressure:              core.ThermalHeavy,
					active:                false,
					wantInConcise:         false,
					wantVerboseSubstrings: []string{"heavy", "trapping"},
					wantWarnCount:         0,
				},
				{
					name:                  "thermal_unknown_degraded",
					daemonRunning:         true,
					guardrailMode:         core.ThermalGuardrailOn,
					pressure:              core.ThermalUnknown,
					active:                false,
					wantInConcise:         true,
					wantVerboseSubstrings: []string{"unknown", "trapping"},
					wantWarnCount:         1,
				},
				{
					name:                  "thermal_daemon_stopped",
					daemonRunning:         false,
					guardrailMode:         core.ThermalGuardrailOn,
					pressure:              core.ThermalModerate,
					active:                false,
					wantInConcise:         false,
					wantVerboseSubstrings: []string{"moderate"},
					wantWarnCount:         0,
				},
				{
					name:                  "thermal_daemon_stopped_unknown",
					daemonRunning:         false,
					guardrailMode:         core.ThermalGuardrailOn,
					pressure:              core.ThermalUnknown,
					active:                false,
					wantInConcise:         true,
					wantVerboseSubstrings: []string{"unknown"},
					wantWarnCount:         0,
				},
				{
					name:                  "thermal_off_nominal",
					daemonRunning:         true,
					guardrailMode:         core.ThermalGuardrailOff,
					pressure:              core.ThermalNominal,
					active:                false,
					wantInConcise:         false,
					wantVerboseSubstrings: []string{"nominal"},
					wantWarnCount:         0,
				},
				{
					name:                  "thermal_off_trapping_silent",
					daemonRunning:         true,
					guardrailMode:         core.ThermalGuardrailOff,
					pressure:              core.ThermalTrapping,
					active:                false,
					wantInConcise:         true,
					wantVerboseSubstrings: []string{"trapping"},
					wantWarnCount:         0,
				},
				{
					name:                  "thermal_off_unknown_silent",
					daemonRunning:         true,
					guardrailMode:         core.ThermalGuardrailOff,
					pressure:              core.ThermalUnknown,
					active:                false,
					wantInConcise:         true,
					wantVerboseSubstrings: []string{"unknown"},
					wantWarnCount:         0,
				},
			}
			for _, tc := range thermalCases {
				rep := core.StatusReport{
					SchemaVersion:       1,
					WillSleepOnLidClose: tc.active || !tc.daemonRunning,
					Effective: core.EffectiveStatus{
						Awake: !tc.active && tc.daemonRunning,
					},
					Desired: core.DesiredStatus{
						ThermalGuardrail: tc.guardrailMode,
					},
					Actual: core.ActualStatus{
						DaemonRunning:   tc.daemonRunning,
						StateLoaded:     true,
						PowerSource:     core.PowerAC,
						BatteryPercent:  90,
						LidState:        core.LidOpen,
						ThermalPressure: tc.pressure,
					},
					Guardrails: core.GuardrailsStatus{
						Thermal: core.ThermalGuardrailState{
							Supported: true,
							Enabled:   tc.guardrailMode.IsEnabled(),
							Active:    tc.active,
							Pressure:  tc.pressure,
						},
					},
				}
				if tc.active {
					rep.Effective.Reason = &reasonThermal
				}
				concise := FormatStatusTextFor(rep, now, lang)
				verbose := FormatStatusTextVerboseFor(rep, now, lang)
				for modeName, out := range map[string]string{"concise": concise, "verbose": verbose} {
					if strings.Contains(out, "%!") || strings.Contains(out, `\n`) || !utf8.ValidString(out) {
						t.Errorf("[%s/%s/%s] malformed thermal status:\n%s", lang, tc.name, modeName, out)
					}
				}
				for _, sub := range tc.wantVerboseSubstrings {
					if !strings.Contains(verbose, sub) {
						t.Errorf("[%s/%s/verbose] missing %q in:\n%s", lang, tc.name, sub, verbose)
					}
					if !tc.wantInConcise && strings.Contains(concise, sub) {
						t.Errorf("[%s/%s/concise] should omit %q in:\n%s", lang, tc.name, sub, concise)
					}
				}
				for _, sub := range tc.wantConciseSubstrings {
					if !strings.Contains(concise, sub) {
						t.Errorf("[%s/%s/concise] missing %q in:\n%s", lang, tc.name, sub, concise)
					}
				}
				assertNoParens(t, string(lang)+"/"+tc.name+"/concise_full", concise)
				if tc.wantInConcise {
					conciseLine := formatThermalConciseLineFor(rep, catalogFor(lang))
					if !strings.Contains(concise, conciseLine) {
						t.Errorf("[%s/%s/concise] missing concise thermal line %q in:\n%s", lang, tc.name, conciseLine, concise)
					}
				}
				warns := StatusWarningsFor(rep, lang)
				if len(warns) != tc.wantWarnCount {
					t.Errorf("[%s/%s] warning count = %d, want %d (%v)", lang, tc.name, len(warns), tc.wantWarnCount, warns)
				}
				for _, w := range warns {
					if strings.Contains(w, "%!") || strings.Contains(w, `\n`) || !utf8.ValidString(w) {
						t.Errorf("[%s/%s] malformed thermal warning: %q", lang, tc.name, w)
					}
				}
			}
		})
	}
}

func TestCLIEndToEndLocalizationContractsAndPrivacy(t *testing.T) {
	sock, pwr, prb, statePath := startTestDaemon(t, core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  85,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	app := &App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}

	// Capture baseline JSON outputs under English to verify strict locale-invariance.
	t.Setenv("LID_AWAKE_LANG", "en")
	if code, _, stderr := runCLI(app, "enable"); code != ExitOK {
		t.Fatalf("enable failed: code=%d stderr=%q", code, stderr)
	}
	baseStatusCode, baseStatusJSON, baseStatusErr := runCLI(app, "status", "--json")
	if baseStatusCode != ExitOK || baseStatusErr != "" {
		t.Fatalf("baseline status --json: code=%d stderr=%q", baseStatusCode, baseStatusErr)
	}
	baseLeaseCode, baseLeaseJSON, baseLeaseErr := runCLI(app, "lease", "list", "--json")
	if baseLeaseCode != ExitOK || baseLeaseErr != "" {
		t.Fatalf("baseline lease list --json: code=%d stderr=%q", baseLeaseCode, baseLeaseErr)
	}

	// Verify exact 6 top-level keys on status --json.
	var top map[string]any
	if err := json.Unmarshal([]byte(baseStatusJSON), &top); err != nil || len(top) != 6 {
		t.Fatalf("status --json must keep 6 top-level keys: err=%v len=%d", err, len(top))
	}

	expectedMarkers := map[Language]struct {
		statusPrefix  string
		unknownErr    string
		runForErr     string
		leaseNotFound string
		daemonStopped string
		brewErr       string
		configGetUnit string
		leaseEmpty    string
	}{
		LanguageSimplifiedChinese: {
			statusPrefix:  "合盖后：不会睡眠",
			unknownErr:    "参数错误：未知命令",
			runForErr:     "run 不支持 --for",
			leaseNotFound: "未找到活跃租约",
			daemonStopped: "后台服务未运行",
			brewErr:       "通过 Homebrew 安装",
			configGetUnit: "分钟",
			leaseEmpty:    "当前无活跃保活租约",
		},
		LanguageTraditionalChinese: {
			statusPrefix:  "合蓋後：不會睡眠",
			unknownErr:    "參數錯誤：未知命令",
			runForErr:     "run 不支援 --for",
			leaseNotFound: "找不到活躍租約",
			daemonStopped: "背景服務未執行",
			brewErr:       "透過 Homebrew 安裝",
			configGetUnit: "分鐘",
			leaseEmpty:    "目前無活躍保活租約",
		},
		LanguageEnglish: {
			statusPrefix:  "Lid close: will not sleep",
			unknownErr:    "Invalid argument: unknown command",
			runForErr:     "run does not support --for",
			leaseNotFound: "Active lease lease-404 not found",
			daemonStopped: "Background daemon is not running",
			brewErr:       "Detected Homebrew installation",
			configGetUnit: "min",
			leaseEmpty:    "No active keep-awake leases.",
		},
		LanguageJapanese: {
			statusPrefix:  "蓋を閉じた場合: スリープしません",
			unknownErr:    "引数エラー: 不明なコマンド",
			runForErr:     "run は --for に対応していません",
			leaseNotFound: "アクティブなリース lease-404 が見つかりません",
			daemonStopped: "バックグラウンドサービスが起動していません",
			brewErr:       "Homebrew 経由でインストールされた",
			configGetUnit: "分",
			leaseEmpty:    "現在アクティブなスリープ防止リースはありません。",
		},
		LanguageKorean: {
			statusPrefix:  "덮개를 닫으면: 잠들지 않음",
			unknownErr:    "인수 오류: 알 수 없는 명령",
			runForErr:     "run 은 --for 를 지원하지 않습니다",
			leaseNotFound: "활성 리스 lease-404 을(를) 찾을 수 없습니다",
			daemonStopped: "백그라운드 서비스가 실행 중이 아닙니다",
			brewErr:       "Homebrew로 설치된 lid-awake 가 감지되었습니다",
			configGetUnit: "분",
			leaseEmpty:    "현재 활성 유지 리스가 없습니다.",
		},
	}

	stoppedApp := &App{SocketPath: filepath.Join(t.TempDir(), "missing.sock"), Power: pwr, Probe: prb, Clock: realClock{}}

	for _, lang := range SupportedLanguages {
		t.Run(string(lang), func(t *testing.T) {
			t.Setenv("LID_AWAKE_LANG", string(lang))
			want := expectedMarkers[lang]

			// 1. `status` text localized, `status --json` strictly unchanged with empty stderr.
			code, stText, stErr := runCLI(app, "status")
			if code != ExitOK || stErr != "" || !strings.HasPrefix(stText, want.statusPrefix) {
				t.Fatalf("[%s] status text: code=%d err=%q out:\n%s", lang, code, stErr, stText)
			}
			code, stJSON, stJSONErr := runCLI(app, "status", "--json")
			if code != ExitOK || stJSONErr != "" || stJSON != baseStatusJSON {
				t.Fatalf("[%s] status --json changed across locales: code=%d err=%q", lang, code, stJSONErr)
			}

			// 2. `lease list` localized, `lease list --json` unchanged.
			code, llText, llErr := runCLI(app, "lease", "list")
			if code != ExitOK || llErr != "" || !strings.Contains(llText, want.leaseEmpty) {
				t.Fatalf("[%s] lease list: code=%d err=%q out=%q", lang, code, llErr, llText)
			}
			code, llJSON, llJSONErr := runCLI(app, "lease", "list", "--json")
			if code != ExitOK || llJSONErr != "" || llJSON != baseLeaseJSON {
				t.Fatalf("[%s] lease list --json changed across locales: code=%d err=%q", lang, code, llJSONErr)
			}

			// 3. `config get` localized while preserving key names, and `config set thermal-guardrail` localized across all 5 languages.
			code, cfgOut, cfgErr := runCLI(app, "config", "get")
			if code != ExitOK || cfgErr != "" || !strings.Contains(cfgOut, "display_sleep:") || !strings.Contains(cfgOut, "thermal_guardrail:") || !strings.Contains(cfgOut, want.configGetUnit) {
				t.Fatalf("[%s] config get: code=%d err=%q out=%q", lang, code, cfgErr, cfgOut)
			}
			if code, _, stderr := runCLI(app, "config", "set", "thermal-guardrail", "true"); code != ExitInvalidArg || !strings.Contains(stderr, "thermal-guardrail") || strings.Contains(stderr, `\n`) {
				t.Fatalf("[%s] config set thermal-guardrail true: code=%d stderr=%q", lang, code, stderr)
			}
			if code, out, stderr := runCLI(app, "config", "set", "thermal-guardrail", "off"); code != ExitOK || stderr != "" || !strings.Contains(out, "thermal-guardrail") || strings.Contains(out, `\n`) {
				t.Fatalf("[%s] config set thermal-guardrail off: code=%d out=%q stderr=%q", lang, code, out, stderr)
			}
			if code, out, stderr := runCLI(app, "config", "set", "thermal-guardrail", "on"); code != ExitOK || stderr != "" || !strings.Contains(out, "thermal-guardrail") || strings.Contains(out, `\n`) {
				t.Fatalf("[%s] config set thermal-guardrail on: code=%d out=%q stderr=%q", lang, code, out, stderr)
			}
			// 3b. `enable` success output includes localized default thermal guardrail rule hint (trapping + config set off).
			if code, out, stderr := runCLI(app, "enable"); code != ExitOK || stderr != "" || !strings.Contains(out, "trapping") || !strings.Contains(out, "lid-awake config set thermal-guardrail off") || strings.Contains(out, `\n`) {
				t.Fatalf("[%s] enable thermal hint: code=%d out=%q stderr=%q", lang, code, out, stderr)
			}

			// 4. Error paths preserve exit codes and localize messages.
			if code, _, stderr := runCLI(app, "no-such-cmd"); code != ExitInvalidArg || !strings.Contains(stderr, want.unknownErr) {
				t.Fatalf("[%s] unknown cmd: code=%d stderr=%q", lang, code, stderr)
			}
			if code, _, stderr := runCLI(app, "run", "--for", "1h", "--", "echo", "hi"); code != ExitInvalidArg || !strings.Contains(stderr, want.runForErr) {
				t.Fatalf("[%s] run --for: code=%d stderr=%q", lang, code, stderr)
			}
			if code, _, stderr := runCLI(app, "lease", "stop", "lease-404"); code != ExitRuntime || !strings.Contains(stderr, want.leaseNotFound) {
				t.Fatalf("[%s] lease stop not_found: code=%d stderr=%q", lang, code, stderr)
			}
			if code, _, stderr := runCLI(stoppedApp, "enable"); code != ExitEnvOrPerm || !strings.Contains(stderr, want.daemonStopped) {
				t.Fatalf("[%s] daemon stopped: code=%d stderr=%q", lang, code, stderr)
			}

			// 5. Homebrew upgrade error localized and preserves exit code 3.
			brewApp := &App{
				UpgradeDeps: &UpgradeDeps{
					Replacer:       &cliMockReplacer{resolved: "/opt/homebrew/Cellar/lid-awake/0.1.4/bin/lid-awake"},
					CurrentVersion: "v0.1.4",
					ExecutablePath: "/opt/homebrew/bin/lid-awake",
					GOOS:           "darwin",
					GOARCH:         "arm64",
				},
			}
			if code, _, stderr := runCLI(brewApp, "upgrade"); code != ExitEnvOrPerm || !strings.Contains(stderr, want.brewErr) || !strings.Contains(stderr, "brew upgrade lid-awake") {
				t.Fatalf("[%s] homebrew upgrade: code=%d stderr=%q", lang, code, stderr)
			}
		})
	}

	// 6. Privacy check: state.json persists user config thermal_guardrail ("on")
	// and must NEVER persist locale, env vars, or runtime thermal telemetry/lock state.
	stateBytes, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state.json: %v", err)
	}
	stateStr := string(stateBytes)
	if !strings.Contains(stateStr, `"thermal_guardrail": "on"`) {
		t.Fatalf("state.json must persist default thermal_guardrail=on:\n%s", stateStr)
	}
	for _, forbidden := range []string{"LID_AWAKE_LANG", "LC_ALL", "LC_MESSAGES", "zh-Hans", "zh-Hant", "ja_JP", "ko_KR", "lang", "locale", "thermal_locked", "thermal_pressure", "thermal_tripped"} {
		if strings.Contains(stateStr, forbidden) {
			t.Fatalf("state.json must not persist locale or runtime thermal state %q:\n%s", forbidden, stateStr)
		}
	}

	// 7. Verify open lease works & disable reports active leases in non-Chinese locale without crashing.
	t.Setenv("LID_AWAKE_LANG", "ja_JP.UTF-8")
	lConn, err := ipc.NewClient(sock).OpenLease(context.Background(), ipc.AcquireLeaseRequest{
		PID:     os.Getpid(),
		Command: "sleep 10",
	})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	defer lConn.Close()
	if code, out, stderr := runCLI(app, "disable"); code != ExitOK || !strings.Contains(out, "1 件") || !strings.Contains(stderr, "警告:") {
		t.Fatalf("ja disable with active lease: code=%d out=%q stderr=%q", code, out, stderr)
	}
}
