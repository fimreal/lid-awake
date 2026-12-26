package menubar

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/cli"
	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
)

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []clockWaiter
}

type clockWaiter struct {
	deadline time.Time
	ch       chan time.Time
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{now: start}
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeClock) After(d time.Duration) <-chan time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- f.now
		return ch
	}
	f.waiters = append(f.waiters, clockWaiter{deadline: f.now.Add(d), ch: ch})
	return ch
}

func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	now := f.now
	remaining := f.waiters[:0]
	var fire []chan time.Time
	for _, w := range f.waiters {
		if !w.deadline.After(now) {
			fire = append(fire, w.ch)
		} else {
			remaining = append(remaining, w.chWaiter())
		}
	}
	f.waiters = remaining
	f.mu.Unlock()
	for _, ch := range fire {
		select {
		case ch <- now:
		default:
		}
	}
}

func (w clockWaiter) chWaiter() clockWaiter { return w }

type mockMenuClient struct {
	mu          sync.Mutex
	statusFn    func(ctx context.Context, call int) (core.StatusReport, error)
	enableFn    func(ctx context.Context, on core.OnPolicy, forDur string) (core.StatusReport, error)
	disableFn   func(ctx context.Context) (core.StatusReport, error)
	stopLeaseFn func(ctx context.Context, leaseID string) (core.LeaseStopResult, error)
	statusCalls atomic.Int32
}

func (m *mockMenuClient) Ping(ctx context.Context) (ipc.PingResponse, error) {
	return ipc.PingResponse{Status: "ok", Version: "v0.1.7"}, nil
}

func (m *mockMenuClient) Status(ctx context.Context) (core.StatusReport, error) {
	n := int(m.statusCalls.Add(1))
	m.mu.Lock()
	fn := m.statusFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx, n)
	}
	return baseOnlineReport(), nil
}

func (m *mockMenuClient) Enable(ctx context.Context, on core.OnPolicy, forDuration string) (core.StatusReport, error) {
	m.mu.Lock()
	fn := m.enableFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx, on, forDuration)
	}
	r := baseOnlineReport()
	r.Desired.Enabled = true
	r.Desired.On = on
	r.Effective.Awake = true
	r.WillSleepOnLidClose = false
	r.Actual.SleepDisabled = true
	return r, nil
}

func (m *mockMenuClient) Disable(ctx context.Context) (core.StatusReport, error) {
	m.mu.Lock()
	fn := m.disableFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx)
	}
	return baseOnlineReport(), nil
}

func (m *mockMenuClient) ListLeases(ctx context.Context) ([]core.Lease, error) {
	return []core.Lease{}, nil
}

func (m *mockMenuClient) StopLease(ctx context.Context, leaseID string) (core.LeaseStopResult, error) {
	m.mu.Lock()
	fn := m.stopLeaseFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx, leaseID)
	}
	return core.LeaseStopResult{LeaseID: leaseID, Stopped: true, ProcessExited: true}, nil
}

func TestLeasePrivacyRedactionAcrossUIAndLogs(t *testing.T) {
	secretCmd := "curl -H \"Authorization: Bearer secret-tok-98765\" https://internal.corp/private"
	secretPath := "/Users/alice/.lid-awake/logs/run-lease-2.log"
	childPID := 51024

	r := baseOnlineReport()
	r.Desired.Enabled = false
	r.Effective.Awake = true
	r.WillSleepOnLidClose = false
	r.Actual.SleepDisabled = true
	r.Desired.ActiveLeases = []core.Lease{
		{
			ID:       "lease-1",
			PID:      48210,
			Command:  "make -j8 SECRET_KEY=hunter2",
			Detached: false,
		},
		{
			ID:       "lease-2",
			PID:      51020,
			ChildPID: &childPID,
			Command:  secretCmd,
			Detached: true,
			LogPath:  &secretPath,
		},
	}

	var diagMu sync.Mutex
	var diagLines []string

	client := &mockMenuClient{
		statusFn: func(ctx context.Context, call int) (core.StatusReport, error) {
			return r, nil
		},
		stopLeaseFn: func(ctx context.Context, leaseID string) (core.LeaseStopResult, error) {
			return core.LeaseStopResult{}, &ipc.RemoteError{
				Code:    ipc.ErrCodeForbidden,
				Message: "lease lease-2 owned by alice running " + secretCmd + " log " + secretPath,
			}
		},
	}

	ctrl := NewController(ControllerConfig{
		Client:        client,
		Clock:         newFakeClock(time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)),
		InitialActive: true,
		LangFn:        func() cli.Language { return cli.LanguageSimplifiedChinese },
		DiagLog: func(s string) {
			diagMu.Lock()
			diagLines = append(diagLines, s)
			diagMu.Unlock()
		},
	})

	ctrl.RefreshNow(context.Background())
	// Trigger a forbidden error containing sensitive details in remote message to verify it is never echoed.
	ctrl.StopLeaseSync(context.Background(), "lease-2")

	vm := ctrl.ViewModel()
	rawVM, err := json.Marshal(vm)
	if err != nil {
		t.Fatalf("marshal vm: %v", err)
	}
	rendered := string(rawVM)

	forbiddenSubstrings := []string{
		"Authorization",
		"Bearer",
		"secret-tok-98765",
		"internal.corp",
		"SECRET_KEY",
		"hunter2",
		"make -j8",
		"/Users/alice",
		"run-lease-2.log",
		"48210",
		"51020",
		"51024",
	}
	for _, bad := range forbiddenSubstrings {
		if strings.Contains(rendered, bad) {
			t.Fatalf("rendered ViewModel leaked sensitive content %q: %s", bad, rendered)
		}
	}

	// Verify only count, lease_id, and foreground/background tags are shown.
	if len(vm.Leases) != 2 {
		t.Fatalf("expected 2 leases, got %d", len(vm.Leases))
	}
	if vm.Leases[0].Label != "lease-1 [前台]" || vm.Leases[1].Label != "lease-2 [后台]" {
		t.Fatalf("unexpected lease labels: %+v", vm.Leases)
	}
	if !strings.Contains(vm.LeaseSectionTitle, "2") {
		t.Fatalf("expected lease count in header, got %q", vm.LeaseSectionTitle)
	}
	if !containsAny(vm.NoticeLines, "权限不足") || !containsAny(vm.NoticeLines, "lease-2") {
		t.Fatalf("expected friendly forbidden notice for lease-2, got %v", vm.NoticeLines)
	}

	// Verify diagnostic logs contain zero sensitive content.
	diagMu.Lock()
	allDiag := strings.Join(diagLines, "\n")
	diagMu.Unlock()
	for _, bad := range forbiddenSubstrings {
		if strings.Contains(allDiag, bad) {
			t.Fatalf("diagnostic log leaked sensitive content %q: %s", bad, allDiag)
		}
	}
}

func TestFastUserSwitchingSessionIsolationAndStalePostResignResponse(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC))

	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})

	rUserA := baseOnlineReport()
	rUserA.Desired.Enabled = true
	rUserA.Effective.Awake = true
	rUserA.WillSleepOnLidClose = false
	rUserA.Actual.SleepDisabled = true
	rUserA.Desired.ActiveLeases = []core.Lease{
		{ID: "lease-user-a", Detached: true, Command: "secret-a"},
	}

	var callCount atomic.Int32
	client := &mockMenuClient{
		statusFn: func(ctx context.Context, call int) (core.StatusReport, error) {
			callCount.Store(int32(call))
			switch call {
			case 1:
				return rUserA, nil
			case 2:
				// Slow in-flight request that intentionally IGNORES ctx cancellation and finishes
				// AFTER OnSessionResignActive() to verify stale responses never refill cache.
				close(slowStarted)
				<-releaseSlow
				return rUserA, nil
			default:
				rUserB := baseOnlineReport()
				rUserB.Desired.ActiveLeases = []core.Lease{
					{ID: "lease-user-a", Detached: true, Command: "secret-a"},
				}
				return rUserB, nil
			}
		},
		stopLeaseFn: func(ctx context.Context, leaseID string) (core.LeaseStopResult, error) {
			return core.LeaseStopResult{}, &ipc.RemoteError{Code: ipc.ErrCodeForbidden, Message: "forbidden"}
		},
	}

	ctrl := NewController(ControllerConfig{
		Client:        client,
		Clock:         clk,
		PollInterval:  3 * time.Second,
		CallTimeout:   2 * time.Second,
		InitialActive: true,
		LangFn:        func() cli.Language { return cli.LanguageSimplifiedChinese },
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctrl.Start(ctx)
	defer ctrl.Stop()

	// Wait for initial startup refresh (call 1) to populate User A cache.
	waitUntil(t, 2*time.Second, func() bool {
		st := ctrl.State()
		return st.Online && st.Status != nil && len(st.Status.Leases) == 1
	})

	// Trigger call 2 (slow request) while session is active.
	ctrl.OnMenuOpen()
	select {
	case <-slowStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for slow request to start")
	}

	// User A resigns active session (Fast User Switching away) BEFORE slow request returns!
	ctrl.OnSessionResignActive()

	stAfterResign := ctrl.State()
	if stAfterResign.SessionActive || stAfterResign.Status != nil || stAfterResign.Notice != nil || stAfterResign.Online {
		t.Fatalf("cache MUST be cleared immediately on session resign: %+v", stAfterResign)
	}

	// Now allow the pre-resign slow request to complete late!
	close(releaseSlow)
	// Advance clock several poll cycles while inactive -> MUST initiate 0 new IPC calls!
	callsAtResign := client.statusCalls.Load()
	clk.Advance(15 * time.Second)
	ctrl.OnMenuOpen()
	ctrl.OnSystemWake()
	time.Sleep(50 * time.Millisecond)

	if got := client.statusCalls.Load(); got != callsAtResign {
		t.Fatalf("expected 0 IPC calls while session inactive, got %d new calls", got-callsAtResign)
	}
	stStillCleared := ctrl.State()
	if stStillCleared.Status != nil || stStillCleared.Online {
		t.Fatalf("stale pre-resign response refilled cache! state=%+v", stStillCleared)
	}
	vmCleared := ctrl.ViewModel()
	if len(vmCleared.Leases) != 0 || vmCleared.ActionsEnabled {
		t.Fatalf("cleared ViewModel must have 0 leases and disabled actions: %+v", vmCleared)
	}

	// User becomes active again -> must initiate immediate refresh and recover cleanly.
	ctrl.OnSessionBecomeActive()
	waitUntil(t, 2*time.Second, func() bool {
		st := ctrl.State()
		return st.SessionActive && st.Online && st.Status != nil
	})

	// Cross-user lease_stop returning forbidden produces friendly notice without crashing.
	ctrl.StopLeaseSync(ctx, "lease-user-a")
	vmB := ctrl.ViewModel()
	if !containsAny(vmB.NoticeLines, "权限不足") {
		t.Fatalf("expected forbidden notice on cross-user lease_stop, got %v", vmB.NoticeLines)
	}
}

func TestOutOfOrderResponseDiscarded(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC))

	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	fastDone := make(chan struct{})

	rOld := baseOnlineReport()
	rOld.Desired.Enabled = false
	rOld.Effective.Awake = false
	rOld.WillSleepOnLidClose = true

	rNew := baseOnlineReport()
	rNew.Desired.Enabled = true
	rNew.Effective.Awake = true
	rNew.WillSleepOnLidClose = false
	rNew.Actual.SleepDisabled = true

	client := &mockMenuClient{
		statusFn: func(ctx context.Context, call int) (core.StatusReport, error) {
			if call == 1 {
				// Slow periodic/startup poll (seq=1): starts first, finishes AFTER seq=2!
				close(slowStarted)
				<-releaseSlow
				return rOld, nil
			}
			// Fast immediate refresh (seq=2): starts second, finishes FIRST!
			defer func() {
				select {
				case <-fastDone:
				default:
					close(fastDone)
				}
			}()
			return rNew, nil
		},
	}

	ctrl := NewController(ControllerConfig{
		Client:        client,
		Clock:         clk,
		PollInterval:  3 * time.Second,
		CallTimeout:   2 * time.Second,
		InitialActive: true,
		LangFn:        func() cli.Language { return cli.LanguageEnglish },
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctrl.Start(ctx)
	defer ctrl.Stop()

	// Wait for seq=1 (slow) to be in flight.
	select {
	case <-slowStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for slow seq=1")
	}

	// Trigger seq=2 (immediate refresh on menu open) and wait for it to apply.
	ctrl.OnMenuOpen()
	select {
	case <-fastDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fast seq=2")
	}
	waitUntil(t, 2*time.Second, func() bool {
		return ctrl.ViewModel().VisualState == VisualStateEnabled
	})

	// Now let slow seq=1 return late -> MUST be discarded!
	close(releaseSlow)
	time.Sleep(50 * time.Millisecond)

	vm := ctrl.ViewModel()
	if vm.VisualState != VisualStateEnabled || !vm.EnableACChecked {
		t.Fatalf("stale seq=1 overwrote newer seq=2! got visual=%s enabled=%v", vm.VisualState, vm.EnableACChecked)
	}
}

func TestImmediateRefreshWithinBudgetAndSlowTimeoutBackoffRecovery(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC))

	var mode atomic.Int32 // 0=online, 1=timeout/hang, 2=unavailable
	mode.Store(0)

	callTimes := make(chan time.Time, 32)
	client := &mockMenuClient{
		statusFn: func(ctx context.Context, call int) (core.StatusReport, error) {
			callTimes <- time.Now()
			switch mode.Load() {
			case 1:
				// Simulate slow/hanging daemon exceeding CallTimeout.
				<-ctx.Done()
				return core.StatusReport{}, ctx.Err()
			case 2:
				return core.StatusReport{}, ipc.ErrDaemonUnavailable
			default:
				r := baseOnlineReport()
				r.Desired.Enabled = true
				r.Effective.Awake = true
				r.WillSleepOnLidClose = false
				r.Actual.SleepDisabled = true
				return r, nil
			}
		},
	}

	ctrl := NewController(ControllerConfig{
		Client:        client,
		Clock:         clk,
		PollInterval:  3 * time.Second,
		CallTimeout:   80 * time.Millisecond, // short timeout for fast deterministic test
		InitialActive: true,
		LangFn:        func() cli.Language { return cli.LanguageEnglish },
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctrl.Start(ctx)
	defer ctrl.Stop()

	// Drain startup call.
	select {
	case <-callTimes:
	case <-time.After(time.Second):
		t.Fatal("startup refresh not initiated")
	}
	waitUntil(t, time.Second, func() bool {
		return ctrl.ViewModel().VisualState == VisualStateEnabled
	})

	// Verify immediate refresh initiation <= 100ms on menu open, system wake, and control actions
	// (without advancing the 3s poll clock!).
	triggers := []struct {
		name string
		fn   func()
	}{
		{"menu-open", func() { ctrl.OnMenuOpen() }},
		{"system-wake", func() { ctrl.OnSystemWake() }},
		{"enable-action", func() { ctrl.EnableSync(ctx, core.OnAC, "30m") }},
		{"disable-action", func() { ctrl.DisableSync(ctx) }},
	}
	for _, tr := range triggers {
		start := time.Now()
		tr.fn()
		select {
		case invokedAt := <-callTimes:
			if latency := invokedAt.Sub(start); latency > DefaultImmediateRefreshBudget {
				t.Fatalf("%s immediate refresh latency %v exceeded %v", tr.name, latency, DefaultImmediateRefreshBudget)
			}
		case <-time.After(500 * time.Millisecond):
			t.Fatalf("%s did not initiate immediate refresh", tr.name)
		}
	}

	// Simulate timeout -> must transition to degraded with backoff ladder 3s -> 5s -> 10s (capped).
	mode.Store(1)
	ctrl.RefreshNow(ctx)
	if vm := ctrl.ViewModel(); vm.VisualState != VisualStateDegraded {
		t.Fatalf("timeout must switch to degraded, got %s", vm.VisualState)
	}
	if got := ctrl.CurrentPollInterval(); got != 3*time.Second {
		t.Fatalf("after 1st failure expected 3s backoff, got %v", got)
	}

	// 2nd failure -> 5s.
	mode.Store(2)
	ctrl.RefreshNow(ctx)
	if got := ctrl.CurrentPollInterval(); got != 5*time.Second {
		t.Fatalf("after 2nd failure expected 5s backoff, got %v", got)
	}

	// 3rd failure -> 10s.
	ctrl.RefreshNow(ctx)
	if got := ctrl.CurrentPollInterval(); got != 10*time.Second {
		t.Fatalf("after 3rd failure expected 10s backoff, got %v", got)
	}

	// 4th failure -> stays capped at 10s.
	ctrl.RefreshNow(ctx)
	if got := ctrl.CurrentPollInterval(); got != 10*time.Second {
		t.Fatalf("after 4th failure expected capped 10s backoff, got %v", got)
	}

	// Daemon recovers -> automatically exits degraded and resets poll interval to 3s!
	mode.Store(0)
	ctrl.RefreshNow(ctx)
	if vm := ctrl.ViewModel(); vm.VisualState != VisualStateEnabled {
		t.Fatalf("recovery must exit degraded to enabled, got %s", vm.VisualState)
	}
	if got := ctrl.CurrentPollInterval(); got != 3*time.Second {
		t.Fatalf("after recovery expected 3s normal interval, got %v", got)
	}
}

func TestClassifyIPCErrorCoversAllBoundaryCases(t *testing.T) {
	if cls := ClassifyIPCError(&ipc.RemoteError{Code: ipc.ErrCodeUnauthorized}); !cls.Unauthorized {
		t.Fatalf("expected unauthorized, got %+v", cls)
	}
	if cls := ClassifyIPCError(&ipc.RemoteError{Code: ipc.ErrCodeForbidden}); !cls.Forbidden {
		t.Fatalf("expected forbidden, got %+v", cls)
	}
	if cls := ClassifyIPCError(&ipc.RemoteError{Code: ipc.ErrCodeNotFound}); !cls.NotFound {
		t.Fatalf("expected not_found, got %+v", cls)
	}
	if cls := ClassifyIPCError(context.DeadlineExceeded); !cls.Timeout || !cls.Unavailable {
		t.Fatalf("expected timeout+unavailable, got %+v", cls)
	}
	if cls := ClassifyIPCError(ipc.ErrDaemonUnavailable); !cls.Unavailable {
		t.Fatalf("expected unavailable, got %+v", cls)
	}
	if cls := ClassifyIPCError(errors.New("generic broken pipe")); !cls.Unavailable || cls.Code != "ipc_error" {
		t.Fatalf("expected ipc_error+unavailable, got %+v", cls)
	}
}

func TestResignActivePreventsOutOfOrderOnUpdateDelivery(t *testing.T) {
	// Regression test for PR #29 review finding #1:
	// Pause an active refresh AFTER applyStatusResult unlocks mu (inside DiagLog),
	// perform OnSessionResignActive(), then unpause DiagLog.
	// The FINAL ViewModel delivered to OnUpdate MUST be the cleared inactive view,
	// never the stale pre-resign active view, and delivered versions must be monotonic.
	clk := newFakeClock(time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC))

	diagEntered := make(chan struct{})
	diagRelease := make(chan struct{})
	var diagOnce sync.Once

	rActive := baseOnlineReport()
	rActive.Desired.Enabled = true
	rActive.Effective.Awake = true
	rActive.WillSleepOnLidClose = false
	rActive.Actual.SleepDisabled = true
	rActive.Desired.ActiveLeases = []core.Lease{{ID: "lease-1", Detached: true, Command: "secret"}}

	client := &mockMenuClient{
		statusFn: func(ctx context.Context, call int) (core.StatusReport, error) {
			return rActive, nil
		},
	}

	var deliveredMu sync.Mutex
	var delivered []ViewModel

	ctrl := NewController(ControllerConfig{
		Client:        client,
		Clock:         clk,
		InitialActive: true,
		LangFn:        func() cli.Language { return cli.LanguageSimplifiedChinese },
		DiagLog: func(msg string) {
			if strings.Contains(msg, "visual_state=enabled") {
				diagOnce.Do(func() {
					close(diagEntered)
					<-diagRelease
				})
			}
		},
		OnUpdate: func(vm ViewModel) {
			deliveredMu.Lock()
			delivered = append(delivered, vm)
			deliveredMu.Unlock()
		},
	})

	refreshDone := make(chan struct{})
	go func() {
		defer close(refreshDone)
		ctrl.RefreshNow(context.Background())
	}()

	select {
	case <-diagEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for refresh to reach DiagLog")
	}

	// Session resigns while old refresh is paused right before emitLatest()!
	ctrl.OnSessionResignActive()

	// Release the old refresh so it proceeds to emitLatest().
	close(diagRelease)
	select {
	case <-refreshDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for paused refresh to finish")
	}

	deliveredMu.Lock()
	defer deliveredMu.Unlock()
	if len(delivered) == 0 {
		t.Fatal("expected at least one OnUpdate delivery")
	}
	for i := 1; i < len(delivered); i++ {
		prev, cur := delivered[i-1], delivered[i]
		if cur.SessionGen < prev.SessionGen || (cur.SessionGen == prev.SessionGen && cur.ViewVersion < prev.ViewVersion) {
			t.Fatalf("non-monotonic OnUpdate delivery at index %d: prev=(%d,%d) cur=(%d,%d)",
				i, prev.SessionGen, prev.ViewVersion, cur.SessionGen, cur.ViewVersion)
		}
	}
	last := delivered[len(delivered)-1]
	if last.SessionActive || len(last.Leases) != 0 || last.ActionsEnabled || last.VisualState != VisualStateDegraded {
		t.Fatalf("FINAL delivered ViewModel after resign must be cleared inactive view, got: active=%v leases=%d actions=%v vis=%s (all=%+v)",
			last.SessionActive, len(last.Leases), last.ActionsEnabled, last.VisualState, delivered)
	}
}

func TestConcurrentStatusPollDoesNotDropLeaseStopForbiddenNotice(t *testing.T) {
	// Regression test for PR #29 review finding #3:
	// Start lease_stop, pause it while a newer status poll completes first, then return forbidden.
	// The forbidden notice MUST be preserved across subsequent status refreshes without rolling back
	// the newer status, and cleared on session resign or subsequent successful control action.
	clk := newFakeClock(time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC))

	stopStarted := make(chan struct{})
	stopRelease := make(chan struct{})

	var battery atomic.Int32
	battery.Store(90)

	client := &mockMenuClient{
		statusFn: func(ctx context.Context, call int) (core.StatusReport, error) {
			r := baseOnlineReport()
			r.Actual.BatteryPercent = int(battery.Load())
			r.Desired.ActiveLeases = []core.Lease{{ID: "lease-other", Detached: true}}
			r.Effective.Awake = true
			r.WillSleepOnLidClose = false
			r.Actual.SleepDisabled = true
			return r, nil
		},
		stopLeaseFn: func(ctx context.Context, leaseID string) (core.LeaseStopResult, error) {
			close(stopStarted)
			<-stopRelease
			return core.LeaseStopResult{}, &ipc.RemoteError{
				Code:    ipc.ErrCodeForbidden,
				Message: "forbidden",
			}
		},
	}

	var lastVM ViewModel
	var vmMu sync.Mutex

	ctrl := NewController(ControllerConfig{
		Client:        client,
		Clock:         clk,
		InitialActive: true,
		LangFn:        func() cli.Language { return cli.LanguageSimplifiedChinese },
		OnUpdate: func(vm ViewModel) {
			vmMu.Lock()
			lastVM = vm
			vmMu.Unlock()
		},
	})

	// Initial refresh (battery 90%).
	ctrl.RefreshNow(context.Background())

	// Start StopLeaseSync in background and wait until it is blocked in IPC.
	stopDone := make(chan struct{})
	go func() {
		defer close(stopDone)
		ctrl.StopLeaseSync(context.Background(), "lease-other")
	}()
	select {
	case <-stopStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for StopLease to start")
	}

	// While StopLease is still waiting, run a newer status poll returning battery 75%!
	battery.Store(75)
	ctrl.RefreshNow(context.Background())
	if got := ctrl.State().Status.Actual.BatteryPercent; got != 75 {
		t.Fatalf("expected updated battery 75%%, got %d%%", got)
	}

	// Now let StopLease return forbidden.
	close(stopRelease)
	select {
	case <-stopDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for StopLease to finish")
	}

	// Run another status poll (battery 74%) and verify forbidden notice is STILL visible!
	battery.Store(74)
	ctrl.RefreshNow(context.Background())

	st := ctrl.State()
	if st.Notice == nil || st.Notice.Kind != NoticeLeaseForbidden || st.Notice.LeaseID != "lease-other" {
		t.Fatalf("forbidden notice was dropped after concurrent status poll! state.Notice=%+v", st.Notice)
	}
	if st.Status == nil || st.Status.Actual.BatteryPercent != 74 {
		t.Fatalf("status must stay at latest 74%%, got %+v", st.Status)
	}

	vmMu.Lock()
	vm := lastVM
	vmMu.Unlock()
	if !containsAny(vm.NoticeLines, "权限不足") || !containsAny(vm.NoticeLines, "lease-other") {
		t.Fatalf("delivered ViewModel missing forbidden notice: %v", vm.NoticeLines)
	}
	if !strings.Contains(vm.EnvSummary, "74%") {
		t.Fatalf("delivered ViewModel rolled back status: %q", vm.EnvSummary)
	}

	// Subsequent successful action clears the previous forbidden notice.
	ctrl.DisableSync(context.Background())
	if ctrl.State().Notice != nil {
		t.Fatalf("successful DisableSync should clear prior Notice, got %+v", ctrl.State().Notice)
	}
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not met within %v", timeout)
}
