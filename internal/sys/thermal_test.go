package sys

import (
	"context"
	"errors"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
)

func TestMacSystemProbeThermalPressure(t *testing.T) {
	ctx := context.Background()

	t.Run("maps_all_native_levels", func(t *testing.T) {
		levels := []struct {
			fixture string
			want    core.ThermalPressure
		}{
			{"notifyutil_thermal_nominal.txt", core.ThermalNominal},
			{"notifyutil_thermal_moderate.txt", core.ThermalModerate},
			{"notifyutil_thermal_heavy.txt", core.ThermalHeavy},
			{"notifyutil_thermal_trapping.txt", core.ThermalTrapping},
			{"notifyutil_thermal_sleeping.txt", core.ThermalSleeping},
		}

		for _, tc := range levels {
			t.Run(string(tc.want), func(t *testing.T) {
				r := &mockRunner{
					handler: func(name string, args []string) ([]byte, error) {
						switch name {
						case "pmset":
							return []byte(readFixture(t, "pmset_batt_ac_not_charging.txt")), nil
						case "ioreg":
							return []byte(readFixture(t, "ioreg_clamshell_open.txt")), nil
						case "notifyutil":
							if len(args) != 2 || args[0] != "-g" || args[1] != ThermalPressureNotifyKey {
								t.Errorf("unexpected notifyutil args: %v", args)
							}
							return []byte(readFixture(t, tc.fixture)), nil
						case "system_profiler":
							return []byte(readFixture(t, "system_profiler_builtin_only.json")), nil
						}
						return nil, nil
					},
				}
				probe := NewMacSystemProbe(r)
				snap, err := probe.Snapshot(ctx)
				if err != nil {
					t.Fatalf("Snapshot error: %v", err)
				}
				if snap.ThermalPressure != tc.want {
					t.Fatalf("ThermalPressure = %v, want %v", snap.ThermalPressure, tc.want)
				}
			})
		}
	})

	t.Run("command_error_degrades_to_unknown", func(t *testing.T) {
		r := &mockRunner{
			handler: func(name string, args []string) ([]byte, error) {
				switch name {
				case "pmset":
					return []byte(readFixture(t, "pmset_batt_ac_not_charging.txt")), nil
				case "ioreg":
					return []byte(readFixture(t, "ioreg_clamshell_open.txt")), nil
				case "notifyutil":
					return []byte("com.apple.system.thermalpressurelevel 2\n"), errors.New("notifyutil exit status 1")
				case "system_profiler":
					return []byte(readFixture(t, "system_profiler_builtin_only.json")), nil
				}
				return nil, nil
			},
		}
		probe := NewMacSystemProbe(r)
		snap, err := probe.Snapshot(ctx)
		if err != nil {
			t.Fatalf("Snapshot should succeed even when notifyutil fails: %v", err)
		}
		if snap.ThermalPressure != core.ThermalUnknown {
			t.Fatalf("ThermalPressure = %v, want unknown", snap.ThermalPressure)
		}
		if snap.PowerSource != core.PowerAC || snap.LidState != core.LidOpen {
			t.Fatalf("other probe fields affected: %+v", snap)
		}
	})

	t.Run("timeout_degrades_to_unknown_without_blocking", func(t *testing.T) {
		r := &ctxMockRunner{
			handler: func(ctx context.Context, name string, args []string) ([]byte, error) {
				switch name {
				case "pmset":
					return []byte(readFixture(t, "pmset_batt_ac_not_charging.txt")), nil
				case "ioreg":
					return []byte(readFixture(t, "ioreg_clamshell_closed.txt")), nil
				case "notifyutil":
					<-ctx.Done()
					return nil, ctx.Err()
				case "system_profiler":
					return []byte(readFixture(t, "system_profiler_builtin_only.json")), nil
				}
				return nil, nil
			},
		}
		probe := NewMacSystemProbeWithOptions(r, SystemProbeOptions{
			CmdTimeout: 50 * time.Millisecond,
		})
		start := time.Now()
		snap, err := probe.Snapshot(ctx)
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("Snapshot took too long on hanging notifyutil: %s", elapsed)
		}
		if err != nil {
			t.Fatalf("Snapshot error: %v", err)
		}
		if snap.ThermalPressure != core.ThermalUnknown {
			t.Fatalf("ThermalPressure = %v, want unknown", snap.ThermalPressure)
		}
		if snap.PowerSource != core.PowerAC || snap.LidState != core.LidClosed {
			t.Fatalf("other probe fields affected: %+v", snap)
		}
	})

	t.Run("invalid_output_degrades_to_unknown", func(t *testing.T) {
		r := &mockRunner{
			handler: func(name string, args []string) ([]byte, error) {
				switch name {
				case "pmset":
					return []byte(readFixture(t, "pmset_batt_ac_not_charging.txt")), nil
				case "ioreg":
					return []byte(readFixture(t, "ioreg_clamshell_open.txt")), nil
				case "notifyutil":
					return []byte(readFixture(t, "notifyutil_thermal_unknown_level.txt")), nil
				case "system_profiler":
					return []byte(readFixture(t, "system_profiler_builtin_only.json")), nil
				}
				return nil, nil
			},
		}
		probe := NewMacSystemProbe(r)
		snap, err := probe.Snapshot(ctx)
		if err != nil {
			t.Fatalf("Snapshot error: %v", err)
		}
		if snap.ThermalPressure != core.ThermalUnknown {
			t.Fatalf("ThermalPressure = %v, want unknown", snap.ThermalPressure)
		}
	})
}
