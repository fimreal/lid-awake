package core

import "time"

const (
	SchemaVersion     = 1
	DefaultMinBattery = 20
	MinBatteryLow     = 5
	MinBatteryHigh    = 95
	BatteryHysteresis = 5

	ThermalNotSupportedNote = "MVP 不含温度保护（预留 v1.1）"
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

type ThermalPressure string

const (
	ThermalNominal  ThermalPressure = "nominal"
	ThermalModerate ThermalPressure = "moderate"
	ThermalHeavy    ThermalPressure = "heavy"
	ThermalTrapping ThermalPressure = "trapping"
	ThermalSleeping ThermalPressure = "sleeping"
	ThermalUnknown  ThermalPressure = "unknown"
)

type Reason string

const (
	ReasonOnBattery     Reason = "on-battery"
	ReasonLowBattery    Reason = "low-battery"
	ReasonExpired       Reason = "expired"
	ReasonDaemonStopped Reason = "daemon-stopped"
	ReasonConfigDrift   Reason = "config-drift"
)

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

// PersistedState matches spec section 5.3 state.json schema.
type PersistedState struct {
	SchemaVersion int        `json:"schema_version"`
	Enabled       bool       `json:"enabled"`
	On            OnPolicy   `json:"on"`
	MinBattery    int        `json:"min_battery"`
	ExpiresAt     *time.Time `json:"expires_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// DefaultState returns the safe default persisted state.
func DefaultState(now time.Time) PersistedState {
	return PersistedState{
		SchemaVersion: SchemaVersion,
		Enabled:       false,
		On:            OnAC,
		MinBattery:    DefaultMinBattery,
		ExpiresAt:     nil,
		UpdatedAt:     now.UTC(),
	}
}

// Lease represents an in-memory run lease (never persisted to disk).
type Lease struct {
	ID        string    `json:"id"`
	PID       int       `json:"pid"`
	ChildPID  *int      `json:"child_pid"`
	Command   string    `json:"command"`
	Detached  bool      `json:"detached"`
	LogPath   *string   `json:"log_path"`
	StartedAt time.Time `json:"started_at"`
}

// SystemSnapshot is the read-only snapshot returned by SystemProbe.
type SystemSnapshot struct {
	PowerSource     PowerSource
	BatteryPercent  int
	LidState        LidState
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
	Awake         bool       `json:"awake"`
	Reason        *Reason    `json:"reason"`
	DriftDetected bool       `json:"drift_detected"`
	LastDriftAt   *time.Time `json:"last_drift_at"`
}

type DesiredStatus struct {
	Enabled       bool       `json:"enabled"`
	On            OnPolicy   `json:"on"`
	MinBattery    int        `json:"min_battery"`
	ResumeBattery int        `json:"resume_battery"`
	ExpiresAt     *time.Time `json:"expires_at"`
	ActiveLeases  []Lease    `json:"active_leases"`
}

type ActualStatus struct {
	DaemonRunning   bool            `json:"daemon_running"`
	StateLoaded     bool            `json:"state_loaded"`
	SleepDisabled   bool            `json:"sleep_disabled"`
	PowerSource     PowerSource     `json:"power_source"`
	BatteryPercent  int             `json:"battery_percent"`
	LidState        LidState        `json:"lid_state"`
	ThermalPressure ThermalPressure `json:"thermal_pressure"`
}

type GuardrailsStatus struct {
	LowBatteryPaused bool                  `json:"low_battery_paused"`
	Thermal          ThermalGuardrailState `json:"thermal"`
}

type ThermalGuardrailState struct {
	Supported bool            `json:"supported"`
	Active    bool            `json:"active"`
	Pressure  ThermalPressure `json:"pressure"`
	Note      string          `json:"note"`
}

// ConfigView is returned by `config get` and `config set`.
type ConfigView struct {
	Enabled       bool       `json:"enabled"`
	On            OnPolicy   `json:"on"`
	MinBattery    int        `json:"min_battery"`
	ResumeBattery int        `json:"resume_battery"`
	ExpiresAt     *time.Time `json:"expires_at"`
	StateLoaded   bool       `json:"state_loaded"`
}

// LeaseAcquireResult is returned by acquire_lease.
type LeaseAcquireResult struct {
	LeaseID string  `json:"lease_id"`
	Awake   bool    `json:"awake"`
	Reason  *Reason `json:"reason"`
}

// BootstrapConfig is stored by root daemon at /var/db/lid-awake/daemon.json.
type BootstrapConfig struct {
	SchemaVersion int    `json:"schema_version"`
	StatePath     string `json:"state_path"`
	OwnerUID      int    `json:"owner_uid"`
	OwnerGID      int    `json:"owner_gid"`
	OwnerHome     string `json:"owner_home"`
	OwnerUser     string `json:"owner_user"`
}
