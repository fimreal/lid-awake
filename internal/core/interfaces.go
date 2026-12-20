package core

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrHomeUnavailable indicates the user's home directory is not yet accessible (e.g. FileVault pre-login).
	ErrHomeUnavailable = errors.New("user home directory unavailable")
	// ErrCorruptState indicates state.json existed but was malformed and was backed up & reset to defaults.
	ErrCorruptState = errors.New("state file corrupt; backed up and reset to defaults")
	// ErrInvalidArg indicates invalid input arguments.
	ErrInvalidArg = errors.New("invalid argument")
	// ErrLeaseNotFound indicates a lease ID does not exist.
	ErrLeaseNotFound = errors.New("lease not found")
)

// PowerController abstracts `pmset -g` / `pmset -a disablesleep 0/1` (spec section 9.1).
type PowerController interface {
	GetSleepDisabled(ctx context.Context) (bool, error)
	SetSleepDisabled(ctx context.Context, disabled bool) error
}

// SystemProbe abstracts power source, battery, lid state, and thermal pressure probes (spec section 9.1).
type SystemProbe interface {
	Snapshot(ctx context.Context) (SystemSnapshot, error)
}

// Clock abstracts wall clock and timers for deterministic testing (spec section 9.1).
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

// StateStore abstracts ~/.lid-awake/state.json persistence (spec section 9.1).
type StateStore interface {
	Load() (PersistedState, error)
	Save(state PersistedState) error
}

// ProcessRunner abstracts running external OS commands (spec section 9.1).
type ProcessRunner interface {
	Run(ctx context.Context, name string, args []string) (exitCode int, err error)
}

// PowerEventWatcher emits notifications when OS power/battery state changes.
type PowerEventWatcher interface {
	Watch(ctx context.Context) <-chan struct{}
}
