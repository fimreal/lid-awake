package sys

import (
	"os"
	"path/filepath"
	"testing"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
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
