package core

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakePower struct {
	mu            sync.Mutex
	sleepDisabled bool
	getErr        error
	setErr        error
	setCalls      []bool
}

func (f *fakePower) GetSleepDisabled(_ context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sleepDisabled, f.getErr
}

func (f *fakePower) SetSleepDisabled(_ context.Context, disabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setCalls = append(f.setCalls, disabled)
	if f.setErr != nil {
		return f.setErr
	}
	f.sleepDisabled = disabled
	return nil
}

func (f *fakePower) setExternal(disabled bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sleepDisabled = disabled
}

type fakeProbe struct {
	mu   sync.Mutex
	snap SystemSnapshot
	err  error
}

func (f *fakeProbe) Snapshot(_ context.Context) (SystemSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap, f.err
}

func (f *fakeProbe) set(snap SystemSnapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap = snap
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

func (f *fakeClock) After(d time.Duration) <-chan time.Time {
	return time.After(d)
}

type fakeStore struct {
	mu          sync.Mutex
	state       PersistedState
	hasState    bool
	unavailable bool
	saveCount   int
}

func (f *fakeStore) Load() (PersistedState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unavailable {
		return DefaultState(time.Now()), ErrHomeUnavailable
	}
	if !f.hasState {
		return DefaultState(time.Now()), nil
	}
	return f.state, nil
}

func (f *fakeStore) Save(st PersistedState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unavailable {
		return ErrHomeUnavailable
	}
	f.state = st
	f.hasState = true
	f.saveCount++
	return nil
}

func TestReconcileMatrix(t *testing.T) {
	baseTime := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	future := baseTime.Add(time.Hour)
	past := baseTime.Add(-time.Minute)

	tests := []struct {
		name           string
		enabled        bool
		on             OnPolicy
		expiresAt      *time.Time
		leases         int
		power          PowerSource
		battery        int
		lid            LidState
		wantAwake      bool
		wantWillSleep  bool
		wantReason     *Reason
	}{
		{
			name:          "disabled_ac_no_lease",
			enabled:       false,
			on:            OnAC,
			power:         PowerAC,
			battery:       90,
			lid:           LidOpen,
			wantAwake:     false,
			wantWillSleep: true,
		},
		{
			name:          "enabled_ac_on_ac_lid_open",
			enabled:       true,
			on:            OnAC,
			power:         PowerAC,
			battery:       90,
			lid:           LidOpen,
			wantAwake:     true,
			wantWillSleep: false,
		},
		{
			name:          "enabled_ac_on_ac_lid_closed",
			enabled:       true,
			on:            OnAC,
			power:         PowerAC,
			battery:       90,
			lid:           LidClosed,
			wantAwake:     true,
			wantWillSleep: false,
		},
		{
			name:          "enabled_ac_on_battery_blocked",
			enabled:       true,
			on:            OnAC,
			power:         PowerBattery,
			battery:       80,
			lid:           LidOpen,
			wantAwake:     false,
			wantWillSleep: true,
			wantReason:    ptrReason(ReasonOnBattery),
		},
		{
			name:          "enabled_ac_power_unknown_blocked",
			enabled:       true,
			on:            OnAC,
			power:         PowerUnknown,
			battery:       80,
			lid:           LidOpen,
			wantAwake:     false,
			wantWillSleep: true,
			wantReason:    ptrReason(ReasonOnBattery),
		},
		{
			name:          "enabled_battery_on_battery_ok",
			enabled:       true,
			on:            OnBattery,
			power:         PowerBattery,
			battery:       50,
			lid:           LidClosed,
			wantAwake:     true,
			wantWillSleep: false,
		},
		{
			name:          "enabled_battery_on_ac_ok",
			enabled:       true,
			on:            OnBattery,
			power:         PowerAC,
			battery:       10,
			lid:           LidClosed,
			wantAwake:     true,
			wantWillSleep: false,
		},
		{
			name:          "enabled_with_unexpired_for",
			enabled:       true,
			on:            OnAC,
			expiresAt:     &future,
			power:         PowerAC,
			battery:       80,
			lid:           LidOpen,
			wantAwake:     true,
			wantWillSleep: false,
		},
		{
			name:          "enabled_with_expired_for",
			enabled:       true,
			on:            OnAC,
			expiresAt:     &past,
			power:         PowerAC,
			battery:       80,
			lid:           LidOpen,
			wantAwake:     false,
			wantWillSleep: true,
			wantReason:    ptrReason(ReasonExpired),
		},
		{
			name:          "disabled_with_single_lease_ac",
			enabled:       false,
			on:            OnAC,
			leases:        1,
			power:         PowerAC,
			battery:       80,
			lid:           LidOpen,
			wantAwake:     true,
			wantWillSleep: false,
		},
		{
			name:          "disabled_with_multi_leases_on_battery_blocked",
			enabled:       false,
			on:            OnAC,
			leases:        2,
			power:         PowerBattery,
			battery:       80,
			lid:           LidOpen,
			wantAwake:     false,
			wantWillSleep: true,
			wantReason:    ptrReason(ReasonOnBattery),
		},
		{
			name:          "expired_policy_but_active_lease_keeps_awake",
			enabled:       true,
			on:            OnAC,
			expiresAt:     &past,
			leases:        1,
			power:         PowerAC,
			battery:       80,
			lid:           LidOpen,
			wantAwake:     true,
			wantWillSleep: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clk := &fakeClock{now: baseTime}
			pwr := &fakePower{}
			prb := &fakeProbe{snap: SystemSnapshot{
				PowerSource:     tc.power,
				BatteryPercent:  tc.battery,
				LidState:        tc.lid,
				ThermalPressure: ThermalNominal,
			}}
			st := &fakeStore{
				hasState: true,
				state: PersistedState{
					SchemaVersion: SchemaVersion,
					Enabled:       tc.enabled,
					On:            tc.on,
					MinBattery:    DefaultMinBattery,
					ExpiresAt:     tc.expiresAt,
					UpdatedAt:     baseTime,
				},
			}
			eng := NewEngine(pwr, prb, clk, st, nil)
			if _, err := eng.Init(context.Background()); err != nil {
				t.Fatalf("Init error: %v", err)
			}
			for i := 0; i < tc.leases; i++ {
				if _, err := eng.AcquireLease(context.Background(), 1000+i, "sleep 10", false); err != nil {
					t.Fatalf("AcquireLease error: %v", err)
				}
			}

			rep, err := eng.Reconcile(context.Background())
			if err != nil {
				t.Fatalf("Reconcile error: %v", err)
			}
			if rep.Effective.Awake != tc.wantAwake {
				t.Fatalf("Effective.Awake = %v, want %v", rep.Effective.Awake, tc.wantAwake)
			}
			if rep.WillSleepOnLidClose != tc.wantWillSleep {
				t.Fatalf("WillSleepOnLidClose = %v, want %v", rep.WillSleepOnLidClose, tc.wantWillSleep)
			}
			if tc.wantReason == nil && rep.Effective.Reason != nil {
				t.Fatalf("Effective.Reason = %v, want nil", *rep.Effective.Reason)
			}
			if tc.wantReason != nil {
				if rep.Effective.Reason == nil || *rep.Effective.Reason != *tc.wantReason {
					t.Fatalf("Effective.Reason = %v, want %v", rep.Effective.Reason, *tc.wantReason)
				}
			}
			if rep.Actual.LidState != tc.lid {
				t.Fatalf("Actual.LidState = %v, want %v", rep.Actual.LidState, tc.lid)
			}
		})
	}
}

func TestLowBatteryHysteresis(t *testing.T) {
	ctx := context.Background()
	clk := &fakeClock{now: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)}
	pwr := &fakePower{}
	prb := &fakeProbe{snap: SystemSnapshot{PowerSource: PowerBattery, BatteryPercent: 21, LidState: LidOpen}}
	st := &fakeStore{}
	eng := NewEngine(pwr, prb, clk, st, nil)
	_, _ = eng.Init(ctx)

	if _, err := eng.Enable(ctx, OnBattery, nil); err != nil {
		t.Fatalf("Enable error: %v", err)
	}

	// Default 20% stop / 25% resume: 21 -> 20 -> 19 (stop) -> 20 (still stopped) -> 24 (still stopped) -> 25 (resume).
	seq := []struct {
		pct        int
		wantAwake  bool
		wantPaused bool
	}{
		{21, true, false},
		{20, true, false},
		{19, false, true},
		{20, false, true},
		{24, false, true},
		{25, true, false},
	}

	for _, step := range seq {
		prb.set(SystemSnapshot{PowerSource: PowerBattery, BatteryPercent: step.pct, LidState: LidOpen})
		rep, err := eng.Reconcile(ctx)
		if err != nil {
			t.Fatalf("pct=%d Reconcile error: %v", step.pct, err)
		}
		if rep.Effective.Awake != step.wantAwake {
			t.Fatalf("pct=%d Awake=%v, want %v", step.pct, rep.Effective.Awake, step.wantAwake)
		}
		if rep.Guardrails.LowBatteryPaused != step.wantPaused {
			t.Fatalf("pct=%d LowBatteryPaused=%v, want %v", step.pct, rep.Guardrails.LowBatteryPaused, step.wantPaused)
		}
		if step.wantPaused && (rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonLowBattery) {
			t.Fatalf("pct=%d expected low-battery reason, got %v", step.pct, rep.Effective.Reason)
		}
	}

	// Custom min_battery = 95 => resume capped at 100%.
	cfg, err := eng.ConfigSetMinBattery(ctx, 95)
	if err != nil {
		t.Fatalf("ConfigSetMinBattery(95) error: %v", err)
	}
	if cfg.ResumeBattery != 100 {
		t.Fatalf("ResumeBattery = %d, want 100", cfg.ResumeBattery)
	}

	prb.set(SystemSnapshot{PowerSource: PowerBattery, BatteryPercent: 94, LidState: LidOpen})
	rep, _ := eng.Reconcile(ctx)
	if rep.Effective.Awake || !rep.Guardrails.LowBatteryPaused {
		t.Fatalf("expected pause at 94%% with min-battery 95")
	}

	prb.set(SystemSnapshot{PowerSource: PowerBattery, BatteryPercent: 99, LidState: LidOpen})
	rep, _ = eng.Reconcile(ctx)
	if rep.Effective.Awake || !rep.Guardrails.LowBatteryPaused {
		t.Fatalf("expected still paused at 99%% before reaching 100%%")
	}

	// Plugging in AC immediately clears low-battery pause even at low %!
	prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 15, LidState: LidOpen})
	rep, _ = eng.Reconcile(ctx)
	if !rep.Effective.Awake || rep.Guardrails.LowBatteryPaused {
		t.Fatalf("expected AC power to immediately clear low_battery_paused and resume awake")
	}
}

func TestDriftDetectionAndSelfHealing(t *testing.T) {
	ctx := context.Background()
	clk := &fakeClock{now: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)}
	pwr := &fakePower{}
	prb := &fakeProbe{snap: SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 100, LidState: LidOpen}}
	st := &fakeStore{}
	eng := NewEngine(pwr, prb, clk, st, nil)
	_, _ = eng.Init(ctx)

	// Initial enable should NOT flag drift.
	rep, err := eng.Enable(ctx, OnAC, nil)
	if err != nil {
		t.Fatalf("Enable error: %v", err)
	}
	if rep.Effective.DriftDetected || !rep.Effective.Awake {
		t.Fatalf("initial enable should be awake without drift, got %+v", rep.Effective)
	}

	// Simulate external pmset reset (SleepDisabled flipped back to false).
	pwr.setExternal(false)
	clk.Advance(30 * time.Second)
	rep, err = eng.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile error: %v", err)
	}
	if !rep.Effective.DriftDetected || rep.Effective.LastDriftAt == nil {
		t.Fatalf("expected drift_detected=true and last_drift_at set")
	}
	if rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonConfigDrift {
		t.Fatalf("expected reason config-drift, got %v", rep.Effective.Reason)
	}
	if !rep.Effective.Awake || !rep.Actual.SleepDisabled {
		t.Fatalf("expected drift to self-heal SleepDisabled back to true")
	}

	// Simulate external drift where re-apply fails.
	pwr.setExternal(false)
	pwr.setErr = errors.New("pmset permission denied")
	rep, err = eng.Reconcile(ctx)
	if err == nil {
		t.Fatalf("expected error when SetSleepDisabled fails")
	}
	if rep.Effective.Awake || !rep.WillSleepOnLidClose {
		t.Fatalf("expected Effective.Awake=false when self-heal fails")
	}
	if rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonConfigDrift {
		t.Fatalf("expected reason=config-drift when self-heal fails")
	}

	// Explicit disable clears drift state once pmset recovers.
	pwr.setErr = nil
	rep, err = eng.Disable(ctx)
	if err != nil {
		t.Fatalf("Disable error: %v", err)
	}
	if rep.Effective.DriftDetected || rep.Effective.Reason != nil {
		t.Fatalf("expected disable to clear drift state, got %+v", rep.Effective)
	}
}

func TestRunLeaseDoesNotMutatePersistentEnableState(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	t.Run("enable_without_for", func(t *testing.T) {
		clk := &fakeClock{now: base}
		pwr := &fakePower{}
		prb := &fakeProbe{snap: SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidOpen}}
		st := &fakeStore{}
		eng := NewEngine(pwr, prb, clk, st, nil)
		_, _ = eng.Init(ctx)

		if _, err := eng.Enable(ctx, OnAC, nil); err != nil {
			t.Fatalf("Enable: %v", err)
		}
		savesBefore := st.saveCount
		snapshotBefore := st.state

		l1, err := eng.AcquireLease(ctx, 111, "make -j8", false)
		if err != nil {
			t.Fatalf("AcquireLease 1: %v", err)
		}
		l2, err := eng.AcquireLease(ctx, 222, "rsync", true)
		if err != nil {
			t.Fatalf("AcquireLease 2: %v", err)
		}

		// Release both leases.
		_, _ = eng.ReleaseLease(ctx, l1.LeaseID)
		rep, _ := eng.ReleaseLease(ctx, l2.LeaseID)

		if st.saveCount != savesBefore {
			t.Fatalf("run leases must NOT write state.json: saves before=%d after=%d", savesBefore, st.saveCount)
		}
		if st.state != snapshotBefore {
			t.Fatalf("persisted state mutated: got %+v, want %+v", st.state, snapshotBefore)
		}
		if !rep.Effective.Awake || !rep.Desired.Enabled || len(rep.Desired.ActiveLeases) != 0 {
			t.Fatalf("persistent enable must remain active after leases end: %+v", rep)
		}
	})

	t.Run("enable_with_for", func(t *testing.T) {
		clk := &fakeClock{now: base}
		pwr := &fakePower{}
		prb := &fakeProbe{snap: SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidOpen}}
		st := &fakeStore{}
		eng := NewEngine(pwr, prb, clk, st, nil)
		_, _ = eng.Init(ctx)

		dur := 2 * time.Hour
		if _, err := eng.Enable(ctx, OnAC, &dur); err != nil {
			t.Fatalf("Enable --for 2h: %v", err)
		}
		origExp := *st.state.ExpiresAt
		savesBefore := st.saveCount

		l, _ := eng.AcquireLease(ctx, 333, "long-task", false)
		clk.Advance(30 * time.Minute)
		rep, _ := eng.ReleaseLease(ctx, l.LeaseID)

		if st.saveCount != savesBefore {
			t.Fatalf("run lease must not persist state")
		}
		if st.state.ExpiresAt == nil || !st.state.ExpiresAt.Equal(origExp) {
			t.Fatalf("expires_at modified: got %v, want %v", st.state.ExpiresAt, origExp)
		}
		if !rep.Effective.Awake || !rep.Desired.Enabled {
			t.Fatalf("expected enable --for 2h still active at +30m")
		}

		// Advance past 2h -> should expire and persist disabled.
		clk.Advance(2 * time.Hour)
		rep, _ = eng.Reconcile(ctx)
		if rep.Effective.Awake || rep.Desired.Enabled || rep.Desired.ExpiresAt != nil {
			t.Fatalf("expected policy expired after 2h: %+v", rep)
		}
		if rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonExpired {
			t.Fatalf("expected reason expired, got %v", rep.Effective.Reason)
		}
	})
}

func TestFileVaultDeferredHomeLoad(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: base}
	pwr := &fakePower{sleepDisabled: true} // stale SleepDisabled=1 on boot
	prb := &fakeProbe{snap: SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 100, LidState: LidOpen}}
	st := &fakeStore{
		unavailable: true, // FileVault pre-login: home directory locked
		hasState:    true,
		state: PersistedState{
			SchemaVersion: SchemaVersion,
			Enabled:       true,
			On:            OnAC,
			MinBattery:    20,
			UpdatedAt:     base,
		},
	}

	eng := NewEngine(pwr, prb, clk, st, nil)
	rep, err := eng.Init(ctx)
	if err != nil {
		t.Fatalf("Init under FileVault pre-login should not error: %v", err)
	}
	if rep.Actual.StateLoaded {
		t.Fatalf("expected state_loaded=false before home is unlocked")
	}
	if rep.Effective.Awake || rep.Actual.SleepDisabled {
		t.Fatalf("expected safe default (enabled=false, SleepDisabled=0) while FileVault locked")
	}

	// Simulate user login unlocking home directory.
	st.unavailable = false
	rep, err = eng.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile after unlock error: %v", err)
	}
	if !rep.Actual.StateLoaded {
		t.Fatalf("expected state_loaded=true after home becomes available")
	}
	if !rep.Effective.Awake || !rep.Actual.SleepDisabled || !rep.Desired.Enabled {
		t.Fatalf("expected persisted enabled=true policy to load and reconcile pmset on unlock: %+v", rep)
	}
}

func ptrReason(r Reason) *Reason {
	return &r
}
