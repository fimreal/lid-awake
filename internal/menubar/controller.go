package menubar

import (
	"context"
	"fmt"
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
// protection, independent action-feedback tracking, Fast User Switching session isolation,
// disconnect backoff, and menu actions (spec §14.3–§14.5).
type Controller struct {
	client           MenuStatusClient
	clock            core.Clock
	pollInterval     time.Duration
	callTimeout      time.Duration
	backoffIntervals []time.Duration
	langFn           func() cli.Language
	onUpdate         func(ViewModel)
	diagLog          func(string)

	// emitMu serializes OnUpdate callbacks without holding mu, ensuring every delivered
	// ViewModel is strictly monotonic in (session_gen, view_version) and always reflects
	// the latest state even if a goroutine was paused between unlocking mu and emitting.
	emitMu sync.Mutex

	mu                   sync.Mutex
	state                ControllerState
	sessionGen           uint64
	viewVersion          uint64
	lastEmittedGen       uint64
	lastEmittedVersion   uint64
	hasEmitted           bool
	nextReqID            uint64
	nextStatusSeq        uint64
	lastAppliedStatusSeq uint64
	nextActionSeq        uint64
	lastAppliedActionSeq uint64
	lastVisualState      VisualState
	consecutiveFailures  int
	inFlightCancels      map[uint64]context.CancelFunc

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

	return &Controller{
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
		viewVersion:     1,
		inFlightCancels: make(map[uint64]context.CancelFunc),
		refreshCh:       make(chan string, 16),
		wakeLoop:        make(chan struct{}, 4),
		stopCh:          make(chan struct{}),
	}
}

// StartWithSessionActive updates the initial session active flag (typically re-checked AFTER
// OS session-switch observers are registered, per §14.5) and starts background polling.
func (c *Controller) StartWithSessionActive(ctx context.Context, active bool) {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return
	}
	if c.state.SessionActive != active {
		c.state.SessionActive = active
		c.sessionGen++
		c.viewVersion++
		if !active {
			c.clearCacheLocked()
		}
	}
	c.started = true
	c.mu.Unlock()

	c.emitLatest()

	c.wg.Add(1)
	go c.runLoop(ctx)

	if active {
		c.RequestImmediateRefresh("startup")
	}
}

// Start begins background polling and emits the initial ViewModel.
// If InitialActive is true, it immediately initiates a status refresh.
func (c *Controller) Start(ctx context.Context) {
	c.mu.Lock()
	active := c.state.SessionActive
	c.mu.Unlock()
	c.StartWithSessionActive(ctx, active)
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
// clears all cached status, lease, and notice state, and delivers the cleared ViewModel with an
// incremented session generation so no concurrent goroutine can ever deliver a stale pre-resign view.
func (c *Controller) OnSessionResignActive() {
	c.mu.Lock()
	c.state.SessionActive = false
	c.sessionGen++
	c.viewVersion++
	c.nextStatusSeq++
	c.lastAppliedStatusSeq = c.nextStatusSeq
	c.nextActionSeq++
	c.lastAppliedActionSeq = c.nextActionSeq
	c.consecutiveFailures = 0
	c.cancelAllInFlightLocked()
	c.clearCacheLocked()
	c.mu.Unlock()

	c.signalLoop()
	c.emitLatest()
}

func (c *Controller) clearCacheLocked() {
	c.state.Online = false
	c.state.Unauthorized = false
	c.state.LastErrorCode = ""
	c.state.Status = nil
	c.state.Notice = nil
	c.lastVisualState = VisualStateDegraded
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
		c.viewVersion++
		c.consecutiveFailures = 0
	}
	c.mu.Unlock()

	c.signalLoop()
	c.emitLatest()
	c.RequestImmediateRefresh("session-active")
}

// Enable dispatches the whitelisted `enable` IPC call asynchronously.
func (c *Controller) Enable(ctx context.Context, on core.OnPolicy, forDuration string) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.EnableSync(ctx, on, forDuration)
	}()
}

// EnableSync executes the whitelisted `enable` IPC call, applies status & action feedback
// independently, and requests an immediate status refresh.
func (c *Controller) EnableSync(ctx context.Context, on core.OnPolicy, forDuration string) {
	reqCtx, reqID, statusSeq, actionSeq, gen, ok := c.beginStatusAndActionRequest(ctx, c.callTimeout)
	if !ok {
		return
	}
	defer c.endRequest(reqID)

	report, err := c.client.Enable(reqCtx, on, forDuration)
	c.applyActionStatusResult(statusSeq, actionSeq, gen, report, err)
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

// DisableSync executes the whitelisted `disable` IPC call, applies status & action feedback
// independently, and requests an immediate status refresh.
func (c *Controller) DisableSync(ctx context.Context) {
	reqCtx, reqID, statusSeq, actionSeq, gen, ok := c.beginStatusAndActionRequest(ctx, c.callTimeout)
	if !ok {
		return
	}
	defer c.endRequest(reqID)

	report, err := c.client.Disable(reqCtx)
	c.applyActionStatusResult(statusSeq, actionSeq, gen, report, err)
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

// StopLeaseSync executes the whitelisted `lease_stop` IPC call, tracks its feedback under the
// independent action sequence (so concurrent status polls never drop a `forbidden` notice and
// `lease_stop` never rolls back newer status), and triggers an immediate refresh.
func (c *Controller) StopLeaseSync(ctx context.Context, leaseID string) {
	safeID := sanitizeSafeToken(leaseID)
	timeout := DefaultStopLeaseTimeout
	if c.callTimeout > timeout {
		timeout = c.callTimeout
	}
	reqCtx, reqID, actionSeq, gen, ok := c.beginActionRequest(ctx, timeout)
	if !ok {
		return
	}
	defer c.endRequest(reqID)

	_, err := c.client.StopLease(reqCtx, safeID)
	c.applyStopLeaseResult(actionSeq, gen, safeID, err)
	c.RequestImmediateRefresh("stop-lease-complete")
}

// RefreshNow executes a single status refresh synchronously (respecting monotonic status seq & session isolation).
func (c *Controller) RefreshNow(ctx context.Context) {
	reqCtx, reqID, statusSeq, gen, ok := c.beginStatusRequest(ctx, c.callTimeout)
	if !ok {
		return
	}
	defer c.endRequest(reqID)

	report, err := c.client.Status(reqCtx)
	c.applyStatusResult(statusSeq, gen, report, err)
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
			continue
		case <-c.refreshCh:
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
	reqCtx, reqID, statusSeq, gen, ok := c.beginStatusRequest(ctx, c.callTimeout)
	if !ok {
		return
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer c.endRequest(reqID)
		report, err := c.client.Status(reqCtx)
		c.applyStatusResult(statusSeq, gen, report, err)
	}()
}

func (c *Controller) beginStatusRequest(parent context.Context, timeout time.Duration) (context.Context, uint64, uint64, uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped || !c.state.SessionActive || c.client == nil {
		return nil, 0, 0, 0, false
	}
	if parent == nil {
		parent = context.Background()
	}
	c.nextReqID++
	reqID := c.nextReqID
	c.nextStatusSeq++
	statusSeq := c.nextStatusSeq
	gen := c.sessionGen
	reqCtx, cancel := context.WithTimeout(parent, timeout)
	c.inFlightCancels[reqID] = cancel
	return reqCtx, reqID, statusSeq, gen, true
}

func (c *Controller) beginActionRequest(parent context.Context, timeout time.Duration) (context.Context, uint64, uint64, uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped || !c.state.SessionActive || c.client == nil {
		return nil, 0, 0, 0, false
	}
	if parent == nil {
		parent = context.Background()
	}
	c.nextReqID++
	reqID := c.nextReqID
	c.nextActionSeq++
	actionSeq := c.nextActionSeq
	gen := c.sessionGen
	reqCtx, cancel := context.WithTimeout(parent, timeout)
	c.inFlightCancels[reqID] = cancel
	return reqCtx, reqID, actionSeq, gen, true
}

func (c *Controller) beginStatusAndActionRequest(parent context.Context, timeout time.Duration) (context.Context, uint64, uint64, uint64, uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped || !c.state.SessionActive || c.client == nil {
		return nil, 0, 0, 0, 0, false
	}
	if parent == nil {
		parent = context.Background()
	}
	c.nextReqID++
	reqID := c.nextReqID
	c.nextStatusSeq++
	statusSeq := c.nextStatusSeq
	c.nextActionSeq++
	actionSeq := c.nextActionSeq
	gen := c.sessionGen
	reqCtx, cancel := context.WithTimeout(parent, timeout)
	c.inFlightCancels[reqID] = cancel
	return reqCtx, reqID, statusSeq, actionSeq, gen, true
}

func (c *Controller) endRequest(reqID uint64) {
	c.mu.Lock()
	if cancel, ok := c.inFlightCancels[reqID]; ok {
		delete(c.inFlightCancels, reqID)
		cancel()
	}
	c.mu.Unlock()
}

func (c *Controller) cancelAllInFlightLocked() {
	for id, cancel := range c.inFlightCancels {
		cancel()
		delete(c.inFlightCancels, id)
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

func (c *Controller) applyStatusResult(statusSeq, gen uint64, report core.StatusReport, err error) {
	c.mu.Lock()
	// Drop any stale/out-of-order status response or response arriving after session resign (spec §14.4 & §14.5).
	if c.stopped || !c.state.SessionActive || gen != c.sessionGen || statusSeq <= c.lastAppliedStatusSeq {
		c.mu.Unlock()
		return
	}
	c.lastAppliedStatusSeq = statusSeq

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

	c.viewVersion++
	vis, _ := DeriveVisualState(c.state)
	if vis != c.lastVisualState {
		if diagMsg != "" {
			diagMsg += " "
		}
		diagMsg += fmt.Sprintf("visual_state=%s", vis)
		c.lastVisualState = vis
	}
	intervalChanged := prevInterval != c.currentIntervalLocked()
	c.mu.Unlock()

	if diagMsg != "" {
		c.logDiag(diagMsg)
	}
	if intervalChanged {
		c.signalLoop()
	}
	c.emitLatest()
}

func (c *Controller) applyActionStatusResult(statusSeq, actionSeq, gen uint64, report core.StatusReport, err error) {
	c.mu.Lock()
	if c.stopped || !c.state.SessionActive || gen != c.sessionGen {
		c.mu.Unlock()
		return
	}
	applyStatus := statusSeq > c.lastAppliedStatusSeq
	applyAction := actionSeq > c.lastAppliedActionSeq
	if !applyStatus && !applyAction {
		c.mu.Unlock()
		return
	}

	var diagMsg string
	prevInterval := c.currentIntervalLocked()
	changed := false

	if err != nil {
		cls := ClassifyIPCError(err)
		if cls.Code == "canceled" {
			c.mu.Unlock()
			return
		}
		if applyAction {
			c.lastAppliedActionSeq = actionSeq
			switch {
			case cls.Unauthorized:
				c.state.Notice = &ActionNotice{Kind: NoticeUnauthorized, ErrorCode: cls.Code}
			case cls.Unavailable:
				c.state.Notice = nil
			default:
				c.state.Notice = &ActionNotice{Kind: NoticeActionFailed, ErrorCode: cls.Code}
			}
			c.state.LastErrorCode = cls.Code
			changed = true
		}
		if applyStatus {
			c.lastAppliedStatusSeq = statusSeq
			if cls.Unauthorized {
				c.state.Online = false
				c.state.Unauthorized = true
				c.state.Status = nil
				c.consecutiveFailures++
				changed = true
			} else if cls.Unavailable {
				c.state.Online = false
				c.state.Status = nil
				c.consecutiveFailures++
				changed = true
			}
		}
		diagMsg = fmt.Sprintf("action_error=%s", cls.Code)
	} else {
		if applyAction {
			c.lastAppliedActionSeq = actionSeq
			c.state.Notice = nil
			changed = true
		}
		if applyStatus {
			c.lastAppliedStatusSeq = statusSeq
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
			changed = true
		}
	}

	if !changed {
		c.mu.Unlock()
		return
	}

	c.viewVersion++
	vis, _ := DeriveVisualState(c.state)
	if vis != c.lastVisualState {
		if diagMsg != "" {
			diagMsg += " "
		}
		diagMsg += fmt.Sprintf("visual_state=%s", vis)
		c.lastVisualState = vis
	}
	intervalChanged := prevInterval != c.currentIntervalLocked()
	c.mu.Unlock()

	if diagMsg != "" {
		c.logDiag(diagMsg)
	}
	if intervalChanged {
		c.signalLoop()
	}
	c.emitLatest()
}

func (c *Controller) applyStopLeaseResult(actionSeq, gen uint64, safeLeaseID string, err error) {
	c.mu.Lock()
	// Track action feedback independently of status polling sequence so a concurrent
	// status poll cannot suppress a `forbidden` notice, while resigning the session
	// (gen mismatch) or a newer action supersedes stale feedback.
	if c.stopped || !c.state.SessionActive || gen != c.sessionGen || actionSeq <= c.lastAppliedActionSeq {
		c.mu.Unlock()
		return
	}
	c.lastAppliedActionSeq = actionSeq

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
			c.state.Notice = &ActionNotice{Kind: NoticeUnauthorized, ErrorCode: cls.Code}
		case cls.Unavailable:
			c.state.Notice = nil
		default:
			c.state.Notice = &ActionNotice{Kind: NoticeActionFailed, ErrorCode: cls.Code}
		}
		c.state.LastErrorCode = cls.Code
		diagMsg = fmt.Sprintf("lease_stop_error=%s", cls.Code)
	} else {
		c.state.Notice = nil
	}

	c.viewVersion++
	c.mu.Unlock()

	if diagMsg != "" {
		c.logDiag(diagMsg)
	}
	c.emitLatest()
}

func (c *Controller) buildViewModelLocked() ViewModel {
	vm := BuildViewModel(c.state, c.clock.Now(), c.langFn())
	vm.SessionGen = c.sessionGen
	vm.ViewVersion = c.viewVersion
	return vm
}

func (c *Controller) signalLoop() {
	select {
	case c.wakeLoop <- struct{}{}:
	default:
	}
}

// emitLatest builds and delivers the latest ViewModel serialized under emitMu, guaranteeing
// OnUpdate never receives a view older than one already delivered (even across session resign).
func (c *Controller) emitLatest() {
	if c.onUpdate == nil {
		return
	}
	c.emitMu.Lock()
	defer c.emitMu.Unlock()

	c.mu.Lock()
	if c.hasEmitted && (c.sessionGen < c.lastEmittedGen || (c.sessionGen == c.lastEmittedGen && c.viewVersion <= c.lastEmittedVersion)) {
		c.mu.Unlock()
		return
	}
	vm := c.buildViewModelLocked()
	c.hasEmitted = true
	c.lastEmittedGen = vm.SessionGen
	c.lastEmittedVersion = vm.ViewVersion
	c.mu.Unlock()

	c.onUpdate(vm)
}

func (c *Controller) logDiag(msg string) {
	if c.diagLog != nil {
		c.diagLog(msg)
	}
}
