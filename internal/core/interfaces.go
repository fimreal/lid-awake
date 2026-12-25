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
	// ErrForbidden indicates an authenticated caller is not permitted to operate on the target resource.
	ErrForbidden = errors.New("forbidden")
	// ErrWritesSuspended indicates daemon system writes are suspended (e.g. during uninstall/shutdown).
	ErrWritesSuspended = errors.New("daemon system writes suspended")
)

// PowerController abstracts `pmset -g` / `pmset -a disablesleep 0/1` (spec section 9.1).
type PowerController interface {
	GetSleepDisabled(ctx context.Context) (bool, error)
	SetSleepDisabled(ctx context.Context, disabled bool) error
}

// DisplayController abstracts `pmset -g` / `pmset -g custom` / `pmset -a/-c/-b displaysleep`
// and `pmset displaysleepnow` (spec section 9.1).
type DisplayController interface {
	GetDisplaySleep(ctx context.Context) (int, error)
	GetDisplaySleepProfile(ctx context.Context) (DisplaySleepProfile, error)
	SetDisplaySleepAll(ctx context.Context, minutes int) error
	RestoreDisplaySleepProfile(ctx context.Context, profile DisplaySleepProfile) error
	DisplaySleepNow(ctx context.Context) error
}

// ConsoleUserResolver resolves the currently active macOS GUI console login user UID (spec section 9.1).
type ConsoleUserResolver interface {
	ActiveConsoleUID(ctx context.Context) (uid int, loggedIn bool, err error)
}

// ScreenLocker abstracts locking the active user's GUI session via SACLockScreenImmediate
// (`launchctl asuser <uid> <bin> __lock-screen`) (spec section 9.1).
type ScreenLocker interface {
	LockImmediate(ctx context.Context, uid int) error
}

// ScreenLockPolicyProbe abstracts `sysadminctl -screenLock status` (spec section 9.1).
type ScreenLockPolicyProbe interface {
	GetScreenLockPolicy(ctx context.Context, uid *int) (ScreenLockPolicy, error)
}

// SystemProbe abstracts power source, battery, lid state, external display, and thermal pressure probes (spec section 9.1).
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

// DisplayOverrideStore persists display_sleep_override_active and pre_override_display_sleep
// (backed by /var/db/lid-awake/daemon.json) to prevent baseline corruption across daemon crashes (spec section 9.1).
type DisplayOverrideStore interface {
	LoadDisplayOverride() (active bool, original *DisplaySleepProfile, preOverride *DisplaySleepProfile, err error)
	SaveDisplayOverride(active bool, preOverride *DisplaySleepProfile) error
}

// ProcessRunner abstracts running external OS commands (spec section 9.1).
type ProcessRunner interface {
	Run(ctx context.Context, name string, args []string) (exitCode int, err error)
}

// PowerEventWatcher emits notifications when OS power/battery state changes.
type PowerEventWatcher interface {
	Watch(ctx context.Context) <-chan struct{}
}

// LidEventWatcher emits notifications when AppleClamshellState changes (spec section 9.1).
type LidEventWatcher interface {
	Watch(ctx context.Context) <-chan struct{}
}

// ThermalEventWatcher emits notifications when macOS Thermal Pressure level changes
// (pure Go via `notifyutil -w com.apple.system.thermalpressurelevel`, CGO_ENABLED=0 compatible) (spec section 9.1).
type ThermalEventWatcher interface {
	Watch(ctx context.Context) <-chan struct{}
}

// LeaseTerminator abstracts verifying process owner UID (anti-PID-reuse) and stopping
// a lease's wrapper/child process (SIGTERM with grace timeout -> SIGKILL escalation) (spec section 9.1).
type LeaseTerminator interface {
	TerminateLeaseProcess(ctx context.Context, pid int, childPID *int, ownerUID uint32, grace time.Duration) (signal string, exited bool, err error)
}
