package menubar

import (
	"context"
	"errors"
	"io"

	"git.epurs.com/agentteams/lid-awake/internal/cli"
)

var (
	// ErrRootNotAllowed indicates the menu bar GUI was launched as root (UID/EUID 0),
	// which violates §14.5 strict non-privileged execution (daemon authorizes UID 0 to stop any lease).
	ErrRootNotAllowed = errors.New("menu bar GUI must not run as root")
	// ErrSessionUserMismatch indicates the process UID/EUID does not match the active graphical session user.
	ErrSessionUserMismatch = errors.New("process UID does not match graphical session user")
)

// SessionIdentity describes the OS process identity and graphical session attributes checked
// before registering IPC or issuing the first daemon request (spec §14.5 & §14.6).
type SessionIdentity struct {
	ProcessUID       uint32
	ProcessEUID      uint32
	HasWindowServer  bool
	SessionUIDKnown  bool
	SessionUID       uint32
	SessionOnConsole bool
	InSSHSession     bool
}

// ValidateStartupIdentity enforces §14.5 & §14.6 startup preconditions before any IPC call:
//   - a macOS WindowServer graphical desktop session must exist (and SSH without local console is rejected);
//   - process real & effective UID must be non-root (UID != 0, EUID != 0);
//   - process real & effective UID must match the non-root graphical session owner UID.
//
// Returns whether the user's graphical session is currently active on console.
func ValidateStartupIdentity(id SessionIdentity) (sessionActive bool, err error) {
	if !id.HasWindowServer {
		return false, ErrNoGUISession
	}
	if id.InSSHSession && !id.SessionOnConsole {
		return false, ErrNoGUISession
	}
	if id.ProcessEUID == 0 || id.ProcessUID == 0 {
		return false, ErrRootNotAllowed
	}
	if !id.SessionUIDKnown || id.SessionUID == 0 || id.ProcessEUID != id.SessionUID || id.ProcessUID != id.SessionUID {
		return false, ErrSessionUserMismatch
	}
	return id.SessionOnConsole, nil
}

// IdentityChecker inspects the live OS session identity and validates it with ValidateStartupIdentity.
type IdentityChecker struct {
	Inspect func(ctx context.Context) (SessionIdentity, error)
}

// CheckGUIEnvironment implements GUIEnvironmentChecker using ValidateStartupIdentity.
func (c IdentityChecker) CheckGUIEnvironment(ctx context.Context) (bool, error) {
	if c.Inspect == nil {
		return false, ErrNoGUISession
	}
	id, err := c.Inspect(ctx)
	if err != nil {
		return false, err
	}
	return ValidateStartupIdentity(id)
}

// StartupErrorMessage returns the localized stderr message for a preflight error.
func StartupErrorMessage(err error, lang cli.Language) string {
	m := menuCatalogFor(lang)
	switch {
	case errors.Is(err, ErrRootNotAllowed):
		return m.StartupRootNotAllowed
	case errors.Is(err, ErrSessionUserMismatch):
		return m.StartupSessionUserMismatch
	default:
		return m.HeadlessUnsupported
	}
}

// PreflightGUIEnvironment checks whether a valid non-privileged graphical desktop session is available
// before starting the menu bar app or issuing any IPC call. On failure it writes a localized message
// to stderr and returns exit code 3 (spec §14.5, §14.6 & §7.1).
func PreflightGUIEnvironment(ctx context.Context, checker GUIEnvironmentChecker, stderr io.Writer, lang cli.Language) (sessionActive bool, exitCode int) {
	if checker == nil {
		if stderr != nil {
			_, _ = io.WriteString(stderr, StartupErrorMessage(ErrNoGUISession, lang)+"\n")
		}
		return false, ExitEnvUnsupported
	}
	active, err := checker.CheckGUIEnvironment(ctx)
	if err != nil {
		if stderr != nil {
			_, _ = io.WriteString(stderr, StartupErrorMessage(err, lang)+"\n")
		}
		return false, ExitEnvUnsupported
	}
	return active, 0
}
