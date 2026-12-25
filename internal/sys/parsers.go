package sys

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"git.epurs.com/agentteams/lid-awake/internal/core"
)

const (
	// ThermalPressureNotifyKey is macOS kOSThermalNotificationPressureLevelName (<libkern/OSThermalNotification.h>).
	ThermalPressureNotifyKey = "com.apple.system.thermalpressurelevel"
)

var (
	reSleepDisabled     = regexp.MustCompile(`(?i)^\s*SleepDisabled\s+(\d+)\s*$`)
	reDisplaySleep      = regexp.MustCompile(`(?i)^\s*displaysleep\s+(\d+)(?:\s|$)`)
	reBatteryPct        = regexp.MustCompile(`(\d{1,3})%`)
	reClamshell         = regexp.MustCompile(`(?i)"AppleClamshellState"\s*=\s*(Yes|No|True|False)`)
	reScreenLockDelay   = regexp.MustCompile(`(?i)screenLock\s+delay\s+is\s+(\d+)\s+seconds?`)
	reScreenLockImmed   = regexp.MustCompile(`(?i)screenLock\s+delay\s+is\s+immediate`)
	reScreenLockOff     = regexp.MustCompile(`(?i)screenLock\s+is\s+off`)
	reThermalNotifyLine = regexp.MustCompile(`(?i)^\s*com\.apple\.system\.thermalpressurelevel\s+(\S+)\s*$`)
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

// ParsePMSetGDisplaySleep parses `pmset -g` output and returns the active displaysleep value (minutes).
func ParsePMSetGDisplaySleep(output string) (minutes int, found bool, err error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return 0, false, fmt.Errorf("empty pmset -g output")
	}

	recognizedHeader := false
	for _, line := range strings.Split(output, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "System-wide power settings:") || strings.HasPrefix(l, "Currently in use:") {
			recognizedHeader = true
		}
		if m := reDisplaySleep.FindStringSubmatch(line); len(m) == 2 {
			val, convErr := strconv.Atoi(m[1])
			if convErr != nil {
				return 0, false, fmt.Errorf("invalid displaysleep value %q: %w", m[1], convErr)
			}
			return val, true, nil
		}
	}

	if recognizedHeader {
		return 0, false, nil
	}
	return 0, false, fmt.Errorf("unrecognized pmset -g output")
}

// ParsePMSetGCustom parses `pmset -g custom` output and returns AC Power and Battery Power displaysleep values.
func ParsePMSetGCustom(output string) (ac *int, battery *int, err error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return nil, nil, fmt.Errorf("empty pmset -g custom output")
	}

	const (
		secNone = iota
		secAC
		secBattery
	)
	section := secNone
	recognizedSection := false

	for _, line := range strings.Split(output, "\n") {
		l := strings.TrimSpace(line)
		lower := strings.ToLower(l)
		switch {
		case strings.HasPrefix(lower, "ac power:"):
			section = secAC
			recognizedSection = true
			continue
		case strings.HasPrefix(lower, "battery power:"):
			section = secBattery
			recognizedSection = true
			continue
		case strings.HasPrefix(lower, "ups power:"):
			section = secNone
			recognizedSection = true
			continue
		}

		if section == secNone {
			continue
		}
		if m := reDisplaySleep.FindStringSubmatch(line); len(m) == 2 {
			val, convErr := strconv.Atoi(m[1])
			if convErr != nil {
				return nil, nil, fmt.Errorf("invalid displaysleep value %q: %w", m[1], convErr)
			}
			v := val
			if section == secAC {
				ac = &v
			} else if section == secBattery {
				battery = &v
			}
		}
	}

	if !recognizedSection {
		return nil, nil, fmt.Errorf("unrecognized pmset -g custom output")
	}
	if ac == nil && battery == nil {
		return nil, nil, fmt.Errorf("displaysleep not found in pmset -g custom output")
	}
	return ac, battery, nil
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

// ParseSysadminctlScreenLock parses `sysadminctl -screenLock status` (stderr) output (spec section 4.5.4 & 9.2).
func ParseSysadminctlScreenLock(output string) core.ScreenLockPolicy {
	if strings.TrimSpace(output) == "" {
		return core.ScreenLockPolicy{Mode: core.ScreenLockUnknown, DelaySeconds: 0}
	}
	if reScreenLockImmed.MatchString(output) {
		return core.ScreenLockPolicy{Mode: core.ScreenLockImmediate, DelaySeconds: 0}
	}
	if m := reScreenLockDelay.FindStringSubmatch(output); len(m) == 2 {
		if secs, err := strconv.Atoi(m[1]); err == nil {
			if secs <= 0 {
				return core.ScreenLockPolicy{Mode: core.ScreenLockImmediate, DelaySeconds: 0}
			}
			return core.ScreenLockPolicy{Mode: core.ScreenLockDelay, DelaySeconds: secs}
		}
	}
	if reScreenLockOff.MatchString(output) {
		return core.ScreenLockPolicy{Mode: core.ScreenLockOff, DelaySeconds: 0}
	}
	return core.ScreenLockPolicy{Mode: core.ScreenLockUnknown, DelaySeconds: 0}
}

type spDisplaysRoot struct {
	Displays []spDisplayGPU `json:"SPDisplaysDataType"`
}

type spDisplayGPU struct {
	NDrvs []spDisplayDevice `json:"spdisplays_ndrvs"`
}

type spDisplayDevice struct {
	Online         string `json:"spdisplays_online"`
	ConnectionType string `json:"spdisplays_connection_type"`
}

// ParseSystemProfilerDisplays parses `system_profiler SPDisplaysDataType -json` output
// and reports whether any online non-internal (external) display is connected (spec section 4.5.5).
func ParseSystemProfilerDisplays(output string) (bool, error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return false, fmt.Errorf("empty system_profiler displays output")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return false, fmt.Errorf("parse system_profiler JSON: %w", err)
	}
	if _, ok := raw["SPDisplaysDataType"]; !ok {
		return false, fmt.Errorf("missing SPDisplaysDataType key in system_profiler output")
	}
	var root spDisplaysRoot
	if err := json.Unmarshal([]byte(trimmed), &root); err != nil {
		return false, fmt.Errorf("decode SPDisplaysDataType: %w", err)
	}

	for _, gpu := range root.Displays {
		for _, drv := range gpu.NDrvs {
			if strings.EqualFold(strings.TrimSpace(drv.Online), "spdisplays_yes") &&
				!strings.EqualFold(strings.TrimSpace(drv.ConnectionType), "spdisplays_internal") {
				return true, nil
			}
		}
	}
	return false, nil
}

// ParsePSUIDStat parses `ps -o uid=,stat= -p <pid>` output (macOS/Linux).
// Returns (uid, alive, err): empty output means process does not exist (alive=false, err=nil);
// zombie processes (stat containing 'Z') are treated as already exited (alive=false, err=nil).
func ParsePSUIDStat(output string) (uid uint32, alive bool, err error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return 0, false, nil
	}
	// Take the first non-empty line in case ps emits trailing blank lines.
	lines := strings.Split(trimmed, "\n")
	fields := strings.Fields(lines[0])
	if len(fields) < 2 {
		return 0, false, fmt.Errorf("unexpected ps uid/stat output: %q", lines[0])
	}
	u64, convErr := strconv.ParseUint(fields[0], 10, 32)
	if convErr != nil {
		return 0, false, fmt.Errorf("invalid ps uid %q: %w", fields[0], convErr)
	}
	stat := strings.ToUpper(fields[1])
	if strings.Contains(stat, "Z") {
		return uint32(u64), false, nil
	}
	return uint32(u64), true, nil
}

// ParseNotifyUtilThermalPressure parses `notifyutil -g com.apple.system.thermalpressurelevel` output
// and maps macOS OSThermalPressureLevel integers (0..4) to core.ThermalPressure (spec section 4.2.5).
// Any unrecognized format, missing key, or out-of-range value degrades fail-safe to core.ThermalUnknown.
func ParseNotifyUtilThermalPressure(output string) (core.ThermalPressure, error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return core.ThermalUnknown, fmt.Errorf("empty notifyutil output")
	}

	for _, line := range strings.Split(output, "\n") {
		m := reThermalNotifyLine.FindStringSubmatch(line)
		if len(m) != 2 {
			continue
		}
		val, err := strconv.Atoi(m[1])
		if err != nil {
			return core.ThermalUnknown, fmt.Errorf("invalid thermal pressure level %q: %w", m[1], err)
		}
		switch val {
		case 0:
			return core.ThermalNominal, nil
		case 1:
			return core.ThermalModerate, nil
		case 2:
			return core.ThermalHeavy, nil
		case 3:
			return core.ThermalTrapping, nil
		case 4:
			return core.ThermalSleeping, nil
		default:
			return core.ThermalUnknown, fmt.Errorf("out-of-range macOS thermal pressure level %d", val)
		}
	}

	return core.ThermalUnknown, fmt.Errorf("thermal pressure key %s not found in notifyutil output", ThermalPressureNotifyKey)
}
