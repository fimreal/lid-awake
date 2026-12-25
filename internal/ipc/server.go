package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/version"
)

const (
	SocketPerm        = 0o666
	maxMsgSize        = 1024 * 1024 // 1 MiB
	defaultReqTimeout = 10 * time.Second
)

// PeerAuthFunc validates peer credentials on every incoming UDS connection.
type PeerAuthFunc func(cred PeerCred) error

// PeerCredFunc extracts peer credentials from a UDS connection.
type PeerCredFunc func(conn net.Conn) (PeerCred, error)

// Server serves JSON-over-UDS requests against a core.Engine (spec section 6).
type Server struct {
	socketPath string
	engine     *core.Engine
	logger     *log.Logger
	authFn     PeerAuthFunc
	credFn     PeerCredFunc

	mu         sync.Mutex
	listener   net.Listener
	conns      map[net.Conn]struct{}
	leaseConns map[string]net.Conn
	closed     bool
	wg         sync.WaitGroup
}

// ServerOption customizes Server behavior.
type ServerOption func(*Server)

// WithPeerAuth overrides peer credential validation (useful in unit tests).
func WithPeerAuth(fn PeerAuthFunc) ServerOption {
	return func(s *Server) {
		s.authFn = fn
	}
}

// WithPeerCredExtractor overrides peer credential extraction (useful in unit tests).
func WithPeerCredExtractor(fn PeerCredFunc) ServerOption {
	return func(s *Server) {
		if fn != nil {
			s.credFn = fn
		}
	}
}

// NewServer constructs a UDS IPC server.
func NewServer(socketPath string, engine *core.Engine, logger *log.Logger, opts ...ServerOption) *Server {
	s := &Server{
		socketPath: socketPath,
		engine:     engine,
		logger:     logger,
		authFn:     ValidatePeerCred,
		credFn:     GetPeerCred,
		conns:      make(map[net.Conn]struct{}),
		leaseConns: make(map[string]net.Conn),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *Server) logf(format string, args ...any) {
	if s.logger != nil {
		s.logger.Printf(format, args...)
	}
}

// Start binds the Unix domain socket and begins accepting connections.
func (s *Server) Start(ctx context.Context) error {
	dir := filepath.Dir(s.socketPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create socket dir %s: %w", dir, err)
	}

	// Clean up stale socket file if present.
	if _, err := os.Lstat(s.socketPath); err == nil {
		if err := os.Remove(s.socketPath); err != nil {
			return fmt.Errorf("remove stale socket %s: %w", s.socketPath, err)
		}
	}

	ln, err := net.Listen("unix", s.socketPath)
	if err != nil {
		return fmt.Errorf("listen unix %s: %w", s.socketPath, err)
	}
	if err := os.Chmod(s.socketPath, SocketPerm); err != nil {
		_ = ln.Close()
		_ = os.Remove(s.socketPath)
		return fmt.Errorf("chmod socket %s: %w", s.socketPath, err)
	}

	s.mu.Lock()
	s.listener = ln
	s.closed = false
	s.mu.Unlock()

	s.wg.Add(1)
	go s.acceptLoop(ctx, ln)
	return nil
}

// Close stops accepting new connections, closes active connections, and removes the socket file.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	ln := s.listener
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()

	var closeErr error
	if ln != nil {
		closeErr = ln.Close()
	}
	for _, c := range conns {
		_ = c.Close()
	}
	s.wg.Wait()
	_ = os.Remove(s.socketPath)
	return closeErr
}

func (s *Server) acceptLoop(ctx context.Context, ln net.Listener) {
	defer s.wg.Done()
	for {
		conn, err := ln.Accept()
		if err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed || errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return
			}
			s.logf("accept error: %v", err)
			continue
		}

		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = struct{}{}
		s.mu.Unlock()

		s.wg.Add(1)
		go s.handleConn(ctx, conn)
	}
}

func (s *Server) handleConn(ctx context.Context, conn net.Conn) {
	ownedLeases := make(map[string]struct{})
	defer func() {
		// Release all leases bound to this connection on EOF / close / crash (spec section 6).
		// During daemon shutdown (Close/ctx cancelled), only drop leases from memory so
		// shutdown/uninstall never triggers a reconcile that re-writes pmset.
		s.mu.Lock()
		shuttingDown := s.closed
		s.mu.Unlock()
		if shuttingDown || ctx.Err() != nil {
			for leaseID := range ownedLeases {
				s.logf("dropping lease %s in memory during shutdown", leaseID)
				s.engine.DropLease(leaseID)
			}
		} else {
			for leaseID := range ownedLeases {
				s.logf("releasing lease %s on connection close", leaseID)
				releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				if _, err := s.engine.ReleaseLease(releaseCtx, leaseID); err != nil {
					s.logf("release lease %s error: %v", leaseID, err)
				}
				cancel()
			}
		}
		_ = conn.Close()
		s.mu.Lock()
		delete(s.conns, conn)
		for leaseID := range ownedLeases {
			if s.leaseConns[leaseID] == conn {
				delete(s.leaseConns, leaseID)
			}
		}
		s.mu.Unlock()
		s.wg.Done()
	}()

	cred, err := s.credFn(conn)
	if err != nil {
		s.logf("peer credential extraction failed: %v", err)
		_ = writeResponse(conn, Response{
			OK:      false,
			Code:    ErrCodeUnauthorized,
			Message: fmt.Sprintf("peer authentication failed: %v", err),
		})
		return
	}
	if s.authFn != nil {
		if err := s.authFn(cred); err != nil {
			s.logf("peer rejected (uid=%d gid=%d pid=%d): %v", cred.UID, cred.GID, cred.PID, err)
			_ = writeResponse(conn, Response{
				OK:      false,
				Code:    ErrCodeUnauthorized,
				Message: fmt.Sprintf("unauthorized peer: %v", err),
			})
			return
		}
	}

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), maxMsgSize)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var req Request
		if err := json.Unmarshal(line, &req); err != nil {
			_ = writeResponse(conn, Response{
				OK:      false,
				Code:    ErrCodeInvalidArg,
				Message: fmt.Sprintf("invalid JSON request: %v", err),
			})
			continue
		}

		reqCtx, cancel := context.WithTimeout(ctx, defaultReqTimeout)
		resp := s.dispatch(reqCtx, req, cred, conn, ownedLeases)
		cancel()
		if err := writeResponse(conn, resp); err != nil {
			return
		}
	}
}

func (s *Server) closeLeaseConn(leaseID string) {
	s.mu.Lock()
	conn, ok := s.leaseConns[leaseID]
	if ok {
		delete(s.leaseConns, leaseID)
	}
	s.mu.Unlock()
	if ok && conn != nil {
		_ = conn.Close()
	}
}

func (s *Server) dispatch(ctx context.Context, req Request, cred PeerCred, conn net.Conn, ownedLeases map[string]struct{}) Response {
	switch req.Op {
	case OpPing:
		return okResponse(PingResponse{
			Status:  "ok",
			Version: version.Version,
		})

	case OpEnable:
		var p EnableRequest
		if len(req.Payload) > 0 {
			if err := json.Unmarshal(req.Payload, &p); err != nil {
				return errResponse(ErrCodeInvalidArg, fmt.Sprintf("invalid enable payload: %v", err))
			}
		}
		if p.On == "" {
			p.On = core.OnAC
		}
		var dur *time.Duration
		if p.For != "" {
			d, err := time.ParseDuration(p.For)
			if err != nil || d <= 0 {
				return errResponse(ErrCodeInvalidArg, fmt.Sprintf("invalid --for duration %q", p.For))
			}
			dur = &d
		}
		report, err := s.engine.Enable(ctx, p.On, dur)
		if err != nil {
			return mapEngineError(err)
		}
		return okResponse(report)

	case OpDisable:
		report, err := s.engine.Disable(ctx)
		if err != nil {
			return mapEngineError(err)
		}
		return okResponse(report)

	case OpStatus:
		report, err := s.engine.Status(ctx)
		if err != nil {
			// Status still returns the report if available; log error.
			s.logf("status reconcile error: %v", err)
		}
		return okResponse(report)

	case OpConfigGet:
		return okResponse(s.engine.ConfigGet())

	case OpConfigSet:
		var p ConfigSetRequest
		if err := json.Unmarshal(req.Payload, &p); err != nil {
			return errResponse(ErrCodeInvalidArg, fmt.Sprintf("invalid config_set payload: %v", err))
		}
		switch p.Key {
		case ConfigKeyMinBattery:
			pct, err := parseConfigInt(p.Value)
			if err != nil {
				return errResponse(ErrCodeInvalidArg, fmt.Sprintf("min-battery must be an integer between %d and %d", core.MinBatteryLow, core.MinBatteryHigh))
			}
			cfg, err := s.engine.ConfigSetMinBattery(ctx, pct)
			if err != nil {
				return mapEngineError(err)
			}
			return okResponse(cfg)

		case ConfigKeyDisplaySleep:
			mins, err := parseConfigInt(p.Value)
			if err != nil {
				return errResponse(ErrCodeInvalidArg, fmt.Sprintf("display-sleep must be an integer between %d and %d", core.DisplaySleepMin, core.DisplaySleepMax))
			}
			cfg, err := s.engine.ConfigSetDisplaySleep(ctx, mins)
			if err != nil {
				return mapEngineError(err)
			}
			return okResponse(cfg)

		case ConfigKeyLockOnLidClose:
			enabled, err := parseConfigOnOff(p.Value)
			if err != nil {
				return errResponse(ErrCodeInvalidArg, "lock-on-lid-close must be \"on\" or \"off\"")
			}
			cfg, err := s.engine.ConfigSetLockOnLidClose(ctx, enabled)
			if err != nil {
				return mapEngineError(err)
			}
			return okResponse(cfg)

		case ConfigKeyThermalGuardrail:
			enabled, err := parseConfigOnOff(p.Value)
			if err != nil {
				return errResponse(ErrCodeInvalidArg, "thermal-guardrail must be \"on\" or \"off\"")
			}
			mode := core.ThermalGuardrailOff
			if enabled {
				mode = core.ThermalGuardrailOn
			}
			cfg, err := s.engine.ConfigSetThermalGuardrail(ctx, mode)
			if err != nil {
				return mapEngineError(err)
			}
			return okResponse(cfg)

		default:
			return errResponse(ErrCodeInvalidArg, fmt.Sprintf("unsupported config key %q (supported: min-battery, display-sleep, lock-on-lid-close, thermal-guardrail)", p.Key))
		}

	case OpAcquireLease:
		var p AcquireLeaseRequest
		if len(req.Payload) > 0 {
			if err := json.Unmarshal(req.Payload, &p); err != nil {
				return errResponse(ErrCodeInvalidArg, fmt.Sprintf("invalid acquire_lease payload: %v", err))
			}
		}
		// Prefer OS-verified peer PID (LOCAL_PEERPID) for audit and security.
		pid := cred.PID
		if pid <= 0 {
			pid = p.PID
		}
		var policy core.LeasePolicy
		if p.Policy != nil {
			policy = *p.Policy
		}
		res, err := s.engine.AcquireLeaseWithPolicy(ctx, pid, p.Command, p.Detached, cred.UID, policy)
		if err != nil {
			// Ensure lease is not kept if reconcile failed on acquire.
			if res.LeaseID != "" {
				_, _ = s.engine.ReleaseLease(ctx, res.LeaseID)
			}
			return mapEngineError(err)
		}
		ownedLeases[res.LeaseID] = struct{}{}
		s.mu.Lock()
		s.leaseConns[res.LeaseID] = conn
		s.mu.Unlock()
		return okResponse(res)

	case OpUpdateLease:
		var p UpdateLeaseRequest
		if err := json.Unmarshal(req.Payload, &p); err != nil {
			return errResponse(ErrCodeInvalidArg, fmt.Sprintf("invalid update_lease payload: %v", err))
		}
		if _, ok := ownedLeases[p.LeaseID]; !ok {
			return errResponse(ErrCodeUnauthorized, fmt.Sprintf("lease %q is not owned by this connection", p.LeaseID))
		}
		if err := s.engine.UpdateLease(p.LeaseID, p.ChildPID, p.LogPath); err != nil {
			return mapEngineError(err)
		}
		return Response{OK: true}

	case OpLeaseList:
		return okResponse(s.engine.ListLeases())

	case OpLeaseStop:
		var p LeaseStopRequest
		if len(req.Payload) == 0 {
			return errResponse(ErrCodeInvalidArg, "missing lease_stop payload")
		}
		if err := json.Unmarshal(req.Payload, &p); err != nil {
			return errResponse(ErrCodeInvalidArg, fmt.Sprintf("invalid lease_stop payload: %v", err))
		}
		if p.LeaseID == "" {
			return errResponse(ErrCodeInvalidArg, "lease_id must not be empty")
		}
		res, err := s.engine.StopLease(ctx, p.LeaseID, cred.UID)
		if err == nil || (!errors.Is(err, core.ErrInvalidArg) && !errors.Is(err, core.ErrLeaseNotFound) && !errors.Is(err, core.ErrForbidden) && !errors.Is(err, core.ErrWritesSuspended)) {
			s.closeLeaseConn(p.LeaseID)
		}
		if err != nil {
			return mapEngineError(err)
		}
		return okResponse(res)

	case OpPrepareUninstall:
		// Only root (in production LaunchDaemon) or the daemon's own effective UID (in tests)
		// is allowed to suspend daemon system writes for uninstall.
		if cred.UID != 0 && cred.UID != uint32(os.Geteuid()) {
			return errResponse(ErrCodeUnauthorized, "prepare_uninstall requires root privileges")
		}
		if err := s.engine.SuspendSystemWrites(ctx); err != nil {
			return mapEngineError(err)
		}
		return Response{OK: true}

	default:
		return errResponse(ErrCodeUnknownOp, fmt.Sprintf("unknown op %q", req.Op))
	}
}

func parseConfigInt(raw json.RawMessage) (int, error) {
	if len(raw) == 0 {
		return 0, fmt.Errorf("missing value")
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strconv.Atoi(s)
	}
	var n int
	if err := json.Unmarshal(raw, &n); err == nil {
		return n, nil
	}
	return 0, fmt.Errorf("expected integer or numeric string")
}

func parseConfigOnOff(raw json.RawMessage) (bool, error) {
	if len(raw) == 0 {
		return false, fmt.Errorf("missing value")
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return false, fmt.Errorf("expected string \"on\" or \"off\"")
	}
	switch s {
	case "on":
		return true, nil
	case "off":
		return false, nil
	default:
		return false, fmt.Errorf("expected \"on\" or \"off\", got %q", s)
	}
}

func okResponse(data any) Response {
	raw, err := json.Marshal(data)
	if err != nil {
		return errResponse(ErrCodeInternal, fmt.Sprintf("marshal response: %v", err))
	}
	return Response{OK: true, Data: raw}
}

func errResponse(code, msg string) Response {
	return Response{OK: false, Code: code, Message: msg}
}

func mapEngineError(err error) Response {
	switch {
	case errors.Is(err, core.ErrInvalidArg):
		return errResponse(ErrCodeInvalidArg, err.Error())
	case errors.Is(err, core.ErrLeaseNotFound):
		return errResponse(ErrCodeNotFound, err.Error())
	case errors.Is(err, core.ErrForbidden):
		return errResponse(ErrCodeForbidden, err.Error())
	default:
		return errResponse(ErrCodeInternal, err.Error())
	}
}

func writeResponse(conn net.Conn, resp Response) error {
	b, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = conn.Write(b)
	return err
}
