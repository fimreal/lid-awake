package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"strconv"
	"syscall"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
)

// ErrDaemonUnavailable indicates the UDS socket could not be dialed (daemon not running).
var ErrDaemonUnavailable = errors.New("daemon unavailable")

// RemoteError represents a structured error response returned by the daemon.
type RemoteError struct {
	Code    string
	Message string
}

func (e *RemoteError) Error() string {
	if e.Code == "" {
		return e.Message
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Client communicates with lid-awake daemon over Unix domain socket.
type Client struct {
	socketPath string
	timeout    time.Duration
}

// NewClient constructs a UDS client.
func NewClient(socketPath string) *Client {
	if socketPath == "" {
		socketPath = DefaultSocketPath
	}
	return &Client{
		socketPath: socketPath,
		timeout:    5 * time.Second,
	}
}

// SocketPath returns the configured UDS path.
func (c *Client) SocketPath() string {
	return c.socketPath
}

func isConfirmedSocketAbsent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) ||
		errors.Is(err, syscall.ENOENT) ||
		errors.Is(err, syscall.ECONNREFUSED)
}

// IsDaemonUnavailable returns true ONLY when err confirms the daemon socket is absent
// or refusing connections (ENOENT, ECONNREFUSED, or ErrDaemonUnavailable).
// Permission denials, timeouts, and other dial/I/O errors (such as EIO) return false.
func IsDaemonUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if isTimeoutOrPermError(err) {
		return false
	}
	return errors.Is(err, ErrDaemonUnavailable) || isConfirmedSocketAbsent(err)
}

func isTimeoutOrPermError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) ||
		errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	d := net.Dialer{Timeout: c.timeout}
	conn, err := d.DialContext(ctx, "unix", c.socketPath)
	if err != nil {
		if isConfirmedSocketAbsent(err) {
			return nil, fmt.Errorf("%w (%s): %w", ErrDaemonUnavailable, c.socketPath, err)
		}
		return nil, fmt.Errorf("dial %s: %w", c.socketPath, err)
	}
	return conn, nil
}

func (c *Client) call(ctx context.Context, op string, payload any, out any) error {
	conn, err := c.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(c.timeout))
	}

	if err := sendRequest(conn, op, payload); err != nil {
		return err
	}

	reader := bufio.NewReader(conn)
	resp, err := readResponse(reader)
	if err != nil {
		return err
	}
	if !resp.OK {
		return &RemoteError{Code: resp.Code, Message: resp.Message}
	}
	if out != nil && len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, out); err != nil {
			return fmt.Errorf("decode %s response: %w", op, err)
		}
	}
	return nil
}

func sendRequest(conn net.Conn, op string, payload any) error {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal %s payload: %w", op, err)
		}
		raw = b
	}
	b, err := json.Marshal(Request{Op: op, Payload: raw})
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = conn.Write(b)
	return err
}

func readResponse(reader *bufio.Reader) (Response, error) {
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return Response{}, err
	}
	var resp Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return Response{}, fmt.Errorf("decode daemon response: %w", err)
	}
	return resp, nil
}

func (c *Client) Ping(ctx context.Context) (PingResponse, error) {
	var out PingResponse
	err := c.call(ctx, OpPing, nil, &out)
	return out, err
}

// PrepareUninstall asks the running daemon to suspend all system writes and wait for
// any in-flight operations to finish before uninstall restores pmset settings.
func (c *Client) PrepareUninstall(ctx context.Context) error {
	return c.call(ctx, OpPrepareUninstall, nil, nil)
}

func (c *Client) Enable(ctx context.Context, on core.OnPolicy, forStr string) (core.StatusReport, error) {
	var out core.StatusReport
	err := c.call(ctx, OpEnable, EnableRequest{On: on, For: forStr}, &out)
	return out, err
}

func (c *Client) Disable(ctx context.Context) (core.StatusReport, error) {
	var out core.StatusReport
	err := c.call(ctx, OpDisable, nil, &out)
	return out, err
}

func (c *Client) Status(ctx context.Context) (core.StatusReport, error) {
	var out core.StatusReport
	err := c.call(ctx, OpStatus, nil, &out)
	return out, err
}

func (c *Client) ConfigGet(ctx context.Context) (core.ConfigView, error) {
	var out core.ConfigView
	err := c.call(ctx, OpConfigGet, nil, &out)
	return out, err
}

// ConfigSet sends `config_set` with a string value (spec section 6).
func (c *Client) ConfigSet(ctx context.Context, key, value string) (core.ConfigView, error) {
	var out core.ConfigView
	rawVal, err := json.Marshal(value)
	if err != nil {
		return out, err
	}
	err = c.call(ctx, OpConfigSet, ConfigSetRequest{Key: key, Value: rawVal}, &out)
	return out, err
}

func (c *Client) ConfigSetMinBattery(ctx context.Context, pct int) (core.ConfigView, error) {
	return c.ConfigSet(ctx, ConfigKeyMinBattery, strconv.Itoa(pct))
}

func (c *Client) ConfigSetDisplaySleep(ctx context.Context, minutes int) (core.ConfigView, error) {
	return c.ConfigSet(ctx, ConfigKeyDisplaySleep, strconv.Itoa(minutes))
}

func (c *Client) ConfigSetLockOnLidClose(ctx context.Context, enabled bool) (core.ConfigView, error) {
	val := "off"
	if enabled {
		val = "on"
	}
	return c.ConfigSet(ctx, ConfigKeyLockOnLidClose, val)
}

func (c *Client) ConfigSetThermalGuardrail(ctx context.Context, mode core.ThermalGuardrailMode) (core.ConfigView, error) {
	return c.ConfigSet(ctx, ConfigKeyThermalGuardrail, string(mode))
}

func (c *Client) LeaseList(ctx context.Context) (core.LeaseListResult, error) {
	var out core.LeaseListResult
	err := c.call(ctx, OpLeaseList, nil, &out)
	return out, err
}

func (c *Client) LeaseStop(ctx context.Context, leaseID string) (core.LeaseStopResult, error) {
	var out core.LeaseStopResult
	callCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		callCtx, cancel = context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
	}
	err := c.call(callCtx, OpLeaseStop, LeaseStopRequest{LeaseID: leaseID}, &out)
	return out, err
}

// LeaseConn holds an open long-lived UDS connection that maintains an in-memory lease.
// Closing the connection (or process exit/SIGKILL) automatically releases the lease.
type LeaseConn struct {
	conn   net.Conn
	reader *bufio.Reader
	Result core.LeaseAcquireResult
}

// OpenLease opens a long-lived UDS connection and acquires an in-memory lease.
func (c *Client) OpenLease(ctx context.Context, req AcquireLeaseRequest) (*LeaseConn, error) {
	conn, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}

	_ = conn.SetDeadline(time.Now().Add(c.timeout))
	if err := sendRequest(conn, OpAcquireLease, req); err != nil {
		_ = conn.Close()
		return nil, err
	}
	reader := bufio.NewReader(conn)
	resp, err := readResponse(reader)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	// Clear deadline so the long-lived connection stays open indefinitely.
	_ = conn.SetDeadline(time.Time{})

	if !resp.OK {
		_ = conn.Close()
		return nil, &RemoteError{Code: resp.Code, Message: resp.Message}
	}
	var res core.LeaseAcquireResult
	if err := json.Unmarshal(resp.Data, &res); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("decode acquire_lease response: %w", err)
	}
	return &LeaseConn{
		conn:   conn,
		reader: reader,
		Result: res,
	}, nil
}

// Update sends update_lease metadata (child_pid, log_path) over the same open connection.
func (l *LeaseConn) Update(childPID *int, logPath *string) error {
	_ = l.conn.SetDeadline(time.Now().Add(5 * time.Second))
	defer l.conn.SetDeadline(time.Time{})

	if err := sendRequest(l.conn, OpUpdateLease, UpdateLeaseRequest{
		LeaseID:  l.Result.LeaseID,
		ChildPID: childPID,
		LogPath:  logPath,
	}); err != nil {
		return err
	}
	resp, err := readResponse(l.reader)
	if err != nil {
		return err
	}
	if !resp.OK {
		return &RemoteError{Code: resp.Code, Message: resp.Message}
	}
	return nil
}

// Close closes the UDS connection, causing the daemon to immediately release the lease.
func (l *LeaseConn) Close() error {
	if l == nil || l.conn == nil {
		return nil
	}
	return l.conn.Close()
}
