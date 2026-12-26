package install

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
	"git.epurs.com/agentteams/lid-awake/internal/store"
	"git.epurs.com/agentteams/lid-awake/internal/sys"
	"git.epurs.com/agentteams/lid-awake/internal/version"
)

const (
	DaemonLabel       = "com.lid-awake.daemon"
	DefaultPlistPath  = "/Library/LaunchDaemons/com.lid-awake.daemon.plist"
	DefaultLogPath    = "/var/log/lid-awake.log"
	PlistPerm         = 0o644
	DefaultReadyWait   = 5 * time.Second
	DefaultPollPeriod  = 100 * time.Millisecond
	DefaultBootoutWait = 250 * time.Millisecond
)

// ExitError carries the CLI exit code specified in spec section 7.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }
func (e *ExitError) Unwrap() error { return e.Err }

// AdminUser describes the non-root admin user executing sudo install.
type AdminUser struct {
	Username string
	UID      int
	GID      int
	HomeDir  string
}

// Launchctl abstracts launchctl read-only check and bootout/bootstrap for unit testing.
type Launchctl interface {
	IsLoaded(ctx context.Context, serviceTarget string) (bool, error)
	Bootout(ctx context.Context, serviceTarget string) error
	Bootstrap(ctx context.Context, domainTarget, plistPath string) error
}

// ErrServiceNotLoaded indicates launchctl confirmed the LaunchDaemon service is not loaded.
var ErrServiceNotLoaded = errors.New("launchctl service not loaded")

// IsServiceNotLoaded reports whether err is a confirmed "service not loaded" launchctl error.
func IsServiceNotLoaded(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrServiceNotLoaded) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"could not find service",
		"could not find specified service",
		"no such process",
		"service is not loaded",
		"not loaded",
		"boot-out failed: 3:",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// IsBootstrapEIO reports whether err indicates launchctl bootstrap failed with
// EIO / exit status 5 (typically when launchd has not finished unloading the previous service).
func IsBootstrapEIO(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EIO) {
		return true
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 5 {
		return true
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "bootstrap failed: 5:") || strings.Contains(msg, "input/output error") {
		return true
	}
	return containsExitStatus5(msg)
}

func containsExitStatus5(msg string) bool {
	const prefix = "exit status 5"
	for idx := strings.Index(msg, prefix); idx >= 0; {
		after := idx + len(prefix)
		if after == len(msg) || msg[after] < '0' || msg[after] > '9' {
			return true
		}
		next := strings.Index(msg[after:], prefix)
		if next < 0 {
			break
		}
		idx = after + next
	}
	return false
}

// UninstallResult reports what Uninstall actually restored.
type UninstallResult struct {
	DisplaySleepRestored bool
	RestoredProfile      *core.DisplaySleepProfile
}

// ExecLaunchctl runs the real macOS launchctl binary.
type ExecLaunchctl struct {
	Runner sys.CommandRunner
}

func (l ExecLaunchctl) IsLoaded(ctx context.Context, serviceTarget string) (bool, error) {
	r := l.Runner
	if r == nil {
		r = sys.ExecRunner{}
	}
	out, err := r.Output(ctx, "launchctl", "print", serviceTarget)
	if err == nil {
		return true, nil
	}
	if ctx.Err() != nil {
		return false, fmt.Errorf("launchctl print %s: %w", serviceTarget, ctx.Err())
	}
	trimmed := strings.TrimSpace(string(out))
	wrapped := fmt.Errorf("launchctl print %s failed: %w (output: %s)", serviceTarget, err, trimmed)
	if IsServiceNotLoaded(wrapped) {
		return false, fmt.Errorf("%w: %v", ErrServiceNotLoaded, wrapped)
	}
	if IsProbePermissionDenied(wrapped) {
		return false, fmt.Errorf("%w: %v", ErrProbePermissionDenied, wrapped)
	}
	return false, wrapped
}

func (l ExecLaunchctl) Bootout(ctx context.Context, serviceTarget string) error {
	r := l.Runner
	if r == nil {
		r = sys.ExecRunner{}
	}
	out, err := r.Output(ctx, "launchctl", "bootout", serviceTarget)
	if err == nil {
		return nil
	}
	trimmed := strings.TrimSpace(string(out))
	wrapped := fmt.Errorf("launchctl bootout %s failed: %w (output: %s)", serviceTarget, err, trimmed)
	if IsServiceNotLoaded(wrapped) {
		return fmt.Errorf("%w: %v", ErrServiceNotLoaded, wrapped)
	}
	return wrapped
}

func (l ExecLaunchctl) Bootstrap(ctx context.Context, domainTarget, plistPath string) error {
	r := l.Runner
	if r == nil {
		r = sys.ExecRunner{}
	}
	out, err := r.Output(ctx, "launchctl", "bootstrap", domainTarget, plistPath)
	if err != nil {
		return fmt.Errorf("launchctl bootstrap failed: %w (output: %s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Deps holds injectable dependencies for Install, InstallIdempotent, and Uninstall.
type Deps struct {
	GOOS             string
	GOARCH           string
	EUID             func() int
	Power            core.PowerController
	Display          core.DisplayController
	Launchctl        Launchctl
	PlistPath        string
	DaemonBinaryPath string
	DaemonDirRoot    string
	SocketPath       string
	BootstrapPath    string
	LogPath          string
	CurrentVersion   string
	BinaryPath       func() (string, error)
	ResolveAdmin     func() (AdminUser, error)
	PingDaemon       func(ctx context.Context) error
	PingDaemonInfo   func(ctx context.Context) (ipc.PingResponse, error)
	PauseDaemon      func(ctx context.Context) error
	Chown            func(path string, uid, gid int) error
	StatOwner        func(fi os.FileInfo) (uid, gid int, ok bool)
	Remove           func(path string) error
	ReadFile         func(path string) ([]byte, error)
	WriteFile        func(path string, data []byte, perm os.FileMode) error
	Getenv           func(key string) string
	Now              func() time.Time
	Sleep            func(ctx context.Context, d time.Duration) error
	Stderr           io.Writer
	ProbeTimeout     time.Duration
	ReadyTimeout     time.Duration
	PollInterval     time.Duration
	BootoutWait      time.Duration
}

func (d *Deps) fillDefaults() {
	if d.GOOS == "" {
		d.GOOS = runtime.GOOS
	}
	if d.GOARCH == "" {
		d.GOARCH = runtime.GOARCH
	}
	if d.EUID == nil {
		d.EUID = os.Geteuid
	}
	if d.Power == nil {
		d.Power = sys.NewPMSetPowerController(nil)
	}
	if d.Display == nil {
		d.Display = sys.NewPMSetDisplayController(nil)
	}
	if d.Launchctl == nil {
		d.Launchctl = ExecLaunchctl{}
	}
	if d.PlistPath == "" {
		d.PlistPath = DefaultPlistPath
	}
	if d.DaemonBinaryPath == "" {
		d.DaemonBinaryPath = DefaultDaemonBinaryPath
	}
	if d.SocketPath == "" {
		d.SocketPath = ipc.DefaultSocketPath
	}
	if d.BootstrapPath == "" {
		d.BootstrapPath = store.DefaultBootstrapPath
	}
	if d.LogPath == "" {
		d.LogPath = DefaultLogPath
	}
	if d.CurrentVersion == "" {
		d.CurrentVersion = version.Version
	}
	if d.BinaryPath == nil {
		d.BinaryPath = resolveExecutablePath
	}
	if d.ResolveAdmin == nil {
		d.ResolveAdmin = ResolveAdminUserFromEnv
	}
	if d.PingDaemonInfo == nil {
		if d.PingDaemon != nil {
			pingFn := d.PingDaemon
			d.PingDaemonInfo = func(ctx context.Context) (ipc.PingResponse, error) {
				if err := pingFn(ctx); err != nil {
					return ipc.PingResponse{}, err
				}
				return ipc.PingResponse{Status: "ok"}, nil
			}
		} else {
			client := ipc.NewClient(d.SocketPath)
			d.PingDaemonInfo = client.Ping
		}
	}
	if d.PingDaemon == nil {
		pingInfoFn := d.PingDaemonInfo
		d.PingDaemon = func(ctx context.Context) error {
			_, err := pingInfoFn(ctx)
			return err
		}
	}
	if d.PauseDaemon == nil {
		client := ipc.NewClient(d.SocketPath)
		d.PauseDaemon = func(ctx context.Context) error {
			pauseCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			err := client.PrepareUninstall(pauseCtx)
			if err == nil || ipc.IsDaemonUnavailable(err) {
				return nil
			}
			var remErr *ipc.RemoteError
			if errors.As(err, &remErr) && remErr.Code == ipc.ErrCodeUnknownOp {
				// Older daemon version without prepare_uninstall; post-stop verification still protects final values.
				return nil
			}
			return err
		}
	}
	if d.Chown == nil {
		d.Chown = os.Chown
	}
	if d.StatOwner == nil {
		d.StatOwner = defaultStatOwner
	}
	if d.Remove == nil {
		d.Remove = os.Remove
	}
	if d.ReadFile == nil {
		d.ReadFile = os.ReadFile
	}
	if d.WriteFile == nil {
		d.WriteFile = os.WriteFile
	}
	if d.Getenv == nil {
		d.Getenv = os.Getenv
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Sleep == nil {
		d.Sleep = sleepWithContext
	}
	if d.Stderr == nil {
		d.Stderr = os.Stderr
	}
	if d.ProbeTimeout <= 0 {
		d.ProbeTimeout = DefaultProbeTimeout
	}
	if d.ReadyTimeout <= 0 {
		d.ReadyTimeout = DefaultReadyWait
	}
	if d.PollInterval <= 0 {
		d.PollInterval = DefaultPollPeriod
	}
	if d.BootoutWait <= 0 {
		d.BootoutWait = DefaultBootoutWait
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func resolveExecutablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return filepath.Abs(exe)
	}
	return filepath.Abs(resolved)
}

// ResolveAdminUserFromEnv resolves the non-root admin user via SUDO_UID / SUDO_USER
// (spec section 3.3.6 & 5.1: must never resolve to root's home directory).
func ResolveAdminUserFromEnv() (AdminUser, error) {
	sudoUID := strings.TrimSpace(os.Getenv("SUDO_UID"))
	sudoUser := strings.TrimSpace(os.Getenv("SUDO_USER"))

	var u *user.User
	var err error
	switch {
	case sudoUID != "" && sudoUID != "0":
		u, err = user.LookupId(sudoUID)
	case sudoUser != "" && sudoUser != "root":
		u, err = user.Lookup(sudoUser)
	default:
		return AdminUser{}, &ExitError{
			Code: 3,
			Err:  fmt.Errorf("无法确定原管理员用户（禁止使用 root 家目录）。请从普通管理员账户运行：sudo lid-awake install"),
		}
	}
	if err != nil {
		return AdminUser{}, &ExitError{
			Code: 1,
			Err:  fmt.Errorf("查询管理员用户信息失败: %w", err),
		}
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil || uid == 0 {
		return AdminUser{}, &ExitError{
			Code: 3,
			Err:  fmt.Errorf("禁止以 root 作为状态文件属主，请从普通管理员账户运行：sudo lid-awake install"),
		}
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return AdminUser{}, &ExitError{
			Code: 1,
			Err:  fmt.Errorf("解析用户 GID 失败: %w", err),
		}
	}
	if u.HomeDir == "" || u.HomeDir == "/var/root" || u.HomeDir == "/root" {
		return AdminUser{}, &ExitError{
			Code: 3,
			Err:  fmt.Errorf("无效的用户家目录 %q（禁止使用 root 家目录）", u.HomeDir),
		}
	}
	return AdminUser{
		Username: u.Username,
		UID:      uid,
		GID:      gid,
		HomeDir:  u.HomeDir,
	}, nil
}

// GeneratePlist builds the LaunchDaemon XML plist matching spec section 2.2.
func GeneratePlist(binaryPath, logPath string) string {
	esc := func(s string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>daemon</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, DaemonLabel, esc(binaryPath), esc(logPath), esc(logPath))
}

// Install performs spec section 3.3.6 `lid-awake install`.
func Install(ctx context.Context, deps Deps) (AdminUser, error) {
	deps.fillDefaults()

	// 1. Validate Apple Silicon macOS platform.
	if deps.GOOS != "darwin" || deps.GOARCH != "arm64" {
		return AdminUser{}, &ExitError{
			Code: 3,
			Err:  fmt.Errorf("平台不支持：lid-awake 仅支持 Apple Silicon macOS (darwin/arm64)，当前为 %s/%s", deps.GOOS, deps.GOARCH),
		}
	}

	// 2. Require root privileges.
	if deps.EUID() != 0 {
		return AdminUser{}, &ExitError{
			Code: 3,
			Err:  fmt.Errorf("权限不足：安装后台服务需要管理员权限。请运行：sudo lid-awake install"),
		}
	}

	// 3. Resolve non-root admin user and ~/.lid-awake/state.json.
	admin, err := deps.ResolveAdmin()
	if err != nil {
		return AdminUser{}, err
	}
	stateDir := filepath.Join(admin.HomeDir, store.StateDirName)
	statePath := filepath.Join(stateDir, store.StateFileName)

	// 3b. Preflight-validate source binary and root-managed deployment target chain
	//     BEFORE creating ~/.lid-awake or modifying daemon.json so a rejected deploy
	//     target never mutates existing configuration (spec §13.3).
	srcBinPath, err := deps.BinaryPath()
	if err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("解析可执行文件路径失败: %w", err)}
	}
	if err := validateDaemonDeployTarget(deps, srcBinPath, deps.DaemonBinaryPath); err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("部署后台服务二进制失败: %w", err)}
	}

	// 4. Capture pre-install displaysleep snapshot with reinstall protection (spec section 3.3.6).
	// Independently preserve original_display_sleep and any in-progress override state (active / pre_override),
	// and NEVER sample current pmset as original_display_sleep while an override is active.
	var (
		origDisplaySleep  *core.CapturedDisplaySleepProfile
		overrideActive    bool
		preOverrideBackup *core.DisplaySleepProfile
	)
	if existing, loadErr := store.LoadBootstrap(deps.BootstrapPath); loadErr == nil {
		if existing.OriginalDisplaySleep != nil {
			origCopy := *existing.OriginalDisplaySleep
			origDisplaySleep = &origCopy
		}
		overrideActive = existing.DisplaySleepOverrideActive
		if existing.PreOverrideDisplaySleep != nil {
			p := *existing.PreOverrideDisplaySleep
			preOverrideBackup = &p
		}
	}
	if origDisplaySleep == nil && !overrideActive && deps.Display != nil {
		if prof, pErr := deps.Display.GetDisplaySleepProfile(ctx); pErr == nil {
			now := deps.Now().UTC()
			origDisplaySleep = &core.CapturedDisplaySleepProfile{
				AC:         prof.AC,
				Battery:    prof.Battery,
				CapturedAt: &now,
			}
		} else {
			_, _ = fmt.Fprintf(deps.Stderr, "警告：读取安装前 displaysleep 失败（%v），将继续安装；卸载时请按需手动调整 displaysleep。\n", pErr)
		}
	} else if origDisplaySleep == nil && overrideActive {
		_, _ = fmt.Fprintln(deps.Stderr, "警告：当前处于 displaysleep 覆写中，已保留进行中的覆写前快照，未从当前覆写值补采安装原值。")
	}

	// 5. Ensure ~/.lid-awake exists with 0700 owned by admin uid:gid.
	if err := os.MkdirAll(stateDir, store.StateDirPerm); err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("创建目录 %s 失败: %w", stateDir, err)}
	}
	if err := os.Chmod(stateDir, store.StateDirPerm); err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("设置目录权限 %s 失败: %w", stateDir, err)}
	}
	if err := deps.Chown(stateDir, admin.UID, admin.GID); err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("设置目录属主 %s 失败: %w", stateDir, err)}
	}

	// 6. Write root-private bootstrap config so daemon knows statePath and display baseline on boot.
	bootCfg := core.BootstrapConfig{
		SchemaVersion:              core.SchemaVersion,
		StatePath:                  statePath,
		OwnerUID:                   admin.UID,
		OwnerGID:                   admin.GID,
		OwnerHome:                  admin.HomeDir,
		OwnerUser:                  admin.Username,
		OriginalDisplaySleep:       origDisplaySleep,
		DisplaySleepOverrideActive: overrideActive,
		PreOverrideDisplaySleep:    preOverrideBackup,
	}
	if err := store.SaveBootstrap(deps.BootstrapPath, bootCfg); err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("写入引导配置 %s 失败: %w", deps.BootstrapPath, err)}
	}
	_ = deps.Chown(deps.BootstrapPath, 0, 0)

	// 7. Atomically deploy the admin-approved binary to the root-managed fixed path
	//    (/Library/Application Support/lid-awake/lid-awake) and write LaunchDaemon plist
	//    pointing strictly to that fixed path (spec sections 2.2, 3.3.6, and 13.3).
	if err := deployDaemonBinary(deps, srcBinPath, deps.DaemonBinaryPath); err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("部署后台服务二进制失败: %w", err)}
	}
	plistContent := GeneratePlist(deps.DaemonBinaryPath, deps.LogPath)
	if err := os.MkdirAll(filepath.Dir(deps.PlistPath), 0o755); err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("准备 plist 目录失败: %w", err)}
	}
	if err := deps.WriteFile(deps.PlistPath, []byte(plistContent), PlistPerm); err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("写入 %s 失败: %w", deps.PlistPath, err)}
	}
	_ = os.Chmod(deps.PlistPath, PlistPerm)
	_ = deps.Chown(deps.PlistPath, 0, 0)

	// 8. Bootout existing service (ignore not-loaded error), wait briefly for launchd
	// to finish unloading, and bootstrap fresh. Retry once on EIO / exit status 5.
	serviceTarget := "system/" + DaemonLabel
	_ = deps.Launchctl.Bootout(ctx, serviceTarget)
	if err := deps.Sleep(ctx, deps.BootoutWait); err != nil {
		return AdminUser{}, &ExitError{
			Code: 1,
			Err:  fmt.Errorf("启动后台服务失败: %w；请查看日志：%s", err, deps.LogPath),
		}
	}
	err = deps.Launchctl.Bootstrap(ctx, "system", deps.PlistPath)
	if err != nil && IsBootstrapEIO(err) {
		_ = deps.Launchctl.Bootout(ctx, serviceTarget)
		if sleepErr := deps.Sleep(ctx, deps.BootoutWait); sleepErr != nil {
			return AdminUser{}, &ExitError{
				Code: 1,
				Err:  fmt.Errorf("启动后台服务失败: %w；请查看日志：%s", sleepErr, deps.LogPath),
			}
		}
		err = deps.Launchctl.Bootstrap(ctx, "system", deps.PlistPath)
	}
	if err != nil {
		return AdminUser{}, &ExitError{
			Code: 1,
			Err:  fmt.Errorf("启动后台服务失败: %w；请查看日志：%s", err, deps.LogPath),
		}
	}

	// 9. Poll daemon ping until ready (up to 5s).
	deadline := time.Now().Add(deps.ReadyTimeout)
	var lastPingErr error
	for {
		pingCtx, cancel := context.WithTimeout(ctx, time.Second)
		lastPingErr = deps.PingDaemon(pingCtx)
		cancel()
		if lastPingErr == nil {
			return admin, nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return AdminUser{}, &ExitError{
				Code: 1,
				Err:  fmt.Errorf("后台服务未在 %s 内就绪（%v）；请查看日志：%s", deps.ReadyTimeout, lastPingErr, deps.LogPath),
			}
		}
		time.Sleep(deps.PollInterval)
	}
}

// Uninstall performs spec section 3.3.6 `lid-awake uninstall` in strict mandatory order:
//  0. Pause running daemon system writes & wait for in-flight operations (best-effort if running)
//  1. pmset -a disablesleep 0 (MUST succeed first)
//  2. Restore pre-install displaysleep from daemon.json (MUST succeed if snapshot exists)
//  3. launchctl bootout system/com.lid-awake.daemon (ignore ONLY confirmed not-loaded errors)
//     + verify final disablesleep/displaysleep values after daemon stops
//  4. Remove plist, socket, bootstrap config, ~/.lid-awake/state.json (and empty ~/.lid-awake)
func Uninstall(ctx context.Context, deps Deps) (UninstallResult, error) {
	deps.fillDefaults()
	var res UninstallResult

	if deps.EUID() != 0 {
		return res, &ExitError{
			Code: 3,
			Err:  fmt.Errorf("权限不足：卸载后台服务需要管理员权限。请运行：sudo lid-awake uninstall"),
		}
	}

	// Step 0: Synchronously suspend daemon system writes before touching pmset so the
	// running daemon (timers, watchers, or closing lease connections) cannot undo restoration.
	if deps.PauseDaemon != nil {
		if err := deps.PauseDaemon(ctx); err != nil {
			_, _ = fmt.Fprintf(deps.Stderr, "警告：暂停后台服务系统写入失败（%v），将继续卸载并在停止服务后核验系统设置。\n", err)
		}
	}

	// Step 1 (MANDATORY FIRST): Force pmset -a disablesleep 0.
	if err := deps.Power.SetSleepDisabled(ctx, false); err != nil {
		return res, &ExitError{
			Code: 1,
			Err:  fmt.Errorf("恢复默认合盖睡眠失败（pmset -a disablesleep 0）：%w\n请手动执行：sudo pmset -a disablesleep 0", err),
		}
	}

	// Load daemon.json into memory before any bootout or cleanup.
	var (
		statePath string
		origDisp  *core.DisplaySleepProfile
	)
	if cfg, err := store.LoadBootstrap(deps.BootstrapPath); err == nil {
		statePath = cfg.StatePath
		if cfg.OriginalDisplaySleep != nil {
			p := cfg.OriginalDisplaySleep.Profile()
			origDisp = &p
		}
	} else if admin, aErr := deps.ResolveAdmin(); aErr == nil {
		statePath = filepath.Join(admin.HomeDir, store.StateDirName, store.StateFileName)
	}

	// Step 2 (MANDATORY SECOND): Restore pre-install displaysleep if captured.
	if origDisp != nil {
		if err := deps.Display.RestoreDisplaySleepProfile(ctx, *origDisp); err != nil {
			manualCmd := formatManualDisplayRestoreCmd(*origDisp)
			return res, &ExitError{
				Code: 1,
				Err:  fmt.Errorf("恢复安装前显示睡眠设置失败：%w。请手动执行：%s", err, manualCmd),
			}
		}
		p := *origDisp
		res.DisplaySleepRestored = true
		res.RestoredProfile = &p
	} else {
		_, _ = fmt.Fprintln(deps.Stderr, "提示：未记录安装前 displaysleep 快照，已跳过自动还原；如需调整可手动执行：sudo pmset -a displaysleep <分钟>")
	}

	// Step 3 (MANDATORY THIRD): Stop and unload LaunchDaemon.
	// Only ignore confirmed not-loaded errors; on any other error preserve files and ask user to retry.
	if err := deps.Launchctl.Bootout(ctx, "system/"+DaemonLabel); err != nil && !IsServiceNotLoaded(err) {
		return res, &ExitError{
			Code: 1,
			Err:  fmt.Errorf("停止后台服务失败（launchctl bootout）：%w；已保留相关文件，请稍后重试：sudo lid-awake uninstall", err),
		}
	}

	// Post-stop verification: confirm final system values after daemon has exited.
	if disabled, err := deps.Power.GetSleepDisabled(ctx); err == nil && disabled {
		if setErr := deps.Power.SetSleepDisabled(ctx, false); setErr != nil {
			return res, &ExitError{
				Code: 1,
				Err:  fmt.Errorf("停止后台服务后核验 disablesleep 仍为 1，重新恢复失败：%w\n请手动执行：sudo pmset -a disablesleep 0", setErr),
			}
		}
	}
	if origDisp != nil {
		if curProf, err := deps.Display.GetDisplaySleepProfile(ctx); err == nil && curProf != *origDisp {
			if restoreErr := deps.Display.RestoreDisplaySleepProfile(ctx, *origDisp); restoreErr != nil {
				manualCmd := formatManualDisplayRestoreCmd(*origDisp)
				return res, &ExitError{
					Code: 1,
					Err:  fmt.Errorf("停止后台服务后核验 displaysleep 未恢复，重新恢复失败：%w。请手动执行：%s", restoreErr, manualCmd),
				}
			}
		}
	}

	// Step 4: Remove plist, root-managed daemon binary, socket, bootstrap config, and state.json
	// (plus empty parent directories) per spec sections 3.3.6 and 13.3.
	removeIgnoreNotExist := func(path string) error {
		if path == "" {
			return nil
		}
		if err := deps.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}

	var errs []string
	if err := removeIgnoreNotExist(deps.PlistPath); err != nil {
		errs = append(errs, fmt.Sprintf("删除 %s 失败: %v", deps.PlistPath, err))
	}
	if err := removeIgnoreNotExist(deps.DaemonBinaryPath); err != nil {
		errs = append(errs, fmt.Sprintf("删除 %s 失败: %v", deps.DaemonBinaryPath, err))
	}
	if deps.DaemonBinaryPath != "" {
		// Remove empty root-managed daemon parent directory best-effort.
		_ = deps.Remove(filepath.Dir(deps.DaemonBinaryPath))
	}
	if err := removeIgnoreNotExist(deps.SocketPath); err != nil {
		errs = append(errs, fmt.Sprintf("删除 %s 失败: %v", deps.SocketPath, err))
	}
	if err := removeIgnoreNotExist(deps.BootstrapPath); err != nil {
		errs = append(errs, fmt.Sprintf("删除 %s 失败: %v", deps.BootstrapPath, err))
	}
	// Remove empty bootstrap parent directory best-effort.
	_ = deps.Remove(filepath.Dir(deps.BootstrapPath))

	if statePath != "" {
		if err := removeIgnoreNotExist(statePath); err != nil {
			errs = append(errs, fmt.Sprintf("删除 %s 失败: %v", statePath, err))
		}
		// Remove ~/.lid-awake only if empty.
		_ = deps.Remove(filepath.Dir(statePath))
	}

	if len(errs) > 0 {
		return res, &ExitError{Code: 1, Err: fmt.Errorf("%s", strings.Join(errs, "; "))}
	}
	return res, nil
}

func formatManualDisplayRestoreCmd(p core.DisplaySleepProfile) string {
	if p.AC == p.Battery {
		return fmt.Sprintf("sudo pmset -a displaysleep %d", p.AC)
	}
	return fmt.Sprintf("sudo pmset -c displaysleep %d && sudo pmset -b displaysleep %d", p.AC, p.Battery)
}
