package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
)

// FormatStatusJSON serializes StatusReport as formatted JSON matching spec section 3.3.5.
func FormatStatusJSON(report core.StatusReport) (string, error) {
	if report.Desired.ActiveLeases == nil {
		report.Desired.ActiveLeases = []core.Lease{}
	}
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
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

	// Power, battery & lid state.
	b.WriteString(fmt.Sprintf("电源：%s · 电量 %d%% · 盒盖：%s\n",
		formatPowerSourceCN(report.Actual.PowerSource),
		report.Actual.BatteryPercent,
		formatLidStateCN(report.Actual.LidState),
	))

	// Desired policy & active leases (only when daemon is running).
	if report.Actual.DaemonRunning {
		b.WriteString(formatPolicyLine(report.Desired, now) + "\n")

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
				if lease.Detached {
					logStr := ""
					if lease.LogPath != nil {
						logStr = *lease.LogPath
					}
					b.WriteString(fmt.Sprintf("    日志：%s · 停止：kill %d\n", logStr, lease.PID))
				}
			}
		}
	}

	// Fixed thermal disclaimer line.
	b.WriteString("温度保护：不含（MVP 不提供）\n")
	return b.String()
}

func formatPolicyLine(d core.DesiredStatus, now time.Time) string {
	var cond string
	if d.On == core.OnBattery {
		cond = fmt.Sprintf("插电及电池供电（--on battery，下限 %d%% / 恢复 %d%%）", d.MinBattery, d.ResumeBattery)
	} else {
		cond = "仅接电源（--on ac）"
	}

	if !d.Enabled {
		return fmt.Sprintf("生效条件：未开启（配置：%s）", cond)
	}
	if d.ExpiresAt == nil {
		if d.On == core.OnAC {
			return "生效条件：仅接电源（--on ac，一直生效直到 disable）"
		}
		return fmt.Sprintf("生效条件：插电及电池供电（--on battery，下限 %d%% / 恢复 %d%%，一直生效直到 disable）", d.MinBattery, d.ResumeBattery)
	}
	rem := d.ExpiresAt.Sub(now)
	expLocal := d.ExpiresAt.Local().Format("2006-01-02 15:04")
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
	b.WriteString(fmt.Sprintf("enabled:        %t\n", cfg.Enabled))
	b.WriteString(fmt.Sprintf("on:             %s\n", cfg.On))
	b.WriteString(fmt.Sprintf("min_battery:    %d%% (恢复阈值: %d%%)\n", cfg.MinBattery, cfg.ResumeBattery))
	if cfg.ExpiresAt == nil {
		b.WriteString("expires_at:     null (一直生效直到 disable)\n")
	} else {
		b.WriteString(fmt.Sprintf("expires_at:     %s\n", cfg.ExpiresAt.UTC().Format(time.RFC3339)))
	}
	return b.String()
}
