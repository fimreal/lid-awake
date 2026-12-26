package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/daemon"
	"git.epurs.com/agentteams/lid-awake/internal/install"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
	"git.epurs.com/agentteams/lid-awake/internal/store"
	"git.epurs.com/agentteams/lid-awake/internal/upgrade"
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

func TestStatusWarningsCoverOperationalRiskStates(t *testing.T) {
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
	fallback := "系统锁屏策略为关闭"
	displayErr := "pmset failed"
	reason := core.ReasonConfigDrift
	outcome := core.LockOutcomeFailed
	report := core.StatusReport{
		Effective: core.EffectiveStatus{
			Awake:         false,
			Reason:        &reason,
			DriftDetected: true,
			DisplaySleep: core.EffectiveDisplaySleep{
				State:     core.DisplaySleepError,
				LastError: &displayErr,
			},
			LockOnLidClose: core.EffectiveLockOnLidClose{
				FallbackWarning: &fallback,
				LastOutcome:     &outcome,
				LastError:       &fallback,
			},
		},
		Actual:     core.ActualStatus{OriginalDisplaySleep: nil},
		Guardrails: core.GuardrailsStatus{LowBatteryPaused: true},
		Desired:    core.DesiredStatus{ResumeBattery: 20},
	}
	report.Actual.BatteryPercent = 8

	warnings := StatusWarnings(report)
	for _, want := range []string{"显示睡眠设置操作失败", "主锁屏方式失败", "最近一次合盖锁屏失败", "SleepDisabled 漂移", "低电量护栏"} {
		found := false
		for _, warning := range warnings {
			if strings.Contains(warning, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("warnings missing %q: %v", want, warnings)
		}
	}

	jsonOut, err := FormatStatusJSON(report)
	if err != nil || strings.Contains(jsonOut, "警告：") {
		t.Fatalf("status JSON must remain pure: err=%v output=%q", err, jsonOut)
	}
}
func TestHelpEquivalenceAndMandatoryPhrases(t *testing.T) {
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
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
		"温度护栏：热压力达到 trapping 及以上",
	} {
		if !strings.Contains(out0, phrase) {
			t.Fatalf("root help missing mandatory phrase %q", phrase)
		}
	}
	if strings.Contains(out0, "不含温度保护") {
		t.Fatalf("root help must no longer declare 不含温度保护")
	}

	// Subcommand help equivalence: help <cmd> == <cmd> --help == <cmd> -h.
	for _, cmd := range []string{"enable", "disable", "run", "lease", "status", "config", "install", "uninstall", "version", "upgrade", "update"} {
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
	// `lid-awake lease` (no args) == `lid-awake lease --help`.
	cl0, outL0, _ := runCLI(app, "lease")
	_, outLH, _ := runCLI(app, "lease", "--help")
	if cl0 != 0 || outL0 != outLH {
		t.Fatalf("`lease` (no args) must match `lease --help` (code=%d)", cl0)
	}

	// enable --help must clarify --on battery means AC + battery and describe thermal guardrail.
	_, enHelp, _ := runCLI(app, "enable", "--help")
	for _, must := range []string{
		"插电和电池供电都生效",
		"--for 不传 = 一直生效直到 disable",
		"run 不能带 --for",
		"温度护栏",
	} {
		if !strings.Contains(enHelp, must) {
			t.Fatalf("enable --help missing %q", must)
		}
	}
	if strings.Contains(enHelp, "不含温度保护") {
		t.Fatalf("enable --help must no longer declare 不含温度保护")
	}

	// run --help must state run does not modify state.json, accepts lease-level flags, and rejects --for.
	_, rHelp, _ := runCLI(app, "run", "--help")
	for _, must := range []string{
		"不修改 ~/.lid-awake/state.json 中的持久策略",
		"run 不能带 --for",
		"温度护栏",
		"--detach",
		"--on <ac|battery>",
		"--display-sleep <0..180>",
		"--lock-on-lid-close <on|off>",
		"lid-awake lease list",
		"lid-awake lease stop <lease_id>",
	} {
		if !strings.Contains(rHelp, must) {
			t.Fatalf("run --help missing %q", must)
		}
	}
	if strings.Contains(rHelp, "不含温度保护") {
		t.Fatalf("run --help must no longer declare 不含温度保护")
	}
}

func TestCLIValidationAndExitCodes(t *testing.T) {
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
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
		{"run", "--for=1h", "--", "echo", "hi"},
		{"run", "--min-battery", "30", "--", "echo", "hi"},
		{"run", "--min-battery=30", "--", "echo", "hi"},
		{"run", "--duration", "1h", "--", "echo", "hi"},
		{"run", "--on-battery", "--", "echo", "hi"},
		{"run", "--allow-battery", "--", "echo", "hi"},
		{"run", "--detach", "--for", "1h", "--", "echo", "hi"},
		{"run", "--on", "invalid", "--", "echo", "hi"},
		{"run", "--on=invalid", "--", "echo", "hi"},
		{"run", "--on"},
		{"run", "--display-sleep", "-1", "--", "echo", "hi"},
		{"run", "--display-sleep=181", "--", "echo", "hi"},
		{"run", "--display-sleep", "abc", "--", "echo", "hi"},
		{"run", "--lock-on-lid-close", "true", "--", "echo", "hi"},
		{"run", "--lock-on-lid-close=1", "--", "echo", "hi"},
		{"run", "--lock-on-lid-close", "ON", "--", "echo", "hi"},
		{"run"},
		{"run", "--"},
		{"run", "echo", "missing-dashdash"},
		{"lease", "unknown"},
		{"lease", "list", "extra"},
		{"lease", "list", "--bad"},
		{"lease", "stop"},
		{"lease", "stop", "lease-1", "extra"},
		{"lease", "stop", "--bad"},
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
		{"config", "set", "thermal-guardrail", "true"},
		{"config", "set", "thermal-guardrail", "1"},
		{"config", "set", "thermal-guardrail", "ON"},
		{"config", "set", "thermal-guardrail", "OFF"},
		{"config", "set", "thermal-guardrail", "yes"},
		{"config", "set", "thermal-guardrail", "invalid"},
		{"enable", "--thermal-guardrail", "off"},
		{"run", "--thermal-guardrail", "off", "--", "echo", "hi"},
		{"__lock-screen", "extra-arg"},
		{"upgrade", "--unknown-flag"},
		{"upgrade", "v0.2.0", "extra"},
		{"upgrade", "../escape"},
		{"upgrade", "v0.2.0/evil"},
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
		{[]string{"config", "set", "thermal-guardrail", "off"}, "thermal-guardrail = off"},
		{[]string{"config", "set", "thermal-guardrail", "on"}, "thermal-guardrail = on"},
	} {
		code, out, stderr := runCLI(app, tc.args...)
		if code != ExitOK || !strings.Contains(out, tc.wantText) {
			t.Fatalf("args %v: code=%d out=%q stderr=%q", tc.args, code, out, stderr)
		}
	}

	// Unknown config key lists all valid keys including thermal-guardrail.
	if code, _, stderr := runCLI(app, "config", "set", "bogus-key", "1"); code != ExitInvalidArg || !strings.Contains(stderr, "thermal-guardrail") {
		t.Fatalf("unknown config key should exit 2 and list thermal-guardrail: code=%d stderr=%q", code, stderr)
	}

	code, cfgOut, stderr := runCLI(app, "config", "get")
	if code != ExitOK {
		t.Fatalf("config get: code=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{"display_sleep:", "1 分钟", "lock_on_lid_close:", "on", "thermal_guardrail:", "on"} {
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
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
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

	// status text should match Sample F (concise default has no parens/diagnostic code and omits normal thermal line; --verbose keeps full details).
	code, stText, _ := runCLI(app, "status")
	if code != ExitOK {
		t.Fatalf("status code=%d", code)
	}
	if !strings.HasPrefix(stText, "合盖后：会睡眠\n") || !strings.Contains(stText, "原因：当前电池供电，策略为仅接电源\n") || !strings.Contains(stText, "生效条件：仅接电源\n") || strings.Contains(stText, "温度保护：") {
		t.Fatalf("unexpected concise status text:\n%s", stText)
	}
	assertNoParens(t, "sample_f_concise", stText)
	code, stVerboseF, _ := runCLI(app, "status", "--verbose")
	if code != ExitOK || !strings.Contains(stVerboseF, "on-battery") || !strings.Contains(stVerboseF, "温度保护：已启用（当前热压力：nominal；trapping 及以上自动关闭并锁定）") {
		t.Fatalf("unexpected verbose status text:\n%s", stVerboseF)
	}

	// Switch to AC and check status --json schema strictly.
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  87,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	code, jsonOut, jsonErr := runCLI(app, "status", "--json")
	if code != ExitOK {
		t.Fatalf("status --json code=%d", code)
	}
	if jsonErr != "" {
		t.Fatalf("status --json must keep stderr empty, got %q", jsonErr)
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
	if !report.Guardrails.Thermal.Supported || report.Guardrails.Thermal.Active || report.Guardrails.Thermal.Pressure != core.ThermalNominal || report.Desired.ActiveLeases == nil {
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

	// Verify default concise status is 3 parenthesis-free lines (omitting ready display-sleep/lock, empty leases, and normal thermal),
	// while `--verbose` renders all 7 sections and `--json --verbose` matches `--json` byte-for-byte.
	code, stACText, _ := runCLI(app, "status")
	if code != ExitOK {
		t.Fatalf("status on AC code=%d", code)
	}
	wantConciseAC := "合盖后：不会睡眠\n电源：AC 供电 · 电量 87% · 盒盖：打开\n生效条件：仅接电源\n"
	if stACText != wantConciseAC {
		t.Fatalf("concise status on AC mismatch:\ngot:\n%s\nwant:\n%s", stACText, wantConciseAC)
	}
	assertNoParens(t, "status_on_ac", stACText)

	code, stVerboseText, _ := runCLI(app, "status", "--verbose")
	if code != ExitOK {
		t.Fatalf("status --verbose on AC code=%d", code)
	}
	for _, want := range []string{"合盖后：不会睡眠", "外接屏：", "生效条件：", "合盖熄屏：", "合盖锁屏：", "保活任务：无", "温度保护：已启用（当前热压力：nominal；trapping 及以上自动关闭并锁定）"} {
		if !strings.Contains(stVerboseText, want) {
			t.Fatalf("status --verbose text missing %q:\n%s", want, stVerboseText)
		}
	}

	code, jsonVerboseOut, jsonVerboseErr := runCLI(app, "status", "--json", "--verbose")
	if code != ExitOK || jsonVerboseErr != "" || jsonVerboseOut != jsonOut {
		t.Fatalf("status --json --verbose must match status --json identically: code=%d stderr=%q", code, jsonVerboseErr)
	}
}

func TestCLIDisableActiveLeaseSurfacesDisplayRestoreWarning(t *testing.T) {
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
	sockDir, err := os.MkdirTemp("", "la-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "d.sock")

	pwr := &stubPower{}
	prb := &stubProbe{snap: core.SystemSnapshot{PowerSource: core.PowerAC, BatteryPercent: 90, LidState: core.LidOpen, ThermalPressure: core.ThermalNominal}}
	display := &failingRestoreDisplay{profile: core.DisplaySleepProfile{AC: 10, Battery: 5}}
	eng := core.NewEngine(pwr, prb, realClock{}, nil, nil,
		core.WithDisplayController(display),
		core.WithDisplayOverrideStore(&testDisplayOverrideStore{active: true, pre: core.DisplaySleepProfile{AC: 10, Battery: 5}}),
	)
	if _, err := eng.Init(context.Background()); err != nil {
		t.Fatalf("engine init: %v", err)
	}
	srv := ipc.NewServer(sock, eng, nil)
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("server start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	lease, err := ipc.NewClient(sock).OpenLease(context.Background(), ipc.AcquireLeaseRequest{Command: "test lease"})
	if err != nil {
		t.Fatalf("open lease: %v", err)
	}
	defer lease.Close()

	code, _, stderr := runCLI(&App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}, "disable")
	if code != ExitOK {
		t.Fatalf("disable exit=%d stderr=%q, want 0", code, stderr)
	}
	if !strings.Contains(stderr, "显示睡眠设置操作失败") || !strings.Contains(stderr, "pmset restore failed") {
		t.Fatalf("disable must surface displaysleep restore warning, got %q", stderr)
	}
}

type failingRestoreDisplay struct {
	profile core.DisplaySleepProfile
}

func (d *failingRestoreDisplay) GetDisplaySleep(context.Context) (int, error) {
	return d.profile.AC, nil
}
func (d *failingRestoreDisplay) GetDisplaySleepProfile(context.Context) (core.DisplaySleepProfile, error) {
	return d.profile, nil
}
func (d *failingRestoreDisplay) SetDisplaySleepAll(context.Context, int) error { return nil }
func (d *failingRestoreDisplay) RestoreDisplaySleepProfile(context.Context, core.DisplaySleepProfile) error {
	return errors.New("pmset restore failed")
}
func (d *failingRestoreDisplay) DisplaySleepNow(context.Context) error { return nil }

type testDisplayOverrideStore struct {
	active bool
	pre    core.DisplaySleepProfile
}

func (s *testDisplayOverrideStore) LoadDisplayOverride() (bool, *core.DisplaySleepProfile, *core.DisplaySleepProfile, error) {
	return s.active, nil, &s.pre, nil
}
func (s *testDisplayOverrideStore) SaveDisplayOverride(active bool, pre *core.DisplaySleepProfile) error {
	s.active = active
	if pre != nil {
		s.pre = *pre
	}
	return nil
}

func TestCLIStatusWhenDaemonStopped(t *testing.T) {
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
	missingSock := filepath.Join(t.TempDir(), "nonexistent.sock")
	pwr := &stubPower{disabled: false}
	prb := &stubProbe{snap: core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  100,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	}}
	app := &App{SocketPath: missingSock, Power: pwr, Probe: prb, Clock: realClock{}}

	// Text mode returns exit 3 and concise parenthesis-free explanation; --verbose includes diagnostic code.
	code, out, _ := runCLI(app, "status")
	if code != ExitEnvOrPerm {
		t.Fatalf("status when daemon stopped: code=%d, want 3", code)
	}
	if !strings.Contains(out, "合盖后：会睡眠\n") || !strings.Contains(out, "原因：后台服务未运行\n") {
		t.Fatalf("unexpected offline concise status text:\n%s", out)
	}
	assertNoParens(t, "offline_concise", out)
	code, outVerbose, _ := runCLI(app, "status", "--verbose")
	if code != ExitEnvOrPerm || !strings.Contains(outVerbose, "daemon-stopped") {
		t.Fatalf("unexpected offline verbose status text: code=%d\n%s", code, outVerbose)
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
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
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

type noopLaunchctl struct {
	loaded      bool
	isLoadedErr error
}

func (n noopLaunchctl) IsLoaded(_ context.Context, _ string) (bool, error) {
	return n.loaded, n.isLoadedErr
}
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
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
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
		code, stdout, uninstallStderr := runCLI(app, "uninstall")
		if code != ExitOK {
			t.Fatalf("uninstall exit=%d stderr=%s", code, uninstallStderr)
		}
		if uninstallStderr != "" {
			t.Fatalf("uninstall with valid snapshot should not warn: %q", uninstallStderr)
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
		code, stdout, uninstallStderr := runCLI(app, "uninstall")
		if code != ExitOK {
			t.Fatalf("uninstall exit=%d stderr=%s", code, uninstallStderr)
		}
		if !strings.Contains(uninstallStderr, "未找到安装前 displaysleep 快照") {
			t.Fatalf("uninstall warning must be routed to stderr, got %q", uninstallStderr)
		}
		if !strings.Contains(stdout, "无快照，已跳过") || strings.Contains(stdout, "已还原") {
			t.Fatalf("expected stdout to report skipped without snapshot, got: %q", stdout)
		}
	})
}

func TestCLILeaseCommandsAndRunPolicyOverrides(t *testing.T) {
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
	sock, pwr, prb, statePath := startTestDaemon(t, core.SystemSnapshot{
		PowerSource:     core.PowerBattery,
		BatteryPercent:  80,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	app := &App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}

	// 1. Empty `lease list` (text and JSON).
	code, out, stderr := runCLI(app, "lease", "list")
	if code != ExitOK || !strings.Contains(out, "当前无活跃保活租约") {
		t.Fatalf("empty lease list: code=%d out=%q stderr=%q", code, out, stderr)
	}
	code, jsonOut, stderr := runCLI(app, "lease", "list", "--json")
	if code != ExitOK {
		t.Fatalf("empty lease list --json: code=%d stderr=%q", code, stderr)
	}
	var emptyList map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &emptyList); err != nil {
		t.Fatalf("invalid lease list JSON: %v\n%s", err, jsonOut)
	}
	if leases, ok := emptyList["leases"].([]any); !ok || len(leases) != 0 {
		t.Fatalf("expected leases:[], got %s", jsonOut)
	}

	// 2. `lease stop` nonexistent -> exit 1 with actionable message.
	code, _, stderr = runCLI(app, "lease", "stop", "lease-404")
	if code != ExitRuntime || !strings.Contains(stderr, "未找到活跃租约 lease-404") || !strings.Contains(stderr, "lid-awake lease list") {
		t.Fatalf("lease stop not_found: code=%d stderr=%q", code, stderr)
	}

	// 3. `run` accepts --on, --display-sleep, --lock-on-lid-close (both space and = forms),
	//    keeps awake on battery, and does NOT modify state.json.
	beforeState, _ := os.ReadFile(statePath)
	code, out, stderr = runCLI(app, "run", "--on", "battery", "--display-sleep=0", "--lock-on-lid-close", "off", "--", "sh", "-c", "echo policy-ok")
	if code != ExitOK || strings.TrimSpace(out) != "policy-ok" {
		t.Fatalf("run with policy overrides: code=%d out=%q stderr=%q", code, out, stderr)
	}
	afterState, _ := os.ReadFile(statePath)
	if string(beforeState) != string(afterState) {
		t.Fatalf("run with policy overrides modified state.json")
	}

	// 4. Active lease visible in `lease list`, `lease list --json`, `status`, `status --json`, then stopped via `lease stop`.
	client := ipc.NewClient(sock)
	onBatt := core.OnBattery
	dsZero := 0
	lockOff := false
	lConn, err := client.OpenLease(context.Background(), ipc.AcquireLeaseRequest{
		PID:      os.Getpid(),
		Command:  "rsync -av ./data remote:/backup",
		Detached: true,
		Policy: &core.LeasePolicy{
			On:             &onBatt,
			DisplaySleep:   &dsZero,
			LockOnLidClose: &lockOff,
		},
	})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	defer lConn.Close()
	childPID := 99999
	logPath := "/Users/alice/.lid-awake/logs/run-" + lConn.Result.LeaseID + ".log"
	_ = lConn.Update(&childPID, &logPath)

	// Text `lease list` shows overrides, log path, and stop command.
	code, listText, stderr := runCLI(app, "lease", "list")
	if code != ExitOK {
		t.Fatalf("lease list: code=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{
		lConn.Result.LeaseID,
		"[后台]",
		"--on battery, --display-sleep 0, --lock-on-lid-close off",
		logPath,
		"lid-awake lease stop " + lConn.Result.LeaseID,
	} {
		if !strings.Contains(listText, want) {
			t.Fatalf("lease list text missing %q:\n%s", want, listText)
		}
	}

	// JSON `lease list --json` schema matches spec section 3.3.8.
	code, listJSON, stderr := runCLI(app, "lease", "list", "--json")
	if code != ExitOK {
		t.Fatalf("lease list --json: code=%d stderr=%q", code, stderr)
	}
	var listRes core.LeaseListResult
	if err := json.Unmarshal([]byte(listJSON), &listRes); err != nil {
		t.Fatalf("unmarshal lease list JSON: %v\n%s", err, listJSON)
	}
	if listRes.SchemaVersion != 1 || len(listRes.Leases) != 1 || listRes.Leases[0].ID != lConn.Result.LeaseID {
		t.Fatalf("unexpected LeaseListResult: %+v", listRes)
	}
	if listRes.Leases[0].Policy.On == nil || *listRes.Leases[0].Policy.On != core.OnBattery ||
		listRes.Leases[0].Policy.DisplaySleep == nil || *listRes.Leases[0].Policy.DisplaySleep != 0 ||
		listRes.Leases[0].Policy.LockOnLidClose == nil || *listRes.Leases[0].Policy.LockOnLidClose != false {
		t.Fatalf("unexpected lease policy in JSON: %+v", listRes.Leases[0].Policy)
	}

	// `status --json` backward compatibility: exact 6 top-level keys + active_leases[].policy.
	code, stJSON, _ := runCLI(app, "status", "--json")
	if code != ExitOK {
		t.Fatalf("status --json: code=%d", code)
	}
	var rawStatus map[string]any
	if err := json.Unmarshal([]byte(stJSON), &rawStatus); err != nil {
		t.Fatalf("unmarshal status JSON: %v", err)
	}
	if len(rawStatus) != 6 {
		t.Fatalf("expected 6 top-level keys in status --json, got %d: %v", len(rawStatus), rawStatus)
	}
	desMap := rawStatus["desired"].(map[string]any)
	leasesArr := desMap["active_leases"].([]any)
	firstLease := leasesArr[0].(map[string]any)
	for _, k := range []string{"id", "pid", "child_pid", "command", "detached", "log_path", "started_at", "policy"} {
		if _, ok := firstLease[k]; !ok {
			t.Fatalf("status desired.active_leases[0] missing key %q", k)
		}
	}

	// Concise `status` shows persistent policy + 1-line active lease summary with merged power policy and no parens;
	// `status --verbose` displays policy overrides and `lid-awake lease stop <id>`.
	code, stText, _ := runCLI(app, "status")
	if code != ExitOK {
		t.Fatalf("status text: code=%d", code)
	}
	for _, want := range []string{
		"合盖后：不会睡眠\n",
		"持久策略：未开启\n",
		"保活任务：1 个 · " + lConn.Result.LeaseID + " · 允许电池供电\n",
	} {
		if !strings.Contains(stText, want) {
			t.Fatalf("concise status text missing %q:\n%s", want, stText)
		}
	}
	assertNoParens(t, "detach_concise_status", stText)

	code, stVerboseLeaseText, _ := runCLI(app, "status", "--verbose")
	if code != ExitOK {
		t.Fatalf("status --verbose text: code=%d", code)
	}
	for _, want := range []string{
		"合盖后：不会睡眠",
		"活跃租约覆盖含 --on battery",
		"策略覆盖：--on battery, --display-sleep 0, --lock-on-lid-close off",
		"lid-awake lease stop " + lConn.Result.LeaseID,
	} {
		if !strings.Contains(stVerboseLeaseText, want) {
			t.Fatalf("status --verbose text missing %q:\n%s", want, stVerboseLeaseText)
		}
	}

	// `lease stop <id>` succeeds (exit 0) and restores default sleep.
	code, stopOut, stderr := runCLI(app, "lease", "stop", lConn.Result.LeaseID)
	if code != ExitOK {
		t.Fatalf("lease stop: code=%d out=%q stderr=%q", code, stopOut, stderr)
	}
	if !strings.Contains(stopOut, "已停止保活租约 "+lConn.Result.LeaseID) || !strings.Contains(stopOut, "已恢复默认合盖睡眠") {
		t.Fatalf("unexpected lease stop output:\n%s", stopOut)
	}

	// Daemon stopped -> `lease list` and `lease stop` return exit 3.
	stoppedApp := &App{SocketPath: filepath.Join(t.TempDir(), "missing.sock")}
	if code, _, stderr := runCLI(stoppedApp, "lease", "list"); code != ExitEnvOrPerm || !strings.Contains(stderr, "sudo lid-awake install") {
		t.Fatalf("lease list when stopped: code=%d stderr=%q", code, stderr)
	}
	if code, _, stderr := runCLI(stoppedApp, "lease", "stop", "lease-1"); code != ExitEnvOrPerm || !strings.Contains(stderr, "sudo lid-awake install") {
		t.Fatalf("lease stop when stopped: code=%d stderr=%q", code, stderr)
	}
}

func TestCLILeaseStopForbiddenAndUnauthorizedExitCodes(t *testing.T) {
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
	sockDir, err := os.MkdirTemp("", "la-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "d.sock")

	pwr := &stubPower{}
	prb := &stubProbe{snap: core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  90,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	}}
	eng := core.NewEngine(pwr, prb, realClock{}, nil, nil)
	_, _ = eng.Init(context.Background())

	var mu sync.Mutex
	curCred := ipc.PeerCred{UID: 501, GID: 20, PID: 1000, Valid: true}
	setCred := func(c ipc.PeerCred) {
		mu.Lock()
		curCred = c
		mu.Unlock()
	}

	srv := ipc.NewServer(sock, eng, nil, ipc.WithPeerCredExtractor(func(_ net.Conn) (ipc.PeerCred, error) {
		mu.Lock()
		defer mu.Unlock()
		return curCred, nil
	}))
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	// UID 501 acquires a lease.
	client := ipc.NewClient(sock)
	lConn, err := client.OpenLease(context.Background(), ipc.AcquireLeaseRequest{Command: "sleep 30"})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	defer lConn.Close()

	app := &App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}

	// UID 502 tries `lease stop` -> exit 3 with forbidden actionable prompt.
	setCred(ipc.PeerCred{UID: 502, GID: 20, PID: 2000, Valid: true})
	code, _, stderr := runCLI(app, "lease", "stop", lConn.Result.LeaseID)
	if code != ExitEnvOrPerm || !strings.Contains(stderr, "不属于当前用户") || !strings.Contains(stderr, "sudo lid-awake lease stop "+lConn.Result.LeaseID) {
		t.Fatalf("forbidden lease stop: code=%d stderr=%q", code, stderr)
	}

	// Invalid LOCAL_PEERCRED -> exit 3 with unauthorized message (or connection closed).
	setCred(ipc.PeerCred{Valid: false})
	code, _, stderr = runCLI(app, "lease", "stop", lConn.Result.LeaseID)
	if code != ExitEnvOrPerm && code != ExitRuntime {
		t.Fatalf("unauthorized lease stop: unexpected code=%d stderr=%q", code, stderr)
	}
	if code == ExitEnvOrPerm && !strings.Contains(stderr, "LOCAL_PEERCRED") {
		t.Fatalf("unauthorized lease stop missing LOCAL_PEERCRED hint: %q", stderr)
	}

	// Root (UID 0) succeeds -> exit 0.
	setCred(ipc.PeerCred{UID: 0, GID: 0, PID: 1, Valid: true})
	code, out, stderr := runCLI(app, "lease", "stop", lConn.Result.LeaseID)
	if code != ExitOK || !strings.Contains(out, "已停止保活租约 "+lConn.Result.LeaseID) {
		t.Fatalf("root lease stop: code=%d out=%q stderr=%q", code, out, stderr)
	}
}

type cliMockReplacer struct {
	resolved     string
	writableErr  error
	replaceErr   error
	replaced     []byte
	replaceCalls int
}

func (m *cliMockReplacer) Resolve(p string) (string, error) {
	if m.resolved != "" {
		return m.resolved, nil
	}
	return p, nil
}
func (m *cliMockReplacer) CheckWritable(_ string) error { return m.writableErr }
func (m *cliMockReplacer) Replace(resolved string, data []byte) (upgrade.ReplaceResult, error) {
	m.replaceCalls++
	if m.replaceErr != nil {
		return upgrade.ReplaceResult{}, m.replaceErr
	}
	m.replaced = append([]byte(nil), data...)
	return upgrade.ReplaceResult{TargetPath: resolved, BackupPath: resolved + ".bak"}, nil
}

type cliMockDaemonChecker struct{ running bool }

func (c cliMockDaemonChecker) IsDaemonRunning(_ context.Context) bool { return c.running }

func makeCLITestArchive(t *testing.T, binContent []byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "./lid-awake", Mode: 0o755, Size: int64(len(binContent))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(binContent); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:])
}

func TestCLIUpgradeCommand(t *testing.T) {
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
	archiveV3, hashV3 := makeCLITestArchive(t, []byte("binary-v0.3.0"))
	archiveV2, hashV2 := makeCLITestArchive(t, []byte("binary-v0.2.0"))

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/fimreal/lid-awake/releases/latest":
			_ = json.NewEncoder(w).Encode(upgrade.Release{
				TagName: "v0.3.0",
				Assets: []upgrade.ReleaseAsset{
					{Name: "lid-awake_v0.3.0_darwin_arm64.tar.gz", BrowserDownloadURL: srv.URL + "/v3.tar.gz"},
					{Name: "SHA256SUMS", BrowserDownloadURL: srv.URL + "/v3.sums"},
				},
			})
		case "/repos/fimreal/lid-awake/releases/tags/v0.2.0":
			_ = json.NewEncoder(w).Encode(upgrade.Release{
				TagName: "v0.2.0",
				Assets: []upgrade.ReleaseAsset{
					{Name: "lid-awake_v0.2.0_darwin_arm64.tar.gz", BrowserDownloadURL: srv.URL + "/v2.tar.gz"},
					{Name: "SHA256SUMS", BrowserDownloadURL: srv.URL + "/v2.sums"},
				},
			})
		case "/repos/fimreal/lid-awake/releases/tags/v0.9.9-badhash":
			_ = json.NewEncoder(w).Encode(upgrade.Release{
				TagName: "v0.9.9-badhash",
				Assets: []upgrade.ReleaseAsset{
					{Name: "lid-awake_v0.9.9-badhash_darwin_arm64.tar.gz", BrowserDownloadURL: srv.URL + "/v3.tar.gz"},
					{Name: "SHA256SUMS", BrowserDownloadURL: srv.URL + "/bad.sums"},
				},
			})
		case "/repos/fimreal/lid-awake/releases/tags/v0.9.9-noasset":
			_ = json.NewEncoder(w).Encode(upgrade.Release{TagName: "v0.9.9-noasset"})
		case "/repos/fimreal/lid-awake/releases/tags/v0.9.9-missing":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		case "/v3.tar.gz":
			_, _ = w.Write(archiveV3)
		case "/v3.sums":
			_, _ = w.Write([]byte(hashV3 + "  lid-awake_v0.3.0_darwin_arm64.tar.gz\n"))
		case "/v2.tar.gz":
			_, _ = w.Write(archiveV2)
		case "/v2.sums":
			_, _ = w.Write([]byte(hashV2 + "  lid-awake_v0.2.0_darwin_arm64.tar.gz\n"))
		case "/bad.sums":
			_, _ = w.Write([]byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa  lid-awake_v0.9.9-badhash_darwin_arm64.tar.gz\n"))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	newDeps := func(curVer string, rep *cliMockReplacer, daemonRunning bool) *UpgradeDeps {
		return &UpgradeDeps{
			Source:         &upgrade.GitHubReleaseSource{BaseURL: srv.URL, HTTPClient: srv.Client()},
			Downloader:     &upgrade.HTTPAssetDownloader{HTTPClient: srv.Client()},
			Replacer:       rep,
			Daemon:         cliMockDaemonChecker{running: daemonRunning},
			CurrentVersion: curVer,
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		}
	}

	// 1. Upgrade to latest with running daemon prints backup, Gatekeeper, and daemon restart hints.
	rep := &cliMockReplacer{resolved: "/usr/local/bin/lid-awake"}
	app := &App{UpgradeDeps: newDeps("v0.2.0", rep, true)}
	code, out, stderr := runCLI(app, "upgrade")
	if code != ExitOK {
		t.Fatalf("upgrade latest: code=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{
		"已完成升级：v0.2.0 -> v0.3.0",
		"SHA256 校验：通过",
		"/usr/local/bin/lid-awake.bak",
		"~/.lid-awake 配置与状态未修改",
		"检测到后台服务正在运行",
		"sudo lid-awake install",
		"xattr -d com.apple.quarantine /usr/local/bin/lid-awake",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("upgrade output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "sudo launchctl kickstart") {
		t.Fatalf("upgrade output must not recommend launchctl kickstart instead of sudo lid-awake install:\n%s", out)
	}
	if !strings.Contains(stderr, "Gatekeeper") {
		t.Fatalf("upgrade Gatekeeper advisory must be routed to stderr: %q", stderr)
	}
	if !strings.Contains(out, "已完成升级：v0.2.0 -> v0.3.0") || !strings.Contains(stderr, "macOS Gatekeeper") {
		t.Fatalf("upgrade must route success to stdout and Gatekeeper warning to stderr: out=%q stderr=%q", out, stderr)
	}

	// 2. `update` alias works identically for downgrade/rollback to explicit tag.
	repDown := &cliMockReplacer{resolved: "/usr/local/bin/lid-awake"}
	appDown := &App{UpgradeDeps: newDeps("v0.3.0", repDown, false)}
	code, out, stderr = runCLI(appDown, "update", "v0.2.0")
	if code != ExitOK || !strings.Contains(out, "已完成降级：v0.3.0 -> v0.2.0") || strings.Contains(out, "检测到后台服务正在运行") {
		t.Fatalf("update downgrade: code=%d out=%q stderr=%q", code, out, stderr)
	}

	// 3. Already up-to-date -> exit 0 without replacing.
	repSame := &cliMockReplacer{resolved: "/usr/local/bin/lid-awake"}
	appSame := &App{UpgradeDeps: newDeps("v0.3.0", repSame, false)}
	code, out, _ = runCLI(appSame, "upgrade")
	if code != ExitOK || !strings.Contains(out, "已是最新版本") || len(repSame.replaced) != 0 {
		t.Fatalf("up-to-date: code=%d out=%q replaced=%d", code, out, len(repSame.replaced))
	}

	// 4. Ahead of latest without tag -> exit 0 without downgrade.
	repAhead := &cliMockReplacer{resolved: "/usr/local/bin/lid-awake"}
	appAhead := &App{UpgradeDeps: newDeps("v0.5.0", repAhead, false)}
	code, out, _ = runCLI(appAhead, "upgrade")
	if code != ExitOK || !strings.Contains(out, "已高于最新 Release") || len(repAhead.replaced) != 0 {
		t.Fatalf("ahead-of-latest: code=%d out=%q", code, out)
	}

	// 5. SHA256 mismatch -> exit 1, binary untouched.
	repBad := &cliMockReplacer{resolved: "/usr/local/bin/lid-awake"}
	appBad := &App{UpgradeDeps: newDeps("v0.2.0", repBad, false)}
	code, _, stderr = runCLI(appBad, "upgrade", "v0.9.9-badhash")
	if code != ExitRuntime || !strings.Contains(stderr, "校验失败") || len(repBad.replaced) != 0 {
		t.Fatalf("checksum mismatch: code=%d stderr=%q", code, stderr)
	}

	// 6. Missing asset -> exit 1.
	code, _, stderr = runCLI(&App{UpgradeDeps: newDeps("v0.2.0", &cliMockReplacer{resolved: "/usr/local/bin/lid-awake"}, false)}, "upgrade", "v0.9.9-noasset")
	if code != ExitRuntime || !strings.Contains(stderr, "缺少适配产物") {
		t.Fatalf("missing asset: code=%d stderr=%q", code, stderr)
	}

	// 7. 404 tag not found -> exit 1.
	code, _, stderr = runCLI(&App{UpgradeDeps: newDeps("v0.2.0", &cliMockReplacer{resolved: "/usr/local/bin/lid-awake"}, false)}, "upgrade", "v0.9.9-missing")
	if code != ExitRuntime || !strings.Contains(stderr, "404") {
		t.Fatalf("not found: code=%d stderr=%q", code, stderr)
	}

	// 8. Homebrew installation -> exit 3 with `brew upgrade lid-awake` for both `upgrade` and `update` aliases, with zero overwrite.
	for _, brewPath := range []string{
		"/opt/homebrew/Cellar/lid-awake/0.1.3/bin/lid-awake",
		"/opt/homebrew/opt/lid-awake/bin/lid-awake",
		"/usr/local/Cellar/lid-awake/0.1.3/bin/lid-awake",
	} {
		for _, subcmd := range []string{"upgrade", "update"} {
			repBrew := &cliMockReplacer{resolved: brewPath}
			code, _, stderr = runCLI(&App{UpgradeDeps: newDeps("v0.2.0", repBrew, false)}, subcmd)
			if code != ExitEnvOrPerm || !strings.Contains(stderr, "brew upgrade lid-awake") {
				t.Fatalf("homebrew %s (%s): code=%d stderr=%q", subcmd, brewPath, code, stderr)
			}
			if repBrew.replaceCalls != 0 || repBrew.replaced != nil {
				t.Fatalf("homebrew %s (%s) must not overwrite binary: replaceCalls=%d", subcmd, brewPath, repBrew.replaceCalls)
			}
		}
	}

	// 9. Permission denied -> exit 3 with `sudo lid-awake upgrade`.
	repPerm := &cliMockReplacer{
		resolved:    "/usr/local/bin/lid-awake",
		writableErr: &upgrade.Error{Kind: upgrade.ErrPermission, Path: "/usr/local/bin"},
	}
	code, _, stderr = runCLI(&App{UpgradeDeps: newDeps("v0.3.0", repPerm, false)}, "upgrade", "v0.2.0")
	if code != ExitEnvOrPerm || !strings.Contains(stderr, "sudo lid-awake upgrade v0.2.0") {
		t.Fatalf("permission denied: code=%d stderr=%q", code, stderr)
	}

	// 10. Unsupported platform -> exit 3.
	depsLinux := newDeps("v0.2.0", &cliMockReplacer{resolved: "/usr/local/bin/lid-awake"}, false)
	depsLinux.GOOS = "linux"
	depsLinux.GOARCH = "amd64"
	code, _, stderr = runCLI(&App{UpgradeDeps: depsLinux}, "upgrade")
	if code != ExitEnvOrPerm || !strings.Contains(stderr, "暂不支持自更新") {
		t.Fatalf("unsupported platform: code=%d stderr=%q", code, stderr)
	}
}

func TestCLIThermalGuardrailEndToEndAndJSONPurity(t *testing.T) {
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
	sock, pwr, prb, _ := startTestDaemon(t, core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  92,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	app := &App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}

	// 1. Enable at nominal -> succeeds, active, and prints default trapping guardrail hint.
	code, out, stderr := runCLI(app, "enable")
	if code != ExitOK || !strings.Contains(out, "已开启合盖防睡") || !strings.Contains(out, "trapping") || !strings.Contains(out, "lid-awake config set thermal-guardrail off") || stderr != "" {
		t.Fatalf("enable at nominal: code=%d out=%q stderr=%q", code, out, stderr)
	}

	// 1b. Heavy under default on mode -> NO warning, NO lock, stays awake!
	// Concise default omits normal thermal line; --verbose shows heavy pressure.
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  92,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalHeavy,
	})
	code, stTxt, stErr := runCLI(app, "status")
	if code != ExitOK || !strings.HasPrefix(stTxt, "合盖后：不会睡眠\n") || strings.Contains(stTxt, "温度保护：") || stErr != "" {
		t.Fatalf("concise status at heavy (on): code=%d out=%q stderr=%q", code, stTxt, stErr)
	}
	code, stVerboseHeavy, stVerboseHeavyErr := runCLI(app, "status", "--verbose")
	if code != ExitOK || !strings.HasPrefix(stVerboseHeavy, "合盖后：不会睡眠") || !strings.Contains(stVerboseHeavy, "温度保护：已启用（当前热压力：heavy；trapping 及以上自动关闭并锁定）") || stVerboseHeavyErr != "" {
		t.Fatalf("status --verbose at heavy (on): code=%d out=%q stderr=%q", code, stVerboseHeavy, stVerboseHeavyErr)
	}

	// 2. Thermal pressure degrades to unknown -> fail-safe pass, concise text shows degraded thermal line & warns on stderr, --json keeps stderr empty!
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  92,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalUnknown,
	})
	code, stTxt, stErr = runCLI(app, "status")
	if code != ExitOK || !strings.HasPrefix(stTxt, "合盖后：不会睡眠\n") || !strings.Contains(stTxt, "温度保护：热压力读取失败，已安全降级") || !strings.Contains(stErr, "降级为 unknown") {
		t.Fatalf("status text at unknown: code=%d out=%q stderr=%q", code, stTxt, stErr)
	}
	assertNoParens(t, "status_thermal_unknown", stTxt)
	code, jsonOut, jsonErr := runCLI(app, "status", "--json")
	if code != ExitOK || jsonErr != "" {
		t.Fatalf("status --json at unknown must exit 0 with empty stderr: code=%d stderr=%q", code, jsonErr)
	}
	var rep core.StatusReport
	if err := json.Unmarshal([]byte(jsonOut), &rep); err != nil {
		t.Fatalf("unmarshal status JSON: %v", err)
	}
	if !rep.Guardrails.Thermal.Supported || !rep.Guardrails.Thermal.Enabled || rep.Guardrails.Thermal.Active || rep.Actual.ThermalPressure != core.ThermalUnknown || rep.Guardrails.Thermal.Pressure != core.ThermalUnknown {
		t.Fatalf("unexpected thermal JSON at unknown: %+v", rep)
	}

	// 3. Thermal pressure hits trapping -> triggers & locks, disables keep-awake.
	// Concise default has no parens/diagnostic code/raw pressure; --verbose keeps full details; stderr keeps warning.
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  92,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalTrapping,
	})
	code, stTxt, stErr = runCLI(app, "status")
	if code != ExitOK || !strings.HasPrefix(stTxt, "合盖后：会睡眠\n") || !strings.Contains(stTxt, "原因：热压力过高，已触发温度保护并锁定关闭\n") || !strings.Contains(stTxt, "温度保护：已触发并锁定\n") || !strings.Contains(stErr, "温度护栏已触发并锁定") {
		t.Fatalf("status text at trapping: code=%d out=%q stderr=%q", code, stTxt, stErr)
	}
	assertNoParens(t, "status_trapping_concise", stTxt)
	code, stVerboseTrapOn, stVerboseTrapOnErr := runCLI(app, "status", "--verbose")
	if code != ExitOK || !strings.Contains(stVerboseTrapOn, "（thermal）") || !strings.Contains(stVerboseTrapOn, "温度保护：已触发并锁定（当前热压力：trapping") || !strings.Contains(stVerboseTrapOnErr, "温度护栏已触发并锁定") {
		t.Fatalf("status --verbose at trapping: code=%d out=%q stderr=%q", code, stVerboseTrapOn, stVerboseTrapOnErr)
	}

	// status --json at trapping MUST have empty stderr and exact 6 top-level keys!
	code, jsonOut, jsonErr = runCLI(app, "status", "--json")
	if code != ExitOK || jsonErr != "" {
		t.Fatalf("status --json at trapping must keep stderr empty: code=%d stderr=%q", code, jsonErr)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &raw); err != nil || len(raw) != 6 {
		t.Fatalf("status --json top-level contract broken: err=%v keys=%v", err, raw)
	}
	if err := json.Unmarshal([]byte(jsonOut), &rep); err != nil {
		t.Fatalf("unmarshal trapping JSON: %v", err)
	}
	if !rep.WillSleepOnLidClose || rep.Effective.Awake || rep.Effective.Reason == nil || *rep.Effective.Reason != core.ReasonThermal || !rep.Guardrails.Thermal.Supported || !rep.Guardrails.Thermal.Enabled || !rep.Guardrails.Thermal.Active || rep.Guardrails.Thermal.Pressure != core.ThermalTrapping {
		t.Fatalf("unexpected trapping StatusReport: %+v", rep)
	}

	// 4. Enable while STILL trapping -> returns exit 0, prints thermal warning and stays locked.
	code, out, stderr = runCLI(app, "enable")
	if code != ExitOK || !strings.Contains(out, "当前热压力过高（trapping）") || !strings.Contains(stderr, "温度护栏已触发并锁定") {
		t.Fatalf("enable while trapping: code=%d out=%q stderr=%q", code, out, stderr)
	}

	// 5. Cool down to nominal -> stays locked (no auto-recovery!), status --json stderr stays empty.
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  92,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	code, jsonOut, jsonErr = runCLI(app, "status", "--json")
	if code != ExitOK || jsonErr != "" {
		t.Fatalf("status --json cooled: code=%d stderr=%q", code, jsonErr)
	}
	if err := json.Unmarshal([]byte(jsonOut), &rep); err != nil {
		t.Fatalf("unmarshal cooled JSON: %v", err)
	}
	if !rep.WillSleepOnLidClose || rep.Effective.Awake || !rep.Guardrails.Thermal.Active || rep.Guardrails.Thermal.Pressure != core.ThermalNominal || rep.Effective.Reason == nil || *rep.Effective.Reason != core.ReasonThermal {
		t.Fatalf("cooled status must stay locked: %+v", rep)
	}

	// 6. run while thermally locked prints warning to stderr and still runs command.
	code, runOut, runErr := runCLI(app, "run", "--", "/bin/sh", "-c", "echo ok")
	if code != ExitOK || strings.TrimSpace(runOut) != "ok" || !strings.Contains(runErr, "已触发温度护栏并锁定关闭（thermal）") {
		t.Fatalf("run while locked: code=%d out=%q stderr=%q", code, runOut, runErr)
	}

	// 7. Explicit enable after cooldown unlocks and restores keep-awake.
	code, out, stderr = runCLI(app, "enable")
	if code != ExitOK || !strings.Contains(out, "已开启合盖防睡") || stderr != "" {
		t.Fatalf("enable after cooldown: code=%d out=%q stderr=%q", code, out, stderr)
	}

	// 8. Offline status (daemon-stopped) reports supported=true, probed pressure, exit 3, pure JSON stderr.
	offlineApp := &App{
		SocketPath: filepath.Join(t.TempDir(), "missing.sock"),
		Power:      &stubPower{},
		Probe: &stubProbe{snap: core.SystemSnapshot{
			PowerSource:     core.PowerAC,
			BatteryPercent:  100,
			LidState:        core.LidOpen,
			ThermalPressure: core.ThermalModerate,
		}},
		Clock: realClock{},
	}
	code, offJSON, offErr := runCLI(offlineApp, "status", "--json")
	if code != ExitEnvOrPerm || offErr != "" {
		t.Fatalf("offline status --json: code=%d stderr=%q", code, offErr)
	}
	var offRep core.StatusReport
	if err := json.Unmarshal([]byte(offJSON), &offRep); err != nil {
		t.Fatalf("unmarshal offline JSON: %v", err)
	}
	if !offRep.Guardrails.Thermal.Supported || offRep.Guardrails.Thermal.Active || offRep.Actual.ThermalPressure != core.ThermalModerate || offRep.Guardrails.Thermal.Pressure != core.ThermalModerate {
		t.Fatalf("unexpected offline thermal state: %+v", offRep)
	}
	// Offline concise status omits normal thermal pressure line and diagnostic code parens; --verbose displays both.
	code, offText, _ := runCLI(offlineApp, "status")
	if code != ExitEnvOrPerm || !strings.Contains(offText, "原因：后台服务未运行\n") || strings.Contains(offText, "温度保护：") {
		t.Fatalf("unexpected offline concise status text: code=%d\n%s", code, offText)
	}
	assertNoParens(t, "offline_moderate_concise", offText)
	code, offVerboseText, _ := runCLI(offlineApp, "status", "--verbose")
	if code != ExitEnvOrPerm || !strings.Contains(offVerboseText, "daemon-stopped") || !strings.Contains(offVerboseText, "温度保护：已启用（后台服务未运行；当前热压力：moderate）") {
		t.Fatalf("unexpected offline verbose status text: code=%d\n%s", code, offVerboseText)
	}
	// Offline status with unknown or trapping thermal pressure surfaces the thermal line even without --verbose.
	offlineUnknownApp := &App{
		SocketPath: filepath.Join(t.TempDir(), "missing.sock"),
		Power:      &stubPower{},
		Probe: &stubProbe{snap: core.SystemSnapshot{
			PowerSource:     core.PowerAC,
			BatteryPercent:  100,
			LidState:        core.LidOpen,
			ThermalPressure: core.ThermalUnknown,
		}},
		Clock: realClock{},
	}
	code, offUnknownText, _ := runCLI(offlineUnknownApp, "status")
	if code != ExitEnvOrPerm || !strings.Contains(offUnknownText, "温度保护：热压力读取失败，已安全降级") {
		t.Fatalf("offline status with unknown thermal must show concise degraded thermal line: code=%d\n%s", code, offUnknownText)
	}
}

func TestCLIInstallSuccessMessageMatchesPersistedEnabledState(t *testing.T) {
	newInstallApp := func(t *testing.T, adminHome string) *App {
		t.Helper()
		tmp := t.TempDir()
		srcBin := filepath.Join(tmp, "opt", "homebrew", "bin", "lid-awake")
		if err := os.MkdirAll(filepath.Dir(srcBin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(srcBin, []byte("fake-bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		daemonRoot := filepath.Join(tmp, "root-managed")
		if err := os.MkdirAll(daemonRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		var stderrBuf bytes.Buffer
		return &App{
			InstallDeps: &install.Deps{
				GOOS:             "darwin",
				GOARCH:           "arm64",
				EUID:             func() int { return 0 },
				Power:            &stubPower{},
				Display:          &stubDisplay{profile: core.DisplaySleepProfile{AC: 10, Battery: 5}},
				Launchctl:        noopLaunchctl{},
				PlistPath:        filepath.Join(tmp, "LaunchDaemons", "com.lid-awake.daemon.plist"),
				DaemonBinaryPath: filepath.Join(daemonRoot, "Application Support", "lid-awake", "lid-awake"),
				DaemonDirRoot:    daemonRoot,
				SocketPath:       filepath.Join(tmp, "lid-awake.sock"),
				BootstrapPath:    filepath.Join(tmp, "db", "daemon.json"),
				LogPath:          "/var/log/lid-awake.log",
				BinaryPath:       func() (string, error) { return srcBin, nil },
				ResolveAdmin: func() (install.AdminUser, error) {
					return install.AdminUser{Username: "alice", UID: 501, GID: 20, HomeDir: adminHome}, nil
				},
				PingDaemon:   func(_ context.Context) error { return nil },
				Chown:        func(_ string, _, _ int) error { return nil },
				StatOwner:    func(os.FileInfo) (int, int, bool) { return 0, 0, true },
				Sleep:        func(_ context.Context, _ time.Duration) error { return nil },
				Stderr:       &stderrBuf,
				ReadyTimeout: time.Second,
				PollInterval: 10 * time.Millisecond,
			},
		}
	}

	for _, lang := range SupportedLanguages {
		t.Run(string(lang), func(t *testing.T) {
			t.Setenv("LID_AWAKE_LANG", string(lang))
			m := catalogFor(lang)

			t.Run("enabled_true_preserves_policy_message", func(t *testing.T) {
				adminHome := filepath.Join(t.TempDir(), "Users", "alice")
				if err := os.MkdirAll(adminHome, 0o755); err != nil {
					t.Fatal(err)
				}
				statePath := filepath.Join(adminHome, store.StateDirName, store.StateFileName)
				st := core.DefaultState(time.Now().UTC())
				st.Enabled = true
				if err := store.NewFileStateStore(statePath, -1, -1).Save(st); err != nil {
					t.Fatalf("save state: %v", err)
				}

				code, stdout, stderr := runCLI(newInstallApp(t, adminHome), "install")
				if code != ExitOK || stderr != "" {
					t.Fatalf("[%s] install exit=%d stderr=%q", lang, code, stderr)
				}
				if !strings.Contains(stdout, m.MsgInstallSuccessEnabledLine2) {
					t.Fatalf("[%s] expected enabled success line %q in stdout:\n%s", lang, m.MsgInstallSuccessEnabledLine2, stdout)
				}
				if strings.Contains(stdout, m.MsgInstallSuccessLine2) || strings.Contains(stdout, "enabled=false") {
					t.Fatalf("[%s] must not print disabled-by-default line when enabled=true:\n%s", lang, stdout)
				}
			})

			t.Run("enabled_false_prints_default_disabled_message", func(t *testing.T) {
				adminHome := filepath.Join(t.TempDir(), "Users", "alice")
				if err := os.MkdirAll(adminHome, 0o755); err != nil {
					t.Fatal(err)
				}
				statePath := filepath.Join(adminHome, store.StateDirName, store.StateFileName)
				st := core.DefaultState(time.Now().UTC())
				st.Enabled = false
				if err := store.NewFileStateStore(statePath, -1, -1).Save(st); err != nil {
					t.Fatalf("save state: %v", err)
				}

				code, stdout, stderr := runCLI(newInstallApp(t, adminHome), "install")
				if code != ExitOK || stderr != "" {
					t.Fatalf("[%s] install exit=%d stderr=%q", lang, code, stderr)
				}
				if !strings.Contains(stdout, m.MsgInstallSuccessLine2) {
					t.Fatalf("[%s] expected disabled success line %q in stdout:\n%s", lang, m.MsgInstallSuccessLine2, stdout)
				}
				if strings.Contains(stdout, m.MsgInstallSuccessEnabledLine2) || strings.Contains(stdout, "enabled=true") {
					t.Fatalf("[%s] must not print enabled line when enabled=false:\n%s", lang, stdout)
				}
			})

			t.Run("missing_state_falls_back_to_disabled_message", func(t *testing.T) {
				adminHome := filepath.Join(t.TempDir(), "Users", "alice")
				if err := os.MkdirAll(adminHome, 0o755); err != nil {
					t.Fatal(err)
				}

				code, stdout, stderr := runCLI(newInstallApp(t, adminHome), "install")
				if code != ExitOK || stderr != "" {
					t.Fatalf("[%s] install exit=%d stderr=%q", lang, code, stderr)
				}
				if !strings.Contains(stdout, m.MsgInstallSuccessLine2) {
					t.Fatalf("[%s] expected fallback disabled line %q in stdout:\n%s", lang, m.MsgInstallSuccessLine2, stdout)
				}
			})

			t.Run("corrupt_state_falls_back_without_quarantine", func(t *testing.T) {
				adminHome := filepath.Join(t.TempDir(), "Users", "alice")
				statePath := filepath.Join(adminHome, store.StateDirName, store.StateFileName)
				if err := os.MkdirAll(filepath.Dir(statePath), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(statePath, []byte("{corrupt json"), 0o600); err != nil {
					t.Fatal(err)
				}

				code, stdout, stderr := runCLI(newInstallApp(t, adminHome), "install")
				if code != ExitOK || stderr != "" {
					t.Fatalf("[%s] install exit=%d stderr=%q", lang, code, stderr)
				}
				if !strings.Contains(stdout, m.MsgInstallSuccessLine2) {
					t.Fatalf("[%s] expected fallback disabled line %q in stdout:\n%s", lang, m.MsgInstallSuccessLine2, stdout)
				}
				if _, err := os.Stat(statePath); err != nil {
					t.Fatalf("[%s] corrupt state.json must not be renamed/removed by cmdInstall: %v", lang, err)
				}
			})
		})
	}
}

func TestCLIThermalGuardrailOffEndToEndAndJSONPurity(t *testing.T) {
	t.Setenv("LID_AWAKE_LANG", "zh-Hans")
	sock, pwr, prb, _ := startTestDaemon(t, core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  95,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalNominal,
	})
	app := &App{SocketPath: sock, Power: pwr, Probe: prb, Clock: realClock{}}

	// 1. Set thermal-guardrail off & enable -> enable hints that thermal guardrail is off.
	if code, out, stderr := runCLI(app, "config", "set", "thermal-guardrail", "off"); code != ExitOK || !strings.Contains(out, "thermal-guardrail = off") || stderr != "" {
		t.Fatalf("config set thermal-guardrail off: code=%d out=%q stderr=%q", code, out, stderr)
	}
	if code, out, stderr := runCLI(app, "enable"); code != ExitOK || !strings.Contains(out, "已开启合盖防睡") || !strings.Contains(out, "thermal-guardrail=off") || stderr != "" {
		t.Fatalf("enable: code=%d out=%q stderr=%q", code, out, stderr)
	}

	// 2. Normal pressure with guardrail off -> concise default is 3 parenthesis-free lines, --verbose includes all 7 lines, no stderr warning.
	code, stTxt, stErr := runCLI(app, "status")
	if code != ExitOK || stErr != "" {
		t.Fatalf("status off+nominal: code=%d out=%q stderr=%q", code, stTxt, stErr)
	}
	wantOffNominal := "合盖后：不会睡眠\n电源：AC 供电 · 电量 95% · 盒盖：打开\n生效条件：仅接电源\n"
	if stTxt != wantOffNominal {
		t.Fatalf("concise status off+nominal mismatch:\ngot:\n%s\nwant:\n%s", stTxt, wantOffNominal)
	}
	assertNoParens(t, "status_off_nominal", stTxt)
	code, stVerboseTxt, stVerboseErr := runCLI(app, "status", "--verbose")
	if code != ExitOK || !strings.HasPrefix(stVerboseTxt, "合盖后：不会睡眠") || !strings.Contains(stVerboseTxt, "温度保护：已关闭（当前热压力：nominal；护栏已关闭") || !strings.Contains(stVerboseTxt, "合盖熄屏：") || !strings.Contains(stVerboseTxt, "合盖锁屏：") || !strings.Contains(stVerboseTxt, "保活任务：无") || stVerboseErr != "" {
		t.Fatalf("status --verbose off+nominal: code=%d out=%q stderr=%q", code, stVerboseTxt, stVerboseErr)
	}

	// 3. Trapping pressure with guardrail off -> still keeps awake, concise shows 1-line high pressure without raw value/parens, NO stderr warning, --json stays pure.
	prb.set(core.SystemSnapshot{
		PowerSource:     core.PowerAC,
		BatteryPercent:  95,
		LidState:        core.LidOpen,
		ThermalPressure: core.ThermalTrapping,
	})
	code, stTxt, stErr = runCLI(app, "status")
	if code != ExitOK || !strings.HasPrefix(stTxt, "合盖后：不会睡眠\n") || !strings.Contains(stTxt, "温度保护：已关闭 · 当前热压力过高\n") || stErr != "" {
		t.Fatalf("status off+trapping: code=%d out=%q stderr=%q", code, stTxt, stErr)
	}
	assertNoParens(t, "status_off_trapping", stTxt)
	code, stVerboseTrap, stVerboseTrapErr := runCLI(app, "status", "--verbose")
	if code != ExitOK || !strings.Contains(stVerboseTrap, "温度保护：已关闭（当前热压力：trapping；护栏已关闭，不告警不阻断）") || stVerboseTrapErr != "" {
		t.Fatalf("status --verbose off+trapping: code=%d out=%q stderr=%q", code, stVerboseTrap, stVerboseTrapErr)
	}
	code, jsonOut, jsonErr := runCLI(app, "status", "--json")
	if code != ExitOK || jsonErr != "" {
		t.Fatalf("status --json off+trapping: code=%d stderr=%q", code, jsonErr)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &raw); err != nil || len(raw) != 6 {
		t.Fatalf("status --json top-level contract broken: err=%v keys=%v", err, raw)
	}
	var rep core.StatusReport
	if err := json.Unmarshal([]byte(jsonOut), &rep); err != nil {
		t.Fatalf("unmarshal off+trapping JSON: %v", err)
	}
	if rep.WillSleepOnLidClose || !rep.Effective.Awake || rep.Effective.Reason != nil || !rep.Desired.Enabled || rep.Desired.ThermalGuardrail != core.ThermalGuardrailOff || !rep.Guardrails.Thermal.Supported || rep.Guardrails.Thermal.Enabled || rep.Guardrails.Thermal.Active || rep.Guardrails.Thermal.Pressure != core.ThermalTrapping {
		t.Fatalf("unexpected off+trapping StatusReport: %+v", rep)
	}

	// 4. Switching back to on while trapping immediately triggers lock & disables keep-awake.
	if code, _, _ := runCLI(app, "config", "set", "thermal-guardrail", "on"); code != ExitOK {
		t.Fatalf("config set thermal-guardrail on: code=%d", code)
	}
	code, jsonOut, jsonErr = runCLI(app, "status", "--json")
	if code != ExitOK || jsonErr != "" {
		t.Fatalf("status --json after on: code=%d stderr=%q", code, jsonErr)
	}
	if err := json.Unmarshal([]byte(jsonOut), &rep); err != nil {
		t.Fatalf("unmarshal after on: %v", err)
	}
	if !rep.WillSleepOnLidClose || rep.Effective.Awake || !rep.Guardrails.Thermal.Enabled || !rep.Guardrails.Thermal.Active || rep.Desired.Enabled {
		t.Fatalf("expected locked & disabled after switching to on at trapping: %+v", rep)
	}

	// 5. Switching on -> off clears lock without auto-enabling.
	if code, _, _ := runCLI(app, "config", "set", "thermal-guardrail", "off"); code != ExitOK {
		t.Fatalf("config set thermal-guardrail off: code=%d", code)
	}
	code, jsonOut, jsonErr = runCLI(app, "status", "--json")
	if code != ExitOK || jsonErr != "" {
		t.Fatalf("status --json after on->off: code=%d stderr=%q", code, jsonErr)
	}
	if err := json.Unmarshal([]byte(jsonOut), &rep); err != nil {
		t.Fatalf("unmarshal after on->off: %v", err)
	}
	if rep.Guardrails.Thermal.Active || rep.Desired.Enabled || rep.Effective.Awake {
		t.Fatalf("expected lock cleared without auto-enable after on->off: %+v", rep)
	}
}

func TestCLIInstallIdempotentAndFromBrew(t *testing.T) {
	t.Run("unknown_flag_exits_2", func(t *testing.T) {
		t.Setenv("LID_AWAKE_LANG", "en")
		code, stdout, stderr := runCLI(&App{}, "install", "--unknown-flag")
		if code != ExitInvalidArg || stdout != "" || !strings.Contains(stderr, "--unknown-flag") {
			t.Fatalf("got code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("all_languages_and_privacy_boundary", func(t *testing.T) {
		secretToken := "ghp_SECRET_SHOULD_NEVER_LEAK_12345"
		secretSudoUser := "secret-sudo-user-marker"
		t.Setenv("GITHUB_TOKEN", secretToken)
		t.Setenv("SUDO_USER", secretSudoUser)

		for _, lang := range SupportedLanguages {
			t.Run(string(lang), func(t *testing.T) {
				t.Setenv("LID_AWAKE_LANG", string(lang))

				// P0: --from-brew skipped via HOMEBREW_LID_AWAKE_SKIP_INSTALL=1
				appSkip := &App{
					InstallDeps: &install.Deps{
						GOOS:   "darwin",
						GOARCH: "arm64",
						Getenv: func(k string) string {
							if k == install.EnvHomebrewSkipInstall {
								return "1"
							}
							return ""
						},
					},
				}
				code, out, errOut := runCLI(appSkip, "install", "--from-brew")
				if code != ExitOK || errOut != "" || strings.TrimSpace(out) == "" {
					t.Fatalf("[%s] P0 skip: code=%d out=%q err=%q", lang, code, out, errOut)
				}
				if strings.Contains(out+errOut, secretToken) || strings.Contains(out+errOut, secretSudoUser) || strings.Contains(out+errOut, "HOMEBREW_LID_AWAKE_SKIP_INSTALL") {
					t.Fatalf("[%s] P0 leaked sensitive info: out=%q err=%q", lang, out, errOut)
				}

				// P1: already running with version lag + legacy plist + probe conflict
				tmp := t.TempDir()
				legacyPlist := filepath.Join(tmp, "com.lid-awake.daemon.plist")
				_ = os.WriteFile(legacyPlist, []byte(install.GeneratePlist("/opt/homebrew/Cellar/lid-awake/0.1.6/bin/lid-awake", install.DefaultLogPath)), 0o644)
				appP1 := &App{
					InstallDeps: &install.Deps{
						GOOS:             "darwin",
						GOARCH:           "arm64",
						EUID:             func() int { return 501 },
						Launchctl:        noopLaunchctl{isLoadedErr: install.ErrServiceNotLoaded},
						PlistPath:        legacyPlist,
						DaemonBinaryPath: install.DefaultDaemonBinaryPath,
						CurrentVersion:   "v0.2.0",
						PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
							return ipc.PingResponse{Status: "ok", Version: "v0.1.6"}, nil
						},
					},
				}
				code, out, errOut = runCLI(appP1, "install", "--from-brew")
				if code != ExitOK || errOut != "" {
					t.Fatalf("[%s] P1 from-brew: code=%d out=%q err=%q", lang, code, out, errOut)
				}
				if !strings.Contains(out, "sudo lid-awake install") || !strings.Contains(out, "v0.1.6") || !strings.Contains(out, "v0.2.0") {
					t.Fatalf("[%s] P1 missing expected advisories:\n%s", lang, out)
				}
				if strings.Contains(strings.ToLower(out), "kickstart") {
					t.Fatalf("[%s] P1 must not suggest launchctl kickstart:\n%s", lang, out)
				}

				// P2: unknown state (timeout) -> --from-brew exits 0 with warning, --idempotent exits 1
				appP2Timeout := &App{
					InstallDeps: &install.Deps{
						GOOS:      "darwin",
						GOARCH:    "arm64",
						EUID:      func() int { return 501 },
						Launchctl: noopLaunchctl{isLoadedErr: context.DeadlineExceeded},
						PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
							return ipc.PingResponse{}, ipc.ErrDaemonUnavailable
						},
					},
				}
				code, _, errOut = runCLI(appP2Timeout, "install", "--from-brew")
				if code != ExitOK || !strings.Contains(errOut, "sudo lid-awake install") {
					t.Fatalf("[%s] P2 from-brew timeout: code=%d err=%q", lang, code, errOut)
				}
				code, _, errOut = runCLI(appP2Timeout, "install", "--idempotent")
				if code != ExitRuntime || !strings.Contains(errOut, "sudo lid-awake install") {
					t.Fatalf("[%s] P2 idempotent timeout: code=%d err=%q", lang, code, errOut)
				}

				// P2: unknown state (permission denied) -> --idempotent exits 3
				appP2Perm := &App{
					InstallDeps: &install.Deps{
						GOOS:      "darwin",
						GOARCH:    "arm64",
						EUID:      func() int { return 501 },
						Launchctl: noopLaunchctl{isLoadedErr: install.ErrServiceNotLoaded},
						PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
							return ipc.PingResponse{}, &ipc.RemoteError{Code: ipc.ErrCodeUnauthorized, Message: "unauthorized"}
						},
					},
				}
				code, _, _ = runCLI(appP2Perm, "install", "--idempotent")
				if code != ExitEnvOrPerm {
					t.Fatalf("[%s] P2 idempotent unauthorized: code=%d, want %d", lang, code, ExitEnvOrPerm)
				}

				// P3: both inactive, non-root -> --from-brew exits 0 with guidance, --idempotent exits 3
				appP3NonRoot := &App{
					InstallDeps: &install.Deps{
						GOOS:      "darwin",
						GOARCH:    "arm64",
						EUID:      func() int { return 501 },
						Launchctl: noopLaunchctl{isLoadedErr: install.ErrServiceNotLoaded},
						PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
							return ipc.PingResponse{}, ipc.ErrDaemonUnavailable
						},
					},
				}
				code, out, errOut = runCLI(appP3NonRoot, "install", "--from-brew")
				if code != ExitOK || errOut != "" || !strings.Contains(out, "sudo lid-awake install") {
					t.Fatalf("[%s] P3 from-brew non-root: code=%d out=%q err=%q", lang, code, out, errOut)
				}
				if strings.Contains(out+errOut, secretToken) || strings.Contains(out+errOut, secretSudoUser) {
					t.Fatalf("[%s] P3 leaked sensitive info: out=%q err=%q", lang, out, errOut)
				}
				code, _, errOut = runCLI(appP3NonRoot, "install", "--idempotent")
				if code != ExitEnvOrPerm || !strings.Contains(errOut, "sudo lid-awake install") {
					t.Fatalf("[%s] P3 idempotent non-root: code=%d err=%q", lang, code, errOut)
				}

				// P3 (root direct --from-brew): sanitized stdout/stderr for success, internal warning, and failure (spec §13.6).
				t.Run("P3_root_from_brew_sanitized_outputs", func(t *testing.T) {
					secretUser := "alice-private-user"
					rootTmp := t.TempDir()
					secretHome := filepath.Join(rootTmp, "Users", secretUser)
					_ = os.MkdirAll(secretHome, 0o755)
					srcBin := filepath.Join(rootTmp, "opt", "homebrew", "bin", "lid-awake")
					_ = os.MkdirAll(filepath.Dir(srcBin), 0o755)
					_ = os.WriteFile(srcBin, []byte("bin"), 0o755)
					daemonRoot := filepath.Join(rootTmp, "Library")
					_ = os.MkdirAll(filepath.Join(daemonRoot, "Application Support"), 0o755)

					// 1) Root success without warnings: no username, no home dir, empty stderr.
					pingCalls := 0
					appRootOK := &App{
						InstallDeps: &install.Deps{
							GOOS:             "darwin",
							GOARCH:           "arm64",
							EUID:             func() int { return 0 },
							Power:            &stubPower{},
							Display:          &stubDisplay{profile: core.DisplaySleepProfile{AC: 10, Battery: 5}},
							Launchctl:        noopLaunchctl{isLoadedErr: install.ErrServiceNotLoaded},
							PlistPath:        filepath.Join(rootTmp, "LaunchDaemons", "com.lid-awake.daemon.plist"),
							DaemonBinaryPath: filepath.Join(daemonRoot, "Application Support", "lid-awake", "lid-awake"),
							DaemonDirRoot:    daemonRoot,
							BootstrapPath:    filepath.Join(rootTmp, "db", "daemon.json"),
							BinaryPath:       func() (string, error) { return srcBin, nil },
							ResolveAdmin: func() (install.AdminUser, error) {
								return install.AdminUser{Username: secretUser, UID: 501, GID: 20, HomeDir: secretHome}, nil
							},
							PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
								pingCalls++
								if pingCalls == 1 {
									return ipc.PingResponse{}, ipc.ErrDaemonUnavailable
								}
								return ipc.PingResponse{Status: "ok", Version: "v0.2.0"}, nil
							},
							Chown:        func(string, int, int) error { return nil },
							StatOwner:    func(os.FileInfo) (int, int, bool) { return 0, 0, true },
							Sleep:        func(context.Context, time.Duration) error { return nil },
							ReadyTimeout: time.Second,
							PollInterval: 10 * time.Millisecond,
						},
					}
					cOK, outOK, errOK := runCLI(appRootOK, "install", "--from-brew")
					if cOK != ExitOK || errOK != "" || strings.TrimSpace(outOK) == "" {
						t.Fatalf("[%s] P3 root success: code=%d out=%q err=%q", lang, cOK, outOK, errOK)
					}
					for _, leak := range []string{secretUser, secretHome, secretToken, secretSudoUser} {
						if strings.Contains(outOK+errOK, leak) {
							t.Fatalf("[%s] P3 root success leaked %q: out=%q err=%q", lang, leak, outOK, errOK)
						}
					}

					// 2) Root success with internal displaysleep read error: raw error MUST be suppressed, generic warning shown.
					rawDispErr := "pmset-raw-secret-error-/Users/alice-private-user"
					pingCalls2 := 0
					appRootWarn := &App{
						InstallDeps: &install.Deps{
							GOOS:             "darwin",
							GOARCH:           "arm64",
							EUID:             func() int { return 0 },
							Power:            &stubPower{},
							Display:          &failingProfileDisplay{stubDisplay: &stubDisplay{}, err: errors.New(rawDispErr)},
							Launchctl:        noopLaunchctl{isLoadedErr: install.ErrServiceNotLoaded},
							PlistPath:        filepath.Join(rootTmp, "LaunchDaemons-warn", "com.lid-awake.daemon.plist"),
							DaemonBinaryPath: filepath.Join(daemonRoot, "Application Support", "lid-awake", "lid-awake"),
							DaemonDirRoot:    daemonRoot,
							BootstrapPath:    filepath.Join(rootTmp, "db-warn", "daemon.json"),
							BinaryPath:       func() (string, error) { return srcBin, nil },
							ResolveAdmin: func() (install.AdminUser, error) {
								return install.AdminUser{Username: secretUser, UID: 501, GID: 20, HomeDir: secretHome}, nil
							},
							PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
								pingCalls2++
								if pingCalls2 == 1 {
									return ipc.PingResponse{}, ipc.ErrDaemonUnavailable
								}
								return ipc.PingResponse{Status: "ok", Version: "v0.2.0"}, nil
							},
							Chown:        func(string, int, int) error { return nil },
							StatOwner:    func(os.FileInfo) (int, int, bool) { return 0, 0, true },
							Sleep:        func(context.Context, time.Duration) error { return nil },
							ReadyTimeout: time.Second,
							PollInterval: 10 * time.Millisecond,
						},
					}
					cW, outW, errW := runCLI(appRootWarn, "install", "--from-brew")
					if cW != ExitOK || strings.TrimSpace(outW) == "" || strings.TrimSpace(errW) == "" {
						t.Fatalf("[%s] P3 root warn: code=%d out=%q err=%q", lang, cW, outW, errW)
					}
					for _, leak := range []string{rawDispErr, secretUser, secretHome, secretToken, secretSudoUser} {
						if strings.Contains(outW+errW, leak) {
							t.Fatalf("[%s] P3 root warn leaked %q: out=%q err=%q", lang, leak, outW, errW)
						}
					}

					// 3) Root install failure: raw InstallErr MUST NOT leak; sanitized non-blocking warning exits 0.
					rawInstallErr := "raw-internal-failure-/Users/alice-private-user/secret"
					appRootFail := &App{
						InstallDeps: &install.Deps{
							GOOS:      "darwin",
							GOARCH:    "arm64",
							EUID:      func() int { return 0 },
							Launchctl: noopLaunchctl{isLoadedErr: install.ErrServiceNotLoaded},
							PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
								return ipc.PingResponse{}, ipc.ErrDaemonUnavailable
							},
							ResolveAdmin: func() (install.AdminUser, error) {
								return install.AdminUser{}, &install.ExitError{Code: 1, Err: errors.New(rawInstallErr)}
							},
						},
					}
					cF, outF, errF := runCLI(appRootFail, "install", "--from-brew")
					if cF != ExitOK || outF != "" || !strings.Contains(errF, "sudo lid-awake install") {
						t.Fatalf("[%s] P3 root fail: code=%d out=%q err=%q", lang, cF, outF, errF)
					}
					for _, leak := range []string{rawInstallErr, secretUser, secretHome, secretToken, secretSudoUser} {
						if strings.Contains(outF+errF, leak) {
							t.Fatalf("[%s] P3 root fail leaked %q: out=%q err=%q", lang, leak, outF, errF)
						}
					}
				})
			})
		}
	})
}

type failingProfileDisplay struct {
	*stubDisplay
	err error
}

func (f *failingProfileDisplay) GetDisplaySleepProfile(_ context.Context) (core.DisplaySleepProfile, error) {
	return core.DisplaySleepProfile{}, f.err
}
