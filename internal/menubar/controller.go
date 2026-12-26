package menubar

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/cli"
	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/sys"
)

// ControllerConfig configures timing, dependencies, and callbacks for Controller.
type ControllerConfig struct {
	Client           MenuStatusClient
	Clock            core.Clock
	PollInterval     time.Duration
	CallTimeout      time.Duration
	BackoffIntervals []time.Duration
	InitialActive    bool
	LangFn           func() cli.Language
	OnUpdate         func(ViewModel)
	// DiagLog receives ONLY privacy-safe diagnostic lines (IPC error codes and visual state transitions).
	DiagLog func(string)
}

// Controller manages menu bar polling, immediate refreshes, monotonic sequence anti-out-of-order
// protection, Fast User Switching session isolation, disconnect backoff, and menu actions (spec §14.4 & §14.5).
type Controller struct {
	client           MenuStatusClient
	clock            core.Clock
	pollInterval     time.Duration
	callTimeout      time.Duration
	backoffIntervals []time.Duration
	langFn           func() cli.Language
	onUpdate         func(ViewModel)
	diagLog          func(string)

	mu              sync.Mutex
	state           ControllerState
	sessionGen      uint64
	nextSeq         uint64
	lastAppliedSeq      uint64
	lastVisualState     VisualState
	consecutiveFailures int
	inFlightCancels     map[uint64]context.CancelFunc

	refreshCh chan string
	wakeLoop  chan struct{}
	stopCh    chan struct{}
	stopped   bool
	started   bool
	wg        sync.WaitGroup
}

// NewController constructs a new menu bar Controller.
func NewController(cfg ControllerConfig) *Controller {
	clk := cfg.Clock
	if clk == nil {
		clk = sys.RealClock{}
	}
	poll := cfg.PollInterval
	if poll <= 0 {
		poll = DefaultPollInterval
	}
	callTimeout := cfg.CallTimeout
	if callTimeout <= 0 {
		callTimeout = DefaultCallTimeout
	}
	backoff := cfg.BackoffIntervals
	if len(backoff) == 0 {
		backoff = append([]time.Duration(nil), DefaultBackoffIntervals...)
	} else {
		backoff = append([]time.Duration(nil), backoff...)
	}
	langFn := cfg.LangFn
	if langFn == nil {
		langFn = cli.CurrentLanguage
	}

	c := &Controller{
		client:           cfg.Client,
		clock:            clk,
		pollInterval:     poll,
		callTimeout:      callTimeout,
		backoffIntervals: backoff,
		langFn:           langFn,
		onUpdate:         cfg.OnUpdate,
		diagLog:          cfg.DiagLog,
		state: ControllerState{
			SessionActive: cfg.InitialActive,
		},
		inFlightCancels: make(map[uint64]context.CancelFunc),
		refreshCh:       make(chan string, 16),
		wakeLoop:        make(chan struct{}, 4),
		stopCh:          make(chan struct{}),
	}
	return c
}

// Start begins background polling and emits the initial ViewModel.
// If InitialActive is true, it immediately initiates a status refresh.
func (c *Controller) Start(ctx context.Context) {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return
	}
	c.started = true
	active := c.state.SessionActive
	initialVM := c.buildViewModelLocked()
	c.mu.Unlock()

	c.emitUpdate(initialVM)

	c.wg.Add(1)
	go c.runLoop(ctx)

	if active {
		c.RequestImmediateRefresh("startup")
	}
}

// Stop terminates background polling, cancels in-flight IPC calls, and waits for goroutines to exit.
func (c *Controller) Stop() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.stopped = true
	close(c.stopCh)
	c.cancelAllInFlightLocked()
	c.mu.Unlock()

	c.wg.Wait()
}

// State returns a snapshot of the current privacy-safe ControllerState (useful for testing).
func (c *Controller) State() ControllerState {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := c.state
	if c.state.Status != nil {
		st := *c.state.Status
		st.Leases = append([]SafeLease(nil), c.state.Status.Leases...)
		cp.Status = &st
	}
	if c.state.Notice != nil {
		n := *c.state.Notice
		cp.Notice = &n
	}
	return cp
}

// ViewModel returns the current rendered ViewModel.
func (c *Controller) ViewModel() ViewModel {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buildViewModelLocked()
}

// RequestImmediateRefresh initiates a new status refresh immediately (<= 100ms) without waiting
// for the next 3s polling interval. No-op when the GUI session is inactive.
func (c *Controller) RequestImmediateRefresh(trigger string) {
	c.mu.Lock()
	if c.stopped || !c.state.SessionActive {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	select {
	case c.refreshCh <- trigger:
	default:
	}
}

// OnMenuOpen triggers an immediate refresh when the user opens the menu (spec §14.3 & §14.4).
func (c *Controller) OnMenuOpen() {
	c.RequestImmediateRefresh("menu-open")
}

// OnSystemWake triggers an immediate refresh when macOS wakes from sleep (spec §14.4).
func (c *Controller) OnSystemWake() {
	c.RequestImmediateRefresh("system-wake")
}

// OnSessionResignActive immediately stops polling, invalidates and cancels all in-flight requests,
// and clears all cached status, lease, and notice state (spec §14.5 Fast User Switching isolation).
func (c *Controller) OnSessionResignActive() {
	c.mu.Lock()
	c.state.SessionActive = false
	c.sessionGen++
	c.nextSeq++
	c.lastAppliedSeq = c.nextSeq
	c.consecutiveFailures = 0
	c.cancelAllInFlightLocked()
	// Immediately clear all cached status, leases, and action feedback.
	c.state.Online = false
	c.state.Unauthorized = false
	c.state.LastErrorCode = ""
	c.state.Status = nil
	c.state.Notice = nil
	vm := c.buildViewModelLocked()
	c.mu.Unlock()

	c.signalLoop()
	c.emitUpdate(vm)
}

// OnSessionBecomeActive marks the GUI session active, resets backoff, restarts polling, and
// immediately initiates a fresh status refresh (spec §14.4 & §14.5).
func (c *Controller) OnSessionBecomeActive() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	wasActive := c.state.SessionActive
	c.state.SessionActive = true
	if !wasActive {
		c.sessionGen++
		c.consecutiveFailures = 0
	}
	vm := c.buildViewModelLocked()
	c.mu.Unlock()

	c.signalLoop()
	c.emitUpdate(vm)
	c.RequestImmediateRefresh("session-active")
}

// Enable dispatches the whitelisted `enable` IPC call asynchronously (or synchronously via EnableSync),
// updates the view, and initiates an immediate follow-up refresh.
func (c *Controller) Enable(ctx context.Context, on core.OnPolicy, forDuration string) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.EnableSync(ctx, on, forDuration)
	}()
}

// EnableSync executes the whitelisted `enable` IPC call, applies the response if not superseded,
// and requests an immediate status refresh.
func (c *Controller) EnableSync(ctx context.Context, on core.OnPolicy, forDuration string) {
	reqCtx, seq, gen, ok := c.beginRequest(ctx, c.callTimeout)
	if !ok {
		return
	}
	defer c.endRequest(seq)

	report, err := c.client.Enable(reqCtx, on, forDuration)
	c.applyActionStatusResult(seq, gen, report, err)
	c.RequestImmediateRefresh("enable-complete")
}

// Disable dispatches the whitelisted `disable` IPC call asynchronously.
func (c *Controller) Disable(ctx context.Context) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.DisableSync(ctx)
	}()
}

// DisableSync executes the whitelisted `disable` IPC call, applies the response if not superseded,
// and requests an immediate status refresh.
func (c *Controller) DisableSync(ctx context.Context) {
	reqCtx, seq, gen, ok := c.beginRequest(ctx, c.callTimeout)
	if !ok {
		return
	}
	defer c.endRequest(seq)

	report, err := c.client.Disable(reqCtx)
	c.applyActionStatusResult(seq, gen, report, err)
	c.RequestImmediateRefresh("disable-complete")
}

// StopLease dispatches the whitelisted `lease_stop` IPC call asynchronously.
func (c *Controller) StopLease(ctx context.Context, leaseID string) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.StopLeaseSync(ctx, leaseID)
	}()
}

// StopLeaseSync executes the whitelisted `lease_stop` IPC call, records any privacy-safe feedback
// (such as `forbidden` when attempting to stop another user's lease), and triggers an immediate refresh.
func (c *Controller) StopLeaseSync(ctx context.Context, leaseID string) {
	safeID := sanitizeSafeToken(leaseID)
	timeout := DefaultStopLeaseTimeout
	if c.callTimeout > timeout {
		timeout = c.callTimeout
	}
	reqCtx, seq, gen, ok := c.beginRequest(ctx, timeout)
	if !ok {
		return
	}
	defer c.endRequest(seq)

	_, err := c.client.StopLease(reqCtx, safeID)
	c.applyStopLeaseResult(seq, gen, safeID, err)
	c.RequestImmediateRefresh("stop-lease-complete")
}

// RefreshNow executes a single status refresh synchronously (respecting monotonic seq & session isolation).
// Useful for deterministic tests and manual refresh.
func (c *Controller) RefreshNow(ctx context.Context) {
	reqCtx, seq, gen, ok := c.beginRequest(ctx, c.callTimeout)
	if !ok {
		return
	}
	defer c.endRequest(seq)

	report, err := c.client.Status(reqCtx)
	c.applyStatusResult(seq, gen, report, err)
}

func (c *Controller) runLoop(ctx context.Context) {
	defer c.wg.Done()

	for {
		c.mu.Lock()
		active := c.state.SessionActive
		interval := c.currentIntervalLocked()
		c.mu.Unlock()

		var timerCh <-chan time.Time
		if active {
			timerCh = c.clock.After(interval)
		}

		select {
		case <-ctx.Done():
			return
		case <-c.stopCh:
			return
		case <-c.wakeLoop:
			// Session activity or backoff state changed; re-evaluate timer immediately.
			continue
		case <-c.refreshCh:
			// Drain coalesced immediate refresh triggers and launch an async refresh
			// so a slow response never blocks subsequent immediate refreshes.
			c.drainRefreshCh()
			c.launchAsyncRefresh(ctx)
		case <-timerCh:
			c.launchAsyncRefresh(ctx)
		}
	}
}

func (c *Controller) drainRefreshCh() {
	for {
		select {
		case <-c.refreshCh:
		default:
			return
		}
	}
}

func (c *Controller) launchAsyncRefresh(ctx context.Context) {
	reqCtx, seq, gen, ok := c.beginRequest(ctx, c.callTimeout)
	if !ok {
		return
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer c.endRequest(seq)
		report, err := c.client.Status(reqCtx)
		c.applyStatusResult(seq, gen, report, err)
	}()
}

func (c *Controller) beginRequest(parent context.Context, timeout time.Duration) (context.Context, uint64, uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped || !c.state.SessionActive || c.client == nil {
		return nil, 0, 0, false
	}
	if parent == nil {
		parent = context.Background()
	}
	c.nextSeq++
	seq := c.nextSeq
	gen := c.sessionGen
	reqCtx, cancel := context.WithTimeout(parent, timeout)
	c.inFlightCancels[seq] = cancel
	return reqCtx, seq, gen, true
}

func (c *Controller) endRequest(seq uint64) {
	c.mu.Lock()
	if cancel, ok := c.inFlightCancels[seq]; ok {
		delete(c.inFlightCancels, seq)
		cancel()
	}
	c.mu.Unlock()
}

func (c *Controller) cancelAllInFlightLocked() {
	for seq, cancel := range c.inFlightCancels {
		cancel()
		delete(c.inFlightCancels, seq)
	}
}

func (c *Controller) currentIntervalLocked() time.Duration {
	if c.state.Online && !c.state.Unauthorized {
		return c.pollInterval
	}
	if len(c.backoffIntervals) == 0 {
		return c.pollInterval
	}
	idx := 0
	if c.consecutiveFailures > 1 {
		idx = c.consecutiveFailures - 1
	}
	if idx >= len(c.backoffIntervals) {
		idx = len(c.backoffIntervals) - 1
	}
	return c.backoffIntervals[idx]
}

// CurrentPollInterval returns the active poll/backoff interval (exposed for testing backoff progression).
func (c *Controller) CurrentPollInterval() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.currentIntervalLocked()
}

func (c *Controller) applyStatusResult(seq, gen uint64, report core.StatusReport, err error) {
	c.mu.Lock()
	// Drop any stale/out-of-order response or response arriving after session resign (spec §14.4 & §14.5).
	if c.stopped || !c.state.SessionActive || gen != c.sessionGen || seq <= c.lastAppliedSeq {
		c.mu.Unlock()
		return
	}
	c.lastAppliedSeq = seq

	var diagMsg string
	prevInterval := c.currentIntervalLocked()

	if err != nil {
		cls := ClassifyIPCError(err)
		if cls.Code == "canceled" {
			c.mu.Unlock()
			return
		}
		c.state.Online = false
		c.state.Unauthorized = cls.Unauthorized
		c.state.LastErrorCode = cls.Code
		c.state.Status = nil
		c.consecutiveFailures++
		diagMsg = fmt.Sprintf("ipc_error=%s", cls.Code)
	} else {
		sanitized := SanitizeStatusReport(report)
		c.state.Online = sanitized.Actual.DaemonRunning
		c.state.Unauthorized = false
		c.state.LastErrorCode = ""
		c.state.Status = &sanitized
		if sanitized.Actual.DaemonRunning {
			c.consecutiveFailures = 0
		} else {
			c.consecutiveFailures++
		}
	}

	vm := c.buildViewModelLocked()
	if vm.VisualState != c.lastVisualState {
		if diagMsg != "" {
			diagMsg += " "
		}
		diagMsg += fmt.Sprintf("visual_state=%s", vm.VisualState)
		c.lastVisualState = vm.VisualState
	}
	intervalChanged := prevInterval != c.currentIntervalLocked()
	c.mu.Unlock()

	if diagMsg != "" {
		c.logDiag(diagMsg)
	}
	if intervalChanged {
		c.signalLoop()
	}
	c.emitUpdate(vm)
}

func (c *Controller) applyActionStatusResult(seq, gen uint64, report core.StatusReport, err error) {
	c.mu.Lock()
	if c.stopped || !c.state.SessionActive || gen != c.sessionGen || seq <= c.lastAppliedSeq {
		c.mu.Unlock()
		return
	}
	c.lastAppliedSeq = seq

	var diagMsg string
	prevInterval := c.currentIntervalLocked()
	if err != nil {
		cls := ClassifyIPCError(err)
		if cls.Code == "canceled" {
			c.mu.Unlock()
			return
		}
		if cls.Unauthorized {
			c.state.Online = false
			c.state.Unauthorized = true
			c.state.Status = nil
			c.state.Notice = &ActionNotice{Kind: NoticeUnauthorized, ErrorCode: cls.Code}
			c.consecutiveFailures++
		} else if cls.Unavailable {
			c.state.Online = false
			c.state.Status = nil
			c.state.Notice = nil
			c.consecutiveFailures++
		} else {
			c.state.Notice = &ActionNotice{Kind: NoticeActionFailed, ErrorCode: cls.Code}
		}
		c.state.LastErrorCode = cls.Code
		diagMsg = fmt.Sprintf("action_error=%s", cls.Code)
	} else {
		sanitized := SanitizeStatusReport(report)
		c.state.Online = sanitized.Actual.DaemonRunning
		c.state.Unauthorized = false
		c.state.LastErrorCode = ""
		c.state.Status = &sanitized
		c.state.Notice = nil
		if sanitized.Actual.DaemonRunning {
			c.consecutiveFailures = 0
		} else {
			c.consecutiveFailures++
		}
	}

	vm := c.buildViewModelLocked()
	if vm.VisualState != c.lastVisualState {
		if diagMsg != "" {
			diagMsg += " "
		}
		diagMsg += fmt.Sprintf("visual_state=%s", vm.VisualState)
		c.lastVisualState = vm.VisualState
	}
	intervalChanged := prevInterval != c.currentIntervalLocked()
	c.mu.Unlock()

	if diagMsg != "" {
		c.logDiag(diagMsg)
	}
	if intervalChanged {
		c.signalLoop()
	}
	c.emitUpdate(vm)
}

func (c *Controller) applyStopLeaseResult(seq, gen uint64, safeLeaseID string, err error) {
	c.mu.Lock()
	if c.stopped || !c.state.SessionActive || gen != c.sessionGen || seq <= c.lastAppliedSeq {
		c.mu.Unlock()
		return
	}
	c.lastAppliedSeq = seq

	var diagMsg string
	if err != nil {
		cls := ClassifyIPCError(err)
		switch {
		case cls.Code == "canceled":
			c.mu.Unlock()
			return
		case cls.Forbidden:
			c.state.Notice = &ActionNotice{Kind: NoticeLeaseForbidden, LeaseID: safeLeaseID, ErrorCode: cls.Code}
		case cls.NotFound:
			c.state.Notice = &ActionNotice{Kind: NoticeLeaseNotFound, LeaseID: safeLeaseID, ErrorCode: cls.Code}
		case cls.Unauthorized:
			c.state.Online = false
			c.state.Unauthorized = true
			c.state.Status = nil
			c.state.Notice = &ActionNotice{Kind: NoticeUnauthorized, ErrorCode: cls.Code}
		case cls.Unavailable:
			c.state.Online = false
			c.state.Status = nil
			c.state.Notice = nil
		default:
			c.state.Notice = &ActionNotice{Kind: NoticeActionFailed, ErrorCode: cls.Code}
		}
		c.state.LastErrorCode = cls.Code
		diagMsg = fmt.Sprintf("lease_stop_error=%s", cls.Code)
	} else {
		c.state.Notice = nil
	}

	vm := c.buildViewModelLocked()
	c.mu.Unlock()

	if diagMsg != "" {
		c.logDiag(diagMsg)
	}
	c.emitUpdate(vm)
}

func (c *Controller) buildViewModelLocked() ViewModel {
	return BuildViewModel(c.state, c.clock.Now(), c.langFn())
}

func (c *Controller) signalLoop() {
	select {
	case c.wakeLoop <- struct{}{}:
	default:
	}
}

func (c *Controller) emitUpdate(vm ViewModel) {
	if c.onUpdate != nil {
		c.onUpdate(vm)
	}
}

func (c *Controller) logDiag(msg string) {
	if c.diagLog != nil {
		c.diagLog(msg)
	}
}

// PreflightGUIEnvironment checks whether a graphical desktop session is available before starting
// the menu bar app. On failure (e.g. headless/SSH/no WindowServer), it writes a clear localized
// CLI guidance message to stderr and returns exit code 3 (spec §14.6 & §7.1) without touching daemon state.
func PreflightGUIEnvironment(ctx context.Context, checker GUIEnvironmentChecker, stderr io.Writer, lang cli.Language) (sessionActive bool, exitCode int) {
	if checker == nil {
		if stderr != nil {
			_, _ = io.WriteString(stderr, HeadlessErrorMessage(lang)+"\n")
		}
		return false, ExitEnvUnsupported
	}
	active, err := checker.CheckGUIEnvironment(ctx)
	if err != nil {
		if stderr != nil {
			_, _ = io.WriteString(stderr, HeadlessErrorMessage(lang)+"\n")
		}
		return false, ExitEnvUnsupported
	}
	return active, 0
}
