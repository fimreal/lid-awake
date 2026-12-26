package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
)

type memPower struct {
	mu       sync.Mutex
	disabled bool
}

func (m *memPower) GetSleepDisabled(_ context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.disabled, nil
}

func (m *memPower) SetSleepDisabled(_ context.Context, d bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.disabled = d
	return nil
}

type staticProbe struct {
	snap core.SystemSnapshot
}

func (s staticProbe) Snapshot(_ context.Context) (core.SystemSnapshot, error) {
	return s.snap, nil
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

func startTestServer(t *testing.T, opts ...ServerOption) (*Server, *core.Engine, *memPower, string) {
	t.Helper()
	sockDir, err := os.MkdirTemp("", "la-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "d.sock")
	pwr := &memPower{}
	prb := staticProbe{snap: core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  92,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	}}
	eng := core.NewEngine(pwr, prb, realClock{}, nil, nil)
	if _, err := eng.Init(context.Background()); err != nil {
		t.Fatalf("engine Init: %v", err)
	}
	srv := NewServer(sock, eng, nil, opts...)
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("server Start: %v", err)
	}
	t.Cleanup(func() {
		_ = srv.Close()
	})
	return srv, eng, pwr, sock
}

func TestIPCBasicOps(t *testing.T) {
	_, _, pwr, sock := startTestServer(t)
	client := NewClient(sock)
	ctx := context.Background()

	ping, err := client.Ping(ctx)
	if err != nil || ping.Status != "ok" {
		t.Fatalf("Ping = (%+v, %v)", ping, err)
	}

	rep, err := client.Enable(ctx, core.OnAC, "1h")
	if err != nil {
		t.Fatalf("Enable error: %v", err)
	}
	if !rep.Effective.Awake || !pwr.disabled || rep.Desired.ExpiresAt == nil {
		t.Fatalf("unexpected enable report: %+v", rep)
	}

	cfg, err := client.ConfigSetMinBattery(ctx, 30)
	if err != nil || cfg.MinBattery != 30 || cfg.ResumeBattery != 35 {
		t.Fatalf("ConfigSetMinBattery = (%+v, %v)", cfg, err)
	}

	gotCfg, err := client.ConfigGet(ctx)
	if err != nil || gotCfg.MinBattery != 30 || !gotCfg.Enabled || gotCfg.DisplaySleep != 1 || !gotCfg.LockOnLidClose || gotCfg.ThermalGuardrail != core.ThermalGuardrailOn {
		t.Fatalf("ConfigGet = (%+v, %v)", gotCfg, err)
	}

	// ConfigSet display-sleep, lock-on-lid-close & thermal-guardrail (string values).
	cfg, err = client.ConfigSetDisplaySleep(ctx, 2)
	if err != nil || cfg.DisplaySleep != 2 || !cfg.LockOnLidClose {
		t.Fatalf("ConfigSetDisplaySleep(2) = (%+v, %v)", cfg, err)
	}
	cfg, err = client.ConfigSetDisplaySleep(ctx, 0)
	if err != nil || cfg.DisplaySleep != 0 {
		t.Fatalf("ConfigSetDisplaySleep(0) = (%+v, %v)", cfg, err)
	}
	cfg, err = client.ConfigSetLockOnLidClose(ctx, false)
	if err != nil || cfg.LockOnLidClose {
		t.Fatalf("ConfigSetLockOnLidClose(false) = (%+v, %v)", cfg, err)
	}
	cfg, err = client.ConfigSetLockOnLidClose(ctx, true)
	if err != nil || !cfg.LockOnLidClose {
		t.Fatalf("ConfigSetLockOnLidClose(true) = (%+v, %v)", cfg, err)
	}
	cfg, err = client.ConfigSetThermalGuardrail(ctx, core.ThermalGuardrailOff)
	if err != nil || cfg.ThermalGuardrail != core.ThermalGuardrailOff {
		t.Fatalf("ConfigSetThermalGuardrail(off) = (%+v, %v)", cfg, err)
	}
	cfg, err = client.ConfigSetThermalGuardrail(ctx, core.ThermalGuardrailOn)
	if err != nil || cfg.ThermalGuardrail != core.ThermalGuardrailOn {
		t.Fatalf("ConfigSetThermalGuardrail(on) = (%+v, %v)", cfg, err)
	}

	// Reject invalid lock-on-lid-close and thermal-guardrail values ("true", "1", "ON", "yes").
	for _, bad := range []string{"true", "1", "ON", "OFF", "yes", ""} {
		if _, err := client.ConfigSet(ctx, ConfigKeyLockOnLidClose, bad); err == nil {
			t.Fatalf("expected error for lock-on-lid-close=%q", bad)
		}
		if _, err := client.ConfigSet(ctx, ConfigKeyThermalGuardrail, bad); err == nil {
			t.Fatalf("expected error for thermal-guardrail=%q", bad)
		}
	}

	rep, err = client.Disable(ctx)
	if err != nil || rep.Effective.Awake || pwr.disabled {
		t.Fatalf("Disable = (%+v, %v), pwr.disabled=%v", rep, err, pwr.disabled)
	}
}

func TestIPCMultiLeaseUpdateAndEOFRelease(t *testing.T) {
	_, _, pwr, sock := startTestServer(t)
	client := NewClient(sock)
	ctx := context.Background()

	// Acquire foreground lease + detached lease concurrently.
	l1, err := client.OpenLease(ctx, AcquireLeaseRequest{
		PID:      1001,
		Command:  "make -j8",
		Detached: false,
	})
	if err != nil {
		t.Fatalf("OpenLease 1: %v", err)
	}
	child1 := 1002
	if err := l1.Update(&child1, nil); err != nil {
		t.Fatalf("Update lease 1: %v", err)
	}

	l2, err := client.OpenLease(ctx, AcquireLeaseRequest{
		PID:      2001,
		Command:  "rsync -av ./data remote:/backup",
		Detached: true,
	})
	if err != nil {
		t.Fatalf("OpenLease 2: %v", err)
	}
	child2 := 2002
	logPath2 := "/Users/alice/.lid-awake/logs/run-" + l2.Result.LeaseID + ".log"
	if err := l2.Update(&child2, &logPath2); err != nil {
		t.Fatalf("Update lease 2: %v", err)
	}

	// Verify both leases visible in status with exact detached/child_pid/log_path metadata.
	rep, err := client.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !rep.Effective.Awake || !pwr.disabled {
		t.Fatalf("expected awake with 2 active leases")
	}
	if len(rep.Desired.ActiveLeases) != 2 {
		t.Fatalf("expected 2 active leases, got %d", len(rep.Desired.ActiveLeases))
	}
	var foundDetached bool
	for _, l := range rep.Desired.ActiveLeases {
		if l.ID == l2.Result.LeaseID {
			foundDetached = true
			if !l.Detached || l.ChildPID == nil || *l.ChildPID != child2 || l.LogPath == nil || *l.LogPath != logPath2 {
				t.Fatalf("unexpected detached lease metadata: %+v", l)
			}
		}
	}
	if !foundDetached {
		t.Fatalf("detached lease %s missing from status", l2.Result.LeaseID)
	}

	// Abruptly close lease 1 connection (simulates EOF / SIGKILL). Lease 2 keeps awake.
	_ = l1.Close()
	waitForCondition(t, 2*time.Second, func() bool {
		st, err := client.Status(ctx)
		return err == nil && len(st.Desired.ActiveLeases) == 1 && st.Effective.Awake
	})

	// Abruptly close lease 2 connection (EOF) -> lease released and SleepDisabled -> false.
	_ = l2.Close()
	waitForCondition(t, 2*time.Second, func() bool {
		st, err := client.Status(ctx)
		return err == nil && len(st.Desired.ActiveLeases) == 0 && !st.Effective.Awake && !st.Actual.SleepDisabled
	})
}

func TestIPCPeerAuthRejection(t *testing.T) {
	_, _, _, sock := startTestServer(t, WithPeerAuth(func(cred PeerCred) error {
		return errors.New("denied by test policy")
	}))
	client := NewClient(sock)
	_, err := client.Ping(context.Background())
	if err == nil {
		t.Fatalf("expected unauthorized error")
	}
	var remErr *RemoteError
	if errors.As(err, &remErr) {
		if remErr.Code != ErrCodeUnauthorized {
			t.Fatalf("expected RemoteError(unauthorized), got %v", err)
		}
		return
	}
	// The server closes the connection right after writing the rejection, so the
	// client can lose the race and observe a connection-level error instead of the
	// structured response. Both outcomes mean the request was rejected.
	if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) &&
		!errors.Is(err, syscall.EPIPE) && !errors.Is(err, syscall.ECONNRESET) {
		t.Fatalf("expected rejection (unauthorized or closed connection), got %v", err)
	}
}

func TestIPCUpdateLeaseOwnershipIsolation(t *testing.T) {
	_, _, _, sock := startTestServer(t)
	client := NewClient(sock)
	ctx := context.Background()

	l1, err := client.OpenLease(ctx, AcquireLeaseRequest{Command: "task1"})
	if err != nil {
		t.Fatalf("OpenLease 1: %v", err)
	}
	defer l1.Close()

	l2, err := client.OpenLease(ctx, AcquireLeaseRequest{Command: "task2"})
	if err != nil {
		t.Fatalf("OpenLease 2: %v", err)
	}
	defer l2.Close()

	// Attempt to update l1 over l2's connection must be rejected.
	l2.Result.LeaseID = l1.Result.LeaseID
	pid := 9999
	err = l2.Update(&pid, nil)
	var remErr *RemoteError
	if !errors.As(err, &remErr) || remErr.Code != ErrCodeUnauthorized {
		t.Fatalf("expected unauthorized when updating another connection's lease, got %v", err)
	}
}

func TestIPCServerCloseDropsLeasesInMemoryWithoutReconciling(t *testing.T) {
	srv, _, pwr, sock := startTestServer(t)
	client := NewClient(sock)
	ctx := context.Background()

	// Enable persistent policy on AC AND hold an open run lease.
	if _, err := client.Enable(ctx, core.OnAC, ""); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	lease, err := client.OpenLease(ctx, AcquireLeaseRequest{Command: "sleep 60"})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	defer lease.Close()

	// Simulate uninstall suspending writes and setting disablesleep=0 BEFORE server Close (bootout).
	if err := client.PrepareUninstall(ctx); err != nil {
		t.Fatalf("PrepareUninstall: %v", err)
	}
	pwr.mu.Lock()
	pwr.disabled = false
	pwr.mu.Unlock()

	// Closing server disconnects the active lease connection; shutdown must ONLY drop
	// the lease in memory and NEVER re-enable SleepDisabled!
	if err := srv.Close(); err != nil {
		t.Fatalf("srv.Close: %v", err)
	}
	pwr.mu.Lock()
	disabledAfter := pwr.disabled
	pwr.mu.Unlock()
	if disabledAfter {
		t.Fatalf("server shutdown must not re-enable SleepDisabled when dropping active leases")
	}
}

func waitForCondition(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("condition not satisfied within %s", timeout)
}

type fakeIPCTerminator struct {
	mu     sync.Mutex
	calls  []int
	signal string
	exited bool
	err    error
}

func (f *fakeIPCTerminator) TerminateLeaseProcess(_ context.Context, pid int, _ *int, _ uint32, _ time.Duration) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, pid)
	return f.signal, f.exited, f.err
}

func TestIPCLeaseListStopPolicyAndOwnershipAuth(t *testing.T) {
	sockDir, err := os.MkdirTemp("", "la-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "d.sock")

	pwr := &memPower{}
	prb := staticProbe{snap: core.SystemSnapshot{
		PowerSource:     core.PowerBattery,
		BatteryPercent:  80,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	}}
	term := &fakeIPCTerminator{signal: "SIGTERM", exited: true}
	eng := core.NewEngine(pwr, prb, realClock{}, nil, nil, core.WithLeaseTerminator(term))
	if _, err := eng.Init(context.Background()); err != nil {
		t.Fatalf("Init: %v", err)
	}

	var currentUID atomic.Uint32
	currentUID.Store(501)
	var credValid atomic.Bool
	credValid.Store(true)

	srv := NewServer(sock, eng, nil, WithPeerCredExtractor(func(_ net.Conn) (PeerCred, error) {
		if !credValid.Load() {
			return PeerCred{Valid: false}, nil
		}
		return PeerCred{UID: currentUID.Load(), GID: 20, PID: 12345, Valid: true}, nil
	}))
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	client := NewClient(sock)
	ctx := context.Background()

	// 1. Empty lease_list returns [] (not null).
	emptyRes, err := client.LeaseList(ctx)
	if err != nil {
		t.Fatalf("LeaseList empty: %v", err)
	}
	if emptyRes.SchemaVersion != 1 || emptyRes.Leases == nil || len(emptyRes.Leases) != 0 {
		t.Fatalf("unexpected empty LeaseList: %+v", emptyRes)
	}

	// 2. Acquire lease with policy overrides (UID 501) & backward-compatible lease without policy (UID 502).
	onBatt := core.OnBattery
	dsZero := 0
	lockOff := false
	l1, err := client.OpenLease(ctx, AcquireLeaseRequest{
		PID:      51020,
		Command:  "rsync -av ./data remote:/backup",
		Detached: true,
		Policy: &core.LeasePolicy{
			On:             &onBatt,
			DisplaySleep:   &dsZero,
			LockOnLidClose: &lockOff,
		},
	})
	if err != nil {
		t.Fatalf("OpenLease 1 (UID 501): %v", err)
	}
	defer l1.Close()
	if !l1.Result.Awake || !pwr.disabled {
		t.Fatalf("expected battery lease to be awake on battery: %+v", l1.Result)
	}

	currentUID.Store(502)
	l2, err := client.OpenLease(ctx, AcquireLeaseRequest{
		PID:      52000,
		Command:  "legacy-client-cmd",
		Detached: false,
		// Policy omitted -> backward compatible nil fields.
	})
	if err != nil {
		t.Fatalf("OpenLease 2 (UID 502): %v", err)
	}
	defer l2.Close()

	// Invalid policy value rejected with invalid_argument.
	badOn := core.OnPolicy("solar")
	if _, err := client.OpenLease(ctx, AcquireLeaseRequest{
		Command: "bad",
		Policy:  &core.LeasePolicy{On: &badOn},
	}); err == nil {
		t.Fatalf("expected error for invalid policy.on")
	} else {
		var remErr *RemoteError
		if !errors.As(err, &remErr) || remErr.Code != ErrCodeInvalidArg {
			t.Fatalf("expected invalid_argument, got %v", err)
		}
	}

	// Verify lease_list returns both leases with exact three-state policy.
	listRes, err := client.LeaseList(ctx)
	if err != nil || len(listRes.Leases) != 2 {
		t.Fatalf("LeaseList = (%+v, %v)", listRes, err)
	}
	if listRes.Leases[0].ID != l1.Result.LeaseID || listRes.Leases[1].ID != l2.Result.LeaseID {
		t.Fatalf("unexpected lease order: %+v", listRes.Leases)
	}
	rawJSON, _ := json.Marshal(listRes.Leases[1])
	var m map[string]any
	_ = json.Unmarshal(rawJSON, &m)
	polMap, ok := m["policy"].(map[string]any)
	if !ok || polMap["on"] != nil || polMap["display_sleep"] != nil || polMap["lock_on_lid_close"] != nil {
		t.Fatalf("expected all-null policy object on legacy lease, got %s", string(rawJSON))
	}

	// 3. lease_stop auth matrix:
	// 3a. Empty lease_id -> invalid_argument.
	if _, err := client.LeaseStop(ctx, ""); err == nil {
		t.Fatalf("expected invalid_argument for empty lease_id")
	} else {
		var remErr *RemoteError
		if !errors.As(err, &remErr) || remErr.Code != ErrCodeInvalidArg {
			t.Fatalf("expected invalid_argument, got %v", err)
		}
	}

	// 3b. Nonexistent lease_id -> not_found.
	if _, err := client.LeaseStop(ctx, "lease-999"); err == nil {
		t.Fatalf("expected not_found")
	} else {
		var remErr *RemoteError
		if !errors.As(err, &remErr) || remErr.Code != ErrCodeNotFound {
			t.Fatalf("expected not_found, got %v", err)
		}
	}

	// 3c. UID 502 tries to stop UID 501's lease -> forbidden! Lease & terminator untouched.
	currentUID.Store(502)
	if _, err := client.LeaseStop(ctx, l1.Result.LeaseID); err == nil {
		t.Fatalf("expected forbidden when stopping another user's lease")
	} else {
		var remErr *RemoteError
		if !errors.As(err, &remErr) || remErr.Code != ErrCodeForbidden {
			t.Fatalf("expected forbidden, got %v", err)
		}
	}
	if len(term.calls) != 0 {
		t.Fatalf("forbidden lease_stop must not invoke terminator")
	}

	// 3d. Invalid LOCAL_PEERCRED -> unauthorized.
	credValid.Store(false)
	if _, err := client.LeaseStop(ctx, l1.Result.LeaseID); err == nil {
		t.Fatalf("expected unauthorized for invalid peer cred")
	} else {
		var remErr *RemoteError
		if errors.As(err, &remErr) && remErr.Code != ErrCodeUnauthorized {
			t.Fatalf("expected unauthorized, got %v", err)
		}
	}
	credValid.Store(true)

	// 3e. Root (UID 0) stops UID 502's lease l2 -> allowed!
	currentUID.Store(0)
	stopRes, err := client.LeaseStop(ctx, l2.Result.LeaseID)
	if err != nil {
		t.Fatalf("root LeaseStop l2: %v", err)
	}
	if !stopRes.Stopped || stopRes.Signal == nil || *stopRes.Signal != "SIGTERM" || !stopRes.ProcessExited {
		t.Fatalf("unexpected root stop result: %+v", stopRes)
	}

	// 3f. Owner (UID 501) stops their own lease l1 -> allowed, SleepDisabled -> false, original conn closed!
	currentUID.Store(501)
	stopRes, err = client.LeaseStop(ctx, l1.Result.LeaseID)
	if err != nil {
		t.Fatalf("owner LeaseStop l1: %v", err)
	}
	if !stopRes.Stopped || stopRes.Awake || pwr.disabled {
		t.Fatalf("expected stopped & awake=false after stopping last lease: %+v", stopRes)
	}

	// Verify server closed original UDS connection for l1 (read returns EOF/closed).
	_ = l1.conn.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 1)
	if _, rErr := l1.conn.Read(buf); rErr == nil {
		t.Fatalf("expected original lease connection to be closed by server")
	}
}

func TestIsDaemonUnavailableExcludesPermAndTimeout(t *testing.T) {
	// Deterministic errno / net.OpError classification matrix (spec §13.2).
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"enoent", syscall.ENOENT, true},
		{"econnrefused", syscall.ECONNREFUSED, true},
		{"operr_enoent", &net.OpError{Op: "dial", Net: "unix", Err: syscall.ENOENT}, true},
		{"operr_econnrefused", &net.OpError{Op: "dial", Net: "unix", Err: syscall.ECONNREFUSED}, true},
		{"eacces", syscall.EACCES, false},
		{"eperm", syscall.EPERM, false},
		{"err_permission", os.ErrPermission, false},
		{"deadline_exceeded", context.DeadlineExceeded, false},
		{"operr_eacces", &net.OpError{Op: "dial", Net: "unix", Err: syscall.EACCES}, false},
		{"operr_enotsock", &net.OpError{Op: "dial", Net: "unix", Err: syscall.ENOTSOCK}, false},
		{"eio", syscall.EIO, false},
		{"operr_eio", &net.OpError{Op: "dial", Net: "unix", Err: syscall.EIO}, false},
		{"operr_enotdir", &net.OpError{Op: "dial", Net: "unix", Err: syscall.ENOTDIR}, false},
	}
	for _, tc := range cases {
		if got := IsDaemonUnavailable(tc.err); got != tc.want {
			t.Errorf("%s: IsDaemonUnavailable(%v) = %v, want %v", tc.name, tc.err, got, tc.want)
		}
	}

	// Real dial checks using a short temporary directory (avoids sun_path ENAMETOOLONG).
	shortDir, err := os.MkdirTemp("", "la-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortDir) })

	// 1. Missing socket path -> ENOENT -> IsDaemonUnavailable == true.
	_, err = NewClient(filepath.Join(shortDir, "missing.sock")).Ping(context.Background())
	if !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("missing socket expected ENOENT, got: %v", err)
	}
	if !IsDaemonUnavailable(err) {
		t.Fatalf("missing socket ENOENT must be classified as IsDaemonUnavailable: %v", err)
	}

	// 2. Non-directory component in socket path -> ENOTDIR on both Linux and macOS -> IsDaemonUnavailable == false.
	regFile := filepath.Join(shortDir, "f")
	if err := os.WriteFile(regFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = NewClient(filepath.Join(regFile, "s")).Ping(context.Background())
	if !errors.Is(err, syscall.ENOTDIR) {
		t.Fatalf("non-directory parent expected ENOTDIR, got: %v", err)
	}
	if IsDaemonUnavailable(err) {
		t.Fatalf("ENOTDIR dial error must NOT be classified as IsDaemonUnavailable: %v", err)
	}
}
