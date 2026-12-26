package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"git.epurs.com/agentteams/lid-awake/internal/core"
)

func TestStatusConciseVsVerboseBranches(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 50, 0, 0, time.UTC)
	extFalse := false
	extTrue := true
	curDisp10 := 10
	curDisp1 := 1
	lastTrig := now
	outcomeFallbackLocked := core.LockOutcomeFallbackLocked
	outcomeLocked := core.LockOutcomeLocked
	outcomeFailed := core.LockOutcomeFailed
	outcomeDisplayOnly := core.LockOutcomeFallbackDisplayOnly
	dispErr := "pmset displaysleep failed"
	lockErr := "SACLockScreenImmediate failed"
	fbWarn := "系统锁屏策略为关闭，仅熄屏未锁屏"
	reasonThermal := core.ReasonThermal
	reasonDaemon := core.ReasonDaemonStopped
	childPID := 51024
	logPath := "/Users/alice/.lid-awake/logs/run-lease-2.log"
	onBatt := core.OnBattery

	baseReadyOff := func() core.StatusReport {
		return core.StatusReport{
			SchemaVersion:       1,
			WillSleepOnLidClose: false,
			Effective: core.EffectiveStatus{
				Awake: true,
				DisplaySleep: core.EffectiveDisplaySleep{
					Managed:       false,
					TargetMinutes: 1,
					State:         core.DisplaySleepArmed,
				},
				LockOnLidClose: core.EffectiveLockOnLidClose{
					State:           core.LockStateArmed,
					LastTriggeredAt: &lastTrig,
					LastOutcome:     &outcomeFallbackLocked,
				},
			},
			Desired: core.DesiredStatus{
				Enabled:          true,
				On:               core.OnBattery,
				MinBattery:       20,
				ResumeBattery:    25,
				DisplaySleep:     1,
				LockOnLidClose:   true,
				ThermalGuardrail: core.ThermalGuardrailOff,
				ActiveLeases:     []core.Lease{},
			},
			Actual: core.ActualStatus{
				DaemonRunning:       true,
				StateLoaded:         true,
				SleepDisabled:       true,
				DisplaySleepMinutes: &curDisp10,
				PowerSource:         core.PowerAC,
				BatteryPercent:      80,
				LidState:            core.LidOpen,
				ExternalDisplay:     &extFalse,
				ScreenLockPolicy:    core.ScreenLockPolicy{Mode: core.ScreenLockImmediate},
				ThermalPressure:     core.ThermalNominal,
			},
			Guardrails: core.GuardrailsStatus{
				Thermal: core.ThermalGuardrailState{
					Supported: true,
					Enabled:   false,
					Active:    false,
					Pressure:  core.ThermalNominal,
				},
			},
		}
	}

	t.Run("ready_guardrail_off_shrinks_7_lines_to_3_and_verbose_keeps_all_7", func(t *testing.T) {
		rep := baseReadyOff()
		concise := FormatStatusTextFor(rep, now, LanguageSimplifiedChinese)
		verbose := FormatStatusTextVerboseFor(rep, now, LanguageSimplifiedChinese)

		conciseLines := strings.Split(strings.TrimSpace(concise), "\n")
		if len(conciseLines) != 3 {
			t.Fatalf("expected 3 concise lines, got %d:\n%s", len(conciseLines), concise)
		}
		for _, want := range []string{"合盖后：不会睡眠（一直生效直到 disable）", "电源：AC 供电 · 电量 80% · 盒盖：打开 · 外接屏：无", "生效条件：插电及电池供电（--on battery，下限 20% / 恢复 25%，一直生效直到 disable）"} {
			if !strings.Contains(concise, want) {
				t.Errorf("concise output missing %q:\n%s", want, concise)
			}
		}
		for _, omit := range []string{"合盖熄屏：", "合盖锁屏：", "保活任务：", "温度保护："} {
			if strings.Contains(concise, omit) {
				t.Errorf("concise output should omit %q:\n%s", omit, concise)
			}
		}

		verboseLines := strings.Split(strings.TrimSpace(verbose), "\n")
		if len(verboseLines) != 7 {
			t.Fatalf("expected 7 verbose lines, got %d:\n%s", len(verboseLines), verbose)
		}
		for _, want := range []string{"合盖熄屏：1 分钟后熄屏（就绪", "合盖锁屏：开启（就绪", "保活任务：无", "温度保护：已关闭"} {
			if !strings.Contains(verbose, want) {
				t.Errorf("verbose output missing %q:\n%s", want, verbose)
			}
		}
	})

	t.Run("closed_lid_healthy_active_omits_display_and_lock_in_default", func(t *testing.T) {
		rep := baseReadyOff()
		rep.Actual.LidState = core.LidClosed
		rep.Actual.DisplaySleepMinutes = &curDisp1
		rep.Actual.OriginalDisplaySleep = &core.DisplaySleepProfile{AC: 10, Battery: 10}
		rep.Effective.DisplaySleep.Managed = true
		rep.Effective.DisplaySleep.State = core.DisplaySleepActive
		rep.Effective.LockOnLidClose.LastOutcome = &outcomeLocked

		concise := FormatStatusTextFor(rep, now, LanguageSimplifiedChinese)
		if strings.Contains(concise, "合盖熄屏：") || strings.Contains(concise, "合盖锁屏：") {
			t.Fatalf("healthy closed-lid concise output should omit display/lock lines:\n%s", concise)
		}
		verbose := FormatStatusTextVerboseFor(rep, now, LanguageSimplifiedChinese)
		if !strings.Contains(verbose, "合盖熄屏：1 分钟后熄屏（生效中") || !strings.Contains(verbose, "合盖锁屏：开启（就绪") {
			t.Fatalf("verbose closed-lid output must include display/lock details:\n%s", verbose)
		}
	})

	t.Run("active_leases_shown_in_concise_default", func(t *testing.T) {
		rep := baseReadyOff()
		rep.Desired.ActiveLeases = []core.Lease{
			{
				ID:        "lease-2",
				PID:       51020,
				ChildPID:  &childPID,
				Command:   "rsync -av ./data remote:/backup",
				Detached:  true,
				LogPath:   &logPath,
				StartedAt: now,
				Policy:    core.LeasePolicy{On: &onBatt},
			},
		}

		concise := FormatStatusTextFor(rep, now, LanguageSimplifiedChinese)
		for _, want := range []string{"保活任务（1 个）：", "lease-2", "rsync -av ./data remote:/backup", "lid-awake lease stop lease-2"} {
			if !strings.Contains(concise, want) {
				t.Errorf("concise output with active lease missing %q:\n%s", want, concise)
			}
		}
		if strings.Contains(concise, "保活任务：无") {
			t.Errorf("concise output should not show empty leases label when active:\n%s", concise)
		}
	})

	t.Run("non_ready_display_and_lock_branches_shown_in_concise_default", func(t *testing.T) {
		cases := []struct {
			name      string
			mutate    func(*core.StatusReport)
			wantLines []string
		}{
			{
				name: "display_disabled_and_lock_disabled",
				mutate: func(r *core.StatusReport) {
					r.Desired.DisplaySleep = 0
					r.Desired.LockOnLidClose = false
					r.Effective.DisplaySleep.TargetMinutes = 0
					r.Effective.DisplaySleep.State = core.DisplaySleepDisabled
					r.Effective.LockOnLidClose.State = core.LockStateDisabled
				},
				wantLines: []string{"合盖熄屏：不主动熄灭", "合盖锁屏：关闭"},
			},
			{
				name: "external_display_skipped",
				mutate: func(r *core.StatusReport) {
					r.Actual.ExternalDisplay = &extTrue
					r.Effective.DisplaySleep.State = core.DisplaySleepSkippedExternal
					r.Effective.LockOnLidClose.State = core.LockStateSkippedExternal
				},
				wantLines: []string{"合盖熄屏：1 分钟后熄屏（已跳过：检测到外接显示器", "合盖锁屏：开启（已跳过：检测到外接显示器）"},
			},
			{
				name: "display_error_and_drift",
				mutate: func(r *core.StatusReport) {
					r.Effective.DisplaySleep.State = core.DisplaySleepError
					r.Effective.DisplaySleep.LastError = &dispErr
				},
				wantLines: []string{"合盖熄屏：1 分钟后熄屏（异常：pmset displaysleep failed）"},
			},
			{
				name: "display_active_with_drift_recovered",
				mutate: func(r *core.StatusReport) {
					r.Effective.DisplaySleep.Managed = true
					r.Effective.DisplaySleep.State = core.DisplaySleepActive
					r.Effective.DisplaySleep.DriftDetected = true
				},
				wantLines: []string{"合盖熄屏：1 分钟后熄屏（生效中", "检测到漂移已自动自愈"},
			},
			{
				name: "lock_fallback_warning",
				mutate: func(r *core.StatusReport) {
					r.Effective.LockOnLidClose.FallbackWarning = &fbWarn
					r.Effective.LockOnLidClose.LastOutcome = &outcomeDisplayOnly
				},
				wantLines: []string{"合盖锁屏：开启（最近回退 pmset displaysleepnow；警告："},
			},
			{
				name: "lock_failed",
				mutate: func(r *core.StatusReport) {
					r.Effective.LockOnLidClose.LastOutcome = &outcomeFailed
					r.Effective.LockOnLidClose.LastError = &lockErr
				},
				wantLines: []string{"合盖锁屏：开启（最近触发失败：SACLockScreenImmediate failed）"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rep := baseReadyOff()
				tc.mutate(&rep)
				concise := FormatStatusTextFor(rep, now, LanguageSimplifiedChinese)
				for _, want := range tc.wantLines {
					if !strings.Contains(concise, want) {
						t.Errorf("[%s] concise output missing %q:\n%s", tc.name, want, concise)
					}
				}
			})
		}
	})

	t.Run("thermal_guardrail_visibility_in_concise_default", func(t *testing.T) {
		cases := []struct {
			name        string
			mutate      func(*core.StatusReport)
			wantThermal bool
		}{
			{
				name: "on_nominal_shown",
				mutate: func(r *core.StatusReport) {
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOn
					r.Guardrails.Thermal.Enabled = true
					r.Actual.ThermalPressure = core.ThermalNominal
					r.Guardrails.Thermal.Pressure = core.ThermalNominal
				},
				wantThermal: true,
			},
			{
				name: "on_triggered_locked_shown",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonThermal
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOn
					r.Guardrails.Thermal.Enabled = true
					r.Guardrails.Thermal.Active = true
					r.Actual.ThermalPressure = core.ThermalTrapping
					r.Guardrails.Thermal.Pressure = core.ThermalTrapping
				},
				wantThermal: true,
			},
			{
				name: "on_unknown_degraded_shown",
				mutate: func(r *core.StatusReport) {
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOn
					r.Guardrails.Thermal.Enabled = true
					r.Actual.ThermalPressure = core.ThermalUnknown
					r.Guardrails.Thermal.Pressure = core.ThermalUnknown
				},
				wantThermal: true,
			},
			{
				name: "off_nominal_hidden",
				mutate: func(r *core.StatusReport) {
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOff
					r.Guardrails.Thermal.Enabled = false
					r.Actual.ThermalPressure = core.ThermalNominal
					r.Guardrails.Thermal.Pressure = core.ThermalNominal
				},
				wantThermal: false,
			},
			{
				name: "off_heavy_hidden",
				mutate: func(r *core.StatusReport) {
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOff
					r.Guardrails.Thermal.Enabled = false
					r.Actual.ThermalPressure = core.ThermalHeavy
					r.Guardrails.Thermal.Pressure = core.ThermalHeavy
				},
				wantThermal: false,
			},
			{
				name: "off_unknown_degraded_shown",
				mutate: func(r *core.StatusReport) {
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOff
					r.Guardrails.Thermal.Enabled = false
					r.Actual.ThermalPressure = core.ThermalUnknown
					r.Guardrails.Thermal.Pressure = core.ThermalUnknown
				},
				wantThermal: true,
			},
			{
				name: "off_trapping_high_shown",
				mutate: func(r *core.StatusReport) {
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOff
					r.Guardrails.Thermal.Enabled = false
					r.Actual.ThermalPressure = core.ThermalTrapping
					r.Guardrails.Thermal.Pressure = core.ThermalTrapping
				},
				wantThermal: true,
			},
			{
				name: "offline_nominal_hidden",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonDaemon
					r.Actual.DaemonRunning = false
					r.Actual.ThermalPressure = core.ThermalNominal
					r.Guardrails.Thermal.Enabled = true
					r.Guardrails.Thermal.Pressure = core.ThermalNominal
				},
				wantThermal: false,
			},
			{
				name: "offline_trapping_shown",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonDaemon
					r.Actual.DaemonRunning = false
					r.Actual.ThermalPressure = core.ThermalTrapping
					r.Guardrails.Thermal.Enabled = true
					r.Guardrails.Thermal.Pressure = core.ThermalTrapping
				},
				wantThermal: true,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rep := baseReadyOff()
				tc.mutate(&rep)
				concise := FormatStatusTextFor(rep, now, LanguageSimplifiedChinese)
				verbose := FormatStatusTextVerboseFor(rep, now, LanguageSimplifiedChinese)
				hasConcise := strings.Contains(concise, "温度保护：")
				if hasConcise != tc.wantThermal {
					t.Errorf("[%s] concise hasThermal=%v, want %v:\n%s", tc.name, hasConcise, tc.wantThermal, concise)
				}
				if !strings.Contains(verbose, "温度保护：") {
					t.Errorf("[%s] verbose must always include thermal line:\n%s", tc.name, verbose)
				}
			})
		}
	})

	t.Run("all_five_languages_concise_and_verbose_line_count_parity", func(t *testing.T) {
		rep := baseReadyOff()
		for _, lang := range SupportedLanguages {
			concise := FormatStatusTextFor(rep, now, lang)
			verbose := FormatStatusTextVerboseFor(rep, now, lang)
			for _, out := range []string{concise, verbose} {
				if !utf8.ValidString(out) || strings.Contains(out, "%!") || strings.Contains(out, `\n`) {
					t.Errorf("[%s] malformed status output:\n%s", lang, out)
				}
			}
			cLines := strings.Split(strings.TrimSpace(concise), "\n")
			vLines := strings.Split(strings.TrimSpace(verbose), "\n")
			if len(cLines) != 3 {
				t.Errorf("[%s] concise ready+off expected 3 lines, got %d:\n%s", lang, len(cLines), concise)
			}
			if len(vLines) != 7 {
				t.Errorf("[%s] verbose ready+off expected 7 lines, got %d:\n%s", lang, len(vLines), verbose)
			}
		}
	})

	t.Run("json_contract_unchanged_and_identical_with_verbose_across_locales", func(t *testing.T) {
		sock, pwr, prb, _ := startTestDaemon(t, core.SystemSnapshot{
			PowerSource:     core.PowerAC,
			BatteryPercent:  80,
			LidState:        core.LidOpen,
			ThermalPressure: core.ThermalNominal,
		})
		app := &App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}

		t.Setenv("LID_AWAKE_LANG", "en")
		baseCode, baseJSON, baseErr := runCLI(app, "status", "--json")
		if baseCode != ExitOK || baseErr != "" {
			t.Fatalf("baseline status --json: code=%d stderr=%q", baseCode, baseErr)
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(baseJSON), &raw); err != nil || len(raw) != 6 {
			t.Fatalf("status --json top-level contract broken: err=%v len=%d", err, len(raw))
		}

		for _, lang := range SupportedLanguages {
			t.Setenv("LID_AWAKE_LANG", string(lang))
			code, outJSON, errStr := runCLI(app, "status", "--json", "--verbose")
			if code != ExitOK || errStr != "" || outJSON != baseJSON {
				t.Fatalf("[%s] status --json --verbose diverged: code=%d stderr=%q", lang, code, errStr)
			}
		}
	})
}
