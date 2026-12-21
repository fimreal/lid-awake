package sys

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	defaultTerminatePollInterval = 50 * time.Millisecond
	defaultKillSettleWindow      = 200 * time.Millisecond
)

// ProcessSignaler sends POSIX signals to a PID (abstracted for unit testing).
type ProcessSignaler interface {
	Signal(pid int, sig syscall.Signal) error
}

// OSSignaler sends real POSIX signals via syscall.Kill.
type OSSignaler struct{}

func (OSSignaler) Signal(pid int, sig syscall.Signal) error {
	return syscall.Kill(pid, sig)
}

// OSLeaseTerminator verifies process owner UID (anti-PID-reuse) before sending
// SIGTERM with a grace window and optional SIGKILL escalation (spec section 2.3 & 3.3.8).
type OSLeaseTerminator struct {
	runner       CommandRunner
	signaler     ProcessSignaler
	pollInterval time.Duration
	cmdTimeout   time.Duration
}

// NewOSLeaseTerminator constructs a LeaseTerminator backed by `ps` and `syscall.Kill`.
func NewOSLeaseTerminator(runner CommandRunner) *OSLeaseTerminator {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &OSLeaseTerminator{
		runner:       runner,
		signaler:     OSSignaler{},
		pollInterval: defaultTerminatePollInterval,
		cmdTimeout:   DefaultProbeCmdTimeout,
	}
}

// NewOSLeaseTerminatorWithOptions constructs an OSLeaseTerminator with injectable signaler/poll interval for testing.
func NewOSLeaseTerminatorWithOptions(runner CommandRunner, signaler ProcessSignaler, pollInterval time.Duration) *OSLeaseTerminator {
	t := NewOSLeaseTerminator(runner)
	if signaler != nil {
		t.signaler = signaler
	}
	if pollInterval > 0 {
		t.pollInterval = pollInterval
	}
	return t
}

func (t *OSLeaseTerminator) inspectProcess(ctx context.Context, pid int) (uid uint32, alive bool, err error) {
	if pid <= 0 {
		return 0, false, nil
	}
	cmdCtx, cancel := withBoundedTimeout(ctx, t.cmdTimeout)
	defer cancel()
	out, runErr := t.runner.Output(cmdCtx, "ps", "-o", "uid=,stat=", "-p", strconv.Itoa(pid))
	if runErr != nil {
		// On macOS/Linux, `ps -p <missing>` exits with code 1 and empty output.
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) && strings.TrimSpace(string(out)) == "" {
			return 0, false, nil
		}
		// Fallback for fake CommandRunners returning a generic error with empty output when process does not exist.
		if strings.TrimSpace(string(out)) == "" && cmdCtx.Err() == nil && errors.Is(runErr, syscall.ESRCH) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("inspect pid %d owner: %w", pid, runErr)
	}
	return ParsePSUIDStat(string(out))
}

func (t *OSLeaseTerminator) matchingAlive(ctx context.Context, pid int, ownerUID uint32) (bool, error) {
	if pid <= 0 {
		return false, nil
	}
	uid, alive, err := t.inspectProcess(ctx, pid)
	if err != nil {
		return false, err
	}
	if !alive || uid != ownerUID {
		return false, nil
	}
	return true, nil
}

func (t *OSLeaseTerminator) anyTargetAlive(ctx context.Context, pid int, childPID *int, ownerUID uint32) (bool, error) {
	wAlive, err := t.matchingAlive(ctx, pid, ownerUID)
	if err != nil {
		return false, err
	}
	if wAlive {
		return true, nil
	}
	if childPID != nil && *childPID > 0 && *childPID != pid {
		return t.matchingAlive(ctx, *childPID, ownerUID)
	}
	return false, nil
}

func (t *OSLeaseTerminator) signalIfMatching(ctx context.Context, pid int, ownerUID uint32, sig syscall.Signal) (sent bool, err error) {
	alive, err := t.matchingAlive(ctx, pid, ownerUID)
	if err != nil {
		return false, err
	}
	if !alive {
		return false, nil
	}
	if err := t.signaler.Signal(pid, sig); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// TerminateLeaseProcess implements core.LeaseTerminator (spec section 2.3, 3.3.8, 9.1):
// 1. Verify target process exists and its UID matches ownerUID (anti-PID-reuse).
// 2. Prefer SIGTERM to wrapper pid; if wrapper is gone (or UID mismatch), fall back to childPID.
// 3. Wait up to grace duration for exit; if still alive, escalate to SIGKILL on matching wrapper & child.
func (t *OSLeaseTerminator) TerminateLeaseProcess(ctx context.Context, pid int, childPID *int, ownerUID uint32, grace time.Duration) (string, bool, error) {
	sentSig := ""

	// Prefer signaling wrapper PID first so it forwards SIGTERM and flushes logs cleanly.
	sent, err := t.signalIfMatching(ctx, pid, ownerUID, syscall.SIGTERM)
	if err != nil {
		return "", false, fmt.Errorf("send SIGTERM to pid %d: %w", pid, err)
	}
	if sent {
		sentSig = "SIGTERM"
	} else if childPID != nil && *childPID > 0 && *childPID != pid {
		// Wrapper already gone (or PID reused by another user): check childPID.
		sent, err = t.signalIfMatching(ctx, *childPID, ownerUID, syscall.SIGTERM)
		if err != nil {
			return "", false, fmt.Errorf("send SIGTERM to child pid %d: %w", *childPID, err)
		}
		if sent {
			sentSig = "SIGTERM"
		}
	}

	// Neither wrapper nor child alive with matching UID -> idempotent success (ESRCH / already exited).
	if sentSig == "" {
		return "", true, nil
	}

	// Wait up to grace period for process(es) to exit.
	pollInterval := t.pollInterval
	if pollInterval <= 0 {
		pollInterval = defaultTerminatePollInterval
	}
	if grace > 0 {
		deadline := time.Now().Add(grace)
		for {
			alive, err := t.anyTargetAlive(ctx, pid, childPID, ownerUID)
			if err != nil {
				return sentSig, false, err
			}
			if !alive {
				return sentSig, true, nil
			}
			remaining := time.Until(deadline)
			if remaining <= 0 {
				break
			}
			wait := pollInterval
			if remaining < wait {
				wait = remaining
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return sentSig, false, ctx.Err()
			case <-timer.C:
			}
		}
	} else {
		alive, err := t.anyTargetAlive(ctx, pid, childPID, ownerUID)
		if err != nil {
			return sentSig, false, err
		}
		if !alive {
			return sentSig, true, nil
		}
	}

	// Grace elapsed and matching process(es) still alive: escalate to SIGKILL (re-verifying UID).
	killedAny := false
	wSent, wErr := t.signalIfMatching(ctx, pid, ownerUID, syscall.SIGKILL)
	if wErr != nil {
		return "SIGKILL", false, fmt.Errorf("send SIGKILL to pid %d: %w", pid, wErr)
	}
	if wSent {
		killedAny = true
	}
	if childPID != nil && *childPID > 0 && *childPID != pid {
		cSent, cErr := t.signalIfMatching(ctx, *childPID, ownerUID, syscall.SIGKILL)
		if cErr != nil {
			return "SIGKILL", false, fmt.Errorf("send SIGKILL to child pid %d: %w", *childPID, cErr)
		}
		if cSent {
			killedAny = true
		}
	}

	if killedAny {
		sentSig = "SIGKILL"
		// Brief settle poll to observe kernel reaping after SIGKILL.
		settleDeadline := time.Now().Add(defaultKillSettleWindow)
		for {
			alive, err := t.anyTargetAlive(ctx, pid, childPID, ownerUID)
			if err != nil {
				return sentSig, false, err
			}
			if !alive {
				return sentSig, true, nil
			}
			if time.Now().After(settleDeadline) {
				return sentSig, false, nil
			}
			timer := time.NewTimer(pollInterval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return sentSig, false, ctx.Err()
			case <-timer.C:
			}
		}
	}

	alive, err := t.anyTargetAlive(ctx, pid, childPID, ownerUID)
	if err != nil {
		return sentSig, false, err
	}
	return sentSig, !alive, nil
}
