package ipc

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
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
	if err != nil || gotCfg.MinBattery != 30 || !gotCfg.Enabled || gotCfg.DisplaySleep != 1 || !gotCfg.LockOnLidClose {
		t.Fatalf("ConfigGet = (%+v, %v)", gotCfg, err)
	}

	// ConfigSet display-sleep & lock-on-lid-close (string values).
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

	// Reject invalid lock-on-lid-close values ("true", "1").
	for _, bad := range []string{"true", "1", "ON", "yes"} {
		if _, err := client.ConfigSet(ctx, ConfigKeyLockOnLidClose, bad); err == nil {
			t.Fatalf("expected error for lock-on-lid-close=%q", bad)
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
