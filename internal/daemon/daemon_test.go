package daemon

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/install"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
	"git.epurs.com/agentteams/lid-awake/internal/store"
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

type countingProbe struct {
	mu    sync.Mutex
	snap  core.SystemSnapshot
	calls atomic.Int64
}

func (p *countingProbe) Snapshot(_ context.Context) (core.SystemSnapshot, error) {
	p.calls.Add(1)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snap, nil
}

func (p *countingProbe) set(s core.SystemSnapshot) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.snap = s
}

type countingClock struct {
	afterCalls atomic.Int64
}

func (*countingClock) Now() time.Time { return time.Now() }
func (c *countingClock) After(d time.Duration) <-chan time.Time {
	c.afterCalls.Add(1)
	return time.After(d)
}

// Regression test for Major #2: after debounce deadline expires while ioreg keeps
// returning unknown, the daemon MUST consume the deadline once (no 1ms retry spin),
// hand retry over to 1.5s lid poll / lid events, and preserve lid-open cancellation.
func TestDaemonDebounceDoesNotSpin1msOnUnknownLid(t *testing.T) {
	t.Run("no_1ms_spin_and_settles_on_subsequent_closed_event", func(t *testing.T) {
		sockDir, err := os.MkdirTemp("", "la-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
		sock := filepath.Join(sockDir, "d.sock")

		extFalse := false
		pwr := &fakePower{}
		prb := &countingProbe{snap: core.SystemSnapshot{
			PowerSource:     core.PowerAC,
			BatteryPercent:  95,
			LidState:        core.LidOpen,
			ExternalDisplay: &extFalse,
			ThermalPressure: core.ThermalNominal,
		}}
		clk := &countingClock{}
		disp := &fakeDisplay{current: 10, profile: core.DisplaySleepProfile{AC: 10, Battery: 5}}
		locker := &fakeLocker{}
		lidWatcher := &chanWatcher{ch: make(chan struct{}, 2)}

		eng := core.NewEngine(
			pwr,
			prb,
			clk,
			nil,
			nil,
			core.WithDisplayController(disp),
			core.WithScreenLocker(locker),
			core.WithConsoleUserResolver(fakeConsole{}),
			core.WithLidCloseDebounce(30*time.Millisecond),
		)
		d := New(eng, clk, Options{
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

		// Transition open -> closed to arm 30ms debounce, then immediately make ioreg fail (LidUnknown).
		prb.set(core.SystemSnapshot{
			PowerSource:     core.PowerAC,
			BatteryPercent:  95,
			LidState:        core.LidClosed,
			ExternalDisplay: &extFalse,
		})
		lidWatcher.ch <- struct{}{}
		waitDaemon(t, time.Second, func() bool {
			return eng.NextLidDebounce() != nil
		})

		prb.set(core.SystemSnapshot{
			PowerSource:     core.PowerAC,
			BatteryPercent:  95,
			LidState:        core.LidUnknown,
			ExternalDisplay: &extFalse,
		})
		callsBefore := prb.calls.Load()
		afterBefore := clk.afterCalls.Load()

		// Wait 150ms (5x the 30ms debounce). With the old 1ms spin bug this triggered >100 snapshots/timers!
		time.Sleep(150 * time.Millisecond)

		deltaCalls := prb.calls.Load() - callsBefore
		deltaAfter := clk.afterCalls.Load() - afterBefore
		if deltaCalls > 5 || deltaAfter > 2 {
			t.Fatalf("detected debounce spin on LidUnknown: snapshots=%d timerArms=%d in 150ms", deltaCalls, deltaAfter)
		}
		if eng.NextLidDebounce() != nil {
			t.Fatalf("expected consumed debounce deadline to return nil")
		}
		if !eng.NeedsLidPoll() {
			t.Fatalf("expected fallback lid poll to remain active while debounce awaits confirmation")
		}

		// When ioreg recovers and confirms LidClosed on next lid event/poll, settles and locks once.
		prb.set(core.SystemSnapshot{
			PowerSource:     core.PowerAC,
			BatteryPercent:  95,
			LidState:        core.LidClosed,
			ExternalDisplay: &extFalse,
		})
		lidWatcher.ch <- struct{}{}
		waitDaemon(t, 2*time.Second, func() bool {
			locker.mu.Lock()
			defer locker.mu.Unlock()
			return len(locker.calls) == 1
		})
	})

	t.Run("lid_open_after_unknown_expiry_cancels_debounce", func(t *testing.T) {
		sockDir, err := os.MkdirTemp("", "la-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
		sock := filepath.Join(sockDir, "d.sock")

		extFalse := false
		pwr := &fakePower{}
		prb := &countingProbe{snap: core.SystemSnapshot{
			PowerSource:     core.PowerAC,
			BatteryPercent:  95,
			LidState:        core.LidOpen,
			ExternalDisplay: &extFalse,
			ThermalPressure: core.ThermalNominal,
		}}
		disp := &fakeDisplay{current: 10, profile: core.DisplaySleepProfile{AC: 10, Battery: 5}}
		locker := &fakeLocker{}
		lidWatcher := &chanWatcher{ch: make(chan struct{}, 2)}

		eng := core.NewEngine(
			pwr,
			prb,
			realClock{},
			nil,
			nil,
			core.WithDisplayController(disp),
			core.WithScreenLocker(locker),
			core.WithConsoleUserResolver(fakeConsole{}),
			core.WithLidCloseDebounce(30*time.Millisecond),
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

		prb.set(core.SystemSnapshot{PowerSource: core.PowerAC, BatteryPercent: 95, LidState: core.LidClosed, ExternalDisplay: &extFalse})
		lidWatcher.ch <- struct{}{}
		waitDaemon(t, time.Second, func() bool { return eng.NextLidDebounce() != nil })

		prb.set(core.SystemSnapshot{PowerSource: core.PowerAC, BatteryPercent: 95, LidState: core.LidUnknown, ExternalDisplay: &extFalse})
		time.Sleep(80 * time.Millisecond)

		// Lid opens -> must cancel debounce with 0 locks and 0 displaysleep overrides!
		prb.set(core.SystemSnapshot{PowerSource: core.PowerAC, BatteryPercent: 95, LidState: core.LidOpen, ExternalDisplay: &extFalse})
		lidWatcher.ch <- struct{}{}
		time.Sleep(80 * time.Millisecond)

		locker.mu.Lock()
		lockCnt := len(locker.calls)
		locker.mu.Unlock()
		disp.mu.Lock()
		setCnt := len(disp.setCalls)
		disp.mu.Unlock()
		if lockCnt != 0 || setCnt != 0 {
			t.Fatalf("expected lid open to cancel debounce: locks=%d dispSets=%d", lockCnt, setCnt)
		}
	})
}

type recordingPower struct {
	mu       sync.Mutex
	disabled bool
	record   func(string)
}

func (r *recordingPower) GetSleepDisabled(_ context.Context) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.disabled, nil
}

func (r *recordingPower) SetSleepDisabled(_ context.Context, d bool) error {
	r.mu.Lock()
	r.disabled = d
	rec := r.record
	r.mu.Unlock()
	if rec != nil {
		if d {
			rec("pmset:1")
		} else {
			rec("pmset:0")
		}
	}
	return nil
}

type recordingDisplay struct {
	mu      sync.Mutex
	current int
	profile core.DisplaySleepProfile
	record  func(string)
}

func (r *recordingDisplay) GetDisplaySleep(_ context.Context) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.current, nil
}

func (r *recordingDisplay) GetDisplaySleepProfile(_ context.Context) (core.DisplaySleepProfile, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.profile, nil
}

func (r *recordingDisplay) SetDisplaySleepAll(_ context.Context, m int) error {
	r.mu.Lock()
	r.current = m
	r.profile = core.DisplaySleepProfile{AC: m, Battery: m}
	rec := r.record
	r.mu.Unlock()
	if rec != nil {
		rec(fmt.Sprintf("display:set:%d", m))
	}
	return nil
}

func (r *recordingDisplay) RestoreDisplaySleepProfile(_ context.Context, p core.DisplaySleepProfile) error {
	r.mu.Lock()
	r.current = p.AC
	r.profile = p
	rec := r.record
	r.mu.Unlock()
	if rec != nil {
		rec(fmt.Sprintf("display:restore:%d/%d", p.AC, p.Battery))
	}
	return nil
}

func (r *recordingDisplay) DisplaySleepNow(_ context.Context) error { return nil }

type funcLaunchctl struct {
	onBootout func(target string) error
}

func (funcLaunchctl) IsLoaded(_ context.Context, _ string) (bool, error) { return true, nil }

func (f funcLaunchctl) Bootout(_ context.Context, target string) error {
	if f.onBootout != nil {
		return f.onBootout(target)
	}
	return nil
}

func (funcLaunchctl) Bootstrap(_ context.Context, _, _ string) error { return nil }

// Regression test for Major #5: uninstalling while persistent policy is enabled,
// lid is closed (displaysleep overridden to 1), AND a long-lived `run` lease UDS
// connection is open must follow strict 4-step order AND leave final system values
// at SleepDisabled=false and displaysleep={15, 5} after the daemon completely exits.
func TestUninstallWithActivePolicyClosedLidAndRunLease(t *testing.T) {
	tmp := t.TempDir()
	sockDir, err := os.MkdirTemp("", "la-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "d.sock")

	adminHome := filepath.Join(tmp, "Users", "alice")
	stateDir := filepath.Join(adminHome, store.StateDirName)
	statePath := filepath.Join(stateDir, store.StateFileName)
	plistPath := filepath.Join(tmp, "com.lid-awake.daemon.plist")
	bootPath := filepath.Join(tmp, "db", "daemon.json")

	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plistPath, []byte(`<plist/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	capturedAt := time.Now().UTC()
	if err := store.SaveBootstrap(bootPath, core.BootstrapConfig{
		SchemaVersion: 1,
		StatePath:     statePath,
		OwnerUID:      501,
		OwnerGID:      20,
		OwnerHome:     adminHome,
		OwnerUser:     "alice",
		OriginalDisplaySleep: &core.CapturedDisplaySleepProfile{
			AC:         15,
			Battery:    5,
			CapturedAt: &capturedAt,
		},
	}); err != nil {
		t.Fatal(err)
	}

	extFalse := false
	pwr := &recordingPower{}
	disp := &recordingDisplay{current: 15, profile: core.DisplaySleepProfile{AC: 15, Battery: 5}}
	prb := &fakeProbe{snap: core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  100,
		LidState:        core.LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: core.ThermalNominal,
	}}
	stStore := store.NewFileStateStore(statePath, -1, -1)
	ovStore := store.NewBootstrapDisplayOverrideStore(bootPath)

	eng := core.NewEngine(
		pwr,
		prb,
		realClock{},
		stStore,
		nil,
		core.WithDisplayController(disp),
		core.WithDisplayOverrideStore(ovStore),
	)
	d := New(eng, realClock{}, Options{
		SocketPath:        sockPath,
		ReconcileInterval: 20 * time.Millisecond, // aggressive ticker to catch any race!
		LidPollInterval:   20 * time.Millisecond,
	})

	daemonCtx, daemonCancel := context.WithCancel(context.Background())
	daemonDone := make(chan error, 1)
	go func() { daemonDone <- d.Run(daemonCtx) }()

	client := ipc.NewClient(sockPath)
	waitDaemon(t, 2*time.Second, func() bool {
		_, err := client.Ping(context.Background())
		return err == nil
	})

	// 1. Enable persistent policy on AC with closed lid -> disablesleep=1, displaysleep=1.
	if _, err := client.Enable(context.Background(), core.OnAC, ""); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	// 2. Open an active long-lived `run` lease UDS connection!
	leaseConn, err := client.OpenLease(context.Background(), ipc.AcquireLeaseRequest{
		PID:      4242,
		Command:  "sleep 3600",
		Detached: false,
	})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	defer leaseConn.Close()

	waitDaemon(t, 2*time.Second, func() bool {
		pwr.mu.Lock()
		sd := pwr.disabled
		pwr.mu.Unlock()
		disp.mu.Lock()
		cur := disp.current
		disp.mu.Unlock()
		return sd && cur == 1
	})

	// Start recording uninstall command sequence now.
	var (
		evMu   sync.Mutex
		events []string
	)
	appendEv := func(s string) {
		evMu.Lock()
		events = append(events, s)
		evMu.Unlock()
	}
	pwr.mu.Lock()
	pwr.record = appendEv
	pwr.mu.Unlock()
	disp.mu.Lock()
	disp.record = appendEv
	disp.mu.Unlock()

	var stderr bytes.Buffer
	res, err := install.Uninstall(context.Background(), install.Deps{
		EUID:          func() int { return 0 },
		Power:         pwr,
		Display:       disp,
		SocketPath:    sockPath,
		PlistPath:     plistPath,
		BootstrapPath: bootPath,
		Stderr:        &stderr,
		Launchctl: funcLaunchctl{
			onBootout: func(target string) error {
				appendEv("bootout:" + target)
				// Simulate launchctl bootout stopping daemon and waiting for full exit
				// (which closes leaseConn on the server side!).
				daemonCancel()
				<-daemonDone
				return nil
			},
		},
		Remove: func(path string) error {
			appendEv("remove:" + path)
			return os.Remove(path)
		},
	})
	if err != nil {
		t.Fatalf("Uninstall error: %v (stderr=%s)", err, stderr.String())
	}
	if !res.DisplaySleepRestored {
		t.Fatalf("expected DisplaySleepRestored=true")
	}

	// Assert strict 4-step order: disablesleep 0 -> displaysleep restore -> bootout -> file removals.
	evMu.Lock()
	recorded := append([]string(nil), events...)
	evMu.Unlock()
	if len(recorded) < 4 ||
		recorded[0] != "pmset:0" ||
		recorded[1] != "display:restore:15/5" ||
		recorded[2] != "bootout:system/"+install.DaemonLabel {
		t.Fatalf("unexpected uninstall command sequence: %v", recorded)
	}
	// Assert NO daemon write undid restoration during or after bootout!
	for _, ev := range recorded[3:] {
		if ev == "pmset:1" || ev == "display:set:1" {
			t.Fatalf("daemon re-wrote pmset after uninstall restoration: %v", recorded)
		}
	}

	// Assert FINAL system values after daemon has completely exited.
	pwr.mu.Lock()
	finalSleepDisabled := pwr.disabled
	pwr.mu.Unlock()
	disp.mu.Lock()
	finalDisplayProfile := disp.profile
	disp.mu.Unlock()

	if finalSleepDisabled {
		t.Fatalf("final SleepDisabled must be false after uninstall, got true (events=%v)", recorded)
	}
	if finalDisplayProfile != (core.DisplaySleepProfile{AC: 15, Battery: 5}) {
		t.Fatalf("final displaysleep must be {15, 5} after uninstall, got %+v (events=%v)", finalDisplayProfile, recorded)
	}
}

type stubDaemonTerminator struct {
	mu    sync.Mutex
	calls []int
}

func (s *stubDaemonTerminator) TerminateLeaseProcess(_ context.Context, pid int, _ *int, _ uint32, _ time.Duration) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, pid)
	return "SIGTERM", true, nil
}

func TestDaemonLeaseStopAndPerLeasePolicyLifecycle(t *testing.T) {
	sockDir, err := os.MkdirTemp("", "la-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "d.sock")

	extFalse := false
	pwr := &fakePower{}
	prb := &fakeProbe{snap: core.SystemSnapshot{
		PowerSource:     core.PowerBattery,
		BatteryPercent:  80,
		LidState:        core.LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: core.ThermalNominal,
	}}
	disp := &fakeDisplay{current: 10, profile: core.DisplaySleepProfile{AC: 10, Battery: 5}}
	term := &stubDaemonTerminator{}

	eng := core.NewEngine(
		pwr,
		prb,
		realClock{},
		nil,
		nil,
		core.WithDisplayController(disp),
		core.WithLeaseTerminator(term),
	)
	d := New(eng, realClock{}, Options{
		SocketPath:        sock,
		ReconcileInterval: time.Hour,
		LidPollInterval:   time.Hour,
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

	// Configure global display_sleep=0, lock=false (NeedsLidPoll should be false).
	if _, err := client.ConfigSetDisplaySleep(context.Background(), 0); err != nil {
		t.Fatalf("ConfigSetDisplaySleep: %v", err)
	}
	if _, err := client.ConfigSetLockOnLidClose(context.Background(), false); err != nil {
		t.Fatalf("ConfigSetLockOnLidClose: %v", err)
	}
	if eng.NeedsLidPoll() {
		t.Fatalf("expected NeedsLidPoll=false initially")
	}

	// Open lease overriding --on battery --display-sleep 2 while lid is closed on battery.
	onBatt := core.OnBattery
	dsTwo := 2
	leaseConn, err := client.OpenLease(context.Background(), ipc.AcquireLeaseRequest{
		PID:      9001,
		Command:  "sleep 30",
		Detached: true,
		Policy: &core.LeasePolicy{
			On:           &onBatt,
			DisplaySleep: &dsTwo,
		},
	})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	defer leaseConn.Close()

	if !leaseConn.Result.Awake || !pwr.disabled || disp.current != 2 || !eng.NeedsLidPoll() {
		t.Fatalf("expected awake=true, displaysleep=2, NeedsLidPoll=true; got res=%+v disabled=%v disp=%d poll=%v",
			leaseConn.Result, pwr.disabled, disp.current, eng.NeedsLidPoll())
	}

	// Verify lease_list shows the lease and its policy.
	list, err := client.LeaseList(context.Background())
	if err != nil || len(list.Leases) != 1 || list.Leases[0].Policy.DisplaySleep == nil || *list.Leases[0].Policy.DisplaySleep != 2 {
		t.Fatalf("unexpected LeaseList: (%+v, %v)", list, err)
	}

	// Stop lease via lease_stop -> releases lease, restores displaysleep & SleepDisabled=false, invokes terminator.
	stopRes, err := client.LeaseStop(context.Background(), leaseConn.Result.LeaseID)
	if err != nil {
		t.Fatalf("LeaseStop: %v", err)
	}
	if !stopRes.Stopped || stopRes.Awake || pwr.disabled || disp.current != 10 || eng.NeedsLidPoll() {
		t.Fatalf("expected full restore after LeaseStop: res=%+v disabled=%v disp=%d poll=%v",
			stopRes, pwr.disabled, disp.current, eng.NeedsLidPoll())
	}
	term.mu.Lock()
	termCalls := len(term.calls)
	term.mu.Unlock()
	if termCalls != 1 {
		t.Fatalf("expected 1 terminator call, got %d", termCalls)
	}
}

type stubEventWatcher struct {
	ch chan struct{}
}

func (s *stubEventWatcher) Watch(ctx context.Context) <-chan struct{} {
	out := make(chan struct{}, 1)
	go func() {
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-s.ch:
				if !ok {
					return
				}
				select {
				case out <- struct{}{}:
				default:
				}
			}
		}
	}()
	return out
}

func TestDaemonThermalWatcherTriggersImmediateGuardrailLock(t *testing.T) {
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
		BatteryPercent:  90,
		LidState:        core.LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: core.ThermalNominal,
	}}
	disp := &fakeDisplay{current: 10, profile: core.DisplaySleepProfile{AC: 10, Battery: 5}}
	thermWatcher := &stubEventWatcher{ch: make(chan struct{}, 1)}

	eng := core.NewEngine(
		pwr,
		prb,
		realClock{},
		nil,
		nil,
		core.WithDisplayController(disp),
	)
	d := New(eng, realClock{}, Options{
		SocketPath:        sock,
		ReconcileInterval: time.Hour,
		LidPollInterval:   time.Hour,
		ThermalWatcher:    thermWatcher,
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
	if !pwr.disabled || disp.current != 1 {
		t.Fatalf("expected active keep-awake & displaysleep=1 before thermal event, got disabled=%v disp=%d", pwr.disabled, disp.current)
	}

	// Simulate macOS thermal pressure spike to Trapping and notify via ThermalWatcher.
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  90,
		LidState:        core.LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: core.ThermalTrapping,
	})
	thermWatcher.ch <- struct{}{}

	waitDaemon(t, 2*time.Second, func() bool {
		pwr.mu.Lock()
		sd := pwr.disabled
		pwr.mu.Unlock()
		disp.mu.Lock()
		ds := disp.current
		disp.mu.Unlock()
		return !sd && ds == 10
	})

	rep, err := client.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !rep.Guardrails.Thermal.Active || rep.Effective.Reason == nil || *rep.Effective.Reason != core.ReasonThermal {
		t.Fatalf("expected thermal lock active after watcher event, got %+v", rep)
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestDaemonThermalWatcherOffModeSilentNoDisabling(t *testing.T) {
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
		BatteryPercent:  90,
		LidState:        core.LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: core.ThermalNominal,
	}}
	disp := &fakeDisplay{current: 10, profile: core.DisplaySleepProfile{AC: 10, Battery: 5}}
	thermWatcher := &stubEventWatcher{ch: make(chan struct{}, 1)}
	var logs syncBuffer
	logger := log.New(&logs, "", 0)

	eng := core.NewEngine(
		pwr,
		prb,
		realClock{},
		nil,
		logger,
		core.WithDisplayController(disp),
	)
	d := New(eng, realClock{}, Options{
		SocketPath:        sock,
		ReconcileInterval: time.Hour,
		LidPollInterval:   time.Hour,
		Logger:            logger,
		ThermalWatcher:    thermWatcher,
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

	if _, err := client.ConfigSetThermalGuardrail(context.Background(), core.ThermalGuardrailOff); err != nil {
		t.Fatalf("ConfigSetThermalGuardrail(off): %v", err)
	}
	if _, err := client.Enable(context.Background(), core.OnAC, ""); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	// Spike thermal pressure to Trapping and notify via ThermalWatcher.
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  90,
		LidState:        core.LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: core.ThermalTrapping,
	})
	thermWatcher.ch <- struct{}{}

	waitDaemon(t, 2*time.Second, func() bool {
		rep, err := client.Status(context.Background())
		return err == nil && rep.Actual.ThermalPressure == core.ThermalTrapping
	})

	rep, err := client.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !rep.Effective.Awake || rep.WillSleepOnLidClose || !rep.Desired.Enabled {
		t.Fatalf("expected keep-awake to stay enabled in off mode, got %+v", rep)
	}
	if rep.Guardrails.Thermal.Enabled || rep.Guardrails.Thermal.Active || rep.Guardrails.Thermal.Pressure != core.ThermalTrapping {
		t.Fatalf("unexpected thermal guardrail state in off mode: %+v", rep.Guardrails.Thermal)
	}
	if strings.Contains(logs.String(), "thermal guardrail") {
		t.Fatalf("expected no thermal guardrail warning log in off mode, got: %q", logs.String())
	}
	pwr.mu.Lock()
	sd := pwr.disabled
	pwr.mu.Unlock()
	disp.mu.Lock()
	ds := disp.current
	disp.mu.Unlock()
	if !sd || ds != 1 {
		t.Fatalf("expected disablesleep=1 & displaysleep=1 preserved, got disabled=%v disp=%d", sd, ds)
	}
}
