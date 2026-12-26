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
	lang := CurrentLanguage()
	m := catalogFor(lang)
	if len(args) == 0 {
		txt, _ := CommandHelpFor(lang, "")
		_, _ = io.WriteString(a.Stdout, txt)
		return ExitOK
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help":
		txt, _ := CommandHelpFor(lang, "")
		_, _ = io.WriteString(a.Stdout, txt)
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
	case "completion":
		return a.cmdCompletion(rest)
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
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUnknownCommand, cmd)
		return ExitInvalidArg
	}
}

func (a *App) cmdHelp(args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	if len(args) == 0 {
		txt, _ := CommandHelpFor(lang, "")
		_, _ = io.WriteString(a.Stdout, txt)
		return ExitOK
	}
	if len(args) > 1 {
		_, _ = fmt.Fprintln(a.Stderr, m.ErrHelpTooManyArgs)
		return ExitInvalidArg
	}
	if args[0] == "-h" || args[0] == "--help" {
		txt, _ := CommandHelpFor(lang, "")
		_, _ = io.WriteString(a.Stdout, txt)
		return ExitOK
	}
	txt, err := CommandHelpFor(lang, args[0])
	if err != nil {
		_, _ = fmt.Fprintln(a.Stderr, err.Error())
		return ExitInvalidArg
	}
	_, _ = io.WriteString(a.Stdout, txt)
	return ExitOK
}

func (a *App) cmdEnable(ctx context.Context, args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	on := core.OnAC
	forStr := ""

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			txt, _ := CommandHelpFor(lang, "enable")
			_, _ = io.WriteString(a.Stdout, txt)
			return ExitOK
		case arg == "--on":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(a.Stderr, m.ErrEnableMissingOn)
				return ExitInvalidArg
			}
			i++
			on = core.OnPolicy(args[i])
		case strings.HasPrefix(arg, "--on="):
			on = core.OnPolicy(strings.TrimPrefix(arg, "--on="))
		case arg == "--for":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(a.Stderr, m.ErrEnableMissingFor)
				return ExitInvalidArg
			}
			i++
			forStr = args[i]
		case strings.HasPrefix(arg, "--for="):
			forStr = strings.TrimPrefix(arg, "--for=")
		case arg == "--duration" || strings.HasPrefix(arg, "--duration="):
			_, _ = fmt.Fprintln(a.Stderr, m.ErrEnableNoDuration)
			return ExitInvalidArg
		case arg == "--on-battery" || strings.HasPrefix(arg, "--on-battery=") || arg == "--allow-battery" || strings.HasPrefix(arg, "--allow-battery="):
			_, _ = fmt.Fprintln(a.Stderr, m.ErrEnableNoOnBatteryAlias)
			return ExitInvalidArg
		case arg == "--min-battery" || strings.HasPrefix(arg, "--min-battery="):
			_, _ = fmt.Fprintln(a.Stderr, m.ErrEnableNoMinBattery)
			return ExitInvalidArg
		case arg == "--display-sleep" || strings.HasPrefix(arg, "--display-sleep="):
			_, _ = fmt.Fprintln(a.Stderr, m.ErrEnableNoDisplaySleep)
			return ExitInvalidArg
		case arg == "--lock-on-lid-close" || strings.HasPrefix(arg, "--lock-on-lid-close="):
			_, _ = fmt.Fprintln(a.Stderr, m.ErrEnableNoLockOnLidClose)
			return ExitInvalidArg
		case arg == "--thermal-guardrail" || strings.HasPrefix(arg, "--thermal-guardrail="):
			_, _ = fmt.Fprintln(a.Stderr, m.ErrEnableNoThermalGuardrail)
			return ExitInvalidArg
		default:
			_, _ = fmt.Fprintf(a.Stderr, m.ErrEnableUnsupportedArgFmt, arg)
			return ExitInvalidArg
		}
	}

	if !on.Valid() {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrEnableInvalidOnFmt, on)
		return ExitInvalidArg
	}
	if forStr != "" {
		d, err := time.ParseDuration(forStr)
		if err != nil || d <= 0 {
			_, _ = fmt.Fprintf(a.Stderr, m.ErrEnableInvalidForFmt, forStr)
			return ExitInvalidArg
		}
	}

	client := ipc.NewClient(a.socketPath())
	report, err := client.Enable(ctx, on, forStr)
	if err != nil {
		return a.handleClientError(m.ErrEnableFailedPrefix, err)
	}

	// Spec section 3.3.1: thermal guardrail re-triggered immediately on enable while still >= trapping.
	if report.Effective.Reason != nil && *report.Effective.Reason == core.ReasonThermal {
		_, _ = fmt.Fprintf(a.Stdout, m.MsgEnableThermalLockedFmt, report.Actual.ThermalPressure)
		a.printStatusWarnings(report)
		return ExitOK
	}
	// Spec section 3.3.1: on battery with --on ac succeeds (exit 0) and prints clear guidance.
	if report.Effective.Reason != nil && *report.Effective.Reason == core.ReasonOnBattery {
		_, _ = fmt.Fprintln(a.Stdout, m.MsgEnableOnBattery)
		a.printEnableThermalHint(report, m)
		a.printStatusWarnings(report)
		return ExitOK
	}
	if report.Effective.Reason != nil && *report.Effective.Reason == core.ReasonLowBattery {
		_, _ = fmt.Fprintf(a.Stdout, m.MsgEnableLowBatteryFmt,
			report.Actual.BatteryPercent, report.Desired.MinBattery, report.Desired.ResumeBattery)
		a.printEnableThermalHint(report, m)
		a.printStatusWarnings(report)
		return ExitOK
	}

	if report.Desired.ExpiresAt != nil {
		_, _ = fmt.Fprintf(a.Stdout, m.MsgEnableWithExpiryFmt,
			report.Desired.On, report.Desired.ExpiresAt.Local().Format("2006-01-02 15:04"))
	} else {
		_, _ = fmt.Fprintf(a.Stdout, m.MsgEnableIndefiniteFmt, report.Desired.On)
	}
	a.printEnableThermalHint(report, m)
	a.printStatusWarnings(report)
	return ExitOK
}

func (a *App) printEnableThermalHint(report core.StatusReport, m *cliCatalog) {
	if isThermalGuardrailOff(report) {
		_, _ = fmt.Fprintln(a.Stdout, m.MsgEnableThermalHintOff)
		return
	}
	_, _ = fmt.Fprintln(a.Stdout, m.MsgEnableThermalHintOn)
}

func (a *App) cmdDisable(ctx context.Context, args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			txt, _ := CommandHelpFor(lang, "disable")
			_, _ = io.WriteString(a.Stdout, txt)
			return ExitOK
		}
		_, _ = fmt.Fprintf(a.Stderr, m.ErrDisableUnsupportedArgFmt, arg)
		return ExitInvalidArg
	}

	client := ipc.NewClient(a.socketPath())
	report, err := client.Disable(ctx)
	if err != nil {
		return a.handleClientError(m.ErrDisableFailedPrefix, err)
	}

	if n := len(report.Desired.ActiveLeases); n > 0 {
		_, _ = fmt.Fprintf(a.Stdout, m.MsgDisableActiveLeasesFmt, n)
		_, _ = fmt.Fprintf(a.Stderr, m.WarnDisableActiveLeasesFmt, n)
		a.printStatusWarnings(report)
		return ExitOK
	}
	_, _ = fmt.Fprintln(a.Stdout, m.MsgDisableSuccess)
	a.printStatusWarnings(report)
	return ExitOK
}

func (a *App) cmdConfig(ctx context.Context, args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		txt, _ := CommandHelpFor(lang, "config")
		_, _ = io.WriteString(a.Stdout, txt)
		return ExitOK
	}

	sub := args[0]
	rest := args[1:]

	switch sub {
	case "get":
		for _, arg := range rest {
			if arg == "-h" || arg == "--help" {
				txt, _ := CommandHelpFor(lang, "config")
				_, _ = io.WriteString(a.Stdout, txt)
				return ExitOK
			}
			_, _ = fmt.Fprintf(a.Stderr, m.ErrConfigGetExtraArgFmt, arg)
			return ExitInvalidArg
		}
		client := ipc.NewClient(a.socketPath())
		cfg, err := client.ConfigGet(ctx)
		if err != nil {
			return a.handleClientError(m.ErrConfigGetFailedPrefix, err)
		}
		_, _ = io.WriteString(a.Stdout, FormatConfigTextFor(cfg, lang))
		return ExitOK

	case "set":
		for _, arg := range rest {
			if arg == "-h" || arg == "--help" {
				txt, _ := CommandHelpFor(lang, "config")
				_, _ = io.WriteString(a.Stdout, txt)
				return ExitOK
			}
		}
		if len(rest) != 2 {
			_, _ = fmt.Fprintln(a.Stderr, m.ErrConfigSetUsage)
			return ExitInvalidArg
		}
		key, val := rest[0], rest[1]
		client := ipc.NewClient(a.socketPath())

		switch key {
		case ipc.ConfigKeyMinBattery:
			pct, err := strconv.Atoi(val)
			if err != nil || !core.ValidateMinBattery(pct) {
				_, _ = fmt.Fprintf(a.Stderr, m.ErrConfigMinBatteryRangeFmt,
					core.MinBatteryLow, core.MinBatteryHigh, val)
				return ExitInvalidArg
			}
			cfg, err := client.ConfigSetMinBattery(ctx, pct)
			if err != nil {
				return a.handleClientError(m.ErrConfigSetFailedPrefix, err)
			}
			_, _ = fmt.Fprintf(a.Stdout, m.MsgConfigMinBatteryUpdatedFmt, cfg.MinBattery, cfg.ResumeBattery)
			return ExitOK

		case ipc.ConfigKeyDisplaySleep:
			mins, err := strconv.Atoi(val)
			if err != nil || !core.ValidateDisplaySleep(mins) {
				_, _ = fmt.Fprintf(a.Stderr, m.ErrConfigDisplaySleepRangeFmt,
					core.DisplaySleepMin, core.DisplaySleepMax)
				return ExitInvalidArg
			}
			cfg, err := client.ConfigSetDisplaySleep(ctx, mins)
			if err != nil {
				return a.handleClientError(m.ErrConfigSetFailedPrefix, err)
			}
			if cfg.DisplaySleep == 0 {
				_, _ = fmt.Fprintln(a.Stdout, m.MsgConfigDisplaySleepZero)
			} else {
				_, _ = fmt.Fprintf(a.Stdout, m.MsgConfigDisplaySleepMinsFmt, cfg.DisplaySleep)
			}
			return ExitOK

		case ipc.ConfigKeyLockOnLidClose:
			if val != "on" && val != "off" {
				_, _ = fmt.Fprintln(a.Stderr, m.ErrConfigLockOnLidCloseVal)
				return ExitInvalidArg
			}
			cfg, err := client.ConfigSetLockOnLidClose(ctx, val == "on")
			if err != nil {
				return a.handleClientError(m.ErrConfigSetFailedPrefix, err)
			}
			if cfg.LockOnLidClose {
				_, _ = fmt.Fprintln(a.Stdout, m.MsgConfigLockOnLidCloseOn)
			} else {
				_, _ = fmt.Fprintln(a.Stdout, m.MsgConfigLockOnLidCloseOff)
			}
			return ExitOK

		case ipc.ConfigKeyThermalGuardrail:
			if val != "on" && val != "off" {
				_, _ = fmt.Fprintln(a.Stderr, m.ErrConfigThermalGuardrailVal)
				return ExitInvalidArg
			}
			mode := core.ThermalGuardrailOff
			if val == "on" {
				mode = core.ThermalGuardrailOn
			}
			cfg, err := client.ConfigSetThermalGuardrail(ctx, mode)
			if err != nil {
				return a.handleClientError(m.ErrConfigSetFailedPrefix, err)
			}
			if cfg.ThermalGuardrail.IsOff() {
				_, _ = fmt.Fprintln(a.Stdout, m.MsgConfigThermalGuardrailOff)
			} else {
				_, _ = fmt.Fprintln(a.Stdout, m.MsgConfigThermalGuardrailOn)
			}
			return ExitOK

		default:
			_, _ = fmt.Fprintf(a.Stderr, m.ErrConfigUnsupportedKeyFmt, key)
			return ExitInvalidArg
		}

	default:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrConfigUnknownSubcmdFmt, sub)
		return ExitInvalidArg
	}
}

func (a *App) cmdStatus(ctx context.Context, args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	asJSON := false
	verbose := false
	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			txt, _ := CommandHelpFor(lang, "status")
			_, _ = io.WriteString(a.Stdout, txt)
			return ExitOK
		case "--json":
			asJSON = true
		case "--verbose":
			verbose = true
		default:
			_, _ = fmt.Fprintf(a.Stderr, m.ErrStatusUnsupportedArgFmt, arg)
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
				_, _ = fmt.Fprintln(a.Stderr, m.ErrUnauthorized)
				return ExitEnvOrPerm
			}
			_, _ = fmt.Fprintf(a.Stderr, m.ErrStatusQueryFailedFmt, err)
			return ExitRuntime
		}
		// Daemon unreachable: read local read-only system state directly and exit 3 (spec section 3.3.5).
		report = a.offlineStatus(ctx)
		exitCode = ExitEnvOrPerm
	}

	if asJSON {
		out, mErr := FormatStatusJSON(report)
		if mErr != nil {
			_, _ = fmt.Fprintf(a.Stderr, m.ErrStatusMarshalJSONFmt, mErr)
			return ExitRuntime
		}
		_, _ = io.WriteString(a.Stdout, out)
		return exitCode
	}

	if verbose {
		_, _ = io.WriteString(a.Stdout, FormatStatusTextVerboseFor(report, a.now(), lang))
	} else {
		_, _ = io.WriteString(a.Stdout, FormatStatusTextFor(report, a.now(), lang))
	}
	a.printStatusWarnings(report)
	return exitCode
}

// printStatusWarnings keeps operational warnings out of machine-readable output.
func (a *App) printStatusWarnings(report core.StatusReport) {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	for _, warning := range StatusWarningsFor(report, lang) {
		_, _ = fmt.Fprintf(a.Stderr, m.WarnPrefix, warning)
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
			Enabled:          false,
			On:               core.OnAC,
			MinBattery:       core.DefaultMinBattery,
			ResumeBattery:    core.ResumeBattery(core.DefaultMinBattery),
			DisplaySleep:     core.DefaultDisplaySleep,
			LockOnLidClose:   core.DefaultLockOnLidClose,
			ThermalGuardrail: core.DefaultThermalGuardrail,
			ExpiresAt:        nil,
			ActiveLeases:     []core.Lease{},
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
				Enabled:   true,
				Active:    false,
				Pressure:  snap.ThermalPressure,
				Note:      core.FormatThermalGuardrailNote(false, true, false, snap.ThermalPressure, ""),
			},
		},
	}
}

func (a *App) cmdInstall(ctx context.Context, args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	idempotent := false
	fromBrew := false
	for _, arg := range args {
		switch arg {
		case "-h", "--help":
			txt, _ := CommandHelpFor(lang, "install")
			_, _ = io.WriteString(a.Stdout, txt)
			return ExitOK
		case "--idempotent":
			idempotent = true
		case "--from-brew":
			fromBrew = true
		default:
			_, _ = fmt.Fprintf(a.Stderr, m.ErrInstallUnsupportedArgFmt, arg)
			return ExitInvalidArg
		}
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
	if deps.CurrentVersion == "" {
		deps.CurrentVersion = version.Version
	}

	if !idempotent && !fromBrew {
		admin, err := install.Install(ctx, deps)
		if err != nil {
			_, _ = fmt.Fprintln(a.Stderr, err.Error())
			var exitErr *install.ExitError
			if errors.As(err, &exitErr) {
				return exitErr.Code
			}
			return ExitRuntime
		}

		_, _ = fmt.Fprintf(a.Stdout, m.MsgInstallSuccessLine1Fmt, admin.Username, admin.HomeDir)
		if readInstalledEnabled(admin.HomeDir) {
			_, _ = fmt.Fprintln(a.Stdout, m.MsgInstallSuccessEnabledLine2)
		} else {
			_, _ = fmt.Fprintln(a.Stdout, m.MsgInstallSuccessLine2)
		}
		return ExitOK
	}

	mode := install.ModeIdempotent
	if fromBrew {
		mode = install.ModeFromBrew
	}
	res, err := install.InstallIdempotent(ctx, deps, mode)
	if err != nil {
		_, _ = fmt.Fprintln(a.Stderr, err.Error())
		var exitErr *install.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.Code
		}
		return ExitRuntime
	}

	switch res.Outcome {
	case install.OutcomeSkippedEnv:
		_, _ = fmt.Fprintln(a.Stdout, m.MsgInstallSkippedEnv)
	case install.OutcomeAlreadyRunning:
		_, _ = fmt.Fprintln(a.Stdout, m.MsgInstallAlreadyRunning)
		if res.VersionLag {
			_, _ = fmt.Fprintf(a.Stdout, m.MsgInstallAdvVersionLagFmt, res.DaemonVersion, res.CLIVersion)
		}
		if res.PlistMissing {
			_, _ = fmt.Fprintln(a.Stdout, m.MsgInstallAdvPlistMissing)
		}
		if res.PlistLegacyPath {
			_, _ = fmt.Fprintln(a.Stdout, m.MsgInstallAdvPlistLegacyPath)
		}
		if res.ProbeConflict {
			_, _ = fmt.Fprintln(a.Stdout, m.MsgInstallAdvProbeConflict)
		}
	case install.OutcomeUnknownDegraded:
		_, _ = fmt.Fprintf(a.Stderr, m.WarnInstallUnknownDegradedFmt, res.ProbeErrSummary)
	case install.OutcomeNeedsSudo:
		_, _ = fmt.Fprintln(a.Stdout, m.MsgInstallFromBrewNeedsSudo)
	case install.OutcomeUnsupportedPlatform:
		_, _ = fmt.Fprintln(a.Stderr, m.WarnInstallFromBrewUnsupported)
	case install.OutcomeInstallFailedDegraded:
		// Spec §13.6: never print raw underlying errors, user names, or private paths under --from-brew.
		_, _ = fmt.Fprintln(a.Stderr, m.WarnInstallFromBrewFailed)
	case install.OutcomeInstalled:
		if fromBrew {
			// Spec §13.6: sanitized output without username, home path, or raw internal warnings.
			_, _ = fmt.Fprintln(a.Stdout, m.MsgInstallFromBrewInstalled)
			if res.HadInstallWarning {
				_, _ = fmt.Fprintln(a.Stderr, m.WarnInstallFromBrewDisplayNotice)
			}
		} else {
			_, _ = fmt.Fprintf(a.Stdout, m.MsgInstallSuccessLine1Fmt, res.Admin.Username, res.Admin.HomeDir)
		}
		if readInstalledEnabled(res.Admin.HomeDir) {
			_, _ = fmt.Fprintln(a.Stdout, m.MsgInstallSuccessEnabledLine2)
		} else {
			_, _ = fmt.Fprintln(a.Stdout, m.MsgInstallSuccessLine2)
		}
	}
	return ExitOK
}

func readInstalledEnabled(homeDir string) bool {
	if strings.TrimSpace(homeDir) == "" {
		return false
	}
	statePath := filepath.Join(homeDir, store.StateDirName, store.StateFileName)
	st, err := store.ReadState(statePath)
	if err != nil {
		return false
	}
	return st.Enabled
}

func (a *App) cmdUninstall(ctx context.Context, args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			txt, _ := CommandHelpFor(lang, "uninstall")
			_, _ = io.WriteString(a.Stdout, txt)
			return ExitOK
		}
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUninstallUnsupportedArgFmt, arg)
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
		_, _ = fmt.Fprintln(a.Stdout, m.MsgUninstallRestored)
	} else {
		_, _ = fmt.Fprintln(a.Stdout, m.MsgUninstallSkipped)
		_, _ = fmt.Fprintln(a.Stderr, m.WarnUninstallNoSnapshot)
	}
	return ExitOK
}

func (a *App) cmdVersion(args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			txt, _ := CommandHelpFor(lang, "version")
			_, _ = io.WriteString(a.Stdout, txt)
			return ExitOK
		}
		_, _ = fmt.Fprintf(a.Stderr, m.ErrVersionUnsupportedArgFmt, arg)
		return ExitInvalidArg
	}
	_, _ = fmt.Fprintln(a.Stdout, version.String())
	return ExitOK
}

func (a *App) cmdReset(args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			txt, _ := CommandHelpFor(lang, "reset")
			_, _ = io.WriteString(a.Stdout, txt)
			return ExitOK
		}
	}
	_, _ = fmt.Fprintln(a.Stderr, m.ErrResetUnavailable)
	return ExitRuntime
}

// cmdInternalLockScreen is the restricted internal helper invoked by the root daemon via
// `launchctl asuser <console_uid> <installed-binary-path> __lock-screen` (spec section 2.1 & 2.3).
func (a *App) cmdInternalLockScreen(args []string) int {
	m := currentCatalog()
	if len(args) > 0 {
		_, _ = fmt.Fprintln(a.Stderr, m.ErrLockScreenExtraArgs)
		return ExitInvalidArg
	}
	fn := a.LockImmediateFn
	if fn == nil {
		fn = sys.LockScreenImmediate
	}
	if err := fn(); err != nil {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrLockScreenFailedFmt, err)
		return ExitRuntime
	}
	return ExitOK
}

func (a *App) cmdDaemon(ctx context.Context, args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	socketPath := a.socketPath()
	bootstrapPath := a.bootstrapPath()
	statePath := ""
	ownerUID := -1
	ownerGID := -1
	reconcileInterval := daemon.DefaultReconcileInterval

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-h", "--help":
			txt, _ := CommandHelpFor(lang, "daemon")
			_, _ = io.WriteString(a.Stdout, txt)
			return ExitOK
		case "--socket":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(a.Stderr, m.ErrDaemonMissingSocket)
				return ExitInvalidArg
			}
			i++
			socketPath = args[i]
		case "--bootstrap":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(a.Stderr, m.ErrDaemonMissingBootstrap)
				return ExitInvalidArg
			}
			i++
			bootstrapPath = args[i]
		case "--state-path":
			if i+1 >= len(args) {
				_, _ = fmt.Fprintln(a.Stderr, m.ErrDaemonMissingStatePath)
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
			_, _ = fmt.Fprintf(a.Stderr, m.ErrDaemonUnsupportedArgFmt, args[i])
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
	m := currentCatalog()
	_, _ = fmt.Fprintf(a.Stderr, m.ErrDaemonUnavailable, a.socketPath())
}

func (a *App) handleClientError(prefix string, err error) int {
	m := currentCatalog()
	if ipc.IsDaemonUnavailable(err) {
		a.printDaemonUnavailable()
		return ExitEnvOrPerm
	}
	var remErr *ipc.RemoteError
	if errors.As(err, &remErr) {
		switch remErr.Code {
		case ipc.ErrCodeInvalidArg:
			_, _ = fmt.Fprintf(a.Stderr, m.ErrInvalidArgFmt, remErr.Message)
			return ExitInvalidArg
		case ipc.ErrCodeUnauthorized:
			_, _ = fmt.Fprintln(a.Stderr, m.ErrUnauthorized)
			return ExitEnvOrPerm
		case ipc.ErrCodeForbidden:
			_, _ = fmt.Fprintf(a.Stderr, m.ErrForbiddenFmt, remErr.Message)
			return ExitEnvOrPerm
		}
	}
	_, _ = fmt.Fprintf(a.Stderr, m.ErrOpFailedFmt, prefix, err)
	return ExitRuntime
}
