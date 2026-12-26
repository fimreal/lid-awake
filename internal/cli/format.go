package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
)

// FormatStatusJSON serializes StatusReport as formatted JSON matching spec section 3.3.5.
func FormatStatusJSON(report core.StatusReport) (string, error) {
	if report.Desired.ActiveLeases == nil {
		report.Desired.ActiveLeases = []core.Lease{}
	}
	if report.Actual.ScreenLockPolicy.Mode == "" {
		report.Actual.ScreenLockPolicy.Mode = core.ScreenLockUnknown
	}
	if report.Desired.ThermalGuardrail == "" {
		report.Desired.ThermalGuardrail = core.DefaultThermalGuardrail
	}
	if report.Actual.ThermalPressure == "" {
		report.Actual.ThermalPressure = core.ThermalUnknown
	}
	if report.Guardrails.Thermal.Pressure == "" {
		report.Guardrails.Thermal.Pressure = report.Actual.ThermalPressure
	}
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

func isThermalGuardrailOff(report core.StatusReport) bool {
	if report.Guardrails.Thermal.Active {
		return false
	}
	if report.Desired.ThermalGuardrail == core.ThermalGuardrailOff {
		return true
	}
	return report.Desired.ThermalGuardrail == "" && report.Guardrails.Thermal.Supported && !report.Guardrails.Thermal.Enabled
}

// StatusWarnings returns user-facing warnings for human-readable commands in the active locale.
// It intentionally has no effect on JSON output or exit codes.
func StatusWarnings(report core.StatusReport) []string {
	return StatusWarningsFor(report, CurrentLanguage())
}

// StatusWarningsFor returns localized user-facing warnings for human-readable commands.
func StatusWarningsFor(report core.StatusReport, lang Language) []string {
	m := catalogFor(lang)
	warnings := make([]string, 0, 4)
	if report.Actual.OriginalDisplaySleep == nil && report.Effective.DisplaySleep.State == core.DisplaySleepError {
		warnings = append(warnings, m.WarnOriginalDisplaySleepUnknown)
	}
	if report.Effective.DisplaySleep.LastError != nil && *report.Effective.DisplaySleep.LastError != "" {
		warnings = append(warnings, fmt.Sprintf(m.WarnDisplaySleepErrorFmt, *report.Effective.DisplaySleep.LastError))
	}
	if report.Effective.LockOnLidClose.FallbackWarning != nil && *report.Effective.LockOnLidClose.FallbackWarning != "" {
		warnings = append(warnings, fmt.Sprintf(m.WarnLockFallbackFmt, *report.Effective.LockOnLidClose.FallbackWarning))
	}
	if report.Effective.LockOnLidClose.LastOutcome != nil && *report.Effective.LockOnLidClose.LastOutcome == core.LockOutcomeFailed && report.Effective.LockOnLidClose.LastError != nil {
		warnings = append(warnings, fmt.Sprintf(m.WarnLockFailedFmt, *report.Effective.LockOnLidClose.LastError))
	}
	if report.Effective.DriftDetected && !report.Effective.Awake {
		warnings = append(warnings, m.WarnSleepDriftFailed)
	}
	if report.Guardrails.LowBatteryPaused {
		warnings = append(warnings, fmt.Sprintf(m.WarnLowBatteryPausedFmt, report.Actual.BatteryPercent, report.Desired.ResumeBattery))
	}
	pressure := report.Guardrails.Thermal.Pressure
	if pressure == "" {
		pressure = report.Actual.ThermalPressure
	}
	if pressure == "" {
		pressure = core.ThermalUnknown
	}
	if !isThermalGuardrailOff(report) {
		if report.Guardrails.Thermal.Active {
			warnings = append(warnings, fmt.Sprintf(m.WarnThermalLockedFmt, pressure))
		} else if report.Actual.DaemonRunning && report.Actual.ThermalPressure == core.ThermalUnknown {
			warnings = append(warnings, m.WarnThermalUnknown)
		}
	}
	return warnings
}

// FormatStatusText renders default concise human-readable status output in the selected locale.
func FormatStatusText(report core.StatusReport, now time.Time) string {
	return FormatStatusTextFor(report, now, CurrentLanguage())
}

// FormatStatusTextFor renders default concise human-readable status output in the given language,
// omitting ready/idle display-sleep, screen-lock, empty-lease, and off-normal thermal details.
func FormatStatusTextFor(report core.StatusReport, now time.Time, lang Language) string {
	return formatStatusTextFor(report, now, lang, false)
}

// FormatStatusTextVerbose renders full human-readable status output (--verbose) in the selected locale.
func FormatStatusTextVerbose(report core.StatusReport, now time.Time) string {
	return FormatStatusTextVerboseFor(report, now, CurrentLanguage())
}

// FormatStatusTextVerboseFor renders full human-readable status output (--verbose) in the given language,
// preserving complete status, reason, next-step, display-sleep, screen-lock, lease, and guardrail details.
func FormatStatusTextVerboseFor(report core.StatusReport, now time.Time, lang Language) string {
	return formatStatusTextFor(report, now, lang, true)
}

func shouldShowDisplaySleepLine(report core.StatusReport) bool {
	ds := report.Effective.DisplaySleep
	if ds.DriftDetected || (ds.LastError != nil && *ds.LastError != "") {
		return true
	}
	switch ds.State {
	case core.DisplaySleepError, core.DisplaySleepDisabled, core.DisplaySleepSkippedExternal:
		return true
	default:
		return false
	}
}

func shouldShowLockLine(report core.StatusReport) bool {
	lk := report.Effective.LockOnLidClose
	if lk.FallbackWarning != nil && *lk.FallbackWarning != "" {
		return true
	}
	if lk.LastError != nil && *lk.LastError != "" {
		return true
	}
	if lk.LastOutcome != nil {
		switch *lk.LastOutcome {
		case core.LockOutcomeFailed, core.LockOutcomeFallbackDisplayOnly:
			return true
		}
	}
	switch lk.State {
	case core.LockStateDisabled, core.LockStateSkippedExternal:
		return true
	default:
		return false
	}
}

func shouldShowThermalLine(report core.StatusReport) bool {
	th := report.Guardrails.Thermal
	pressure := th.Pressure
	if pressure == "" {
		pressure = report.Actual.ThermalPressure
	}
	if pressure == "" {
		pressure = core.ThermalUnknown
	}
	return th.Active || pressure == core.ThermalUnknown || pressure.TriggersThermalShutdown()
}

func formatStatusTextFor(report core.StatusReport, now time.Time, lang Language, verbose bool) string {
	m := catalogFor(lang)
	var b strings.Builder

	// Line 1: Must directly answer whether lid close will sleep.
	if !report.WillSleepOnLidClose {
		line1 := m.StatusLidWillNotSleep
		if verbose {
			hasPolicy := report.Desired.Enabled
			leaseCount := len(report.Desired.ActiveLeases)
			switch {
			case hasPolicy && leaseCount > 0:
				line1 += fmt.Sprintf(m.StatusLidWillNotSleepBothFmt, leaseCount)
			case hasPolicy && report.Desired.ExpiresAt != nil:
				expLocal := report.Desired.ExpiresAt.Local()
				rem := report.Desired.ExpiresAt.Sub(now)
				line1 += fmt.Sprintf(m.StatusLidWillNotSleepExpiryFmt, expLocal.Format("2006-01-02 15:04"), formatRemainingFor(rem, m))
			case hasPolicy && report.Desired.ExpiresAt == nil:
				line1 += m.StatusLidWillNotSleepIndefinite
			case leaseCount > 0:
				line1 += fmt.Sprintf(m.StatusLidWillNotSleepLeasesFmt, leaseCount)
			}
		}
		b.WriteString(line1 + "\n")
	} else {
		b.WriteString(m.StatusLidWillSleep)
	}

	// Reason & next step when applicable.
	if report.Effective.Reason != nil {
		switch *report.Effective.Reason {
		case core.ReasonDaemonStopped:
			if verbose {
				b.WriteString(m.StatusReasonDaemonStopped)
			} else {
				b.WriteString(m.StatusReasonConciseDaemonStopped)
			}
			b.WriteString(m.StatusNextDaemonStopped)
		case core.ReasonThermal:
			pressure := report.Actual.ThermalPressure
			if pressure == "" {
				pressure = report.Guardrails.Thermal.Pressure
			}
			if pressure == "" {
				pressure = core.ThermalUnknown
			}
			if pressure.TriggersThermalShutdown() {
				if verbose {
					b.WriteString(fmt.Sprintf(m.StatusReasonThermalHighFmt, pressure))
				} else {
					b.WriteString(m.StatusReasonConciseThermalHigh)
				}
				b.WriteString(m.StatusNextThermalHigh)
			} else {
				if verbose {
					b.WriteString(fmt.Sprintf(m.StatusReasonThermalLockedFmt, pressure))
				} else {
					b.WriteString(m.StatusReasonConciseThermalLocked)
				}
				b.WriteString(m.StatusNextThermalLocked)
			}
		case core.ReasonOnBattery:
			reason, next := m.StatusReasonConciseOnBattery, m.StatusNextOnBattery
			if report.Actual.PowerSource == core.PowerUnknown {
				reason, next = m.StatusReasonConcisePowerUnknown, m.StatusNextConcisePowerUnknown
			}
			b.WriteString(formatPowerGuardReason(reason, "on-battery", verbose))
			b.WriteString(next)
		case core.ReasonLowBattery:
			reason := m.StatusReasonConciseLowBatteryPaused
			if report.Actual.BatteryPercent < report.Desired.MinBattery {
				reason = fmt.Sprintf(m.StatusReasonConciseLowBatteryFmt,
					report.Actual.BatteryPercent, report.Desired.MinBattery)
			}
			detail := fmt.Sprintf(m.StatusLowBatteryDetailFmt,
				report.Actual.BatteryPercent, report.Desired.MinBattery, report.Desired.ResumeBattery)
			b.WriteString(formatPowerGuardReason(reason, detail, verbose))
			b.WriteString(m.StatusNextLowBattery)
		case core.ReasonExpired:
			if verbose {
				b.WriteString(m.StatusReasonExpired)
			} else {
				b.WriteString(m.StatusReasonConciseExpired)
			}
			b.WriteString(m.StatusNextExpired)
		case core.ReasonConfigDrift:
			if report.Effective.Awake {
				if verbose {
					b.WriteString(m.StatusReasonDriftRecovered)
				} else {
					b.WriteString(m.StatusReasonConciseDriftRecovered)
				}
			} else {
				if verbose {
					b.WriteString(m.StatusReasonDriftFailed)
				} else {
					b.WriteString(m.StatusReasonConciseDriftFailed)
				}
				b.WriteString(m.StatusNextDriftFailed)
			}
		}
	} else if report.Effective.DriftDetected {
		if verbose {
			b.WriteString(m.StatusReasonDriftRecovered)
		} else {
			b.WriteString(m.StatusReasonConciseDriftRecovered)
		}
	}

	// FileVault pre-login state_loaded notice (spec section 5.1).
	if report.Actual.DaemonRunning && !report.Actual.StateLoaded {
		if verbose {
			b.WriteString(m.StatusStateNotLoaded)
		} else {
			b.WriteString(m.StatusStateNotLoadedConcise)
		}
	}

	// Power, battery, lid (& external display when verbose or connected).
	if verbose || (report.Actual.ExternalDisplay != nil && *report.Actual.ExternalDisplay) {
		b.WriteString(fmt.Sprintf(m.StatusSummaryLineFmt,
			formatPowerSourceFor(report.Actual.PowerSource, m),
			report.Actual.BatteryPercent,
			formatLidStateFor(report.Actual.LidState, m),
			formatExternalDisplayFor(report.Actual.ExternalDisplay, m),
		))
	} else {
		b.WriteString(fmt.Sprintf(m.StatusSummaryConciseFmt,
			formatPowerSourceFor(report.Actual.PowerSource, m),
			report.Actual.BatteryPercent,
			formatLidStateFor(report.Actual.LidState, m),
		))
	}

	// Desired policy, display-sleep, lock-on-lid-close & active leases (when daemon is running).
	if report.Actual.DaemonRunning {
		if verbose {
			b.WriteString(formatPolicyLineFor(report.Desired, now, m) + "\n")
			b.WriteString(formatDisplaySleepLineFor(report, m) + "\n")
			b.WriteString(formatLockOnLidCloseLineFor(report, m) + "\n")
		} else {
			b.WriteString(formatPolicyConciseLineFor(report.Desired, now, m) + "\n")
			if shouldShowDisplaySleepLine(report) {
				b.WriteString(formatDisplaySleepConciseLineFor(report, m) + "\n")
			}
			if shouldShowLockLine(report) {
				b.WriteString(formatLockOnLidCloseConciseLineFor(report, m) + "\n")
			}
		}

		if len(report.Desired.ActiveLeases) == 0 {
			if verbose {
				b.WriteString(m.StatusLeasesNone)
			}
		} else if !verbose {
			ids := make([]string, 0, len(report.Desired.ActiveLeases))
			for _, lease := range report.Desired.ActiveLeases {
				ids = append(ids, lease.ID)
			}
			leasePower := m.LeasePowerAC
			if mergedLeasePowerPolicy(report.Desired) == core.OnBattery {
				leasePower = m.LeasePowerBattery
			}
			b.WriteString(fmt.Sprintf(m.StatusLeasesConciseFmt, len(report.Desired.ActiveLeases), strings.Join(ids, ", "), leasePower))
		} else {
			b.WriteString(fmt.Sprintf(m.StatusLeasesHeaderFmt, len(report.Desired.ActiveLeases)))
			for _, lease := range report.Desired.ActiveLeases {
				mode := m.LeaseModeForeground
				if lease.Detached {
					mode = m.LeaseModeBackground
				}
				pidPart := fmt.Sprintf("PID %d", lease.PID)
				if lease.ChildPID != nil && *lease.ChildPID > 0 {
					if lease.Detached {
						pidPart = fmt.Sprintf("PID %d (wrapper %d)", *lease.ChildPID, lease.PID)
					} else {
						pidPart = fmt.Sprintf("PID %d (cli %d)", *lease.ChildPID, lease.PID)
					}
				}
				b.WriteString(fmt.Sprintf("  - %s [%s] %s · %s\n", lease.ID, mode, pidPart, lease.Command))
				if overrides := FormatLeasePolicyOverrides(lease.Policy); overrides != "" {
					b.WriteString(fmt.Sprintf(m.StatusLeaseOverridesFmt, overrides))
				}
				if lease.Detached {
					logStr := ""
					if lease.LogPath != nil {
						logStr = *lease.LogPath
					}
					b.WriteString(fmt.Sprintf(m.StatusLeaseLogAndStopFmt, logStr, lease.ID))
				} else {
					b.WriteString(fmt.Sprintf(m.StatusLeaseStopFmt, lease.ID))
				}
			}
		}
	}

	// Thermal guardrail line (spec section 3.3.5).
	if verbose {
		b.WriteString(formatThermalLineFor(report, m) + "\n")
	} else if shouldShowThermalLine(report) {
		b.WriteString(formatThermalConciseLineFor(report, m) + "\n")
	}
	return b.String()
}

// mergedLeasePowerPolicy computes the merged effective power policy across active leases
// matching core/engine.go (each lease inherits Desired.On unless overridden; battery takes precedence).
func mergedLeasePowerPolicy(d core.DesiredStatus) core.OnPolicy {
	for _, l := range d.ActiveLeases {
		on := d.On
		if l.Policy.On != nil {
			on = *l.Policy.On
		}
		if on == core.OnBattery {
			return core.OnBattery
		}
	}
	return core.OnAC
}

func formatPolicyConciseLineFor(d core.DesiredStatus, now time.Time, m *cliCatalog) string {
	hasLeases := len(d.ActiveLeases) > 0
	if !d.Enabled {
		if hasLeases {
			return m.PersistentPolicyConciseDisabled
		}
		return m.PolicyConciseDisabled
	}
	cond := m.PolicyConciseAC
	if d.On == core.OnBattery {
		cond = m.PolicyConciseBatt
	}
	if d.ExpiresAt == nil {
		if hasLeases {
			return fmt.Sprintf(m.PersistentPolicyConciseEnabledFmt, cond)
		}
		return fmt.Sprintf(m.PolicyConciseEnabledFmt, cond)
	}
	rem := d.ExpiresAt.Sub(now)
	expLocal := d.ExpiresAt.Local().Format("2006-01-02 15:04")
	if hasLeases {
		return fmt.Sprintf(m.PersistentPolicyConciseTimedFmt, cond, expLocal, formatRemainingFor(rem, m))
	}
	return fmt.Sprintf(m.PolicyConciseTimedFmt, cond, expLocal, formatRemainingFor(rem, m))
}

func formatDisplaySleepConciseLineFor(report core.StatusReport, m *cliCatalog) string {
	ds := report.Effective.DisplaySleep
	if ds.State == core.DisplaySleepError || (ds.LastError != nil && *ds.LastError != "") {
		return m.DisplaySleepConciseError
	}
	switch ds.State {
	case core.DisplaySleepDisabled:
		return m.DisplaySleepConciseDisabled
	case core.DisplaySleepSkippedExternal:
		return m.DisplaySleepConciseSkippedExternal
	default:
		if ds.DriftDetected {
			return m.DisplaySleepConciseDriftRecovered
		}
		return formatDisplaySleepLineFor(report, m)
	}
}

func formatLockOnLidCloseConciseLineFor(report core.StatusReport, m *cliCatalog) string {
	lk := report.Effective.LockOnLidClose
	if lk.FallbackWarning != nil && *lk.FallbackWarning != "" {
		switch report.Actual.ScreenLockPolicy.Mode {
		case core.ScreenLockDelay:
			return m.LockConciseFallbackDelay
		case core.ScreenLockOff:
			return m.LockConciseFallbackDisplayOnly
		default:
			return m.LockConciseFallbackUnknownPolicy
		}
	}
	if (lk.LastOutcome != nil && *lk.LastOutcome == core.LockOutcomeFailed) || (lk.LastError != nil && *lk.LastError != "") {
		return m.LockConciseFailed
	}
	if lk.LastOutcome != nil && *lk.LastOutcome == core.LockOutcomeFallbackDisplayOnly {
		if report.Actual.ScreenLockPolicy.Mode == core.ScreenLockOff {
			return m.LockConciseFallbackDisplayOnly
		}
		return m.LockConciseFallbackUnknownPolicy
	}
	switch lk.State {
	case core.LockStateDisabled:
		return m.LockConciseDisabled
	case core.LockStateSkippedExternal:
		return m.LockConciseSkippedExternal
	default:
		return formatLockOnLidCloseLineFor(report, m)
	}
}

func formatThermalConciseLineFor(report core.StatusReport, m *cliCatalog) string {
	th := report.Guardrails.Thermal
	pressure := th.Pressure
	if pressure == "" {
		pressure = report.Actual.ThermalPressure
	}
	if pressure == "" {
		pressure = core.ThermalUnknown
	}
	if th.Active {
		return m.ThermalConciseLocked
	}
	if pressure == core.ThermalUnknown {
		if report.Actual.DaemonRunning && isThermalGuardrailOff(report) {
			return m.ThermalConciseOffUnknown
		}
		return m.ThermalConciseUnknown
	}
	if report.Actual.DaemonRunning && isThermalGuardrailOff(report) {
		return m.ThermalConciseOffHigh
	}
	return m.ThermalConciseHigh
}

// formatPowerGuardReason preserves the shared conclusion and adds diagnostics in verbose mode.
func formatPowerGuardReason(reason, detail string, verbose bool) string {
	if verbose {
		return strings.TrimSuffix(reason, "\n") + " (" + detail + ")\n"
	}
	return reason
}

func formatThermalLineFor(report core.StatusReport, m *cliCatalog) string {
	th := report.Guardrails.Thermal
	pressure := th.Pressure
	if pressure == "" {
		pressure = report.Actual.ThermalPressure
	}
	if pressure == "" {
		pressure = core.ThermalUnknown
	}
	if !report.Actual.DaemonRunning {
		return fmt.Sprintf(m.ThermalDaemonStoppedFmt, pressure)
	}
	if isThermalGuardrailOff(report) {
		if pressure == core.ThermalUnknown {
			return m.ThermalOffUnknown
		}
		return fmt.Sprintf(m.ThermalOffFmt, pressure)
	}
	if th.Active {
		if pressure.TriggersThermalShutdown() {
			return fmt.Sprintf(m.ThermalLockedHighFmt, pressure)
		}
		return fmt.Sprintf(m.ThermalLockedCooledFmt, pressure)
	}
	if pressure == core.ThermalUnknown {
		return m.ThermalEnabledUnknown
	}
	return fmt.Sprintf(m.ThermalEnabledFmt, pressure)
}

func formatDisplaySleepLineFor(report core.StatusReport, m *cliCatalog) string {
	ds := report.Effective.DisplaySleep
	cfgMins := ds.TargetMinutes
	curStr := m.DisplaySleepUnknownVal
	if report.Actual.DisplaySleepMinutes != nil {
		curStr = fmt.Sprintf(m.DisplaySleepMinutesFmt, *report.Actual.DisplaySleepMinutes)
	}

	switch ds.State {
	case core.DisplaySleepDisabled:
		return fmt.Sprintf(m.DisplaySleepDisabledFmt, curStr)
	case core.DisplaySleepInactive:
		return fmt.Sprintf(m.DisplaySleepInactiveFmt, cfgMins)
	case core.DisplaySleepSkippedExternal:
		return fmt.Sprintf(m.DisplaySleepSkippedExternalFmt, cfgMins, curStr)
	case core.DisplaySleepActive:
		detail := fmt.Sprintf(m.DisplaySleepActiveDetailFmt, curStr)
		if report.Actual.OriginalDisplaySleep != nil {
			detail += fmt.Sprintf(m.DisplaySleepOriginalProfileFmt,
				report.Actual.OriginalDisplaySleep.AC, report.Actual.OriginalDisplaySleep.Battery)
		}
		if ds.DriftDetected {
			detail += m.DisplaySleepDriftRecovered
		}
		return fmt.Sprintf(m.DisplaySleepActiveLineFmt, cfgMins, detail)
	case core.DisplaySleepError:
		errMsg := m.DisplaySleepUnknownErr
		if ds.LastError != nil && *ds.LastError != "" {
			errMsg = *ds.LastError
		}
		return fmt.Sprintf(m.DisplaySleepErrorLineFmt, cfgMins, errMsg)
	default: // armed
		return fmt.Sprintf(m.DisplaySleepArmedLineFmt, cfgMins, curStr)
	}
}

func formatLockOnLidCloseLineFor(report core.StatusReport, m *cliCatalog) string {
	lk := report.Effective.LockOnLidClose
	switch lk.State {
	case core.LockStateDisabled:
		return m.LockDisabled
	case core.LockStateInactive:
		return m.LockInactive
	case core.LockStateSkippedExternal:
		return m.LockSkippedExternal
	default: // armed
		if lk.FallbackWarning != nil && *lk.FallbackWarning != "" {
			return fmt.Sprintf(m.LockFallbackLineFmt, *lk.FallbackWarning)
		}
		if lk.LastOutcome != nil && *lk.LastOutcome == core.LockOutcomeFailed && lk.LastError != nil {
			return fmt.Sprintf(m.LockFailedLineFmt, *lk.LastError)
		}
		if lk.LastTriggeredAt != nil && lk.LastOutcome != nil {
			ts := lk.LastTriggeredAt.Local().Format("2006-01-02 15:04")
			switch *lk.LastOutcome {
			case core.LockOutcomeLocked:
				return fmt.Sprintf(m.LockTriggeredSACFmt, ts)
			case core.LockOutcomeFallbackLocked:
				return fmt.Sprintf(m.LockTriggeredFallbackFmt, ts)
			case core.LockOutcomeSkippedNoConsoleUser:
				return fmt.Sprintf(m.LockSkippedNoConsoleUserFmt,
					formatScreenLockPolicyFor(report.Actual.ScreenLockPolicy, m))
			case core.LockOutcomeSkippedCooldown:
				return fmt.Sprintf(m.LockSkippedCooldownFmt,
					formatScreenLockPolicyFor(report.Actual.ScreenLockPolicy, m))
			}
		}
		return fmt.Sprintf(m.LockReadyLineFmt, formatScreenLockPolicyFor(report.Actual.ScreenLockPolicy, m))
	}
}

func formatExternalDisplayFor(ext *bool, m *cliCatalog) string {
	if ext == nil {
		return m.ExtDisplayUnknown
	}
	if *ext {
		return m.ExtDisplayConnected
	}
	return m.ExtDisplayNone
}

func formatScreenLockPolicyFor(p core.ScreenLockPolicy, m *cliCatalog) string {
	switch p.Mode {
	case core.ScreenLockImmediate:
		return m.ScreenLockImmediate
	case core.ScreenLockDelay:
		return fmt.Sprintf(m.ScreenLockDelayFmt, p.DelaySeconds)
	case core.ScreenLockOff:
		return m.ScreenLockOff
	default:
		return m.ScreenLockUnknown
	}
}

func formatPolicyLineFor(d core.DesiredStatus, now time.Time, m *cliCatalog) string {
	var cond string
	if d.On == core.OnBattery {
		cond = fmt.Sprintf(m.PolicyCondBattFmt, d.MinBattery, d.ResumeBattery)
	} else {
		cond = m.PolicyCondAC
	}

	leaseBatteryOverride := false
	for _, l := range d.ActiveLeases {
		if l.Policy.On != nil && *l.Policy.On == core.OnBattery {
			leaseBatteryOverride = true
			break
		}
	}

	if !d.Enabled {
		if leaseBatteryOverride && d.On != core.OnBattery {
			return fmt.Sprintf(m.PolicyNotEnabledLeaseBattFmt, cond)
		}
		return fmt.Sprintf(m.PolicyNotEnabledFmt, cond)
	}
	if d.ExpiresAt == nil {
		if d.On == core.OnAC {
			if leaseBatteryOverride {
				return m.PolicyIndefiniteACLeaseBatt
			}
			return m.PolicyIndefiniteAC
		}
		return fmt.Sprintf(m.PolicyIndefiniteBattFmt, d.MinBattery, d.ResumeBattery)
	}
	rem := d.ExpiresAt.Sub(now)
	expLocal := d.ExpiresAt.Local().Format("2006-01-02 15:04")
	if leaseBatteryOverride && d.On != core.OnBattery {
		return fmt.Sprintf(m.PolicyTimedLeaseBattFmt, cond, expLocal, formatRemainingFor(rem, m))
	}
	return fmt.Sprintf(m.PolicyTimedFmt, cond, expLocal, formatRemainingFor(rem, m))
}

func formatPowerSourceFor(src core.PowerSource, m *cliCatalog) string {
	switch src {
	case core.PowerAC:
		return m.PowerAC
	case core.PowerBattery:
		return m.PowerBattery
	default:
		return m.PowerUnknown
	}
}

func formatLidStateFor(lid core.LidState, m *cliCatalog) string {
	switch lid {
	case core.LidOpen:
		return m.LidOpen
	case core.LidClosed:
		return m.LidClosed
	default:
		return m.LidUnknown
	}
}

func formatRemainingFor(d time.Duration, m *cliCatalog) string {
	if d <= 0 {
		return m.RemLessThanMin
	}
	totalMinutes := int(d.Round(time.Minute) / time.Minute)
	if totalMinutes < 1 {
		return m.RemLessThanMin
	}
	hours := totalMinutes / 60
	mins := totalMinutes % 60
	switch {
	case hours > 0 && mins > 0:
		return fmt.Sprintf(m.RemHoursMinsFmt, hours, mins)
	case hours > 0:
		return fmt.Sprintf(m.RemHoursFmt, hours)
	default:
		return fmt.Sprintf(m.RemMinsFmt, mins)
	}
}

// FormatConfigText formats `lid-awake config get` output (spec section 3.3.3).
func FormatConfigText(cfg core.ConfigView) string {
	return FormatConfigTextFor(cfg, CurrentLanguage())
}

// FormatConfigTextFor formats `lid-awake config get` output in the given language.
func FormatConfigTextFor(cfg core.ConfigView, lang Language) string {
	m := catalogFor(lang)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("enabled:            %t\n", cfg.Enabled))
	b.WriteString(fmt.Sprintf("on:                 %s\n", cfg.On))
	b.WriteString(fmt.Sprintf(m.CfgMinBatteryLineFmt, cfg.MinBattery, cfg.ResumeBattery))
	if cfg.DisplaySleep == 0 {
		b.WriteString(m.CfgDisplaySleepZeroLine)
	} else {
		b.WriteString(fmt.Sprintf(m.CfgDisplaySleepLineFmt, cfg.DisplaySleep))
	}
	lockVal := "off"
	if cfg.LockOnLidClose {
		lockVal = "on"
	}
	b.WriteString(fmt.Sprintf("lock_on_lid_close:  %s\n", lockVal))
	b.WriteString(fmt.Sprintf("thermal_guardrail:  %s\n", cfg.ThermalGuardrail.Normalized()))
	if cfg.ExpiresAt == nil {
		b.WriteString(m.CfgExpiresNullLine)
	} else {
		b.WriteString(fmt.Sprintf("expires_at:         %s\n", cfg.ExpiresAt.UTC().Format(time.RFC3339)))
	}
	return b.String()
}

// FormatLeasePolicyOverrides renders non-nil per-lease policy overrides as CLI flags (e.g. "--on battery, --display-sleep 0").
// Returns empty string when all fields inherit global configuration.
func FormatLeasePolicyOverrides(p core.LeasePolicy) string {
	var parts []string
	if p.On != nil {
		parts = append(parts, fmt.Sprintf("--on %s", *p.On))
	}
	if p.DisplaySleep != nil {
		parts = append(parts, fmt.Sprintf("--display-sleep %d", *p.DisplaySleep))
	}
	if p.LockOnLidClose != nil {
		val := "off"
		if *p.LockOnLidClose {
			val = "on"
		}
		parts = append(parts, fmt.Sprintf("--lock-on-lid-close %s", val))
	}
	return strings.Join(parts, ", ")
}

// FormatLeaseListJSON serializes LeaseListResult as formatted JSON matching spec section 3.3.8.
func FormatLeaseListJSON(res core.LeaseListResult) (string, error) {
	if res.SchemaVersion == 0 {
		res.SchemaVersion = core.SchemaVersion
	}
	if res.Leases == nil {
		res.Leases = []core.Lease{}
	}
	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

// FormatLeaseListText renders human-readable `lid-awake lease list` output matching spec section 3.3.8.
func FormatLeaseListText(res core.LeaseListResult) string {
	return FormatLeaseListTextFor(res, CurrentLanguage())
}

// FormatLeaseListTextFor renders human-readable `lid-awake lease list` output in the given language.
func FormatLeaseListTextFor(res core.LeaseListResult, lang Language) string {
	m := catalogFor(lang)
	if len(res.Leases) == 0 {
		return m.LeaseListEmpty
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf(m.LeaseListHeaderFmt, len(res.Leases)))
	for _, lease := range res.Leases {
		mode := m.LeaseModeForeground
		if lease.Detached {
			mode = m.LeaseModeBackground
		}
		pidPart := fmt.Sprintf("PID %d", lease.PID)
		if lease.ChildPID != nil && *lease.ChildPID > 0 {
			if lease.Detached {
				pidPart = fmt.Sprintf("PID %d (wrapper %d)", *lease.ChildPID, lease.PID)
			} else {
				pidPart = fmt.Sprintf("PID %d (cli %d)", *lease.ChildPID, lease.PID)
			}
		}
		b.WriteString(fmt.Sprintf("  - %s [%s] %s · %s\n", lease.ID, mode, pidPart, lease.Command))

		startedStr := lease.StartedAt.Local().Format("2006-01-02 15:04:05")
		if overrides := FormatLeasePolicyOverrides(lease.Policy); overrides != "" {
			b.WriteString(fmt.Sprintf(m.LeaseListStartedOverrides, startedStr, overrides))
		} else {
			b.WriteString(fmt.Sprintf(m.LeaseListStartedInherit, startedStr))
		}
		if lease.Detached && lease.LogPath != nil && *lease.LogPath != "" {
			b.WriteString(fmt.Sprintf(m.LeaseListLogFmt, *lease.LogPath))
		}
		b.WriteString(fmt.Sprintf(m.LeaseListStopFmt, lease.ID))
	}
	return b.String()
}
