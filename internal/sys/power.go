package sys

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"time"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
)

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
	runner CommandRunner
}

func NewPMSetPowerController(runner CommandRunner) *PMSetPowerController {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &PMSetPowerController{runner: runner}
}

func (p *PMSetPowerController) GetSleepDisabled(ctx context.Context) (bool, error) {
	out, err := p.runner.Output(ctx, "pmset", "-g")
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
	out, err := p.runner.Output(ctx, "pmset", "-a", "disablesleep", val)
	if err != nil {
		return fmt.Errorf("pmset -a disablesleep %s failed: %w (output: %s)", val, err, string(out))
	}
	return nil
}

// MacSystemProbe queries `pmset -g batt`, `ioreg -r -k AppleClamshellState`,
// and `system_profiler SPDisplaysDataType -json`.
type MacSystemProbe struct {
	runner CommandRunner
}

func NewMacSystemProbe(runner CommandRunner) *MacSystemProbe {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &MacSystemProbe{runner: runner}
}

func (p *MacSystemProbe) Snapshot(ctx context.Context) (core.SystemSnapshot, error) {
	snap := core.SystemSnapshot{
		PowerSource:     core.PowerUnknown,
		BatteryPercent:  0,
		LidState:        core.LidUnknown,
		ExternalDisplay: nil,
		ThermalPressure: core.ThermalNominal,
	}

	var battErr, lidErr error
	if out, err := p.runner.Output(ctx, "pmset", "-g", "batt"); err == nil {
		if src, pct, pErr := ParsePMSetBatt(string(out)); pErr == nil {
			snap.PowerSource = src
			snap.BatteryPercent = pct
		} else {
			battErr = pErr
		}
	} else {
		battErr = err
	}

	if out, err := p.runner.Output(ctx, "ioreg", "-r", "-k", "AppleClamshellState"); err == nil {
		if lid, lErr := ParseIORegClamshell(string(out)); lErr == nil {
			snap.LidState = lid
		} else {
			lidErr = lErr
		}
	} else {
		lidErr = err
	}

	// External display probe is best-effort; on failure ExternalDisplay remains nil (fail-safe in engine).
	if out, err := p.runner.Output(ctx, "system_profiler", "SPDisplaysDataType", "-json"); err == nil {
		if hasExt, dErr := ParseSystemProfilerDisplays(string(out)); dErr == nil {
			v := hasExt
			snap.ExternalDisplay = &v
		}
	}

	if battErr != nil && lidErr != nil {
		return snap, fmt.Errorf("system probe failed: batt=%v; lid=%v", battErr, lidErr)
	}
	return snap, nil
}
