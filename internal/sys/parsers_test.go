package sys

import (
	"os"
	"path/filepath"
	"testing"

	"git.epurs.com/agentteams/lid-awake/internal/core"
)

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return string(b)
}

func TestParsePMSetGFixtures(t *testing.T) {
	tests := []struct {
		fixture      string
		wantDisabled bool
		wantFound    bool
	}{
		{"pmset_g_disabled_0.txt", false, true},
		{"pmset_g_disabled_1.txt", true, true},
		{"pmset_g_no_disablesleep.txt", false, false},
	}

	for _, tc := range tests {
		t.Run(tc.fixture, func(t *testing.T) {
			got, found, err := ParsePMSetG(readFixture(t, tc.fixture))
			if err != nil {
				t.Fatalf("ParsePMSetG error: %v", err)
			}
			if got != tc.wantDisabled || found != tc.wantFound {
				t.Fatalf("got (%v, %v), want (%v, %v)", got, found, tc.wantDisabled, tc.wantFound)
			}
		})
	}

	if _, _, err := ParsePMSetG(""); err == nil {
		t.Fatalf("expected error for empty input")
	}
	if _, _, err := ParsePMSetG("garbage output"); err == nil {
		t.Fatalf("expected error for garbage input")
	}
}

func TestParsePMSetGDisplaySleepFixtures(t *testing.T) {
	tests := []struct {
		fixture   string
		wantMins  int
		wantFound bool
	}{
		{"pmset_g_disabled_0.txt", 10, true},
		{"pmset_g_displaysleep_0.txt", 0, true},
		{"pmset_g_no_displaysleep.txt", 0, false},
	}

	for _, tc := range tests {
		t.Run(tc.fixture, func(t *testing.T) {
			got, found, err := ParsePMSetGDisplaySleep(readFixture(t, tc.fixture))
			if err != nil {
				t.Fatalf("ParsePMSetGDisplaySleep error: %v", err)
			}
			if got != tc.wantMins || found != tc.wantFound {
				t.Fatalf("got (%d, %v), want (%d, %v)", got, found, tc.wantMins, tc.wantFound)
			}
		})
	}

	if _, _, err := ParsePMSetGDisplaySleep(""); err == nil {
		t.Fatalf("expected error for empty input")
	}
	if _, _, err := ParsePMSetGDisplaySleep("unrecognized"); err == nil {
		t.Fatalf("expected error for garbage input")
	}
}

func TestParsePMSetGCustomFixtures(t *testing.T) {
	ac, batt, err := ParsePMSetGCustom(readFixture(t, "pmset_g_custom_diff.txt"))
	if err != nil {
		t.Fatalf("ParsePMSetGCustom diff error: %v", err)
	}
	if ac == nil || *ac != 15 || batt == nil || *batt != 5 {
		t.Fatalf("got ac=%v batt=%v, want ac=15 batt=5", ac, batt)
	}

	ac, batt, err = ParsePMSetGCustom(readFixture(t, "pmset_g_custom_missing_ac.txt"))
	if err != nil {
		t.Fatalf("ParsePMSetGCustom missing AC error: %v", err)
	}
	if ac != nil || batt == nil || *batt != 5 {
		t.Fatalf("got ac=%v batt=%v, want ac=nil batt=5", ac, batt)
	}

	if _, _, err := ParsePMSetGCustom(""); err == nil {
		t.Fatalf("expected error for empty custom output")
	}
	if _, _, err := ParsePMSetGCustom("garbage"); err == nil {
		t.Fatalf("expected error for garbage custom output")
	}
}

func TestParsePMSetBattFixtures(t *testing.T) {
	tests := []struct {
		fixture    string
		wantSource core.PowerSource
		wantPct    int
	}{
		{"pmset_batt_ac_not_charging.txt", core.PowerAC, 80},
		{"pmset_batt_ac_charging.txt", core.PowerAC, 64},
		{"pmset_batt_battery_discharging.txt", core.PowerBattery, 18},
	}

	for _, tc := range tests {
		t.Run(tc.fixture, func(t *testing.T) {
			src, pct, err := ParsePMSetBatt(readFixture(t, tc.fixture))
			if err != nil {
				t.Fatalf("ParsePMSetBatt error: %v", err)
			}
			if src != tc.wantSource || pct != tc.wantPct {
				t.Fatalf("got (%v, %d), want (%v, %d)", src, pct, tc.wantSource, tc.wantPct)
			}
		})
	}

	if _, _, err := ParsePMSetBatt(""); err == nil {
		t.Fatalf("expected error for empty batt output")
	}
	if _, _, err := ParsePMSetBatt("completely invalid"); err == nil {
		t.Fatalf("expected error for invalid batt output")
	}
}

func TestParseIORegClamshellFixtures(t *testing.T) {
	got, err := ParseIORegClamshell(readFixture(t, "ioreg_clamshell_open.txt"))
	if err != nil || got != core.LidOpen {
		t.Fatalf("open fixture: got (%v, %v), want (open, nil)", got, err)
	}

	got, err = ParseIORegClamshell(readFixture(t, "ioreg_clamshell_closed.txt"))
	if err != nil || got != core.LidClosed {
		t.Fatalf("closed fixture: got (%v, %v), want (closed, nil)", got, err)
	}

	if _, err := ParseIORegClamshell(""); err == nil {
		t.Fatalf("expected error for empty ioreg output")
	}
	if _, err := ParseIORegClamshell("no clamshell property here"); err == nil {
		t.Fatalf("expected error when AppleClamshellState missing")
	}
}

func TestParseSysadminctlScreenLockFixtures(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantMode  core.ScreenLockMode
		wantDelay int
	}{
		{"immediate", readFixture(t, "sysadminctl_immediate.txt"), core.ScreenLockImmediate, 0},
		{"delay_5s", readFixture(t, "sysadminctl_delay_5s.txt"), core.ScreenLockDelay, 5},
		{"delay_60s", readFixture(t, "sysadminctl_delay_60s.txt"), core.ScreenLockDelay, 60},
		{"off", readFixture(t, "sysadminctl_off.txt"), core.ScreenLockOff, 0},
		{"empty", "", core.ScreenLockUnknown, 0},
		{"unknown", "some unrecognized output", core.ScreenLockUnknown, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseSysadminctlScreenLock(tc.input)
			if got.Mode != tc.wantMode || got.DelaySeconds != tc.wantDelay {
				t.Fatalf("got %+v, want {Mode:%s DelaySeconds:%d}", got, tc.wantMode, tc.wantDelay)
			}
		})
	}
}

func TestParseSystemProfilerDisplaysFixtures(t *testing.T) {
	hasExt, err := ParseSystemProfilerDisplays(readFixture(t, "system_profiler_builtin_only.json"))
	if err != nil || hasExt {
		t.Fatalf("builtin_only: got (%v, %v), want (false, nil)", hasExt, err)
	}

	hasExt, err = ParseSystemProfilerDisplays(readFixture(t, "system_profiler_with_external.json"))
	if err != nil || !hasExt {
		t.Fatalf("with_external: got (%v, %v), want (true, nil)", hasExt, err)
	}

	if _, err := ParseSystemProfilerDisplays(""); err == nil {
		t.Fatalf("expected error for empty JSON")
	}
	if _, err := ParseSystemProfilerDisplays("{not valid json"); err == nil {
		t.Fatalf("expected error for malformed JSON")
	}
	if _, err := ParseSystemProfilerDisplays(`{"OtherKey": []}`); err == nil {
		t.Fatalf("expected error for missing SPDisplaysDataType")
	}
}

func TestParseNotifyUtilThermalPressureFixtures(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    core.ThermalPressure
		wantErr bool
	}{
		{"nominal", readFixture(t, "notifyutil_thermal_nominal.txt"), core.ThermalNominal, false},
		{"moderate", readFixture(t, "notifyutil_thermal_moderate.txt"), core.ThermalModerate, false},
		{"heavy", readFixture(t, "notifyutil_thermal_heavy.txt"), core.ThermalHeavy, false},
		{"trapping", readFixture(t, "notifyutil_thermal_trapping.txt"), core.ThermalTrapping, false},
		{"sleeping", readFixture(t, "notifyutil_thermal_sleeping.txt"), core.ThermalSleeping, false},
		{"out_of_range", readFixture(t, "notifyutil_thermal_unknown_level.txt"), core.ThermalUnknown, true},
		{"empty", "", core.ThermalUnknown, true},
		{"wrong_key", "com.apple.system.other 0\n", core.ThermalUnknown, true},
		{"negative", "com.apple.system.thermalpressurelevel -1\n", core.ThermalUnknown, true},
		{"non_integer", "com.apple.system.thermalpressurelevel heavy\n", core.ThermalUnknown, true},
		{"extra_whitespace_and_lines", "noise line\n  com.apple.system.thermalpressurelevel   2  \n", core.ThermalHeavy, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseNotifyUtilThermalPressure(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %s, got (%v, nil)", tc.name, got)
				}
				if got != core.ThermalUnknown {
					t.Fatalf("error case %s must degrade to ThermalUnknown, got %v", tc.name, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %s: %v", tc.name, err)
			}
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
