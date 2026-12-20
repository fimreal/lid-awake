package sys

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
)

type mockRunner struct {
	calls   []string
	handler func(name string, args []string) ([]byte, error)
}

func (m *mockRunner) Run(_ context.Context, name string, args []string) (int, error) {
	_, err := m.Output(context.Background(), name, args...)
	if err != nil {
		return 1, err
	}
	return 0, nil
}

func (m *mockRunner) Output(_ context.Context, name string, args ...string) ([]byte, error) {
	cmdLine := name + " " + strings.Join(args, " ")
	m.calls = append(m.calls, strings.TrimSpace(cmdLine))
	if m.handler != nil {
		return m.handler(name, args)
	}
	return nil, nil
}

func TestPMSetDisplayController(t *testing.T) {
	ctx := context.Background()

	t.Run("get_profile_and_restore_diff", func(t *testing.T) {
		r := &mockRunner{
			handler: func(name string, args []string) ([]byte, error) {
				if name == "pmset" && len(args) == 2 && args[0] == "-g" && args[1] == "custom" {
					return []byte(readFixture(t, "pmset_g_custom_diff.txt")), nil
				}
				return nil, nil
			},
		}
		dc := NewPMSetDisplayController(r)
		prof, err := dc.GetDisplaySleepProfile(ctx)
		if err != nil {
			t.Fatalf("GetDisplaySleepProfile: %v", err)
		}
		if prof.AC != 15 || prof.Battery != 5 {
			t.Fatalf("got %+v, want {AC:15 Battery:5}", prof)
		}

		if err := dc.SetDisplaySleepAll(ctx, 1); err != nil {
			t.Fatalf("SetDisplaySleepAll: %v", err)
		}
		if err := dc.RestoreDisplaySleepProfile(ctx, prof); err != nil {
			t.Fatalf("RestoreDisplaySleepProfile diff: %v", err)
		}
		if err := dc.RestoreDisplaySleepProfile(ctx, core.DisplaySleepProfile{AC: 10, Battery: 10}); err != nil {
			t.Fatalf("RestoreDisplaySleepProfile equal: %v", err)
		}
		if err := dc.DisplaySleepNow(ctx); err != nil {
			t.Fatalf("DisplaySleepNow: %v", err)
		}

		wantCalls := []string{
			"pmset -g custom",
			"pmset -a displaysleep 1",
			"pmset -c displaysleep 15",
			"pmset -b displaysleep 5",
			"pmset -a displaysleep 10",
			"pmset displaysleepnow",
		}
		if len(r.calls) != len(wantCalls) {
			t.Fatalf("calls = %v, want %v", r.calls, wantCalls)
		}
		for i, want := range wantCalls {
			if r.calls[i] != want {
				t.Fatalf("call[%d] = %q, want %q", i, r.calls[i], want)
			}
		}
	})

	t.Run("get_profile_fallback_to_pmset_g", func(t *testing.T) {
		r := &mockRunner{
			handler: func(name string, args []string) ([]byte, error) {
				if len(args) == 2 && args[1] == "custom" {
					return []byte(readFixture(t, "pmset_g_custom_missing_ac.txt")), nil
				}
				return []byte(readFixture(t, "pmset_g_disabled_0.txt")), nil
			},
		}
		dc := NewPMSetDisplayController(r)
		prof, err := dc.GetDisplaySleepProfile(ctx)
		if err != nil {
			t.Fatalf("GetDisplaySleepProfile fallback: %v", err)
		}
		if prof.AC != 10 || prof.Battery != 5 {
			t.Fatalf("got %+v, want {AC:10 Battery:5}", prof)
		}
	})
}

func TestConsoleUserAndScreenLockerAndPolicyProbe(t *testing.T) {
	ctx := context.Background()

	// Active console user UID 502.
	r := &mockRunner{
		handler: func(name string, args []string) ([]byte, error) {
			return []byte("502\n"), nil
		},
	}
	res := NewMacConsoleUserResolver(r)
	uid, loggedIn, err := res.ActiveConsoleUID(ctx)
	if err != nil || !loggedIn || uid != 502 {
		t.Fatalf("got (%d, %v, %v), want (502, true, nil)", uid, loggedIn, err)
	}

	// Login window (UID 0).
	r.handler = func(name string, args []string) ([]byte, error) {
		return []byte("0\n"), nil
	}
	uid, loggedIn, err = res.ActiveConsoleUID(ctx)
	if err != nil || loggedIn || uid != 0 {
		t.Fatalf("loginwindow: got (%d, %v, %v), want (0, false, nil)", uid, loggedIn, err)
	}

	// LaunchctlScreenLocker executes fixed `launchctl asuser <uid> <bin> __lock-screen`.
	lockRunner := &mockRunner{}
	locker := NewLaunchctlScreenLocker("/opt/homebrew/bin/lid-awake", lockRunner)
	if err := locker.LockImmediate(ctx, 502); err != nil {
		t.Fatalf("LockImmediate: %v", err)
	}
	if len(lockRunner.calls) != 1 || lockRunner.calls[0] != "launchctl asuser 502 /opt/homebrew/bin/lid-awake __lock-screen" {
		t.Fatalf("unexpected lock command: %v", lockRunner.calls)
	}

	// MacScreenLockPolicyProbe as root uses `launchctl asuser <uid> /usr/sbin/sysadminctl -screenLock status`.
	polRunner := &mockRunner{
		handler: func(name string, args []string) ([]byte, error) {
			return []byte(readFixture(t, "sysadminctl_delay_60s.txt")), nil
		},
	}
	polProbe := NewMacScreenLockPolicyProbe(polRunner)
	polProbe.euidFn = func() int { return 0 }
	u := 502
	policy, err := polProbe.GetScreenLockPolicy(ctx, &u)
	if err != nil || policy.Mode != core.ScreenLockDelay || policy.DelaySeconds != 60 {
		t.Fatalf("root policy probe = (%+v, %v)", policy, err)
	}
	if len(polRunner.calls) != 1 || polRunner.calls[0] != "launchctl asuser 502 /usr/sbin/sysadminctl -screenLock status" {
		t.Fatalf("unexpected root policy command: %v", polRunner.calls)
	}

	// Non-root runs sysadminctl directly.
	polRunner.calls = nil
	polProbe.euidFn = func() int { return 502 }
	_, err = polProbe.GetScreenLockPolicy(ctx, &u)
	if err != nil {
		t.Fatalf("non-root policy probe error: %v", err)
	}
	if len(polRunner.calls) != 1 || polRunner.calls[0] != "/usr/sbin/sysadminctl -screenLock status" {
		t.Fatalf("unexpected non-root policy command: %v", polRunner.calls)
	}
}

func TestMacSystemProbeExternalDisplayFailSafe(t *testing.T) {
	ctx := context.Background()
	r := &mockRunner{
		handler: func(name string, args []string) ([]byte, error) {
			switch name {
			case "pmset":
				return []byte(readFixture(t, "pmset_batt_ac_not_charging.txt")), nil
			case "ioreg":
				return []byte(readFixture(t, "ioreg_clamshell_open.txt")), nil
			case "system_profiler":
				return nil, errors.New("system_profiler timed out")
			}
			return nil, nil
		},
	}
	probe := NewMacSystemProbe(r)
	snap, err := probe.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot should succeed even when system_profiler fails: %v", err)
	}
	if snap.ExternalDisplay != nil {
		t.Fatalf("expected ExternalDisplay=nil on system_profiler failure, got %v", *snap.ExternalDisplay)
	}
	if snap.PowerSource != core.PowerAC || snap.LidState != core.LidOpen {
		t.Fatalf("unexpected snap: %+v", snap)
	}
}
