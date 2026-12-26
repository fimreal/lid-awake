package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/ipc"
	"git.epurs.com/agentteams/lid-awake/internal/version"
)

const (
	DefaultProbeTimeout = 2 * time.Second

	EnvHomebrewSkipInstall = "HOMEBREW_LID_AWAKE_SKIP_INSTALL"
	EnvSkipBrewInstall     = "LID_AWAKE_SKIP_BREW_INSTALL"
)

// InstallMode selects standard, idempotent, or Homebrew post_install semantics (spec §13.2).
type InstallMode int

const (
	ModeStandard InstallMode = iota
	ModeIdempotent
	ModeFromBrew
)

// ProbeState represents the three-state result of a read-only service probe.
type ProbeState string

const (
	ProbeActive   ProbeState = "active"
	ProbeInactive ProbeState = "inactive"
	ProbeUnknown  ProbeState = "unknown"
)

// IdempotentOutcome describes what InstallIdempotent decided without leaking
// internal implementation details or environment variables.
type IdempotentOutcome string

const (
	OutcomeSkippedEnv            IdempotentOutcome = "skipped-env"
	OutcomeAlreadyRunning        IdempotentOutcome = "already-running"
	OutcomeUnknownDegraded       IdempotentOutcome = "unknown-degraded"
	OutcomeUnsupportedPlatform   IdempotentOutcome = "unsupported-platform"
	OutcomeNeedsSudo             IdempotentOutcome = "needs-sudo"
	OutcomeInstallFailedDegraded IdempotentOutcome = "install-failed-degraded"
	OutcomeInstalled             IdempotentOutcome = "installed"
)

// IdempotentResult summarizes the outcome and non-blocking advisories of
// `lid-awake install --idempotent` / `lid-awake install --from-brew`.
type IdempotentResult struct {
	Outcome           IdempotentOutcome
	LaunchdState      ProbeState
	PingState         ProbeState
	DaemonVersion     string
	CLIVersion        string
	VersionLag        bool
	PlistMissing      bool
	PlistLegacyPath   bool
	ProbeConflict     bool
	ProbeErrSummary   string
	InstallErr        error
	HadInstallWarning bool
	Admin             AdminUser
}

// ErrProbePermissionDenied indicates a read-only probe failed due to permission denial.
var ErrProbePermissionDenied = errors.New("probe permission denied")

// IsProbePermissionDenied reports whether err represents a permission/access denial
// during read-only probing (EACCES / EPERM / unauthorized).
func IsProbePermissionDenied(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrProbePermissionDenied) ||
		errors.Is(err, os.ErrPermission) ||
		errors.Is(err, syscall.EACCES) ||
		errors.Is(err, syscall.EPERM) {
		return true
	}
	var remErr *ipc.RemoteError
	if errors.As(err, &remErr) && (remErr.Code == ipc.ErrCodeUnauthorized || remErr.Code == ipc.ErrCodeForbidden) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"operation not permitted",
		"permission denied",
		"unauthorized",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// IsSkipBrewInstallEnv reports whether the Homebrew post-install skip switch is enabled.
// Reads only process environment variables and never persists or logs their values (spec §13.5-13.6).
func IsSkipBrewInstallEnv(getenv func(string) string) bool {
	if getenv == nil {
		getenv = os.Getenv
	}
	return isTruthySwitch(getenv(EnvHomebrewSkipInstall)) || isTruthySwitch(getenv(EnvSkipBrewInstall))
}

func isTruthySwitch(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

// InstallIdempotent implements spec §13.2 P0-P3 priority matrix for
// `lid-awake install --idempotent` and `lid-awake install --from-brew`.
func InstallIdempotent(ctx context.Context, deps Deps, mode InstallMode) (IdempotentResult, error) {
	deps.fillDefaults()
	var res IdempotentResult
	res.CLIVersion = strings.TrimSpace(deps.CurrentVersion)

	// P0 (highest): --from-brew skip switch immediately exits 0 with zero probes/writes/reloads.
	if mode == ModeFromBrew && IsSkipBrewInstallEnv(deps.Getenv) {
		res.Outcome = OutcomeSkippedEnv
		return res, nil
	}

	// Execute both read-only probes with bounded short timeout (default 2s).
	launchdState, launchdPerm, launchdErr := probeLaunchd(ctx, deps)
	pingState, daemonVer, pingPerm, pingErr := probePing(ctx, deps)
	res.LaunchdState = launchdState
	res.PingState = pingState
	res.DaemonVersion = daemonVer

	// P1 (confirmed running): if EITHER launchd OR ping reports active, NEVER bootout/bootstrap
	// and NEVER write any file, regardless of plist existence, probe conflict, or EUID.
	if launchdState == ProbeActive || pingState == ProbeActive {
		res.Outcome = OutcomeAlreadyRunning
		res.ProbeConflict = launchdState != ProbeActive || pingState != ProbeActive
		if pingState == ProbeActive && isDaemonVersionBehind(daemonVer, res.CLIVersion) {
			res.VersionLag = true
		}
		checkPlistAdvisories(deps, &res)
		return res, nil
	}

	// P2 (unknown fail-safe): neither probe is active and at least one is unknown.
	// Zero writes, zero reloads; --from-brew degrades to exit 0, --idempotent exits 3 (perm) or 1 (runtime).
	if launchdState == ProbeUnknown || pingState == ProbeUnknown {
		isPerm := launchdPerm || pingPerm
		summary := summarizeProbeErrors(launchdErr, pingErr, isPerm)
		res.ProbeErrSummary = summary
		if mode == ModeFromBrew {
			res.Outcome = OutcomeUnknownDegraded
			return res, nil
		}
		code := 1
		if isPerm {
			code = 3
		}
		return res, &ExitError{
			Code: code,
			Err:  fmt.Errorf("无法确认后台服务状态（%s），为避免误覆写已中止；如需安装或修复请手动运行：sudo lid-awake install", summary),
		}
	}

	// P3 (both confirmed inactive: launchd == inactive && ping == inactive).
	if deps.GOOS != "darwin" || deps.GOARCH != "arm64" {
		if mode == ModeFromBrew {
			res.Outcome = OutcomeUnsupportedPlatform
			return res, nil
		}
		return res, &ExitError{
			Code: 3,
			Err:  fmt.Errorf("平台不支持：lid-awake 仅支持 Apple Silicon macOS (darwin/arm64)，当前为 %s/%s", deps.GOOS, deps.GOARCH),
		}
	}

	if deps.EUID() != 0 {
		if mode == ModeFromBrew {
			res.Outcome = OutcomeNeedsSudo
			return res, nil
		}
		return res, &ExitError{
			Code: 3,
			Err:  fmt.Errorf("权限不足：后台服务尚未安装，安装需要管理员权限。请运行：sudo lid-awake install"),
		}
	}

	// EUID == 0 && darwin/arm64 && confirmed not loaded -> run standard §3.3.6 install.
	// Under --from-brew, capture internal stderr warnings so raw underlying errors/paths
	// are never printed directly to the terminal (spec §13.6).
	installDeps := deps
	var warnBuf bytes.Buffer
	if mode == ModeFromBrew {
		installDeps.Stderr = &warnBuf
	}
	admin, err := Install(ctx, installDeps)
	if mode == ModeFromBrew && warnBuf.Len() > 0 {
		res.HadInstallWarning = true
	}
	if err != nil {
		if mode == ModeFromBrew {
			res.Outcome = OutcomeInstallFailedDegraded
			res.InstallErr = err
			return res, nil
		}
		return res, err
	}
	res.Outcome = OutcomeInstalled
	res.Admin = admin
	return res, nil
}

func probeLaunchd(ctx context.Context, deps Deps) (ProbeState, bool, error) {
	probeCtx, cancel := context.WithTimeout(ctx, deps.ProbeTimeout)
	defer cancel()

	loaded, err := deps.Launchctl.IsLoaded(probeCtx, "system/"+DaemonLabel)
	if err == nil {
		if loaded {
			return ProbeActive, false, nil
		}
		return ProbeInactive, false, nil
	}
	if probeCtx.Err() != nil {
		return ProbeUnknown, false, probeCtx.Err()
	}
	if IsServiceNotLoaded(err) {
		return ProbeInactive, false, nil
	}
	if IsProbePermissionDenied(err) {
		return ProbeUnknown, true, err
	}
	return ProbeUnknown, false, err
}

func probePing(ctx context.Context, deps Deps) (ProbeState, string, bool, error) {
	probeCtx, cancel := context.WithTimeout(ctx, deps.ProbeTimeout)
	defer cancel()

	resp, err := deps.PingDaemonInfo(probeCtx)
	if err == nil {
		if strings.EqualFold(strings.TrimSpace(resp.Status), "ok") {
			return ProbeActive, strings.TrimSpace(resp.Version), false, nil
		}
		return ProbeUnknown, "", false, fmt.Errorf("unexpected ping status %q", resp.Status)
	}
	if probeCtx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return ProbeUnknown, "", false, err
	}
	if IsProbePermissionDenied(err) {
		return ProbeUnknown, "", true, err
	}
	if ipc.IsDaemonUnavailable(err) {
		return ProbeInactive, "", false, nil
	}
	return ProbeUnknown, "", false, err
}

func isDaemonVersionBehind(daemonVer, cliVer string) bool {
	daemonVer = strings.TrimSpace(daemonVer)
	cliVer = strings.TrimSpace(cliVer)
	if daemonVer == "" || cliVer == "" {
		return false
	}
	if cmp, ok := version.CompareSemver(daemonVer, cliVer); ok {
		return cmp < 0
	}
	// If CLI is a proper release build and daemon reports a non-semver dev build.
	return !version.IsDevBuild(cliVer) && version.IsDevBuild(daemonVer)
}

func checkPlistAdvisories(deps Deps, res *IdempotentResult) {
	raw, err := deps.ReadFile(deps.PlistPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			res.PlistMissing = true
		}
		return
	}
	prog0, parseErr := ParsePlistProgramArgument0(raw)
	if parseErr != nil {
		res.PlistLegacyPath = true
		return
	}
	if filepath.Clean(prog0) != filepath.Clean(deps.DaemonBinaryPath) {
		res.PlistLegacyPath = true
	}
}

func summarizeProbeErrors(launchdErr, pingErr error, isPerm bool) string {
	var parts []string
	if isPerm {
		parts = append(parts, "permission denied")
	}
	for _, err := range []error{launchdErr, pingErr} {
		if err == nil {
			continue
		}
		var netErr net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
			if !containsString(parts, "probe timeout") {
				parts = append(parts, "probe timeout")
			}
			continue
		}
		if errors.Is(err, context.Canceled) {
			if !containsString(parts, "probe canceled") {
				parts = append(parts, "probe canceled")
			}
			continue
		}
	}
	if len(parts) == 0 {
		return "probe error"
	}
	return strings.Join(parts, ", ")
}

func containsString(items []string, needle string) bool {
	for _, it := range items {
		if it == needle {
			return true
		}
	}
	return false
}
