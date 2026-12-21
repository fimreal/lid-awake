package core

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
)

type spyStateStore struct {
	mu        sync.Mutex
	state     PersistedState
	loadCalls int
	saveCalls int
}

func (s *spyStateStore) Load() (PersistedState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadCalls++
	return s.state, nil
}

func (s *spyStateStore) Save(st PersistedState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveCalls++
	s.state = st
	return nil
}

func (s *spyStateStore) saves() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveCalls
}

type mockLeaseTerminator struct {
	mu     sync.Mutex
	calls  []terminateCall
	signal string
	exited bool
	err    error
	onCall func()
}

type terminateCall struct {
	pid      int
	childPID *int
	ownerUID uint32
	grace    time.Duration
}

func (m *mockLeaseTerminator) TerminateLeaseProcess(_ context.Context, pid int, childPID *int, ownerUID uint32, grace time.Duration) (string, bool, error) {
	m.mu.Lock()
	var cp *int
	if childPID != nil {
		v := *childPID
		cp = &v
	}
	m.calls = append(m.calls, terminateCall{
		pid:      pid,
		childPID: cp,
		ownerUID: ownerUID,
		grace:    grace,
	})
	sig, exited, err := m.signal, m.exited, m.err
	cb := m.onCall
	m.mu.Unlock()
	if cb != nil {
		cb()
	}
	return sig, exited, err
}

func onPtr(v OnPolicy) *OnPolicy { return &v }
func intPtr(v int) *int          { return &v }
func boolPtr(v bool) *bool       { return &v }

func TestLeasePolicyInheritanceAndZeroStatePollution(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: now}
	pwr := &fakePower{}
	extFalse := false
	prb := &fakeProbe{snap: SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ExternalDisplay: &extFalse,
		ThermalPressure: ThermalNominal,
	}}
	disp := newFakeDisplay(10, 5)
	locker := &fakeLocker{}
	store := &spyStateStore{state: DefaultState(now)}
	ov := &fakeOverrideStore{original: &DisplaySleepProfile{AC: 10, Battery: 5}}

	eng := NewEngine(pwr, prb, clk, store, nil,
		WithDisplayController(disp),
		WithScreenLocker(locker),
		WithConsoleUserResolver(&fakeConsoleUser{uid: 501, loggedIn: true}),
		WithDisplayOverrideStore(ov),
	)
	ctx := context.Background()
	if _, err := eng.Init(ctx); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if store.saves() != 0 {
		t.Fatalf("expected 0 saves after Init, got %d", store.saves())
	}

	// Acquire lease with nil policy -> dynamically inherits global state.json.
	l, err := eng.AcquireLeaseWithPolicy(ctx, 1001, "make -j8", false, 501, LeasePolicy{})
	if err != nil {
		t.Fatalf("AcquireLeaseWithPolicy: %v", err)
	}
	if !l.Awake || !pwr.sleepDisabled {
		t.Fatalf("expected awake with inherited AC policy on AC")
	}
	if store.saves() != 0 {
		t.Fatalf("AcquireLeaseWithPolicy must not write state.json, saves=%d", store.saves())
	}

	// Switch to battery -> inherited global on=ac blocks awake.
	prb.set(SystemSnapshot{
		PowerSource:     PowerBattery,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ExternalDisplay: &extFalse,
		ThermalPressure: ThermalNominal,
	})
	rep, err := eng.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if rep.Effective.Awake || rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonOnBattery {
		t.Fatalf("expected on-battery block with inherited global on=ac, got %+v", rep.Effective)
	}

	// Switch back to AC and close lid -> inherits global display_sleep=1 & lock=true.
	prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ExternalDisplay: &extFalse,
		ThermalPressure: ThermalNominal,
	})
	_, _ = eng.Reconcile(ctx)
	prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: ThermalNominal,
	})
	_, _ = eng.Reconcile(ctx)
	clk.Advance(DefaultLidCloseDebounce)
	rep, err = eng.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile lid settled: %v", err)
	}
	if rep.Effective.DisplaySleep.State != DisplaySleepActive || rep.Effective.DisplaySleep.TargetMinutes != 1 || disp.current != 1 {
		t.Fatalf("expected display_sleep=1 active, got state=%v target=%d current=%d", rep.Effective.DisplaySleep.State, rep.Effective.DisplaySleep.TargetMinutes, disp.current)
	}
	if len(locker.calls) != 1 {
		t.Fatalf("expected 1 lock call, got %d", len(locker.calls))
	}

	// While lease is active, changing global config dynamically updates unoverridden lease!
	if _, err := eng.ConfigSetDisplaySleep(ctx, 4); err != nil {
		t.Fatalf("ConfigSetDisplaySleep: %v", err)
	}
	if disp.current != 4 {
		t.Fatalf("expected dynamic inheritance of display-sleep=4, got %d", disp.current)
	}
	savesAfterConfig := store.saves()

	// Acquiring and releasing another lease with overrides must NOT touch state.json.
	l2, err := eng.AcquireLeaseWithPolicy(ctx, 1002, "job", true, 501, LeasePolicy{
		On:             onPtr(OnBattery),
		DisplaySleep:   intPtr(2),
		LockOnLidClose: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("AcquireLeaseWithPolicy 2: %v", err)
	}
	if disp.current != 2 {
		t.Fatalf("expected aggressive min(4,2)=2, got %d", disp.current)
	}
	if _, err := eng.ReleaseLease(ctx, l2.LeaseID); err != nil {
		t.Fatalf("ReleaseLease 2: %v", err)
	}
	if disp.current != 4 {
		t.Fatalf("expected display-sleep to revert to 4 after releasing l2, got %d", disp.current)
	}
	if _, err := eng.ReleaseLease(ctx, l.LeaseID); err != nil {
		t.Fatalf("ReleaseLease 1: %v", err)
	}
	if store.saves() != savesAfterConfig {
		t.Fatalf("lease operations modified state.json: before=%d after=%d", savesAfterConfig, store.saves())
	}
	if pwr.sleepDisabled || disp.current != 10 {
		t.Fatalf("expected SleepDisabled=false and displaysleep restored to 10 after all leases released; disabled=%v current=%d", pwr.sleepDisabled, disp.current)
	}
}

func TestLeasePolicySingleOverrideAndGlobalLowBatteryGuardrail(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: now}
	pwr := &fakePower{}
	extFalse := false
	prb := &fakeProbe{snap: SystemSnapshot{
		PowerSource:     PowerBattery,
		BatteryPercent:  50,
		LidState:        LidOpen,
		ExternalDisplay: &extFalse,
		ThermalPressure: ThermalNominal,
	}}
	disp := newFakeDisplay(10, 5)
	locker := &fakeLocker{err: errors.New("sac failed")}
	polProbe := &fakePolicyProbe{policy: ScreenLockPolicy{Mode: ScreenLockImmediate}}
	store := &spyStateStore{state: DefaultState(now)}
	ov := &fakeOverrideStore{original: &DisplaySleepProfile{AC: 10, Battery: 5}}

	eng := NewEngine(pwr, prb, clk, store, nil,
		WithDisplayController(disp),
		WithScreenLocker(locker),
		WithScreenLockPolicyProbe(polProbe),
		WithConsoleUserResolver(&fakeConsoleUser{uid: 501, loggedIn: true}),
		WithDisplayOverrideStore(ov),
	)
	ctx := context.Background()
	_, _ = eng.Init(ctx)

	// Global is enabled=false, on=ac, min_battery=20. Lease requests --on battery --display-sleep 0 --lock-on-lid-close on.
	res, err := eng.AcquireLeaseWithPolicy(ctx, 2001, "battery-job", false, 501, LeasePolicy{
		On:             onPtr(OnBattery),
		DisplaySleep:   intPtr(0),
		LockOnLidClose: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("AcquireLeaseWithPolicy: %v", err)
	}
	if !res.Awake || !pwr.sleepDisabled {
		t.Fatalf("expected battery lease to keep awake on 50%% battery")
	}
	if store.saves() != 0 {
		t.Fatalf("expected 0 state.json saves, got %d", store.saves())
	}

	// Close lid: display_sleep=0 skips SetDisplaySleepAll, but lock=true still triggers ScreenLocker + fallback DisplaySleepNow!
	prb.set(SystemSnapshot{
		PowerSource:     PowerBattery,
		BatteryPercent:  50,
		LidState:        LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: ThermalNominal,
	})
	_, _ = eng.Reconcile(ctx)
	clk.Advance(DefaultLidCloseDebounce)
	rep, err := eng.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile lid closed: %v", err)
	}
	if rep.Effective.DisplaySleep.State != DisplaySleepDisabled || rep.Effective.DisplaySleep.TargetMinutes != 0 {
		t.Fatalf("expected DisplaySleepDisabled (0), got %+v", rep.Effective.DisplaySleep)
	}
	if len(disp.setCalls) != 0 {
		t.Fatalf("expected 0 SetDisplaySleepAll calls for display_sleep=0, got %v", disp.setCalls)
	}
	if len(locker.calls) != 1 || disp.sleepNowCnt != 1 {
		t.Fatalf("expected lock fallback chain invoked (locker=1, sleepNow=1), got locker=%d sleepNow=%d", len(locker.calls), disp.sleepNowCnt)
	}
	if !pwr.sleepDisabled {
		t.Fatalf("lock fallback must not disable disablesleep")
	}

	// Global low-battery guardrail MUST still apply and cannot be bypassed by lease --on battery!
	prb.set(SystemSnapshot{
		PowerSource:     PowerBattery,
		BatteryPercent:  19,
		LidState:        LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: ThermalNominal,
	})
	rep, err = eng.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile low battery: %v", err)
	}
	if rep.Effective.Awake || pwr.sleepDisabled || !rep.Guardrails.LowBatteryPaused || rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonLowBattery {
		t.Fatalf("expected global low-battery pause at 19%%, got awake=%v disabled=%v paused=%v reason=%v",
			rep.Effective.Awake, pwr.sleepDisabled, rep.Guardrails.LowBatteryPaused, rep.Effective.Reason)
	}

	// Hysteresis: 24% stays paused; 25% resumes automatically.
	prb.set(SystemSnapshot{
		PowerSource:     PowerBattery,
		BatteryPercent:  24,
		LidState:        LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: ThermalNominal,
	})
	rep, _ = eng.Reconcile(ctx)
	if rep.Effective.Awake || !rep.Guardrails.LowBatteryPaused {
		t.Fatalf("expected paused at 24%%")
	}
	prb.set(SystemSnapshot{
		PowerSource:     PowerBattery,
		BatteryPercent:  25,
		LidState:        LidClosed,
		ExternalDisplay: &extFalse,
		ThermalPressure: ThermalNominal,
	})
	rep, _ = eng.Reconcile(ctx)
	if !rep.Effective.Awake || !pwr.sleepDisabled || rep.Guardrails.LowBatteryPaused {
		t.Fatalf("expected resume at 25%%, got %+v", rep)
	}
}

func TestMultiLeaseConflictMergingMatrix(t *testing.T) {
	t.Run("qualifying_sources_filter_on_battery_vs_ac", func(t *testing.T) {
		now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
		clk := &fakeClock{now: now}
		pwr := &fakePower{}
		extFalse := false
		prb := &fakeProbe{snap: SystemSnapshot{
			PowerSource:     PowerBattery,
			BatteryPercent:  80,
			LidState:        LidOpen,
			ExternalDisplay: &extFalse,
			ThermalPressure: ThermalNominal,
		}}
		disp := newFakeDisplay(10, 5)
		locker := &fakeLocker{}
		ov := &fakeOverrideStore{original: &DisplaySleepProfile{AC: 10, Battery: 5}}

		eng := NewEngine(pwr, prb, clk, nil, nil,
			WithDisplayController(disp),
			WithScreenLocker(locker),
			WithConsoleUserResolver(&fakeConsoleUser{uid: 501, loggedIn: true}),
			WithDisplayOverrideStore(ov),
		)
		ctx := context.Background()
		_, _ = eng.Init(ctx)

		// Persistent policy: enabled=true, on=ac, display_sleep=1, lock=true.
		if _, err := eng.Enable(ctx, OnAC, nil); err != nil {
			t.Fatalf("Enable: %v", err)
		}
		// Lease: on=battery, display_sleep=0, lock=false.
		lBatt, err := eng.AcquireLeaseWithPolicy(ctx, 3001, "batt-task", false, 501, LeasePolicy{
			On:             onPtr(OnBattery),
			DisplaySleep:   intPtr(0),
			LockOnLidClose: boolPtr(false),
		})
		if err != nil {
			t.Fatalf("AcquireLeaseWithPolicy: %v", err)
		}

		// On BATTERY: only the battery lease qualifies -> effective display_sleep=0, lock=false!
		prb.set(SystemSnapshot{
			PowerSource:     PowerBattery,
			BatteryPercent:  80,
			LidState:        LidClosed,
			ExternalDisplay: &extFalse,
			ThermalPressure: ThermalNominal,
		})
		_, _ = eng.Reconcile(ctx)
		clk.Advance(DefaultLidCloseDebounce)
		rep, err := eng.Reconcile(ctx)
		if err != nil {
			t.Fatalf("Reconcile on battery: %v", err)
		}
		if !rep.Effective.Awake {
			t.Fatalf("expected awake on battery via battery lease")
		}
		if rep.Effective.DisplaySleep.TargetMinutes != 0 || rep.Effective.DisplaySleep.State != DisplaySleepDisabled {
			t.Fatalf("non-qualifying AC policy must not impose display_sleep=1 on battery lease; got %+v", rep.Effective.DisplaySleep)
		}
		if rep.Effective.LockOnLidClose.State != LockStateDisabled || len(locker.calls) != 0 {
			t.Fatalf("non-qualifying AC policy must not impose lock=true on battery lease; got state=%v calls=%d", rep.Effective.LockOnLidClose.State, len(locker.calls))
		}

		// Plug in AC: now BOTH persistent (ac, ds=1, lock=true) and lease (battery, ds=0, lock=false) qualify!
		// Aggressive merge: ds = min{1} = 1, lock = true || false = true!
		prb.set(SystemSnapshot{
			PowerSource:     PowerAC,
			BatteryPercent:  80,
			LidState:        LidClosed,
			ExternalDisplay: &extFalse,
			ThermalPressure: ThermalNominal,
		})
		rep, err = eng.Reconcile(ctx)
		if err != nil {
			t.Fatalf("Reconcile on AC: %v", err)
		}
		if rep.Effective.DisplaySleep.TargetMinutes != 1 || rep.Effective.DisplaySleep.State != DisplaySleepActive || disp.current != 1 {
			t.Fatalf("on AC both qualify -> expected display_sleep=1 active, got %+v current=%d", rep.Effective.DisplaySleep, disp.current)
		}
		if rep.Effective.LockOnLidClose.State != LockStateArmed {
			t.Fatalf("on AC both qualify -> expected lock armed, got %v", rep.Effective.LockOnLidClose.State)
		}

		// Back to battery and release battery lease -> only persistent AC policy remains -> on-battery pause & restore!
		prb.set(SystemSnapshot{
			PowerSource:     PowerBattery,
			BatteryPercent:  80,
			LidState:        LidClosed,
			ExternalDisplay: &extFalse,
			ThermalPressure: ThermalNominal,
		})
		_, _ = eng.Reconcile(ctx)
		rep, err = eng.ReleaseLease(ctx, lBatt.LeaseID)
		if err != nil {
			t.Fatalf("ReleaseLease: %v", err)
		}
		if rep.Effective.Awake || pwr.sleepDisabled || rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonOnBattery {
			t.Fatalf("expected on-battery pause after releasing battery lease, got %+v", rep.Effective)
		}
		if disp.current != 10 {
			t.Fatalf("expected displaysleep restored to 10, got %d", disp.current)
		}
	})

	t.Run("display_sleep_and_lock_aggressive_merge_and_dynamic_recalc", func(t *testing.T) {
		now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
		clk := &fakeClock{now: now}
		pwr := &fakePower{}
		extFalse := false
		prb := &fakeProbe{snap: SystemSnapshot{
			PowerSource:     PowerAC,
			BatteryPercent:  100,
			LidState:        LidClosed, // startup closed settles immediately without lock
			ExternalDisplay: &extFalse,
			ThermalPressure: ThermalNominal,
		}}
		disp := newFakeDisplay(10, 10)
		ov := &fakeOverrideStore{original: &DisplaySleepProfile{AC: 10, Battery: 10}}

		eng := NewEngine(pwr, prb, clk, nil, nil,
			WithDisplayController(disp),
			WithDisplayOverrideStore(ov),
		)
		ctx := context.Background()
		_, _ = eng.Init(ctx)

		// Turn global display_sleep=0, lock=false so NeedsLidPoll() is false initially.
		_, _ = eng.ConfigSetDisplaySleep(ctx, 0)
		_, _ = eng.ConfigSetLockOnLidClose(ctx, false)
		if eng.NeedsLidPoll() {
			t.Fatalf("expected NeedsLidPoll()=false when idle")
		}

		// Lease 1: display_sleep=0, lock=false -> merged (0, false), NeedsLidPoll=false.
		l0, _ := eng.AcquireLeaseWithPolicy(ctx, 4001, "l0", false, 501, LeasePolicy{
			DisplaySleep:   intPtr(0),
			LockOnLidClose: boolPtr(false),
		})
		if eng.NeedsLidPoll() || disp.current != 10 {
			t.Fatalf("expected NeedsLidPoll=false and displaysleep untouched for 0/false")
		}

		// Lease 2: display_sleep=5, lock=false -> merged min{5}=5, NeedsLidPoll=true!
		l5, _ := eng.AcquireLeaseWithPolicy(ctx, 4002, "l5", false, 501, LeasePolicy{
			DisplaySleep:   intPtr(5),
			LockOnLidClose: boolPtr(false),
		})
		if !eng.NeedsLidPoll() || disp.current != 5 {
			t.Fatalf("expected NeedsLidPoll=true and displaysleep=5, got poll=%v current=%d", eng.NeedsLidPoll(), disp.current)
		}

		// Lease 3: display_sleep=1, lock=true -> merged (1, true)!
		l1, _ := eng.AcquireLeaseWithPolicy(ctx, 4003, "l1", false, 501, LeasePolicy{
			DisplaySleep:   intPtr(1),
			LockOnLidClose: boolPtr(true),
		})
		rep, _ := eng.Status(ctx)
		if disp.current != 1 || rep.Effective.DisplaySleep.TargetMinutes != 1 || rep.Effective.DisplaySleep.DriftDetected {
			t.Fatalf("expected target=1 without false drift, got current=%d disp=%+v", disp.current, rep.Effective.DisplaySleep)
		}
		if rep.Effective.LockOnLidClose.State != LockStateArmed {
			t.Fatalf("expected lock armed (OR true), got %v", rep.Effective.LockOnLidClose.State)
		}

		// Release l1 -> recalculates to l5 (5, false), switches displaysleep 1 -> 5 without false drift!
		rep, _ = eng.ReleaseLease(ctx, l1.LeaseID)
		if disp.current != 5 || rep.Effective.DisplaySleep.TargetMinutes != 5 || rep.Effective.DisplaySleep.DriftDetected {
			t.Fatalf("expected switch 1->5 without drift, got current=%d disp=%+v", disp.current, rep.Effective.DisplaySleep)
		}
		if rep.Effective.LockOnLidClose.State != LockStateDisabled {
			t.Fatalf("expected lock disabled after releasing lock=true lease, got %v", rep.Effective.LockOnLidClose.State)
		}

		// Release l5 -> only l0 (0, false) remains -> immediately restores displaysleep=10 & NeedsLidPoll=false!
		rep, _ = eng.ReleaseLease(ctx, l5.LeaseID)
		if disp.current != 10 || rep.Effective.DisplaySleep.State != DisplaySleepDisabled || eng.NeedsLidPoll() {
			t.Fatalf("expected restore to 10 & disabled & poll=false, got current=%d state=%v poll=%v",
				disp.current, rep.Effective.DisplaySleep.State, eng.NeedsLidPoll())
		}

		// Release l0 -> SleepDisabled=false.
		_, _ = eng.ReleaseLease(ctx, l0.LeaseID)
		if pwr.sleepDisabled {
			t.Fatalf("expected SleepDisabled=false after all leases released")
		}
	})
}

func TestListLeasesAndStopLeaseAuthAndOrder(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: now}
	pwr := &fakePower{}
	prb := &fakeProbe{snap: SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  95,
		LidState:        LidOpen,
		ThermalPressure: ThermalNominal,
	}}
	store := &spyStateStore{state: DefaultState(now)}
	var events []string
	term := &mockLeaseTerminator{
		signal: "SIGTERM",
		exited: true,
		onCall: func() {
			// Verify SleepDisabled was already turned off (Reconcile ran BEFORE TerminateLeaseProcess!).
			pwr.mu.Lock()
			sd := pwr.sleepDisabled
			pwr.mu.Unlock()
			if sd {
				events = append(events, "term_saw_sleep_disabled_true")
			} else {
				events = append(events, "term_saw_sleep_disabled_false")
			}
		},
	}

	eng := NewEngine(pwr, prb, clk, store, nil, WithLeaseTerminator(term))
	ctx := context.Background()
	_, _ = eng.Init(ctx)

	// Empty ListLeases serializes "leases": [] (never null).
	emptyList := eng.ListLeases()
	b, err := json.Marshal(emptyList)
	if err != nil {
		t.Fatalf("marshal empty LeaseListResult: %v", err)
	}
	if string(b) != `{"schema_version":1,"leases":[]}` {
		t.Fatalf("unexpected empty lease list JSON: %s", string(b))
	}

	// Acquire 2 leases at different timestamps (owned by UID 501 and UID 502).
	l1, err := eng.AcquireLeaseWithPolicy(ctx, 5001, "task-a", false, 501, LeasePolicy{})
	if err != nil {
		t.Fatalf("acquire 1: %v", err)
	}
	clk.Advance(time.Second)
	l2, err := eng.AcquireLeaseWithPolicy(ctx, 5002, "task-b", true, 502, LeasePolicy{
		On:             onPtr(OnBattery),
		DisplaySleep:   intPtr(0),
		LockOnLidClose: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("acquire 2: %v", err)
	}
	child2 := 5022
	log2 := "/tmp/run-lease-2.log"
	if err := eng.UpdateLease(l2.LeaseID, &child2, &log2); err != nil {
		t.Fatalf("UpdateLease: %v", err)
	}

	list := eng.ListLeases()
	if len(list.Leases) != 2 || list.Leases[0].ID != l1.LeaseID || list.Leases[1].ID != l2.LeaseID {
		t.Fatalf("unexpected lease list order: %+v", list.Leases)
	}
	// Verify policy three-state serialization (nil vs overridden).
	if list.Leases[0].Policy.On != nil || list.Leases[0].Policy.DisplaySleep != nil || list.Leases[0].Policy.LockOnLidClose != nil {
		t.Fatalf("expected all-nil policy on l1: %+v", list.Leases[0].Policy)
	}
	if list.Leases[1].Policy.On == nil || *list.Leases[1].Policy.On != OnBattery ||
		list.Leases[1].Policy.DisplaySleep == nil || *list.Leases[1].Policy.DisplaySleep != 0 ||
		list.Leases[1].Policy.LockOnLidClose == nil || *list.Leases[1].Policy.LockOnLidClose != false {
		t.Fatalf("unexpected policy on l2: %+v", list.Leases[1].Policy)
	}

	// Validation & auth checks on StopLease:
	if _, err := eng.StopLease(ctx, "", 501); !errors.Is(err, ErrInvalidArg) {
		t.Fatalf("empty lease_id: got %v, want ErrInvalidArg", err)
	}
	if _, err := eng.StopLease(ctx, "lease-999", 501); !errors.Is(err, ErrLeaseNotFound) {
		t.Fatalf("missing lease_id: got %v, want ErrLeaseNotFound", err)
	}
	// UID 501 cannot stop UID 502's lease.
	if _, err := eng.StopLease(ctx, l2.LeaseID, 501); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cross-user StopLease: got %v, want ErrForbidden", err)
	}
	if len(term.calls) != 0 || len(eng.ListLeases().Leases) != 2 {
		t.Fatalf("forbidden StopLease must not release lease or terminate process")
	}

	// Root (UID 0) CAN stop UID 502's lease.
	stopRes, err := eng.StopLease(ctx, l2.LeaseID, 0)
	if err != nil {
		t.Fatalf("root StopLease: %v", err)
	}
	if !stopRes.Stopped || stopRes.Signal == nil || *stopRes.Signal != "SIGTERM" || !stopRes.ProcessExited || !stopRes.Awake {
		t.Fatalf("unexpected root StopLease result: %+v", stopRes)
	}
	if len(term.calls) != 1 || term.calls[0].pid != 5002 || term.calls[0].ownerUID != 502 || term.calls[0].childPID == nil || *term.calls[0].childPID != 5022 {
		t.Fatalf("unexpected terminate call: %+v", term.calls)
	}

	// Owner (UID 501) stops their own last lease l1 -> Reconcile turns off SleepDisabled BEFORE terminator runs!
	events = nil
	stopRes, err = eng.StopLease(ctx, l1.LeaseID, 501)
	if err != nil {
		t.Fatalf("owner StopLease: %v", err)
	}
	if !stopRes.Stopped || stopRes.Awake || pwr.sleepDisabled {
		t.Fatalf("expected stopped & awake=false: %+v", stopRes)
	}
	if len(events) != 1 || events[0] != "term_saw_sleep_disabled_false" {
		t.Fatalf("expected Reconcile before TerminateLeaseProcess, got %v", events)
	}
	if store.saves() != 0 {
		t.Fatalf("StopLease must never modify state.json, saves=%d", store.saves())
	}

	// Subsequent ReleaseLease (e.g. from UDS EOF) is an idempotent no-op.
	if _, err := eng.ReleaseLease(ctx, l1.LeaseID); err != nil {
		t.Fatalf("idempotent ReleaseLease error: %v", err)
	}
}

func TestAcquireLeasePolicyValidation(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	eng := NewEngine(&fakePower{}, &fakeProbe{}, &fakeClock{now: now}, nil, nil)
	ctx := context.Background()

	badOn := OnPolicy("usb")
	if _, err := eng.AcquireLeaseWithPolicy(ctx, 1, "cmd", false, 501, LeasePolicy{On: &badOn}); !errors.Is(err, ErrInvalidArg) {
		t.Fatalf("expected ErrInvalidArg for bad on policy, got %v", err)
	}
	if _, err := eng.AcquireLeaseWithPolicy(ctx, 1, "cmd", false, 501, LeasePolicy{DisplaySleep: intPtr(-1)}); !errors.Is(err, ErrInvalidArg) {
		t.Fatalf("expected ErrInvalidArg for display_sleep=-1, got %v", err)
	}
	if _, err := eng.AcquireLeaseWithPolicy(ctx, 1, "cmd", false, 501, LeasePolicy{DisplaySleep: intPtr(181)}); !errors.Is(err, ErrInvalidArg) {
		t.Fatalf("expected ErrInvalidArg for display_sleep=181, got %v", err)
	}
	if len(eng.ListLeases().Leases) != 0 {
		t.Fatalf("rejected acquires must not leak leases")
	}
}
