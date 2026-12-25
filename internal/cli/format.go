package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
)

// FormatStatusJSON serializes StatusReport as formatted JSON matching spec section 3.3.5.
func FormatStatusJSON(report core.StatusReport) (string, error) {
	if report.Desired.ActiveLeases == nil {
		report.Desired.ActiveLeases = []core.Lease{}
	}
	if report.Actual.ScreenLockPolicy.Mode == "" {
		report.Actual.ScreenLockPolicy.Mode = core.ScreenLockUnknown
	}
	if report.Actual.ThermalPressure == "" {
		report.Actual.ThermalPressure = core.ThermalUnknown
	}
	if report.Guardrails.Thermal.Pressure == "" {
		report.Guardrails.Thermal.Pressure = report.Actual.ThermalPressure
	}
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

// StatusWarnings returns user-facing warnings for human-readable commands.
// It intentionally has no effect on JSON output or exit codes.
func StatusWarnings(report core.StatusReport) []string {
	warnings := make([]string, 0, 4)
	if report.Actual.OriginalDisplaySleep == nil && report.Effective.DisplaySleep.State == core.DisplaySleepError {
		warnings = append(warnings, "无法自动确认原始 displaysleep 值，卸载可能无法还原；如需调整请手动执行 sudo pmset -a displaysleep <分钟>。")
	}
	if report.Effective.DisplaySleep.LastError != nil && *report.Effective.DisplaySleep.LastError != "" {
		warnings = append(warnings, fmt.Sprintf("显示睡眠设置操作失败：%s；请检查 pmset 状态。", *report.Effective.DisplaySleep.LastError))
	}
	if report.Effective.LockOnLidClose.FallbackWarning != nil && *report.Effective.LockOnLidClose.FallbackWarning != "" {
		warnings = append(warnings, fmt.Sprintf("主锁屏方式失败，已回退到 pmset displaysleepnow：%s", *report.Effective.LockOnLidClose.FallbackWarning))
	}
	if report.Effective.LockOnLidClose.LastOutcome != nil && *report.Effective.LockOnLidClose.LastOutcome == core.LockOutcomeFailed && report.Effective.LockOnLidClose.LastError != nil {
		warnings = append(warnings, fmt.Sprintf("最近一次合盖锁屏失败：%s", *report.Effective.LockOnLidClose.LastError))
	}
	if report.Effective.DriftDetected && !report.Effective.Awake {
		warnings = append(warnings, "检测到系统 SleepDisabled 漂移，自动重新施加失败；请检查 /var/log/lid-awake.log。")
	}
	if report.Guardrails.LowBatteryPaused {
		warnings = append(warnings, fmt.Sprintf("低电量护栏已暂停保活（当前 %d%%，恢复阈值 %d%%）。", report.Actual.BatteryPercent, report.Desired.ResumeBattery))
	}
	if report.Guardrails.Thermal.Active {
		pressure := report.Guardrails.Thermal.Pressure
		if pressure == "" {
			pressure = report.Actual.ThermalPressure
		}
		warnings = append(warnings, fmt.Sprintf("温度护栏已触发并锁定关闭（当前热压力：%s），不自动恢复；请待设备降温后运行 lid-awake enable 解除。", pressure))
	} else if report.Actual.DaemonRunning && report.Actual.ThermalPressure == core.ThermalUnknown {
		warnings = append(warnings, "无法读取系统热压力等级（已安全降级为 unknown），温度护栏暂未触发。")
	}
	return warnings
}

// FormatStatusText renders human-readable status output matching spec section 3.3.5.
func FormatStatusText(report core.StatusReport, now time.Time) string {
	var b strings.Builder

	// Line 1: Must directly answer whether lid close will sleep.
	if !report.WillSleepOnLidClose {
		line1 := "合盖后：不会睡眠"
		hasPolicy := report.Desired.Enabled
		leaseCount := len(report.Desired.ActiveLeases)
		switch {
		case hasPolicy && leaseCount > 0:
			line1 += fmt.Sprintf("（持久策略：已开启；活跃保活任务：%d 个）", leaseCount)
		case hasPolicy && report.Desired.ExpiresAt != nil:
			expLocal := report.Desired.ExpiresAt.Local()
			rem := report.Desired.ExpiresAt.Sub(now)
			line1 += fmt.Sprintf("（到期：%s，剩余 %s）", expLocal.Format("2006-01-02 15:04"), formatRemainingCN(rem))
		case hasPolicy && report.Desired.ExpiresAt == nil:
			line1 += "（一直生效直到 disable）"
		case leaseCount > 0:
			line1 += fmt.Sprintf("（活跃保活任务：%d 个）", leaseCount)
		}
		b.WriteString(line1 + "\n")
	} else {
		b.WriteString("合盖后：会睡眠\n")
	}

	// Reason & next step when applicable.
	if report.Effective.Reason != nil {
		switch *report.Effective.Reason {
		case core.ReasonDaemonStopped:
			b.WriteString("原因：后台服务未运行（daemon-stopped）\n")
			b.WriteString("下一步：运行 sudo lid-awake install 安装并启动服务\n")
		case core.ReasonThermal:
			pressure := report.Actual.ThermalPressure
			if pressure == "" {
				pressure = report.Guardrails.Thermal.Pressure
			}
			if pressure == "" {
				pressure = core.ThermalUnknown
			}
			if pressure.TriggersGuardrail() {
				b.WriteString(fmt.Sprintf("原因：当前热压力过高（%s），已触发温度保护并锁定关闭，不自动恢复（thermal）\n", pressure))
				b.WriteString("下一步：请待设备降温后重新运行 lid-awake enable\n")
			} else {
				b.WriteString(fmt.Sprintf("原因：已触发温度保护并锁定关闭（当前热压力：%s），不自动恢复（thermal）\n", pressure))
				b.WriteString("下一步：确认设备已降温后运行 lid-awake enable 重新开启\n")
			}
		case core.ReasonOnBattery:
			b.WriteString("原因：当前电池供电，策略为「仅接电源」（on-battery）\n")
			b.WriteString("下一步：接上电源后自动生效，或运行 lid-awake enable --on battery\n")
		case core.ReasonLowBattery:
			b.WriteString(fmt.Sprintf("原因：电量 %d%%，低于下限 %d%%（充回 %d%% 自动恢复）（low-battery）\n",
				report.Actual.BatteryPercent, report.Desired.MinBattery, report.Desired.ResumeBattery))
			b.WriteString("下一步：接通电源充电后自动恢复\n")
		case core.ReasonExpired:
			b.WriteString("原因：定时防睡已到期并自动失效（expired）\n")
			b.WriteString("下一步：如需继续防睡，请运行 lid-awake enable\n")
		case core.ReasonConfigDrift:
			if report.Effective.Awake {
				b.WriteString("原因：检测到系统 SleepDisabled 发生外部漂移，已自动重新施加（config-drift）\n")
			} else {
				b.WriteString("原因：检测到系统 SleepDisabled 发生外部漂移且重施加失败（config-drift）\n")
				b.WriteString("下一步：检查 /var/log/lid-awake.log 或重新运行 sudo lid-awake install\n")
			}
		}
	} else if report.Effective.DriftDetected {
		b.WriteString("原因：检测到系统 SleepDisabled 发生外部漂移，已自动重新施加（config-drift）\n")
	}

	// FileVault pre-login state_loaded notice (spec section 5.1).
	if report.Actual.DaemonRunning && !report.Actual.StateLoaded {
		b.WriteString("状态文件：用户目录尚未就绪，暂按安全默认运行，登录后自动加载对齐\n")
	}

	// Power, battery, lid & external display state.
	b.WriteString(fmt.Sprintf("电源：%s · 电量 %d%% · 盒盖：%s · 外接屏：%s\n",
		formatPowerSourceCN(report.Actual.PowerSource),
		report.Actual.BatteryPercent,
		formatLidStateCN(report.Actual.LidState),
		formatExternalDisplayCN(report.Actual.ExternalDisplay),
	))

	// Desired policy, display-sleep, lock-on-lid-close & active leases (when daemon is running).
	if report.Actual.DaemonRunning {
		b.WriteString(formatPolicyLine(report.Desired, now) + "\n")
		b.WriteString(formatDisplaySleepLine(report) + "\n")
		b.WriteString(formatLockOnLidCloseLine(report) + "\n")

		if len(report.Desired.ActiveLeases) == 0 {
			b.WriteString("保活任务：无\n")
		} else {
			b.WriteString(fmt.Sprintf("保活任务（%d 个）：\n", len(report.Desired.ActiveLeases)))
			for _, lease := range report.Desired.ActiveLeases {
				mode := "前台"
				if lease.Detached {
					mode = "后台"
				}
				pidPart := fmt.Sprintf("PID %d", lease.PID)
				if lease.ChildPID != nil && *lease.ChildPID > 0 {
					if lease.Detached {
						pidPart = fmt.Sprintf("PID %d (wrapper %d)", *lease.ChildPID, lease.PID)
					} else {
						pidPart = fmt.Sprintf("PID %d (cli %d)", *lease.ChildPID, lease.PID)
					}
				}
				b.WriteString(fmt.Sprintf("  - %s [%s] %s · %s\n", lease.ID, mode, pidPart, lease.Command))
				if overrides := FormatLeasePolicyOverrides(lease.Policy); overrides != "" {
					b.WriteString(fmt.Sprintf("    策略覆盖：%s\n", overrides))
				}
				if lease.Detached {
					logStr := ""
					if lease.LogPath != nil {
						logStr = *lease.LogPath
					}
					b.WriteString(fmt.Sprintf("    日志：%s · 停止：lid-awake lease stop %s\n", logStr, lease.ID))
				} else {
					b.WriteString(fmt.Sprintf("    停止：lid-awake lease stop %s\n", lease.ID))
				}
			}
		}
	}

	// Thermal guardrail line (spec section 3.3.5).
	b.WriteString(formatThermalLine(report) + "\n")
	return b.String()
}

func formatThermalLine(report core.StatusReport) string {
	th := report.Guardrails.Thermal
	pressure := th.Pressure
	if pressure == "" {
		pressure = report.Actual.ThermalPressure
	}
	if pressure == "" {
		pressure = core.ThermalUnknown
	}
	if !report.Actual.DaemonRunning {
		return fmt.Sprintf("温度保护：已启用（后台服务未运行；当前热压力：%s）", pressure)
	}
	if th.Active {
		if pressure.TriggersGuardrail() {
			return fmt.Sprintf("温度保护：已触发并锁定（当前热压力：%s；已关闭防睡且不自动恢复，降温后需运行 lid-awake enable）", pressure)
		}
		return fmt.Sprintf("温度保护：已触发并锁定（当前热压力：%s；仍保持关闭且不自动恢复，请运行 lid-awake enable 解除）", pressure)
	}
	if pressure == core.ThermalUnknown {
		return "温度保护：已启用（当前热压力：unknown，读取失败已安全降级；heavy 及以上自动关闭并锁定）"
	}
	return fmt.Sprintf("温度保护：已启用（当前热压力：%s；heavy 及以上自动关闭并锁定）", pressure)
}

func formatDisplaySleepLine(report core.StatusReport) string {
	ds := report.Effective.DisplaySleep
	cfgMins := ds.TargetMinutes
	curStr := "未知"
	if report.Actual.DisplaySleepMinutes != nil {
		curStr = fmt.Sprintf("%d 分钟", *report.Actual.DisplaySleepMinutes)
	}

	switch ds.State {
	case core.DisplaySleepDisabled:
		return fmt.Sprintf("合盖熄屏：不主动熄灭（display-sleep=0，保留系统现状 %s）", curStr)
	case core.DisplaySleepInactive:
		return fmt.Sprintf("合盖熄屏：%d 分钟后熄屏（未激活：当前会睡眠）", cfgMins)
	case core.DisplaySleepSkippedExternal:
		return fmt.Sprintf("合盖熄屏：%d 分钟后熄屏（已跳过：检测到外接显示器，保留 displaysleep=%s）", cfgMins, curStr)
	case core.DisplaySleepActive:
		detail := fmt.Sprintf("生效中，当前 displaysleep=%s", curStr)
		if report.Actual.OriginalDisplaySleep != nil {
			detail += fmt.Sprintf("，原值 AC %d / 电池 %d 分钟",
				report.Actual.OriginalDisplaySleep.AC, report.Actual.OriginalDisplaySleep.Battery)
		}
		if ds.DriftDetected {
			detail += "，检测到漂移已自动自愈"
		}
		return fmt.Sprintf("合盖熄屏：%d 分钟后熄屏（%s）", cfgMins, detail)
	case core.DisplaySleepError:
		errMsg := "未知错误"
		if ds.LastError != nil && *ds.LastError != "" {
			errMsg = *ds.LastError
		}
		return fmt.Sprintf("合盖熄屏：%d 分钟后熄屏（异常：%s）", cfgMins, errMsg)
	default: // armed
		return fmt.Sprintf("合盖熄屏：%d 分钟后熄屏（就绪，当前系统 displaysleep=%s）", cfgMins, curStr)
	}
}

func formatLockOnLidCloseLine(report core.StatusReport) string {
	lk := report.Effective.LockOnLidClose
	switch lk.State {
	case core.LockStateDisabled:
		return "合盖锁屏：关闭（lock-on-lid-close=off）"
	case core.LockStateInactive:
		return "合盖锁屏：开启（未激活：当前会睡眠）"
	case core.LockStateSkippedExternal:
		return "合盖锁屏：开启（已跳过：检测到外接显示器）"
	default: // armed
		if lk.FallbackWarning != nil && *lk.FallbackWarning != "" {
			return fmt.Sprintf("合盖锁屏：开启（最近回退 pmset displaysleepnow；警告：%s）", *lk.FallbackWarning)
		}
		if lk.LastOutcome != nil && *lk.LastOutcome == core.LockOutcomeFailed && lk.LastError != nil {
			return fmt.Sprintf("合盖锁屏：开启（最近触发失败：%s）", *lk.LastError)
		}
		if lk.LastTriggeredAt != nil && lk.LastOutcome != nil {
			ts := lk.LastTriggeredAt.Local().Format("2006-01-02 15:04")
			switch *lk.LastOutcome {
			case core.LockOutcomeLocked:
				return fmt.Sprintf("合盖锁屏：开启（就绪，最近触发：%s，方式：SACLockScreenImmediate）", ts)
			case core.LockOutcomeFallbackLocked:
				return fmt.Sprintf("合盖锁屏：开启（就绪，最近触发：%s，方式：pmset displaysleepnow）", ts)
			case core.LockOutcomeSkippedNoConsoleUser:
				return fmt.Sprintf("合盖锁屏：开启（就绪，最近合盖无活跃图形登录用户已跳过，系统锁屏策略：%s）",
					formatScreenLockPolicyCN(report.Actual.ScreenLockPolicy))
			case core.LockOutcomeSkippedCooldown:
				return fmt.Sprintf("合盖锁屏：开启（就绪，最近合盖处于防抖冷却期已跳过，系统锁屏策略：%s）",
					formatScreenLockPolicyCN(report.Actual.ScreenLockPolicy))
			}
		}
		return fmt.Sprintf("合盖锁屏：开启（就绪，系统锁屏策略：%s）", formatScreenLockPolicyCN(report.Actual.ScreenLockPolicy))
	}
}

func formatExternalDisplayCN(ext *bool) string {
	if ext == nil {
		return "未知"
	}
	if *ext {
		return "已连接"
	}
	return "无"
}

func formatScreenLockPolicyCN(p core.ScreenLockPolicy) string {
	switch p.Mode {
	case core.ScreenLockImmediate:
		return "立即"
	case core.ScreenLockDelay:
		return fmt.Sprintf("延迟 %d 秒", p.DelaySeconds)
	case core.ScreenLockOff:
		return "关闭"
	default:
		return "未知"
	}
}

func formatPolicyLine(d core.DesiredStatus, now time.Time) string {
	var cond string
	if d.On == core.OnBattery {
		cond = fmt.Sprintf("插电及电池供电（--on battery，下限 %d%% / 恢复 %d%%）", d.MinBattery, d.ResumeBattery)
	} else {
		cond = "仅接电源（--on ac）"
	}

	leaseBatteryOverride := false
	for _, l := range d.ActiveLeases {
		if l.Policy.On != nil && *l.Policy.On == core.OnBattery {
			leaseBatteryOverride = true
			break
		}
	}

	if !d.Enabled {
		if leaseBatteryOverride && d.On != core.OnBattery {
			return fmt.Sprintf("生效条件：未开启（配置：%s；活跃租约覆盖含 --on battery）", cond)
		}
		return fmt.Sprintf("生效条件：未开启（配置：%s）", cond)
	}
	if d.ExpiresAt == nil {
		if d.On == core.OnAC {
			if leaseBatteryOverride {
				return "生效条件：仅接电源（--on ac，一直生效直到 disable；活跃租约覆盖含 --on battery）"
			}
			return "生效条件：仅接电源（--on ac，一直生效直到 disable）"
		}
		return fmt.Sprintf("生效条件：插电及电池供电（--on battery，下限 %d%% / 恢复 %d%%，一直生效直到 disable）", d.MinBattery, d.ResumeBattery)
	}
	rem := d.ExpiresAt.Sub(now)
	expLocal := d.ExpiresAt.Local().Format("2006-01-02 15:04")
	if leaseBatteryOverride && d.On != core.OnBattery {
		return fmt.Sprintf("生效条件：%s · 到期：%s（剩余 %s；活跃租约覆盖含 --on battery）", cond, expLocal, formatRemainingCN(rem))
	}
	return fmt.Sprintf("生效条件：%s · 到期：%s（剩余 %s）", cond, expLocal, formatRemainingCN(rem))
}

func formatPowerSourceCN(src core.PowerSource) string {
	switch src {
	case core.PowerAC:
		return "AC 供电"
	case core.PowerBattery:
		return "电池供电"
	default:
		return "未知"
	}
}

func formatLidStateCN(lid core.LidState) string {
	switch lid {
	case core.LidOpen:
		return "打开"
	case core.LidClosed:
		return "合上"
	default:
		return "未知"
	}
}

func formatRemainingCN(d time.Duration) string {
	if d <= 0 {
		return "不足 1 分钟"
	}
	totalMinutes := int(d.Round(time.Minute) / time.Minute)
	if totalMinutes < 1 {
		return "不足 1 分钟"
	}
	hours := totalMinutes / 60
	mins := totalMinutes % 60
	switch {
	case hours > 0 && mins > 0:
		return fmt.Sprintf("%d 小时 %d 分", hours, mins)
	case hours > 0:
		return fmt.Sprintf("%d 小时", hours)
	default:
		return fmt.Sprintf("%d 分", mins)
	}
}

// FormatConfigText formats `lid-awake config get` output (spec section 3.3.3).
func FormatConfigText(cfg core.ConfigView) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("enabled:            %t\n", cfg.Enabled))
	b.WriteString(fmt.Sprintf("on:                 %s\n", cfg.On))
	b.WriteString(fmt.Sprintf("min_battery:        %d%% (恢复阈值: %d%%)\n", cfg.MinBattery, cfg.ResumeBattery))
	if cfg.DisplaySleep == 0 {
		b.WriteString("display_sleep:      0 分钟 (不主动熄灭)\n")
	} else {
		b.WriteString(fmt.Sprintf("display_sleep:      %d 分钟 (0 = 不主动熄灭)\n", cfg.DisplaySleep))
	}
	lockVal := "off"
	if cfg.LockOnLidClose {
		lockVal = "on"
	}
	b.WriteString(fmt.Sprintf("lock_on_lid_close:  %s\n", lockVal))
	if cfg.ExpiresAt == nil {
		b.WriteString("expires_at:         null (一直生效直到 disable)\n")
	} else {
		b.WriteString(fmt.Sprintf("expires_at:         %s\n", cfg.ExpiresAt.UTC().Format(time.RFC3339)))
	}
	return b.String()
}

// FormatLeasePolicyOverrides renders non-nil per-lease policy overrides as CLI flags (e.g. "--on battery, --display-sleep 0").
// Returns empty string when all fields inherit global configuration.
func FormatLeasePolicyOverrides(p core.LeasePolicy) string {
	var parts []string
	if p.On != nil {
		parts = append(parts, fmt.Sprintf("--on %s", *p.On))
	}
	if p.DisplaySleep != nil {
		parts = append(parts, fmt.Sprintf("--display-sleep %d", *p.DisplaySleep))
	}
	if p.LockOnLidClose != nil {
		val := "off"
		if *p.LockOnLidClose {
			val = "on"
		}
		parts = append(parts, fmt.Sprintf("--lock-on-lid-close %s", val))
	}
	return strings.Join(parts, ", ")
}

// FormatLeaseListJSON serializes LeaseListResult as formatted JSON matching spec section 3.3.8.
func FormatLeaseListJSON(res core.LeaseListResult) (string, error) {
	if res.SchemaVersion == 0 {
		res.SchemaVersion = core.SchemaVersion
	}
	if res.Leases == nil {
		res.Leases = []core.Lease{}
	}
	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

// FormatLeaseListText renders human-readable `lid-awake lease list` output matching spec section 3.3.8.
func FormatLeaseListText(res core.LeaseListResult) string {
	if len(res.Leases) == 0 {
		return "当前无活跃保活租约。\n"
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("活跃保活租约（%d 个）：\n", len(res.Leases)))
	for _, lease := range res.Leases {
		mode := "前台"
		if lease.Detached {
			mode = "后台"
		}
		pidPart := fmt.Sprintf("PID %d", lease.PID)
		if lease.ChildPID != nil && *lease.ChildPID > 0 {
			if lease.Detached {
				pidPart = fmt.Sprintf("PID %d (wrapper %d)", *lease.ChildPID, lease.PID)
			} else {
				pidPart = fmt.Sprintf("PID %d (cli %d)", *lease.ChildPID, lease.PID)
			}
		}
		b.WriteString(fmt.Sprintf("  - %s [%s] %s · %s\n", lease.ID, mode, pidPart, lease.Command))

		startedStr := lease.StartedAt.Local().Format("2006-01-02 15:04:05")
		if overrides := FormatLeasePolicyOverrides(lease.Policy); overrides != "" {
			b.WriteString(fmt.Sprintf("    启动时间：%s · 策略覆盖：%s\n", startedStr, overrides))
		} else {
			b.WriteString(fmt.Sprintf("    启动时间：%s · 策略：继承全局\n", startedStr))
		}
		if lease.Detached && lease.LogPath != nil && *lease.LogPath != "" {
			b.WriteString(fmt.Sprintf("    日志：%s\n", *lease.LogPath))
		}
		b.WriteString(fmt.Sprintf("    停止：lid-awake lease stop %s\n", lease.ID))
	}
	return b.String()
}
