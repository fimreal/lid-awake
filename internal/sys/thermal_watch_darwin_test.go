//go:build darwin

package sys

import (
	"context"
	"testing"
	"time"
)

func TestNotifyUtilThermalWatcherEmitsAndCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	w := &NotifyUtilThermalWatcher{
		cmdName:       "/bin/sh",
		cmdArgs:       []string{"-c", "echo com.apple.system.thermalpressurelevel; sleep 5"},
		retryInterval: 50 * time.Millisecond,
	}
	ch := w.Watch(ctx)

	select {
	case _, ok := <-ch:
		if !ok {
			t.Fatalf("watcher channel closed prematurely")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for thermal watcher event")
	}

	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			// Drain buffered event if any, then wait for close.
			select {
			case _, ok2 := <-ch:
				if ok2 {
					t.Fatalf("expected channel close after cancel")
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for watcher channel close")
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for watcher shutdown")
	}
}
