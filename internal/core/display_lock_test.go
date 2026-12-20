package core

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeDisplay struct {
	mu           sync.Mutex
	current      int
	profile      DisplaySleepProfile
	getErr       error
	profileErr   error
	setErr       error
	restoreErr   error
	sleepNowErr  error
	setCalls     []int
	restoreCalls []DisplaySleepProfile
	sleepNowCnt  int
}

func newFakeDisplay(ac, batt int) *fakeDisplay {
	return &fakeDisplay{
		current: ac,
		profile: DisplaySleepProfile{AC: ac, Battery: batt},
	}
}

func (f *fakeDisplay) GetDisplaySleep(_ context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current, f.getErr
}

func (f *fakeDisplay) GetDisplaySleepProfile(_ context.Context) (DisplaySleepProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.profileErr != nil {
		return DisplaySleepProfile{}, f.profileErr
	}
	return f.profile, nil
}

func (f *fakeDisplay) SetDisplaySleepAll(_ context.Context, minutes int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setCalls = append(f.setCalls, minutes)
	if f.setErr != nil {
		return f.setErr
	}
	f.current = minutes
	f.profile = DisplaySleepProfile{AC: minutes, Battery: minutes}
	return nil
}

func (f *fakeDisplay) RestoreDisplaySleepProfile(_ context.Context, profile DisplaySleepProfile) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restoreCalls = append(f.restoreCalls, profile)
	if f.restoreErr != nil {
		return f.restoreErr
	}
	f.current = profile.AC
	f.profile = profile
	return nil
}

func (f *fakeDisplay) DisplaySleepNow(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sleepNowCnt++
	return f.sleepNowErr
}

type fakeConsoleUser struct {
	mu       sync.Mutex
	uid      int
	loggedIn bool
	err      error
}

func (f *fakeConsoleUser) ActiveConsoleUID(_ context.Context) (int, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.uid, f.loggedIn, f.err
}

type fakeLocker struct {
	mu    sync.Mutex
	calls []int
	err   error
}

func (f *fakeLocker) LockImmediate(_ context.Context, uid int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, uid)
	return f.err
}

type fakePolicyProbe struct {
	mu     sync.Mutex
	policy ScreenLockPolicy
	err    error
}

func (f *fakePolicyProbe) GetScreenLockPolicy(_ context.Context, _ *int) (ScreenLockPolicy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.policy, f.err
}

type fakeOverrideStore struct {
	mu          sync.Mutex
	active      bool
	original    *DisplaySleepProfile
	preOverride *DisplaySleepProfile
	loadErr     error
	saveErr     error
	loadCalls   int
	saveCalls   int
}

func (f *fakeOverrideStore) LoadDisplayOverride() (bool, *DisplaySleepProfile, *DisplaySleepProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loadCalls++
	if f.loadErr != nil {
		return false, nil, nil, f.loadErr
	}
	return f.active, cloneDisplayProfile(f.original), cloneDisplayProfile(f.preOverride), nil
}

func (f *fakeOverrideStore) SaveDisplayOverride(active bool, preOverride *DisplaySleepProfile) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveCalls++
	if f.saveErr != nil {
		return f.saveErr
	}
	f.active = active
	f.preOverride = cloneDisplayProfile(preOverride)
	return nil
}

func ptrBool(v bool) *bool { return &v }

type displayLockHarness struct {
	ctx      context.Context
	clk      *fakeClock
	pwr      *fakePower
	prb      *fakeProbe
	st       *fakeStore
	disp     *fakeDisplay
	console  *fakeConsoleUser
	locker   *fakeLocker
	polProbe *fakePolicyProbe
	ovStore  *fakeOverrideStore
	eng      *Engine
}

func newDisplayLockHarness(lid LidState, ext *bool) *displayLockHarness {
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: base}
	pwr := &fakePower{}
	prb := &fakeProbe{snap: SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        lid,
		ExternalDisplay: ext,
		ThermalPressure: ThermalNominal,
	}}
	st := &fakeStore{}
	disp := newFakeDisplay(10, 5)
	console := &fakeConsoleUser{uid: 501, loggedIn: true}
	locker := &fakeLocker{}
	polProbe := &fakePolicyProbe{policy: ScreenLockPolicy{Mode: ScreenLockImmediate, DelaySeconds: 0}}
	ovStore := &fakeOverrideStore{
		original: &DisplaySleepProfile{AC: 10, Battery: 5},
	}

	eng := NewEngine(
		pwr,
		prb,
		clk,
		st,
		nil,
		WithDisplayController(disp),
		WithScreenLocker(locker),
		WithScreenLockPolicyProbe(polProbe),
		WithConsoleUserResolver(console),
		WithDisplayOverrideStore(ovStore),
	)

	return &displayLockHarness{
		ctx:      context.Background(),
		clk:      clk,
		pwr:      pwr,
		prb:      prb,
		st:       st,
		disp:     disp,
		console:  console,
		locker:   locker,
		polProbe: polProbe,
		ovStore:  ovStore,
		eng:      eng,
	}
}

func TestLidCloseDefaultDisplaySleepAndLockAndOpenRestore(t *testing.T) {
	h := newDisplayLockHarness(LidOpen, ptrBool(false))
	_, _ = h.eng.Init(h.ctx)

	rep, err := h.eng.Enable(h.ctx, OnAC, nil)
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if rep.Desired.DisplaySleep != 1 || !rep.Desired.LockOnLidClose {
		t.Fatalf("unexpected defaults: %+v", rep.Desired)
	}
	if rep.Effective.DisplaySleep.State != DisplaySleepArmed || rep.Effective.LockOnLidClose.State != LockStateArmed {
		t.Fatalf("expected armed states while lid open: disp=%+v lock=%+v", rep.Effective.DisplaySleep, rep.Effective.LockOnLidClose)
	}

	// Lid transitions open -> closed: enters 1.5s debounce (no lock, no pmset displaysleep yet).
	h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
	rep, _ = h.eng.Reconcile(h.ctx)
	if len(h.disp.setCalls) != 0 || len(h.locker.calls) != 0 {
		t.Fatalf("must not apply displaysleep or lock before 1.5s debounce: disp=%v lock=%v", h.disp.setCalls, h.locker.calls)
	}
	if h.eng.NextLidDebounce() == nil {
		t.Fatalf("expected pending lid debounce deadline")
	}

	// Advance 1.5s -> settles closed, applies SetDisplaySleepAll(1) & calls LockImmediate(501).
	h.clk.Advance(1500 * time.Millisecond)
	rep, _ = h.eng.Reconcile(h.ctx)
	if len(h.disp.setCalls) != 1 || h.disp.setCalls[0] != 1 {
		t.Fatalf("expected SetDisplaySleepAll(1), got %v", h.disp.setCalls)
	}
	if len(h.locker.calls) != 1 || h.locker.calls[0] != 501 {
		t.Fatalf("expected LockImmediate(501), got %v", h.locker.calls)
	}
	if rep.Effective.DisplaySleep.State != DisplaySleepActive || !rep.Effective.DisplaySleep.Managed {
		t.Fatalf("expected display_sleep active+managed, got %+v", rep.Effective.DisplaySleep)
	}
	if rep.Effective.LockOnLidClose.LastMethod == nil || *rep.Effective.LockOnLidClose.LastMethod != LockMethodSAC ||
		rep.Effective.LockOnLidClose.LastOutcome == nil || *rep.Effective.LockOnLidClose.LastOutcome != LockOutcomeLocked {
		t.Fatalf("unexpected lock result: %+v", rep.Effective.LockOnLidClose)
	}
	if !h.ovStore.active || h.ovStore.preOverride == nil || h.ovStore.preOverride.AC != 10 || h.ovStore.preOverride.Battery != 5 {
		t.Fatalf("expected pre_override saved in override store: active=%v pre=%+v", h.ovStore.active, h.ovStore.preOverride)
	}

	// Repeated Reconcile while continuously closed must NOT re-lock.
	h.clk.Advance(30 * time.Second)
	_, _ = h.eng.Reconcile(h.ctx)
	if len(h.locker.calls) != 1 {
		t.Fatalf("must not re-lock during sustained closed state, calls=%v", h.locker.calls)
	}

	// Open lid -> restores pre-override profile {AC:10, Battery:5}, disablesleep stays 1!
	pwrCallsBefore := len(h.pwr.setCalls)
	h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidOpen, ExternalDisplay: ptrBool(false)})
	rep, _ = h.eng.Reconcile(h.ctx)
	if len(h.disp.restoreCalls) != 1 || h.disp.restoreCalls[0] != (DisplaySleepProfile{AC: 10, Battery: 5}) {
		t.Fatalf("expected restore {10, 5}, got %+v", h.disp.restoreCalls)
	}
	if h.ovStore.active || rep.Effective.DisplaySleep.Managed || rep.Effective.DisplaySleep.State != DisplaySleepArmed {
		t.Fatalf("expected override cleared on lid open: ovActive=%v disp=%+v", h.ovStore.active, rep.Effective.DisplaySleep)
	}
	if !rep.Actual.SleepDisabled || len(h.pwr.setCalls) != pwrCallsBefore {
		t.Fatalf("lid open must not modify disablesleep: sleepDisabled=%v pwrCalls=%v", rep.Actual.SleepDisabled, h.pwr.setCalls)
	}
}

func TestLidCloseDebounceCancelAndCooldownAndStartupUnknown(t *testing.T) {
	t.Run("bounce_within_debounce_cancels_lock_and_display_override", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		// Close lid, wait 0.8s (< 1.5s), then reopen.
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(800 * time.Millisecond)
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidOpen, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)

		// Advance past original 1.5s deadline -> still nothing triggered.
		h.clk.Advance(2 * time.Second)
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 0 || len(h.disp.setCalls) != 0 {
			t.Fatalf("bounce within 1.5s must not lock or set displaysleep: lock=%v disp=%v", h.locker.calls, h.disp.setCalls)
		}
	})

	t.Run("cooldown_skips_duplicate_lock_but_still_applies_displaysleep", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		// First close + settle -> locks at T=1.5s.
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 1 {
			t.Fatalf("expected 1st lock")
		}

		// Open at +1s, close at +1.5s, settle at +3.0s (still < 5s cooldown since T=1.5s -> elapsed 3.0s < 5s).
		h.clk.Advance(1 * time.Second)
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidOpen, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)

		h.clk.Advance(500 * time.Millisecond)
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)

		h.clk.Advance(1500 * time.Millisecond)
		rep, _ := h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 1 {
			t.Fatalf("expected duplicate lock skipped during 5s cooldown, calls=%v", h.locker.calls)
		}
		if rep.Effective.LockOnLidClose.LastOutcome == nil || *rep.Effective.LockOnLidClose.LastOutcome != LockOutcomeSkippedCooldown {
			t.Fatalf("expected skipped-cooldown outcome, got %+v", rep.Effective.LockOnLidClose)
		}
		if len(h.disp.setCalls) != 2 || !rep.Effective.DisplaySleep.Managed {
			t.Fatalf("displaysleep must still re-apply during cooldown: setCalls=%v", h.disp.setCalls)
		}

		// After cooldown (> 5s from first lock), another open -> closed DOES lock again.
		h.clk.Advance(6 * time.Second)
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidOpen, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 2 {
			t.Fatalf("expected 2nd lock after cooldown expired, calls=%v", h.locker.calls)
		}
	})

	t.Run("startup_unknown_to_closed_applies_displaysleep_without_locking", func(t *testing.T) {
		h := newDisplayLockHarness(LidClosed, ptrBool(false))
		h.st.hasState = true
		h.st.state = PersistedState{
			SchemaVersion:  SchemaVersion,
			Enabled:        true,
			On:             OnAC,
			MinBattery:     20,
			DisplaySleep:   1,
			LockOnLidClose: true,
			UpdatedAt:      h.clk.Now(),
		}

		rep, _ := h.eng.Init(h.ctx)
		if len(h.locker.calls) != 0 {
			t.Fatalf("unknown -> closed at startup must NOT trigger lock, calls=%v", h.locker.calls)
		}
		if len(h.disp.setCalls) != 1 || h.disp.setCalls[0] != 1 || rep.Effective.DisplaySleep.State != DisplaySleepActive {
			t.Fatalf("unknown -> closed at startup MUST declaratively apply displaysleep: setCalls=%v disp=%+v", h.disp.setCalls, rep.Effective.DisplaySleep)
		}
	})

	t.Run("probe_failure_lid_unknown_preserves_state", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		// Close & settle.
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 1 || len(h.disp.setCalls) != 1 {
			t.Fatalf("setup failed")
		}

		// Transient ioreg failure -> LidUnknown must NOT restore displaysleep or cause edge on recovery.
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidUnknown, ExternalDisplay: ptrBool(false)})
		rep, _ := h.eng.Reconcile(h.ctx)
		if len(h.disp.restoreCalls) != 0 || !rep.Effective.DisplaySleep.Managed {
			t.Fatalf("LidUnknown must not restore displaysleep: restore=%v", h.disp.restoreCalls)
		}

		// Recovery back to LidClosed must NOT re-trigger lock.
		h.clk.Advance(10 * time.Second)
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 1 {
			t.Fatalf("closed -> unknown -> closed must not re-lock, calls=%v", h.locker.calls)
		}
	})
}

func TestDisplaySleepZeroAndDynamicConfigUpdates(t *testing.T) {
	h := newDisplayLockHarness(LidOpen, ptrBool(false))
	_, _ = h.eng.Init(h.ctx)
	_, _ = h.eng.Enable(h.ctx, OnAC, nil)

	// Set display-sleep=0, keep lock-on-lid-close=on.
	_, err := h.eng.ConfigSetDisplaySleep(h.ctx, 0)
	if err != nil {
		t.Fatalf("ConfigSetDisplaySleep(0): %v", err)
	}
	h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
	_, _ = h.eng.Reconcile(h.ctx)
	h.clk.Advance(1500 * time.Millisecond)
	rep, _ := h.eng.Reconcile(h.ctx)
	if len(h.disp.setCalls) != 0 {
		t.Fatalf("display-sleep=0 must never call SetDisplaySleepAll, got %v", h.disp.setCalls)
	}
	if rep.Effective.DisplaySleep.State != DisplaySleepDisabled {
		t.Fatalf("expected display_sleep state=disabled, got %+v", rep.Effective.DisplaySleep)
	}
	if len(h.locker.calls) != 1 {
		t.Fatalf("display-sleep=0 must not block lock-on-lid-close=on")
	}

	// Now enable display-sleep=2 while already closed -> immediately applies 2.
	_, _ = h.eng.ConfigSetDisplaySleep(h.ctx, 2)
	if len(h.disp.setCalls) != 1 || h.disp.setCalls[0] != 2 {
		t.Fatalf("expected immediate SetDisplaySleepAll(2), got %v", h.disp.setCalls)
	}

	// Dynamically change display-sleep=0 while closed -> immediately restores preOverride {10, 5}.
	_, _ = h.eng.ConfigSetDisplaySleep(h.ctx, 0)
	if len(h.disp.restoreCalls) != 1 || h.disp.restoreCalls[0] != (DisplaySleepProfile{AC: 10, Battery: 5}) {
		t.Fatalf("expected immediate restore on setting display-sleep=0, got %+v", h.disp.restoreCalls)
	}

	// Dynamically toggling lock-on-lid-close off -> on while already closed must NOT trigger lock immediately.
	h.clk.Advance(10 * time.Second)
	_, _ = h.eng.ConfigSetLockOnLidClose(h.ctx, false)
	_, _ = h.eng.ConfigSetLockOnLidClose(h.ctx, true)
	if len(h.locker.calls) != 1 {
		t.Fatalf("config set lock-on-lid-close must not lock immediately, calls=%v", h.locker.calls)
	}

	// Both display-sleep=0 and lock-on-lid-close=off: lid close does neither.
	_, _ = h.eng.ConfigSetLockOnLidClose(h.ctx, false)
	h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidOpen, ExternalDisplay: ptrBool(false)})
	_, _ = h.eng.Reconcile(h.ctx)
	h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
	_, _ = h.eng.Reconcile(h.ctx)
	h.clk.Advance(1500 * time.Millisecond)
	rep, _ = h.eng.Reconcile(h.ctx)
	if len(h.disp.setCalls) != 1 || len(h.locker.calls) != 1 {
		t.Fatalf("both disabled should not call set or lock: disp=%v lock=%v", h.disp.setCalls, h.locker.calls)
	}
	if rep.Effective.DisplaySleep.State != DisplaySleepDisabled || rep.Effective.LockOnLidClose.State != LockStateDisabled {
		t.Fatalf("expected both disabled states: disp=%+v lock=%+v", rep.Effective.DisplaySleep, rep.Effective.LockOnLidClose)
	}
}

func TestExternalDisplaySkipAndUnplugAndFailSafe(t *testing.T) {
	t.Run("skip_with_external_and_trigger_on_unplug", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(true))
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		// Close lid while external monitor connected -> skipped.
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 100, LidState: LidClosed, ExternalDisplay: ptrBool(true)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		rep, _ := h.eng.Reconcile(h.ctx)
		if len(h.disp.setCalls) != 0 || len(h.locker.calls) != 0 {
			t.Fatalf("must skip displaysleep & lock with external display: disp=%v lock=%v", h.disp.setCalls, h.locker.calls)
		}
		if rep.Effective.DisplaySleep.State != DisplaySleepSkippedExternal || rep.Effective.LockOnLidClose.State != LockStateSkippedExternal {
			t.Fatalf("expected skipped-external-display states: disp=%+v lock=%+v", rep.Effective.DisplaySleep, rep.Effective.LockOnLidClose)
		}
		if rep.Effective.LockOnLidClose.LastOutcome == nil || *rep.Effective.LockOnLidClose.LastOutcome != LockOutcomeSkippedExternalDisplay {
			t.Fatalf("expected last_outcome=skipped-external-display, got %+v", rep.Effective.LockOnLidClose)
		}

		// Unplug external display while lid is still closed -> immediately applies displaysleep AND locks!
		h.clk.Advance(2 * time.Second)
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 100, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		rep, _ = h.eng.Reconcile(h.ctx)
		if len(h.disp.setCalls) != 1 || h.disp.setCalls[0] != 1 {
			t.Fatalf("expected SetDisplaySleepAll(1) on external display unplug, got %v", h.disp.setCalls)
		}
		if len(h.locker.calls) != 1 {
			t.Fatalf("expected lock on external display unplug while lid closed, got %v", h.locker.calls)
		}
		if rep.Effective.DisplaySleep.State != DisplaySleepActive {
			t.Fatalf("expected display_sleep active after unplug, got %+v", rep.Effective.DisplaySleep)
		}

		// Re-plugging external display while closed restores displaysleep immediately.
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 100, LidState: LidClosed, ExternalDisplay: ptrBool(true)})
		rep, _ = h.eng.Reconcile(h.ctx)
		if len(h.disp.restoreCalls) != 1 || rep.Effective.DisplaySleep.State != DisplaySleepSkippedExternal {
			t.Fatalf("replugging external display must restore displaysleep: restore=%v state=%+v", h.disp.restoreCalls, rep.Effective.DisplaySleep)
		}
	})

	t.Run("external_display_nil_failsafe", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, nil)
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: nil})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		rep, _ := h.eng.Reconcile(h.ctx)
		if len(h.disp.setCalls) != 1 || len(h.locker.calls) != 1 {
			t.Fatalf("nil external display must fail-safe to applying displaysleep and locking")
		}
		if rep.Actual.ExternalDisplay != nil {
			t.Fatalf("expected Actual.ExternalDisplay=nil in report")
		}
	})
}

func TestScreenLockFallbackPoliciesAndNoConsoleUser(t *testing.T) {
	policyCases := []struct {
		name        string
		policy      ScreenLockPolicy
		wantOutcome LockOutcome
		wantWarnSub string
	}{
		{"immediate", ScreenLockPolicy{Mode: ScreenLockImmediate, DelaySeconds: 0}, LockOutcomeFallbackLocked, ""},
		{"delay_60s", ScreenLockPolicy{Mode: ScreenLockDelay, DelaySeconds: 60}, LockOutcomeFallbackLocked, "60 秒延迟"},
		{"off", ScreenLockPolicy{Mode: ScreenLockOff, DelaySeconds: 0}, LockOutcomeFallbackDisplayOnly, "仅熄屏未锁屏"},
		{"unknown", ScreenLockPolicy{Mode: ScreenLockUnknown, DelaySeconds: 0}, LockOutcomeFallbackDisplayOnly, "无法读取系统锁屏策略"},
	}

	for _, tc := range policyCases {
		t.Run("fallback_"+tc.name, func(t *testing.T) {
			h := newDisplayLockHarness(LidOpen, ptrBool(false))
			h.locker.err = errors.New("dlsym failed")
			h.polProbe.policy = tc.policy
			_, _ = h.eng.Init(h.ctx)
			_, _ = h.eng.Enable(h.ctx, OnAC, nil)

			h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
			_, _ = h.eng.Reconcile(h.ctx)
			h.clk.Advance(1500 * time.Millisecond)
			rep, _ := h.eng.Reconcile(h.ctx)

			if h.disp.sleepNowCnt != 1 {
				t.Fatalf("expected fallback DisplaySleepNow called once, got %d", h.disp.sleepNowCnt)
			}
			if !rep.Actual.SleepDisabled || !rep.Effective.Awake {
				t.Fatalf("lock fallback must NEVER revoke disablesleep=1")
			}
			lk := rep.Effective.LockOnLidClose
			if lk.LastMethod == nil || *lk.LastMethod != LockMethodFallbackDisplaySleepNow {
				t.Fatalf("last_method = %v, want fallback-displaysleepnow", lk.LastMethod)
			}
			if lk.LastOutcome == nil || *lk.LastOutcome != tc.wantOutcome {
				t.Fatalf("last_outcome = %v, want %s", lk.LastOutcome, tc.wantOutcome)
			}
			if tc.wantWarnSub == "" {
				if lk.FallbackWarning != nil {
					t.Fatalf("expected nil fallback_warning, got %q", *lk.FallbackWarning)
				}
			} else {
				if lk.FallbackWarning == nil || !strings.Contains(*lk.FallbackWarning, tc.wantWarnSub) {
					t.Fatalf("expected fallback_warning containing %q, got %v", tc.wantWarnSub, lk.FallbackWarning)
				}
			}
		})
	}

	t.Run("both_sac_and_fallback_fail", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		h.locker.err = errors.New("sac failed")
		h.disp.sleepNowErr = errors.New("displaysleepnow failed")
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		rep, _ := h.eng.Reconcile(h.ctx)

		if !rep.Actual.SleepDisabled || !rep.Effective.Awake {
			t.Fatalf("lock failure must keep disablesleep=1")
		}
		lk := rep.Effective.LockOnLidClose
		if lk.LastOutcome == nil || *lk.LastOutcome != LockOutcomeFailed || lk.LastError == nil {
			t.Fatalf("expected failed outcome with last_error, got %+v", lk)
		}
	})

	t.Run("no_console_user_skips_without_fallback", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		h.console.uid = 0
		h.console.loggedIn = false
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		rep, _ := h.eng.Reconcile(h.ctx)

		if len(h.locker.calls) != 0 || h.disp.sleepNowCnt != 0 {
			t.Fatalf("no console user must skip lock & fallback")
		}
		lk := rep.Effective.LockOnLidClose
		if lk.LastOutcome == nil || *lk.LastOutcome != LockOutcomeSkippedNoConsoleUser || lk.LastError != nil {
			t.Fatalf("expected skipped-no-console-user with nil error, got %+v", lk)
		}
	})
}

func TestPowerBatteryAndRunLeaseDisplayLockCoordination(t *testing.T) {
	t.Run("low_battery_restores_displaysleep_and_resume_reapplies_without_relocking", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		h.prb.set(SystemSnapshot{PowerSource: PowerBattery, BatteryPercent: 40, LidState: LidOpen, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnBattery, nil)

		// Close lid on battery (40% >= 20%) -> applies displaysleep & locks.
		h.prb.set(SystemSnapshot{PowerSource: PowerBattery, BatteryPercent: 40, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.disp.setCalls) != 1 || len(h.locker.calls) != 1 {
			t.Fatalf("expected displaysleep and lock on battery >= 20%%")
		}

		// Battery drops to 18% (< 20%) -> want_awake=false -> restores displaysleep & sets disablesleep=0!
		h.prb.set(SystemSnapshot{PowerSource: PowerBattery, BatteryPercent: 18, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		rep, _ := h.eng.Reconcile(h.ctx)
		if rep.Actual.SleepDisabled || len(h.disp.restoreCalls) != 1 || rep.Effective.DisplaySleep.State != DisplaySleepInactive {
			t.Fatalf("low battery must restore displaysleep and disablesleep=0: rep=%+v restores=%v", rep, h.disp.restoreCalls)
		}

		// Recharged to 26% (>= 25%) while lid still closed -> re-applies displaysleep, does NOT re-lock!
		h.clk.Advance(10 * time.Second)
		h.prb.set(SystemSnapshot{PowerSource: PowerBattery, BatteryPercent: 26, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		rep, _ = h.eng.Reconcile(h.ctx)
		if !rep.Actual.SleepDisabled || len(h.disp.setCalls) != 2 || len(h.locker.calls) != 1 {
			t.Fatalf("resume while closed should re-apply displaysleep without re-locking: set=%v lock=%v", h.disp.setCalls, h.locker.calls)
		}
	})

	t.Run("run_lease_triggers_and_restores_when_policy_disabled", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		_, _ = h.eng.Init(h.ctx)

		// Policy disabled, acquire lease -> lid close triggers displaysleep & lock.
		lease, err := h.eng.AcquireLease(h.ctx, 1234, "make -j8", false)
		if err != nil {
			t.Fatalf("AcquireLease: %v", err)
		}
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.disp.setCalls) != 1 || len(h.locker.calls) != 1 {
			t.Fatalf("expected lease to drive displaysleep & lock")
		}

		// Release lease -> restores displaysleep & sets disablesleep=0.
		rep, _ := h.eng.ReleaseLease(h.ctx, lease.LeaseID)
		if rep.Actual.SleepDisabled || len(h.disp.restoreCalls) != 1 {
			t.Fatalf("lease release must restore displaysleep & disablesleep=0: sleepDisabled=%v restores=%v", rep.Actual.SleepDisabled, h.disp.restoreCalls)
		}
	})

	t.Run("want_awake_false_does_not_lock_or_override", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		_, _ = h.eng.Init(h.ctx)

		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		rep, _ := h.eng.Reconcile(h.ctx)
		if len(h.disp.setCalls) != 0 || len(h.locker.calls) != 0 {
			t.Fatalf("when want_awake=false, lid close must not lock or set displaysleep")
		}
		if rep.Effective.DisplaySleep.State != DisplaySleepInactive || rep.Effective.LockOnLidClose.State != LockStateInactive {
			t.Fatalf("expected inactive states when want_awake=false")
		}
	})
}

func TestCrashRecoveryAntiPollutionAndDisplayDriftHealing(t *testing.T) {
	t.Run("crash_restart_restores_pre_override_never_pollutes_with_1", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		// Simulate daemon crashed while overriding displaysleep=1; original pre-override was {10, 5}.
		h.disp.current = 1
		h.disp.profile = DisplaySleepProfile{AC: 1, Battery: 1}
		h.ovStore.active = true
		h.ovStore.preOverride = &DisplaySleepProfile{AC: 10, Battery: 5}

		rep, _ := h.eng.Init(h.ctx)
		if len(h.disp.restoreCalls) != 1 || h.disp.restoreCalls[0] != (DisplaySleepProfile{AC: 10, Battery: 5}) {
			t.Fatalf("restart with lid open must restore pre-override {10, 5}, got %+v", h.disp.restoreCalls)
		}
		if h.ovStore.active || rep.Effective.DisplaySleep.Managed {
			t.Fatalf("override active flag should be cleared after crash recovery restore")
		}
	})

	t.Run("display_sleep_external_drift_self_heals", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		_, _ = h.eng.Reconcile(h.ctx)

		// External process modifies displaysleep to 30 while managed.
		h.disp.mu.Lock()
		h.disp.current = 30
		h.disp.mu.Unlock()

		rep, _ := h.eng.Reconcile(h.ctx)
		if !rep.Effective.DisplaySleep.DriftDetected {
			t.Fatalf("expected effective.display_sleep.drift_detected=true")
		}
		if len(h.disp.setCalls) != 2 || h.disp.setCalls[1] != 1 {
			t.Fatalf("expected displaysleep drift self-heal to 1, got %v", h.disp.setCalls)
		}
	})

	t.Run("display_set_and_restore_errors_do_not_block_disablesleep", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		h.disp.setErr = errors.New("pmset displaysleep write failed")
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		rep, err := h.eng.Reconcile(h.ctx)
		if err != nil {
			t.Fatalf("displaysleep error must not bubble as fatal disablesleep error: %v", err)
		}
		if !rep.Actual.SleepDisabled || !rep.Effective.Awake {
			t.Fatalf("displaysleep failure must keep disablesleep=1")
		}
		if rep.Effective.DisplaySleep.State != DisplaySleepError || rep.Effective.DisplaySleep.LastError == nil {
			t.Fatalf("expected display_sleep state=error with last_error, got %+v", rep.Effective.DisplaySleep)
		}

		// Recover set, then fail restore on Disable: disablesleep MUST still drop to 0, override stays active for retry.
		h.disp.setErr = nil
		_, _ = h.eng.Reconcile(h.ctx)
		h.disp.restoreErr = errors.New("restore failed")
		rep, _ = h.eng.Disable(h.ctx)
		if rep.Actual.SleepDisabled {
			t.Fatalf("restore failure must NOT block disablesleep=0")
		}
		if !h.ovStore.active || rep.Effective.DisplaySleep.State != DisplaySleepError {
			t.Fatalf("override active must remain true for retry on restore failure: active=%v disp=%+v", h.ovStore.active, rep.Effective.DisplaySleep)
		}

		// Next reconcile after pmset recovers completes restore.
		h.disp.restoreErr = nil
		rep, _ = h.eng.Reconcile(h.ctx)
		if h.ovStore.active || rep.Effective.DisplaySleep.State != DisplaySleepInactive {
			t.Fatalf("expected retry restore to succeed: active=%v disp=%+v", h.ovStore.active, rep.Effective.DisplaySleep)
		}
	})
}

func TestExternalDisplayUnplugDuringUnknownLidProbe(t *testing.T) {
	t.Run("closed_ext_true_to_unknown_ext_false_to_closed_ext_false_locks_once", func(t *testing.T) {
		h := newDisplayLockHarness(LidClosed, ptrBool(true))
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)
		if len(h.locker.calls) != 0 || len(h.disp.setCalls) != 0 {
			t.Fatalf("setup should not lock or override while external display attached")
		}

		// External display unplugged at the exact moment ioreg fails (LidUnknown).
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 95, LidState: LidUnknown, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 0 {
			t.Fatalf("must not lock while lid state is still unknown")
		}

		// Another unknown tick keeps the stashed unplug pending.
		h.clk.Advance(1 * time.Second)
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 0 {
			t.Fatalf("still unknown, must not lock yet")
		}

		// Lid confirmed closed with no external display -> consumes stashed unplug ONCE.
		h.clk.Advance(1 * time.Second)
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 95, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		rep, _ := h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 1 {
			t.Fatalf("expected 1 lock after confirming closed following unplug during unknown, got %v", h.locker.calls)
		}
		if len(h.disp.setCalls) != 1 || rep.Effective.DisplaySleep.State != DisplaySleepActive {
			t.Fatalf("expected displaysleep active, setCalls=%v disp=%+v", h.disp.setCalls, rep.Effective.DisplaySleep)
		}

		// Subsequent closed tick does NOT re-lock.
		h.clk.Advance(10 * time.Second)
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 1 {
			t.Fatalf("must not re-lock on subsequent closed reconcile, calls=%v", h.locker.calls)
		}
	})

	t.Run("cancelled_when_lid_opens", func(t *testing.T) {
		h := newDisplayLockHarness(LidClosed, ptrBool(true))
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 95, LidState: LidUnknown, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)

		// Lid opens -> cancels pending unplug.
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 95, LidState: LidOpen, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 0 {
			t.Fatalf("lid open must cancel pending unplug, calls=%v", h.locker.calls)
		}
	})

	t.Run("cancelled_when_external_display_replugged", func(t *testing.T) {
		h := newDisplayLockHarness(LidClosed, ptrBool(true))
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 95, LidState: LidUnknown, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)

		// Re-plugged before lid confirmed closed -> cancels pending unplug.
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 95, LidState: LidClosed, ExternalDisplay: ptrBool(true)})
		_, _ = h.eng.Reconcile(h.ctx)
		if len(h.locker.calls) != 0 {
			t.Fatalf("re-plugging external display must cancel pending unplug, calls=%v", h.locker.calls)
		}
	})
}

func TestProbeInterruptionDoesNotFabricateLidCloseEdge(t *testing.T) {
	h := newDisplayLockHarness(LidOpen, ptrBool(false))
	_, _ = h.eng.Init(h.ctx)
	_, _ = h.eng.Enable(h.ctx, OnAC, nil)

	// open -> unknown -> closed held for 2s: MUST NOT lock, MUST align displaysleep (spec §4.5.2).
	h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidUnknown, ExternalDisplay: ptrBool(false)})
	_, _ = h.eng.Reconcile(h.ctx)

	h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
	rep, _ := h.eng.Reconcile(h.ctx)
	h.clk.Advance(2 * time.Second)
	rep, _ = h.eng.Reconcile(h.ctx)

	if len(h.locker.calls) != 0 {
		t.Fatalf("open -> unknown -> closed must NOT trigger screen lock, calls=%v", h.locker.calls)
	}
	if len(h.disp.setCalls) != 1 || rep.Effective.DisplaySleep.State != DisplaySleepActive {
		t.Fatalf("open -> unknown -> closed must still align displaysleep, setCalls=%v disp=%+v", h.disp.setCalls, rep.Effective.DisplaySleep)
	}

	// Once continuous sampling resumes with LidOpen, a fresh open -> closed DOES lock after debounce.
	h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidOpen, ExternalDisplay: ptrBool(false)})
	_, _ = h.eng.Reconcile(h.ctx)
	h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
	_, _ = h.eng.Reconcile(h.ctx)
	h.clk.Advance(1500 * time.Millisecond)
	_, _ = h.eng.Reconcile(h.ctx)
	if len(h.locker.calls) != 1 {
		t.Fatalf("continuous open -> closed after recovery must lock once, calls=%v", h.locker.calls)
	}
}

func TestDisplayOverridePersistenceFailuresAndRetries(t *testing.T) {
	t.Run("save_override_failure_blocks_pmset_write_without_affecting_sleep_or_lock", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		h.ovStore.saveErr = errors.New("disk full")
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		rep, err := h.eng.Reconcile(h.ctx)
		if err != nil {
			t.Fatalf("override persistence error must not fail Reconcile: %v", err)
		}
		if len(h.disp.setCalls) != 0 {
			t.Fatalf("must NOT call SetDisplaySleepAll when SaveDisplayOverride(true) fails, got %v", h.disp.setCalls)
		}
		if rep.Effective.DisplaySleep.State != DisplaySleepError || rep.Effective.DisplaySleep.Managed || rep.Effective.DisplaySleep.LastError == nil {
			t.Fatalf("expected display_sleep state=error & managed=false, got %+v", rep.Effective.DisplaySleep)
		}
		if !rep.Actual.SleepDisabled || !rep.Effective.Awake {
			t.Fatalf("override save failure must NOT affect disablesleep=1")
		}
		if len(h.locker.calls) != 1 {
			t.Fatalf("override save failure must NOT block screen lock, calls=%v", h.locker.calls)
		}

		// Disk recovers -> next reconcile succeeds in persisting & applying displaysleep.
		h.ovStore.saveErr = nil
		rep, _ = h.eng.Reconcile(h.ctx)
		if len(h.disp.setCalls) != 1 || rep.Effective.DisplaySleep.State != DisplaySleepActive || !rep.Effective.DisplaySleep.Managed {
			t.Fatalf("expected override to succeed after store recovers: setCalls=%v disp=%+v", h.disp.setCalls, rep.Effective.DisplaySleep)
		}
	})

	t.Run("load_override_failure_retries_and_blocks_override_until_loaded", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		h.ovStore.loadErr = errors.New("temporary read error")
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		rep, _ := h.eng.Reconcile(h.ctx)

		if len(h.disp.setCalls) != 0 {
			t.Fatalf("must NOT override while baseline load failed, got %v", h.disp.setCalls)
		}
		if rep.Effective.DisplaySleep.State != DisplaySleepError || rep.Effective.DisplaySleep.Managed {
			t.Fatalf("expected error state while baseline unloaded, got %+v", rep.Effective.DisplaySleep)
		}
		if h.ovStore.loadCalls < 2 {
			t.Fatalf("expected load retries on subsequent reconciles, loadCalls=%d", h.ovStore.loadCalls)
		}

		// Store read recovers -> loads baseline and applies override.
		h.ovStore.loadErr = nil
		rep, _ = h.eng.Reconcile(h.ctx)
		if len(h.disp.setCalls) != 1 || rep.Effective.DisplaySleep.State != DisplaySleepActive {
			t.Fatalf("expected override after baseline load recovers: setCalls=%v disp=%+v", h.disp.setCalls, rep.Effective.DisplaySleep)
		}
	})

	t.Run("no_restorable_snapshot_blocks_enter_and_blocks_clearing_active_flag", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		h.ovStore.original = nil
		h.disp.profileErr = errors.New("pmset custom failed")
		h.disp.getErr = errors.New("pmset -g failed")
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		rep, _ := h.eng.Reconcile(h.ctx)
		if len(h.disp.setCalls) != 0 || h.ovStore.active || rep.Effective.DisplaySleep.State != DisplaySleepError {
			t.Fatalf("must not override without restorable snapshot: setCalls=%v active=%v disp=%+v", h.disp.setCalls, h.ovStore.active, rep.Effective.DisplaySleep)
		}

		// Now simulate active=true on disk with both preOverride and original == nil:
		// exiting override must NOT silently clear the active flag.
		h2 := newDisplayLockHarness(LidOpen, ptrBool(false))
		h2.ovStore.active = true
		h2.ovStore.original = nil
		h2.ovStore.preOverride = nil
		rep2, _ := h2.eng.Init(h2.ctx)
		if !h2.ovStore.active || h2.ovStore.saveCalls != 0 {
			t.Fatalf("exiting override without snapshot must NOT clear active flag: active=%v saveCalls=%d", h2.ovStore.active, h2.ovStore.saveCalls)
		}
		if rep2.Effective.DisplaySleep.State != DisplaySleepError {
			t.Fatalf("expected error state when exiting without snapshot, got %+v", rep2.Effective.DisplaySleep)
		}
	})

	t.Run("clear_flag_failure_retries_on_next_reconcile", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		_, _ = h.eng.Init(h.ctx)
		_, _ = h.eng.Enable(h.ctx, OnAC, nil)

		// Enter override cleanly.
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
		_, _ = h.eng.Reconcile(h.ctx)
		h.clk.Advance(1500 * time.Millisecond)
		_, _ = h.eng.Reconcile(h.ctx)
		if !h.ovStore.active || len(h.disp.setCalls) != 1 {
			t.Fatalf("setup failed")
		}

		// Open lid while SaveDisplayOverride(false, nil) fails.
		h.ovStore.saveErr = errors.New("read-only fs")
		h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidOpen, ExternalDisplay: ptrBool(false)})
		rep, _ := h.eng.Reconcile(h.ctx)
		if len(h.disp.restoreCalls) != 1 {
			t.Fatalf("expected RestoreDisplaySleepProfile called once")
		}
		if !h.ovStore.active || rep.Effective.DisplaySleep.State != DisplaySleepError {
			t.Fatalf("expected active flag retained & error state when clear fails: active=%v disp=%+v", h.ovStore.active, rep.Effective.DisplaySleep)
		}

		// Disk recovers -> next reconcile retries SaveDisplayOverride(false, nil) and clears error without re-restoring.
		h.ovStore.saveErr = nil
		rep, _ = h.eng.Reconcile(h.ctx)
		if h.ovStore.active || rep.Effective.DisplaySleep.State != DisplaySleepArmed {
			t.Fatalf("expected clear retry to succeed: active=%v disp=%+v", h.ovStore.active, rep.Effective.DisplaySleep)
		}
		if len(h.disp.restoreCalls) != 1 {
			t.Fatalf("clear retry should not redundantly re-call RestoreDisplaySleepProfile, got %d calls", len(h.disp.restoreCalls))
		}
	})
}

type blockingProbe struct {
	started chan struct{}
	once    sync.Once
}

func (b *blockingProbe) Snapshot(ctx context.Context) (SystemSnapshot, error) {
	b.once.Do(func() { close(b.started) })
	<-ctx.Done()
	return SystemSnapshot{}, ctx.Err()
}

type blockingPolicyProbe struct {
	started chan struct{}
	once    sync.Once
}

func (b *blockingPolicyProbe) GetScreenLockPolicy(ctx context.Context, _ *int) (ScreenLockPolicy, error) {
	b.once.Do(func() { close(b.started) })
	<-ctx.Done()
	return ScreenLockPolicy{Mode: ScreenLockUnknown}, ctx.Err()
}

func TestSlowProbesDoNotBlockControlRequests(t *testing.T) {
	t.Run("slow_system_probe_does_not_block_disable_config_or_lease_release", func(t *testing.T) {
		base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
		clk := &fakeClock{now: base}
		pwr := &fakePower{sleepDisabled: true}
		disp := newFakeDisplay(10, 5)
		blk := &blockingProbe{started: make(chan struct{})}

		eng := NewEngine(
			pwr,
			blk,
			clk,
			&fakeStore{},
			nil,
			WithDisplayController(disp),
			WithProbeTimeout(400*time.Millisecond),
		)
		defer eng.Close()

		// Start a Reconcile that blocks in Snapshot outside e.mu.
		recDone := make(chan struct{})
		go func() {
			_, _ = eng.Reconcile(context.Background())
			close(recDone)
		}()
		<-blk.started

		// Disable and ConfigGet must complete immediately without waiting for the 400ms probe!
		start := time.Now()
		_ = eng.ConfigGet()
		rep, err := eng.Disable(context.Background())
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("Disable failed: %v", err)
		}
		if elapsed > 150*time.Millisecond {
			t.Fatalf("Disable was blocked by slow probe (took %s)", elapsed)
		}
		if rep.Actual.SleepDisabled {
			t.Fatalf("Disable must turn off SleepDisabled immediately")
		}

		// Reconcile itself must finish cleanly via probeTimeout (not hang forever).
		select {
		case <-recDone:
		case <-time.After(2 * time.Second):
			t.Fatalf("Reconcile hung past ProbeTimeout")
		}
	})

	t.Run("slow_system_probe_does_not_block_expiry_or_lease_release", func(t *testing.T) {
		base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
		clk := &fakeClock{now: base}
		pwr := &fakePower{sleepDisabled: true}
		disp := newFakeDisplay(10, 5)
		blk := &blockingProbe{started: make(chan struct{})}
		exp := base.Add(time.Minute)
		st := &fakeStore{
			hasState: true,
			state: PersistedState{
				SchemaVersion:  SchemaVersion,
				Enabled:        true,
				On:             OnAC,
				MinBattery:     20,
				DisplaySleep:   1,
				LockOnLidClose: true,
				ExpiresAt:      &exp,
				UpdatedAt:      base,
			},
		}

		eng := NewEngine(
			pwr,
			blk,
			clk,
			st,
			nil,
			WithDisplayController(disp),
			WithProbeTimeout(400*time.Millisecond),
		)
		defer eng.Close()

		// Load persisted state via ConfigGet (fast, no probe), then start a hanging Reconcile.
		_ = eng.ConfigGet()
		recDone := make(chan struct{})
		go func() {
			_, _ = eng.Reconcile(context.Background())
			close(recDone)
		}()
		<-blk.started

		// Advance past expiry -> expiry Reconcile must turn off SleepDisabled immediately!
		clk.Advance(2 * time.Minute)
		start := time.Now()
		rep, err := eng.Reconcile(context.Background())
		if err != nil {
			t.Fatalf("expiry Reconcile error: %v", err)
		}
		if elapsed := time.Since(start); elapsed > 150*time.Millisecond {
			t.Fatalf("expiry Reconcile blocked by slow probe (took %s)", elapsed)
		}
		if rep.Actual.SleepDisabled || rep.Desired.Enabled {
			t.Fatalf("expected expired state & SleepDisabled=false, got %+v", rep)
		}

		// Also verify ReleaseLease fast-path when no demand remains.
		eng.mu.Lock()
		eng.leases["lease-1"] = &Lease{ID: "lease-1", PID: 123, Command: "test", StartedAt: base}
		eng.mu.Unlock()
		pwr.setExternal(true)

		start = time.Now()
		rep, err = eng.ReleaseLease(context.Background(), "lease-1")
		if err != nil {
			t.Fatalf("ReleaseLease error: %v", err)
		}
		if elapsed := time.Since(start); elapsed > 150*time.Millisecond {
			t.Fatalf("ReleaseLease blocked by slow probe (took %s)", elapsed)
		}
		if rep.Actual.SleepDisabled {
			t.Fatalf("expected SleepDisabled=false after ReleaseLease")
		}

		select {
		case <-recDone:
		case <-time.After(2 * time.Second):
			t.Fatalf("initial Reconcile hung past ProbeTimeout")
		}
	})

	t.Run("slow_policy_probe_does_not_block_disable_or_status_and_degrades_unknown", func(t *testing.T) {
		h := newDisplayLockHarness(LidOpen, ptrBool(false))
		blkPol := &blockingPolicyProbe{started: make(chan struct{})}
		h.eng = NewEngine(
			h.pwr,
			h.prb,
			h.clk,
			h.st,
			nil,
			WithDisplayController(h.disp),
			WithScreenLockPolicyProbe(blkPol),
			WithConsoleUserResolver(h.console),
			WithPolicyProbeTimeout(150*time.Millisecond),
		)
		defer h.eng.Close()

		_, _ = h.eng.Init(h.ctx)
		<-blkPol.started

		start := time.Now()
		rep, err := h.eng.Status(context.Background())
		if err != nil {
			t.Fatalf("Status error: %v", err)
		}
		if elapsed := time.Since(start); elapsed > 120*time.Millisecond {
			t.Fatalf("Status blocked too long on hanging policy probe: %s", elapsed)
		}
		if rep.Actual.ScreenLockPolicy.Mode != ScreenLockUnknown {
			t.Fatalf("expected unknown policy while hanging, got %+v", rep.Actual.ScreenLockPolicy)
		}

		start = time.Now()
		if _, err := h.eng.Disable(context.Background()); err != nil {
			t.Fatalf("Disable error: %v", err)
		}
		if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
			t.Fatalf("Disable blocked on hanging policy probe: %s", elapsed)
		}
	})
}

func TestScreenLockFallbackPolicyProbeErrorDegradesToDisplayOnly(t *testing.T) {
	h := newDisplayLockHarness(LidOpen, ptrBool(false))
	h.locker.err = errors.New("sac failed")
	h.polProbe.policy = ScreenLockPolicy{Mode: ScreenLockImmediate}
	h.polProbe.err = errors.New("sysadminctl exit status 1")
	_, _ = h.eng.Init(h.ctx)
	_, _ = h.eng.Enable(h.ctx, OnAC, nil)

	h.prb.set(SystemSnapshot{PowerSource: PowerAC, BatteryPercent: 90, LidState: LidClosed, ExternalDisplay: ptrBool(false)})
	_, _ = h.eng.Reconcile(h.ctx)
	h.clk.Advance(1500 * time.Millisecond)
	rep, _ := h.eng.Reconcile(h.ctx)

	lk := rep.Effective.LockOnLidClose
	if lk.LastOutcome == nil || *lk.LastOutcome != LockOutcomeFallbackDisplayOnly {
		t.Fatalf("expected fallback-display-only when policy probe fails, got %+v", lk)
	}
	if lk.FallbackWarning == nil || !strings.Contains(*lk.FallbackWarning, "无法读取系统锁屏策略") {
		t.Fatalf("expected password policy warning, got %v", lk.FallbackWarning)
	}
}
