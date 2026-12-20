package daemon

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
	"git.epurs.com/multica_agents/lid-awake/internal/ipc"
)

type fakePower struct {
	mu       sync.Mutex
	disabled bool
}

func (f *fakePower) GetSleepDisabled(_ context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.disabled, nil
}

func (f *fakePower) SetSleepDisabled(_ context.Context, d bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disabled = d
	return nil
}

type fakeProbe struct {
	mu   sync.Mutex
	snap core.SystemSnapshot
}

func (f *fakeProbe) Snapshot(_ context.Context) (core.SystemSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap, nil
}

func (f *fakeProbe) set(snap core.SystemSnapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap = snap
}

type chanWatcher struct {
	ch chan struct{}
}

func (w *chanWatcher) Watch(ctx context.Context) <-chan struct{} {
	out := make(chan struct{}, 1)
	go func() {
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case <-w.ch:
				select {
				case out <- struct{}{}:
				default:
				}
			}
		}
	}()
	return out
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

func TestDaemonPowerEventAndExpiryTimer(t *testing.T) {
	sockDir, err := os.MkdirTemp("", "la-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "d.sock")

	pwr := &fakePower{}
	prb := &fakeProbe{snap: core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  90,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	}}
	watcher := &chanWatcher{ch: make(chan struct{}, 1)}

	eng := core.NewEngine(pwr, prb, realClock{}, nil, nil)
	d := New(eng, realClock{}, Options{
		SocketPath:        sock,
		ReconcileInterval: time.Hour,
		PowerWatcher:      watcher,
	})

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- d.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-errCh
	})

	client := ipc.NewClient(sock)
	waitDaemon(t, 2*time.Second, func() bool {
		_, err := client.Ping(context.Background())
		return err == nil
	})

	// 1. Enable --on ac -> SleepDisabled becomes true.
	if _, err := client.Enable(context.Background(), core.OnAC, ""); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	waitDaemon(t, 2*time.Second, func() bool {
		st, err := client.Status(context.Background())
		return err == nil && st.Actual.SleepDisabled
	})

	// 2. Simulate unplugging AC + power event notification -> immediately pauses SleepDisabled!
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerBattery,
		BatteryPercent:  80,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	watcher.ch <- struct{}{}
	waitDaemon(t, 2*time.Second, func() bool {
		st, err := client.Status(context.Background())
		return err == nil && !st.Actual.SleepDisabled && st.Effective.Reason != nil && *st.Effective.Reason == core.ReasonOnBattery
	})

	// 3. Replug AC + enable --for 150ms -> expiry timer automatically turns SleepDisabled back off!
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  85,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	if _, err := client.Enable(context.Background(), core.OnAC, "150ms"); err != nil {
		t.Fatalf("Enable --for 150ms: %v", err)
	}
	waitDaemon(t, 2*time.Second, func() bool {
		st, err := client.Status(context.Background())
		return err == nil && !st.Desired.Enabled && !st.Actual.SleepDisabled && st.Effective.Reason != nil && *st.Effective.Reason == core.ReasonExpired
	})
}

func waitDaemon(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", timeout)
}
