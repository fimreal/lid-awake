package sys

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
)

// PMSetDisplayController implements core.DisplayController via macOS `pmset` (spec section 4.5.3 & 9.1).
type PMSetDisplayController struct {
	runner  CommandRunner
	timeout time.Duration
}

func NewPMSetDisplayController(runner CommandRunner) *PMSetDisplayController {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &PMSetDisplayController{
		runner:  runner,
		timeout: DefaultPowerCmdTimeout,
	}
}

func (d *PMSetDisplayController) cmdTimeout() time.Duration {
	if d.timeout > 0 {
		return d.timeout
	}
	return DefaultPowerCmdTimeout
}

func (d *PMSetDisplayController) GetDisplaySleep(ctx context.Context) (int, error) {
	cmdCtx, cancel := withBoundedTimeout(ctx, d.cmdTimeout())
	defer cancel()
	out, err := d.runner.Output(cmdCtx, "pmset", "-g")
	if err != nil {
		return 0, fmt.Errorf("pmset -g failed: %w (output: %s)", err, strings.TrimSpace(string(out)))
	}
	minutes, found, err := ParsePMSetGDisplaySleep(string(out))
	if err != nil {
		return 0, fmt.Errorf("parse pmset -g displaysleep: %w", err)
	}
	if !found {
		return 0, fmt.Errorf("displaysleep not present in pmset -g output")
	}
	return minutes, nil
}

func (d *PMSetDisplayController) GetDisplaySleepProfile(ctx context.Context) (core.DisplaySleepProfile, error) {
	cmdCtx, cancel := withBoundedTimeout(ctx, d.cmdTimeout())
	out, err := d.runner.Output(cmdCtx, "pmset", "-g", "custom")
	cancel()
	var (
		ac, batt *int
	)
	if err == nil {
		ac, batt, err = ParsePMSetGCustom(string(out))
	}

	if ac == nil || batt == nil {
		// Fallback to active `pmset -g` displaysleep for missing AC or Battery section (spec section 3.3.6).
		fallback, fbErr := d.GetDisplaySleep(ctx)
		if fbErr != nil {
			if err != nil {
				return core.DisplaySleepProfile{}, fmt.Errorf("pmset -g custom failed (%v) and pmset -g fallback failed (%w)", err, fbErr)
			}
			return core.DisplaySleepProfile{}, fbErr
		}
		if ac == nil {
			v := fallback
			ac = &v
		}
		if batt == nil {
			v := fallback
			batt = &v
		}
	}

	return core.DisplaySleepProfile{
		AC:      *ac,
		Battery: *batt,
	}, nil
}

func (d *PMSetDisplayController) SetDisplaySleepAll(ctx context.Context, minutes int) error {
	val := strconv.Itoa(minutes)
	cmdCtx, cancel := withBoundedTimeout(ctx, d.cmdTimeout())
	defer cancel()
	out, err := d.runner.Output(cmdCtx, "pmset", "-a", "displaysleep", val)
	if err != nil {
		return fmt.Errorf("pmset -a displaysleep %s failed: %w (output: %s)", val, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (d *PMSetDisplayController) RestoreDisplaySleepProfile(ctx context.Context, profile core.DisplaySleepProfile) error {
	if profile.AC == profile.Battery {
		return d.SetDisplaySleepAll(ctx, profile.AC)
	}
	acVal := strconv.Itoa(profile.AC)
	acCtx, acCancel := withBoundedTimeout(ctx, d.cmdTimeout())
	out, err := d.runner.Output(acCtx, "pmset", "-c", "displaysleep", acVal)
	acCancel()
	if err != nil {
		return fmt.Errorf("pmset -c displaysleep %s failed: %w (output: %s)", acVal, err, strings.TrimSpace(string(out)))
	}
	battVal := strconv.Itoa(profile.Battery)
	battCtx, battCancel := withBoundedTimeout(ctx, d.cmdTimeout())
	out, err = d.runner.Output(battCtx, "pmset", "-b", "displaysleep", battVal)
	battCancel()
	if err != nil {
		return fmt.Errorf("pmset -b displaysleep %s failed: %w (output: %s)", battVal, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (d *PMSetDisplayController) DisplaySleepNow(ctx context.Context) error {
	cmdCtx, cancel := withBoundedTimeout(ctx, d.cmdTimeout())
	defer cancel()
	out, err := d.runner.Output(cmdCtx, "pmset", "displaysleepnow")
	if err != nil {
		return fmt.Errorf("pmset displaysleepnow failed: %w (output: %s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// MacConsoleUserResolver resolves the active macOS GUI console user UID via `stat -f %u /dev/console`.
type MacConsoleUserResolver struct {
	runner  CommandRunner
	timeout time.Duration
}

func NewMacConsoleUserResolver(runner CommandRunner) *MacConsoleUserResolver {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &MacConsoleUserResolver{
		runner:  runner,
		timeout: DefaultProbeCmdTimeout,
	}
}

func (r *MacConsoleUserResolver) cmdTimeout() time.Duration {
	if r.timeout > 0 {
		return r.timeout
	}
	return DefaultProbeCmdTimeout
}

func (r *MacConsoleUserResolver) ActiveConsoleUID(ctx context.Context) (int, bool, error) {
	cmdCtx, cancel := withBoundedTimeout(ctx, r.cmdTimeout())
	defer cancel()
	out, err := r.runner.Output(cmdCtx, "stat", "-f", "%u", "/dev/console")
	if err != nil {
		return 0, false, fmt.Errorf("stat /dev/console failed: %w (output: %s)", err, strings.TrimSpace(string(out)))
	}
	if cmdCtx.Err() != nil {
		return 0, false, fmt.Errorf("stat /dev/console cancelled: %w", cmdCtx.Err())
	}
	uidStr := strings.TrimSpace(string(out))
	uid, err := strconv.Atoi(uidStr)
	if err != nil {
		return 0, false, fmt.Errorf("parse /dev/console uid %q: %w", uidStr, err)
	}
	if uid <= 0 {
		// UID 0 (root/loginwindow) indicates no active GUI login session (spec section 4.5.4).
		return 0, false, nil
	}
	return uid, true, nil
}

// LaunchctlScreenLocker executes `launchctl asuser <uid> <installed-binary-path> __lock-screen`
// from the root daemon into the console user's Aqua session (spec section 2.3 & 4.5.4).
type LaunchctlScreenLocker struct {
	binaryPath string
	runner     CommandRunner
}

func NewLaunchctlScreenLocker(binaryPath string, runner CommandRunner) *LaunchctlScreenLocker {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &LaunchctlScreenLocker{
		binaryPath: binaryPath,
		runner:     runner,
	}
}

func (l *LaunchctlScreenLocker) LockImmediate(ctx context.Context, uid int) error {
	if l.binaryPath == "" {
		return fmt.Errorf("screen locker binary path is empty")
	}
	if uid <= 0 {
		return fmt.Errorf("invalid console uid %d", uid)
	}
	out, err := l.runner.Output(ctx, "launchctl", "asuser", strconv.Itoa(uid), l.binaryPath, "__lock-screen")
	if err != nil {
		return fmt.Errorf("launchctl asuser %d __lock-screen failed: %w (output: %s)", uid, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// MacScreenLockPolicyProbe reads `sysadminctl -screenLock status` (spec section 2.3 & 4.5.4).
type MacScreenLockPolicyProbe struct {
	runner  CommandRunner
	euidFn  func() int
	timeout time.Duration
}

func NewMacScreenLockPolicyProbe(runner CommandRunner) *MacScreenLockPolicyProbe {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &MacScreenLockPolicyProbe{
		runner:  runner,
		euidFn:  os.Geteuid,
		timeout: DefaultProbeCmdTimeout,
	}
}

func (p *MacScreenLockPolicyProbe) cmdTimeout() time.Duration {
	if p.timeout > 0 {
		return p.timeout
	}
	return DefaultProbeCmdTimeout
}

func (p *MacScreenLockPolicyProbe) GetScreenLockPolicy(ctx context.Context, uid *int) (core.ScreenLockPolicy, error) {
	probeCtx, cancel := withBoundedTimeout(ctx, p.cmdTimeout())
	defer cancel()

	var (
		out []byte
		err error
	)
	if uid != nil && *uid > 0 && p.euidFn != nil && p.euidFn() == 0 {
		out, err = p.runner.Output(probeCtx, "launchctl", "asuser", strconv.Itoa(*uid), "/usr/sbin/sysadminctl", "-screenLock", "status")
	} else {
		out, err = p.runner.Output(probeCtx, "/usr/sbin/sysadminctl", "-screenLock", "status")
	}
	// Check command error and timeout/cancellation FIRST: never trust output from a failed command (spec section 4.5.4).
	if err != nil {
		return core.ScreenLockPolicy{Mode: core.ScreenLockUnknown, DelaySeconds: 0}, fmt.Errorf("sysadminctl -screenLock status failed: %w (output: %s)", err, strings.TrimSpace(string(out)))
	}
	if probeCtx.Err() != nil {
		return core.ScreenLockPolicy{Mode: core.ScreenLockUnknown, DelaySeconds: 0}, fmt.Errorf("sysadminctl -screenLock status cancelled: %w", probeCtx.Err())
	}
	return ParseSysadminctlScreenLock(string(out)), nil
}
