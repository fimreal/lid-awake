package sys

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
)

var (
	reSleepDisabled = regexp.MustCompile(`(?i)^\s*SleepDisabled\s+(\d+)\s*$`)
	reBatteryPct    = regexp.MustCompile(`(\d{1,3})%`)
	reClamshell     = regexp.MustCompile(`(?i)"AppleClamshellState"\s*=\s*(Yes|No|True|False)`)
)

// ParsePMSetG parses `pmset -g` output and returns whether SleepDisabled is 1.
// If `SleepDisabled` is omitted from a valid `pmset -g` output, macOS defaults it to 0 (false).
func ParsePMSetG(output string) (sleepDisabled bool, found bool, err error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return false, false, fmt.Errorf("empty pmset -g output")
	}

	recognizedHeader := false
	for _, line := range strings.Split(output, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "System-wide power settings:") || strings.HasPrefix(l, "Currently in use:") {
			recognizedHeader = true
		}
		if m := reSleepDisabled.FindStringSubmatch(line); len(m) == 2 {
			val, convErr := strconv.Atoi(m[1])
			if convErr != nil {
				return false, false, fmt.Errorf("invalid SleepDisabled value %q: %w", m[1], convErr)
			}
			return val != 0, true, nil
		}
	}

	if recognizedHeader {
		return false, false, nil
	}
	return false, false, fmt.Errorf("unrecognized pmset -g output")
}

// ParsePMSetBatt parses `pmset -g batt` output and returns power source and battery percentage.
func ParsePMSetBatt(output string) (core.PowerSource, int, error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return core.PowerUnknown, 0, fmt.Errorf("empty pmset -g batt output")
	}

	source := core.PowerUnknown
	batteryPct := -1

	for _, line := range strings.Split(output, "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "now drawing from") {
			switch {
			case strings.Contains(lower, "'ac power'"):
				source = core.PowerAC
			case strings.Contains(lower, "'battery power'"):
				source = core.PowerBattery
			}
		}
		if batteryPct < 0 && strings.Contains(line, "%") {
			if m := reBatteryPct.FindStringSubmatch(line); len(m) == 2 {
				if v, err := strconv.Atoi(m[1]); err == nil && v >= 0 && v <= 100 {
					batteryPct = v
				}
			}
		}
	}

	if source == core.PowerUnknown && batteryPct < 0 {
		return core.PowerUnknown, 0, fmt.Errorf("unrecognized pmset -g batt output")
	}
	if batteryPct < 0 {
		batteryPct = 0
	}
	return source, batteryPct, nil
}

// ParseIORegClamshell parses `ioreg -r -k AppleClamshellState` output.
func ParseIORegClamshell(output string) (core.LidState, error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return core.LidUnknown, fmt.Errorf("empty ioreg output")
	}
	m := reClamshell.FindStringSubmatch(output)
	if len(m) != 2 {
		return core.LidUnknown, fmt.Errorf("AppleClamshellState not found in ioreg output")
	}
	switch strings.ToLower(m[1]) {
	case "yes", "true":
		return core.LidClosed, nil
	case "no", "false":
		return core.LidOpen, nil
	default:
		return core.LidUnknown, fmt.Errorf("unexpected AppleClamshellState value %q", m[1])
	}
}
