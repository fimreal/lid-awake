package sys

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
)

const (
	// DefaultProbeCmdTimeout bounds individual read-only system probes so a hanging
	// OS command (such as system_profiler or sysadminctl) never blocks indefinitely.
	DefaultProbeCmdTimeout = 2 * time.Second
	// DefaultPowerCmdTimeout bounds pmset read/write commands.
	DefaultPowerCmdTimeout = 5 * time.Second
	// DefaultExternalDisplayTTL is the recommended short cache TTL for system_profiler
	// in daemon mode (spec section 4.5.5).
	DefaultExternalDisplayTTL = 5 * time.Second
	// DefaultExternalDisplayWait is the max time a cached Snapshot waits when no fresh
	// external-display sample is available before degrading fail-safe to nil.
	DefaultExternalDisplayWait = 500 * time.Millisecond
)

func withBoundedTimeout(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	if limit <= 0 {
		return ctx, func() {}
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= limit {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, limit)
}

// CommandRunner runs OS commands and optionally captures combined output.
type CommandRunner interface {
	core.ProcessRunner
	Output(ctx context.Context, name string, args ...string) ([]byte, error)
}

// ExecRunner executes real OS commands via os/exec.
type ExecRunner struct{}

// Run executes name with args and returns exit code (128+sig on signal termination).
func (ExecRunner) Run(ctx context.Context, name string, args []string) (int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
			if ws.Signaled() {
				return 128 + int(ws.Signal()), err
			}
			return ws.ExitStatus(), err
		}
		return exitErr.ExitCode(), err
	}
	return 1, err
}

// Output runs name with args and returns combined stdout/stderr.
func (ExecRunner) Output(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.CombinedOutput()
}

// RealClock implements core.Clock using standard time.
type RealClock struct{}

func (RealClock) Now() time.Time                         { return time.Now() }
func (RealClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// PMSetPowerController drives macOS sleep disabling via `pmset -a disablesleep 0/1`.
type PMSetPowerController struct {
	runner  CommandRunner
	timeout time.Duration
}

func NewPMSetPowerController(runner CommandRunner) *PMSetPowerController {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &PMSetPowerController{
		runner:  runner,
		timeout: DefaultPowerCmdTimeout,
	}
}

func (p *PMSetPowerController) cmdTimeout() time.Duration {
	if p.timeout > 0 {
		return p.timeout
	}
	return DefaultPowerCmdTimeout
}

func (p *PMSetPowerController) GetSleepDisabled(ctx context.Context) (bool, error) {
	cmdCtx, cancel := withBoundedTimeout(ctx, p.cmdTimeout())
	defer cancel()
	out, err := p.runner.Output(cmdCtx, "pmset", "-g")
	if err != nil {
		return false, fmt.Errorf("pmset -g failed: %w (output: %s)", err, string(out))
	}
	disabled, _, err := ParsePMSetG(string(out))
	if err != nil {
		return false, fmt.Errorf("parse pmset -g: %w", err)
	}
	return disabled, nil
}

func (p *PMSetPowerController) SetSleepDisabled(ctx context.Context, disabled bool) error {
	val := "0"
	if disabled {
		val = "1"
	}
	cmdCtx, cancel := withBoundedTimeout(ctx, p.cmdTimeout())
	defer cancel()
	out, err := p.runner.Output(cmdCtx, "pmset", "-a", "disablesleep", val)
	if err != nil {
		return fmt.Errorf("pmset -a disablesleep %s failed: %w (output: %s)", val, err, string(out))
	}
	return nil
}

// SystemProbeOptions configures timeouts and optional external display caching on MacSystemProbe.
type SystemProbeOptions struct {
	CmdTimeout        time.Duration
	ExtDisplayTimeout time.Duration
	ExtDisplayTTL     time.Duration
	ExtDisplayWait    time.Duration
	Now               func() time.Time
}

// MacSystemProbe queries `pmset -g batt`, `ioreg -r -k AppleClamshellState`,
// `notifyutil -g com.apple.system.thermalpressurelevel`, and `system_profiler SPDisplaysDataType -json`.
type MacSystemProbe struct {
	runner            CommandRunner
	cmdTimeout        time.Duration
	extDisplayTimeout time.Duration
	extDisplayTTL     time.Duration
	extDisplayWait    time.Duration
	nowFn             func() time.Time

	extMu          sync.Mutex
	extCached      *bool
	extCachedAt    time.Time
	extHasEntry    bool
	extInFlight    bool
	extRefreshDone chan struct{}
}

func NewMacSystemProbe(runner CommandRunner) *MacSystemProbe {
	return NewMacSystemProbeWithOptions(runner, SystemProbeOptions{})
}

func NewMacSystemProbeWithOptions(runner CommandRunner, opts SystemProbeOptions) *MacSystemProbe {
	if runner == nil {
		runner = ExecRunner{}
	}
	cmdTimeout := opts.CmdTimeout
	if cmdTimeout <= 0 {
		cmdTimeout = DefaultProbeCmdTimeout
	}
	extTimeout := opts.ExtDisplayTimeout
	if extTimeout <= 0 {
		extTimeout = cmdTimeout
	}
	extWait := opts.ExtDisplayWait
	if extWait <= 0 {
		extWait = DefaultExternalDisplayWait
	}
	if extWait > extTimeout {
		extWait = extTimeout
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &MacSystemProbe{
		runner:            runner,
		cmdTimeout:        cmdTimeout,
		extDisplayTimeout: extTimeout,
		extDisplayTTL:     opts.ExtDisplayTTL,
		extDisplayWait:    extWait,
		nowFn:             nowFn,
	}
}

func (p *MacSystemProbe) probeExternalDisplaySync(ctx context.Context) *bool {
	extCtx, cancel := withBoundedTimeout(ctx, p.extDisplayTimeout)
	defer cancel()
	out, err := p.runner.Output(extCtx, "system_profiler", "SPDisplaysDataType", "-json")
	if err != nil || extCtx.Err() != nil {
		return nil
	}
	hasExt, dErr := ParseSystemProfilerDisplays(string(out))
	if dErr != nil {
		return nil
	}
	v := hasExt
	return &v
}

func cloneBoolPtr(v *bool) *bool {
	if v == nil {
		return nil
	}
	cp := *v
	return &cp
}

func (p *MacSystemProbe) probeExternalDisplayCached(ctx context.Context) *bool {
	now := p.nowFn()
	maxAge := 2 * p.extDisplayTTL

	p.extMu.Lock()
	if p.extHasEntry && now.Sub(p.extCachedAt) < p.extDisplayTTL {
		res := cloneBoolPtr(p.extCached)
		p.extMu.Unlock()
		return res
	}

	// Start a single-flight background refresh bounded by extDisplayTimeout.
	if !p.extInFlight {
		p.extInFlight = true
		done := make(chan struct{})
		p.extRefreshDone = done
		go func() {
			refCtx, cancel := context.WithTimeout(context.Background(), p.extDisplayTimeout)
			defer cancel()
			val := p.probeExternalDisplaySync(refCtx)
			fetchedAt := p.nowFn()

			p.extMu.Lock()
			p.extCached = val
			p.extCachedAt = fetchedAt
			p.extHasEntry = true
			p.extInFlight = false
			close(done)
			p.extMu.Unlock()
		}()
	}

	// If we still have a recent cached value within maxAge, return it immediately
	// without blocking on system_profiler.
	if p.extHasEntry && now.Sub(p.extCachedAt) < maxAge {
		res := cloneBoolPtr(p.extCached)
		p.extMu.Unlock()
		return res
	}
	done := p.extRefreshDone
	p.extMu.Unlock()

	// No fresh cache yet: wait briefly up to extDisplayWait, otherwise fail-safe to nil.
	timer := time.NewTimer(p.extDisplayWait)
	defer timer.Stop()
	select {
	case <-done:
		p.extMu.Lock()
		res := cloneBoolPtr(p.extCached)
		p.extMu.Unlock()
		return res
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return nil
	}
}

func (p *MacSystemProbe) Snapshot(ctx context.Context) (core.SystemSnapshot, error) {
	snap := core.SystemSnapshot{
		PowerSource:     core.PowerUnknown,
		BatteryPercent:  0,
		LidState:        core.LidUnknown,
		ExternalDisplay: nil,
		ThermalPressure: core.ThermalUnknown,
	}

	var battErr, lidErr error
	battCtx, battCancel := withBoundedTimeout(ctx, p.cmdTimeout)
	out, err := p.runner.Output(battCtx, "pmset", "-g", "batt")
	battCtxErr := battCtx.Err()
	battCancel()
	if err == nil && battCtxErr == nil {
		if src, pct, pErr := ParsePMSetBatt(string(out)); pErr == nil {
			snap.PowerSource = src
			snap.BatteryPercent = pct
		} else {
			battErr = pErr
		}
	} else if err != nil {
		battErr = err
	} else {
		battErr = battCtxErr
	}

	lidCtx, lidCancel := withBoundedTimeout(ctx, p.cmdTimeout)
	out, err = p.runner.Output(lidCtx, "ioreg", "-r", "-k", "AppleClamshellState")
	lidCtxErr := lidCtx.Err()
	lidCancel()
	if err == nil && lidCtxErr == nil {
		if lid, lErr := ParseIORegClamshell(string(out)); lErr == nil {
			snap.LidState = lid
		} else {
			lidErr = lErr
		}
	} else if err != nil {
		lidErr = err
	} else {
		lidErr = lidCtxErr
	}

	// Thermal pressure probe via `notifyutil -g com.apple.system.thermalpressurelevel`
	// (CGO_ENABLED=0 compatible, spec section 4.2.5); failure/timeout degrades fail-safe to unknown.
	thermCtx, thermCancel := withBoundedTimeout(ctx, p.cmdTimeout)
	out, err = p.runner.Output(thermCtx, "notifyutil", "-g", ThermalPressureNotifyKey)
	thermCtxErr := thermCtx.Err()
	thermCancel()
	if err == nil && thermCtxErr == nil {
		if pressure, tErr := ParseNotifyUtilThermalPressure(string(out)); tErr == nil {
			snap.ThermalPressure = pressure
		}
	}

	// External display probe is best-effort with independent short timeout (and optional TTL cache);
	// on failure or timeout ExternalDisplay remains nil (fail-safe in engine, spec section 4.5.5).
	if p.extDisplayTTL > 0 {
		snap.ExternalDisplay = p.probeExternalDisplayCached(ctx)
	} else {
		snap.ExternalDisplay = p.probeExternalDisplaySync(ctx)
	}

	if battErr != nil && lidErr != nil {
		return snap, fmt.Errorf("system probe failed: batt=%v; lid=%v", battErr, lidErr)
	}
	return snap, nil
}
