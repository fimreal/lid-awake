package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/daemon"
	"git.epurs.com/agentteams/lid-awake/internal/install"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
	"git.epurs.com/agentteams/lid-awake/internal/store"
	"git.epurs.com/agentteams/lid-awake/internal/sys"
	"git.epurs.com/agentteams/lid-awake/internal/version"
)

const (
	ExitOK         = 0
	ExitRuntime    = 1
	ExitInvalidArg = 2
	ExitEnvOrPerm  = 3

	internalLockScreenCmd = "__lock-screen"
)

// App encapsulates CLI execution with injectable IO and dependencies for clean testing.
type App struct {
	Stdin         io.Reader
	Stdout        io.Writer
	Stderr        io.Writer
	SocketPath    string
	BootstrapPath string
	LogDir        string
	Executable    string

	Clock           core.Clock
	Power           core.PowerController
	Display         core.DisplayController
	Probe           core.SystemProbe
	PolicyProbe     core.ScreenLockPolicyProbe
	ConsoleUser     core.ConsoleUserResolver
	ScreenLocker    core.ScreenLocker
	LidWatcher      core.LidEventWatcher
	ThermalWatcher  core.ThermalEventWatcher
	LeaseTerminator core.LeaseTerminator
	LockImmediateFn func() error
	InstallDeps     *install.Deps
	UpgradeDeps     *UpgradeDeps
}

// NewApp returns an App configured with production defaults.
func NewApp() *App {
	sock := os.Getenv("LID_AWAKE_SOCKET")
	if sock == "" {
		sock = ipc.DefaultSocketPath
	}
	return &App{
		Stdin:           os.Stdin,
		Stdout:          os.Stdout,
		Stderr:          os.Stderr,
		SocketPath:      sock,
		BootstrapPath:   store.DefaultBootstrapPath,
		Clock:           sys.RealClock{},
		Power:           sys.NewPMSetPowerController(nil),
		Display:         sys.NewPMSetDisplayController(nil),
		Probe:           sys.NewMacSystemProbe(nil),
		PolicyProbe:     sys.NewMacScreenLockPolicyProbe(nil),
		ConsoleUser:     sys.NewMacConsoleUserResolver(nil),
		LockImmediateFn: sys.LockScreenImmediate,
	}
}

func (a *App) socketPath() string {
	if a.SocketPath != "" {
		return a.SocketPath
	}
	return ipc.DefaultSocketPath
}

func (a *App) bootstrapPath() string {
	if a.BootstrapPath != "" {
		return a.BootstrapPath
	}
	return store.DefaultBootstrapPath
}

func (a *App) now() time.Time {
	if a.Clock != nil {
		return a.Clock.Now()
	}
	return time.Now()
}

// Run executes args (excluding argv[0]) and returns the process exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		_, _ = io.WriteString(a.Stdout, rootHelp)
		return ExitOK
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help":
		_, _ = io.WriteString(a.Stdout, rootHelp)
		return ExitOK
	case "help":
		return a.cmdHelp(rest)
	case "enable":
		return a.cmdEnable(ctx, rest)
	case "disable":
		return a.cmdDisable(ctx, rest)
	case "run":
		return a.cmdRun(ctx, rest)
	case "lease":
		return a.cmdLease(ctx, rest)
	case "status":
		return a.cmdStatus(ctx, rest)
	case "config":
		return a.cmdConfig(ctx, rest)
	case "install":
		return a.cmdInstall(ctx, rest)
	case "uninstall":
		return a.cmdUninstall(ctx, rest)
	case "version":
		return a.cmdVersion(rest)
	case "upgrade", "update":
		return a.cmdUpgrade(ctx, rest)
	case "reset":
		return a.cmdReset(rest)
	case "daemon":
		return a.cmdDaemon(ctx, rest)
	case internalLockScreenCmd:
		return a.cmdInternalLockScreen(rest)
	case internalDetachStage1Cmd:
		return a.cmdDetachStage1(rest)
	case internalDetachWrapperCmd:
		return a.cmdDetachWrapper(ctx, rest)
	default:
		_, _ = fmt.Fprintf(a.Stderr, "参数错误：未知命令 %q。运行 lid-awake help 查看可用命令。\n", cmd)
		return ExitInvalidArg
	}
}

func (a *App) cmdHelp(args []string) int {
	if len(args) == 0 {
		_, _ = io.WriteString(a.Stdout, rootHelp)
		return ExitOK
	}
	if len(args) > 1 {
		_, _ = fmt.Fprintln(a.Stderr, "参数错误：help 最多接受一个子命令名。用法：lid-awake help [cmd]")
		return ExitInvalidArg
	}
	if args[0] == "-h" || args[0] == "--help" {
		_, _ = io.WriteString(a.Stdout, rootHelp)
		return ExitOK
	}
	txt, err := CommandHelp(args[0])
	if err != nil {
		_, _ = fmt.Fprintln(a.Stderr, err.Error())
		return ExitInvalidArg
	}
	_, _ = io.WriteString(a.Stdout, txt)
	return ExitOK
}

func (a *App) cmdEnable(ctx context.Context, args []string) int {
	on := core.OnAC
	forStr := ""

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			_, _ = io.WriteString(a.Stdout, enableHelp)
			return ExitOK
		case arg == "--on":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(a.Stderr, "参数错误：--on 缺少参数值（可选值：ac | battery）。")
				return ExitInvalidArg
			}
			i++
			on = core.OnPolicy(args[i])
		case strings.HasPrefix(arg, "--on="):
			on = core.OnPolicy(strings.TrimPrefix(arg, "--on="))
		case arg == "--for":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(a.Stderr, "参数错误：--for 缺少时长参数，例如：--for 2h")
				return ExitInvalidArg
			}
			i++
			forStr = args[i]
		case strings.HasPrefix(arg, "--for="):
			forStr = strings.TrimPrefix(arg, "--for=")
		case arg == "--duration" || strings.HasPrefix(arg, "--duration="):
			_, _ = fmt.Fprintln(a.Stderr, "参数错误：不支持 --duration，请使用 --for <duration>。")
			return ExitInvalidArg
		case arg == "--on-battery" || strings.HasPrefix(arg, "--on-battery=") || arg == "--allow-battery" || strings.HasPrefix(arg, "--allow-battery="):
			_, _ = fmt.Fprintln(a.Stderr, "参数错误：不支持该参数，请使用 --on battery。")
			return ExitInvalidArg
		case arg == "--min-battery" || strings.HasPrefix(arg, "--min-battery="):
			_, _ = fmt.Fprintln(a.Stderr, "参数错误：enable 不接受 --min-battery，请使用：lid-awake config set min-battery <pct>")
			return ExitInvalidArg
		case arg == "--display-sleep" || strings.HasPrefix(arg, "--display-sleep="):
			_, _ = fmt.Fprintln(a.Stderr, "参数错误：enable 不接受 --display-sleep，请使用：lid-awake config set display-sleep <分钟>")
			return ExitInvalidArg
		case arg == "--lock-on-lid-close" || strings.HasPrefix(arg, "--lock-on-lid-close="):
			_, _ = fmt.Fprintln(a.Stderr, "参数错误：enable 不接受 --lock-on-lid-close，请使用：lid-awake config set lock-on-lid-close <on|off>")
			return ExitInvalidArg
		default:
			_, _ = fmt.Fprintf(a.Stderr, "参数错误：enable 不支持参数 %q。运行 lid-awake enable --help 查看用法。\n", arg)
			return ExitInvalidArg
		}
	}

	if !on.Valid() {
		_, _ = fmt.Fprintf(a.Stderr, "参数错误：--on 仅支持 ac 或 battery，收到 %q。\n", on)
		return ExitInvalidArg
	}
	if forStr != "" {
		d, err := time.ParseDuration(forStr)
		if err != nil || d <= 0 {
			_, _ = fmt.Fprintf(a.Stderr, "参数错误：--for 必须为大于 0 的合法时长（如 30m、2h、1h30m），收到 %q。\n", forStr)
			return ExitInvalidArg
		}
	}

	client := ipc.NewClient(a.socketPath())
	report, err := client.Enable(ctx, on, forStr)
	if err != nil {
		return a.handleClientError("开启防睡策略失败", err)
	}

	// Spec section 3.3.1: thermal guardrail re-triggered immediately on enable while still >= heavy.
	if report.Effective.Reason != nil && *report.Effective.Reason == core.ReasonThermal {
		_, _ = fmt.Fprintf(a.Stdout, "! 当前热压力过高（%s），温度护栏已触发并锁定关闭；请待设备降温后重新运行 lid-awake enable。\n",
			report.Actual.ThermalPressure)
		a.printStatusWarnings(report)
		return ExitOK
	}
	// Spec section 3.3.1: on battery with --on ac succeeds (exit 0) and prints clear guidance.
	if report.Effective.Reason != nil && *report.Effective.Reason == core.ReasonOnBattery {
		_, _ = fmt.Fprintln(a.Stdout, "✓ 已开启策略，但当前电池供电暂不生效；接通电源后自动生效，或运行 lid-awake enable --on battery")
		a.printStatusWarnings(report)
		return ExitOK
	}
	if report.Effective.Reason != nil && *report.Effective.Reason == core.ReasonLowBattery {
		_, _ = fmt.Fprintf(a.Stdout, "! 已开启策略（--on battery），但当前电量 %d%% 低于下限 %d%% 暂不生效；充回 %d%% 自动恢复。\n",
			report.Actual.BatteryPercent, report.Desired.MinBattery, report.Desired.ResumeBattery)
		a.printStatusWarnings(report)
		return ExitOK
	}

	if report.Desired.ExpiresAt != nil {
		_, _ = fmt.Fprintf(a.Stdout, "✓ 已开启合盖防睡（--on %s，到期：%s）。\n",
			report.Desired.On, report.Desired.ExpiresAt.Local().Format("2006-01-02 15:04"))
	} else {
		_, _ = fmt.Fprintf(a.Stdout, "✓ 已开启合盖防睡（--on %s，一直生效直到 disable）。\n", report.Desired.On)
	}
	a.printStatusWarnings(report)
	return ExitOK
}

func (a *App) cmdDisable(ctx context.Context, args []string) int {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			_, _ = io.WriteString(a.Stdout, disableHelp)
			return ExitOK
		}
		_, _ = fmt.Fprintf(a.Stderr, "参数错误：disable 不支持参数 %q。\n", arg)
		return ExitInvalidArg
	}

	client := ipc.NewClient(a.socketPath())
	report, err := client.Disable(ctx)
	if err != nil {
		return a.handleClientError("关闭防睡策略失败", err)
	}

	if n := len(report.Desired.ActiveLeases); n > 0 {
		_, _ = fmt.Fprintf(a.Stdout, "! 已关闭持久策略，但当前仍有 %d 个 run 任务正在保活，任务结束后将恢复合盖睡眠。\n", n)
		_, _ = fmt.Fprintf(a.Stderr, "警告：仍有 %d 个活跃保活租约，合盖防睡尚未完全关闭。运行 lid-awake lease list 查看。\n", n)
		a.printStatusWarnings(report)
		return ExitOK
	}
	_, _ = fmt.Fprintln(a.Stdout, "✓ 已关闭合盖防睡，已恢复默认合盖睡眠。")
	a.printStatusWarnings(report)
	return ExitOK
}

func (a *App) cmdConfig(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, _ = io.WriteString(a.Stdout, configHelp)
		return ExitOK
	}

	sub := args[0]
	rest := args[1:]

	switch sub {
	case "get":
		for _, arg := range rest {
			if arg == "-h" || arg == "--help" {
				_, _ = io.WriteString(a.Stdout, configHelp)
				return ExitOK
			}
			_, _ = fmt.Fprintf(a.Stderr, "参数错误：config get 不接受额外参数 %q。\n", arg)
			return ExitInvalidArg
		}
		client := ipc.NewClient(a.socketPath())
		cfg, err := client.ConfigGet(ctx)
		if err != nil {
			return a.handleClientError("读取配置失败", err)
		}
		_, _ = io.WriteString(a.Stdout, FormatConfigText(cfg))
		return ExitOK

	case "set":
		for _, arg := range rest {
			if arg == "-h" || arg == "--help" {
				_, _ = io.WriteString(a.Stdout, configHelp)
				return ExitOK
			}
		}
		if len(rest) != 2 {
			_, _ = fmt.Fprintln(a.Stderr, "参数错误：用法为 lid-awake config set <min-battery|display-sleep|lock-on-lid-close> <value>。")
			return ExitInvalidArg
		}
		key, val := rest[0], rest[1]
		client := ipc.NewClient(a.socketPath())

		switch key {
		case ipc.ConfigKeyMinBattery:
			pct, err := strconv.Atoi(val)
			if err != nil || !core.ValidateMinBattery(pct) {
				_, _ = fmt.Fprintf(a.Stderr, "参数错误：min-battery 必须为 %d..%d 之间的整数，收到 %q。例：lid-awake config set min-battery 20\n",
					core.MinBatteryLow, core.MinBatteryHigh, val)
				return ExitInvalidArg
			}
			cfg, err := client.ConfigSetMinBattery(ctx, pct)
			if err != nil {
				return a.handleClientError("更新配置失败", err)
			}
			_, _ = fmt.Fprintf(a.Stdout, "已更新 min-battery = %d%%（恢复阈值自动为 %d%%）。\n", cfg.MinBattery, cfg.ResumeBattery)
			return ExitOK

		case ipc.ConfigKeyDisplaySleep:
			mins, err := strconv.Atoi(val)
			if err != nil || !core.ValidateDisplaySleep(mins) {
				_, _ = fmt.Fprintf(a.Stderr, "参数错误：display-sleep 必须为 %d..%d 之间的整数（单位分钟，0 表示不主动熄灭）。例：lid-awake config set display-sleep 1\n",
					core.DisplaySleepMin, core.DisplaySleepMax)
				return ExitInvalidArg
			}
			cfg, err := client.ConfigSetDisplaySleep(ctx, mins)
			if err != nil {
				return a.handleClientError("更新配置失败", err)
			}
			if cfg.DisplaySleep == 0 {
				_, _ = fmt.Fprintln(a.Stdout, "已更新 display-sleep = 0（不主动熄灭，保留系统现状）。")
			} else {
				_, _ = fmt.Fprintf(a.Stdout, "已更新 display-sleep = %d 分钟。\n", cfg.DisplaySleep)
			}
			return ExitOK

		case ipc.ConfigKeyLockOnLidClose:
			if val != "on" && val != "off" {
				_, _ = fmt.Fprintln(a.Stderr, "参数错误：lock-on-lid-close 仅支持 on 或 off。例：lid-awake config set lock-on-lid-close on")
				return ExitInvalidArg
			}
			cfg, err := client.ConfigSetLockOnLidClose(ctx, val == "on")
			if err != nil {
				return a.handleClientError("更新配置失败", err)
			}
			if cfg.LockOnLidClose {
				_, _ = fmt.Fprintln(a.Stdout, "已更新 lock-on-lid-close = on（合盖保活时自动锁屏）。")
			} else {
				_, _ = fmt.Fprintln(a.Stdout, "已更新 lock-on-lid-close = off（合盖保活时不自动锁屏）。")
			}
			return ExitOK

		default:
			_, _ = fmt.Fprintf(a.Stderr, "参数错误：不支持的配置键 %q（支持：min-battery、display-sleep、lock-on-lid-close）。\n", key)
			return ExitInvalidArg
		}

	default:
		_, _ = fmt.Fprintf(a.Stderr, "参数错误：未知 config 子命令 %q（仅支持 get / set）。\n", sub)
		return ExitInvalidArg
	}
}

func (a *App) cmdStatus(ctx context.Context, args []string) int {
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			_, _ = io.WriteString(a.Stdout, statusHelp)
			return ExitOK
		case "--json":
			asJSON = true
		default:
			_, _ = fmt.Fprintf(a.Stderr, "参数错误：status 不支持参数 %q。\n", arg)
			return ExitInvalidArg
		}
	}

	client := ipc.NewClient(a.socketPath())
	report, err := client.Status(ctx)
	exitCode := ExitOK
	if err != nil {
		if !ipc.IsDaemonUnavailable(err) {
			var remErr *ipc.RemoteError
			if errors.As(err, &remErr) && remErr.Code == ipc.ErrCodeUnauthorized {
				_, _ = fmt.Fprintln(a.Stderr, "权限不足：无法验证当前本地用户身份（LOCAL_PEERCRED 校验失败）。")
				return ExitEnvOrPerm
			}
			_, _ = fmt.Fprintf(a.Stderr, "查询状态失败：%v\n", err)
			return ExitRuntime
		}
		// Daemon unreachable: read local read-only system state directly and exit 3 (spec section 3.3.5).
		report = a.offlineStatus(ctx)
		exitCode = ExitEnvOrPerm
	}

	if asJSON {
		out, mErr := FormatStatusJSON(report)
		if mErr != nil {
			_, _ = fmt.Fprintf(a.Stderr, "序列化状态 JSON 失败：%v\n", mErr)
			return ExitRuntime
		}
		_, _ = io.WriteString(a.Stdout, out)
		return exitCode
	}

	_, _ = io.WriteString(a.Stdout, FormatStatusText(report, a.now()))
	a.printStatusWarnings(report)
	return exitCode
}

// printStatusWarnings keeps operational warnings out of machine-readable output.
func (a *App) printStatusWarnings(report core.StatusReport) {
	for _, warning := range StatusWarnings(report) {
		_, _ = fmt.Fprintf(a.Stderr, "警告：%s\n", warning)
	}
}

func (a *App) offlineStatus(ctx context.Context) core.StatusReport {
	snap := core.SystemSnapshot{
		PowerSource:     core.PowerUnknown,
		BatteryPercent:  0,
		LidState:        core.LidUnknown,
		ExternalDisplay: nil,
		ThermalPressure: core.ThermalUnknown,
	}
	if a.Probe != nil {
		if s, err := a.Probe.Snapshot(ctx); err == nil {
			snap = s
		}
	}
	if snap.ThermalPressure == "" {
		snap.ThermalPressure = core.ThermalUnknown
	}
	sleepDisabled := false
	if a.Power != nil {
		if sd, err := a.Power.GetSleepDisabled(ctx); err == nil {
			sleepDisabled = sd
		}
	}
	var displaySleepMinutes *int
	if a.Display != nil {
		if mins, err := a.Display.GetDisplaySleep(ctx); err == nil {
			v := mins
			displaySleepMinutes = &v
		}
	}
	screenLockPolicy := core.ScreenLockPolicy{
		Mode:         core.ScreenLockUnknown,
		DelaySeconds: 0,
	}
	if a.PolicyProbe != nil {
		if p, err := a.PolicyProbe.GetScreenLockPolicy(ctx, nil); err == nil && p.Mode != "" {
			screenLockPolicy = p
		}
	}

	reason := core.ReasonDaemonStopped
	return core.StatusReport{
		SchemaVersion:       core.SchemaVersion,
		WillSleepOnLidClose: !sleepDisabled,
		Effective: core.EffectiveStatus{
			Awake:         false,
			Reason:        &reason,
			DriftDetected: false,
			LastDriftAt:   nil,
			DisplaySleep: core.EffectiveDisplaySleep{
				Managed:       false,
				TargetMinutes: core.DefaultDisplaySleep,
				State:         core.DisplaySleepInactive,
				DriftDetected: false,
				LastError:     nil,
			},
			LockOnLidClose: core.EffectiveLockOnLidClose{
				State: core.LockStateInactive,
			},
		},
		Desired: core.DesiredStatus{
			Enabled:        false,
			On:             core.OnAC,
			MinBattery:     core.DefaultMinBattery,
			ResumeBattery:  core.ResumeBattery(core.DefaultMinBattery),
			DisplaySleep:   core.DefaultDisplaySleep,
			LockOnLidClose: core.DefaultLockOnLidClose,
			ExpiresAt:      nil,
			ActiveLeases:   []core.Lease{},
		},
		Actual: core.ActualStatus{
			DaemonRunning:        false,
			StateLoaded:          false,
			SleepDisabled:        sleepDisabled,
			DisplaySleepMinutes:  displaySleepMinutes,
			OriginalDisplaySleep: nil,
			PowerSource:          snap.PowerSource,
			BatteryPercent:       snap.BatteryPercent,
			LidState:             snap.LidState,
			ExternalDisplay:      snap.ExternalDisplay,
			ScreenLockPolicy:     screenLockPolicy,
			ThermalPressure:      snap.ThermalPressure,
		},
		Guardrails: core.GuardrailsStatus{
			LowBatteryPaused: false,
			Thermal: core.ThermalGuardrailState{
				Supported: true,
				Active:    false,
				Pressure:  snap.ThermalPressure,
				Note:      core.FormatThermalGuardrailNote(false, false, snap.ThermalPressure, ""),
			},
		},
	}
}

func (a *App) cmdInstall(ctx context.Context, args []string) int {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			_, _ = io.WriteString(a.Stdout, installHelp)
			return ExitOK
		}
		_, _ = fmt.Fprintf(a.Stderr, "参数错误：install 不支持参数 %q。\n", arg)
		return ExitInvalidArg
	}

	var deps install.Deps
	if a.InstallDeps != nil {
		deps = *a.InstallDeps
	} else {
		deps = install.Deps{
			Power:         a.Power,
			Display:       a.Display,
			SocketPath:    a.socketPath(),
			BootstrapPath: a.bootstrapPath(),
			Stderr:        a.Stderr,
		}
	}

	admin, err := install.Install(ctx, deps)
	if err != nil {
		_, _ = fmt.Fprintln(a.Stderr, err.Error())
		var exitErr *install.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.Code
		}
		return ExitRuntime
	}

	_, _ = fmt.Fprintf(a.Stdout, "✓ 后台服务安装并启动成功（用户：%s，状态文件：%s/.lid-awake/state.json）。\n", admin.Username, admin.HomeDir)
	_, _ = fmt.Fprintln(a.Stdout, "当前默认处于关闭状态（enabled=false；合盖默认熄屏 display-sleep=1 分钟、锁屏 lock-on-lid-close=on）。运行 lid-awake enable 开启合盖防睡。")
	return ExitOK
}

func (a *App) cmdUninstall(ctx context.Context, args []string) int {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			_, _ = io.WriteString(a.Stdout, uninstallHelp)
			return ExitOK
		}
		_, _ = fmt.Fprintf(a.Stderr, "参数错误：uninstall 不支持参数 %q。\n", arg)
		return ExitInvalidArg
	}

	var deps install.Deps
	if a.InstallDeps != nil {
		deps = *a.InstallDeps
	} else {
		deps = install.Deps{
			Power:         a.Power,
			Display:       a.Display,
			SocketPath:    a.socketPath(),
			BootstrapPath: a.bootstrapPath(),
			Stderr:        a.Stderr,
		}
	}

	res, err := install.Uninstall(ctx, deps)
	if err != nil {
		_, _ = fmt.Fprintln(a.Stderr, err.Error())
		var exitErr *install.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.Code
		}
		return ExitRuntime
	}

	if res.DisplaySleepRestored {
		_, _ = fmt.Fprintln(a.Stdout, "卸载完成：已恢复默认合盖睡眠，显示睡眠（displaysleep）已还原，并清理后台服务与状态文件。")
	} else {
		_, _ = fmt.Fprintln(a.Stdout, "卸载完成：已恢复默认合盖睡眠，显示睡眠（displaysleep）无快照，已跳过，并清理后台服务与状态文件。")
		_, _ = fmt.Fprintln(a.Stderr, "警告：未找到安装前 displaysleep 快照，未自动修改显示睡眠设置；如需调整请手动执行 pmset。")
	}
	return ExitOK
}

func (a *App) cmdVersion(args []string) int {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			_, _ = io.WriteString(a.Stdout, versionHelp)
			return ExitOK
		}
		_, _ = fmt.Fprintf(a.Stderr, "参数错误：version 不支持参数 %q。\n", arg)
		return ExitInvalidArg
	}
	_, _ = fmt.Fprintln(a.Stdout, version.String())
	return ExitOK
}

func (a *App) cmdReset(args []string) int {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			_, _ = fmt.Fprintln(a.Stdout, "lid-awake reset\n\n  重置配置（MVP 暂未开放，计划于 v2 提供）。\n\n示例:\n  lid-awake disable")
			return ExitOK
		}
	}
	_, _ = fmt.Fprintln(a.Stderr, "reset 暂未开放（计划于 v2 提供）；关闭防睡请使用：lid-awake disable")
	return ExitRuntime
}

// cmdInternalLockScreen is the restricted internal helper invoked by the root daemon via
// `launchctl asuser <console_uid> <installed-binary-path> __lock-screen` (spec section 2.1 & 2.3).
func (a *App) cmdInternalLockScreen(args []string) int {
	if len(args) > 0 {
		_, _ = fmt.Fprintln(a.Stderr, "参数错误：__lock-screen 不接受任何外部参数。")
		return ExitInvalidArg
	}
	fn := a.LockImmediateFn
	if fn == nil {
		fn = sys.LockScreenImmediate
	}
	if err := fn(); err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "锁屏失败：%v\n", err)
		return ExitRuntime
	}
	return ExitOK
}

func (a *App) cmdDaemon(ctx context.Context, args []string) int {
	socketPath := a.socketPath()
	bootstrapPath := a.bootstrapPath()
	statePath := ""
	ownerUID := -1
	ownerGID := -1
	reconcileInterval := daemon.DefaultReconcileInterval

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-h", "--help":
			_, _ = io.WriteString(a.Stdout, daemonHelp)
			return ExitOK
		case "--socket":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(a.Stderr, "参数错误：--socket 缺少路径")
				return ExitInvalidArg
			}
			i++
			socketPath = args[i]
		case "--bootstrap":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(a.Stderr, "参数错误：--bootstrap 缺少路径")
				return ExitInvalidArg
			}
			i++
			bootstrapPath = args[i]
		case "--state-path":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(a.Stderr, "参数错误：--state-path 缺少路径")
				return ExitInvalidArg
			}
			i++
			statePath = args[i]
		case "--owner-uid":
			if i+1 >= len(args) {
				return ExitInvalidArg
			}
			i++
			v, err := strconv.Atoi(args[i])
			if err != nil {
				return ExitInvalidArg
			}
			ownerUID = v
		case "--owner-gid":
			if i+1 >= len(args) {
				return ExitInvalidArg
			}
			i++
			v, err := strconv.Atoi(args[i])
			if err != nil {
				return ExitInvalidArg
			}
			ownerGID = v
		case "--reconcile-interval":
			if i+1 >= len(args) {
				return ExitInvalidArg
			}
			i++
			d, err := time.ParseDuration(args[i])
			if err != nil || d <= 0 {
				return ExitInvalidArg
			}
			reconcileInterval = d
		default:
			_, _ = fmt.Fprintf(a.Stderr, "参数错误：daemon 不支持参数 %q\n", args[i])
			return ExitInvalidArg
		}
	}

	logger := log.New(a.Stderr, "[lid-awake-daemon] ", log.LstdFlags)

	var stStore core.StateStore
	if statePath == "" {
		cfg, err := store.LoadBootstrap(bootstrapPath)
		if err != nil {
			logger.Printf("warning: failed to load bootstrap config %s: %v (running with safe defaults until installed)", bootstrapPath, err)
		} else {
			statePath = cfg.StatePath
			ownerUID = cfg.OwnerUID
			ownerGID = cfg.OwnerGID
		}
	}
	if statePath != "" {
		stStore = store.NewFileStateStore(statePath, ownerUID, ownerGID)
	}

	clk := a.Clock
	if clk == nil {
		clk = sys.RealClock{}
	}
	power := a.Power
	if power == nil {
		power = sys.NewPMSetPowerController(nil)
	}
	probe := a.Probe
	if probe == nil {
		probe = sys.NewMacSystemProbeWithOptions(nil, sys.SystemProbeOptions{
			ExtDisplayTTL: sys.DefaultExternalDisplayTTL,
		})
	}
	display := a.Display
	if display == nil {
		display = sys.NewPMSetDisplayController(nil)
	}
	policyProbe := a.PolicyProbe
	if policyProbe == nil {
		policyProbe = sys.NewMacScreenLockPolicyProbe(nil)
	}
	consoleUser := a.ConsoleUser
	if consoleUser == nil {
		consoleUser = sys.NewMacConsoleUserResolver(nil)
	}
	locker := a.ScreenLocker
	if locker == nil {
		exePath := a.Executable
		if exePath == "" {
			if resolved, err := resolveDaemonExecutable(); err == nil {
				exePath = resolved
			}
		}
		locker = sys.NewLaunchctlScreenLocker(exePath, nil)
	}
	lidWatcher := a.LidWatcher
	if lidWatcher == nil {
		lidWatcher = sys.NewLidEventWatcher()
	}
	thermalWatcher := a.ThermalWatcher
	if thermalWatcher == nil {
		thermalWatcher = sys.NewThermalEventWatcher()
	}
	leaseTerminator := a.LeaseTerminator
	if leaseTerminator == nil {
		leaseTerminator = sys.NewOSLeaseTerminator(nil)
	}

	overrideStore := store.NewBootstrapDisplayOverrideStore(bootstrapPath)

	engine := core.NewEngine(
		power,
		probe,
		clk,
		stStore,
		logger,
		core.WithDisplayController(display),
		core.WithScreenLocker(locker),
		core.WithScreenLockPolicyProbe(policyProbe),
		core.WithConsoleUserResolver(consoleUser),
		core.WithDisplayOverrideStore(overrideStore),
		core.WithLeaseTerminator(leaseTerminator),
	)
	d := daemon.New(engine, clk, daemon.Options{
		SocketPath:        socketPath,
		ReconcileInterval: reconcileInterval,
		Logger:            logger,
		PowerWatcher:      sys.NewPowerEventWatcher(),
		LidWatcher:        lidWatcher,
		ThermalWatcher:    thermalWatcher,
	})

	runCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.Printf("starting lid-awake daemon (%s) on %s", version.String(), socketPath)
	if err := d.Run(runCtx); err != nil {
		logger.Printf("daemon error: %v", err)
		return ExitRuntime
	}
	logger.Printf("lid-awake daemon stopped cleanly")
	return ExitOK
}

func resolveDaemonExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return filepath.Abs(resolved)
	}
	return filepath.Abs(exe)
}

func (a *App) printDaemonUnavailable() {
	_, _ = fmt.Fprintf(a.Stderr, "后台服务未运行（无法连接 %s）。请先运行：sudo lid-awake install\n", a.socketPath())
}

func (a *App) handleClientError(prefix string, err error) int {
	if ipc.IsDaemonUnavailable(err) {
		a.printDaemonUnavailable()
		return ExitEnvOrPerm
	}
	var remErr *ipc.RemoteError
	if errors.As(err, &remErr) {
		switch remErr.Code {
		case ipc.ErrCodeInvalidArg:
			_, _ = fmt.Fprintf(a.Stderr, "参数错误：%s\n", remErr.Message)
			return ExitInvalidArg
		case ipc.ErrCodeUnauthorized:
			_, _ = fmt.Fprintln(a.Stderr, "权限不足：无法验证当前本地用户身份（LOCAL_PEERCRED 校验失败）。")
			return ExitEnvOrPerm
		case ipc.ErrCodeForbidden:
			_, _ = fmt.Fprintf(a.Stderr, "权限不足：%s\n", remErr.Message)
			return ExitEnvOrPerm
		}
	}
	_, _ = fmt.Fprintf(a.Stderr, "%s：%v\n", prefix, err)
	return ExitRuntime
}
