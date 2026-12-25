package core

import (
	"context"
	"testing"
	"time"
)

func TestEvalThermalGuardrailLevelMatrix(t *testing.T) {
	cases := []struct {
		level ThermalPressure
		pass  bool
	}{
		{ThermalNominal, true},
		{ThermalModerate, true},
		{ThermalUnknown, true},
		{ThermalHeavy, false},
		{ThermalTrapping, false},
		{ThermalSleeping, false},
	}

	for _, tc := range cases {
		t.Run(string(tc.level), func(t *testing.T) {
			got := evalThermalGuardrail(SystemSnapshot{ThermalPressure: tc.level})
			if got != tc.pass {
				t.Fatalf("evalThermalGuardrail(%s) = %v, want %v", tc.level, got, tc.pass)
			}
		})
	}
}

func TestThermalGuardrailTriggersOnHeavyTrappingSleeping(t *testing.T) {
	ctx := context.Background()

	for _, triggerLevel := range []ThermalPressure{ThermalHeavy, ThermalTrapping, ThermalSleeping} {
		t.Run(string(triggerLevel), func(t *testing.T) {
			f := newDisplayLockHarness(LidClosed, ptrBool(false))
			defer f.eng.Close()
			f.prb.set(SystemSnapshot{
				PowerSource:     PowerAC,
				BatteryPercent:  95,
				LidState:        LidClosed,
				ExternalDisplay: ptrBool(false),
				ThermalPressure: ThermalNominal,
			})

			dur := 2 * time.Hour
			rep, err := f.eng.Enable(ctx, OnAC, &dur)
			if err != nil {
				t.Fatalf("Enable error: %v", err)
			}
			if !rep.Effective.Awake || !f.pwr.sleepDisabled {
				t.Fatalf("expected awake before thermal spike, got %+v", rep.Effective)
			}
			if !rep.Effective.DisplaySleep.Managed || f.disp.current != 1 {
				t.Fatalf("expected displaysleep overridden to 1 while lid closed, got managed=%v current=%d", rep.Effective.DisplaySleep.Managed, f.disp.current)
			}

			// Thermal pressure spikes to Heavy / Trapping / Sleeping.
			f.prb.set(SystemSnapshot{
				PowerSource:     PowerAC,
				BatteryPercent:  95,
				LidState:        LidClosed,
				ExternalDisplay: ptrBool(false),
				ThermalPressure: triggerLevel,
			})
			rep, err = f.eng.Reconcile(ctx)
			if err != nil {
				t.Fatalf("Reconcile error: %v", err)
			}

			if rep.Effective.Awake || !rep.WillSleepOnLidClose || f.pwr.sleepDisabled {
				t.Fatalf("expected disablesleep=0 on %s, got awake=%v willSleep=%v sleepDisabled=%v",
					triggerLevel, rep.Effective.Awake, rep.WillSleepOnLidClose, f.pwr.sleepDisabled)
			}
			if rep.Effective.DisplaySleep.Managed || len(f.disp.restoreCalls) == 0 || f.disp.current != 10 {
				t.Fatalf("expected displaysleep restored to original 10 on %s, got managed=%v restores=%v current=%d",
					triggerLevel, rep.Effective.DisplaySleep.Managed, f.disp.restoreCalls, f.disp.current)
			}
			if rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonThermal {
				t.Fatalf("expected reason=thermal, got %v", rep.Effective.Reason)
			}
			if !rep.Guardrails.Thermal.Supported || !rep.Guardrails.Thermal.Active || rep.Guardrails.Thermal.Pressure != triggerLevel {
				t.Fatalf("unexpected thermal guardrail state: %+v", rep.Guardrails.Thermal)
			}
			if rep.Actual.ThermalPressure != triggerLevel {
				t.Fatalf("actual.thermal_pressure = %s, want %s", rep.Actual.ThermalPressure, triggerLevel)
			}
			if rep.Desired.Enabled || rep.Desired.ExpiresAt != nil {
				t.Fatalf("expected persistent policy turned off & expires_at cleared, got %+v", rep.Desired)
			}
			if f.st.state.Enabled || f.st.state.ExpiresAt != nil {
				t.Fatalf("expected state.json persisted with enabled=false & expires_at=nil, got %+v", f.st.state)
			}
		})
	}
}

func TestThermalGuardrailLatchNoAutoRecoveryAndUnlock(t *testing.T) {
	ctx := context.Background()
	f := newDisplayLockHarness(LidClosed, ptrBool(false))
	defer f.eng.Close()
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidClosed,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalModerate, // Moderate must pass!
	})

	rep, err := f.eng.Enable(ctx, OnAC, nil)
	if err != nil {
		t.Fatalf("Enable at moderate error: %v", err)
	}
	if !rep.Effective.Awake || !f.pwr.sleepDisabled || rep.Guardrails.Thermal.Active {
		t.Fatalf("moderate should not trigger thermal guardrail: %+v", rep)
	}

	// Unknown before locking must fail-safe pass without locking.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidClosed,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalUnknown,
	})
	rep, err = f.eng.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile at unknown error: %v", err)
	}
	if !rep.Effective.Awake || rep.Guardrails.Thermal.Active || rep.Actual.ThermalPressure != ThermalUnknown {
		t.Fatalf("unknown while unlocked must fail-safe pass: %+v", rep)
	}

	// Spike to Heavy -> trips & latches.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidClosed,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalHeavy,
	})
	rep, err = f.eng.Reconcile(ctx)
	if err != nil || rep.Effective.Awake || !rep.Guardrails.Thermal.Active {
		t.Fatalf("expected heavy to trigger and latch: rep=%+v err=%v", rep, err)
	}

	// Cooldown through moderate -> nominal -> unknown: MUST stay locked (never auto-recover).
	for _, coolLevel := range []ThermalPressure{ThermalModerate, ThermalNominal, ThermalUnknown} {
		f.prb.set(SystemSnapshot{
			PowerSource:     PowerAC,
			BatteryPercent:  90,
			LidState:        LidClosed,
			ExternalDisplay: ptrBool(false),
			ThermalPressure: coolLevel,
		})
		rep, err = f.eng.Reconcile(ctx)
		if err != nil {
			t.Fatalf("Reconcile at %s error: %v", coolLevel, err)
		}
		if rep.Effective.Awake || f.pwr.sleepDisabled || !rep.Guardrails.Thermal.Active {
			t.Fatalf("thermal guardrail must NOT auto-recover at %s: awake=%v sleepDisabled=%v active=%v",
				coolLevel, rep.Effective.Awake, f.pwr.sleepDisabled, rep.Guardrails.Thermal.Active)
		}
		if rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonThermal {
			t.Fatalf("reason at %s = %v, want thermal", coolLevel, rep.Effective.Reason)
		}
		if rep.Guardrails.Thermal.Pressure != coolLevel {
			t.Fatalf("pressure = %s, want %s", rep.Guardrails.Thermal.Pressure, coolLevel)
		}
	}

	// External drift setting SleepDisabled=true while locked must be forced back to 0.
	f.pwr.setExternal(true)
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalNominal,
	})
	rep, err = f.eng.Reconcile(ctx)
	if err != nil || f.pwr.sleepDisabled || !rep.Guardrails.Thermal.Active {
		t.Fatalf("reconcile must force disablesleep=0 while thermally locked: sleepDisabled=%v active=%v err=%v",
			f.pwr.sleepDisabled, rep.Guardrails.Thermal.Active, err)
	}

	// config set must NOT clear thermal lock.
	if _, err := f.eng.ConfigSetMinBattery(ctx, 25); err != nil {
		t.Fatalf("ConfigSetMinBattery: %v", err)
	}
	if _, err := f.eng.ConfigSetDisplaySleep(ctx, 2); err != nil {
		t.Fatalf("ConfigSetDisplaySleep: %v", err)
	}
	if _, err := f.eng.ConfigSetLockOnLidClose(ctx, false); err != nil {
		t.Fatalf("ConfigSetLockOnLidClose: %v", err)
	}
	rep, _ = f.eng.Status(ctx)
	if !rep.Guardrails.Thermal.Active || rep.Effective.Awake {
		t.Fatalf("config set must not unlock thermal guardrail: %+v", rep)
	}

	// Explicit enable while STILL Heavy must immediately re-trigger and re-lock.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalHeavy,
	})
	rep, err = f.eng.Enable(ctx, OnAC, nil)
	if err != nil {
		t.Fatalf("Enable while heavy error: %v", err)
	}
	if rep.Effective.Awake || f.pwr.sleepDisabled || !rep.Guardrails.Thermal.Active || rep.Desired.Enabled {
		t.Fatalf("Enable while heavy must re-trigger lock: %+v", rep)
	}
	if rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonThermal {
		t.Fatalf("Enable while heavy reason = %v, want thermal", rep.Effective.Reason)
	}

	// Explicit enable after cooling to Nominal unlocks and resumes keep-awake.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalNominal,
	})
	rep, err = f.eng.Enable(ctx, OnAC, nil)
	if err != nil {
		t.Fatalf("Enable after cooldown error: %v", err)
	}
	if !rep.Effective.Awake || !f.pwr.sleepDisabled || rep.Guardrails.Thermal.Active || !rep.Desired.Enabled {
		t.Fatalf("Enable after cooldown must unlock and resume: %+v", rep)
	}
}

func TestThermalGuardrailGlobalCannotBeBypassedByRunLeases(t *testing.T) {
	ctx := context.Background()
	f := newDisplayLockHarness(LidClosed, ptrBool(false))
	defer f.eng.Close()
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerBattery,
		BatteryPercent:  80,
		LidState:        LidClosed,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalNominal,
	})

	// Run lease with aggressive policy overrides (--on battery, --display-sleep 2, --lock-on-lid-close off).
	onBatt := OnBattery
	ds2 := 2
	lockOff := false
	acq, err := f.eng.AcquireLeaseWithPolicy(ctx, 1001, "make -j8", false, 501, LeasePolicy{
		On:             &onBatt,
		DisplaySleep:   &ds2,
		LockOnLidClose: &lockOff,
	})
	if err != nil || !acq.Awake || !f.pwr.sleepDisabled || f.disp.current != 2 {
		t.Fatalf("initial lease acquire failed: acq=%+v err=%v sleepDisabled=%v disp=%d",
			acq, err, f.pwr.sleepDisabled, f.disp.current)
	}

	// Thermal spikes to Trapping -> global guardrail shuts down disablesleep & restores displaysleep.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerBattery,
		BatteryPercent:  80,
		LidState:        LidClosed,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalTrapping,
	})
	rep, err := f.eng.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile error: %v", err)
	}
	if rep.Effective.Awake || f.pwr.sleepDisabled || f.disp.current != 10 {
		t.Fatalf("thermal guardrail must override active run lease: awake=%v sleepDisabled=%v disp=%d",
			rep.Effective.Awake, f.pwr.sleepDisabled, f.disp.current)
	}
	if !rep.Guardrails.Thermal.Active || rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonThermal {
		t.Fatalf("expected active thermal lock & reason=thermal, got %+v", rep)
	}

	// Temperature cools back to Nominal: existing lease MUST stay blocked.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidClosed,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalNominal,
	})
	rep, err = f.eng.Reconcile(ctx)
	if err != nil || rep.Effective.Awake || f.pwr.sleepDisabled || !rep.Guardrails.Thermal.Active {
		t.Fatalf("existing lease must stay blocked after cooldown: awake=%v sleepDisabled=%v active=%v",
			rep.Effective.Awake, f.pwr.sleepDisabled, rep.Guardrails.Thermal.Active)
	}

	// New run lease started while locked MUST also be blocked (cannot bypass global guardrail).
	acq2, err := f.eng.AcquireLeaseWithPolicy(ctx, 1002, "another-job", true, 501, LeasePolicy{
		On: &onBatt,
	})
	if err != nil {
		t.Fatalf("AcquireLeaseWithPolicy 2 error: %v", err)
	}
	if acq2.Awake || f.pwr.sleepDisabled || acq2.Reason == nil || *acq2.Reason != ReasonThermal {
		t.Fatalf("new run lease must be blocked by thermal lock: acq2=%+v sleepDisabled=%v", acq2, f.pwr.sleepDisabled)
	}

	// Disable while active leases exist MUST NOT clear thermal lock (must not re-activate leases).
	rep, err = f.eng.Disable(ctx)
	if err != nil {
		t.Fatalf("Disable with active leases error: %v", err)
	}
	if rep.Effective.Awake || f.pwr.sleepDisabled || !rep.Guardrails.Thermal.Active {
		t.Fatalf("disable with active leases must keep thermal lock: awake=%v sleepDisabled=%v active=%v",
			rep.Effective.Awake, f.pwr.sleepDisabled, rep.Guardrails.Thermal.Active)
	}

	// Release all leases: lock still visible in status until explicit enable or disable with no leases.
	_, _ = f.eng.ReleaseLease(ctx, acq.LeaseID)
	_, _ = f.eng.ReleaseLease(ctx, acq2.LeaseID)
	rep, _ = f.eng.Status(ctx)
	if !rep.Guardrails.Thermal.Active || rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonThermal {
		t.Fatalf("expected thermal lock to remain after leases exit until explicit action: %+v", rep)
	}

	// Disable with NO active leases clears the in-memory lock while keeping enabled=false.
	rep, err = f.eng.Disable(ctx)
	if err != nil {
		t.Fatalf("Disable with no leases error: %v", err)
	}
	if rep.Guardrails.Thermal.Active || rep.Desired.Enabled || rep.Effective.Awake {
		t.Fatalf("disable with no leases should clear lock and keep disabled: %+v", rep)
	}

	// Now a fresh run lease at Nominal succeeds.
	acq3, err := f.eng.AcquireLease(ctx, 1003, "post-cooldown", false)
	if err != nil || !acq3.Awake || !f.pwr.sleepDisabled {
		t.Fatalf("fresh lease after disable unlock should succeed at nominal: acq3=%+v err=%v", acq3, err)
	}
}

func TestThermalGuardrailIdleHeavyAndRestartNonAutoRecovery(t *testing.T) {
	ctx := context.Background()
	f := newDisplayLockHarness(LidOpen, ptrBool(false))
	defer f.eng.Close()

	// 1. Idle (enabled=false, no leases) experiencing transient heavy -> nominal must NOT prematurely lock.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ThermalPressure: ThermalHeavy,
	})
	rep, err := f.eng.Reconcile(ctx)
	if err != nil || rep.Guardrails.Thermal.Active {
		t.Fatalf("idle heavy should not prematurely lock: rep=%+v err=%v", rep, err)
	}

	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ThermalPressure: ThermalNominal,
	})
	acq, err := f.eng.AcquireLease(ctx, 2001, "idle-then-run", false)
	if err != nil || !acq.Awake {
		t.Fatalf("run after idle heavy->nominal should succeed: acq=%+v err=%v", acq, err)
	}
	_, _ = f.eng.ReleaseLease(ctx, acq.LeaseID)

	// 2. Persistent enable -> Heavy trips -> persisted state.Enabled=false -> simulated daemon restart at Nominal
	// MUST NOT auto-recover.
	dur := time.Hour
	if _, err := f.eng.Enable(ctx, OnAC, &dur); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ThermalPressure: ThermalHeavy,
	})
	if _, err := f.eng.Reconcile(ctx); err != nil {
		t.Fatalf("Reconcile heavy: %v", err)
	}

	// Simulate daemon restart with same StateStore and Nominal pressure.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ThermalPressure: ThermalNominal,
	})
	restarted := NewEngine(f.pwr, f.prb, f.clk, f.st, nil)
	defer restarted.Close()
	rep, err = restarted.Init(ctx)
	if err != nil {
		t.Fatalf("restarted Init: %v", err)
	}
	if rep.Desired.Enabled || rep.Effective.Awake || f.pwr.sleepDisabled {
		t.Fatalf("daemon restart after thermal shutdown must NOT auto-recover: %+v", rep)
	}
}
