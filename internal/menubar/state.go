package menubar

import (
	"fmt"
	"strings"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/cli"
	"git.epurs.com/agentteams/lid-awake/internal/core"
)

// DeriveVisualState deterministically maps ControllerState to one of the 5 visual states
// and base icon fill style using the strict priority order in spec §14.2:
//  1. thermal-locked
//  2. degraded
//  3. warning
//  4. enabled
//  5. disabled
func DeriveVisualState(state ControllerState) (VisualState, IconStyle) {
	// Priority 2 guard when offline/unauthorized/no status: daemon_running is false so Priority 1 cannot match.
	if !state.Online || state.Unauthorized || state.Status == nil || !state.Status.Actual.DaemonRunning {
		return VisualStateDegraded, IconStyleDegraded
	}

	s := state.Status

	// Priority 1: thermal-locked (highest priority when daemon is running).
	if s.Guardrails.Thermal.Active || reasonIs(s, core.ReasonThermal) {
		return VisualStateThermalLocked, IconStyleHollow
	}

	// Priority 2: degraded (e.g. FileVault pre-login state_loaded == false).
	if !s.Actual.StateLoaded {
		return VisualStateDegraded, IconStyleDegraded
	}

	// Priority 3: warning.
	if isWarningState(s) {
		if !s.WillSleepOnLidClose {
			return VisualStateWarning, IconStyleSolid
		}
		return VisualStateWarning, IconStyleHollow
	}

	// Priority 4: enabled.
	if !s.WillSleepOnLidClose && s.Effective.Awake {
		return VisualStateEnabled, IconStyleSolid
	}

	// Priority 5: disabled (default).
	return VisualStateDisabled, IconStyleHollow
}

func isWarningState(s *SanitizedStatus) bool {
	hasDemand := s.DesiredEnabled || len(s.Leases) > 0
	// ① Power/battery guardrail paused while there is active demand.
	if hasDemand && (reasonIs(s, core.ReasonOnBattery) || reasonIs(s, core.ReasonLowBattery)) {
		return true
	}
	// ② Sleep drift or mismatch between effective.awake and actual will_sleep_on_lid_close.
	if s.Effective.DriftDetected || reasonIs(s, core.ReasonConfigDrift) {
		return true
	}
	if !s.Effective.Awake && !s.WillSleepOnLidClose {
		return true
	}
	if s.Effective.Awake && s.WillSleepOnLidClose {
		return true
	}
	// ③ Display sleep error or drift.
	if s.Effective.DisplaySleep.State == core.DisplaySleepError || s.Effective.DisplaySleep.DriftDetected {
		return true
	}
	// ④ Screen lock fallback warning or failure.
	if s.Effective.LockOnLidClose.FallbackWarning != nil && *s.Effective.LockOnLidClose.FallbackWarning != "" {
		return true
	}
	if s.Effective.LockOnLidClose.LastOutcome != nil && *s.Effective.LockOnLidClose.LastOutcome == core.LockOutcomeFailed {
		return true
	}
	return false
}

func reasonIs(s *SanitizedStatus, target core.Reason) bool {
	return s != nil && s.Effective.Reason != nil && *s.Effective.Reason == target
}

func isThermalGuardrailOff(s *SanitizedStatus) bool {
	if s == nil || s.Guardrails.Thermal.Active {
		return false
	}
	if s.DesiredThermalMode == core.ThermalGuardrailOff {
		return true
	}
	return s.DesiredThermalMode == "" && s.Guardrails.Thermal.Supported && !s.Guardrails.Thermal.Enabled
}

// BuildViewModel builds the complete localized, privacy-safe ViewModel from ControllerState.
func BuildViewModel(state ControllerState, now time.Time, lang cli.Language) ViewModel {
	m := menuCatalogFor(lang)
	vis, iconStyle := DeriveVisualState(state)

	vm := ViewModel{
		SessionActive:      state.SessionActive,
		VisualState:        vis,
		IconStyle:          iconStyle,
		NoticeLines:        []string{},
		CopyInstallTitle:   m.CopyInstallTitle,
		CopyInstallCommand: InstallCommand,
		EnableACTitle:      m.EnableAC,
		EnableBatteryTitle: m.EnableBattery,
		TimedMenuTitle:     m.TimedMenuTitle,
		TimedOptions:       buildTimedOptions(m),
		DisableTitle:       m.Disable,
		LeaseSectionTitle:  m.LeasesNone,
		Leases:             []LeaseMenuItem{},
		RefreshTitle:       m.RefreshNow,
		QuitTitle:          m.QuitMenuBar,
	}

	// Inactive session (Fast User Switching): keep view strictly cleared of any cached user status/leases.
	if !state.SessionActive {
		vm.VisualState = VisualStateDegraded
		vm.IconStyle = IconStyleDegraded
		vm.HeaderTitle = m.HeaderSessionInactive
		vm.AccessibilityDescription = m.A11ySessionInactive
		vm.Tooltip = m.A11ySessionInactive
		vm.ActionsEnabled = false
		return vm
	}

	// Offline or unauthorized (daemon not reachable / LOCAL_PEERCRED rejected):
	// Strictly report lid-close outcome as Unknown (spec §14.2), never guess.
	if !state.Online || state.Unauthorized || state.Status == nil || !state.Status.Actual.DaemonRunning {
		vm.ActionsEnabled = false
		if state.Unauthorized {
			vm.HeaderTitle = m.HeaderUnknownUnauthorized
			vm.NoticeLines = append(vm.NoticeLines, m.NoticeUnauthorized)
			vm.AccessibilityDescription = m.A11yDegradedUnauthorized
			vm.Tooltip = m.A11yDegradedUnauthorized
		} else {
			vm.HeaderTitle = m.HeaderUnknownDaemonStopped
			vm.ShowCopyInstall = true
			vm.AccessibilityDescription = m.A11yDegradedOffline
			vm.Tooltip = m.A11yDegradedOffline
		}
		return vm
	}

	s := state.Status
	vm.ActionsEnabled = s.Actual.StateLoaded

	// Checked states for persistent policy toggles.
	vm.EnableACChecked = s.DesiredEnabled && s.DesiredOn == core.OnAC
	vm.EnableBatteryChecked = s.DesiredEnabled && s.DesiredOn == core.OnBattery

	// When thermal-locked, explicitly label enable items as unlocking & re-enabling (spec §14.3).
	if vis == VisualStateThermalLocked {
		vm.EnableACTitle = m.EnableACThermalUnlock
		vm.EnableBatteryTitle = m.EnableBatteryThermalUnlock
	}

	// 1. Header title: strictly driven by actual will_sleep_on_lid_close (spec §14.2).
	vm.HeaderTitle = buildHeaderTitle(s, now, m)

	// 2. Environment summary (power, battery, lid, external display, thermal pressure).
	vm.EnvSummary = buildEnvSummary(s, m)

	// 3. Policy summary (display-sleep, screen lock, optional external display & thermal-off notes).
	vm.PolicySummary = buildPolicySummary(s, m)

	// 4. Notice / alert / explanation lines (strictly separated from actual will_sleep_on_lid_close).
	vm.NoticeLines = buildNoticeLines(s, vis, state.Notice, m)

	// 5. Privacy-safe active leases: count + ID + foreground/background tag ONLY (spec §14.3 & §14.5).
	if len(s.Leases) == 0 {
		vm.LeaseSectionTitle = m.LeasesNone
	} else {
		vm.LeaseSectionTitle = fmt.Sprintf(m.LeasesHeaderFmt, len(s.Leases))
		vm.Leases = make([]LeaseMenuItem, 0, len(s.Leases))
		for _, l := range s.Leases {
			modeTag := m.LeaseModeForeground
			if l.Detached {
				modeTag = m.LeaseModeBackground
			}
			vm.Leases = append(vm.Leases, LeaseMenuItem{
				ID:          l.ID,
				Detached:    l.Detached,
				Label:       fmt.Sprintf("%s [%s]", l.ID, modeTag),
				StopTitle:   m.StopLease,
				StopEnabled: vm.ActionsEnabled,
			})
		}
	}

	// 6. AccessibilityDescription (VoiceOver) & Tooltip: concise, localized, zero secrets/commands/paths.
	vm.AccessibilityDescription, vm.Tooltip = buildA11yAndTooltip(s, vis, m)

	return vm
}

func buildTimedOptions(m *menuCatalog) []TimedOption {
	opts := make([]TimedOption, 0, len(TimedEnableDurations))
	for _, dur := range TimedEnableDurations {
		label := dur
		if localized, ok := m.TimedDurationLabels[dur]; ok {
			label = localized
		}
		opts = append(opts, TimedOption{
			Duration: dur,
			Title:    label,
		})
	}
	return opts
}

func buildHeaderTitle(s *SanitizedStatus, now time.Time, m *menuCatalog) string {
	if !s.WillSleepOnLidClose {
		base := m.HeaderWillNotSleep
		// Only attach active-policy/lease suffix when effective.awake is actually true;
		// if effective.awake is false (e.g., thermal-locked or disabled yet sleep restore failed),
		// do not falsely describe it as actively keeping awake.
		if !s.Effective.Awake {
			return base
		}
		leaseCount := len(s.Leases)
		switch {
		case s.DesiredEnabled && s.DesiredExpiresAt != nil && leaseCount > 0:
			rem := s.DesiredExpiresAt.Sub(now)
			return base + fmt.Sprintf(m.HeaderSuffixRemainingAndLeasesFmt, formatDurationCompact(rem, m), leaseCount)
		case s.DesiredEnabled && leaseCount > 0:
			return base + fmt.Sprintf(m.HeaderSuffixPolicyAndLeasesFmt, leaseCount)
		case s.DesiredEnabled && s.DesiredExpiresAt != nil:
			rem := s.DesiredExpiresAt.Sub(now)
			return base + fmt.Sprintf(m.HeaderSuffixRemainingFmt, formatDurationCompact(rem, m))
		case s.DesiredEnabled && s.DesiredExpiresAt == nil:
			return base + m.HeaderSuffixIndefinite
		case leaseCount > 0:
			return base + fmt.Sprintf(m.HeaderSuffixLeasesOnlyFmt, leaseCount)
		default:
			return base
		}
	}
	return m.HeaderWillSleep
}

func buildEnvSummary(s *SanitizedStatus, m *menuCatalog) string {
	power := m.PowerUnknown
	switch s.Actual.PowerSource {
	case core.PowerAC:
		power = m.PowerAC
	case core.PowerBattery:
		power = m.PowerBattery
	}

	lid := m.LidUnknown
	switch s.Actual.LidState {
	case core.LidOpen:
		lid = m.LidOpen
	case core.LidClosed:
		lid = m.LidClosed
	}

	ext := m.ExternalUnknown
	if s.Actual.ExternalDisplay != nil {
		if *s.Actual.ExternalDisplay {
			ext = m.ExternalConnected
		} else {
			ext = m.ExternalNone
		}
	}

	pressure := string(s.Actual.ThermalPressure)
	if pressure == "" {
		pressure = string(core.ThermalUnknown)
	}

	return fmt.Sprintf(m.EnvSummaryFmt, power, s.Actual.BatteryPercent, lid, ext, pressure)
}

func buildPolicySummary(s *SanitizedStatus, m *menuCatalog) string {
	dsState := formatDisplaySleepSummary(s, m)
	lockState := formatLockSummary(s, m)

	parts := []string{
		fmt.Sprintf(m.PolicyDisplaySleepFmt, dsState),
		fmt.Sprintf(m.PolicyLockFmt, lockState),
	}
	if s.Actual.ExternalDisplay != nil && *s.Actual.ExternalDisplay {
		parts = append(parts, m.PolicyExternalSkipped)
	}
	if isThermalGuardrailOff(s) {
		parts = append(parts, m.PolicyThermalGuardrailOff)
	}
	return strings.Join(parts, " · ")
}

func formatDisplaySleepSummary(s *SanitizedStatus, m *menuCatalog) string {
	target := s.Effective.DisplaySleep.TargetMinutes
	if target == 0 && s.DesiredDisplaySleep == 0 {
		return m.DisplaySleepOff
	}
	mins := target
	if mins == 0 {
		mins = s.DesiredDisplaySleep
	}
	stateText := m.StateInactive
	switch s.Effective.DisplaySleep.State {
	case core.DisplaySleepDisabled:
		return m.DisplaySleepOff
	case core.DisplaySleepArmed:
		stateText = m.StateArmed
	case core.DisplaySleepActive:
		stateText = m.StateActive
	case core.DisplaySleepSkippedExternal:
		stateText = m.StateSkippedExternal
	case core.DisplaySleepError:
		stateText = m.StateError
	case core.DisplaySleepInactive:
		stateText = m.StateInactive
	}
	return fmt.Sprintf(m.DisplaySleepMinutesStateFmt, mins, stateText)
}

func formatLockSummary(s *SanitizedStatus, m *menuCatalog) string {
	switch s.Effective.LockOnLidClose.State {
	case core.LockStateDisabled:
		return m.LockOff
	case core.LockStateArmed:
		return fmt.Sprintf(m.LockOnStateFmt, m.StateArmed)
	case core.LockStateSkippedExternal:
		return fmt.Sprintf(m.LockOnStateFmt, m.StateSkippedExternal)
	case core.LockStateInactive:
		if !s.DesiredLockOnClose {
			return m.LockOff
		}
		return fmt.Sprintf(m.LockOnStateFmt, m.StateInactive)
	default:
		if s.DesiredLockOnClose {
			return m.LockOn
		}
		return m.LockOff
	}
}

func buildNoticeLines(s *SanitizedStatus, vis VisualState, actionNotice *ActionNotice, m *menuCatalog) []string {
	lines := make([]string, 0, 4)

	// 1. Action feedback (e.g. forbidden on lease_stop) comes first so user sees result of their click.
	if actionNotice != nil {
		switch actionNotice.Kind {
		case NoticeLeaseForbidden:
			lines = append(lines, fmt.Sprintf(m.NoticeLeaseForbiddenFmt, actionNotice.LeaseID))
		case NoticeLeaseNotFound:
			lines = append(lines, fmt.Sprintf(m.NoticeLeaseNotFoundFmt, actionNotice.LeaseID))
		case NoticeUnauthorized:
			lines = append(lines, m.NoticeUnauthorized)
		case NoticeActionFailed:
			lines = append(lines, fmt.Sprintf(m.NoticeActionFailedFmt, actionNotice.ErrorCode))
		}
	}

	// 2. Thermal-locked (Priority 1) — distinguish sleep-restore failure!
	if vis == VisualStateThermalLocked {
		if !s.WillSleepOnLidClose {
			lines = append(lines, fmt.Sprintf(m.NoticeThermalLockedRestoreFailedFmt, ManualSleepRecoveryCommand))
		} else {
			lines = append(lines, m.NoticeThermalLocked)
		}
	}

	// 3. FileVault state_loaded == false (Priority 2 while daemon running).
	if !s.Actual.StateLoaded {
		lines = append(lines, m.NoticeStateNotLoaded)
	}

	// 4. Disabled persistent policy with active leases: explicitly distinguish keeping-awake vs paused (spec §14.3).
	if !s.DesiredEnabled && len(s.Leases) > 0 {
		if s.Effective.Awake && !s.WillSleepOnLidClose {
			lines = append(lines, fmt.Sprintf(m.NoticeDisabledLeasesActiveFmt, len(s.Leases)))
		} else if !s.Effective.Awake {
			reasonLabel := localizeReason(s.Effective.Reason, m)
			lines = append(lines, fmt.Sprintf(m.NoticeDisabledLeasesPausedFmt, len(s.Leases), reasonLabel))
		}
	}

	// 5. Guardrail / drift / mismatch reasons (avoid duplicating thermal notice already added above).
	if s.Effective.Reason != nil {
		switch *s.Effective.Reason {
		case core.ReasonOnBattery:
			if s.DesiredEnabled || len(s.Leases) == 0 {
				lines = append(lines, m.NoticeOnBattery)
			}
		case core.ReasonLowBattery:
			lines = append(lines, fmt.Sprintf(m.NoticeLowBatteryFmt, s.Actual.BatteryPercent, s.DesiredMinBattery, s.DesiredResumeBatt))
		case core.ReasonExpired:
			if !s.DesiredEnabled && len(s.Leases) == 0 {
				lines = append(lines, m.NoticeExpired)
			}
		case core.ReasonConfigDrift:
			if s.Effective.Awake {
				lines = append(lines, m.NoticeConfigDriftRecovered)
			} else {
				lines = append(lines, m.NoticeConfigDriftFailed)
			}
		}
	} else if s.Effective.DriftDetected {
		lines = append(lines, m.NoticeConfigDriftRecovered)
	}

	// 6. Sleep mismatch when policy expects sleep (effective.awake == false) yet actual will_sleep_on_lid_close == false
	// (non-thermal cases; thermal case already covered with explicit recovery command above).
	if vis != VisualStateThermalLocked && !s.Effective.Awake && !s.WillSleepOnLidClose {
		lines = append(lines, fmt.Sprintf(m.NoticeSleepNotRestoredFmt, ManualSleepRecoveryCommand))
	}

	// 7. Display sleep error or drift.
	if s.Effective.DisplaySleep.State == core.DisplaySleepError {
		lines = append(lines, m.NoticeDisplaySleepError)
	} else if s.Effective.DisplaySleep.DriftDetected {
		lines = append(lines, m.NoticeDisplaySleepDrift)
	}

	// 8. Lock fallback warning or failure.
	if s.Effective.LockOnLidClose.LastOutcome != nil && *s.Effective.LockOnLidClose.LastOutcome == core.LockOutcomeFailed {
		lines = append(lines, m.NoticeLockFailed)
	} else if s.Effective.LockOnLidClose.FallbackWarning != nil && *s.Effective.LockOnLidClose.FallbackWarning != "" {
		lines = append(lines, m.NoticeLockFallbackWarning)
	}

	// 9. Clean disabled hint when no other notices and policy is off.
	if vis == VisualStateDisabled && len(lines) == 0 {
		lines = append(lines, m.NoticeDisabledIdle)
	}

	return lines
}

func buildA11yAndTooltip(s *SanitizedStatus, vis VisualState, m *menuCatalog) (string, string) {
	var base string
	switch vis {
	case VisualStateThermalLocked:
		if !s.WillSleepOnLidClose {
			base = m.A11yThermalLockedRestoreFailed
		} else {
			base = m.A11yThermalLocked
		}
	case VisualStateDegraded:
		if !s.Actual.StateLoaded {
			base = m.A11yDegradedStateNotLoaded
		} else {
			base = m.A11yDegradedOffline
		}
	case VisualStateWarning:
		base = m.A11yWarning
	case VisualStateEnabled:
		base = m.A11yEnabled
	default:
		base = m.A11yDisabled
	}

	tooltip := base
	if len(s.Leases) > 0 {
		tooltip = fmt.Sprintf(m.TooltipWithLeasesFmt, base, len(s.Leases))
	}
	return base, tooltip
}

func localizeReason(r *core.Reason, m *menuCatalog) string {
	if r == nil {
		return m.ReasonUnknown
	}
	switch *r {
	case core.ReasonOnBattery:
		return m.ReasonOnBattery
	case core.ReasonLowBattery:
		return m.ReasonLowBattery
	case core.ReasonThermal:
		return m.ReasonThermal
	case core.ReasonConfigDrift:
		return m.ReasonConfigDrift
	case core.ReasonExpired:
		return m.ReasonExpired
	default:
		return string(*r)
	}
}

func formatDurationCompact(d time.Duration, m *menuCatalog) string {
	if d <= 0 {
		return m.DurationLessThanMin
	}
	totalMins := int(d / time.Minute)
	if totalMins < 1 {
		return m.DurationLessThanMin
	}
	hours := totalMins / 60
	mins := totalMins % 60
	if hours > 0 && mins > 0 {
		return fmt.Sprintf(m.DurationHoursMinsFmt, hours, mins)
	}
	if hours > 0 {
		return fmt.Sprintf(m.DurationHoursFmt, hours)
	}
	return fmt.Sprintf(m.DurationMinsFmt, mins)
}
