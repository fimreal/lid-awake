package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"sync"
	"sync/atomic"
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
	ctx         context.Context
	cancel      context.CancelFunc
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

func WithLeaseTerminator(t LeaseTerminator) EngineOption {
	return func(e *Engine) { e.leaseTerminator = t }
}

func WithLeaseStopGrace(d time.Duration) EngineOption {
	return func(e *Engine) {
		if d >= 0 {
			e.leaseStopGrace = d
		}
	}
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

func WithProbeTimeout(d time.Duration) EngineOption {
	return func(e *Engine) {
		if d > 0 {
			e.probeTimeout = d
		}
	}
}

func WithPolicyProbeTimeout(d time.Duration) EngineOption {
	return func(e *Engine) {
		if d > 0 {
			e.policyProbeTimeout = d
		}
	}
}

func WithScreenLockPolicyTTL(d time.Duration) EngineOption {
	return func(e *Engine) {
		if d >= 0 {
			e.policyTTL = d
		}
	}
}

func withBoundedTimeout(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	if limit <= 0 {
		return ctx, func() {}
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= limit {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, limit)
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
	policyProbe     ScreenLockPolicyProbe
	consoleUser     ConsoleUserResolver
	overrideStore   DisplayOverrideStore
	leaseTerminator LeaseTerminator
	logger          *log.Logger

	lidCloseDebounce   time.Duration
	lockCooldown       time.Duration
	probeTimeout       time.Duration
	policyProbeTimeout time.Duration
	policyTTL          time.Duration
	leaseStopGrace     time.Duration

	bgCtx           context.Context
	bgCancel        context.CancelFunc
	writesSuspended bool
	inFlightLockWG  sync.WaitGroup
	lockCancel      context.CancelFunc
	bgProbeWG       sync.WaitGroup

	state       PersistedState
	stateLoaded bool

	leases   map[string]*Lease
	leaseSeq uint64

	lowBatteryPaused            bool
	thermalLocked               bool
	thermalTrippedAt            *time.Time
	thermalTrippedPressure      ThermalPressure
	lastEffectiveAwake          bool
	lastWantAwake               bool
	lastEffectiveDisplaySleep   int
	lastEffectiveLockOnLidClose bool
	driftDetected               bool
	lastDriftAt        *time.Time
	lastDriftErr       error
	lastExpiredAt      *time.Time

	probeSeq            atomic.Uint64
	lastAppliedProbeSeq uint64
	lastSnapshot        SystemSnapshot
	lastSleepDisabled   bool

	// Lid / external display state machine (spec section 4.5).
	lidPhase              lidPhase
	lidProbeInterrupted   bool
	debounceDeadline      *time.Time
	debounceTimerFired    bool
	lastExternalDisplay   bool
	pendingExternalUnplug bool

	// Display sleep override & crash-recovery tracking (spec section 4.5.3).
	overrideLoaded              bool
	overrideLoadErr             error
	displayOverrideActive       bool
	displayRestoredPendingClear bool
	displayManaged              bool
	displayAppliedMinutes       int
	displayDriftDetected        bool
	displayLastErr              error
	originalDisplaySleep        *DisplaySleepProfile
	preOverrideDisplaySleep     *DisplaySleepProfile
	lastDisplaySleepMinutes     *int

	// Screen lock tracking (spec section 4.5.4).
	lockInFlight          bool
	lastLockAttemptAt     *time.Time
	lastLockTriggeredAt   *time.Time
	lastLockMethod        *LockMethod
	lastLockOutcome       *LockOutcome
	lastLockError         *string
	lastFallbackWarning   *string
	lastScreenLockPolicy  ScreenLockPolicy
	screenLockPolicyAt    time.Time
	screenLockPolicyValid bool
	policyRefreshInFlight bool
	policyRefreshDone     chan struct{}

	onExpiresChange     func(*time.Time)
	onLidDebounceChange func(*time.Time)
	onLidPollChange     func(bool)
	lastLidPollActive   bool
}

// NewEngine creates an Engine with injected dependencies.
func NewEngine(power PowerController, probe SystemProbe, clock Clock, store StateStore, logger *log.Logger, opts ...EngineOption) *Engine {
	now := clock.Now().UTC()
	bgCtx, bgCancel := context.WithCancel(context.Background())
	e := &Engine{
		power:              power,
		probe:              probe,
		clock:              clock,
		store:              store,
		logger:             logger,
		lidCloseDebounce:            DefaultLidCloseDebounce,
		lockCooldown:                DefaultLockCooldown,
		probeTimeout:                DefaultProbeTimeout,
		policyProbeTimeout:          DefaultPolicyProbeTimeout,
		policyTTL:                   DefaultPolicyProbeTTL,
		leaseStopGrace:              DefaultLeaseStopGrace,
		bgCtx:                       bgCtx,
		bgCancel:                    bgCancel,
		state:                       DefaultState(now),
		lastEffectiveDisplaySleep:   DefaultDisplaySleep,
		lastEffectiveLockOnLidClose: DefaultLockOnLidClose,
		leases:                      make(map[string]*Lease),
		lastSnapshot: SystemSnapshot{
			PowerSource:     PowerUnknown,
			LidState:        LidUnknown,
			ThermalPressure: ThermalUnknown,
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

// SuspendSystemWrites halts all future system writes (pmset / displaysleep / lock / persistence)
// and waits for any in-flight reconcile or out-of-lock screen-lock operation to finish.
// Used prior to uninstall restoration and during clean daemon shutdown.
func (e *Engine) SuspendSystemWrites(ctx context.Context) error {
	e.mu.Lock()
	e.writesSuspended = true
	lockCancel := e.lockCancel
	e.mu.Unlock()

	if lockCancel != nil {
		lockCancel()
	}

	done := make(chan struct{})
	go func() {
		e.inFlightLockWG.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close suspends system writes, cancels background probe goroutines, and waits for them to exit.
func (e *Engine) Close() {
	_ = e.SuspendSystemWrites(context.Background())
	e.bgCancel()
	e.bgProbeWG.Wait()
}

// Init loads persisted state and display override baseline if available
// (handling FileVault pre-login gracefully) and runs the initial Reconcile.
func (e *Engine) Init(ctx context.Context) (StatusReport, error) {
	snap, seq := e.sampleSnapshot(ctx)

	e.mu.Lock()
	e.tryLoadOverrideLocked()
	e.tryLoadStateLocked()
	report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, snap, seq, true)
	e.mu.Unlock()
	return e.finishPendingLock(report, pendingLock, err)
}

func (e *Engine) tryLoadOverrideLocked() {
	if e.overrideLoaded || e.overrideStore == nil {
		return
	}
	active, orig, pre, err := e.overrideStore.LoadDisplayOverride()
	if err != nil {
		e.logf("warning: failed to load display override baseline: %v", err)
		e.overrideLoadErr = err
		// Do NOT mark overrideLoaded=true on failure so subsequent reconciles retry.
		return
	}
	e.overrideLoadErr = nil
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
	if e.lidPhase == lidPhaseClosingDebounce && e.debounceDeadline != nil && !e.debounceTimerFired {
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
	return (e.lastWantAwake && (e.lastEffectiveDisplaySleep > 0 || e.lastEffectiveLockOnLidClose)) ||
		e.lidPhase == lidPhaseClosingDebounce
}

// NeedsLidPoll reports whether fallback 1.5s lid polling should be active (spec section 4.5.1).
func (e *Engine) NeedsLidPoll() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.needsLidPollLocked()
}

// NextLidDebounce returns the pending lid-close debounce deadline if it has not yet fired.
func (e *Engine) NextLidDebounce() *time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.lidPhase == lidPhaseClosingDebounce && e.debounceDeadline != nil && !e.debounceTimerFired {
		t := e.debounceDeadline.UTC()
		return &t
	}
	return nil
}

// sampleSnapshot runs SystemProbe outside e.mu with an independent short timeout
// so a slow or hung probe never blocks mutex-guarded control requests.
func (e *Engine) sampleSnapshot(ctx context.Context) (SystemSnapshot, uint64) {
	seq := e.probeSeq.Add(1)
	snap := SystemSnapshot{
		PowerSource:     PowerUnknown,
		BatteryPercent:  0,
		LidState:        LidUnknown,
		ThermalPressure: ThermalUnknown,
	}
	if e.probe == nil {
		return snap, seq
	}

	probeCtx, cancel := withBoundedTimeout(ctx, e.probeTimeout)
	defer cancel()

	s, err := e.probe.Snapshot(probeCtx)
	if err != nil {
		e.logf("warning: system probe failed: %v", err)
		return snap, seq
	}
	if probeCtx.Err() != nil {
		e.logf("warning: system probe timed out/cancelled: %v", probeCtx.Err())
		return snap, seq
	}
	snap = s
	if snap.PowerSource == "" {
		snap.PowerSource = PowerUnknown
	}
	if snap.LidState == "" {
		snap.LidState = LidUnknown
	}
	if snap.ThermalPressure == "" {
		snap.ThermalPressure = ThermalUnknown
	}
	return snap, seq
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
	if e.writesSuspended {
		e.mu.Unlock()
		return StatusReport{}, ErrWritesSuspended
	}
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
	// Explicit enable clears any prior thermal guardrail latch before reconciling against live pressure (spec section 3.3.1 & 4.2.5).
	e.thermalLocked = false
	e.thermalTrippedAt = nil
	e.thermalTrippedPressure = ""
	e.notifyExpiresLocked()
	e.mu.Unlock()

	snap, seq := e.sampleSnapshot(ctx)

	e.mu.Lock()
	report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, snap, seq, true)
	e.mu.Unlock()
	return e.finishPendingLock(report, pendingLock, err)
}

// Disable turns off the persistent policy, clearing expires_at while preserving
// on, min_battery, display_sleep, and lock_on_lid_close (spec section 3.3.2).
func (e *Engine) Disable(ctx context.Context) (StatusReport, error) {
	e.mu.Lock()
	if e.writesSuspended {
		e.mu.Unlock()
		return StatusReport{}, ErrWritesSuspended
	}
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

	// Fast path: when no active leases remain, demand_awake is guaranteed false, so
	// turn off disablesleep and restore displaysleep immediately without waiting on probes.
	// Clearing the in-memory thermal lock is permitted only when no active run leases remain,
	// so `disable` can never accidentally re-activate a locked run lease (spec section 3.3.2 & 4.2.5).
	if len(e.leases) == 0 {
		e.thermalLocked = false
		e.thermalTrippedAt = nil
		e.thermalTrippedPressure = ""
		report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, SystemSnapshot{}, 0, false)
		e.mu.Unlock()
		return e.finishPendingLock(report, pendingLock, err)
	}
	e.mu.Unlock()

	snap, seq := e.sampleSnapshot(ctx)

	e.mu.Lock()
	report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, snap, seq, true)
	e.mu.Unlock()
	return e.finishPendingLock(report, pendingLock, err)
}

func (e *Engine) configViewLocked() ConfigView {
	var exp *time.Time
	if e.state.ExpiresAt != nil {
		t := e.state.ExpiresAt.UTC()
		exp = &t
	}
	return ConfigView{
		Enabled:          e.state.Enabled,
		On:               e.state.On,
		MinBattery:       e.state.MinBattery,
		ResumeBattery:    ResumeBattery(e.state.MinBattery),
		DisplaySleep:     e.state.DisplaySleep,
		LockOnLidClose:   e.state.LockOnLidClose,
		ThermalGuardrail: e.state.ThermalGuardrail.Normalized(),
		ExpiresAt:        exp,
		StateLoaded:      e.stateLoaded,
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
	if e.writesSuspended {
		e.mu.Unlock()
		return ConfigView{}, ErrWritesSuspended
	}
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
	e.mu.Unlock()

	snap, seq := e.sampleSnapshot(ctx)

	e.mu.Lock()
	report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, snap, seq, true)
	view := e.configViewLocked()
	e.mu.Unlock()
	_, _ = e.finishPendingLock(report, pendingLock, err)
	return view, nil
}

// ConfigSetDisplaySleep updates only display_sleep (0..180 minutes) and reconciles (spec section 3.3.3).
func (e *Engine) ConfigSetDisplaySleep(ctx context.Context, minutes int) (ConfigView, error) {
	if !ValidateDisplaySleep(minutes) {
		return ConfigView{}, fmt.Errorf("%w: display-sleep must be between %d and %d", ErrInvalidArg, DisplaySleepMin, DisplaySleepMax)
	}

	e.mu.Lock()
	if e.writesSuspended {
		e.mu.Unlock()
		return ConfigView{}, ErrWritesSuspended
	}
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
	e.mu.Unlock()

	snap, seq := e.sampleSnapshot(ctx)

	e.mu.Lock()
	report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, snap, seq, true)
	view := e.configViewLocked()
	e.mu.Unlock()
	_, _ = e.finishPendingLock(report, pendingLock, err)
	return view, nil
}

// ConfigSetLockOnLidClose updates only lock_on_lid_close and reconciles (spec section 3.3.3).
func (e *Engine) ConfigSetLockOnLidClose(ctx context.Context, enabled bool) (ConfigView, error) {
	e.mu.Lock()
	if e.writesSuspended {
		e.mu.Unlock()
		return ConfigView{}, ErrWritesSuspended
	}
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
	e.mu.Unlock()

	snap, seq := e.sampleSnapshot(ctx)

	e.mu.Lock()
	report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, snap, seq, true)
	view := e.configViewLocked()
	e.mu.Unlock()
	_, _ = e.finishPendingLock(report, pendingLock, err)
	return view, nil
}

// ConfigSetThermalGuardrail updates only thermal_guardrail ("on" | "off") and reconciles (spec section 3.3.3 & 4.2.5).
// Switching from on -> off clears any in-memory thermalLocked latch without auto-enabling persistent policy.
func (e *Engine) ConfigSetThermalGuardrail(ctx context.Context, mode ThermalGuardrailMode) (ConfigView, error) {
	if !mode.Valid() {
		return ConfigView{}, fmt.Errorf("%w: thermal-guardrail must be \"on\" or \"off\"", ErrInvalidArg)
	}

	e.mu.Lock()
	if e.writesSuspended {
		e.mu.Unlock()
		return ConfigView{}, ErrWritesSuspended
	}
	e.tryLoadOverrideLocked()
	e.tryLoadStateLocked()

	now := e.clock.Now().UTC()
	next := e.state
	next.SchemaVersion = SchemaVersion
	next.ThermalGuardrail = mode
	next.UpdatedAt = now

	if e.store != nil {
		if err := e.store.Save(next); err != nil {
			e.mu.Unlock()
			return ConfigView{}, fmt.Errorf("save state: %w", err)
		}
		e.stateLoaded = true
	}

	e.state = next
	if mode == ThermalGuardrailOff {
		// Clear existing in-memory thermal lock without modifying enabled/on/expires_at or auto-enabling.
		e.thermalLocked = false
		e.thermalTrippedAt = nil
		e.thermalTrippedPressure = ""
	}
	e.mu.Unlock()

	snap, seq := e.sampleSnapshot(ctx)

	e.mu.Lock()
	report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, snap, seq, true)
	view := e.configViewLocked()
	e.mu.Unlock()
	_, _ = e.finishPendingLock(report, pendingLock, err)
	return view, nil
}

// AcquireLease registers a new in-memory lease inheriting global policy without modifying persistent policy (spec section 3.3.4, 4.1).
func (e *Engine) AcquireLease(ctx context.Context, pid int, command string, detached bool) (LeaseAcquireResult, error) {
	return e.AcquireLeaseWithPolicy(ctx, pid, command, detached, 0, LeasePolicy{})
}

// AcquireLeaseWithPolicy registers a new in-memory lease with kernel-verified ownerUID and optional per-lease
// policy overrides without modifying persistent policy (spec section 2.3, 3.3.4, 4.1).
func (e *Engine) AcquireLeaseWithPolicy(ctx context.Context, pid int, command string, detached bool, ownerUID uint32, policy LeasePolicy) (LeaseAcquireResult, error) {
	if policy.On != nil && !policy.On.Valid() {
		return LeaseAcquireResult{}, fmt.Errorf("%w: invalid lease policy on %q (must be ac or battery)", ErrInvalidArg, *policy.On)
	}
	if policy.DisplaySleep != nil && !ValidateDisplaySleep(*policy.DisplaySleep) {
		return LeaseAcquireResult{}, fmt.Errorf("%w: invalid lease policy display_sleep %d (must be %d..%d)", ErrInvalidArg, *policy.DisplaySleep, DisplaySleepMin, DisplaySleepMax)
	}

	e.mu.Lock()
	if e.writesSuspended {
		e.mu.Unlock()
		return LeaseAcquireResult{}, ErrWritesSuspended
	}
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
		Policy:    policy.Clone(),
		OwnerUID:  ownerUID,
	}
	e.leases[id] = lease
	e.mu.Unlock()

	snap, seq := e.sampleSnapshot(ctx)

	e.mu.Lock()
	report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, snap, seq, true)
	e.mu.Unlock()
	report, err = e.finishPendingLock(report, pendingLock, err)
	return LeaseAcquireResult{
		LeaseID: id,
		Awake:   report.Effective.Awake,
		Reason:  report.Effective.Reason,
	}, err
}

// ListLeases returns all currently active in-memory run leases sorted stably by started_at then id (spec section 3.3.8 & 6).
func (e *Engine) ListLeases() LeaseListResult {
	e.mu.Lock()
	defer e.mu.Unlock()

	return LeaseListResult{
		SchemaVersion: SchemaVersion,
		Leases:        e.sortedLeasesLocked(),
	}
}

// StopLease validates ownership (owner_uid or root), immediately releases the lease from memory and reconciles
// without altering persisted state, then terminates the lease's wrapper/child process (spec section 2.3, 3.3.8 & 6).
func (e *Engine) StopLease(ctx context.Context, leaseID string, callerUID uint32) (LeaseStopResult, error) {
	if leaseID == "" {
		return LeaseStopResult{}, fmt.Errorf("%w: lease_id must not be empty", ErrInvalidArg)
	}

	e.mu.Lock()
	if e.writesSuspended {
		e.mu.Unlock()
		return LeaseStopResult{}, ErrWritesSuspended
	}
	lease, ok := e.leases[leaseID]
	if !ok {
		e.mu.Unlock()
		return LeaseStopResult{}, fmt.Errorf("%w: %s", ErrLeaseNotFound, leaseID)
	}
	if callerUID != lease.OwnerUID && callerUID != 0 {
		e.mu.Unlock()
		return LeaseStopResult{}, fmt.Errorf("%w: lease %s does not belong to caller uid %d", ErrForbidden, leaseID, callerUID)
	}

	pid := lease.PID
	var childPID *int
	if lease.ChildPID != nil {
		v := *lease.ChildPID
		childPID = &v
	}
	ownerUID := lease.OwnerUID
	terminator := e.leaseTerminator
	grace := e.leaseStopGrace

	delete(e.leases, leaseID)

	now := e.clock.Now().UTC()
	policyActive := e.state.Enabled && (e.state.ExpiresAt == nil || now.Before(*e.state.ExpiresAt))

	var (
		report       StatusReport
		pendingLock  *pendingLockTask
		reconcileErr error
	)
	if !policyActive && len(e.leases) == 0 {
		report, pendingLock, reconcileErr = e.reconcileWithSnapshotLocked(ctx, SystemSnapshot{}, 0, false)
		e.mu.Unlock()
	} else {
		e.mu.Unlock()
		snap, seq := e.sampleSnapshot(ctx)
		e.mu.Lock()
		report, pendingLock, reconcileErr = e.reconcileWithSnapshotLocked(ctx, snap, seq, true)
		e.mu.Unlock()
	}
	report, reconcileErr = e.finishPendingLock(report, pendingLock, reconcileErr)

	res := LeaseStopResult{
		LeaseID:       leaseID,
		PID:           pid,
		ChildPID:      childPID,
		Stopped:       true,
		ProcessExited: true,
		Awake:         report.Effective.Awake,
		Reason:        report.Effective.Reason,
	}

	if terminator != nil {
		sigStr, exited, termErr := terminator.TerminateLeaseProcess(ctx, pid, childPID, ownerUID, grace)
		res.ProcessExited = exited
		if sigStr != "" {
			s := sigStr
			res.Signal = &s
		}
		if termErr != nil {
			res.Stopped = false
			return res, fmt.Errorf("租约 %s 已释放，但终止进程 %d 失败（可尝试手动执行：kill %d）：%w", leaseID, pid, pid, termErr)
		}
	}

	return res, reconcileErr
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

// DropLease removes a lease from memory only, without reconciling or touching system settings.
// Used during daemon shutdown so closing active UDS connections never re-writes pmset.
func (e *Engine) DropLease(leaseID string) {
	e.mu.Lock()
	delete(e.leases, leaseID)
	e.mu.Unlock()
}

// ReleaseLease removes an in-memory lease and reconciles immediately without altering persisted policy.
// If the lease was already released (e.g. via StopLease), it is an idempotent no-op (spec section 6).
func (e *Engine) ReleaseLease(ctx context.Context, leaseID string) (StatusReport, error) {
	e.mu.Lock()
	if _, exists := e.leases[leaseID]; !exists {
		report := e.buildSuspendedStatusReportLocked()
		e.mu.Unlock()
		return report, nil
	}
	delete(e.leases, leaseID)
	if e.writesSuspended {
		report := e.buildSuspendedStatusReportLocked()
		e.mu.Unlock()
		return report, nil
	}

	now := e.clock.Now().UTC()
	policyActive := e.state.Enabled && (e.state.ExpiresAt == nil || now.Before(*e.state.ExpiresAt))
	if !policyActive && len(e.leases) == 0 {
		// Fast path: no demand remains; immediately restore sleep & displaysleep without waiting on slow probes.
		report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, SystemSnapshot{}, 0, false)
		e.mu.Unlock()
		return e.finishPendingLock(report, pendingLock, err)
	}
	e.mu.Unlock()

	snap, seq := e.sampleSnapshot(ctx)

	e.mu.Lock()
	report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, snap, seq, true)
	e.mu.Unlock()
	return e.finishPendingLock(report, pendingLock, err)
}

// Reconcile evaluates the state machine against live system state and heals drift (spec section 4).
func (e *Engine) Reconcile(ctx context.Context) (StatusReport, error) {
	e.mu.Lock()
	if e.writesSuspended {
		report := e.buildSuspendedStatusReportLocked()
		e.mu.Unlock()
		return report, nil
	}
	e.tryLoadOverrideLocked()
	e.tryLoadStateLocked()

	// Fast path for expiration when no active leases remain: expire and turn off
	// disablesleep / displaysleep immediately without blocking on a hung probe.
	now := e.clock.Now().UTC()
	if e.state.Enabled && e.state.ExpiresAt != nil && !now.Before(*e.state.ExpiresAt) && len(e.leases) == 0 {
		report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, SystemSnapshot{}, 0, false)
		e.mu.Unlock()
		return e.finishPendingLock(report, pendingLock, err)
	}
	e.mu.Unlock()

	snap, seq := e.sampleSnapshot(ctx)

	e.mu.Lock()
	e.tryLoadOverrideLocked()
	e.tryLoadStateLocked()
	report, pendingLock, err := e.reconcileWithSnapshotLocked(ctx, snap, seq, true)
	e.mu.Unlock()
	return e.finishPendingLock(report, pendingLock, err)
}

// Status reconciles and returns the current StatusReport.
func (e *Engine) Status(ctx context.Context) (StatusReport, error) {
	e.mu.Lock()
	policyDone := e.maybeStartPolicyRefreshLocked(e.clock.Now().UTC())
	e.mu.Unlock()

	report, err := e.Reconcile(ctx)

	if policyDone != nil {
		wait := DefaultStatusPolicyWait
		if e.policyProbeTimeout > 0 && e.policyProbeTimeout < wait {
			wait = e.policyProbeTimeout
		}
		timer := time.NewTimer(wait)
		select {
		case <-policyDone:
		case <-timer.C:
		case <-ctx.Done():
		}
		timer.Stop()

		e.mu.Lock()
		policy := e.lastScreenLockPolicy
		if policy.Mode == "" {
			policy.Mode = ScreenLockUnknown
		}
		report.Actual.ScreenLockPolicy = policy
		e.mu.Unlock()
	}
	return report, err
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

type resolvedSource struct {
	on             OnPolicy
	displaySleep   int
	lockOnLidClose bool
}

func (e *Engine) activeSourcesLocked(now time.Time) (bool, []resolvedSource) {
	policyActive := e.state.Enabled && (e.state.ExpiresAt == nil || now.Before(*e.state.ExpiresAt))
	sources := make([]resolvedSource, 0, len(e.leases)+1)
	if policyActive {
		sources = append(sources, resolvedSource{
			on:             e.state.On,
			displaySleep:   e.state.DisplaySleep,
			lockOnLidClose: e.state.LockOnLidClose,
		})
	}
	for _, l := range e.leases {
		on := e.state.On
		if l.Policy.On != nil {
			on = *l.Policy.On
		}
		ds := e.state.DisplaySleep
		if l.Policy.DisplaySleep != nil {
			ds = *l.Policy.DisplaySleep
		}
		lk := e.state.LockOnLidClose
		if l.Policy.LockOnLidClose != nil {
			lk = *l.Policy.LockOnLidClose
		}
		sources = append(sources, resolvedSource{
			on:             on,
			displaySleep:   ds,
			lockOnLidClose: lk,
		})
	}
	return policyActive, sources
}

// mergeOnPolicy implements spec section 4.1.2: battery takes precedence over ac.
func mergeOnPolicy(sources []resolvedSource, fallback OnPolicy) OnPolicy {
	if len(sources) == 0 {
		return fallback
	}
	for _, s := range sources {
		if s.on == OnBattery {
			return OnBattery
		}
	}
	return OnAC
}

// qualifyingSources filters active_sources to those whose on-policy is satisfied by current power (spec section 4.1.2).
func qualifyingSources(sources []resolvedSource, power PowerSource) []resolvedSource {
	switch power {
	case PowerAC:
		return sources
	case PowerBattery:
		out := make([]resolvedSource, 0, len(sources))
		for _, s := range sources {
			if s.on == OnBattery {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// mergeDisplaySleep implements spec section 4.1.2: minimum positive integer across sources, or 0 if all are 0.
func mergeDisplaySleep(sources []resolvedSource, fallback int) int {
	if len(sources) == 0 {
		return fallback
	}
	minPos := 0
	for _, s := range sources {
		if s.displaySleep > 0 {
			if minPos == 0 || s.displaySleep < minPos {
				minPos = s.displaySleep
			}
		}
	}
	return minPos
}

// mergeLockOnLidClose implements spec section 4.1.2: logical OR across sources.
func mergeLockOnLidClose(sources []resolvedSource, fallback bool) bool {
	if len(sources) == 0 {
		return fallback
	}
	for _, s := range sources {
		if s.lockOnLidClose {
			return true
		}
	}
	return false
}

func (e *Engine) buildSuspendedStatusReportLocked() StatusReport {
	now := e.clock.Now().UTC()
	policyActive, activeSources := e.activeSourcesLocked(now)
	demandAwake := policyActive || len(e.leases) > 0
	hasExternalDisplay := e.lastSnapshot.ExternalDisplay != nil && *e.lastSnapshot.ExternalDisplay
	effectiveDS := e.state.DisplaySleep
	effectiveLock := e.state.LockOnLidClose
	if len(activeSources) > 0 {
		effectiveDS = mergeDisplaySleep(activeSources, e.state.DisplaySleep)
		effectiveLock = mergeLockOnLidClose(activeSources, e.state.LockOnLidClose)
	}
	return e.buildStatusReportLocked(demandAwake, false, nil, false, false, hasExternalDisplay, e.lastSleepDisabled, effectiveDS, effectiveLock)
}

func (e *Engine) reconcileWithSnapshotLocked(ctx context.Context, sampledSnap SystemSnapshot, seq uint64, useSampled bool) (StatusReport, *pendingLockTask, error) {
	if e.writesSuspended {
		return e.buildSuspendedStatusReportLocked(), nil, nil
	}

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

	// 2. Active sources & demand evaluation (spec section 4.1.1 & 4.1.2).
	policyActive, activeSources := e.activeSourcesLocked(now)
	hasActiveLeases := len(e.leases) > 0
	demandAwake := policyActive || hasActiveLeases
	effectiveOn := mergeOnPolicy(activeSources, e.state.On)

	// 3. Apply sampled snapshot if fresh (discard out-of-order stale snapshots).
	if useSampled && seq >= e.lastAppliedProbeSeq {
		e.lastAppliedProbeSeq = seq
		e.lastSnapshot = sampledSnap
	}
	snap := e.lastSnapshot

	// External display fail-safe normalization (spec section 4.1 & 4.5.5).
	hasExternalDisplay := snap.ExternalDisplay != nil && *snap.ExternalDisplay

	// 4. Guardrail evaluation (spec section 4.2).
	// Thermal guardrail is evaluated first (highest runtime safety priority) and is global across
	// persistent policy and run leases. Triggering disables persistent policy & latches until explicit enable.
	var (
		powerPass       = true
		guardrailReason *Reason
	)
	thermalPass, thermalReason := e.evalThermalGuardrailLocked(now, snap, demandAwake)
	if !thermalPass {
		guardrailReason = thermalReason
		e.lowBatteryPaused = false
		// Recompute active sources in case thermal trigger just turned off persistent policy.
		policyActive, activeSources = e.activeSourcesLocked(now)
		demandAwake = policyActive || hasActiveLeases
	} else if demandAwake {
		powerPass, guardrailReason = e.evalPowerAndBatteryGuardrailLocked(snap, effectiveOn)
	} else {
		e.lowBatteryPaused = false
	}
	guardrailsPass := powerPass && thermalPass

	// 5. Want awake & merged lid policies (spec section 4.1.2 & 4.1.3).
	wantAwake := demandAwake && guardrailsPass
	e.lastWantAwake = wantAwake

	var (
		effectiveDisplaySleep   int
		effectiveLockOnLidClose bool
	)
	if wantAwake {
		qual := qualifyingSources(activeSources, snap.PowerSource)
		effectiveDisplaySleep = mergeDisplaySleep(qual, e.state.DisplaySleep)
		effectiveLockOnLidClose = mergeLockOnLidClose(qual, e.state.LockOnLidClose)
	} else if len(activeSources) > 0 {
		effectiveDisplaySleep = mergeDisplaySleep(activeSources, e.state.DisplaySleep)
		effectiveLockOnLidClose = mergeLockOnLidClose(activeSources, e.state.LockOnLidClose)
	} else {
		effectiveDisplaySleep = e.state.DisplaySleep
		effectiveLockOnLidClose = e.state.LockOnLidClose
	}
	e.lastEffectiveDisplaySleep = effectiveDisplaySleep
	e.lastEffectiveLockOnLidClose = effectiveLockOnLidClose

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
	var edgeTriggered, externalUnplugTriggered bool
	if useSampled && seq == e.lastAppliedProbeSeq {
		edgeTriggered, externalUnplugTriggered = e.advanceLidStateLocked(now, snap.LidState, hasExternalDisplay)
	}
	lidCloseSettled := e.lidPhase == lidPhaseClosedSettled

	// 8. Declarative display sleep override & drift healing (spec section 4.5.3 & 4.3).
	// Never blocks or revokes disablesleep 1/0.
	wantDisplaySleepOverride := wantAwake && lidCloseSettled && !hasExternalDisplay && effectiveDisplaySleep > 0
	e.reconcileDisplaySleepLocked(ctx, wantDisplaySleepOverride, effectiveDisplaySleep)

	// 9. Edge-triggered screen lock evaluation (spec section 4.5.2, 4.5.4, 4.5.5).
	var pendingLock *pendingLockTask
	if wantAwake && effectiveLockOnLidClose {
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
			} else if !e.lockInFlight && !e.writesSuspended {
				e.lockInFlight = true
				lockCtx, lockCancel := context.WithCancel(e.bgCtx)
				e.lockCancel = lockCancel
				e.inFlightLockWG.Add(1)
				pendingLock = &pendingLockTask{
					triggeredAt: now,
					ctx:         lockCtx,
					cancel:      lockCancel,
				}
			}
		}
	}

	// 10. Trigger async screen lock policy refresh outside e.mu when cache is stale.
	if e.policyProbe != nil && pendingLock == nil {
		e.maybeStartPolicyRefreshLocked(now)
	}

	// Notify daemon whether fallback 1.5s lid polling is needed.
	e.notifyLidPollLocked()

	// 11. Build StatusReport.
	report := e.buildStatusReportLocked(demandAwake, guardrailsPass, guardrailReason, wantAwake, wantDisplaySleepOverride, hasExternalDisplay, actualSleepDisabled, effectiveDisplaySleep, effectiveLockOnLidClose)
	return report, pendingLock, actionErr
}

func (e *Engine) advanceLidStateLocked(now time.Time, observed LidState, hasExternalDisplay bool) (edgeTriggered bool, externalUnplugTriggered bool) {
	prevExternal := e.lastExternalDisplay
	defer func() {
		e.lastExternalDisplay = hasExternalDisplay
	}()

	switch observed {
	case LidUnknown:
		// Probe failure: preserve previous logical lid state, but record continuity loss,
		// consume any elapsed debounce deadline once (no 1ms spin), and stash any external
		// display unplug while stably closed so it is not lost when ioreg recovers.
		if e.lidPhase == lidPhaseOpen {
			e.lidProbeInterrupted = true
		}
		if e.lidPhase == lidPhaseClosingDebounce && e.debounceDeadline != nil && !now.Before(*e.debounceDeadline) {
			if !e.debounceTimerFired {
				e.debounceTimerFired = true
				e.notifyLidDebounceLocked()
			}
		}
		if e.lidPhase == lidPhaseClosedSettled {
			if hasExternalDisplay {
				e.pendingExternalUnplug = false
			} else if prevExternal {
				e.pendingExternalUnplug = true
			}
		}
		return false, false

	case LidOpen:
		e.lidProbeInterrupted = false
		e.pendingExternalUnplug = false
		e.debounceTimerFired = false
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
			e.lidProbeInterrupted = false
			e.debounceDeadline = nil
			e.debounceTimerFired = false
			e.pendingExternalUnplug = false
			return false, false

		case lidPhaseOpen:
			if e.lidProbeInterrupted {
				// Probe outage interrupted open -> unknown -> closed: settle to align display sleep
				// without treating it as a valid lid-close lock edge (spec section 4.5.2).
				e.lidPhase = lidPhaseClosedSettled
				e.lidProbeInterrupted = false
				e.debounceDeadline = nil
				e.debounceTimerFired = false
				e.pendingExternalUnplug = false
				return false, false
			}
			if e.lidCloseDebounce <= 0 {
				e.lidPhase = lidPhaseClosedSettled
				e.debounceDeadline = nil
				e.debounceTimerFired = false
				e.pendingExternalUnplug = false
				return true, false
			}
			deadline := now.Add(e.lidCloseDebounce)
			e.lidPhase = lidPhaseClosingDebounce
			e.debounceDeadline = &deadline
			e.debounceTimerFired = false
			e.pendingExternalUnplug = false
			e.notifyLidDebounceLocked()
			return false, false

		case lidPhaseClosingDebounce:
			if e.debounceDeadline != nil && !now.Before(*e.debounceDeadline) {
				e.lidPhase = lidPhaseClosedSettled
				e.lidProbeInterrupted = false
				e.debounceDeadline = nil
				e.debounceTimerFired = false
				e.pendingExternalUnplug = false
				e.notifyLidDebounceLocked()
				return true, false
			}
			return false, false

		case lidPhaseClosedSettled:
			e.lidProbeInterrupted = false
			if hasExternalDisplay {
				e.pendingExternalUnplug = false
				return false, false
			}
			if prevExternal || e.pendingExternalUnplug {
				// External display unplugged while lid is already closed (spec section 4.5.5).
				e.pendingExternalUnplug = false
				return false, true
			}
			return false, false
		}
	}
	return false, false
}

func (e *Engine) reconcileDisplaySleepLocked(ctx context.Context, wantOverride bool, targetMinutes int) {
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
		// Never apply an override if baseline load from daemon.json has not succeeded yet.
		if e.overrideStore != nil && !e.overrideLoaded {
			e.displayLastErr = fmt.Errorf("load display override baseline: %w", e.overrideLoadErr)
			e.displayManaged = false
			return
		}

		target := targetMinutes
		if !e.displayOverrideActive || e.displayRestoredPendingClear {
			// Capture a restorable pre-override baseline AND persist it BEFORE calling pmset displaysleep (spec section 4.5.3).
			var (
				pre     *DisplaySleepProfile
				profErr error
			)
			if prof, err := e.display.GetDisplaySleepProfile(ctx); err == nil {
				p := prof
				pre = &p
			} else {
				profErr = err
				e.logf("warning: GetDisplaySleepProfile failed before override: %v", err)
				if e.originalDisplaySleep != nil {
					p := *e.originalDisplaySleep
					pre = &p
				} else if getErr == nil {
					pre = &DisplaySleepProfile{AC: actualMinutes, Battery: actualMinutes}
				}
			}
			if pre == nil {
				if profErr != nil {
					e.displayLastErr = fmt.Errorf("capture restorable displaysleep snapshot failed: %w", profErr)
				} else if getErr != nil {
					e.displayLastErr = fmt.Errorf("capture restorable displaysleep snapshot failed: %w", getErr)
				} else {
					e.displayLastErr = errors.New("capture restorable displaysleep snapshot failed: no baseline available")
				}
				e.displayManaged = false
				return
			}
			if e.overrideStore != nil {
				if err := e.overrideStore.SaveDisplayOverride(true, pre); err != nil {
					e.logf("warning: failed to persist display_sleep_override_active=true: %v", err)
					e.displayLastErr = fmt.Errorf("persist display override baseline: %w", err)
					e.displayManaged = false
					return
				}
			}
			e.preOverrideDisplaySleep = cloneDisplayProfile(pre)
			e.displayOverrideActive = true
			e.displayRestoredPendingClear = false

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
		if e.preOverrideDisplaySleep == nil && e.originalDisplaySleep == nil {
			e.displayLastErr = errors.New("display sleep override active without restorable snapshot")
			e.displayManaged = false
			return
		}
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

	// wantOverride == false: retry pending flag clear or restore if override is active.
	if e.displayRestoredPendingClear {
		if e.overrideStore != nil {
			if err := e.overrideStore.SaveDisplayOverride(false, nil); err != nil {
				e.logf("warning: retry clear display_sleep_override_active failed: %v", err)
				e.displayLastErr = fmt.Errorf("clear display override flag: %w", err)
				return
			}
		}
		e.displayOverrideActive = false
		e.displayRestoredPendingClear = false
		e.displayManaged = false
		e.displayAppliedMinutes = 0
		e.displayDriftDetected = false
		e.displayLastErr = nil
		e.preOverrideDisplaySleep = nil
		return
	}

	if e.displayOverrideActive || e.displayManaged {
		restoreProfile := e.preOverrideDisplaySleep
		if restoreProfile == nil {
			restoreProfile = e.originalDisplaySleep
		}
		if restoreProfile == nil {
			// Never silently drop the override flag when no restorable snapshot exists.
			e.displayLastErr = errors.New("display sleep override active without restorable snapshot")
			e.displayManaged = false
			return
		}
		if err := e.display.RestoreDisplaySleepProfile(ctx, *restoreProfile); err != nil {
			// Keep display_sleep_override_active=true to retry on next reconcile (spec section 4.5.6).
			e.displayLastErr = err
			e.logf("warning: RestoreDisplaySleepProfile(%+v) failed: %v", *restoreProfile, err)
			return
		}
		e.displayManaged = false
		e.displayAppliedMinutes = 0
		e.displayDriftDetected = false
		// Refresh actual displaysleep after restoration.
		if restoredMinutes, err := e.display.GetDisplaySleep(ctx); err == nil {
			v := restoredMinutes
			e.lastDisplaySleepMinutes = &v
		}
		if e.overrideStore != nil {
			if err := e.overrideStore.SaveDisplayOverride(false, nil); err != nil {
				e.logf("warning: failed to clear display_sleep_override_active: %v", err)
				// Keep displayOverrideActive=true & mark clear pending so next reconcile retries.
				e.displayRestoredPendingClear = true
				e.displayLastErr = fmt.Errorf("clear display override flag: %w", err)
				return
			}
		}
		e.displayOverrideActive = false
		e.displayRestoredPendingClear = false
		e.displayLastErr = nil
		e.preOverrideDisplaySleep = nil
		return
	}

	e.displayDriftDetected = false
	e.displayLastErr = nil
}

// maybeStartPolicyRefreshLocked schedules a single-flight background refresh of sysadminctl
// outside e.mu when the cached policy is missing or past TTL.
func (e *Engine) maybeStartPolicyRefreshLocked(now time.Time) <-chan struct{} {
	if e.policyProbe == nil || e.writesSuspended {
		return nil
	}
	if e.policyRefreshInFlight {
		return e.policyRefreshDone
	}
	if e.screenLockPolicyValid && e.policyTTL > 0 && now.Sub(e.screenLockPolicyAt) < e.policyTTL {
		return nil
	}
	if e.bgCtx.Err() != nil {
		return nil
	}

	e.policyRefreshInFlight = true
	done := make(chan struct{})
	e.policyRefreshDone = done

	policyProbe := e.policyProbe
	consoleUser := e.consoleUser
	timeout := e.policyProbeTimeout
	if timeout <= 0 {
		timeout = DefaultPolicyProbeTimeout
	}

	e.bgProbeWG.Add(1)
	go func() {
		defer e.bgProbeWG.Done()
		defer close(done)

		probeCtx, cancel := context.WithTimeout(e.bgCtx, timeout)
		defer cancel()

		var uidPtr *int
		if consoleUser != nil {
			if uid, loggedIn, err := consoleUser.ActiveConsoleUID(probeCtx); err == nil && loggedIn && uid > 0 {
				u := uid
				uidPtr = &u
			}
		}

		policy := ScreenLockPolicy{Mode: ScreenLockUnknown, DelaySeconds: 0}
		if p, err := policyProbe.GetScreenLockPolicy(probeCtx, uidPtr); err == nil && probeCtx.Err() == nil && p.Mode != "" {
			policy = p
		}

		fetchedAt := e.clock.Now().UTC()
		e.mu.Lock()
		e.lastScreenLockPolicy = policy
		e.screenLockPolicyAt = fetchedAt
		e.screenLockPolicyValid = true
		e.policyRefreshInFlight = false
		e.mu.Unlock()
	}()
	return done
}

func (e *Engine) finishPendingLock(report StatusReport, pending *pendingLockTask, reconcileErr error) (StatusReport, error) {
	if pending == nil {
		return report, reconcileErr
	}
	defer e.inFlightLockWG.Done()
	defer pending.cancel()

	res := e.executeLockAction(pending.ctx, pending.triggeredAt)

	e.mu.Lock()
	defer e.mu.Unlock()

	e.lockInFlight = false
	e.lockCancel = nil
	if pending.ctx.Err() != nil && e.writesSuspended {
		return report, reconcileErr
	}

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
		e.screenLockPolicyAt = e.clock.Now().UTC()
		e.screenLockPolicyValid = true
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
		uid        int
		haveUID    bool
		consoleErr error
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

	if lockCtx.Err() != nil {
		msg := fmt.Sprintf("锁屏操作已取消或超时 (%v)", lockCtx.Err())
		return lockActionResult{
			triggeredAt: triggeredAt,
			attempted:   false,
			outcome:     LockOutcomeFailed,
			lastErr:     &msg,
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

	if ctx.Err() != nil {
		// Parent context cancelled (e.g. daemon shutdown/uninstall): do not run fallback pmset displaysleepnow.
		msg := fmt.Sprintf("SACLockScreenImmediate 失败 (%v); 上下文已取消", primaryErr)
		return lockActionResult{
			triggeredAt: triggeredAt,
			attempted:   true,
			outcome:     LockOutcomeFailed,
			lastErr:     &msg,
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
	// Any probe error or timeout MUST degrade to ScreenLockUnknown (fallback-display-only + warning).
	policy := ScreenLockPolicy{Mode: ScreenLockUnknown, DelaySeconds: 0}
	if e.policyProbe != nil {
		var uidPtr *int
		if haveUID {
			u := uid
			uidPtr = &u
		}
		if p, err := e.policyProbe.GetScreenLockPolicy(fbCtx, uidPtr); err == nil && fbCtx.Err() == nil && p.Mode != "" {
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
	effectiveDisplaySleep int,
	effectiveLockOnLidClose bool,
) StatusReport {
	effectiveAwake := wantAwake && actualSleepDisabled && e.lastDriftErr == nil

	var reason *Reason
	switch {
	case e.thermalLocked:
		r := ReasonThermal
		reason = &r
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
	case effectiveDisplaySleep == 0:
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
	case !effectiveLockOnLidClose:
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
	pressure := e.lastSnapshot.ThermalPressure
	if pressure == "" {
		pressure = ThermalUnknown
	}

	thermalMode := e.state.ThermalGuardrail.Normalized()
	thermalEnabled := thermalMode.IsEnabled()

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
				TargetMinutes: effectiveDisplaySleep,
				State:         dispState,
				DriftDetected: e.displayDriftDetected,
				LastError:     dispErrStr,
			},
			LockOnLidClose: e.effectiveLockStatusLocked(lockState),
		},
		Desired: DesiredStatus{
			Enabled:          e.state.Enabled,
			On:               e.state.On,
			MinBattery:       e.state.MinBattery,
			ResumeBattery:    ResumeBattery(e.state.MinBattery),
			DisplaySleep:     e.state.DisplaySleep,
			LockOnLidClose:   e.state.LockOnLidClose,
			ThermalGuardrail: thermalMode,
			ExpiresAt:        expCopy,
			ActiveLeases:     activeLeases,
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
			ThermalPressure:      pressure,
		},
		Guardrails: GuardrailsStatus{
			LowBatteryPaused: e.lowBatteryPaused,
			Thermal: ThermalGuardrailState{
				Supported: true,
				Enabled:   thermalEnabled,
				Active:    e.thermalLocked,
				Pressure:  pressure,
				Note:      FormatThermalGuardrailNote(true, thermalEnabled, e.thermalLocked, pressure, e.thermalTrippedPressure),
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

func (e *Engine) evalPowerAndBatteryGuardrailLocked(snap SystemSnapshot, effectiveOn OnPolicy) (bool, *Reason) {
	// Whenever plugged into AC, clear low_battery_paused (spec section 4.2.2).
	if snap.PowerSource == PowerAC {
		e.lowBatteryPaused = false
		return true, nil
	}

	switch effectiveOn {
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

// evalThermalGuardrail reports whether the snapshot's thermal pressure alone is below Trapping
// (true for nominal/moderate/heavy/unknown; false for trapping/sleeping) (spec section 4.2.5).
func evalThermalGuardrail(snap SystemSnapshot) bool {
	return !snap.ThermalPressure.TriggersThermalShutdown()
}

// evalThermalGuardrailForMode evaluates thermal guardrail pass/fail respecting thermal_guardrail mode.
// When mode is "off", it always passes with no warnings or blocking.
func evalThermalGuardrailForMode(mode ThermalGuardrailMode, snap SystemSnapshot) bool {
	if mode.IsOff() {
		return true
	}
	return evalThermalGuardrail(snap)
}

// evalThermalGuardrailLocked enforces the latching, non-auto-recovering global thermal guardrail when
// thermal_guardrail=on (triggering only at trapping/sleeping; heavy and below are silent no-ops),
// and completely skips warnings, locking, and blocking at all levels when thermal_guardrail=off (spec section 4.2.5).
func (e *Engine) evalThermalGuardrailLocked(now time.Time, snap SystemSnapshot, demandAwake bool) (bool, *Reason) {
	if e.state.ThermalGuardrail.IsOff() {
		return true, nil
	}

	if !e.thermalLocked && demandAwake && !evalThermalGuardrail(snap) {
		e.thermalLocked = true
		t := now
		e.thermalTrippedAt = &t
		e.thermalTrippedPressure = snap.ThermalPressure
		e.lastExpiredAt = nil
		e.driftDetected = false
		e.lastDriftErr = nil
		e.logf("warning: thermal guardrail triggered at pressure=%s; disabling keep-awake and locking until explicit enable", snap.ThermalPressure)
	}
	if e.thermalLocked {
		if e.state.Enabled || e.state.ExpiresAt != nil {
			e.state.Enabled = false
			e.state.ExpiresAt = nil
			e.state.UpdatedAt = now
			if e.store != nil && e.stateLoaded {
				if err := e.store.Save(e.state); err != nil {
					e.logf("warning: failed to persist thermal-locked state: %v", err)
				}
			}
			e.notifyExpiresLocked()
		}
		r := ReasonThermal
		return false, &r
	}
	return true, nil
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
		cp.Policy = l.Policy.Clone()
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
