package core

import "time"

const (
	SchemaVersion     = 1
	DefaultMinBattery = 20
	MinBatteryLow     = 5
	MinBatteryHigh    = 95
	BatteryHysteresis = 5

	DefaultDisplaySleep     = 1
	DisplaySleepMin         = 0
	DisplaySleepMax         = 180
	DefaultLockOnLidClose   = true
	DefaultThermalGuardrail = ThermalGuardrailOn

	DefaultLidCloseDebounce   = 1500 * time.Millisecond
	DefaultLockCooldown       = 5 * time.Second
	DefaultLockTotalTimeout   = 5 * time.Second
	DefaultLockSACTimeout     = 3 * time.Second
	DefaultLockFBTimeout      = 2 * time.Second
	DefaultProbeTimeout       = 2 * time.Second
	DefaultPolicyProbeTimeout = 2 * time.Second
	DefaultPolicyProbeTTL     = 30 * time.Second
	DefaultStatusPolicyWait   = 50 * time.Millisecond
	DefaultLeaseStopGrace     = 2 * time.Second

	ThermalSupportedNote = "已启用（trapping 及以上触发保护并锁定，不自动恢复）"
)

type OnPolicy string

const (
	OnAC      OnPolicy = "ac"
	OnBattery OnPolicy = "battery"
)

func (o OnPolicy) Valid() bool {
	return o == OnAC || o == OnBattery
}

type PowerSource string

const (
	PowerAC      PowerSource = "ac"
	PowerBattery PowerSource = "battery"
	PowerUnknown PowerSource = "unknown"
)

type LidState string

const (
	LidOpen    LidState = "open"
	LidClosed  LidState = "closed"
	LidUnknown LidState = "unknown"
)

type ThermalGuardrailMode string

const (
	ThermalGuardrailOn  ThermalGuardrailMode = "on"
	ThermalGuardrailOff ThermalGuardrailMode = "off"
)

func (m ThermalGuardrailMode) Valid() bool {
	return m == ThermalGuardrailOn || m == ThermalGuardrailOff
}

// Normalized returns ThermalGuardrailOff only when explicitly set to "off";
// all other values (including empty zero value) default safely to ThermalGuardrailOn.
func (m ThermalGuardrailMode) Normalized() ThermalGuardrailMode {
	if m == ThermalGuardrailOff {
		return ThermalGuardrailOff
	}
	return ThermalGuardrailOn
}

func (m ThermalGuardrailMode) IsOff() bool {
	return m == ThermalGuardrailOff
}

func (m ThermalGuardrailMode) IsEnabled() bool {
	return m != ThermalGuardrailOff
}

type ThermalPressure string

const (
	ThermalNominal  ThermalPressure = "nominal"
	ThermalModerate ThermalPressure = "moderate"
	ThermalHeavy    ThermalPressure = "heavy"
	ThermalTrapping ThermalPressure = "trapping"
	ThermalSleeping ThermalPressure = "sleeping"
	ThermalUnknown  ThermalPressure = "unknown"
)

// TriggersThermalShutdown reports whether p is at or above Trapping (trapping / sleeping).
// Nominal, moderate, and heavy (normal Apple Silicon active throttling) do not trigger shutdown.
func (p ThermalPressure) TriggersThermalShutdown() bool {
	switch p {
	case ThermalTrapping, ThermalSleeping:
		return true
	default:
		return false
	}
}

// TriggersGuardrail is retained as an alias for TriggersThermalShutdown.
func (p ThermalPressure) TriggersGuardrail() bool {
	return p.TriggersThermalShutdown()
}

// FormatThermalGuardrailNote returns the spec-aligned human-readable note for guardrails.thermal.note.
func FormatThermalGuardrailNote(daemonRunning, enabled, active bool, current, tripped ThermalPressure) string {
	if current == "" {
		current = ThermalUnknown
	}
	if !daemonRunning {
		if current == ThermalUnknown {
			return "后台服务未运行；无法读取系统热压力等级（已安全降级为 unknown）"
		}
		return "后台服务未运行（温度护栏由 daemon 实时监控，trapping 及以上触发锁定保护）"
	}
	if !enabled {
		if current == ThermalUnknown {
			return "温度护栏已关闭（无法读取系统热压力等级，已安全降级为 unknown）"
		}
		return "已关闭（护栏已关闭，不告警不阻断）"
	}
	if active {
		if current.TriggersThermalShutdown() {
			return "已触发温度护栏（当前 " + string(current) + "），已关闭防睡并锁定，不自动恢复；待降温后需显式运行 lid-awake enable"
		}
		if tripped != "" && tripped != ThermalUnknown {
			return "已触发温度护栏（触发时 " + string(tripped) + "，当前 " + string(current) + "），仍处于锁定状态且不自动恢复；请显式运行 lid-awake enable 解除"
		}
		return "已触发温度护栏（当前 " + string(current) + "），仍处于锁定状态且不自动恢复；请显式运行 lid-awake enable 解除"
	}
	if current == ThermalUnknown {
		return "无法读取系统热压力等级（已安全降级为 unknown，暂未触发保护）"
	}
	return ThermalSupportedNote
}

type Reason string

const (
	ReasonThermal       Reason = "thermal"
	ReasonOnBattery     Reason = "on-battery"
	ReasonLowBattery    Reason = "low-battery"
	ReasonExpired       Reason = "expired"
	ReasonDaemonStopped Reason = "daemon-stopped"
	ReasonConfigDrift   Reason = "config-drift"
)

type DisplaySleepState string

const (
	DisplaySleepDisabled        DisplaySleepState = "disabled"
	DisplaySleepInactive        DisplaySleepState = "inactive"
	DisplaySleepArmed           DisplaySleepState = "armed"
	DisplaySleepActive          DisplaySleepState = "active"
	DisplaySleepSkippedExternal DisplaySleepState = "skipped-external-display"
	DisplaySleepError           DisplaySleepState = "error"
)

type LockState string

const (
	LockStateDisabled        LockState = "disabled"
	LockStateInactive        LockState = "inactive"
	LockStateArmed           LockState = "armed"
	LockStateSkippedExternal LockState = "skipped-external-display"
)

type LockMethod string

const (
	LockMethodSAC                     LockMethod = "sac"
	LockMethodFallbackDisplaySleepNow LockMethod = "fallback-displaysleepnow"
)

type LockOutcome string

const (
	LockOutcomeLocked                 LockOutcome = "locked"
	LockOutcomeFallbackLocked         LockOutcome = "fallback-locked"
	LockOutcomeFallbackDisplayOnly    LockOutcome = "fallback-display-only"
	LockOutcomeSkippedExternalDisplay LockOutcome = "skipped-external-display"
	LockOutcomeSkippedNoConsoleUser   LockOutcome = "skipped-no-console-user"
	LockOutcomeSkippedCooldown        LockOutcome = "skipped-cooldown"
	LockOutcomeFailed                 LockOutcome = "failed"
)

type ScreenLockMode string

const (
	ScreenLockImmediate ScreenLockMode = "immediate"
	ScreenLockDelay     ScreenLockMode = "delay"
	ScreenLockOff       ScreenLockMode = "off"
	ScreenLockUnknown   ScreenLockMode = "unknown"
)

// DisplaySleepProfile holds separate AC and Battery displaysleep values (minutes).
type DisplaySleepProfile struct {
	AC      int `json:"ac"`
	Battery int `json:"battery"`
}

// CapturedDisplaySleepProfile records the installation-time displaysleep snapshot in daemon.json.
type CapturedDisplaySleepProfile struct {
	AC         int        `json:"ac"`
	Battery    int        `json:"battery"`
	CapturedAt *time.Time `json:"captured_at,omitempty"`
}

// Profile returns the AC/Battery pair without capture metadata.
func (c CapturedDisplaySleepProfile) Profile() DisplaySleepProfile {
	return DisplaySleepProfile{AC: c.AC, Battery: c.Battery}
}

// ScreenLockPolicy represents the parsed output of `sysadminctl -screenLock status`.
type ScreenLockPolicy struct {
	Mode         ScreenLockMode `json:"mode"`
	DelaySeconds int            `json:"delay_seconds"`
}

// ResumeBattery returns the hysteresis resume threshold: min(minBattery+5, 100).
func ResumeBattery(minBattery int) int {
	r := minBattery + BatteryHysteresis
	if r > 100 {
		return 100
	}
	return r
}

// ValidateMinBattery checks whether pct is within the allowed [5, 95] range.
func ValidateMinBattery(pct int) bool {
	return pct >= MinBatteryLow && pct <= MinBatteryHigh
}

// ValidateDisplaySleep checks whether minutes is within the allowed [0, 180] range.
func ValidateDisplaySleep(minutes int) bool {
	return minutes >= DisplaySleepMin && minutes <= DisplaySleepMax
}

// PersistedState matches spec section 5.3 state.json schema.
type PersistedState struct {
	SchemaVersion    int                  `json:"schema_version"`
	Enabled          bool                 `json:"enabled"`
	On               OnPolicy             `json:"on"`
	MinBattery       int                  `json:"min_battery"`
	DisplaySleep     int                  `json:"display_sleep"`
	LockOnLidClose   bool                 `json:"lock_on_lid_close"`
	ThermalGuardrail ThermalGuardrailMode `json:"thermal_guardrail"`
	ExpiresAt        *time.Time           `json:"expires_at"`
	UpdatedAt        time.Time            `json:"updated_at"`
}

// DefaultState returns the safe default persisted state.
func DefaultState(now time.Time) PersistedState {
	return PersistedState{
		SchemaVersion:    SchemaVersion,
		Enabled:          false,
		On:               OnAC,
		MinBattery:       DefaultMinBattery,
		DisplaySleep:     DefaultDisplaySleep,
		LockOnLidClose:   DefaultLockOnLidClose,
		ThermalGuardrail: DefaultThermalGuardrail,
		ExpiresAt:        nil,
		UpdatedAt:        now.UTC(),
	}
}

// LeasePolicy holds optional per-lease policy overrides (nil means inherit global state.json) (spec section 3.3.4 & 9.1).
type LeasePolicy struct {
	On             *OnPolicy `json:"on"`
	DisplaySleep   *int      `json:"display_sleep"`
	LockOnLidClose *bool     `json:"lock_on_lid_close"`
}

// Clone returns a deep copy of LeasePolicy.
func (p LeasePolicy) Clone() LeasePolicy {
	var out LeasePolicy
	if p.On != nil {
		v := *p.On
		out.On = &v
	}
	if p.DisplaySleep != nil {
		v := *p.DisplaySleep
		out.DisplaySleep = &v
	}
	if p.LockOnLidClose != nil {
		v := *p.LockOnLidClose
		out.LockOnLidClose = &v
	}
	return out
}

// HasOverrides reports whether any per-lease policy override field is set.
func (p LeasePolicy) HasOverrides() bool {
	return p.On != nil || p.DisplaySleep != nil || p.LockOnLidClose != nil
}

// ValidateLeasePolicy checks that any non-nil fields in LeasePolicy have valid values.
func ValidateLeasePolicy(p LeasePolicy) error {
	if p.On != nil && !p.On.Valid() {
		return ErrInvalidArg
	}
	if p.DisplaySleep != nil && !ValidateDisplaySleep(*p.DisplaySleep) {
		return ErrInvalidArg
	}
	return nil
}

// Lease represents an in-memory run lease (never persisted to disk).
type Lease struct {
	ID        string      `json:"id"`
	PID       int         `json:"pid"`
	ChildPID  *int        `json:"child_pid"`
	Command   string      `json:"command"`
	Detached  bool        `json:"detached"`
	LogPath   *string     `json:"log_path"`
	StartedAt time.Time   `json:"started_at"`
	Policy    LeasePolicy `json:"policy"`
	OwnerUID  uint32      `json:"-"`
}

// LeaseListResult matches spec section 3.3.8 & 6 `lease_list` / `lease list --json` schema.
type LeaseListResult struct {
	SchemaVersion int     `json:"schema_version"`
	Leases        []Lease `json:"leases"`
}

// LeaseStopResult matches spec section 3.3.8 & 6 `lease_stop` response schema.
type LeaseStopResult struct {
	LeaseID       string  `json:"lease_id"`
	PID           int     `json:"pid"`
	ChildPID      *int    `json:"child_pid"`
	Stopped       bool    `json:"stopped"`
	Signal        *string `json:"signal"`
	ProcessExited bool    `json:"process_exited"`
	Awake         bool    `json:"awake"`
	Reason        *Reason `json:"reason"`
}

// SystemSnapshot is the read-only snapshot returned by SystemProbe.
type SystemSnapshot struct {
	PowerSource     PowerSource
	BatteryPercent  int
	LidState        LidState
	ExternalDisplay *bool
	ThermalPressure ThermalPressure
}

// StatusReport matches spec section 3.3.5 `lid-awake status --json` schema.
type StatusReport struct {
	SchemaVersion       int              `json:"schema_version"`
	WillSleepOnLidClose bool             `json:"will_sleep_on_lid_close"`
	Effective           EffectiveStatus  `json:"effective"`
	Desired             DesiredStatus    `json:"desired"`
	Actual              ActualStatus     `json:"actual"`
	Guardrails          GuardrailsStatus `json:"guardrails"`
}

type EffectiveStatus struct {
	Awake          bool                    `json:"awake"`
	Reason         *Reason                 `json:"reason"`
	DriftDetected  bool                    `json:"drift_detected"`
	LastDriftAt    *time.Time              `json:"last_drift_at"`
	DisplaySleep   EffectiveDisplaySleep   `json:"display_sleep"`
	LockOnLidClose EffectiveLockOnLidClose `json:"lock_on_lid_close"`
}

type EffectiveDisplaySleep struct {
	Managed       bool              `json:"managed"`
	TargetMinutes int               `json:"target_minutes"`
	State         DisplaySleepState `json:"state"`
	DriftDetected bool              `json:"drift_detected"`
	LastError     *string           `json:"last_error"`
}

type EffectiveLockOnLidClose struct {
	State           LockState    `json:"state"`
	LastTriggeredAt *time.Time   `json:"last_triggered_at"`
	LastMethod      *LockMethod  `json:"last_method"`
	LastOutcome     *LockOutcome `json:"last_outcome"`
	LastError       *string      `json:"last_error"`
	FallbackWarning *string      `json:"fallback_warning"`
}

type DesiredStatus struct {
	Enabled          bool                 `json:"enabled"`
	On               OnPolicy             `json:"on"`
	MinBattery       int                  `json:"min_battery"`
	ResumeBattery    int                  `json:"resume_battery"`
	DisplaySleep     int                  `json:"display_sleep"`
	LockOnLidClose   bool                 `json:"lock_on_lid_close"`
	ThermalGuardrail ThermalGuardrailMode `json:"thermal_guardrail"`
	ExpiresAt        *time.Time           `json:"expires_at"`
	ActiveLeases     []Lease              `json:"active_leases"`
}

type ActualStatus struct {
	DaemonRunning        bool                 `json:"daemon_running"`
	StateLoaded          bool                 `json:"state_loaded"`
	SleepDisabled        bool                 `json:"sleep_disabled"`
	DisplaySleepMinutes  *int                 `json:"display_sleep_minutes"`
	OriginalDisplaySleep *DisplaySleepProfile `json:"original_display_sleep"`
	PowerSource          PowerSource          `json:"power_source"`
	BatteryPercent       int                  `json:"battery_percent"`
	LidState             LidState             `json:"lid_state"`
	ExternalDisplay      *bool                `json:"external_display"`
	ScreenLockPolicy     ScreenLockPolicy     `json:"screen_lock_policy"`
	ThermalPressure      ThermalPressure      `json:"thermal_pressure"`
}

type GuardrailsStatus struct {
	LowBatteryPaused bool                  `json:"low_battery_paused"`
	Thermal          ThermalGuardrailState `json:"thermal"`
}

type ThermalGuardrailState struct {
	Supported bool            `json:"supported"`
	Enabled   bool            `json:"enabled"`
	Active    bool            `json:"active"`
	Pressure  ThermalPressure `json:"pressure"`
	Note      string          `json:"note"`
}

// ConfigView is returned by `config get` and `config set`.
type ConfigView struct {
	Enabled          bool                 `json:"enabled"`
	On               OnPolicy             `json:"on"`
	MinBattery       int                  `json:"min_battery"`
	ResumeBattery    int                  `json:"resume_battery"`
	DisplaySleep     int                  `json:"display_sleep"`
	LockOnLidClose   bool                 `json:"lock_on_lid_close"`
	ThermalGuardrail ThermalGuardrailMode `json:"thermal_guardrail"`
	ExpiresAt        *time.Time           `json:"expires_at"`
	StateLoaded      bool                 `json:"state_loaded"`
}

// LeaseAcquireResult is returned by acquire_lease.
type LeaseAcquireResult struct {
	LeaseID string  `json:"lease_id"`
	Awake   bool    `json:"awake"`
	Reason  *Reason `json:"reason"`
}

// BootstrapConfig is stored by root daemon at /var/db/lid-awake/daemon.json (spec section 5.1).
type BootstrapConfig struct {
	SchemaVersion              int                          `json:"schema_version"`
	StatePath                  string                       `json:"state_path"`
	OwnerUID                   int                          `json:"owner_uid"`
	OwnerGID                   int                          `json:"owner_gid"`
	OwnerHome                  string                       `json:"owner_home"`
	OwnerUser                  string                       `json:"owner_user"`
	OriginalDisplaySleep       *CapturedDisplaySleepProfile `json:"original_display_sleep"`
	DisplaySleepOverrideActive bool                         `json:"display_sleep_override_active"`
	PreOverrideDisplaySleep    *DisplaySleepProfile         `json:"pre_override_display_sleep"`
}
