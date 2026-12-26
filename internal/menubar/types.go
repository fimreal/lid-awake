package menubar

import (
	"context"
	"errors"
	"strings"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
)

const (
	// DefaultPollInterval is the background polling initiation interval while the GUI session is active (spec §14.4).
	DefaultPollInterval = 3 * time.Second
	// DefaultCallTimeout is the per-request UDS IPC I/O timeout (spec §14.4: 3s poll + 2s timeout = 5s worst-case).
	DefaultCallTimeout = 2 * time.Second
	// DefaultStopLeaseTimeout allows the daemon's 2s SIGTERM grace period plus IPC overhead.
	DefaultStopLeaseTimeout = 6 * time.Second
	// DefaultImmediateRefreshBudget is the max latency allowed to initiate an immediate refresh (spec §14.4).
	DefaultImmediateRefreshBudget = 100 * time.Millisecond

	// ExitEnvUnsupported matches spec §7.1 & §14.6 exit code 3 for headless / non-WindowServer environments.
	ExitEnvUnsupported = 3

	// InstallCommand is the clipboard-only command offered when the daemon is not running (spec §14.3).
	InstallCommand = "sudo lid-awake install"
	// ManualSleepRecoveryCommand is shown when thermal guardrail is locked yet restoring system sleep failed (spec §14.2).
	ManualSleepRecoveryCommand = "sudo pmset -a disablesleep 0"
)

// DefaultBackoffIntervals defines the disconnect reconnect ladder capped at 10s (spec §14.4).
var DefaultBackoffIntervals = []time.Duration{
	3 * time.Second,
	5 * time.Second,
	10 * time.Second,
}

// TimedEnableDurations lists the fixed MVP timed-enable presets (spec §14.3 & §14.7).
var TimedEnableDurations = []string{"30m", "1h", "2h", "4h"}

// AllowedIPCOps enumerates the strict least-privilege IPC whitelist for the menu bar client (spec §14.4).
var AllowedIPCOps = []string{
	ipc.OpPing,
	ipc.OpStatus,
	ipc.OpLeaseList,
	ipc.OpConfigGet,
	ipc.OpEnable,
	ipc.OpDisable,
	ipc.OpLeaseStop,
}

// ForbiddenIPCOps enumerates IPC ops the menu bar client must never invoke (spec §14.4).
var ForbiddenIPCOps = []string{
	ipc.OpAcquireLease,
	ipc.OpUpdateLease,
	ipc.OpPrepareUninstall,
}

// ErrNoGUISession indicates no active macOS WindowServer / Aqua graphical session is available.
var ErrNoGUISession = errors.New("no graphical desktop session available")

// VisualState is one of the 5 deterministic menu bar visual states (spec §14.2).
type VisualState string

const (
	VisualStateThermalLocked VisualState = "thermal-locked"
	VisualStateDegraded      VisualState = "degraded"
	VisualStateWarning       VisualState = "warning"
	VisualStateEnabled       VisualState = "enabled"
	VisualStateDisabled      VisualState = "disabled"
)

// IconStyle communicates the base laptop silhouette fill to the macOS template icon renderer (spec §14.2).
type IconStyle string

const (
	IconStyleSolid    IconStyle = "solid"
	IconStyleHollow   IconStyle = "hollow"
	IconStyleDegraded IconStyle = "degraded"
)

// MenuStatusClient abstracts UDS IPC calls used by the menu bar GUI (spec §9.1).
type MenuStatusClient interface {
	Ping(ctx context.Context) (ipc.PingResponse, error)
	Status(ctx context.Context) (core.StatusReport, error)
	Enable(ctx context.Context, on core.OnPolicy, forDuration string) (core.StatusReport, error)
	Disable(ctx context.Context) (core.StatusReport, error)
	ListLeases(ctx context.Context) ([]core.Lease, error)
	StopLease(ctx context.Context, leaseID string) (core.LeaseStopResult, error)
}

// GUIEnvironmentChecker checks whether a macOS graphical desktop session (WindowServer) is available
// and whether the current user's console session is currently active (spec §14.5 & §14.6).
type GUIEnvironmentChecker interface {
	CheckGUIEnvironment(ctx context.Context) (sessionActive bool, err error)
}

// SafeLease holds ONLY privacy-safe lease metadata allowed in the menu bar UI (spec §14.3 & §14.5).
// Command, arguments, PID, child PID, and log_path are intentionally excluded so they can never leak
// into menus, tooltips, VoiceOver accessibility descriptions, or diagnostic logs.
type SafeLease struct {
	ID       string `json:"id"`
	Detached bool   `json:"detached"`
}

// SanitizedStatus is a privacy-safe copy of core.StatusReport cached by the menu bar controller.
type SanitizedStatus struct {
	WillSleepOnLidClose bool
	Effective           core.EffectiveStatus
	DesiredEnabled      bool
	DesiredOn           core.OnPolicy
	DesiredMinBattery   int
	DesiredResumeBatt   int
	DesiredDisplaySleep int
	DesiredLockOnClose  bool
	DesiredThermalMode  core.ThermalGuardrailMode
	DesiredExpiresAt    *time.Time
	Leases              []SafeLease
	Actual              core.ActualStatus
	Guardrails          core.GuardrailsStatus
}

// SanitizeStatusReport converts a core.StatusReport into a SanitizedStatus, stripping all lease
// commands, arguments, PIDs, and log paths immediately on ingestion.
func SanitizeStatusReport(r core.StatusReport) SanitizedStatus {
	leases := make([]SafeLease, 0, len(r.Desired.ActiveLeases))
	for _, l := range r.Desired.ActiveLeases {
		id := sanitizeSafeToken(l.ID)
		if id == "" {
			continue
		}
		leases = append(leases, SafeLease{
			ID:       id,
			Detached: l.Detached,
		})
	}
	var expCopy *time.Time
	if r.Desired.ExpiresAt != nil {
		t := *r.Desired.ExpiresAt
		expCopy = &t
	}
	thermalMode := r.Desired.ThermalGuardrail
	if thermalMode == "" {
		if r.Guardrails.Thermal.Supported && !r.Guardrails.Thermal.Enabled && !r.Guardrails.Thermal.Active {
			thermalMode = core.ThermalGuardrailOff
		} else {
			thermalMode = core.DefaultThermalGuardrail
		}
	}
	actual := r.Actual
	if actual.ThermalPressure == "" {
		actual.ThermalPressure = core.ThermalUnknown
	}
	if actual.PowerSource == "" {
		actual.PowerSource = core.PowerUnknown
	}
	if actual.LidState == "" {
		actual.LidState = core.LidUnknown
	}
	guardrails := r.Guardrails
	if guardrails.Thermal.Pressure == "" {
		guardrails.Thermal.Pressure = actual.ThermalPressure
	}
	return SanitizedStatus{
		WillSleepOnLidClose: r.WillSleepOnLidClose,
		Effective:           r.Effective,
		DesiredEnabled:      r.Desired.Enabled,
		DesiredOn:           r.Desired.On,
		DesiredMinBattery:   r.Desired.MinBattery,
		DesiredResumeBatt:   r.Desired.ResumeBattery,
		DesiredDisplaySleep: r.Desired.DisplaySleep,
		DesiredLockOnClose:  r.Desired.LockOnLidClose,
		DesiredThermalMode:  thermalMode,
		DesiredExpiresAt:    expCopy,
		Leases:              leases,
		Actual:              actual,
		Guardrails:          guardrails,
	}
}

func sanitizeSafeToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Strip control characters defensively; lease IDs are expected to be short identifiers like "lease-1".
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r >= 0x20 && r != 0x7f {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ActionNoticeKind classifies structured, privacy-safe action feedback shown in the menu header.
type ActionNoticeKind string

const (
	NoticeNone            ActionNoticeKind = ""
	NoticeLeaseForbidden  ActionNoticeKind = "lease-forbidden"
	NoticeLeaseNotFound   ActionNoticeKind = "lease-not-found"
	NoticeActionFailed    ActionNoticeKind = "action-failed"
	NoticeUnauthorized    ActionNoticeKind = "unauthorized"
)

// ActionNotice holds structured feedback from the latest user-initiated menu action.
type ActionNotice struct {
	Kind      ActionNoticeKind
	LeaseID   string
	ErrorCode string
}

// ControllerState is the complete pure-Go state snapshot fed into DeriveVisualState and BuildViewModel.
type ControllerState struct {
	SessionActive bool
	Online        bool
	Unauthorized  bool
	LastErrorCode string
	Status        *SanitizedStatus
	Notice        *ActionNotice
}

// TimedOption represents one preset item under the "Timed Enable" submenu.
type TimedOption struct {
	Duration string `json:"duration"`
	Title    string `json:"title"`
}

// LeaseMenuItem represents one privacy-safe lease row in the menu.
type LeaseMenuItem struct {
	ID          string `json:"id"`
	Detached    bool   `json:"detached"`
	Label       string `json:"label"`
	StopTitle   string `json:"stop_title"`
	StopEnabled bool   `json:"stop_enabled"`
}

// ViewModel is the complete, localized, privacy-safe rendering model passed to the macOS AppKit shell.
type ViewModel struct {
	SessionGen               uint64          `json:"session_gen"`
	ViewVersion              uint64          `json:"view_version"`
	SessionActive            bool            `json:"session_active"`
	VisualState              VisualState     `json:"visual_state"`
	IconStyle                IconStyle       `json:"icon_style"`
	AccessibilityDescription string          `json:"accessibility_description"`
	Tooltip                  string          `json:"tooltip"`
	HeaderTitle              string          `json:"header_title"`
	EnvSummary               string          `json:"env_summary"`
	PolicySummary            string          `json:"policy_summary"`
	NoticeLines              []string        `json:"notice_lines"`
	ShowCopyInstall          bool            `json:"show_copy_install"`
	CopyInstallTitle         string          `json:"copy_install_title"`
	CopyInstallCommand       string          `json:"copy_install_command"`
	ActionsEnabled           bool            `json:"actions_enabled"`
	EnableACTitle            string          `json:"enable_ac_title"`
	EnableACChecked          bool            `json:"enable_ac_checked"`
	EnableBatteryTitle       string          `json:"enable_battery_title"`
	EnableBatteryChecked     bool            `json:"enable_battery_checked"`
	TimedMenuTitle           string          `json:"timed_menu_title"`
	TimedOptions             []TimedOption   `json:"timed_options"`
	DisableTitle             string          `json:"disable_title"`
	LeaseSectionTitle        string          `json:"lease_section_title"`
	Leases                   []LeaseMenuItem `json:"leases"`
	RefreshTitle             string          `json:"refresh_title"`
	QuitTitle                string          `json:"quit_title"`
}
