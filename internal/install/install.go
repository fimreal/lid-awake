package install

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
	"git.epurs.com/multica_agents/lid-awake/internal/ipc"
	"git.epurs.com/multica_agents/lid-awake/internal/store"
	"git.epurs.com/multica_agents/lid-awake/internal/sys"
)

const (
	DaemonLabel       = "com.lid-awake.daemon"
	DefaultPlistPath  = "/Library/LaunchDaemons/com.lid-awake.daemon.plist"
	DefaultLogPath    = "/var/log/lid-awake.log"
	PlistPerm         = 0o644
	DefaultReadyWait  = 5 * time.Second
	DefaultPollPeriod = 100 * time.Millisecond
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

// Launchctl abstracts launchctl bootout/bootstrap for unit testing.
type Launchctl interface {
	Bootout(ctx context.Context, serviceTarget string) error
	Bootstrap(ctx context.Context, domainTarget, plistPath string) error
}

// ExecLaunchctl runs the real macOS launchctl binary.
type ExecLaunchctl struct {
	Runner sys.CommandRunner
}

func (l ExecLaunchctl) Bootout(ctx context.Context, serviceTarget string) error {
	r := l.Runner
	if r == nil {
		r = sys.ExecRunner{}
	}
	_, err := r.Output(ctx, "launchctl", "bootout", serviceTarget)
	return err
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

// Deps holds injectable dependencies for Install and Uninstall.
type Deps struct {
	GOOS          string
	GOARCH        string
	EUID          func() int
	Power         core.PowerController
	Display       core.DisplayController
	Launchctl     Launchctl
	PlistPath     string
	SocketPath    string
	BootstrapPath string
	LogPath       string
	BinaryPath    func() (string, error)
	ResolveAdmin  func() (AdminUser, error)
	PingDaemon    func(ctx context.Context) error
	Chown         func(path string, uid, gid int) error
	Remove        func(path string) error
	WriteFile     func(path string, data []byte, perm os.FileMode) error
	Now           func() time.Time
	Stderr        io.Writer
	ReadyTimeout  time.Duration
	PollInterval  time.Duration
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
	if d.SocketPath == "" {
		d.SocketPath = ipc.DefaultSocketPath
	}
	if d.BootstrapPath == "" {
		d.BootstrapPath = store.DefaultBootstrapPath
	}
	if d.LogPath == "" {
		d.LogPath = DefaultLogPath
	}
	if d.BinaryPath == nil {
		d.BinaryPath = resolveExecutablePath
	}
	if d.ResolveAdmin == nil {
		d.ResolveAdmin = ResolveAdminUserFromEnv
	}
	if d.PingDaemon == nil {
		client := ipc.NewClient(d.SocketPath)
		d.PingDaemon = func(ctx context.Context) error {
			_, err := client.Ping(ctx)
			return err
		}
	}
	if d.Chown == nil {
		d.Chown = os.Chown
	}
	if d.Remove == nil {
		d.Remove = os.Remove
	}
	if d.WriteFile == nil {
		d.WriteFile = os.WriteFile
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Stderr == nil {
		d.Stderr = os.Stderr
	}
	if d.ReadyTimeout <= 0 {
		d.ReadyTimeout = DefaultReadyWait
	}
	if d.PollInterval <= 0 {
		d.PollInterval = DefaultPollPeriod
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

	// 4. Capture pre-install displaysleep snapshot with reinstall protection (spec section 3.3.6).
	var (
		origDisplaySleep  *core.CapturedDisplaySleepProfile
		overrideActive    bool
		preOverrideBackup *core.DisplaySleepProfile
	)
	if existing, loadErr := store.LoadBootstrap(deps.BootstrapPath); loadErr == nil && existing.OriginalDisplaySleep != nil {
		// Reinstall protection: preserve original_display_sleep and any in-progress override state.
		origCopy := *existing.OriginalDisplaySleep
		origDisplaySleep = &origCopy
		overrideActive = existing.DisplaySleepOverrideActive
		if existing.PreOverrideDisplaySleep != nil {
			p := *existing.PreOverrideDisplaySleep
			preOverrideBackup = &p
		}
	} else if deps.Display != nil {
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

	// 7. Write LaunchDaemon plist (0644, root:wheel).
	binPath, err := deps.BinaryPath()
	if err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("解析可执行文件路径失败: %w", err)}
	}
	plistContent := GeneratePlist(binPath, deps.LogPath)
	if err := os.MkdirAll(filepath.Dir(deps.PlistPath), 0o755); err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("准备 plist 目录失败: %w", err)}
	}
	if err := deps.WriteFile(deps.PlistPath, []byte(plistContent), PlistPerm); err != nil {
		return AdminUser{}, &ExitError{Code: 1, Err: fmt.Errorf("写入 %s 失败: %w", deps.PlistPath, err)}
	}
	_ = os.Chmod(deps.PlistPath, PlistPerm)
	_ = deps.Chown(deps.PlistPath, 0, 0)

	// 8. Bootout existing service (ignore not-loaded error) and bootstrap fresh.
	_ = deps.Launchctl.Bootout(ctx, "system/"+DaemonLabel)
	if err := deps.Launchctl.Bootstrap(ctx, "system", deps.PlistPath); err != nil {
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
//  1. pmset -a disablesleep 0 (MUST succeed first)
//  2. Restore pre-install displaysleep from daemon.json (MUST succeed if snapshot exists)
//  3. launchctl bootout system/com.lid-awake.daemon
//  4. Remove plist, socket, bootstrap config, ~/.lid-awake/state.json (and empty ~/.lid-awake)
func Uninstall(ctx context.Context, deps Deps) error {
	deps.fillDefaults()

	if deps.EUID() != 0 {
		return &ExitError{
			Code: 3,
			Err:  fmt.Errorf("权限不足：卸载后台服务需要管理员权限。请运行：sudo lid-awake uninstall"),
		}
	}

	// Step 1 (MANDATORY FIRST): Force pmset -a disablesleep 0.
	if err := deps.Power.SetSleepDisabled(ctx, false); err != nil {
		return &ExitError{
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
			return &ExitError{
				Code: 1,
				Err:  fmt.Errorf("恢复安装前显示睡眠设置失败：%w。请手动执行：%s", err, manualCmd),
			}
		}
	} else {
		_, _ = fmt.Fprintln(deps.Stderr, "提示：未记录安装前 displaysleep 快照，已跳过自动还原；如需调整可手动执行：sudo pmset -a displaysleep <分钟>")
	}

	// Step 3: Stop and unload LaunchDaemon (ignore not-loaded errors).
	_ = deps.Launchctl.Bootout(ctx, "system/"+DaemonLabel)

	// Step 4: Remove plist, socket, bootstrap config, and state.json (plus empty ~/.lid-awake).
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
		return &ExitError{Code: 1, Err: fmt.Errorf("%s", strings.Join(errs, "; "))}
	}
	return nil
}

func formatManualDisplayRestoreCmd(p core.DisplaySleepProfile) string {
	if p.AC == p.Battery {
		return fmt.Sprintf("sudo pmset -a displaysleep %d", p.AC)
	}
	return fmt.Sprintf("sudo pmset -c displaysleep %d && sudo pmset -b displaysleep %d", p.AC, p.Battery)
}
