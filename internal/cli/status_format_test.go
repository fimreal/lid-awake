package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
)

func assertNoParens(t *testing.T, label, s string) {
	t.Helper()
	for _, p := range []string{"(", ")", "（", "）"} {
		if strings.Contains(s, p) {
			t.Errorf("[%s] concise output must not contain parenthetical %q:\n%s", label, p, s)
		}
	}
}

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
	reasonOnBattery := core.ReasonOnBattery
	reasonLowBattery := core.ReasonLowBattery
	reasonExpired := core.ReasonExpired
	reasonDrift := core.ReasonConfigDrift
	childPID1 := 51024
	childPID2 := 52099
	logPath1 := "/Users/alice/.lid-awake/logs/run-lease-1.log"
	logPath2 := "/Users/alice/.lid-awake/logs/run-lease-2.log"
	onAC := core.OnAC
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

	t.Run("exact_3_line_parenthesis_free_default_across_all_5_languages_and_7_line_verbose", func(t *testing.T) {
		rep := baseReadyOff()
		wantExact := map[Language]string{
			LanguageSimplifiedChinese:  "合盖后：不会睡眠\n电源：AC 供电 · 电量 80% · 盒盖：打开\n生效条件：插电及电池供电\n",
			LanguageTraditionalChinese: "合蓋後：不會睡眠\n電源：AC 供電 · 電量 80% · 盒蓋：打開\n生效條件：插電及電池供電\n",
			LanguageEnglish:            "Lid close: will not sleep\nPower: AC power · Battery: 80% · Lid: open\nPolicy: AC and battery power\n",
			LanguageJapanese:           "蓋を閉じた場合: スリープしません\n電源: AC 電源 · バッテリー: 80% · 蓋: 開いている\n適用条件: AC 電源・バッテリー駆動の両方\n",
			LanguageKorean:             "덮개를 닫으면: 잠들지 않음\n전원: AC 전원 · 배터리: 80% · 덮개: 열림\n적용 조건: AC 전원 및 배터리 구동 모두\n",
		}
		for _, lang := range SupportedLanguages {
			concise := FormatStatusTextFor(rep, now, lang)
			verbose := FormatStatusTextVerboseFor(rep, now, lang)

			if concise != wantExact[lang] {
				t.Errorf("[%s] concise output mismatch:\ngot:\n%s\nwant:\n%s", lang, concise, wantExact[lang])
			}
			assertNoParens(t, string(lang)+"/ready_off", concise)

			verboseLines := strings.Split(strings.TrimSpace(verbose), "\n")
			if len(verboseLines) != 7 {
				t.Errorf("[%s] expected 7 verbose lines, got %d:\n%s", lang, len(verboseLines), verbose)
			}
		}

		zhVerbose := FormatStatusTextVerboseFor(rep, now, LanguageSimplifiedChinese)
		for _, want := range []string{
			"合盖后：不会睡眠（一直生效直到 disable）",
			"外接屏：无",
			"（--on battery，下限 20% / 恢复 25%，一直生效直到 disable）",
			"合盖熄屏：1 分钟后熄屏（就绪",
			"合盖锁屏：开启（就绪",
			"保活任务：无",
			"温度保护：已关闭（当前热压力：nominal",
		} {
			if !strings.Contains(zhVerbose, want) {
				t.Errorf("zh-Hans verbose output missing %q:\n%s", want, zhVerbose)
			}
		}
	})

	t.Run("normal_thermal_guardrail_on_also_stays_3_lines_without_parens", func(t *testing.T) {
		rep := baseReadyOff()
		rep.Desired.ThermalGuardrail = core.ThermalGuardrailOn
		rep.Guardrails.Thermal.Enabled = true
		rep.Actual.ThermalPressure = core.ThermalNominal
		rep.Guardrails.Thermal.Pressure = core.ThermalNominal

		concise := FormatStatusTextFor(rep, now, LanguageSimplifiedChinese)
		wantConcise := "合盖后：不会睡眠\n电源：AC 供电 · 电量 80% · 盒盖：打开\n生效条件：插电及电池供电\n"
		if concise != wantConcise {
			t.Fatalf("concise output (guardrail=on, nominal) mismatch:\ngot:\n%s\nwant:\n%s", concise, wantConcise)
		}
		assertNoParens(t, "zh-Hans/ready_on", concise)

		verbose := FormatStatusTextVerboseFor(rep, now, LanguageSimplifiedChinese)
		if !strings.Contains(verbose, "温度保护：已启用（当前热压力：nominal；trapping 及以上自动关闭并锁定）") {
			t.Fatalf("verbose output must include enabled thermal line:\n%s", verbose)
		}
	})

	t.Run("timed_expiry_stays_parenthesis_free_in_default", func(t *testing.T) {
		rep := baseReadyOff()
		rep.Desired.On = core.OnAC
		exp := now.Add(107 * time.Minute)
		rep.Desired.ExpiresAt = &exp

		concise := FormatStatusTextFor(rep, now, LanguageSimplifiedChinese)
		assertNoParens(t, "zh-Hans/timed", concise)
		if !strings.Contains(concise, "合盖后：不会睡眠\n") || !strings.Contains(concise, "生效条件：仅接电源 · 到期：") || !strings.Contains(concise, "剩余 1 小时 47 分") {
			t.Fatalf("unexpected timed concise output:\n%s", concise)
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
		assertNoParens(t, "zh-Hans/closed_healthy", concise)
		if strings.Contains(concise, "合盖熄屏：") || strings.Contains(concise, "合盖锁屏：") {
			t.Fatalf("healthy closed-lid concise output should omit display/lock lines:\n%s", concise)
		}
		verbose := FormatStatusTextVerboseFor(rep, now, LanguageSimplifiedChinese)
		if !strings.Contains(verbose, "合盖熄屏：1 分钟后熄屏（生效中") || !strings.Contains(verbose, "合盖锁屏：开启（就绪") {
			t.Fatalf("verbose closed-lid output must include display/lock details:\n%s", verbose)
		}
	})

	t.Run("multi_lease_distinguishes_persistent_vs_lease_power_and_hides_private_details", func(t *testing.T) {
		rep := baseReadyOff()
		rep.Desired.Enabled = false
		rep.Desired.On = core.OnAC
		rep.Actual.PowerSource = core.PowerBattery
		rep.Desired.ActiveLeases = []core.Lease{
			{
				ID:        "lease-1",
				PID:       51020,
				ChildPID:  &childPID1,
				Command:   "secret-script --token=super-secret-value",
				Detached:  true,
				LogPath:   &logPath1,
				StartedAt: now,
				Policy:    core.LeasePolicy{On: &onAC},
			},
			{
				ID:        "lease-2",
				PID:       52000,
				ChildPID:  &childPID2,
				Command:   "rsync -av /Users/alice/private remote:/backup",
				Detached:  true,
				LogPath:   &logPath2,
				StartedAt: now,
				Policy:    core.LeasePolicy{On: &onBatt},
			},
		}

		for _, lang := range SupportedLanguages {
			concise := FormatStatusTextFor(rep, now, lang)
			assertNoParens(t, string(lang)+"/multi_lease", concise)
			lines := strings.Split(strings.TrimSpace(concise), "\n")
			if len(lines) != 4 {
				t.Errorf("[%s] multi-lease concise expected 4 lines, got %d:\n%s", lang, len(lines), concise)
			}
			for _, forbidden := range []string{"secret-script", "super-secret-value", "rsync", "/Users/alice", "51020", "51024", "52000", "52099", "lease stop"} {
				if strings.Contains(concise, forbidden) {
					t.Errorf("[%s] concise output must not leak %q:\n%s", lang, forbidden, concise)
				}
			}
			m := catalogFor(lang)
			if !strings.Contains(concise, m.PersistentPolicyConciseDisabled) {
				t.Errorf("[%s] concise output missing persistent-disabled label %q:\n%s", lang, m.PersistentPolicyConciseDisabled, concise)
			}
			if !strings.Contains(concise, "lease-1, lease-2") || !strings.Contains(concise, m.LeasePowerBattery) {
				t.Errorf("[%s] concise output missing merged lease summary:\n%s", lang, concise)
			}

			verbose := FormatStatusTextVerboseFor(rep, now, lang)
			for _, want := range []string{"lease-1", "lease-2", "secret-script --token=super-secret-value", "rsync -av /Users/alice/private remote:/backup", logPath2, "lid-awake lease stop lease-2"} {
				if !strings.Contains(verbose, want) {
					t.Errorf("[%s] verbose output missing %q:\n%s", lang, want, verbose)
				}
			}
		}
	})

	t.Run("daemon_e2e_battery_lease_with_ac_policy_and_after_disable", func(t *testing.T) {
		t.Setenv("LID_AWAKE_LANG", "zh-Hans")
		sock, pwr, prb, _ := startTestDaemon(t, core.SystemSnapshot{
			PowerSource:     core.PowerBattery,
			BatteryPercent:  80,
			LidState:        core.LidOpen,
			ThermalPressure: core.ThermalNominal,
		})
		app := &App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}

		// Enable persistent policy with --on ac while on battery, then acquire a --on battery lease.
		if code, _, stderr := runCLI(app, "enable", "--on", "ac"); code != ExitOK {
			t.Fatalf("enable --on ac: code=%d stderr=%q", code, stderr)
		}
		lConn, err := ipc.NewClient(sock).OpenLease(context.Background(), ipc.AcquireLeaseRequest{
			Command: "sleep 60",
			Policy:  &core.LeasePolicy{On: &onBatt},
		})
		if err != nil {
			t.Fatalf("open battery lease: %v", err)
		}
		defer lConn.Close()

		code, stEnabled, stderr := runCLI(app, "status")
		if code != ExitOK || stderr != "" {
			t.Fatalf("status with ac policy + battery lease: code=%d stderr=%q", code, stderr)
		}
		wantEnabled := "合盖后：不会睡眠\n电源：电池供电 · 电量 80% · 盒盖：打开\n持久策略：仅接电源\n保活任务：1 个 · " + lConn.Result.LeaseID + " · 允许电池供电\n"
		if stEnabled != wantEnabled {
			t.Fatalf("status with ac policy + battery lease mismatch:\ngot:\n%s\nwant:\n%s", stEnabled, wantEnabled)
		}
		assertNoParens(t, "e2e_ac_policy_battery_lease", stEnabled)

		// Now disable persistent policy: lease still keeps awake; line 3 clearly shows persistent policy disabled.
		if code, _, _ := runCLI(app, "disable"); code != ExitOK {
			t.Fatalf("disable: code=%d", code)
		}
		code, stDisabled, stderr := runCLI(app, "status")
		if code != ExitOK || stderr != "" {
			t.Fatalf("status after disable + battery lease: code=%d stderr=%q", code, stderr)
		}
		wantDisabled := "合盖后：不会睡眠\n电源：电池供电 · 电量 80% · 盒盖：打开\n持久策略：未开启\n保活任务：1 个 · " + lConn.Result.LeaseID + " · 允许电池供电\n"
		if stDisabled != wantDisabled {
			t.Fatalf("status after disable + battery lease mismatch:\ngot:\n%s\nwant:\n%s", stDisabled, wantDisabled)
		}
		assertNoParens(t, "e2e_disabled_policy_battery_lease", stDisabled)
	})

	t.Run("daemon_e2e_low_battery_hysteresis_18_22_25_and_unknown_power", func(t *testing.T) {
		t.Setenv("LID_AWAKE_LANG", "zh-Hans")
		sock, pwr, prb, _ := startTestDaemon(t, core.SystemSnapshot{
			PowerSource:     core.PowerBattery,
			BatteryPercent:  18,
			LidState:        core.LidOpen,
			ThermalPressure: core.ThermalNominal,
		})
		app := &App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}

		if code, _, stderr := runCLI(app, "enable", "--on", "battery"); code != ExitOK {
			t.Fatalf("enable --on battery: code=%d stderr=%q", code, stderr)
		}

		// 18% (< 20% min): below threshold.
		code, st18, _ := runCLI(app, "status")
		if code != ExitOK || !strings.Contains(st18, "合盖后：会睡眠\n") || !strings.Contains(st18, "原因：电量 18%，低于下限 20%\n") {
			t.Fatalf("status at 18%% unexpected:\n%s", st18)
		}
		assertNoParens(t, "hysteresis_18", st18)

		// 22% (>= 20% min, < 25% resume): paused waiting for recovery, MUST NOT claim below 20%.
		prb.set(core.SystemSnapshot{
			PowerSource:     core.PowerBattery,
			BatteryPercent:  22,
			LidState:        core.LidOpen,
			ThermalPressure: core.ThermalNominal,
		})
		code, st22, _ := runCLI(app, "status")
		if code != ExitOK || !strings.Contains(st22, "合盖后：会睡眠\n") || !strings.Contains(st22, "原因：低电量保护暂停，等待充电恢复\n") || strings.Contains(st22, "低于下限") {
			t.Fatalf("status at 22%% must report hysteresis pause without claiming below min:\n%s", st22)
		}
		assertNoParens(t, "hysteresis_22", st22)

		// 25% (>= 25% resume): recovered and awake (3 lines, zero parens).
		prb.set(core.SystemSnapshot{
			PowerSource:     core.PowerBattery,
			BatteryPercent:  25,
			LidState:        core.LidOpen,
			ThermalPressure: core.ThermalNominal,
		})
		code, st25, st25Err := runCLI(app, "status")
		if code != ExitOK || st25Err != "" || st25 != "合盖后：不会睡眠\n电源：电池供电 · 电量 25% · 盒盖：打开\n生效条件：插电及电池供电\n" {
			t.Fatalf("status at 25%% unexpected (code=%d err=%q):\n%s", code, st25Err, st25)
		}
		assertNoParens(t, "hysteresis_25", st25)

		// PowerSource == unknown under --on battery: must report unknown power source & check-power next step.
		prb.set(core.SystemSnapshot{
			PowerSource:     core.PowerUnknown,
			BatteryPercent:  80,
			LidState:        core.LidOpen,
			ThermalPressure: core.ThermalNominal,
		})
		code, stUnk, _ := runCLI(app, "status")
		if code != ExitOK || !strings.Contains(stUnk, "合盖后：会睡眠\n") || !strings.Contains(stUnk, "原因：无法确认供电状态，暂时停止防睡\n") || !strings.Contains(stUnk, "下一步：检查电源状态或重新插拔电源后重试\n") {
			t.Fatalf("status with unknown power unexpected:\n%s", stUnk)
		}
		if strings.Contains(stUnk, "当前电池供电") || strings.Contains(stUnk, "lid-awake enable --on battery") {
			t.Fatalf("status with unknown power must not contradict power source or suggest --on battery:\n%s", stUnk)
		}
		assertNoParens(t, "unknown_power_battery_policy", stUnk)
	})

	t.Run("all_abnormal_reasons_and_filevault_have_zero_parens_in_full_default_stdout_across_5_languages", func(t *testing.T) {
		reasonCases := []struct {
			name        string
			mutate      func(*core.StatusReport)
			verboseCode string
		}{
			{
				name: "on_battery",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonOnBattery
					r.Actual.PowerSource = core.PowerBattery
					r.Actual.BatteryPercent = 68
					r.Desired.On = core.OnAC
				},
				verboseCode: "on-battery",
			},
			{
				name: "power_unknown",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonOnBattery
					r.Actual.PowerSource = core.PowerUnknown
					r.Actual.BatteryPercent = 80
					r.Desired.On = core.OnBattery
				},
				verboseCode: "on-battery",
			},
			{
				name: "low_battery",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonLowBattery
					r.Actual.PowerSource = core.PowerBattery
					r.Actual.BatteryPercent = 18
					r.Guardrails.LowBatteryPaused = true
				},
				verboseCode: "low-battery",
			},
			{
				name: "low_battery_hysteresis_waiting",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonLowBattery
					r.Actual.PowerSource = core.PowerBattery
					r.Actual.BatteryPercent = 22
					r.Guardrails.LowBatteryPaused = true
				},
				verboseCode: "low-battery",
			},
			{
				name: "daemon_stopped",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonDaemon
					r.Actual.DaemonRunning = false
				},
				verboseCode: "daemon-stopped",
			},
			{
				name: "thermal_high_locked",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonThermal
					r.Desired.Enabled = false
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOn
					r.Guardrails.Thermal.Enabled = true
					r.Guardrails.Thermal.Active = true
					r.Actual.ThermalPressure = core.ThermalTrapping
					r.Guardrails.Thermal.Pressure = core.ThermalTrapping
				},
				verboseCode: "thermal",
			},
			{
				name: "thermal_cooled_locked",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonThermal
					r.Desired.Enabled = false
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOn
					r.Guardrails.Thermal.Enabled = true
					r.Guardrails.Thermal.Active = true
					r.Actual.ThermalPressure = core.ThermalNominal
					r.Guardrails.Thermal.Pressure = core.ThermalNominal
				},
				verboseCode: "thermal",
			},
			{
				name: "expired",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonExpired
					r.Desired.Enabled = false
				},
				verboseCode: "expired",
			},
			{
				name: "config_drift_recovered",
				mutate: func(r *core.StatusReport) {
					r.Effective.Reason = &reasonDrift
					r.Effective.Awake = true
					r.Effective.DriftDetected = true
				},
				verboseCode: "config-drift",
			},
			{
				name: "config_drift_failed",
				mutate: func(r *core.StatusReport) {
					r.WillSleepOnLidClose = true
					r.Effective.Awake = false
					r.Effective.Reason = &reasonDrift
					r.Effective.DriftDetected = true
				},
				verboseCode: "config-drift",
			},
			{
				name: "filevault_state_not_loaded",
				mutate: func(r *core.StatusReport) {
					r.Actual.StateLoaded = false
				},
				verboseCode: "",
			},
		}

		for _, lang := range SupportedLanguages {
			for _, tc := range reasonCases {
				rep := baseReadyOff()
				tc.mutate(&rep)
				concise := FormatStatusTextFor(rep, now, lang)
				verbose := FormatStatusTextVerboseFor(rep, now, lang)
				if !utf8.ValidString(concise) || strings.Contains(concise, "%!") || strings.Contains(concise, `\n`) {
					t.Errorf("[%s/%s] malformed concise output:\n%s", lang, tc.name, concise)
				}
				assertNoParens(t, string(lang)+"/"+tc.name, concise)
				if tc.verboseCode != "" {
					if strings.Contains(concise, "("+tc.verboseCode+")") || strings.Contains(concise, "（"+tc.verboseCode+"）") {
						t.Errorf("[%s/%s] concise output must not contain parenthetical diagnostic code %q:\n%s", lang, tc.name, tc.verboseCode, concise)
					}
					if strings.Contains(tc.verboseCode, "-") && strings.Contains(concise, tc.verboseCode) {
						t.Errorf("[%s/%s] concise output must not contain diagnostic code %q:\n%s", lang, tc.name, tc.verboseCode, concise)
					}
					if !strings.Contains(verbose, tc.verboseCode) {
						t.Errorf("[%s/%s] verbose output must keep diagnostic code %q:\n%s", lang, tc.name, tc.verboseCode, verbose)
					}
				}
			}
		}
	})

	t.Run("non_ready_and_abnormal_display_and_lock_branches_shown_concisely_without_parens", func(t *testing.T) {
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
				wantLines: []string{"合盖熄屏：不主动熄灭", "合盖锁屏：已关闭"},
			},
			{
				name: "external_display_skipped",
				mutate: func(r *core.StatusReport) {
					r.Actual.ExternalDisplay = &extTrue
					r.Effective.DisplaySleep.State = core.DisplaySleepSkippedExternal
					r.Effective.LockOnLidClose.State = core.LockStateSkippedExternal
				},
				wantLines: []string{"外接屏：已连接", "合盖熄屏：已跳过 · 检测到外接显示器", "合盖锁屏：已跳过 · 检测到外接显示器"},
			},
			{
				name: "display_error",
				mutate: func(r *core.StatusReport) {
					r.Effective.DisplaySleep.State = core.DisplaySleepError
					r.Effective.DisplaySleep.LastError = &dispErr
				},
				wantLines: []string{"合盖熄屏：异常 · 显示睡眠设置失败"},
			},
			{
				name: "display_active_with_drift_recovered",
				mutate: func(r *core.StatusReport) {
					r.Effective.DisplaySleep.Managed = true
					r.Effective.DisplaySleep.State = core.DisplaySleepActive
					r.Effective.DisplaySleep.DriftDetected = true
				},
				wantLines: []string{"合盖熄屏：检测到外部漂移，已自动自愈"},
			},
			{
				name: "lock_fallback_warning_off",
				mutate: func(r *core.StatusReport) {
					r.Actual.ScreenLockPolicy = core.ScreenLockPolicy{Mode: core.ScreenLockOff}
					r.Effective.LockOnLidClose.FallbackWarning = &fbWarn
					r.Effective.LockOnLidClose.LastOutcome = &outcomeDisplayOnly
				},
				wantLines: []string{"合盖锁屏：警告 · 系统锁屏已关闭，仅熄屏未锁屏"},
			},
			{
				name: "lock_fallback_warning_delay",
				mutate: func(r *core.StatusReport) {
					r.Actual.ScreenLockPolicy = core.ScreenLockPolicy{Mode: core.ScreenLockDelay, DelaySeconds: 60}
					r.Effective.LockOnLidClose.FallbackWarning = &fbWarn
					r.Effective.LockOnLidClose.LastOutcome = &outcomeFallbackLocked
				},
				wantLines: []string{"合盖锁屏：警告 · 已回退熄屏锁屏，系统锁屏存在延迟"},
			},
			{
				name: "lock_fallback_warning_unknown_policy",
				mutate: func(r *core.StatusReport) {
					r.Actual.ScreenLockPolicy = core.ScreenLockPolicy{Mode: core.ScreenLockUnknown}
					r.Effective.LockOnLidClose.FallbackWarning = &fbWarn
					r.Effective.LockOnLidClose.LastOutcome = &outcomeDisplayOnly
				},
				wantLines: []string{"合盖锁屏：警告 · 已回退熄屏，无法确认系统锁屏策略"},
			},
			{
				name: "lock_failed",
				mutate: func(r *core.StatusReport) {
					r.Effective.LockOnLidClose.LastOutcome = &outcomeFailed
					r.Effective.LockOnLidClose.LastError = &lockErr
				},
				wantLines: []string{"合盖锁屏：失败 · 合盖锁屏触发失败"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rep := baseReadyOff()
				tc.mutate(&rep)
				concise := FormatStatusTextFor(rep, now, LanguageSimplifiedChinese)
				assertNoParens(t, tc.name, concise)
				for _, want := range tc.wantLines {
					if !strings.Contains(concise, want) {
						t.Errorf("[%s] concise output missing %q:\n%s", tc.name, want, concise)
					}
				}
			})
		}
	})

	t.Run("real_multiline_parenthesized_display_and_lock_errors_stay_sanitized_single_line_across_5_languages", func(t *testing.T) {
		realDispErr := "pmset -a displaysleep 1 failed: exit status 1 (output: Error: permission denied\nsecond diagnostic line)"
		realLockErr := "SACLockScreenImmediate 失败 (screen locker unavailable); 回退 pmset displaysleepnow 失败 (exit status 1\nstderr detail)"
		realDelayWarn := "主锁屏失败已回退 pmset displaysleepnow；系统锁屏存在 60 秒延迟，建议在「系统设置 → 锁定屏幕」改为立即"
		realOffWarn := "主锁屏失败已回退 pmset displaysleepnow，但系统锁屏策略为关闭，当前仅熄屏未锁屏；请在「系统设置 → 锁定屏幕」开启密码锁定"
		realUnknownWarn := "主锁屏失败已回退 pmset displaysleepnow，但无法读取系统锁屏策略，请确认已开启屏幕锁定密码"

		errCases := []struct {
			name      string
			mutate    func(*core.StatusReport)
			wantLines int
			rawMarker string
		}{
			{
				name: "double_failure_display_and_lock",
				mutate: func(r *core.StatusReport) {
					r.Effective.DisplaySleep.State = core.DisplaySleepError
					r.Effective.DisplaySleep.LastError = &realDispErr
					r.Effective.LockOnLidClose.LastOutcome = &outcomeFailed
					r.Effective.LockOnLidClose.LastError = &realLockErr
				},
				wantLines: 5, // 3 core + 1 display error + 1 lock failed
				rawMarker: "screen locker unavailable",
			},
			{
				name: "fallback_delay_warning",
				mutate: func(r *core.StatusReport) {
					r.Actual.ScreenLockPolicy = core.ScreenLockPolicy{Mode: core.ScreenLockDelay, DelaySeconds: 60}
					r.Effective.LockOnLidClose.LastOutcome = &outcomeFallbackLocked
					r.Effective.LockOnLidClose.FallbackWarning = &realDelayWarn
				},
				wantLines: 4,
				rawMarker: "系统锁屏存在 60 秒延迟",
			},
			{
				name: "fallback_off_warning",
				mutate: func(r *core.StatusReport) {
					r.Actual.ScreenLockPolicy = core.ScreenLockPolicy{Mode: core.ScreenLockOff}
					r.Effective.LockOnLidClose.LastOutcome = &outcomeDisplayOnly
					r.Effective.LockOnLidClose.FallbackWarning = &realOffWarn
				},
				wantLines: 4,
				rawMarker: "开启密码锁定",
			},
			{
				name: "fallback_unknown_policy_warning",
				mutate: func(r *core.StatusReport) {
					r.Actual.ScreenLockPolicy = core.ScreenLockPolicy{Mode: core.ScreenLockUnknown}
					r.Effective.LockOnLidClose.LastOutcome = &outcomeDisplayOnly
					r.Effective.LockOnLidClose.FallbackWarning = &realUnknownWarn
				},
				wantLines: 4,
				rawMarker: "请确认已开启屏幕锁定密码",
			},
		}

		for _, lang := range SupportedLanguages {
			for _, tc := range errCases {
				rep := baseReadyOff()
				tc.mutate(&rep)
				concise := FormatStatusTextFor(rep, now, lang)
				verbose := FormatStatusTextVerboseFor(rep, now, lang)
				assertNoParens(t, string(lang)+"/"+tc.name, concise)
				lines := strings.Split(strings.TrimSpace(concise), "\n")
				if len(lines) != tc.wantLines {
					t.Errorf("[%s/%s] expected %d single-line entries, got %d:\n%s", lang, tc.name, tc.wantLines, len(lines), concise)
				}
				for _, leaked := range []string{"SACLockScreenImmediate", "pmset", "exit status", "output:", "second diagnostic line", "stderr detail", "screen locker unavailable"} {
					if strings.Contains(concise, leaked) {
						t.Errorf("[%s/%s] concise stdout leaked raw diagnostic %q:\n%s", lang, tc.name, leaked, concise)
					}
				}
				if !strings.Contains(verbose, tc.rawMarker) {
					t.Errorf("[%s/%s] verbose stdout should preserve raw diagnostic %q:\n%s", lang, tc.name, tc.rawMarker, verbose)
				}
				warnings := StatusWarningsFor(rep, lang)
				if len(warnings) == 0 {
					t.Errorf("[%s/%s] expected stderr operational warnings to remain populated", lang, tc.name)
				}
				jsonOut, err := FormatStatusJSON(rep)
				if err != nil || !strings.Contains(jsonOut, tc.rawMarker) {
					t.Errorf("[%s/%s] JSON must preserve raw diagnostic %q (err=%v)", lang, tc.name, tc.rawMarker, err)
				}
			}
		}
	})

	t.Run("thermal_guardrail_visibility_only_on_alert_degraded_or_high_pressure", func(t *testing.T) {
		cases := []struct {
			name        string
			mutate      func(*core.StatusReport)
			wantThermal bool
			wantSubstr  string
		}{
			{
				name: "on_nominal_hidden",
				mutate: func(r *core.StatusReport) {
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOn
					r.Guardrails.Thermal.Enabled = true
					r.Actual.ThermalPressure = core.ThermalNominal
					r.Guardrails.Thermal.Pressure = core.ThermalNominal
				},
				wantThermal: false,
			},
			{
				name: "on_heavy_hidden",
				mutate: func(r *core.StatusReport) {
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOn
					r.Guardrails.Thermal.Enabled = true
					r.Actual.ThermalPressure = core.ThermalHeavy
					r.Guardrails.Thermal.Pressure = core.ThermalHeavy
				},
				wantThermal: false,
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
				wantSubstr:  "温度保护：已触发并锁定",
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
				wantSubstr:  "温度保护：热压力读取失败，已安全降级",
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
				name: "off_unknown_degraded_shown",
				mutate: func(r *core.StatusReport) {
					r.Desired.ThermalGuardrail = core.ThermalGuardrailOff
					r.Guardrails.Thermal.Enabled = false
					r.Actual.ThermalPressure = core.ThermalUnknown
					r.Guardrails.Thermal.Pressure = core.ThermalUnknown
				},
				wantThermal: true,
				wantSubstr:  "温度保护：已关闭 · 热压力读取失败",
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
				wantSubstr:  "温度保护：已关闭 · 当前热压力过高",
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
				wantSubstr:  "温度保护：当前热压力过高",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rep := baseReadyOff()
				tc.mutate(&rep)
				concise := FormatStatusTextFor(rep, now, LanguageSimplifiedChinese)
				verbose := FormatStatusTextVerboseFor(rep, now, LanguageSimplifiedChinese)
				assertNoParens(t, tc.name, concise)
				hasConcise := strings.Contains(concise, "温度保护：")
				if hasConcise != tc.wantThermal {
					t.Errorf("[%s] concise hasThermal=%v, want %v:\n%s", tc.name, hasConcise, tc.wantThermal, concise)
				}
				if tc.wantSubstr != "" && !strings.Contains(concise, tc.wantSubstr) {
					t.Errorf("[%s] concise missing %q:\n%s", tc.name, tc.wantSubstr, concise)
				}
				if strings.Contains(concise, "trapping") || strings.Contains(concise, "nominal") {
					t.Errorf("[%s] concise output must not expose raw thermal pressure:\n%s", tc.name, concise)
				}
				if !strings.Contains(verbose, "温度保护：") {
					t.Errorf("[%s] verbose must always include thermal line:\n%s", tc.name, verbose)
				}
			})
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

func TestPowerGuardConclusionsAcrossModesAndLanguages(t *testing.T) {
	for _, lang := range SupportedLanguages {
		t.Run(string(lang), func(t *testing.T) {
			t.Setenv("LID_AWAKE_LANG", string(lang))
			m := catalogFor(lang)
			sock, pwr, prb, _ := startTestDaemon(t, core.SystemSnapshot{
				PowerSource: core.PowerBattery, BatteryPercent: 18,
				LidState: core.LidOpen, ThermalPressure: core.ThermalNominal,
			})
			app := &App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}
			if code, _, stderr := runCLI(app, "enable", "--on", "battery"); code != ExitOK {
				t.Fatalf("enable: code=%d stderr=%q", code, stderr)
			}
			for _, tc := range []struct {
				name                     string
				power                    core.PowerSource
				battery                  int
				reason, next, diagnostic string
			}{
				{"low", core.PowerBattery, 18, fmt.Sprintf(m.StatusReasonConciseLowBatteryFmt, 18, 20), m.StatusNextLowBattery, "low-battery"},
				{"at_minimum", core.PowerBattery, 20, m.StatusReasonConciseLowBatteryPaused, m.StatusNextLowBattery, "low-battery"},
				{"waiting", core.PowerBattery, 22, m.StatusReasonConciseLowBatteryPaused, m.StatusNextLowBattery, "low-battery"},
				{"recovered", core.PowerBattery, 25, "", "", ""},
				{"ac", core.PowerAC, 80, "", "", ""},
				{"unknown", core.PowerUnknown, 80, m.StatusReasonConcisePowerUnknown, m.StatusNextConcisePowerUnknown, "on-battery"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					prb.set(core.SystemSnapshot{PowerSource: tc.power, BatteryPercent: tc.battery, LidState: core.LidOpen, ThermalPressure: core.ThermalNominal})
					code, concise, _ := runCLI(app, "status")
					vcode, verbose, _ := runCLI(app, "status", "--verbose")
					if code != ExitOK || vcode != code {
						t.Fatalf("exit codes %d, %d", code, vcode)
					}
					if tc.reason != "" {
						if !strings.Contains(concise, tc.reason) || !strings.Contains(verbose, strings.TrimSuffix(tc.reason, "\n")+" (") || !strings.Contains(verbose, tc.diagnostic) || !strings.Contains(verbose, tc.next) {
							t.Fatalf("conclusions differ:\n%s\n%s", concise, verbose)
						}
					} else if !strings.HasPrefix(concise, m.StatusLidWillNotSleep+"\n") || !strings.HasPrefix(verbose, m.StatusLidWillNotSleep) {
						t.Fatalf("expected awake:\n%s\n%s", concise, verbose)
					}
					if tc.name == "waiting" || tc.name == "at_minimum" {
						if strings.Contains(verbose, fmt.Sprintf(m.StatusReasonLowBatteryFmt, tc.battery, 20, 25)) {
							t.Fatal("old below-threshold claim in verbose")
						}
						if !strings.Contains(verbose, fmt.Sprintf(m.StatusLowBatteryDetailFmt, tc.battery, 20, 25)) {
							t.Fatal("missing battery diagnostics")
						}
					}
					if tc.power == core.PowerUnknown && (strings.Contains(verbose, m.StatusReasonOnBattery) || strings.Contains(verbose, m.StatusNextOnBattery)) {
						t.Fatal("unknown power uses battery-only explanation")
					}
					jcode, plain, jerr := runCLI(app, "status", "--json")
					jvcode, detailed, jverr := runCLI(app, "status", "--json", "--verbose")
					if jcode != jvcode || plain != detailed || jerr != jverr {
						t.Fatal("JSON or exit contract changed with verbose")
					}
				})
			}
		})
	}
}
