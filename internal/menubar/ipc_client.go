package menubar

import (
	"context"
	"errors"
	"net"
	"syscall"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
)

// UDSClient adapts *ipc.Client to MenuStatusClient while enforcing the strict §14.4 IPC whitelist
// and single-request I/O timeout. It intentionally omits acquire_lease, update_lease, and
// prepare_uninstall so the menu bar client cannot initiate leases or interfere with uninstall.
type UDSClient struct {
	client      *ipc.Client
	callTimeout time.Duration
}

// NewUDSClient constructs a least-privilege menu bar IPC client over the given UDS socket path.
func NewUDSClient(socketPath string, callTimeout time.Duration) *UDSClient {
	if callTimeout <= 0 {
		callTimeout = DefaultCallTimeout
	}
	return &UDSClient{
		client:      ipc.NewClient(socketPath),
		callTimeout: callTimeout,
	}
}

func (u *UDSClient) withTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		timeout = u.callTimeout
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= timeout {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}

// Ping executes the whitelisted `ping` read-only IPC operation.
func (u *UDSClient) Ping(ctx context.Context) (ipc.PingResponse, error) {
	cctx, cancel := u.withTimeout(ctx, u.callTimeout)
	defer cancel()
	return u.client.Ping(cctx)
}

// Status executes the whitelisted `status` read-only IPC operation.
func (u *UDSClient) Status(ctx context.Context) (core.StatusReport, error) {
	cctx, cancel := u.withTimeout(ctx, u.callTimeout)
	defer cancel()
	return u.client.Status(cctx)
}

// ConfigGet executes the whitelisted `config_get` read-only IPC operation.
func (u *UDSClient) ConfigGet(ctx context.Context) (core.ConfigView, error) {
	cctx, cancel := u.withTimeout(ctx, u.callTimeout)
	defer cancel()
	return u.client.ConfigGet(cctx)
}

// Enable executes the whitelisted `enable` IPC operation.
func (u *UDSClient) Enable(ctx context.Context, on core.OnPolicy, forDuration string) (core.StatusReport, error) {
	cctx, cancel := u.withTimeout(ctx, u.callTimeout)
	defer cancel()
	return u.client.Enable(cctx, on, forDuration)
}

// Disable executes the whitelisted `disable` IPC operation.
func (u *UDSClient) Disable(ctx context.Context) (core.StatusReport, error) {
	cctx, cancel := u.withTimeout(ctx, u.callTimeout)
	defer cancel()
	return u.client.Disable(cctx)
}

// ListLeases executes the whitelisted `lease_list` read-only IPC operation.
func (u *UDSClient) ListLeases(ctx context.Context) ([]core.Lease, error) {
	cctx, cancel := u.withTimeout(ctx, u.callTimeout)
	defer cancel()
	res, err := u.client.LeaseList(cctx)
	if err != nil {
		return nil, err
	}
	if res.Leases == nil {
		return []core.Lease{}, nil
	}
	return res.Leases, nil
}

// StopLease executes the whitelisted `lease_stop` IPC operation (server enforces LOCAL_PEERCRED ownership).
func (u *UDSClient) StopLease(ctx context.Context, leaseID string) (core.LeaseStopResult, error) {
	timeout := DefaultStopLeaseTimeout
	if u.callTimeout > timeout {
		timeout = u.callTimeout
	}
	cctx, cancel := u.withTimeout(ctx, timeout)
	defer cancel()
	return u.client.LeaseStop(cctx, leaseID)
}

// IPCErrorClass categorizes an IPC error into privacy-safe codes (never containing paths, commands, or env vars).
type IPCErrorClass struct {
	Code         string
	Unauthorized bool
	Forbidden    bool
	NotFound     bool
	Unavailable  bool
	Timeout      bool
}

// ClassifyIPCError maps any IPC error to a structured, privacy-safe classification.
func ClassifyIPCError(err error) IPCErrorClass {
	if err == nil {
		return IPCErrorClass{}
	}
	var remoteErr *ipc.RemoteError
	if errors.As(err, &remoteErr) {
		switch remoteErr.Code {
		case ipc.ErrCodeUnauthorized:
			return IPCErrorClass{Code: ipc.ErrCodeUnauthorized, Unauthorized: true}
		case ipc.ErrCodeForbidden:
			return IPCErrorClass{Code: ipc.ErrCodeForbidden, Forbidden: true}
		case ipc.ErrCodeNotFound:
			return IPCErrorClass{Code: ipc.ErrCodeNotFound, NotFound: true}
		case ipc.ErrCodeInvalidArg:
			return IPCErrorClass{Code: ipc.ErrCodeInvalidArg}
		case ipc.ErrCodeUnknownOp:
			return IPCErrorClass{Code: ipc.ErrCodeUnknownOp}
		default:
			return IPCErrorClass{Code: ipc.ErrCodeInternal}
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return IPCErrorClass{Code: "timeout", Timeout: true, Unavailable: true}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return IPCErrorClass{Code: "timeout", Timeout: true, Unavailable: true}
	}
	if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) {
		return IPCErrorClass{Code: ipc.ErrCodeUnauthorized, Unauthorized: true}
	}
	if ipc.IsDaemonUnavailable(err) {
		return IPCErrorClass{Code: "daemon_unavailable", Unavailable: true}
	}
	if errors.Is(err, context.Canceled) {
		return IPCErrorClass{Code: "canceled"}
	}
	return IPCErrorClass{Code: "ipc_error", Unavailable: true}
}
