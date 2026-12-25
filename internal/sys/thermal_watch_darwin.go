//go:build darwin

package sys

import (
	"bufio"
	"context"
	"os/exec"
	"time"
)

const defaultThermalWatchRetry = 5 * time.Second

// NotifyUtilThermalWatcher watches macOS Darwin thermal pressure level transitions
// via `notifyutil -w com.apple.system.thermalpressurelevel` (pure Go, CGO_ENABLED=0 compatible,
// spec section 4.2.5 & 4.3).
type NotifyUtilThermalWatcher struct {
	cmdName       string
	cmdArgs       []string
	retryInterval time.Duration
}

// NewThermalEventWatcher creates a Darwin thermal pressure event watcher without cgo.
func NewThermalEventWatcher() *NotifyUtilThermalWatcher {
	return &NotifyUtilThermalWatcher{
		cmdName:       "notifyutil",
		cmdArgs:       []string{"-w", ThermalPressureNotifyKey},
		retryInterval: defaultThermalWatchRetry,
	}
}

func (w *NotifyUtilThermalWatcher) Watch(ctx context.Context) <-chan struct{} {
	ch := make(chan struct{}, 1)
	cmdName := w.cmdName
	if cmdName == "" {
		cmdName = "notifyutil"
	}
	cmdArgs := w.cmdArgs
	if len(cmdArgs) == 0 {
		cmdArgs = []string{"-w", ThermalPressureNotifyKey}
	}
	retry := w.retryInterval
	if retry <= 0 {
		retry = defaultThermalWatchRetry
	}

	go func() {
		defer close(ch)
		for ctx.Err() == nil {
			cmd := exec.CommandContext(ctx, cmdName, cmdArgs...)
			stdout, err := cmd.StdoutPipe()
			if err == nil {
				if err = cmd.Start(); err == nil {
					scanner := bufio.NewScanner(stdout)
					for scanner.Scan() {
						select {
						case ch <- struct{}{}:
						default:
						}
					}
					_ = cmd.Wait()
				}
			}
			if ctx.Err() != nil {
				return
			}
			timer := time.NewTimer(retry)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()

	return ch
}
