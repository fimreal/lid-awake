package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
	"git.epurs.com/multica_agents/lid-awake/internal/daemon"
	"git.epurs.com/multica_agents/lid-awake/internal/install"
	"git.epurs.com/multica_agents/lid-awake/internal/store"
)

type stubPower struct {
	mu       sync.Mutex
	disabled bool
}

func (s *stubPower) GetSleepDisabled(_ context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.disabled, nil
}

func (s *stubPower) SetSleepDisabled(_ context.Context, d bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disabled = d
	return nil
}

type stubProbe struct {
	mu   sync.Mutex
	snap core.SystemSnapshot
}

func (s *stubProbe) Snapshot(_ context.Context) (core.SystemSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snap, nil
}

func (s *stubProbe) set(snap core.SystemSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snap = snap
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

func startTestDaemon(t *testing.T, snap core.SystemSnapshot) (socketPath string, pwr *stubPower, prb *stubProbe, statePath string) {
	t.Helper()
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
	socketPath = filepath.Join(sockDir, "d.sock")
	statePath = filepath.Join(homeDir, ".lid-awake", "state.json")

	pwr = &stubPower{}
	prb = &stubProbe{snap: snap}
	st := store.NewFileStateStore(statePath, -1, -1)
	eng := core.NewEngine(pwr, prb, realClock{}, st, nil)

	ctx, cancel := context.WithCancel(context.Background())
	d := daemon.New(eng, realClock{}, daemon.Options{
		SocketPath:        socketPath,
		ReconcileInterval: time.Hour,
	})

	errCh := make(chan error, 1)
	go func() {
		errCh <- d.Run(ctx)
	}()

	// Wait for socket to be ready.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var out, errBuf bytes.Buffer
		app := &App{Stdout: &out, Stderr: &errBuf, SocketPath: socketPath, Power: pwr, Probe: prb, Clock: realClock{}}
		if app.Run(context.Background(), []string{"status", "--json"}) == ExitOK {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	t.Cleanup(func() {
		cancel()
		<-errCh
	})
	return socketPath, pwr, prb, statePath
}

func runCLI(app *App, args ...string) (code int, stdout, stderr string) {
	var out, errBuf bytes.Buffer
	app.Stdout = &out
	app.Stderr = &errBuf
	code = app.Run(context.Background(), args)
	return code, out.String(), errBuf.String()
}

func TestHelpEquivalenceAndMandatoryPhrases(t *testing.T) {
	app := &App{}

	// No args, help, --help, -h must be identical and exit 0.
	c0, out0, _ := runCLI(app)
	c1, out1, _ := runCLI(app, "help")
	c2, out2, _ := runCLI(app, "--help")
	c3, out3, _ := runCLI(app, "-h")

	if c0 != 0 || c1 != 0 || c2 != 0 || c3 != 0 {
		t.Fatalf("help exit codes = %d %d %d %d, want all 0", c0, c1, c2, c3)
	}
	if out0 != out1 || out1 != out2 || out2 != out3 {
		t.Fatalf("root help variants differ")
	}

	// Verify 3 mandatory phrases (spec section 3.2).
	for _, phrase := range []string{
		"--for 不传 = 一直生效直到 disable",
		"run 不能带 --for",
		"不含温度保护",
	} {
		if !strings.Contains(out0, phrase) {
			t.Fatalf("root help missing mandatory phrase %q", phrase)
		}
	}

	// Subcommand help equivalence: help <cmd> == <cmd> --help == <cmd> -h.
	for _, cmd := range []string{"enable", "disable", "run", "status", "config", "install", "uninstall", "version", "upgrade"} {
		ch, outH, _ := runCLI(app, "help", cmd)
		cf, outF, _ := runCLI(app, cmd, "--help")
		cs, outS, _ := runCLI(app, cmd, "-h")
		if ch != 0 || cf != 0 || cs != 0 {
			t.Fatalf("%s help exit codes = %d %d %d", cmd, ch, cf, cs)
		}
		if outH != outF || outF != outS {
			t.Fatalf("%s help mismatch between `help %s` and `--help` / `-h`", cmd, cmd)
		}
		if !strings.Contains(outH, "示例:") {
			t.Fatalf("%s help must include usage example", cmd)
		}
	}

	// enable --help must clarify --on battery means AC + battery.
	_, enHelp, _ := runCLI(app, "enable", "--help")
	for _, must := range []string{
		"插电和电池供电都生效",
		"--for 不传 = 一直生效直到 disable",
		"run 不能带 --for",
		"不含温度保护",
	} {
		if !strings.Contains(enHelp, must) {
			t.Fatalf("enable --help missing %q", must)
		}
	}

	// run --help must state run does not modify enable and rejects --for/--on.
	_, rHelp, _ := runCLI(app, "run", "--help")
	for _, must := range []string{
		"不修改已 enable 的持久策略",
		"run 不能带 --for",
		"不含温度保护",
		"--detach",
	} {
		if !strings.Contains(rHelp, must) {
			t.Fatalf("run --help missing %q", must)
		}
	}
}

func TestCLIValidationAndExitCodes(t *testing.T) {
	sock, _, _, _ := startTestDaemon(t, core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  85,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	app := &App{SocketPath: sock, Clock: realClock{}}

	invalidCases := [][]string{
		{"enable", "--on", "invalid"},
		{"enable", "--for", "0s"},
		{"enable", "--for", "-1h"},
		{"enable", "--for", "notaduration"},
		{"enable", "--duration", "1h"},
		{"enable", "--on-battery"},
		{"enable", "--allow-battery"},
		{"enable", "--min-battery", "20"},
		{"enable", "--display-sleep", "1"},
		{"enable", "--lock-on-lid-close", "on"},
		{"run", "--for", "1h", "--", "echo", "hi"},
		{"run", "--on", "battery", "--", "echo", "hi"},
		{"run", "--detach", "--for", "1h", "--", "echo", "hi"},
		{"run", "--detach", "--on", "ac", "--", "echo", "hi"},
		{"run"},
		{"run", "--"},
		{"run", "echo", "missing-dashdash"},
		{"config", "set", "unknown-key", "20"},
		{"config", "set", "min-battery", "4"},
		{"config", "set", "min-battery", "96"},
		{"config", "set", "min-battery", "abc"},
		{"config", "set", "min-battery"},
		{"config", "set", "display-sleep", "-1"},
		{"config", "set", "display-sleep", "181"},
		{"config", "set", "display-sleep", "abc"},
		{"config", "set", "lock-on-lid-close", "true"},
		{"config", "set", "lock-on-lid-close", "1"},
		{"config", "set", "lock-on-lid-close", "ON"},
		{"config", "set", "lock-on-lid-close", "yes"},
		{"__lock-screen", "extra-arg"},
		{"unknown-cmd"},
	}

	for _, args := range invalidCases {
		code, _, stderr := runCLI(app, args...)
		if code != ExitInvalidArg {
			t.Fatalf("args %v: exit code = %d, want %d (stderr: %s)", args, code, ExitInvalidArg, stderr)
		}
	}

	// version -> exit 0
	if code, out, _ := runCLI(app, "version"); code != ExitOK || !strings.Contains(out, "lid-awake") {
		t.Fatalf("version: code=%d out=%q", code, out)
	}

	// upgrade -> exit 1 ("暂未开放")
	if code, _, stderr := runCLI(app, "upgrade"); code != ExitRuntime || !strings.Contains(stderr, "暂未开放") {
		t.Fatalf("upgrade: code=%d stderr=%q", code, stderr)
	}

	// reset -> exit 1 ("暂未开放")
	if code, _, stderr := runCLI(app, "reset"); code != ExitRuntime || !strings.Contains(stderr, "暂未开放") {
		t.Fatalf("reset: code=%d stderr=%q", code, stderr)
	}

	// config set display-sleep & lock-on-lid-close happy paths + config get verification.
	for _, tc := range []struct {
		args     []string
		wantText string
	}{
		{[]string{"config", "set", "display-sleep", "0"}, "display-sleep = 0"},
		{[]string{"config", "set", "display-sleep", "180"}, "display-sleep = 180"},
		{[]string{"config", "set", "display-sleep", "1"}, "display-sleep = 1"},
		{[]string{"config", "set", "lock-on-lid-close", "off"}, "lock-on-lid-close = off"},
		{[]string{"config", "set", "lock-on-lid-close", "on"}, "lock-on-lid-close = on"},
	} {
		code, out, stderr := runCLI(app, tc.args...)
		if code != ExitOK || !strings.Contains(out, tc.wantText) {
			t.Fatalf("args %v: code=%d out=%q stderr=%q", tc.args, code, out, stderr)
		}
	}

	code, cfgOut, stderr := runCLI(app, "config", "get")
	if code != ExitOK {
		t.Fatalf("config get: code=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{"display_sleep:", "1 分钟", "lock_on_lid_close:", "on"} {
		if !strings.Contains(cfgOut, want) {
			t.Fatalf("config get missing %q:\n%s", want, cfgOut)
		}
	}

	// Internal __lock-screen command invokes injected LockImmediateFn.
	called := false
	app.LockImmediateFn = func() error {
		called = true
		return nil
	}
	if code, _, stderr := runCLI(app, "__lock-screen"); code != ExitOK || !called {
		t.Fatalf("__lock-screen success: code=%d called=%v stderr=%q", code, called, stderr)
	}
	app.LockImmediateFn = func() error { return os.ErrPermission }
	if code, _, _ := runCLI(app, "__lock-screen"); code != ExitRuntime {
		t.Fatalf("__lock-screen failure: code=%d, want 1", code)
	}
}

func TestCLIEnableOnBatteryAndStatusJSONSchema(t *testing.T) {
	sock, pwr, prb, _ := startTestDaemon(t, core.SystemSnapshot{
		PowerSource:     core.PowerBattery,
		BatteryPercent:  68,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	app := &App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}

	// Enable with --on ac while on battery: MUST succeed (exit 0) and print guidance (spec section 3.3.1).
	code, out, stderr := runCLI(app, "enable")
	if code != ExitOK {
		t.Fatalf("enable on battery: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(out, "当前电池供电暂不生效") || !strings.Contains(out, "lid-awake enable --on battery") {
		t.Fatalf("unexpected enable-on-battery output: %q", out)
	}

	// status text should match Sample B.
	code, stText, _ := runCLI(app, "status")
	if code != ExitOK {
		t.Fatalf("status code=%d", code)
	}
	if !strings.HasPrefix(stText, "合盖后：会睡眠") || !strings.Contains(stText, "on-battery") || !strings.Contains(stText, "温度保护：不含（MVP 不提供）") {
		t.Fatalf("unexpected status text:\n%s", stText)
	}

	// Switch to AC and check status --json schema strictly.
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  87,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	code, jsonOut, _ := runCLI(app, "status", "--json")
	if code != ExitOK {
		t.Fatalf("status --json code=%d", code)
	}

	// Check exact top-level keys per spec section 3.3.5.
	var raw map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &raw); err != nil {
		t.Fatalf("invalid status JSON: %v\n%s", err, jsonOut)
	}
	wantTopKeys := []string{"schema_version", "will_sleep_on_lid_close", "effective", "desired", "actual", "guardrails"}
	if len(raw) != len(wantTopKeys) {
		t.Fatalf("unexpected top-level key count: got %v, want %v", raw, wantTopKeys)
	}
	for _, k := range wantTopKeys {
		if _, ok := raw[k]; !ok {
			t.Fatalf("missing top-level JSON key %q", k)
		}
	}

	var report core.StatusReport
	if err := json.Unmarshal([]byte(jsonOut), &report); err != nil {
		t.Fatalf("unmarshal StatusReport: %v", err)
	}
	if report.SchemaVersion != 1 || report.WillSleepOnLidClose || !report.Effective.Awake {
		t.Fatalf("unexpected StatusReport: %+v", report)
	}
	if report.Guardrails.Thermal.Supported || report.Desired.ActiveLeases == nil {
		t.Fatalf("unexpected guardrails/leases: %+v", report)
	}
	if report.Desired.DisplaySleep != 1 || !report.Desired.LockOnLidClose {
		t.Fatalf("expected desired display_sleep=1 & lock_on_lid_close=true, got %+v", report.Desired)
	}
	if report.Effective.DisplaySleep.State != core.DisplaySleepArmed || report.Effective.LockOnLidClose.State != core.LockStateArmed {
		t.Fatalf("expected effective armed display_sleep/lock states, got disp=%+v lock=%+v", report.Effective.DisplaySleep, report.Effective.LockOnLidClose)
	}
	// Verify new JSON fields are present in raw JSON output (spec section 3.3.5).
	effMap := raw["effective"].(map[string]any)
	desMap := raw["desired"].(map[string]any)
	actMap := raw["actual"].(map[string]any)
	for _, k := range []string{"display_sleep", "lock_on_lid_close"} {
		if _, ok := effMap[k]; !ok {
			t.Fatalf("effective missing key %q", k)
		}
		if _, ok := desMap[k]; !ok {
			t.Fatalf("desired missing key %q", k)
		}
	}
	for _, k := range []string{"display_sleep_minutes", "original_display_sleep", "external_display", "screen_lock_policy"} {
		if _, ok := actMap[k]; !ok {
			t.Fatalf("actual missing key %q", k)
		}
	}

	// Verify status text renders display-sleep & lock-on-lid-close lines.
	code, stACText, _ := runCLI(app, "status")
	if code != ExitOK {
		t.Fatalf("status on AC code=%d", code)
	}
	for _, want := range []string{"合盖后：不会睡眠", "外接屏：", "合盖熄屏：", "合盖锁屏：", "温度保护：不含（MVP 不提供）"} {
		if !strings.Contains(stACText, want) {
			t.Fatalf("status text missing %q:\n%s", want, stACText)
		}
	}
}

func TestCLIStatusWhenDaemonStopped(t *testing.T) {
	missingSock := filepath.Join(t.TempDir(), "nonexistent.sock")
	pwr := &stubPower{disabled: false}
	prb := &stubProbe{snap: core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  100,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	}}
	app := &App{SocketPath: missingSock, Power: pwr, Probe: prb, Clock: realClock{}}

	// Text mode returns exit 3 and daemon-stopped explanation.
	code, out, _ := runCLI(app, "status")
	if code != ExitEnvOrPerm {
		t.Fatalf("status when daemon stopped: code=%d, want 3", code)
	}
	if !strings.Contains(out, "合盖后：会睡眠") || !strings.Contains(out, "daemon-stopped") {
		t.Fatalf("unexpected offline status text:\n%s", out)
	}

	// JSON mode returns valid JSON AND exit 3 (spec section 3.3.5).
	code, jsonOut, _ := runCLI(app, "status", "--json")
	if code != ExitEnvOrPerm {
		t.Fatalf("status --json when daemon stopped: code=%d, want 3", code)
	}
	var report core.StatusReport
	if err := json.Unmarshal([]byte(jsonOut), &report); err != nil {
		t.Fatalf("offline status --json not valid JSON: %v\n%s", err, jsonOut)
	}
	if report.Actual.DaemonRunning || report.Effective.Reason == nil || *report.Effective.Reason != core.ReasonDaemonStopped {
		t.Fatalf("unexpected offline report: %+v", report)
	}

	// enable when daemon stopped -> exit 3
	code, _, stderr := runCLI(app, "enable")
	if code != ExitEnvOrPerm || !strings.Contains(stderr, "sudo lid-awake install") {
		t.Fatalf("enable when stopped: code=%d stderr=%q", code, stderr)
	}

	// run when daemon stopped -> exit 3 (must not run command)
	code, _, _ = runCLI(app, "run", "--", "echo", "should-not-run")
	if code != ExitEnvOrPerm {
		t.Fatalf("run when stopped: code=%d, want 3", code)
	}
}

func TestCLIRunForegroundExitCodesAndLeaseRelease(t *testing.T) {
	sock, pwr, prb, _ := startTestDaemon(t, core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  95,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	app := &App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}

	// Exit code 0 passthrough.
	code, out, _ := runCLI(app, "run", "--", "sh", "-c", "echo hello-run")
	if code != 0 || strings.TrimSpace(out) != "hello-run" {
		t.Fatalf("run echo: code=%d out=%q", code, out)
	}

	// Non-zero exit code passthrough (42).
	code, _, _ = runCLI(app, "run", "--", "sh", "-c", "exit 42")
	if code != 42 {
		t.Fatalf("run exit 42: got %d, want 42", code)
	}

	// Signal termination passthrough (128 + SIGKILL=9 => 137).
	code, _, _ = runCLI(app, "run", "--", "sh", "-c", "kill -9 $$")
	if code != 137 {
		t.Fatalf("run killed by SIGKILL: got %d, want 137", code)
	}

	// Nonexistent command returns exit 1 and releases lease.
	code, _, _ = runCLI(app, "run", "--", "/nonexistent-binary-lid-awake-test")
	if code != ExitRuntime {
		t.Fatalf("run nonexistent binary: got %d, want 1", code)
	}

	// Verify no leaked leases remain and SleepDisabled returned to false.
	// The daemon releases a lease asynchronously on UDS EOF, so a status read
	// immediately after run returns can still observe the lease. Poll briefly.
	var report core.StatusReport
	deadline := time.Now().Add(2 * time.Second)
	for {
		code, jsonOut, _ := runCLI(app, "status", "--json")
		if code != 0 {
			t.Fatalf("status after run: code=%d", code)
		}
		report = core.StatusReport{}
		_ = json.Unmarshal([]byte(jsonOut), &report)
		if len(report.Desired.ActiveLeases) == 0 && !report.Actual.SleepDisabled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected 0 leases and SleepDisabled=false after runs finished: %+v", report)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

type noopLaunchctl struct{}

func (noopLaunchctl) Bootout(_ context.Context, _ string) error      { return nil }
func (noopLaunchctl) Bootstrap(_ context.Context, _, _ string) error { return nil }

type stubDisplay struct {
	mu      sync.Mutex
	profile core.DisplaySleepProfile
}

func (s *stubDisplay) GetDisplaySleep(_ context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.profile.AC, nil
}
func (s *stubDisplay) GetDisplaySleepProfile(_ context.Context) (core.DisplaySleepProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.profile, nil
}
func (s *stubDisplay) SetDisplaySleepAll(_ context.Context, m int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.profile = core.DisplaySleepProfile{AC: m, Battery: m}
	return nil
}
func (s *stubDisplay) RestoreDisplaySleepProfile(_ context.Context, p core.DisplaySleepProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.profile = p
	return nil
}
func (s *stubDisplay) DisplaySleepNow(_ context.Context) error { return nil }

func TestCLIUninstallOutputMatchesActualRestoreResult(t *testing.T) {
	t.Run("with_snapshot_outputs_restored", func(t *testing.T) {
		tmp := t.TempDir()
		bootPath := filepath.Join(tmp, "db", "daemon.json")
		statePath := filepath.Join(tmp, ".lid-awake", "state.json")
		_ = os.MkdirAll(filepath.Dir(statePath), 0o700)
		_ = os.WriteFile(statePath, []byte(`{}`), 0o600)
		_ = store.SaveBootstrap(bootPath, core.BootstrapConfig{
			SchemaVersion: 1,
			StatePath:     statePath,
			OwnerUID:      501,
			OwnerGID:      20,
			OwnerHome:     tmp,
			OwnerUser:     "alice",
			OriginalDisplaySleep: &core.CapturedDisplaySleepProfile{
				AC:      10,
				Battery: 5,
			},
		})

		var stderrBuf bytes.Buffer
		app := &App{
			InstallDeps: &install.Deps{
				EUID:          func() int { return 0 },
				Power:         &stubPower{},
				Display:       &stubDisplay{profile: core.DisplaySleepProfile{AC: 1, Battery: 1}},
				Launchctl:     noopLaunchctl{},
				PlistPath:     filepath.Join(tmp, "plist"),
				SocketPath:    filepath.Join(tmp, "missing.sock"),
				BootstrapPath: bootPath,
				Stderr:        &stderrBuf,
			},
		}
		code, stdout, _ := runCLI(app, "uninstall")
		if code != ExitOK {
			t.Fatalf("uninstall exit=%d stderr=%s", code, stderrBuf.String())
		}
		if !strings.Contains(stdout, "已还原") || strings.Contains(stdout, "无快照，已跳过") {
			t.Fatalf("expected stdout to report restored, got: %q", stdout)
		}
	})

	t.Run("without_snapshot_outputs_skipped", func(t *testing.T) {
		tmp := t.TempDir()
		bootPath := filepath.Join(tmp, "db", "daemon.json")
		statePath := filepath.Join(tmp, ".lid-awake", "state.json")
		_ = os.MkdirAll(filepath.Dir(statePath), 0o700)
		_ = os.WriteFile(statePath, []byte(`{}`), 0o600)
		_ = store.SaveBootstrap(bootPath, core.BootstrapConfig{
			SchemaVersion: 1,
			StatePath:     statePath,
			OwnerUID:      501,
			OwnerGID:      20,
			OwnerHome:     tmp,
			OwnerUser:     "alice",
		})

		var stderrBuf bytes.Buffer
		app := &App{
			InstallDeps: &install.Deps{
				EUID:          func() int { return 0 },
				Power:         &stubPower{},
				Display:       &stubDisplay{},
				Launchctl:     noopLaunchctl{},
				PlistPath:     filepath.Join(tmp, "plist"),
				SocketPath:    filepath.Join(tmp, "missing.sock"),
				BootstrapPath: bootPath,
				Stderr:        &stderrBuf,
			},
		}
		code, stdout, _ := runCLI(app, "uninstall")
		if code != ExitOK {
			t.Fatalf("uninstall exit=%d stderr=%s", code, stderrBuf.String())
		}
		if !strings.Contains(stdout, "无快照，已跳过") || strings.Contains(stdout, "已还原") {
			t.Fatalf("expected stdout to report skipped without snapshot, got: %q", stdout)
		}
	})
}
