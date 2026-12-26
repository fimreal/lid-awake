package menubar

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/cli"
	"git.epurs.com/agentteams/lid-awake/internal/core"
)

func boolPtr(v bool) *bool               { return &v }
func strPtr(v string) *string            { return &v }
func reasonPtr(r core.Reason) *core.Reason { return &r }
func outcomePtr(o core.LockOutcome) *core.LockOutcome {
	return &o
}

func baseOnlineReport() core.StatusReport {
	return core.StatusReport{
		SchemaVersion:       1,
		WillSleepOnLidClose: true,
		Effective: core.EffectiveStatus{
			Awake: false,
			DisplaySleep: core.EffectiveDisplaySleep{
				TargetMinutes: 1,
				State:         core.DisplaySleepInactive,
			},
			LockOnLidClose: core.EffectiveLockOnLidClose{
				State: core.LockStateInactive,
			},
		},
		Desired: core.DesiredStatus{
			Enabled:          false,
			On:               core.OnAC,
			MinBattery:       20,
			ResumeBattery:    25,
			DisplaySleep:     1,
			LockOnLidClose:   true,
			ThermalGuardrail: core.ThermalGuardrailOn,
			ActiveLeases:     []core.Lease{},
		},
		Actual: core.ActualStatus{
			DaemonRunning:   true,
			StateLoaded:     true,
			SleepDisabled:   false,
			PowerSource:     core.PowerAC,
			BatteryPercent:  87,
			LidState:        core.LidOpen,
			ExternalDisplay: boolPtr(false),
			ThermalPressure: core.ThermalNominal,
		},
		Guardrails: core.GuardrailsStatus{
			Thermal: core.ThermalGuardrailState{
				Supported: true,
				Enabled:   true,
				Active:    false,
				Pressure:  core.ThermalNominal,
			},
		},
	}
}

func onlineState(r core.StatusReport) ControllerState {
	san := SanitizeStatusReport(r)
	return ControllerState{
		SessionActive: true,
		Online:        r.Actual.DaemonRunning,
		Status:        &san,
	}
}

func TestDeriveVisualStatePriorityMatrix(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

	t.Run("disabled default and expired", func(t *testing.T) {
		r := baseOnlineReport()
		vis, style := DeriveVisualState(onlineState(r))
		if vis != VisualStateDisabled || style != IconStyleHollow {
			t.Fatalf("got (%s, %s), want (disabled, hollow)", vis, style)
		}

		r.Effective.Reason = reasonPtr(core.ReasonExpired)
		vm := BuildViewModel(onlineState(r), now, cli.LanguageSimplifiedChinese)
		if vm.VisualState != VisualStateDisabled {
			t.Fatalf("expired should remain disabled, got %s", vm.VisualState)
		}
		if vm.HeaderTitle != "合盖后：会睡眠" {
			t.Fatalf("unexpected header: %q", vm.HeaderTitle)
		}
		if !containsAny(vm.NoticeLines, "定时保活已到期") {
			t.Fatalf("expected expired notice, got %v", vm.NoticeLines)
		}
	})

	t.Run("enabled active", func(t *testing.T) {
		r := baseOnlineReport()
		r.WillSleepOnLidClose = false
		r.Actual.SleepDisabled = true
		r.Effective.Awake = true
		r.Effective.DisplaySleep.State = core.DisplaySleepArmed
		r.Effective.LockOnLidClose.State = core.LockStateArmed
		r.Desired.Enabled = true
		exp := now.Add(107 * time.Minute)
		r.Desired.ExpiresAt = &exp

		vm := BuildViewModel(onlineState(r), now, cli.LanguageSimplifiedChinese)
		if vm.VisualState != VisualStateEnabled || vm.IconStyle != IconStyleSolid {
			t.Fatalf("got (%s, %s), want (enabled, solid)", vm.VisualState, vm.IconStyle)
		}
		if !strings.HasPrefix(vm.HeaderTitle, "合盖后：不会睡眠") || !strings.Contains(vm.HeaderTitle, "1 小时 47 分") {
			t.Fatalf("unexpected header: %q", vm.HeaderTitle)
		}
		if !vm.EnableACChecked || vm.EnableBatteryChecked || !vm.ActionsEnabled {
			t.Fatalf("unexpected toggles: ac=%v batt=%v actions=%v", vm.EnableACChecked, vm.EnableBatteryChecked, vm.ActionsEnabled)
		}
	})

	t.Run("timed policy with active leases shows both remaining time and lease count", func(t *testing.T) {
		r := baseOnlineReport()
		r.WillSleepOnLidClose = false
		r.Actual.SleepDisabled = true
		r.Effective.Awake = true
		r.Desired.Enabled = true
		exp := now.Add(95 * time.Minute)
		r.Desired.ExpiresAt = &exp
		r.Desired.ActiveLeases = []core.Lease{
			{ID: "lease-1", Detached: false},
			{ID: "lease-2", Detached: true},
		}

		for _, lang := range cli.SupportedLanguages {
			vm := BuildViewModel(onlineState(r), now, lang)
			if !strings.Contains(vm.HeaderTitle, "2") {
				t.Fatalf("lang %s header missing lease count: %q", lang, vm.HeaderTitle)
			}
			if !strings.Contains(vm.HeaderTitle, "35") {
				t.Fatalf("lang %s header missing remaining time (1h 35m): %q", lang, vm.HeaderTitle)
			}
		}
	})

	t.Run("thermal-locked overrides warning and enabled", func(t *testing.T) {
		r := baseOnlineReport()
		r.Desired.Enabled = true
		r.Effective.Awake = false
		r.WillSleepOnLidClose = true
		r.Effective.Reason = reasonPtr(core.ReasonThermal)
		r.Effective.DriftDetected = true
		r.Effective.LockOnLidClose.FallbackWarning = strPtr("delay")
		r.Guardrails.Thermal.Active = true
		r.Actual.ThermalPressure = core.ThermalTrapping
		r.Guardrails.Thermal.Pressure = core.ThermalTrapping

		vm := BuildViewModel(onlineState(r), now, cli.LanguageSimplifiedChinese)
		if vm.VisualState != VisualStateThermalLocked {
			t.Fatalf("got %s, want thermal-locked", vm.VisualState)
		}
		if vm.HeaderTitle != "合盖后：会睡眠" {
			t.Fatalf("header must follow will_sleep_on_lid_close=true, got %q", vm.HeaderTitle)
		}
		if !strings.Contains(vm.EnableACTitle, "解除温度锁定") {
			t.Fatalf("expected thermal unlock wording in enable item, got %q", vm.EnableACTitle)
		}
	})

	t.Run("thermal-locked with sleep restore failure keeps truthful lid-close conclusion", func(t *testing.T) {
		// Spec §14.2 & §9.2: thermal-locked yet pmset -a disablesleep 0 failed (will_sleep_on_lid_close=false).
		r := baseOnlineReport()
		r.WillSleepOnLidClose = false
		r.Actual.SleepDisabled = true
		r.Effective.Awake = false
		r.Effective.Reason = reasonPtr(core.ReasonThermal)
		r.Guardrails.Thermal.Active = true
		r.Actual.ThermalPressure = core.ThermalSleeping
		r.Guardrails.Thermal.Pressure = core.ThermalSleeping

		vm := BuildViewModel(onlineState(r), now, cli.LanguageSimplifiedChinese)
		if vm.VisualState != VisualStateThermalLocked {
			t.Fatalf("got %s, want thermal-locked", vm.VisualState)
		}
		if vm.HeaderTitle != "合盖后：不会睡眠" {
			t.Fatalf("MUST truthfully report will not sleep when will_sleep_on_lid_close=false, got %q", vm.HeaderTitle)
		}
		if strings.Contains(vm.HeaderTitle, "会睡眠") && !strings.Contains(vm.HeaderTitle, "不会睡眠") {
			t.Fatalf("must never falsely claim will sleep: %q", vm.HeaderTitle)
		}
		if !containsAny(vm.NoticeLines, ManualSleepRecoveryCommand) {
			t.Fatalf("expected manual recovery command %q in notices %v", ManualSleepRecoveryCommand, vm.NoticeLines)
		}
	})

	t.Run("degraded cases override warning and enabled", func(t *testing.T) {
		// 1) daemon_running == false -> Unknown conclusion, copy install shown, actions disabled.
		rOffline := baseOnlineReport()
		rOffline.Actual.DaemonRunning = false
		rOffline.WillSleepOnLidClose = false // must be ignored when daemon is offline!
		vmOffline := BuildViewModel(onlineState(rOffline), now, cli.LanguageSimplifiedChinese)
		if vmOffline.VisualState != VisualStateDegraded || vmOffline.IconStyle != IconStyleDegraded {
			t.Fatalf("got (%s, %s), want (degraded, degraded)", vmOffline.VisualState, vmOffline.IconStyle)
		}
		if !strings.Contains(vmOffline.HeaderTitle, "未知") {
			t.Fatalf("offline header MUST say unknown, got %q", vmOffline.HeaderTitle)
		}
		if vmOffline.ActionsEnabled || !vmOffline.ShowCopyInstall || vmOffline.CopyInstallCommand != InstallCommand {
			t.Fatalf("offline actions/copy-install mismatch: actions=%v copy=%v cmd=%q",
				vmOffline.ActionsEnabled, vmOffline.ShowCopyInstall, vmOffline.CopyInstallCommand)
		}

		// 2) state_loaded == false (FileVault pre-login) while daemon running -> degraded, actions disabled, no copy-install.
		rFV := baseOnlineReport()
		rFV.Actual.StateLoaded = false
		rFV.Effective.DriftDetected = true
		vmFV := BuildViewModel(onlineState(rFV), now, cli.LanguageSimplifiedChinese)
		if vmFV.VisualState != VisualStateDegraded {
			t.Fatalf("state_loaded=false must be degraded, got %s", vmFV.VisualState)
		}
		if vmFV.HeaderTitle != "合盖后：会睡眠" {
			t.Fatalf("state_loaded=false with daemon online should still follow will_sleep_on_lid_close, got %q", vmFV.HeaderTitle)
		}
		if vmFV.ActionsEnabled || vmFV.ShowCopyInstall {
			t.Fatalf("state_loaded=false should disable writes without copy-install: actions=%v copy=%v",
				vmFV.ActionsEnabled, vmFV.ShowCopyInstall)
		}
		if !containsAny(vmFV.NoticeLines, "安全默认") {
			t.Fatalf("expected FileVault notice, got %v", vmFV.NoticeLines)
		}

		// 3) LOCAL_PEERCRED unauthorized -> degraded, header unknown.
		vmAuth := BuildViewModel(ControllerState{
			SessionActive: true,
			Online:        false,
			Unauthorized:  true,
		}, now, cli.LanguageSimplifiedChinese)
		if vmAuth.VisualState != VisualStateDegraded || vmAuth.ActionsEnabled || vmAuth.ShowCopyInstall {
			t.Fatalf("unauthorized state mismatch: vis=%s actions=%v copy=%v",
				vmAuth.VisualState, vmAuth.ActionsEnabled, vmAuth.ShowCopyInstall)
		}
		if !strings.Contains(vmAuth.HeaderTitle, "未知") {
			t.Fatalf("unauthorized header must say unknown, got %q", vmAuth.HeaderTitle)
		}
	})

	t.Run("warning matrix and solid/hollow silhouette separation", func(t *testing.T) {
		cases := []struct {
			name      string
			mutate    func(*core.StatusReport)
			wantStyle IconStyle
		}{
			{
				name: "on-battery pause with demand",
				mutate: func(r *core.StatusReport) {
					r.Desired.Enabled = true
					r.Effective.Awake = false
					r.WillSleepOnLidClose = true
					r.Effective.Reason = reasonPtr(core.ReasonOnBattery)
				},
				wantStyle: IconStyleHollow,
			},
			{
				name: "low-battery pause with demand",
				mutate: func(r *core.StatusReport) {
					r.Desired.Enabled = true
					r.Desired.On = core.OnBattery
					r.Effective.Awake = false
					r.WillSleepOnLidClose = true
					r.Effective.Reason = reasonPtr(core.ReasonLowBattery)
					r.Guardrails.LowBatteryPaused = true
				},
				wantStyle: IconStyleHollow,
			},
			{
				name: "config drift while staying awake keeps solid silhouette",
				mutate: func(r *core.StatusReport) {
					r.Desired.Enabled = true
					r.Effective.Awake = true
					r.WillSleepOnLidClose = false
					r.Actual.SleepDisabled = true
					r.Effective.DriftDetected = true
				},
				wantStyle: IconStyleSolid,
			},
			{
				name: "policy expects sleep but will_sleep_on_lid_close is false",
				mutate: func(r *core.StatusReport) {
					r.Desired.Enabled = false
					r.Effective.Awake = false
					r.WillSleepOnLidClose = false
					r.Actual.SleepDisabled = true
				},
				wantStyle: IconStyleSolid,
			},
			{
				name: "display sleep error while awake",
				mutate: func(r *core.StatusReport) {
					r.Desired.Enabled = true
					r.Effective.Awake = true
					r.WillSleepOnLidClose = false
					r.Actual.SleepDisabled = true
					r.Effective.DisplaySleep.State = core.DisplaySleepError
				},
				wantStyle: IconStyleSolid,
			},
			{
				name: "display sleep drift while awake",
				mutate: func(r *core.StatusReport) {
					r.Desired.Enabled = true
					r.Effective.Awake = true
					r.WillSleepOnLidClose = false
					r.Actual.SleepDisabled = true
					r.Effective.DisplaySleep.DriftDetected = true
				},
				wantStyle: IconStyleSolid,
			},
			{
				name: "lock fallback warning",
				mutate: func(r *core.StatusReport) {
					r.Desired.Enabled = true
					r.Effective.Awake = true
					r.WillSleepOnLidClose = false
					r.Actual.SleepDisabled = true
					r.Effective.LockOnLidClose.FallbackWarning = strPtr("screenLock delay 60s")
				},
				wantStyle: IconStyleSolid,
			},
			{
				name: "lock last_outcome failed",
				mutate: func(r *core.StatusReport) {
					r.Desired.Enabled = true
					r.Effective.Awake = true
					r.WillSleepOnLidClose = false
					r.Actual.SleepDisabled = true
					r.Effective.LockOnLidClose.LastOutcome = outcomePtr(core.LockOutcomeFailed)
				},
				wantStyle: IconStyleSolid,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				r := baseOnlineReport()
				tc.mutate(&r)
				vis, style := DeriveVisualState(onlineState(r))
				if vis != VisualStateWarning || style != tc.wantStyle {
					t.Fatalf("got (%s, %s), want (warning, %s)", vis, style, tc.wantStyle)
				}
			})
		}
	})

	t.Run("disabled policy with active leases paused by guardrail must NOT claim keeping awake", func(t *testing.T) {
		for _, reason := range []core.Reason{core.ReasonOnBattery, core.ReasonLowBattery, core.ReasonThermal} {
			t.Run(string(reason), func(t *testing.T) {
				r := baseOnlineReport()
				r.Desired.Enabled = false
				r.Desired.ActiveLeases = []core.Lease{{ID: "lease-7", Detached: true, Command: "secret-cmd"}}
				r.Effective.Awake = false
				r.WillSleepOnLidClose = true
				r.Effective.Reason = reasonPtr(reason)
				if reason == core.ReasonThermal {
					r.Guardrails.Thermal.Active = true
				}

				vm := BuildViewModel(onlineState(r), now, cli.LanguageSimplifiedChinese)
				if vm.HeaderTitle != "合盖后：会睡眠" {
					t.Fatalf("header must say will sleep, got %q", vm.HeaderTitle)
				}
				for _, line := range vm.NoticeLines {
					if strings.Contains(line, "正在保活") {
						t.Fatalf("paused lease MUST NOT claim keeping awake: %q", line)
					}
				}
				if !containsAny(vm.NoticeLines, "已暂停保活") {
					t.Fatalf("expected paused lease notice, got %v", vm.NoticeLines)
				}
			})
		}
	})

	t.Run("disabled policy with active leases keeping awake", func(t *testing.T) {
		r := baseOnlineReport()
		r.Desired.Enabled = false
		r.Desired.ActiveLeases = []core.Lease{{ID: "lease-3", Detached: false}}
		r.Effective.Awake = true
		r.WillSleepOnLidClose = false
		r.Actual.SleepDisabled = true

		vm := BuildViewModel(onlineState(r), now, cli.LanguageSimplifiedChinese)
		if vm.VisualState != VisualStateEnabled {
			t.Fatalf("got %s, want enabled", vm.VisualState)
		}
		if !strings.HasPrefix(vm.HeaderTitle, "合盖后：不会睡眠") {
			t.Fatalf("unexpected header: %q", vm.HeaderTitle)
		}
		if !containsAny(vm.NoticeLines, "仍有 1 个 run 租约正在保活") {
			t.Fatalf("expected active lease notice, got %v", vm.NoticeLines)
		}
	})

	t.Run("auxiliary states: external display and thermal guardrail off do not cause false warnings", func(t *testing.T) {
		r := baseOnlineReport()
		r.Desired.Enabled = true
		r.Desired.ThermalGuardrail = core.ThermalGuardrailOff
		r.Effective.Awake = true
		r.WillSleepOnLidClose = false
		r.Actual.SleepDisabled = true
		r.Actual.ExternalDisplay = boolPtr(true)
		r.Actual.ThermalPressure = core.ThermalTrapping
		r.Guardrails.Thermal.Enabled = false
		r.Guardrails.Thermal.Active = false
		r.Guardrails.Thermal.Pressure = core.ThermalTrapping

		vm := BuildViewModel(onlineState(r), now, cli.LanguageSimplifiedChinese)
		if vm.VisualState != VisualStateEnabled {
			t.Fatalf("thermal-guardrail=off with external display must stay enabled, got %s", vm.VisualState)
		}
		if !strings.Contains(vm.PolicySummary, "外接屏已连接") {
			t.Fatalf("expected external display note in policy summary: %q", vm.PolicySummary)
		}
		if !strings.Contains(vm.PolicySummary, "温度护栏：已关闭") {
			t.Fatalf("expected thermal guardrail off note in policy summary: %q", vm.PolicySummary)
		}
	})
}

func TestBuildViewModelFiveLanguagesAndFallback(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	r := baseOnlineReport()
	r.Desired.Enabled = true
	r.Effective.Awake = true
	r.WillSleepOnLidClose = false
	r.Actual.SleepDisabled = true
	r.Desired.ActiveLeases = []core.Lease{{ID: "lease-1", Detached: true}}

	langs := append([]cli.Language{}, cli.SupportedLanguages...)
	langs = append(langs, cli.Language("fr-FR")) // unsupported -> fallback to en

	for _, lang := range langs {
		vm := BuildViewModel(onlineState(r), now, lang)
		if vm.HeaderTitle == "" || vm.AccessibilityDescription == "" || vm.Tooltip == "" || vm.EnvSummary == "" || vm.PolicySummary == "" {
			t.Fatalf("lang %s produced empty strings: %+v", lang, vm)
		}
		if len(vm.TimedOptions) != 4 {
			t.Fatalf("lang %s timed options count = %d, want 4", lang, len(vm.TimedOptions))
		}
		if len(vm.Leases) != 1 || vm.Leases[0].ID != "lease-1" {
			t.Fatalf("lang %s unexpected leases: %+v", lang, vm.Leases)
		}
		if HeadlessErrorMessage(lang) == "" {
			t.Fatalf("lang %s empty headless error message", lang)
		}
		// Ensure ViewModel marshals cleanly to JSON for AppKit bridge.
		if _, err := json.Marshal(vm); err != nil {
			t.Fatalf("lang %s marshal ViewModel: %v", lang, err)
		}
	}

	if HeadlessErrorMessage(cli.Language("fr-FR")) != HeadlessErrorMessage(cli.LanguageEnglish) {
		t.Fatalf("unsupported language did not fall back to English")
	}
}

func containsAny(lines []string, substr string) bool {
	for _, l := range lines {
		if strings.Contains(l, substr) {
			return true
		}
	}
	return false
}
