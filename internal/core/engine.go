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

// Engine implements the pure Go lid-awake state machine, guardrail evaluator,
// lease manager, and reconciliation loop described in spec section 4.
type Engine struct {
	mu     sync.Mutex
	power  PowerController
	probe  SystemProbe
	clock  Clock
	store  StateStore
	logger *log.Logger

	state       PersistedState
	stateLoaded bool

	leases   map[string]*Lease
	leaseSeq uint64

	lowBatteryPaused   bool
	lastEffectiveAwake bool
	driftDetected      bool
	lastDriftAt        *time.Time
	lastDriftErr       error
	lastExpiredAt      *time.Time

	lastSnapshot      SystemSnapshot
	lastSleepDisabled bool

	onExpiresChange func(*time.Time)
}

// NewEngine creates an Engine with injected dependencies.
func NewEngine(power PowerController, probe SystemProbe, clock Clock, store StateStore, logger *log.Logger) *Engine {
	now := clock.Now().UTC()
	return &Engine{
		power:  power,
		probe:  probe,
		clock:  clock,
		store:  store,
		logger: logger,
		state:  DefaultState(now),
		leases: make(map[string]*Lease),
		lastSnapshot: SystemSnapshot{
			PowerSource:     PowerUnknown,
			LidState:        LidUnknown,
			ThermalPressure: ThermalNominal,
		},
	}
}

// SetOnExpiresChange registers a callback invoked whenever ExpiresAt changes,
// so the daemon can re-arm its expiration timer.
func (e *Engine) SetOnExpiresChange(fn func(*time.Time)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.onExpiresChange = fn
}

func (e *Engine) logf(format string, args ...any) {
	if e.logger != nil {
		e.logger.Printf(format, args...)
	}
}

// Init loads persisted state if available (handling FileVault pre-login gracefully)
// and runs the initial Reconcile.
func (e *Engine) Init(ctx context.Context) (StatusReport, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.tryLoadStateLocked()
	return e.reconcileLocked(ctx)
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
			// FileVault pre-login: keep safe default (enabled=false, on=ac) and stateLoaded=false.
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

// Enable updates the persistent policy and reconciles immediately (spec section 3.3.1).
func (e *Engine) Enable(ctx context.Context, on OnPolicy, forDuration *time.Duration) (StatusReport, error) {
	if !on.Valid() {
		return StatusReport{}, fmt.Errorf("%w: invalid --on value %q (must be ac or battery)", ErrInvalidArg, on)
	}
	if forDuration != nil && *forDuration <= 0 {
		return StatusReport{}, fmt.Errorf("%w: --for duration must be > 0", ErrInvalidArg)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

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
			return StatusReport{}, fmt.Errorf("save state: %w", err)
		}
		e.stateLoaded = true
	}

	e.state = next
	e.lastExpiredAt = nil
	e.driftDetected = false
	e.lastDriftErr = nil
	e.notifyExpiresLocked()

	return e.reconcileLocked(ctx)
}

// Disable turns off the persistent policy, clearing expires_at while preserving on and min_battery (spec section 3.3.2).
func (e *Engine) Disable(ctx context.Context) (StatusReport, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.tryLoadStateLocked()

	now := e.clock.Now().UTC()
	next := e.state
	next.SchemaVersion = SchemaVersion
	next.Enabled = false
	next.ExpiresAt = nil
	next.UpdatedAt = now

	if e.store != nil {
		if err := e.store.Save(next); err != nil {
			return StatusReport{}, fmt.Errorf("save state: %w", err)
		}
		e.stateLoaded = true
	}

	e.state = next
	e.lastExpiredAt = nil
	e.driftDetected = false
	e.lastDriftErr = nil
	e.notifyExpiresLocked()

	return e.reconcileLocked(ctx)
}

// ConfigGet returns current persisted policy configuration (spec section 3.3.3).
func (e *Engine) ConfigGet() ConfigView {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.tryLoadStateLocked()

	var exp *time.Time
	if e.state.ExpiresAt != nil {
		t := e.state.ExpiresAt.UTC()
		exp = &t
	}
	return ConfigView{
		Enabled:       e.state.Enabled,
		On:            e.state.On,
		MinBattery:    e.state.MinBattery,
		ResumeBattery: ResumeBattery(e.state.MinBattery),
		ExpiresAt:     exp,
		StateLoaded:   e.stateLoaded,
	}
}

// ConfigSetMinBattery updates only min_battery and reconciles (spec section 3.3.3).
func (e *Engine) ConfigSetMinBattery(ctx context.Context, pct int) (ConfigView, error) {
	if !ValidateMinBattery(pct) {
		return ConfigView{}, fmt.Errorf("%w: min-battery must be between %d and %d", ErrInvalidArg, MinBatteryLow, MinBatteryHigh)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	e.tryLoadStateLocked()

	now := e.clock.Now().UTC()
	next := e.state
	next.SchemaVersion = SchemaVersion
	next.MinBattery = pct
	next.UpdatedAt = now

	if e.store != nil {
		if err := e.store.Save(next); err != nil {
			return ConfigView{}, fmt.Errorf("save state: %w", err)
		}
		e.stateLoaded = true
	}

	e.state = next
	_, _ = e.reconcileLocked(ctx)

	var exp *time.Time
	if e.state.ExpiresAt != nil {
		t := e.state.ExpiresAt.UTC()
		exp = &t
	}
	return ConfigView{
		Enabled:       e.state.Enabled,
		On:            e.state.On,
		MinBattery:    e.state.MinBattery,
		ResumeBattery: ResumeBattery(e.state.MinBattery),
		ExpiresAt:     exp,
		StateLoaded:   e.stateLoaded,
	}, nil
}

// AcquireLease registers a new in-memory lease without modifying persistent policy (spec section 3.3.4, 4.1).
func (e *Engine) AcquireLease(ctx context.Context, pid int, command string, detached bool) (LeaseAcquireResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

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

	report, err := e.reconcileLocked(ctx)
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
	defer e.mu.Unlock()

	delete(e.leases, leaseID)
	return e.reconcileLocked(ctx)
}

// Reconcile evaluates the state machine against live system state and heals drift (spec section 4).
func (e *Engine) Reconcile(ctx context.Context) (StatusReport, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	// If state wasn't loaded yet (FileVault pre-login), retry loading.
	e.tryLoadStateLocked()
	return e.reconcileLocked(ctx)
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

func (e *Engine) reconcileLocked(ctx context.Context) (StatusReport, error) {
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

	// 7. Build StatusReport & effective.reason priority (spec section 4.4).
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

	report := StatusReport{
		SchemaVersion:       SchemaVersion,
		WillSleepOnLidClose: !actualSleepDisabled,
		Effective: EffectiveStatus{
			Awake:         effectiveAwake,
			Reason:        reason,
			DriftDetected: e.driftDetected,
			LastDriftAt:   driftAtCopy,
		},
		Desired: DesiredStatus{
			Enabled:       e.state.Enabled,
			On:            e.state.On,
			MinBattery:    e.state.MinBattery,
			ResumeBattery: ResumeBattery(e.state.MinBattery),
			ExpiresAt:     expCopy,
			ActiveLeases:  activeLeases,
		},
		Actual: ActualStatus{
			DaemonRunning:   true,
			StateLoaded:     e.stateLoaded,
			SleepDisabled:   actualSleepDisabled,
			PowerSource:     snap.PowerSource,
			BatteryPercent:  snap.BatteryPercent,
			LidState:        snap.LidState,
			ThermalPressure: snap.ThermalPressure,
		},
		Guardrails: GuardrailsStatus{
			LowBatteryPaused: e.lowBatteryPaused,
			Thermal: ThermalGuardrailState{
				Supported: false,
				Active:    false,
				Pressure:  snap.ThermalPressure,
				Note:      ThermalNotSupportedNote,
			},
		},
	}

	return report, actionErr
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
