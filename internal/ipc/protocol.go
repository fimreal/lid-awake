package ipc

import (
	"encoding/json"

	"git.epurs.com/agentteams/lid-awake/internal/core"
)

const (
	DefaultSocketPath = "/var/run/lid-awake.sock"

	OpPing         = "ping"
	OpEnable       = "enable"
	OpDisable      = "disable"
	OpStatus       = "status"
	OpConfigGet        = "config_get"
	OpConfigSet        = "config_set"
	OpAcquireLease     = "acquire_lease"
	OpUpdateLease      = "update_lease"
	OpLeaseList        = "lease_list"
	OpLeaseStop        = "lease_stop"
	OpPrepareUninstall = "prepare_uninstall"

	ErrCodeInvalidArg   = "invalid_argument"
	ErrCodeUnauthorized = "unauthorized"
	ErrCodeForbidden    = "forbidden"
	ErrCodeNotFound     = "not_found"
	ErrCodeUnknownOp    = "unknown_op"
	ErrCodeInternal     = "internal_error"

	ConfigKeyMinBattery       = "min-battery"
	ConfigKeyDisplaySleep     = "display-sleep"
	ConfigKeyLockOnLidClose   = "lock-on-lid-close"
	ConfigKeyThermalGuardrail = "thermal-guardrail"
)

type Request struct {
	Op      string          `json:"op"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type Response struct {
	OK      bool            `json:"ok"`
	Data    json.RawMessage `json:"data,omitempty"`
	Code    string          `json:"code,omitempty"`
	Message string          `json:"message,omitempty"`
}

type PingResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

type EnableRequest struct {
	On  core.OnPolicy `json:"on"`
	For string        `json:"for,omitempty"`
}

// ConfigSetRequest supports string values across all keys and backward-compatible JSON integers
// for numeric keys (`min-battery`, `display-sleep`) (spec section 6).
type ConfigSetRequest struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

type AcquireLeaseRequest struct {
	PID      int               `json:"pid"`
	Command  string            `json:"command"`
	Detached bool              `json:"detached"`
	Policy   *core.LeasePolicy `json:"policy,omitempty"`
}

type UpdateLeaseRequest struct {
	LeaseID  string  `json:"lease_id"`
	ChildPID *int    `json:"child_pid,omitempty"`
	LogPath  *string `json:"log_path,omitempty"`
}

type LeaseStopRequest struct {
	LeaseID string `json:"lease_id"`
}

// PeerCred represents OS-verified peer credentials on a Unix domain socket.
type PeerCred struct {
	UID   uint32
	GID   uint32
	PID   int
	Valid bool
}
