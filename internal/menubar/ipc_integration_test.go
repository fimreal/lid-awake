package menubar

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/cli"
	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
)

type memPower struct {
	mu       sync.Mutex
	disabled bool
}

func (p *memPower) GetSleepDisabled(ctx context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.disabled, nil
}

func (p *memPower) SetSleepDisabled(ctx context.Context, disabled bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.disabled = disabled
	return nil
}

type memProbe struct {
	snap core.SystemSnapshot
}

func (p *memProbe) Snapshot(ctx context.Context) (core.SystemSnapshot, error) {
	return p.snap, nil
}

type memStore struct {
	mu    sync.Mutex
	state core.PersistedState
}

func (s *memStore) Load() (core.PersistedState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, nil
}

func (s *memStore) Save(st core.PersistedState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = st
	return nil
}

type noopTerminator struct{}

func (noopTerminator) TerminateLeaseProcess(ctx context.Context, pid int, childPID *int, ownerUID uint32, grace time.Duration) (string, bool, error) {
	return "SIGTERM", true, nil
}

func newTestUDSServer(t *testing.T, credFn ipc.PeerCredFunc, authFn ipc.PeerAuthFunc) (string, *core.Engine, func()) {
	t.Helper()
	dir, err := os.MkdirTemp("", "la-mb-")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	sock := filepath.Join(dir, "d.sock")
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	ext := false
	eng := core.NewEngine(
		&memPower{},
		&memProbe{snap: core.SystemSnapshot{
			PowerSource:     core.PowerAC,
			BatteryPercent:  90,
			LidState:        core.LidOpen,
			ExternalDisplay: &ext,
			ThermalPressure: core.ThermalNominal,
		}},
		newFakeClock(now),
		&memStore{state: core.DefaultState(now)},
		nil,
		core.WithLeaseTerminator(noopTerminator{}),
	)
	if _, err := eng.Init(context.Background()); err != nil {
		t.Fatalf("engine init: %v", err)
	}

	opts := []ipc.ServerOption{}
	if credFn != nil {
		opts = append(opts, ipc.WithPeerCredExtractor(credFn))
	}
	if authFn != nil {
		opts = append(opts, ipc.WithPeerAuth(authFn))
	}
	srv := ipc.NewServer(sock, eng, nil, opts...)
	ctx, cancel := context.WithCancel(context.Background())
	if err := srv.Start(ctx); err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		t.Fatalf("start ipc server: %v", err)
	}
	cleanup := func() {
		cancel()
		_ = srv.Close()
		_ = os.RemoveAll(dir)
	}
	return sock, eng, cleanup
}

func TestUDSClientStrictWhitelistMethods(t *testing.T) {
	// Verify UDSClient only exposes whitelisted IPC methods and NEVER exposes
	// acquire_lease / update_lease / prepare_uninstall / config_set (spec §14.4).
	allowedMethods := map[string]bool{
		"Ping":       true,
		"Status":     true,
		"ConfigGet":  true,
		"Enable":     true,
		"Disable":    true,
		"ListLeases": true,
		"StopLease":  true,
	}
	typ := reflect.TypeOf(&UDSClient{})
	for i := 0; i < typ.NumMethod(); i++ {
		name := typ.Method(i).Name
		if !allowedMethods[name] {
			t.Fatalf("UDSClient exposes non-whitelisted method %q", name)
		}
	}
	// Ensure MenuStatusClient interface is satisfied.
	var _ MenuStatusClient = (*UDSClient)(nil)
}

func TestUDSClientEndToEndAndPeerCredIsolation(t *testing.T) {
	var callerMu sync.Mutex
	callerUID := uint32(501)
	callerValid := true

	sock, _, cleanup := newTestUDSServer(t,
		func(conn net.Conn) (ipc.PeerCred, error) {
			callerMu.Lock()
			defer callerMu.Unlock()
			return ipc.PeerCred{UID: callerUID, GID: 20, PID: 1234, Valid: callerValid}, nil
		},
		ipc.ValidatePeerCred,
	)
	defer cleanup()

	ctx := context.Background()
	mbClient := NewUDSClient(sock, 2*time.Second)

	// 1. Ping & ConfigGet & Status
	pingRes, err := mbClient.Ping(ctx)
	if err != nil || pingRes.Status != "ok" {
		t.Fatalf("ping failed: res=%+v err=%v", pingRes, err)
	}
	cfg, err := mbClient.ConfigGet(ctx)
	if err != nil || cfg.Enabled {
		t.Fatalf("config_get unexpected: cfg=%+v err=%v", cfg, err)
	}

	// 2. Enable / Disable sync over real UDS
	rep, err := mbClient.Enable(ctx, core.OnAC, "1h")
	if err != nil || !rep.Desired.Enabled || rep.WillSleepOnLidClose {
		t.Fatalf("enable failed: rep=%+v err=%v", rep, err)
	}
	rep, err = mbClient.Disable(ctx)
	if err != nil || rep.Desired.Enabled || !rep.WillSleepOnLidClose {
		t.Fatalf("disable failed: rep=%+v err=%v", rep, err)
	}

	// 3. User A (UID 501) acquires a run lease via CLI client with sensitive command/log path.
	rawCLI := ipc.NewClient(sock)
	leaseConn, err := rawCLI.OpenLease(ctx, ipc.AcquireLeaseRequest{
		PID:      9001,
		Command:  "ssh -i /Users/alice/.ssh/id_ed25519 prod-host",
		Detached: true,
	})
	if err != nil {
		t.Fatalf("open lease: %v", err)
	}
	defer leaseConn.Close()
	secretLog := "/Users/alice/.lid-awake/logs/run-" + leaseConn.Result.LeaseID + ".log"
	if err := leaseConn.Update(nil, &secretLog); err != nil {
		t.Fatalf("update lease: %v", err)
	}

	// 4. Switch caller to User B (UID 502): can list/view sanitized lease, CANNOT stop User A's lease (forbidden).
	callerMu.Lock()
	callerUID = 502
	callerMu.Unlock()

	leases, err := mbClient.ListLeases(ctx)
	if err != nil || len(leases) != 1 || leases[0].ID != leaseConn.Result.LeaseID {
		t.Fatalf("list leases failed: %+v err=%v", leases, err)
	}

	ctrlB := NewController(ControllerConfig{
		Client:        mbClient,
		InitialActive: true,
		LangFn:        func() cli.Language { return cli.LanguageSimplifiedChinese },
	})
	ctrlB.RefreshNow(ctx)
	vmB := ctrlB.ViewModel()
	if len(vmB.Leases) != 1 || vmB.Leases[0].Label != leaseConn.Result.LeaseID+" [后台]" {
		t.Fatalf("unexpected sanitized lease view for user B: %+v", vmB.Leases)
	}
	// Stop User A's lease as User B -> MUST be rejected with forbidden!
	ctrlB.StopLeaseSync(ctx, leaseConn.Result.LeaseID)
	vmBAfter := ctrlB.ViewModel()
	if !containsAny(vmBAfter.NoticeLines, "权限不足") {
		t.Fatalf("expected forbidden notice for user B stopping user A lease, got %v", vmBAfter.NoticeLines)
	}

	// 5. Switch caller back to User A (UID 501) -> stopping own lease succeeds!
	callerMu.Lock()
	callerUID = 501
	callerMu.Unlock()
	stopRes, err := mbClient.StopLease(ctx, leaseConn.Result.LeaseID)
	if err != nil || !stopRes.Stopped {
		t.Fatalf("user A failed to stop own lease: res=%+v err=%v", stopRes, err)
	}

	// 6. Invalid LOCAL_PEERCRED -> unauthorized -> controller switches to degraded with Unknown header!
	callerMu.Lock()
	callerValid = false
	callerMu.Unlock()
	ctrlB.RefreshNow(ctx)
	vmUnauth := ctrlB.ViewModel()
	if vmUnauth.VisualState != VisualStateDegraded || !strings.Contains(vmUnauth.HeaderTitle, "未知") {
		t.Fatalf("invalid peercred must degrade to unknown, got vis=%s header=%q", vmUnauth.VisualState, vmUnauth.HeaderTitle)
	}
}

type fakeEnvChecker struct {
	active bool
	err    error
}

func (f fakeEnvChecker) CheckGUIEnvironment(ctx context.Context) (bool, error) {
	return f.active, f.err
}

func TestPreflightGUIEnvironmentHeadlessDegradation(t *testing.T) {
	var stderr bytes.Buffer
	active, exitCode := PreflightGUIEnvironment(
		context.Background(),
		fakeEnvChecker{err: ErrNoGUISession},
		&stderr,
		cli.LanguageSimplifiedChinese,
	)
	if active || exitCode != ExitEnvUnsupported {
		t.Fatalf("got (active=%v, exit=%d), want (false, 3)", active, exitCode)
	}
	out := stderr.String()
	if !strings.Contains(out, "WindowServer") || !strings.Contains(out, "lid-awake status") {
		t.Fatalf("headless stderr missing CLI guidance: %q", out)
	}

	// Valid graphical session returns exit 0 and active state.
	stderr.Reset()
	active, exitCode = PreflightGUIEnvironment(
		context.Background(),
		fakeEnvChecker{active: true},
		&stderr,
		cli.LanguageEnglish,
	)
	if !active || exitCode != 0 || stderr.Len() != 0 {
		t.Fatalf("unexpected active preflight result: active=%v exit=%d stderr=%q", active, exitCode, stderr.String())
	}
}
