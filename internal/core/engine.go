package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"
)

type lidPhase int

const (
	lidPhaseUnknown lidPhase = iota
	lidPhaseOpen
	lidPhaseClosingDebounce
	lidPhaseClosedSettled
)

type pendingLockTask struct {
	triggeredAt time.Time
}

type lockActionResult struct {
	triggeredAt     time.Time
	attempted       bool
	method          *LockMethod
	outcome         LockOutcome
	lastErr         *string
	fallbackWarning *string
	policy          *ScreenLockPolicy
}

// EngineOption configures optional dependencies on Engine.
type EngineOption func(*Engine)

func WithDisplayController(dc DisplayController) EngineOption {
	return func(e *Engine) { e.display = dc }
}

func WithScreenLocker(sl ScreenLocker) EngineOption {
	return func(e *Engine) { e.locker = sl }
}

func WithScreenLockPolicyProbe(p ScreenLockPolicyProbe) EngineOption {
	return func(e *Engine) { e.policyProbe = p }
}

func WithConsoleUserResolver(r ConsoleUserResolver) EngineOption {
	return func(e *Engine) { e.consoleUser = r }
}

func WithDisplayOverrideStore(s DisplayOverrideStore) EngineOption {
	return func(e *Engine) { e.overrideStore = s }
}

func WithLidCloseDebounce(d time.Duration) EngineOption {
	return func(e *Engine) {
		if d >= 0 {
			e.lidCloseDebounce = d
		}
	}
}

func WithLockCooldown(d time.Duration) EngineOption {
	return func(e *Engine) {
		if d >= 0 {
			e.lockCooldown = d
		}
	}
}

// Engine implements the pure Go lid-awake state machine, guardrail evaluator,
// lease manager, display sleep / screen lock controller, and reconciliation loop (spec section 4).
type Engine struct {
	mu            sync.Mutex
	power         PowerController
	probe         SystemProbe
	clock         Clock
	store         StateStore
	display       DisplayController
	locker        ScreenLocker
	policyProbe   ScreenLockPolicyProbe
	consoleUser   ConsoleUserResolver
	overrideStore DisplayOverrideStore
	logger        *log.Logger

	lidCloseDebounce time.Duration
	lockCooldown     time.Duration

	state       PersistedState
	stateLoaded bool

	leases   map[string]*Lease
	leaseSeq uint64

	lowBatteryPaused   bool
	lastEffectiveAwake bool
	lastWantAwake      bool
	driftDetected      bool
	lastDriftAt        *time.Time
	lastDriftErr       error
	lastExpiredAt      *time.Time

	lastSnapshot      SystemSnapshot
	lastSleepDisabled bool

	// Lid / external display state machine (spec section 4.5).
	lidPhase            lidPhase
	debounceDeadline    *time.Time
	lastExternalDisplay bool

	// Display sleep override & crash-recovery tracking (spec section 4.5.3).
	overrideLoaded          bool
	displayOverrideActive   bool
	displayManaged          bool
	displayAppliedMinutes   int
	displayDriftDetected    bool
	displayLastErr          error
	originalDisplaySleep    *DisplaySleepProfile
	preOverrideDisplaySleep *DisplaySleepProfile
	lastDisplaySleepMinutes *int

	// Screen lock tracking (spec section 4.5.4).
	lockInFlight         bool
	lastLockAttemptAt    *time.Time
	lastLockTriggeredAt  *time.Time
	lastLockMethod       *LockMethod
	lastLockOutcome      *LockOutcome
	lastLockError        *string
	lastFallbackWarning  *string
	lastScreenLockPolicy ScreenLockPolicy

	onExpiresChange     func(*time.Time)
	onLidDebounceChange func(*time.Time)
	onLidPollChange     func(bool)
	lastLidPollActive   bool
}

// NewEngine creates an Engine with injected dependencies.
func NewEngine(power PowerController, probe SystemProbe, clock Clock, store StateStore, logger *log.Logger, opts ...EngineOption) *Engine {
	now := clock.Now().UTC()
	e := &Engine{
		power:            power,
		probe:            probe,
		clock:            clock,
		store:            store,
		logger:           logger,
		lidCloseDebounce: DefaultLidCloseDebounce,
		lockCooldown:     DefaultLockCooldown,
		state:            DefaultState(now),
		leases:           make(map[string]*Lease),
		lastSnapshot: SystemSnapshot{
			PowerSource:     PowerUnknown,
			LidState:        LidUnknown,
			ThermalPressure: ThermalNominal,
		},
		lastScreenLockPolicy: ScreenLockPolicy{
			Mode:         ScreenLockUnknown,
			DelaySeconds: 0,
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(e)
		}
	}
	return e
}

// SetOnExpiresChange registers a callback invoked whenever ExpiresAt changes,
// so the daemon can re-arm its expiration timer.
func (e *Engine) SetOnExpiresChange(fn func(*time.Time)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.onExpiresChange = fn
}

// SetOnLidDebounceChange registers a callback invoked whenever the lid-close
// debounce deadline changes, so the daemon can arm/disarm its debounce timer.
func (e *Engine) SetOnLidDebounceChange(fn func(*time.Time)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.onLidDebounceChange = fn
}

// SetOnLidPollChange registers a callback invoked whenever the fallback lid
// polling requirement toggles on or off (spec section 4.5.1).
func (e *Engine) SetOnLidPollChange(fn func(bool)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.onLidPollChange = fn
}

func (e *Engine) logf(format string, args ...any) {
	if e.logger != nil {
		e.logger.Printf(format, args...)
	}
}

// Init loads persisted state and display override baseline if available
// (handling FileVault pre-login gracefully) and runs the initial Reconcile.
func (e *Engine) Init(ctx context.Context) (StatusReport, error) {
	e.mu.Lock()
	e.tryLoadOverrideLocked()
	e.tryLoadStateLocked()
	report, pendingLock, err := e.reconcileLocked(ctx)
	e.mu.Unlock()
	return e.finishPendingLock(ctx, report, pendingLock, err)
}

func (e *Engine) tryLoadOverrideLocked() {
	if e.overrideLoaded || e.overrideStore == nil {
		return
	}
	active, orig, pre, err := e.overrideStore.LoadDisplayOverride()
	if err != nil {
		e.logf("warning: failed to load display override baseline: %v", err)
		e.overrideLoaded = true
		return
	}
	e.displayOverrideActive = active
	e.originalDisplaySleep = cloneDisplayProfile(orig)
	e.preOverrideDisplaySleep = cloneDisplayProfile(pre)
	e.overrideLoaded = true
}

func (e *Engine) tryLoadStateLocked() bool {
	if e.stateLoaded {
		return true
	}
	if e.store == nil {
		e.stateLoaded = true
		return true
	}
	st, err := e.store.Load()
	if err != nil {
		if errors.Is(err, ErrHomeUnavailable) {
			// FileVault pre-login: keep safe default (enabled=false, on=ac, display_sleep=1, lock=true) and stateLoaded=false.
			e.state = DefaultState(e.clock.Now().UTC())
			e.stateLoaded = false
			return false
		}
		if errors.Is(err, ErrCorruptState) {
			e.logf("warning: %v", err)
			e.state = DefaultState(e.clock.Now().UTC())
			e.stateLoaded = true
			return true
		}
		e.logf("warning: failed to load state: %v", err)
		e.state = DefaultState(e.clock.Now().UTC())
		e.stateLoaded = false
		return false
	}

	if st.SchemaVersion == 0 {
		st.SchemaVersion = SchemaVersion
	}
	if !st.On.Valid() {
		st.On = OnAC
	}
	if !ValidateMinBattery(st.MinBattery) {
		st.MinBattery = DefaultMinBattery
	}
	if !ValidateDisplaySleep(st.DisplaySleep) {
		st.DisplaySleep = DefaultDisplaySleep
	}
	e.state = st
	e.stateLoaded = true
	e.notifyExpiresLocked()
	return true
}

func (e *Engine) notifyExpiresLocked() {
	if e.onExpiresChange == nil {
		return
	}
	var exp *time.Time
	if e.state.Enabled && e.state.ExpiresAt != nil {
		t := e.state.ExpiresAt.UTC()
		exp = &t
	}
	e.onExpiresChange(exp)
}

func (e *Engine) notifyLidDebounceLocked() {
	if e.onLidDebounceChange == nil {
		return
	}
	var deadline *time.Time
	if e.lidPhase == lidPhaseClosingDebounce && e.debounceDeadline != nil {
		t := e.debounceDeadline.UTC()
		deadline = &t
	}
	e.onLidDebounceChange(deadline)
}

func (e *Engine) notifyLidPollLocked() {
	active := e.needsLidPollLocked()
	if active == e.lastLidPollActive {
		return
	}
	e.lastLidPollActive = active
	if e.onLidPollChange != nil {
		e.onLidPollChange(active)
	}
}

func (e *Engine) needsLidPollLocked() bool {
	return (e.lastWantAwake && (e.state.DisplaySleep > 0 || e.state.LockOnLidClose)) ||
		e.lidPhase == lidPhaseClosingDebounce
}

// NeedsLidPoll reports whether fallback 1.5s lid polling should be active (spec section 4.5.1).
func (e *Engine) NeedsLidPoll() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.needsLidPollLocked()
}

// NextLidDebounce returns the pending lid-close debounce deadline, if any.
func (e *Engine) NextLidDebounce() *time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.lidPhase == lidPhaseClosingDebounce && e.debounceDeadline != nil {
		t := e.debounceDeadline.UTC()
		return &t
	}
	return nil
}

// Enable updates the persistent policy and reconciles immediately (spec section 3.3.1).
// Preserves min_battery, display_sleep, and lock_on_lid_close.
func (e *Engine) Enable(ctx context.Context, on OnPolicy, forDuration *time.Duration) (StatusReport, error) {
	if !on.Valid() {
		return StatusReport{}, fmt.Errorf("%w: invalid --on value %q (must be ac or battery)", ErrInvalidArg, on)
	}
	if forDuration != nil && *forDuration <= 0 {
		return StatusReport{}, fmt.Errorf("%w: --for duration must be > 0", ErrInvalidArg)
	}

	e.mu.Lock()
	e.tryLoadOverrideLocked()
	e.tryLoadStateLocked()

	now := e.clock.Now().UTC()
	next := e.state
	next.SchemaVersion = SchemaVersion
	next.Enabled = true
	next.On = on
	if forDuration != nil {
		exp := now.Add(*forDuration).UTC()
		next.ExpiresAt = &exp
	} else {
		next.ExpiresAt = nil
	}
	next.UpdatedAt = now

	if e.store != nil {
		if err := e.store.Save(next); err != nil {
			e.mu.Unlock()
			return StatusReport{}, fmt.Errorf("save state: %w", err)
		}
		e.stateLoaded = true
	}

	e.state = next
	e.lastExpiredAt = nil
	e.driftDetected = false
	e.lastDriftErr = nil
	e.notifyExpiresLocked()

	report, pendingLock, err := e.reconcileLocked(ctx)
	e.mu.Unlock()
	return e.finishPendingLock(ctx, report, pendingLock, err)
}

// Disable turns off the persistent policy, clearing expires_at while preserving
// on, min_battery, display_sleep, and lock_on_lid_close (spec section 3.3.2).
func (e *Engine) Disable(ctx context.Context) (StatusReport, error) {
	e.mu.Lock()
	e.tryLoadOverrideLocked()
	e.tryLoadStateLocked()

	now := e.clock.Now().UTC()
	next := e.state
	next.SchemaVersion = SchemaVersion
	next.Enabled = false
	next.ExpiresAt = nil
	next.UpdatedAt = now

	if e.store != nil {
		if err := e.store.Save(next); err != nil {
			e.mu.Unlock()
			return StatusReport{}, fmt.Errorf("save state: %w", err)
		}
		e.stateLoaded = true
	}

	e.state = next
	e.lastExpiredAt = nil
	e.driftDetected = false
	e.lastDriftErr = nil
	e.notifyExpiresLocked()

	report, pendingLock, err := e.reconcileLocked(ctx)
	e.mu.Unlock()
	return e.finishPendingLock(ctx, report, pendingLock, err)
}

func (e *Engine) configViewLocked() ConfigView {
	var exp *time.Time
	if e.state.ExpiresAt != nil {
		t := e.state.ExpiresAt.UTC()
		exp = &t
	}
	return ConfigView{
		Enabled:        e.state.Enabled,
		On:             e.state.On,
		MinBattery:     e.state.MinBattery,
		ResumeBattery:  ResumeBattery(e.state.MinBattery),
		DisplaySleep:   e.state.DisplaySleep,
		LockOnLidClose: e.state.LockOnLidClose,
		ExpiresAt:      exp,
		StateLoaded:    e.stateLoaded,
	}
}

// ConfigGet returns current persisted policy configuration (spec section 3.3.3).
func (e *Engine) ConfigGet() ConfigView {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.tryLoadStateLocked()
	return e.configViewLocked()
}

// ConfigSetMinBattery updates only min_battery and reconciles (spec section 3.3.3).
func (e *Engine) ConfigSetMinBattery(ctx context.Context, pct int) (ConfigView, error) {
	if !ValidateMinBattery(pct) {
		return ConfigView{}, fmt.Errorf("%w: min-battery must be between %d and %d", ErrInvalidArg, MinBatteryLow, MinBatteryHigh)
	}

	e.mu.Lock()
	e.tryLoadOverrideLocked()
	e.tryLoadStateLocked()

	now := e.clock.Now().UTC()
	next := e.state
	next.SchemaVersion = SchemaVersion
	next.MinBattery = pct
	next.UpdatedAt = now

	if e.store != nil {
		if err := e.store.Save(next); err != nil {
			e.mu.Unlock()
			return ConfigView{}, fmt.Errorf("save state: %w", err)
		}
		e.stateLoaded = true
	}

	e.state = next
	report, pendingLock, err := e.reconcileLocked(ctx)
	view := e.configViewLocked()
	e.mu.Unlock()
	_, _ = e.finishPendingLock(ctx, report, pendingLock, err)
	return view, nil
}

// ConfigSetDisplaySleep updates only display_sleep (0..180 minutes) and reconciles (spec section 3.3.3).
func (e *Engine) ConfigSetDisplaySleep(ctx context.Context, minutes int) (ConfigView, error) {
	if !ValidateDisplaySleep(minutes) {
		return ConfigView{}, fmt.Errorf("%w: display-sleep must be between %d and %d", ErrInvalidArg, DisplaySleepMin, DisplaySleepMax)
	}

	e.mu.Lock()
	e.tryLoadOverrideLocked()
	e.tryLoadStateLocked()

	now := e.clock.Now().UTC()
	next := e.state
	next.SchemaVersion = SchemaVersion
	next.DisplaySleep = minutes
	next.UpdatedAt = now

	if e.store != nil {
		if err := e.store.Save(next); err != nil {
			e.mu.Unlock()
			return ConfigView{}, fmt.Errorf("save state: %w", err)
		}
		e.stateLoaded = true
	}

	e.state = next
	report, pendingLock, err := e.reconcileLocked(ctx)
	view := e.configViewLocked()
	e.mu.Unlock()
	_, _ = e.finishPendingLock(ctx, report, pendingLock, err)
	return view, nil
}

// ConfigSetLockOnLidClose updates only lock_on_lid_close and reconciles (spec section 3.3.3).
func (e *Engine) ConfigSetLockOnLidClose(ctx context.Context, enabled bool) (ConfigView, error) {
	e.mu.Lock()
	e.tryLoadOverrideLocked()
	e.tryLoadStateLocked()

	now := e.clock.Now().UTC()
	next := e.state
	next.SchemaVersion = SchemaVersion
	next.LockOnLidClose = enabled
	next.UpdatedAt = now

	if e.store != nil {
		if err := e.store.Save(next); err != nil {
			e.mu.Unlock()
			return ConfigView{}, fmt.Errorf("save state: %w", err)
		}
		e.stateLoaded = true
	}

	e.state = next
	report, pendingLock, err := e.reconcileLocked(ctx)
	view := e.configViewLocked()
	e.mu.Unlock()
	_, _ = e.finishPendingLock(ctx, report, pendingLock, err)
	return view, nil
}

// AcquireLease registers a new in-memory lease without modifying persistent policy (spec section 3.3.4, 4.1).
func (e *Engine) AcquireLease(ctx context.Context, pid int, command string, detached bool) (LeaseAcquireResult, error) {
	e.mu.Lock()
	e.tryLoadOverrideLocked()
	e.tryLoadStateLocked()

	e.leaseSeq++
	id := fmt.Sprintf("lease-%d", e.leaseSeq)
	lease := &Lease{
		ID:        id,
		PID:       pid,
		Command:   command,
		Detached:  detached,
		StartedAt: e.clock.Now().UTC(),
	}
	e.leases[id] = lease

	report, pendingLock, err := e.reconcileLocked(ctx)
	e.mu.Unlock()
	report, err = e.finishPendingLock(ctx, report, pendingLock, err)
	return LeaseAcquireResult{
		LeaseID: id,
		Awake:   report.Effective.Awake,
		Reason:  report.Effective.Reason,
	}, err
}

// UpdateLease updates child_pid and/or log_path metadata on an active in-memory lease.
func (e *Engine) UpdateLease(leaseID string, childPID *int, logPath *string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	lease, ok := e.leases[leaseID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrLeaseNotFound, leaseID)
	}
	if childPID != nil && *childPID > 0 {
		v := *childPID
		lease.ChildPID = &v
	}
	if logPath != nil && *logPath != "" {
		s := *logPath
		lease.LogPath = &s
	}
	return nil
}

// ReleaseLease removes an in-memory lease and reconciles immediately without altering persisted policy.
func (e *Engine) ReleaseLease(ctx context.Context, leaseID string) (StatusReport, error) {
	e.mu.Lock()
	delete(e.leases, leaseID)
	report, pendingLock, err := e.reconcileLocked(ctx)
	e.mu.Unlock()
	return e.finishPendingLock(ctx, report, pendingLock, err)
}

// Reconcile evaluates the state machine against live system state and heals drift (spec section 4).
func (e *Engine) Reconcile(ctx context.Context) (StatusReport, error) {
	e.mu.Lock()
	e.tryLoadOverrideLocked()
	// If state wasn't loaded yet (FileVault pre-login), retry loading.
	e.tryLoadStateLocked()
	report, pendingLock, err := e.reconcileLocked(ctx)
	e.mu.Unlock()
	return e.finishPendingLock(ctx, report, pendingLock, err)
}

// Status reconciles and returns the current StatusReport.
func (e *Engine) Status(ctx context.Context) (StatusReport, error) {
	return e.Reconcile(ctx)
}

// NextExpiry returns the currently active expiration timestamp, if any.
func (e *Engine) NextExpiry() *time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state.Enabled && e.state.ExpiresAt != nil {
		t := e.state.ExpiresAt.UTC()
		return &t
	}
	return nil
}

func (e *Engine) reconcileLocked(ctx context.Context) (StatusReport, *pendingLockTask, error) {
	now := e.clock.Now().UTC()

	// 1. Expiration check (spec section 4.2.3).
	if e.state.Enabled && e.state.ExpiresAt != nil && !now.Before(*e.state.ExpiresAt) {
		e.state.Enabled = false
		e.state.ExpiresAt = nil
		e.state.UpdatedAt = now
		expiredAt := now
		e.lastExpiredAt = &expiredAt
		if e.store != nil && e.stateLoaded {
			if err := e.store.Save(e.state); err != nil {
				e.logf("warning: failed to persist expired state: %v", err)
			}
		}
		e.notifyExpiresLocked()
	}

	// 2. Demand evaluation (spec section 4.1).
	policyActive := e.state.Enabled && (e.state.ExpiresAt == nil || now.Before(*e.state.ExpiresAt))
	hasActiveLeases := len(e.leases) > 0
	demandAwake := policyActive || hasActiveLeases

	// 3. System probe.
	snap := SystemSnapshot{
		PowerSource:     PowerUnknown,
		BatteryPercent:  0,
		LidState:        LidUnknown,
		ThermalPressure: ThermalNominal,
	}
	if e.probe != nil {
		if s, err := e.probe.Snapshot(ctx); err == nil {
			snap = s
			if snap.PowerSource == "" {
				snap.PowerSource = PowerUnknown
			}
			if snap.LidState == "" {
				snap.LidState = LidUnknown
			}
			if snap.ThermalPressure == "" {
				snap.ThermalPressure = ThermalNominal
			}
		} else {
			e.logf("warning: system probe failed: %v", err)
		}
	}
	e.lastSnapshot = snap

	// External display fail-safe normalization (spec section 4.1 & 4.5.5).
	hasExternalDisplay := snap.ExternalDisplay != nil && *snap.ExternalDisplay

	// 4. Guardrail evaluation (spec section 4.2).
	var (
		powerPass       = true
		guardrailReason *Reason
	)
	if demandAwake {
		powerPass, guardrailReason = e.evalPowerAndBatteryGuardrailLocked(snap)
	} else {
		e.lowBatteryPaused = false
	}
	thermalPass := evalThermalGuardrail(snap)
	guardrailsPass := powerPass && thermalPass

	// 5. Want awake.
	wantAwake := demandAwake && guardrailsPass
	e.lastWantAwake = wantAwake

	// 6. Read actual SleepDisabled and apply / heal drift (spec section 4.3).
	var actionErr error
	actualSleepDisabled, getErr := e.power.GetSleepDisabled(ctx)
	if getErr != nil {
		e.logf("warning: GetSleepDisabled failed: %v", getErr)
	}

	if wantAwake {
		if getErr != nil || !actualSleepDisabled {
			if e.lastEffectiveAwake {
				// Previously active, externally reverted -> config drift.
				e.driftDetected = true
				t := now
				e.lastDriftAt = &t
			}
			if setErr := e.power.SetSleepDisabled(ctx, true); setErr != nil {
				e.driftDetected = true
				t := now
				e.lastDriftAt = &t
				e.lastDriftErr = setErr
				e.lastEffectiveAwake = false
				actionErr = setErr
			} else {
				actualSleepDisabled = true
				e.lastEffectiveAwake = true
				e.lastDriftErr = nil
			}
		} else {
			e.lastEffectiveAwake = true
			e.lastDriftErr = nil
		}
	} else {
		// Transitioning away from awake clears prior drift notice (spec section 4.3).
		if e.lastEffectiveAwake {
			e.driftDetected = false
			e.lastDriftErr = nil
			e.lastEffectiveAwake = false
		}
		// Invariant: when want_awake == false, SleepDisabled must never remain 1.
		if getErr != nil || actualSleepDisabled {
			if setErr := e.power.SetSleepDisabled(ctx, false); setErr != nil {
				actionErr = setErr
			} else {
				actualSleepDisabled = false
			}
		}
	}
	e.lastSleepDisabled = actualSleepDisabled

	// 7. Lid-close state machine with debounce & external display unplug detection (spec section 4.5.2 & 4.5.5).
	edgeTriggered, externalUnplugTriggered := e.advanceLidStateLocked(now, snap.LidState, hasExternalDisplay)
	lidCloseSettled := e.lidPhase == lidPhaseClosedSettled

	// 8. Declarative display sleep override & drift healing (spec section 4.5.3 & 4.3).
	// Never blocks or revokes disablesleep 1/0.
	wantDisplaySleepOverride := wantAwake && lidCloseSettled && !hasExternalDisplay && e.state.DisplaySleep > 0
	e.reconcileDisplaySleepLocked(ctx, wantDisplaySleepOverride)

	// 9. Edge-triggered screen lock evaluation (spec section 4.5.2, 4.5.4, 4.5.5).
	var pendingLock *pendingLockTask
	if wantAwake && e.state.LockOnLidClose {
		if edgeTriggered && hasExternalDisplay {
			t := now
			out := LockOutcomeSkippedExternalDisplay
			e.lastLockTriggeredAt = &t
			e.lastLockMethod = nil
			e.lastLockOutcome = &out
			e.lastLockError = nil
			e.lastFallbackWarning = nil
		} else if (edgeTriggered || externalUnplugTriggered) && !hasExternalDisplay {
			if e.lastLockAttemptAt != nil && now.Sub(*e.lastLockAttemptAt) < e.lockCooldown {
				t := now
				out := LockOutcomeSkippedCooldown
				e.lastLockTriggeredAt = &t
				e.lastLockMethod = nil
				e.lastLockOutcome = &out
				e.lastLockError = nil
				e.lastFallbackWarning = nil
			} else if !e.lockInFlight {
				e.lockInFlight = true
				pendingLock = &pendingLockTask{triggeredAt: now}
			}
		}
	}

	// 10. Refresh system screen lock policy (if probe injected and not about to lock-fallback).
	if e.policyProbe != nil && pendingLock == nil {
		e.refreshScreenLockPolicyLocked(ctx)
	}

	// Notify daemon whether fallback 1.5s lid polling is needed.
	e.notifyLidPollLocked()

	// 11. Build StatusReport.
	report := e.buildStatusReportLocked(demandAwake, guardrailsPass, guardrailReason, wantAwake, wantDisplaySleepOverride, hasExternalDisplay, actualSleepDisabled)
	return report, pendingLock, actionErr
}

func (e *Engine) advanceLidStateLocked(now time.Time, observed LidState, hasExternalDisplay bool) (edgeTriggered bool, externalUnplugTriggered bool) {
	prevExternal := e.lastExternalDisplay
	defer func() {
		e.lastExternalDisplay = hasExternalDisplay
	}()

	switch observed {
	case LidUnknown:
		// Probe failure: preserve previous logical lid state (spec section 4.5.2).
		return false, false

	case LidOpen:
		if e.lidPhase == lidPhaseClosingDebounce {
			e.debounceDeadline = nil
			e.lidPhase = lidPhaseOpen
			e.notifyLidDebounceLocked()
		} else {
			e.lidPhase = lidPhaseOpen
			e.debounceDeadline = nil
		}
		return false, false

	case LidClosed:
		switch e.lidPhase {
		case lidPhaseUnknown:
			// Startup already closed (unknown -> closed): settle without locking (spec section 4.5.2).
			e.lidPhase = lidPhaseClosedSettled
			e.debounceDeadline = nil
			return false, false

		case lidPhaseOpen:
			if e.lidCloseDebounce <= 0 {
				e.lidPhase = lidPhaseClosedSettled
				e.debounceDeadline = nil
				return true, false
			}
			deadline := now.Add(e.lidCloseDebounce)
			e.lidPhase = lidPhaseClosingDebounce
			e.debounceDeadline = &deadline
			e.notifyLidDebounceLocked()
			return false, false

		case lidPhaseClosingDebounce:
			if e.debounceDeadline != nil && !now.Before(*e.debounceDeadline) {
				e.lidPhase = lidPhaseClosedSettled
				e.debounceDeadline = nil
				e.notifyLidDebounceLocked()
				return true, false
			}
			return false, false

		case lidPhaseClosedSettled:
			if prevExternal && !hasExternalDisplay {
				// External display unplugged while lid is already closed (spec section 4.5.5).
				return false, true
			}
			return false, false
		}
	}
	return false, false
}

func (e *Engine) reconcileDisplaySleepLocked(ctx context.Context, wantOverride bool) {
	if e.display == nil {
		e.lastDisplaySleepMinutes = nil
		if !wantOverride {
			e.displayManaged = false
			e.displayAppliedMinutes = 0
			e.displayDriftDetected = false
			e.displayLastErr = nil
		}
		return
	}

	actualMinutes, getErr := e.display.GetDisplaySleep(ctx)
	if getErr == nil {
		v := actualMinutes
		e.lastDisplaySleepMinutes = &v
	} else {
		e.lastDisplaySleepMinutes = nil
		e.logf("warning: GetDisplaySleep failed: %v", getErr)
	}

	if wantOverride {
		target := e.state.DisplaySleep
		if !e.displayOverrideActive {
			// Capture pre-override baseline BEFORE calling pmset displaysleep (spec section 4.5.3).
			var pre *DisplaySleepProfile
			if prof, err := e.display.GetDisplaySleepProfile(ctx); err == nil {
				p := prof
				pre = &p
			} else {
				e.logf("warning: GetDisplaySleepProfile failed before override: %v", err)
				if e.originalDisplaySleep != nil {
					p := *e.originalDisplaySleep
					pre = &p
				} else if getErr == nil {
					pre = &DisplaySleepProfile{AC: actualMinutes, Battery: actualMinutes}
				}
			}
			e.preOverrideDisplaySleep = cloneDisplayProfile(pre)
			e.displayOverrideActive = true
			if e.overrideStore != nil {
				if err := e.overrideStore.SaveDisplayOverride(true, e.preOverrideDisplaySleep); err != nil {
					e.logf("warning: failed to persist display_sleep_override_active=true: %v", err)
				}
			}
			if err := e.display.SetDisplaySleepAll(ctx, target); err != nil {
				e.displayLastErr = err
				e.displayManaged = false
				e.logf("warning: SetDisplaySleepAll(%d) failed: %v", target, err)
				return
			}
			e.displayManaged = true
			e.displayAppliedMinutes = target
			e.displayDriftDetected = false
			e.displayLastErr = nil
			v := target
			e.lastDisplaySleepMinutes = &v
			return
		}

		// Already in override-active state (either from earlier reconcile or crash recovery).
		if !e.displayManaged || e.displayAppliedMinutes != target {
			if getErr == nil && actualMinutes == target && !e.displayManaged {
				// Already at target (e.g. daemon restarted while lid closed).
				e.displayManaged = true
				e.displayAppliedMinutes = target
				e.displayLastErr = nil
				return
			}
			if err := e.display.SetDisplaySleepAll(ctx, target); err != nil {
				e.displayLastErr = err
				e.logf("warning: SetDisplaySleepAll(%d) failed: %v", target, err)
				return
			}
			e.displayManaged = true
			e.displayAppliedMinutes = target
			e.displayDriftDetected = false
			e.displayLastErr = nil
			v := target
			e.lastDisplaySleepMinutes = &v
			return
		}

		// Managed at target: detect & heal external drift (spec section 4.3).
		if getErr == nil && actualMinutes != target {
			e.displayDriftDetected = true
			if err := e.display.SetDisplaySleepAll(ctx, target); err != nil {
				e.displayLastErr = err
				e.logf("warning: heal displaysleep drift to %d failed: %v", target, err)
				return
			}
			e.displayLastErr = nil
			v := target
			e.lastDisplaySleepMinutes = &v
			return
		}
		e.displayLastErr = nil
		return
	}

	// wantOverride == false: restore if override is active.
	if e.displayOverrideActive || e.displayManaged {
		restoreProfile := e.preOverrideDisplaySleep
		if restoreProfile == nil {
			restoreProfile = e.originalDisplaySleep
		}
		if restoreProfile != nil {
			if err := e.display.RestoreDisplaySleepProfile(ctx, *restoreProfile); err != nil {
				// Keep display_sleep_override_active=true to retry on next reconcile (spec section 4.5.6).
				e.displayLastErr = err
				e.logf("warning: RestoreDisplaySleepProfile(%+v) failed: %v", *restoreProfile, err)
				return
			}
		}
		e.displayOverrideActive = false
		e.displayManaged = false
		e.displayAppliedMinutes = 0
		e.displayDriftDetected = false
		e.displayLastErr = nil
		e.preOverrideDisplaySleep = nil
		if e.overrideStore != nil {
			if err := e.overrideStore.SaveDisplayOverride(false, nil); err != nil {
				e.logf("warning: failed to clear display_sleep_override_active: %v", err)
			}
		}
		// Refresh actual displaysleep after restoration.
		if restoredMinutes, err := e.display.GetDisplaySleep(ctx); err == nil {
			v := restoredMinutes
			e.lastDisplaySleepMinutes = &v
		}
		return
	}

	e.displayDriftDetected = false
	e.displayLastErr = nil
}

func (e *Engine) refreshScreenLockPolicyLocked(ctx context.Context) {
	if e.policyProbe == nil {
		return
	}
	var uidPtr *int
	if e.consoleUser != nil {
		if uid, loggedIn, err := e.consoleUser.ActiveConsoleUID(ctx); err == nil && loggedIn && uid > 0 {
			u := uid
			uidPtr = &u
		}
	}
	policy, err := e.policyProbe.GetScreenLockPolicy(ctx, uidPtr)
	if err != nil {
		e.lastScreenLockPolicy = ScreenLockPolicy{Mode: ScreenLockUnknown, DelaySeconds: 0}
		return
	}
	if policy.Mode == "" {
		policy.Mode = ScreenLockUnknown
	}
	e.lastScreenLockPolicy = policy
}

func (e *Engine) finishPendingLock(ctx context.Context, report StatusReport, pending *pendingLockTask, reconcileErr error) (StatusReport, error) {
	if pending == nil {
		return report, reconcileErr
	}

	res := e.executeLockAction(ctx, pending.triggeredAt)

	e.mu.Lock()
	defer e.mu.Unlock()

	e.lockInFlight = false
	t := res.triggeredAt
	e.lastLockTriggeredAt = &t
	if res.attempted {
		attemptAt := res.triggeredAt
		e.lastLockAttemptAt = &attemptAt
	}
	e.lastLockMethod = res.method
	out := res.outcome
	e.lastLockOutcome = &out
	e.lastLockError = res.lastErr
	e.lastFallbackWarning = res.fallbackWarning
	if res.policy != nil {
		e.lastScreenLockPolicy = *res.policy
	}

	// Reflect updated lock state and policy in returned report.
	report.Effective.LockOnLidClose = e.effectiveLockStatusLocked(
		report.Effective.LockOnLidClose.State,
	)
	report.Actual.ScreenLockPolicy = e.lastScreenLockPolicy
	return report, reconcileErr
}

// executeLockAction runs outside e.mu with a 5s total timeout (3s SAC + 2s fallback)
// so UDS requests are never blocked (spec section 4.5.4).
func (e *Engine) executeLockAction(ctx context.Context, triggeredAt time.Time) lockActionResult {
	lockCtx, cancel := context.WithTimeout(ctx, DefaultLockTotalTimeout)
	defer cancel()

	// 1. Resolve active GUI console user.
	var (
		uid          int
		haveUID      bool
		consoleErr   error
	)
	if e.consoleUser != nil {
		u, loggedIn, err := e.consoleUser.ActiveConsoleUID(lockCtx)
		if err != nil {
			consoleErr = err
		} else if !loggedIn || u <= 0 {
			// Login window / no active GUI session: skip without error or fallback (spec section 4.5.4).
			return lockActionResult{
				triggeredAt: triggeredAt,
				attempted:   false,
				outcome:     LockOutcomeSkippedNoConsoleUser,
			}
		} else {
			uid = u
			haveUID = true
		}
	}

	// 2. Primary path: SACLockScreenImmediate via launchctl asuser <uid> (3s timeout).
	var primaryErr error
	if consoleErr != nil {
		primaryErr = fmt.Errorf("resolve console user: %w", consoleErr)
	} else if e.locker == nil {
		primaryErr = errors.New("screen locker unavailable")
	} else if !haveUID && e.consoleUser != nil {
		primaryErr = errors.New("console uid unavailable")
	} else {
		sacCtx, sacCancel := context.WithTimeout(lockCtx, DefaultLockSACTimeout)
		primaryErr = e.locker.LockImmediate(sacCtx, uid)
		sacCancel()
		if primaryErr == nil {
			m := LockMethodSAC
			return lockActionResult{
				triggeredAt: triggeredAt,
				attempted:   true,
				method:      &m,
				outcome:     LockOutcomeLocked,
			}
		}
	}

	e.logf("warning: primary screen lock (SACLockScreenImmediate) failed: %v; falling back to pmset displaysleepnow", primaryErr)

	// 3. Fallback path: pmset displaysleepnow + sysadminctl -screenLock status (2s timeout).
	fbMethod := LockMethodFallbackDisplaySleepNow
	if e.display == nil {
		msg := fmt.Sprintf("SACLockScreenImmediate 失败 (%v); display controller 不可用，无法执行 pmset displaysleepnow", primaryErr)
		return lockActionResult{
			triggeredAt: triggeredAt,
			attempted:   true,
			method:      &fbMethod,
			outcome:     LockOutcomeFailed,
			lastErr:     &msg,
		}
	}

	fbCtx, fbCancel := context.WithTimeout(lockCtx, DefaultLockFBTimeout)
	fbErr := e.display.DisplaySleepNow(fbCtx)
	if fbErr != nil {
		fbCancel()
		msg := fmt.Sprintf("SACLockScreenImmediate 失败 (%v); 回退 pmset displaysleepnow 失败 (%v)", primaryErr, fbErr)
		e.logf("error: %s", msg)
		return lockActionResult{
			triggeredAt: triggeredAt,
			attempted:   true,
			method:      &fbMethod,
			outcome:     LockOutcomeFailed,
			lastErr:     &msg,
		}
	}

	// Probe screen lock policy to classify fallback safety (spec section 4.5.4).
	policy := ScreenLockPolicy{Mode: ScreenLockUnknown, DelaySeconds: 0}
	if e.policyProbe != nil {
		var uidPtr *int
		if haveUID {
			u := uid
			uidPtr = &u
		}
		if p, err := e.policyProbe.GetScreenLockPolicy(fbCtx, uidPtr); err == nil && p.Mode != "" {
			policy = p
		}
	}
	fbCancel()

	var (
		outcome LockOutcome
		warn    *string
	)
	switch policy.Mode {
	case ScreenLockImmediate:
		outcome = LockOutcomeFallbackLocked
	case ScreenLockDelay:
		outcome = LockOutcomeFallbackLocked
		w := fmt.Sprintf("主锁屏失败已回退 pmset displaysleepnow；系统锁屏存在 %d 秒延迟，建议在「系统设置 → 锁定屏幕」改为立即", policy.DelaySeconds)
		warn = &w
	case ScreenLockOff:
		outcome = LockOutcomeFallbackDisplayOnly
		w := "主锁屏失败已回退 pmset displaysleepnow，但系统锁屏策略为关闭，当前仅熄屏未锁屏；请在「系统设置 → 锁定屏幕」开启密码锁定"
		warn = &w
	default:
		outcome = LockOutcomeFallbackDisplayOnly
		w := "主锁屏失败已回退 pmset displaysleepnow，但无法读取系统锁屏策略，请确认已开启屏幕锁定密码"
		warn = &w
	}

	return lockActionResult{
		triggeredAt:     triggeredAt,
		attempted:       true,
		method:          &fbMethod,
		outcome:         outcome,
		fallbackWarning: warn,
		policy:          &policy,
	}
}

func (e *Engine) buildStatusReportLocked(
	demandAwake bool,
	guardrailsPass bool,
	guardrailReason *Reason,
	wantAwake bool,
	wantDisplaySleepOverride bool,
	hasExternalDisplay bool,
	actualSleepDisabled bool,
) StatusReport {
	effectiveAwake := wantAwake && actualSleepDisabled && e.lastDriftErr == nil

	var reason *Reason
	switch {
	case !demandAwake && e.lastExpiredAt != nil:
		r := ReasonExpired
		reason = &r
	case demandAwake && !guardrailsPass && guardrailReason != nil:
		r := *guardrailReason
		reason = &r
	case demandAwake && guardrailsPass && (e.lastDriftErr != nil || e.driftDetected):
		r := ReasonConfigDrift
		reason = &r
	}

	// Compute effective.display_sleep.state (spec section 3.3.5).
	var dispState DisplaySleepState
	switch {
	case e.displayLastErr != nil:
		dispState = DisplaySleepError
	case e.state.DisplaySleep == 0:
		dispState = DisplaySleepDisabled
	case !wantAwake:
		dispState = DisplaySleepInactive
	case hasExternalDisplay:
		dispState = DisplaySleepSkippedExternal
	case wantDisplaySleepOverride && e.displayManaged:
		dispState = DisplaySleepActive
	default:
		dispState = DisplaySleepArmed
	}

	var dispErrStr *string
	if e.displayLastErr != nil {
		s := e.displayLastErr.Error()
		dispErrStr = &s
	}

	// Compute effective.lock_on_lid_close.state (spec section 3.3.5).
	var lockState LockState
	switch {
	case !e.state.LockOnLidClose:
		lockState = LockStateDisabled
	case !wantAwake:
		lockState = LockStateInactive
	case hasExternalDisplay:
		lockState = LockStateSkippedExternal
	default:
		lockState = LockStateArmed
	}

	activeLeases := e.sortedLeasesLocked()
	var expCopy *time.Time
	if e.state.ExpiresAt != nil {
		t := e.state.ExpiresAt.UTC()
		expCopy = &t
	}
	var driftAtCopy *time.Time
	if e.lastDriftAt != nil {
		t := e.lastDriftAt.UTC()
		driftAtCopy = &t
	}
	var dispMinutesCopy *int
	if e.lastDisplaySleepMinutes != nil {
		v := *e.lastDisplaySleepMinutes
		dispMinutesCopy = &v
	}
	var extDisplayCopy *bool
	if e.lastSnapshot.ExternalDisplay != nil {
		v := *e.lastSnapshot.ExternalDisplay
		extDisplayCopy = &v
	}

	policy := e.lastScreenLockPolicy
	if policy.Mode == "" {
		policy.Mode = ScreenLockUnknown
	}

	return StatusReport{
		SchemaVersion:       SchemaVersion,
		WillSleepOnLidClose: !actualSleepDisabled,
		Effective: EffectiveStatus{
			Awake:         effectiveAwake,
			Reason:        reason,
			DriftDetected: e.driftDetected,
			LastDriftAt:   driftAtCopy,
			DisplaySleep: EffectiveDisplaySleep{
				Managed:       e.displayManaged,
				TargetMinutes: e.state.DisplaySleep,
				State:         dispState,
				DriftDetected: e.displayDriftDetected,
				LastError:     dispErrStr,
			},
			LockOnLidClose: e.effectiveLockStatusLocked(lockState),
		},
		Desired: DesiredStatus{
			Enabled:        e.state.Enabled,
			On:             e.state.On,
			MinBattery:     e.state.MinBattery,
			ResumeBattery:  ResumeBattery(e.state.MinBattery),
			DisplaySleep:   e.state.DisplaySleep,
			LockOnLidClose: e.state.LockOnLidClose,
			ExpiresAt:      expCopy,
			ActiveLeases:   activeLeases,
		},
		Actual: ActualStatus{
			DaemonRunning:        true,
			StateLoaded:          e.stateLoaded,
			SleepDisabled:        actualSleepDisabled,
			DisplaySleepMinutes:  dispMinutesCopy,
			OriginalDisplaySleep: cloneDisplayProfile(e.originalDisplaySleep),
			PowerSource:          e.lastSnapshot.PowerSource,
			BatteryPercent:       e.lastSnapshot.BatteryPercent,
			LidState:             e.lastSnapshot.LidState,
			ExternalDisplay:      extDisplayCopy,
			ScreenLockPolicy:     policy,
			ThermalPressure:      e.lastSnapshot.ThermalPressure,
		},
		Guardrails: GuardrailsStatus{
			LowBatteryPaused: e.lowBatteryPaused,
			Thermal: ThermalGuardrailState{
				Supported: false,
				Active:    false,
				Pressure:  e.lastSnapshot.ThermalPressure,
				Note:      ThermalNotSupportedNote,
			},
		},
	}
}

func (e *Engine) effectiveLockStatusLocked(state LockState) EffectiveLockOnLidClose {
	var triggeredAt *time.Time
	if e.lastLockTriggeredAt != nil {
		t := e.lastLockTriggeredAt.UTC()
		triggeredAt = &t
	}
	var method *LockMethod
	if e.lastLockMethod != nil {
		m := *e.lastLockMethod
		method = &m
	}
	var outcome *LockOutcome
	if e.lastLockOutcome != nil {
		o := *e.lastLockOutcome
		outcome = &o
	}
	var lastErr *string
	if e.lastLockError != nil {
		s := *e.lastLockError
		lastErr = &s
	}
	var warn *string
	if e.lastFallbackWarning != nil {
		s := *e.lastFallbackWarning
		warn = &s
	}
	return EffectiveLockOnLidClose{
		State:           state,
		LastTriggeredAt: triggeredAt,
		LastMethod:      method,
		LastOutcome:     outcome,
		LastError:       lastErr,
		FallbackWarning: warn,
	}
}

func (e *Engine) evalPowerAndBatteryGuardrailLocked(snap SystemSnapshot) (bool, *Reason) {
	// Whenever plugged into AC, clear low_battery_paused (spec section 4.2.2).
	if snap.PowerSource == PowerAC {
		e.lowBatteryPaused = false
		return true, nil
	}

	switch e.state.On {
	case OnAC:
		// Both battery and unknown are conservatively blocked.
		e.lowBatteryPaused = false
		r := ReasonOnBattery
		return false, &r

	case OnBattery:
		if snap.PowerSource == PowerUnknown {
			r := ReasonOnBattery
			return false, &r
		}
		// PowerBattery: hysteresis check.
		tStop := e.state.MinBattery
		tResume := ResumeBattery(tStop)
		if !e.lowBatteryPaused {
			if snap.BatteryPercent < tStop {
				e.lowBatteryPaused = true
				r := ReasonLowBattery
				return false, &r
			}
			return true, nil
		}
		// Currently paused due to low battery.
		if snap.BatteryPercent >= tResume {
			e.lowBatteryPaused = false
			return true, nil
		}
		r := ReasonLowBattery
		return false, &r

	default:
		r := ReasonOnBattery
		return false, &r
	}
}

// evalThermalGuardrail is the MVP extension point (v1.1 will check ThermalPressure >= Heavy).
func evalThermalGuardrail(_ SystemSnapshot) bool {
	return true
}

func (e *Engine) sortedLeasesLocked() []Lease {
	out := make([]Lease, 0, len(e.leases))
	for _, l := range e.leases {
		cp := *l
		if l.ChildPID != nil {
			v := *l.ChildPID
			cp.ChildPID = &v
		}
		if l.LogPath != nil {
			s := *l.LogPath
			cp.LogPath = &s
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.Before(out[j].StartedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func cloneDisplayProfile(p *DisplaySleepProfile) *DisplaySleepProfile {
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}
