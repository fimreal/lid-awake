//go:build darwin && integration

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/daemon"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
	"git.epurs.com/agentteams/lid-awake/internal/store"
	"git.epurs.com/agentteams/lid-awake/internal/sys"
)

func buildBinaryForIntegration(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "lid-awake")
	cmd := exec.Command("go", "build", "-o", bin, "../../cmd/lid-awake")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}
	return bin
}

func TestDarwinLocalPeerCredRealUDS(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "peercred.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	credCh := make(chan ipc.PeerCred, 1)
	errCh := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			errCh <- err
			return
		}
		defer conn.Close()
		cred, err := ipc.GetPeerCred(conn)
		if err != nil {
			errCh <- err
			return
		}
		credCh <- cred
	}()

	clientConn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial unix: %v", err)
	}
	defer clientConn.Close()

	select {
	case err := <-errCh:
		t.Fatalf("GetPeerCred error: %v", err)
	case cred := <-credCh:
		if !cred.Valid {
			t.Fatalf("expected valid peer cred")
		}
		if int(cred.UID) != os.Geteuid() {
			t.Fatalf("peer UID = %d, want %d", cred.UID, os.Geteuid())
		}
		if cred.PID != os.Getpid() {
			t.Fatalf("peer PID = %d, want %d", cred.PID, os.Getpid())
		}
		if err := ipc.ValidatePeerCred(cred); err != nil {
			t.Fatalf("ValidatePeerCred failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for peer cred")
	}
}

func TestDarwinRunForegroundSIGHUPAndDetachLifecycle(t *testing.T) {
	bin := buildBinaryForIntegration(t)

	tmp := t.TempDir()
	homeDir := filepath.Join(tmp, "home")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sockDir, err := os.MkdirTemp("", "la-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "d.sock")
	statePath := filepath.Join(homeDir, ".lid-awake", "state.json")

	pwr := &stubPower{}
	prb := &stubProbe{snap: core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  90,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	}}
	st := store.NewFileStateStore(statePath, -1, -1)
	eng := core.NewEngine(pwr, prb, realClock{}, st, nil)

	ctx, cancel := context.WithCancel(context.Background())
	d := daemon.New(eng, realClock{}, daemon.Options{
		SocketPath:        sock,
		ReconcileInterval: time.Hour,
	})
	dErr := make(chan error, 1)
	go func() { dErr <- d.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-dErr; err != nil {
			t.Errorf("daemon Run error: %v", err)
		}
	})

	client := ipc.NewClient(sock)
	waitIntegration(t, 3*time.Second, func() bool {
		_, err := client.Ping(context.Background())
		return err == nil
	})

	env := append(os.Environ(),
		"HOME="+homeDir,
		"LID_AWAKE_SOCKET="+sock,
		"LID_AWAKE_LANG=zh-Hans",
	)

	// Ensure child processes inherit SIG_DFL for SIGHUP (matching an interactive terminal/SSH session),
	// even when go test runs under a non-interactive harness that ignored SIGHUP.
	resetSIGHUPDefaultForTest()

	// 1. Foreground mode: SIGHUP terminates CLI immediately -> UDS EOF -> lease immediately released.
	t.Run("foreground_sighup_releases_lease", func(t *testing.T) {
		fg := exec.Command(bin, "run", "--", "sleep", "30")
		fg.Env = env
		if err := fg.Start(); err != nil {
			t.Fatalf("start fg run: %v", err)
		}

		waitIntegration(t, 3*time.Second, func() bool {
			rep, err := client.Status(context.Background())
			return err == nil && len(rep.Desired.ActiveLeases) == 1 && rep.Actual.SleepDisabled
		})

		// Send SIGHUP (simulating SSH disconnect / terminal close).
		start := time.Now()
		if err := fg.Process.Signal(syscall.SIGHUP); err != nil {
			t.Fatalf("send SIGHUP: %v", err)
		}
		_ = fg.Wait()
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Fatalf("foreground run did not terminate promptly on SIGHUP (took %s)", elapsed)
		}

		waitIntegration(t, 3*time.Second, func() bool {
			rep, err := client.Status(context.Background())
			return err == nil && len(rep.Desired.ActiveLeases) == 0 && !rep.Actual.SleepDisabled
		})
	})

	// 2. --detach mode: double-fork + setsid survives SIGHUP, writes log (0700/0600),
	//    visible in status --json, and `kill <wrapper_pid>` stops child & releases lease.
	t.Run("detach_survives_sighup_writes_log_and_kill_releases_lease", func(t *testing.T) {
		cmd := exec.Command(bin, "run", "--detach", "--", "sh", "-c", "echo detached-marker; exec sleep 30")
		cmd.Env = env
		outBytes, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run --detach failed: %v\noutput:\n%s", err, string(outBytes))
		}
		out := string(outBytes)

		leaseID := extractField(t, out, `lease_id:\s*(\S+)`)
		wrapperPIDStr := extractField(t, out, `wrapper PID:\s*(\d+)`)
		childPIDStr := extractField(t, out, `子进程 PID:\s*(\d+)`)
		logPath := extractField(t, out, `日志路径:\s*(\S+)`)

		wrapperPID, _ := strconv.Atoi(wrapperPIDStr)
		childPID, _ := strconv.Atoi(childPIDStr)

		t.Cleanup(func() {
			_ = syscall.Kill(wrapperPID, syscall.SIGKILL)
			_ = syscall.Kill(childPID, syscall.SIGKILL)
		})

		// Verify status --json via real binary reports detached lease accurately.
		stCmd := exec.Command(bin, "status", "--json")
		stCmd.Env = env
		stOut, err := stCmd.CombinedOutput()
		if err != nil {
			t.Fatalf("status --json failed: %v\n%s", err, string(stOut))
		}
		var rep core.StatusReport
		if err := json.Unmarshal(stOut, &rep); err != nil {
			t.Fatalf("unmarshal status JSON: %v\n%s", err, string(stOut))
		}
		if len(rep.Desired.ActiveLeases) != 1 || !rep.Actual.SleepDisabled {
			t.Fatalf("expected 1 active detached lease and SleepDisabled=true, got %+v", rep)
		}
		l := rep.Desired.ActiveLeases[0]
		if l.ID != leaseID || !l.Detached || l.PID != wrapperPID || l.ChildPID == nil || *l.ChildPID != childPID || l.LogPath == nil || *l.LogPath != logPath {
			t.Fatalf("detached lease mismatch: got %+v", l)
		}

		// Verify log dir 0700, log file 0600, header line 1 + child output.
		dirInfo, err := os.Stat(filepath.Dir(logPath))
		if err != nil {
			t.Fatalf("stat log dir: %v", err)
		}
		if dirInfo.Mode().Perm() != 0o700 {
			t.Fatalf("log dir perm = %o, want 0700", dirInfo.Mode().Perm())
		}
		fileInfo, err := os.Stat(logPath)
		if err != nil {
			t.Fatalf("stat log file: %v", err)
		}
		if fileInfo.Mode().Perm() != 0o600 {
			t.Fatalf("log file perm = %o, want 0600", fileInfo.Mode().Perm())
		}
		waitIntegration(t, 3*time.Second, func() bool {
			b, err := os.ReadFile(logPath)
			return err == nil && strings.Contains(string(b), "detached-marker")
		})
		logContent, _ := os.ReadFile(logPath)
		lines := strings.Split(string(logContent), "\n")
		if !strings.Contains(lines[0], "lease_id="+leaseID) || !strings.Contains(lines[0], "wrapper_pid="+wrapperPIDStr) || !strings.Contains(lines[0], "child_pid="+childPIDStr) {
			t.Fatalf("unexpected log header line 1: %q", lines[0])
		}

		// Send SIGHUP to wrapper: detached wrapper MUST ignore SIGHUP and keep lease alive!
		if err := syscall.Kill(wrapperPID, syscall.SIGHUP); err != nil {
			t.Fatalf("send SIGHUP to wrapper: %v", err)
		}
		time.Sleep(300 * time.Millisecond)
		stAfterHUP, err := client.Status(context.Background())
		if err != nil || len(stAfterHUP.Desired.ActiveLeases) != 1 || !stAfterHUP.Actual.SleepDisabled {
			t.Fatalf("detached lease did not survive SIGHUP: %+v (err=%v)", stAfterHUP, err)
		}

		// Stop via `kill <wrapper_pid>` (SIGTERM) -> child exits, lease released, SleepDisabled -> false.
		if err := syscall.Kill(wrapperPID, syscall.SIGTERM); err != nil {
			t.Fatalf("send SIGTERM to wrapper: %v", err)
		}
		waitIntegration(t, 3*time.Second, func() bool {
			st, err := client.Status(context.Background())
			return err == nil && len(st.Desired.ActiveLeases) == 0 && !st.Actual.SleepDisabled
		})
	})
}

func TestDarwinRunDetachPolicyLeaseListAndStopE2E(t *testing.T) {
	bin := buildBinaryForIntegration(t)

	tmp := t.TempDir()
	homeDir := filepath.Join(tmp, "home")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sockDir, err := os.MkdirTemp("", "la-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "d.sock")
	statePath := filepath.Join(homeDir, ".lid-awake", "state.json")

	// Start daemon on battery power with global default (enabled=false, on=ac, display_sleep=1, lock=true)
	// and real OSLeaseTerminator (anti-PID-reuse UID check + SIGTERM/SIGKILL).
	extFalse := false
	pwr := &stubPower{}
	disp := &stubDisplay{profile: core.DisplaySleepProfile{AC: 10, Battery: 5}}
	prb := &stubProbe{snap: core.SystemSnapshot{
		PowerSource:     core.PowerBattery,
		BatteryPercent:  80,
		LidState:        core.LidOpen,
		ExternalDisplay: &extFalse,
		ThermalPressure: core.ThermalNominal,
	}}
	st := store.NewFileStateStore(statePath, -1, -1)
	eng := core.NewEngine(
		pwr,
		prb,
		realClock{},
		st,
		nil,
		core.WithDisplayController(disp),
		core.WithLeaseTerminator(sys.NewOSLeaseTerminator(nil)),
	)

	ctx, cancel := context.WithCancel(context.Background())
	d := daemon.New(eng, realClock{}, daemon.Options{
		SocketPath:        sock,
		ReconcileInterval: time.Hour,
	})
	dErr := make(chan error, 1)
	go func() { dErr <- d.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-dErr; err != nil {
			t.Errorf("daemon Run error: %v", err)
		}
	})

	client := ipc.NewClient(sock)
	waitIntegration(t, 3*time.Second, func() bool {
		_, err := client.Ping(context.Background())
		return err == nil
	})

	env := append(os.Environ(),
		"HOME="+homeDir,
		"LID_AWAKE_SOCKET="+sock,
		"LID_AWAKE_LANG=zh-Hans",
	)

	// 1. Launch detached run with per-lease policy overrides on battery.
	runCmd := exec.Command(bin, "run", "--detach", "--on", "battery", "--display-sleep", "0", "--lock-on-lid-close", "off", "--", "sh", "-c", "echo lease-e2e-marker; exec sleep 30")
	runCmd.Env = env
	outBytes, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run --detach with policy failed: %v\n%s", err, string(outBytes))
	}
	out := string(outBytes)
	leaseID := extractField(t, out, `lease_id:\s*(\S+)`)
	wrapperPIDStr := extractField(t, out, `wrapper PID:\s*(\d+)`)
	childPIDStr := extractField(t, out, `子进程 PID:\s*(\d+)`)
	logPath := extractField(t, out, `日志路径:\s*(\S+)`)
	wrapperPID, _ := strconv.Atoi(wrapperPIDStr)
	childPID, _ := strconv.Atoi(childPIDStr)
	t.Cleanup(func() {
		_ = syscall.Kill(wrapperPID, syscall.SIGKILL)
		_ = syscall.Kill(childPID, syscall.SIGKILL)
	})

	if !strings.Contains(out, "--on battery, --display-sleep 0, --lock-on-lid-close off") {
		t.Fatalf("expected policy override summary in detach output:\n%s", out)
	}
	if !strings.Contains(out, "lid-awake lease stop "+leaseID) {
		t.Fatalf("expected lease stop hint in detach output:\n%s", out)
	}

	// Verify state.json was NOT created/modified by per-lease override.
	if _, statErr := os.Stat(statePath); !os.IsNotExist(statErr) {
		t.Fatalf("expected state.json not to be written by run lease, statErr=%v", statErr)
	}

	// 2. Verify `lease list --json` returns accurate metadata and policy.
	listCmd := exec.Command(bin, "lease", "list", "--json")
	listCmd.Env = env
	listOut, err := listCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("lease list --json failed: %v\n%s", err, string(listOut))
	}
	var listRes core.LeaseListResult
	if err := json.Unmarshal(listOut, &listRes); err != nil {
		t.Fatalf("unmarshal lease list JSON: %v\n%s", err, string(listOut))
	}
	if listRes.SchemaVersion != 1 || len(listRes.Leases) != 1 {
		t.Fatalf("expected 1 active lease, got %+v", listRes)
	}
	l := listRes.Leases[0]
	if l.ID != leaseID || !l.Detached || l.PID != wrapperPID || l.ChildPID == nil || *l.ChildPID != childPID || l.LogPath == nil || *l.LogPath != logPath {
		t.Fatalf("lease metadata mismatch: %+v", l)
	}
	if l.Policy.On == nil || *l.Policy.On != core.OnBattery ||
		l.Policy.DisplaySleep == nil || *l.Policy.DisplaySleep != 0 ||
		l.Policy.LockOnLidClose == nil || *l.Policy.LockOnLidClose != false {
		t.Fatalf("lease policy mismatch: %+v", l.Policy)
	}

	// Verify SleepDisabled is active on battery due to lease override.
	stRep, err := client.Status(context.Background())
	if err != nil || !stRep.Actual.SleepDisabled || !stRep.Effective.Awake {
		t.Fatalf("expected SleepDisabled=true & Awake=true on battery via lease override, got %+v (err=%v)", stRep, err)
	}

	// 3. Stop lease via `lid-awake lease stop <lease_id>` (real LOCAL_PEERCRED + real OSLeaseTerminator).
	stopCmd := exec.Command(bin, "lease", "stop", leaseID)
	stopCmd.Env = env
	stopOut, err := stopCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("lease stop failed: %v\n%s", err, string(stopOut))
	}
	if !strings.Contains(string(stopOut), "已停止保活租约 "+leaseID) || !strings.Contains(string(stopOut), "SIGTERM") {
		t.Fatalf("unexpected lease stop output:\n%s", string(stopOut))
	}

	// Verify real wrapper & child processes exited and SleepDisabled reverted to false.
	waitIntegration(t, 3*time.Second, func() bool {
		wErr := syscall.Kill(wrapperPID, 0)
		cErr := syscall.Kill(childPID, 0)
		st, err := client.Status(context.Background())
		return err == nil && len(st.Desired.ActiveLeases) == 0 && !st.Actual.SleepDisabled &&
			wErr == syscall.ESRCH && cErr == syscall.ESRCH
	})

	// Verify state.json still untouched after lease stop.
	if _, statErr := os.Stat(statePath); !os.IsNotExist(statErr) {
		t.Fatalf("expected state.json untouched after lease stop, statErr=%v", statErr)
	}

	// 4. Stopping the same lease again returns exit code 1 (not_found).
	stopAgain := exec.Command(bin, "lease", "stop", leaseID)
	stopAgain.Env = env
	againOut, err := stopAgain.CombinedOutput()
	var exitErr *exec.ExitError
	if err == nil || !strings.Contains(string(againOut), "未找到活跃租约 "+leaseID) {
		t.Fatalf("expected not_found error on second stop, err=%v out=%s", err, string(againOut))
	}
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != ExitRuntime {
		t.Fatalf("expected exit code 1 on second stop, got err=%v", err)
	}
}

func TestDarwinRealSystemProbeReadOnly(t *testing.T) {
	probe := sys.NewMacSystemProbe(nil)
	snap, err := probe.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("MacSystemProbe.Snapshot error: %v", err)
	}
	if snap.PowerSource != core.PowerAC && snap.PowerSource != core.PowerBattery {
		t.Fatalf("unexpected real power source: %v", snap.PowerSource)
	}
	if snap.LidState != core.LidOpen && snap.LidState != core.LidClosed {
		t.Fatalf("unexpected real lid state: %v", snap.LidState)
	}
	if snap.ExternalDisplay == nil {
		t.Fatalf("expected non-nil ExternalDisplay on real macOS")
	}
	if snap.ThermalPressure == "" || snap.ThermalPressure == core.ThermalUnknown {
		t.Fatalf("expected real macOS ThermalPressure (nominal..sleeping), got %q", snap.ThermalPressure)
	}

	pwr := sys.NewPMSetPowerController(nil)
	if _, err := pwr.GetSleepDisabled(context.Background()); err != nil {
		t.Fatalf("GetSleepDisabled error: %v", err)
	}

	disp := sys.NewPMSetDisplayController(nil)
	if mins, err := disp.GetDisplaySleep(context.Background()); err != nil || mins < 0 {
		t.Fatalf("GetDisplaySleep = (%d, %v)", mins, err)
	}
	if prof, err := disp.GetDisplaySleepProfile(context.Background()); err != nil || prof.AC < 0 || prof.Battery < 0 {
		t.Fatalf("GetDisplaySleepProfile = (%+v, %v)", prof, err)
	}

	polProbe := sys.NewMacScreenLockPolicyProbe(nil)
	pol, err := polProbe.GetScreenLockPolicy(context.Background(), nil)
	if err != nil || pol.Mode == core.ScreenLockUnknown {
		t.Fatalf("GetScreenLockPolicy = (%+v, %v)", pol, err)
	}

	consoleRes := sys.NewMacConsoleUserResolver(nil)
	if _, _, err := consoleRes.ActiveConsoleUID(context.Background()); err != nil {
		t.Fatalf("ActiveConsoleUID error: %v", err)
	}
}

func TestDarwinSACLockScreenSymbolProbe(t *testing.T) {
	// Verify login.framework dlopen + SACLockScreenImmediate dlsym without locking screen (spec section 9.2).
	if err := sys.ProbeSACLockScreenSymbol(); err != nil {
		t.Fatalf("ProbeSACLockScreenSymbol failed: %v", err)
	}
	if os.Getenv("LID_AWAKE_TEST_REAL_LOCK") == "1" {
		if err := sys.LockScreenImmediate(); err != nil {
			t.Fatalf("LockScreenImmediate failed: %v", err)
		}
	}
}

func extractField(t *testing.T, text, pattern string) string {
	t.Helper()
	re := regexp.MustCompile(pattern)
	m := re.FindStringSubmatch(text)
	if len(m) != 2 {
		t.Fatalf("pattern %q not found in:\n%s", pattern, text)
	}
	return m[1]
}

func waitIntegration(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("integration condition not met within %s", timeout)
}
