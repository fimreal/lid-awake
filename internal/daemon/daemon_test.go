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

type fakeDisplay struct {
	mu           sync.Mutex
	current      int
	profile      core.DisplaySleepProfile
	setCalls     []int
	restoreCalls []core.DisplaySleepProfile
}

func (f *fakeDisplay) GetDisplaySleep(_ context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current, nil
}
func (f *fakeDisplay) GetDisplaySleepProfile(_ context.Context) (core.DisplaySleepProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.profile, nil
}
func (f *fakeDisplay) SetDisplaySleepAll(_ context.Context, m int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setCalls = append(f.setCalls, m)
	f.current = m
	return nil
}
func (f *fakeDisplay) RestoreDisplaySleepProfile(_ context.Context, p core.DisplaySleepProfile) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restoreCalls = append(f.restoreCalls, p)
	f.current = p.AC
	f.profile = p
	return nil
}
func (f *fakeDisplay) DisplaySleepNow(_ context.Context) error { return nil }

type fakeLocker struct {
	mu    sync.Mutex
	calls []int
}

func (f *fakeLocker) LockImmediate(_ context.Context, uid int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, uid)
	return nil
}

type fakeConsole struct{}

func (fakeConsole) ActiveConsoleUID(_ context.Context) (int, bool, error) { return 501, true, nil }

func TestDaemonLidWatcherDebounceAndRestore(t *testing.T) {
	sockDir, err := os.MkdirTemp("", "la-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "d.sock")

	extFalse := false
	pwr := &fakePower{}
	prb := &fakeProbe{snap: core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  95,
		LidState:        core.LidOpen,
		ExternalDisplay: &extFalse,
		ThermalPressure: core.ThermalNominal,
	}}
	disp := &fakeDisplay{current: 10, profile: core.DisplaySleepProfile{AC: 10, Battery: 5}}
	locker := &fakeLocker{}
	lidWatcher := &chanWatcher{ch: make(chan struct{}, 1)}

	eng := core.NewEngine(
		pwr,
		prb,
		realClock{},
		nil,
		nil,
		core.WithDisplayController(disp),
		core.WithScreenLocker(locker),
		core.WithConsoleUserResolver(fakeConsole{}),
		core.WithLidCloseDebounce(80*time.Millisecond),
	)
	d := New(eng, realClock{}, Options{
		SocketPath:        sock,
		ReconcileInterval: time.Hour,
		LidPollInterval:   time.Hour,
		LidWatcher:        lidWatcher,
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

	if _, err := client.Enable(context.Background(), core.OnAC, ""); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	// Emit lid closed event -> daemon arms 80ms debounce timer -> automatically sets displaysleep=1 and locks!
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  95,
		LidState:        core.LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: core.ThermalNominal,
	})
	lidWatcher.ch <- struct{}{}

	waitDaemon(t, 2*time.Second, func() bool {
		locker.mu.Lock()
		lockCnt := len(locker.calls)
		locker.mu.Unlock()
		disp.mu.Lock()
		setCnt := len(disp.setCalls)
		disp.mu.Unlock()
		return lockCnt == 1 && setCnt == 1
	})

	// Emit lid open event -> restores displaysleep {10, 5}.
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  95,
		LidState:        core.LidOpen,
		ExternalDisplay: &extFalse,
		ThermalPressure: core.ThermalNominal,
	})
	lidWatcher.ch <- struct{}{}

	waitDaemon(t, 2*time.Second, func() bool {
		disp.mu.Lock()
		defer disp.mu.Unlock()
		return len(disp.restoreCalls) == 1 && disp.restoreCalls[0] == (core.DisplaySleepProfile{AC: 10, Battery: 5})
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
