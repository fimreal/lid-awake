package core

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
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
		{ThermalHeavy, true},
		{ThermalUnknown, true},
		{ThermalTrapping, false},
		{ThermalSleeping, false},
	}

	for _, tc := range cases {
		t.Run(string(tc.level), func(t *testing.T) {
			got := evalThermalGuardrail(SystemSnapshot{ThermalPressure: tc.level})
			if got != tc.pass {
				t.Fatalf("evalThermalGuardrail(%s) = %v, want %v", tc.level, got, tc.pass)
			}
			if gotOn := evalThermalGuardrailForMode(ThermalGuardrailOn, SystemSnapshot{ThermalPressure: tc.level}); gotOn != tc.pass {
				t.Fatalf("evalThermalGuardrailForMode(on, %s) = %v, want %v", tc.level, gotOn, tc.pass)
			}
			if gotOff := evalThermalGuardrailForMode(ThermalGuardrailOff, SystemSnapshot{ThermalPressure: tc.level}); !gotOff {
				t.Fatalf("evalThermalGuardrailForMode(off, %s) = %v, want true", tc.level, gotOff)
			}
		})
	}
}

func TestThermalGuardrailTriggersOnTrappingAndSleepingOnly(t *testing.T) {
	ctx := context.Background()

	// Heavy under default on mode must NOT warn, NOT trigger, and NOT lock (normal active throttling).
	t.Run("heavy_does_not_warn_or_trigger_when_on", func(t *testing.T) {
		f := newDisplayLockHarness(LidClosed, ptrBool(false))
		var logBuf bytes.Buffer
		f.eng.logger = log.New(&logBuf, "", 0)
		defer f.eng.Close()
		f.prb.set(SystemSnapshot{
			PowerSource:     PowerAC,
			BatteryPercent:  95,
			LidState:        LidClosed,
			ExternalDisplay: ptrBool(false),
			ThermalPressure: ThermalNominal,
		})
		if _, err := f.eng.Enable(ctx, OnAC, nil); err != nil {
			t.Fatalf("Enable error: %v", err)
		}
		f.prb.set(SystemSnapshot{
			PowerSource:     PowerAC,
			BatteryPercent:  95,
			LidState:        LidClosed,
			ExternalDisplay: ptrBool(false),
			ThermalPressure: ThermalHeavy,
		})
		rep, err := f.eng.Reconcile(ctx)
		if err != nil {
			t.Fatalf("Reconcile at heavy error: %v", err)
		}
		if !rep.Effective.Awake || rep.WillSleepOnLidClose || !f.pwr.sleepDisabled || f.disp.current != 1 {
			t.Fatalf("heavy must not interrupt keep-awake: awake=%v willSleep=%v sleepDisabled=%v disp=%d",
				rep.Effective.Awake, rep.WillSleepOnLidClose, f.pwr.sleepDisabled, f.disp.current)
		}
		if rep.Guardrails.Thermal.Active || !rep.Guardrails.Thermal.Enabled || rep.Effective.Reason != nil || !rep.Desired.Enabled {
			t.Fatalf("heavy must not trigger thermal lock: %+v", rep)
		}
		if logBuf.Len() != 0 {
			t.Fatalf("heavy must not log any thermal guardrail warning, got: %q", logBuf.String())
		}
	})

	for _, triggerLevel := range []ThermalPressure{ThermalTrapping, ThermalSleeping} {
		t.Run(string(triggerLevel), func(t *testing.T) {
			f := newDisplayLockHarness(LidClosed, ptrBool(false))
			var logBuf bytes.Buffer
			f.eng.logger = log.New(&logBuf, "", 0)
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

			// Thermal pressure spikes to Trapping / Sleeping -> warns, disables & locks.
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
			if !rep.Guardrails.Thermal.Supported || !rep.Guardrails.Thermal.Enabled || !rep.Guardrails.Thermal.Active || rep.Guardrails.Thermal.Pressure != triggerLevel {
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
			if !strings.Contains(logBuf.String(), "warning: thermal guardrail triggered at pressure="+string(triggerLevel)) {
				t.Fatalf("expected warn log on %s, got: %q", triggerLevel, logBuf.String())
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

	// Spike to Trapping -> trips & latches.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidClosed,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalTrapping,
	})
	rep, err = f.eng.Reconcile(ctx)
	if err != nil || rep.Effective.Awake || !rep.Guardrails.Thermal.Active {
		t.Fatalf("expected trapping to trigger and latch: rep=%+v err=%v", rep, err)
	}

	// Cooldown through heavy -> moderate -> nominal -> unknown: MUST stay locked (never auto-recover).
	for _, coolLevel := range []ThermalPressure{ThermalHeavy, ThermalModerate, ThermalNominal, ThermalUnknown} {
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

	// Explicit enable while STILL Trapping must immediately re-trigger and re-lock.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalTrapping,
	})
	rep, err = f.eng.Enable(ctx, OnAC, nil)
	if err != nil {
		t.Fatalf("Enable while trapping error: %v", err)
	}
	if rep.Effective.Awake || f.pwr.sleepDisabled || !rep.Guardrails.Thermal.Active || rep.Desired.Enabled {
		t.Fatalf("Enable while trapping must re-trigger lock: %+v", rep)
	}
	if rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonThermal {
		t.Fatalf("Enable while trapping reason = %v, want thermal", rep.Effective.Reason)
	}

	// Explicit enable after cooling below trapping (e.g. Heavy or Nominal) unlocks and resumes keep-awake.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalHeavy,
	})
	rep, err = f.eng.Enable(ctx, OnAC, nil)
	if err != nil {
		t.Fatalf("Enable after cooldown to heavy error: %v", err)
	}
	if !rep.Effective.Awake || !f.pwr.sleepDisabled || rep.Guardrails.Thermal.Active || !rep.Desired.Enabled {
		t.Fatalf("Enable after cooldown to heavy must unlock and resume: %+v", rep)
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

	// 1. Idle (enabled=false, no leases) experiencing transient trapping -> nominal must NOT prematurely lock.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ThermalPressure: ThermalTrapping,
	})
	rep, err := f.eng.Reconcile(ctx)
	if err != nil || rep.Guardrails.Thermal.Active {
		t.Fatalf("idle trapping should not prematurely lock: rep=%+v err=%v", rep, err)
	}

	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ThermalPressure: ThermalNominal,
	})
	acq, err := f.eng.AcquireLease(ctx, 2001, "idle-then-run", false)
	if err != nil || !acq.Awake {
		t.Fatalf("run after idle trapping->nominal should succeed: acq=%+v err=%v", acq, err)
	}
	_, _ = f.eng.ReleaseLease(ctx, acq.LeaseID)

	// 2. Persistent enable -> Trapping trips -> persisted state.Enabled=false -> simulated daemon restart at Nominal
	// MUST NOT auto-recover.
	dur := time.Hour
	if _, err := f.eng.Enable(ctx, OnAC, &dur); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidOpen,
		ThermalPressure: ThermalTrapping,
	})
	if _, err := f.eng.Reconcile(ctx); err != nil {
		t.Fatalf("Reconcile trapping: %v", err)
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

func TestThermalGuardrailOffNoWarnNoBlockingNoLocking(t *testing.T) {
	ctx := context.Background()
	f := newDisplayLockHarness(LidClosed, ptrBool(false))
	var logBuf bytes.Buffer
	f.eng.logger = log.New(&logBuf, "", 0)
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
	if err != nil || !rep.Effective.Awake || !f.pwr.sleepDisabled || f.disp.current != 1 {
		t.Fatalf("initial Enable failed: rep=%+v err=%v", rep, err)
	}
	origExpires := rep.Desired.ExpiresAt

	// Switch thermal-guardrail to off: must NOT alter enabled, on, expires_at, or active leases.
	cfg, err := f.eng.ConfigSetThermalGuardrail(ctx, ThermalGuardrailOff)
	if err != nil {
		t.Fatalf("ConfigSetThermalGuardrail(off): %v", err)
	}
	if cfg.ThermalGuardrail != ThermalGuardrailOff || !cfg.Enabled || cfg.On != OnAC || cfg.ExpiresAt == nil || !cfg.ExpiresAt.Equal(*origExpires) {
		t.Fatalf("ConfigSetThermalGuardrail(off) unexpectedly altered policy: %+v", cfg)
	}

	// Spike through heavy -> trapping -> sleeping: must NOT log any guardrail warn, keep want_awake=true,
	// thermal_locked=false, disablesleep=1, displaysleep=1, and persistent enabled=true.
	for _, level := range []ThermalPressure{ThermalHeavy, ThermalTrapping, ThermalSleeping} {
		f.prb.set(SystemSnapshot{
			PowerSource:     PowerAC,
			BatteryPercent:  95,
			LidState:        LidClosed,
			ExternalDisplay: ptrBool(false),
			ThermalPressure: level,
		})
		rep, err = f.eng.Reconcile(ctx)
		if err != nil {
			t.Fatalf("Reconcile at %s: %v", level, err)
		}
		if !rep.Effective.Awake || rep.WillSleepOnLidClose || !f.pwr.sleepDisabled {
			t.Fatalf("thermal-guardrail=off must keep awake at %s: awake=%v willSleep=%v sleepDisabled=%v",
				level, rep.Effective.Awake, rep.WillSleepOnLidClose, f.pwr.sleepDisabled)
		}
		if rep.Effective.Reason != nil {
			t.Fatalf("thermal-guardrail=off must not set reason at %s: got %v", level, *rep.Effective.Reason)
		}
		if !rep.Effective.DisplaySleep.Managed || f.disp.current != 1 {
			t.Fatalf("displaysleep must remain managed=1 at %s: managed=%v cur=%d", level, rep.Effective.DisplaySleep.Managed, f.disp.current)
		}
		if !rep.Guardrails.Thermal.Supported || rep.Guardrails.Thermal.Enabled || rep.Guardrails.Thermal.Active || rep.Guardrails.Thermal.Pressure != level {
			t.Fatalf("unexpected thermal state at %s: %+v", level, rep.Guardrails.Thermal)
		}
		if !rep.Desired.Enabled || rep.Desired.ExpiresAt == nil || !rep.Desired.ExpiresAt.Equal(*origExpires) || rep.Desired.ThermalGuardrail != ThermalGuardrailOff {
			t.Fatalf("desired policy modified unexpectedly at %s: %+v", level, rep.Desired)
		}
		if !f.st.state.Enabled || f.st.state.ThermalGuardrail != ThermalGuardrailOff {
			t.Fatalf("persisted state modified unexpectedly at %s: %+v", level, f.st.state)
		}
		if logBuf.Len() != 0 {
			t.Fatalf("thermal-guardrail=off must not log any guardrail warn at %s, got:\n%s", level, logBuf.String())
		}
	}

	// Power/battery guardrails must STILL apply while thermal-guardrail=off.
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerBattery,
		BatteryPercent:  80,
		LidState:        LidClosed,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalTrapping,
	})
	rep, err = f.eng.Reconcile(ctx)
	if err != nil {
		t.Fatalf("Reconcile on battery: %v", err)
	}
	if rep.Effective.Awake || f.pwr.sleepDisabled || rep.Effective.Reason == nil || *rep.Effective.Reason != ReasonOnBattery {
		t.Fatalf("power guardrail must still block on battery: rep=%+v sleepDisabled=%v", rep, f.pwr.sleepDisabled)
	}
	if rep.Guardrails.Thermal.Active {
		t.Fatalf("thermal_locked must stay false while off: %+v", rep.Guardrails.Thermal)
	}
}

func TestThermalGuardrailSwitchTransitionsAndLockClearing(t *testing.T) {
	ctx := context.Background()
	f := newDisplayLockHarness(LidClosed, ptrBool(false))
	defer f.eng.Close()

	// Invalid mode must be rejected.
	if _, err := f.eng.ConfigSetThermalGuardrail(ctx, ThermalGuardrailMode("true")); !errors.Is(err, ErrInvalidArg) {
		t.Fatalf("expected ErrInvalidArg for invalid mode, got %v", err)
	}

	// 1. Trigger lock under default on mode at Trapping (persistent policy only, no active leases).
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidClosed,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalNominal,
	})
	if _, err := f.eng.Enable(ctx, OnAC, nil); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	f.prb.set(SystemSnapshot{
		PowerSource:     PowerAC,
		BatteryPercent:  90,
		LidState:        LidClosed,
		ExternalDisplay: ptrBool(false),
		ThermalPressure: ThermalTrapping,
	})
	rep, err := f.eng.Reconcile(ctx)
	if err != nil || !rep.Guardrails.Thermal.Active || rep.Desired.Enabled {
		t.Fatalf("expected locked & disabled after trapping: rep=%+v err=%v", rep, err)
	}

	// 2. Switch on -> off clears in-memory thermalLocked WITHOUT auto-enabling persistent policy.
	cfg, err := f.eng.ConfigSetThermalGuardrail(ctx, ThermalGuardrailOff)
	if err != nil {
		t.Fatalf("ConfigSetThermalGuardrail(off): %v", err)
	}
	if cfg.Enabled || cfg.ThermalGuardrail != ThermalGuardrailOff {
		t.Fatalf("on->off must not auto-enable: %+v", cfg)
	}
	rep, err = f.eng.Status(ctx)
	if err != nil {
		t.Fatalf("Status after on->off: %v", err)
	}
	if rep.Guardrails.Thermal.Active || rep.Guardrails.Thermal.Enabled || rep.Desired.Enabled || rep.Effective.Awake || rep.Effective.Reason != nil {
		t.Fatalf("expected lock cleared and still disabled after on->off: %+v", rep)
	}

	// 3. User can now explicitly enable even while pressure is still Trapping!
	rep, err = f.eng.Enable(ctx, OnAC, nil)
	if err != nil {
		t.Fatalf("Enable while off+trapping: %v", err)
	}
	if !rep.Effective.Awake || !f.pwr.sleepDisabled || !rep.Desired.Enabled || rep.Guardrails.Thermal.Active {
		t.Fatalf("Enable under off+trapping should succeed without locking: %+v", rep)
	}

	// 4. Switch off -> on while demand_awake && trapping immediately triggers guardrail & locks.
	cfg, err = f.eng.ConfigSetThermalGuardrail(ctx, ThermalGuardrailOn)
	if err != nil {
		t.Fatalf("ConfigSetThermalGuardrail(on): %v", err)
	}
	if cfg.ThermalGuardrail != ThermalGuardrailOn || cfg.Enabled {
		t.Fatalf("off->on while trapping should trigger lock and persist enabled=false: %+v", cfg)
	}
	rep, err = f.eng.Status(ctx)
	if err != nil {
		t.Fatalf("Status after off->on: %v", err)
	}
	if rep.Effective.Awake || f.pwr.sleepDisabled || f.disp.current != 10 || !rep.Guardrails.Thermal.Active || !rep.Guardrails.Thermal.Enabled {
		t.Fatalf("off->on while trapping must enforce guardrail immediately: rep=%+v sleepDisabled=%v disp=%d", rep, f.pwr.sleepDisabled, f.disp.current)
	}

	// 5. With an active run lease while thermally locked, switching on -> off clears lock
	// and allows the active lease to resume keep-awake without auto-enabling persistent policy.
	acq, err := f.eng.AcquireLease(ctx, 3001, "remote-agent", true)
	if err != nil || acq.Awake {
		t.Fatalf("lease while locked should be blocked: acq=%+v err=%v", acq, err)
	}
	if _, err := f.eng.ConfigSetThermalGuardrail(ctx, ThermalGuardrailOff); err != nil {
		t.Fatalf("ConfigSetThermalGuardrail(off) with active lease: %v", err)
	}
	rep, err = f.eng.Status(ctx)
	if err != nil {
		t.Fatalf("Status with lease after on->off: %v", err)
	}
	if rep.Desired.Enabled || !rep.Effective.Awake || !f.pwr.sleepDisabled || rep.Guardrails.Thermal.Active {
		t.Fatalf("active lease should resume after on->off without auto-enabling policy: %+v", rep)
	}
	_, _ = f.eng.ReleaseLease(ctx, acq.LeaseID)
}
