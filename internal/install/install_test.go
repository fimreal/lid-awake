package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/store"
)

type spyPower struct {
	events   *[]string
	disabled bool
	setErr   error
}

func (s *spyPower) GetSleepDisabled(_ context.Context) (bool, error) {
	return s.disabled, nil
}

func (s *spyPower) SetSleepDisabled(_ context.Context, disabled bool) error {
	if disabled {
		*s.events = append(*s.events, "pmset:1")
	} else {
		*s.events = append(*s.events, "pmset:0")
	}
	if s.setErr != nil {
		return s.setErr
	}
	s.disabled = disabled
	return nil
}

type spyDisplay struct {
	events     *[]string
	profile    core.DisplaySleepProfile
	profileErr error
	restoreErr error
}

func (s *spyDisplay) GetDisplaySleep(_ context.Context) (int, error) {
	return s.profile.AC, s.profileErr
}

func (s *spyDisplay) GetDisplaySleepProfile(_ context.Context) (core.DisplaySleepProfile, error) {
	if s.profileErr != nil {
		return core.DisplaySleepProfile{}, s.profileErr
	}
	return s.profile, nil
}

func (s *spyDisplay) SetDisplaySleepAll(_ context.Context, minutes int) error {
	if s.events != nil {
		*s.events = append(*s.events, fmt.Sprintf("display:set:%d", minutes))
	}
	s.profile = core.DisplaySleepProfile{AC: minutes, Battery: minutes}
	return nil
}

func (s *spyDisplay) RestoreDisplaySleepProfile(_ context.Context, profile core.DisplaySleepProfile) error {
	if s.events != nil {
		*s.events = append(*s.events, fmt.Sprintf("display:restore:%d/%d", profile.AC, profile.Battery))
	}
	if s.restoreErr != nil {
		return s.restoreErr
	}
	s.profile = profile
	return nil
}

func (s *spyDisplay) DisplaySleepNow(_ context.Context) error {
	return nil
}

type spyLaunchctl struct {
	events        *[]string
	loaded        bool
	isLoadedErr   error
	bootoutErr    error
	bootstrapErr  error
	bootstrapErrs []error
	bootstrapIdx  int
	onBootout     func()
}

func (s *spyLaunchctl) IsLoaded(_ context.Context, target string) (bool, error) {
	if s.events != nil {
		*s.events = append(*s.events, "isloaded:"+target)
	}
	if s.isLoadedErr != nil {
		return false, s.isLoadedErr
	}
	return s.loaded, nil
}

func (s *spyLaunchctl) Bootout(_ context.Context, target string) error {
	if s.events != nil {
		*s.events = append(*s.events, "bootout:"+target)
	}
	if s.onBootout != nil {
		s.onBootout()
	}
	return s.bootoutErr
}

func (s *spyLaunchctl) Bootstrap(_ context.Context, domain, plist string) error {
	if s.events != nil {
		*s.events = append(*s.events, "bootstrap:"+domain+":"+plist)
	}
	if len(s.bootstrapErrs) > 0 {
		idx := s.bootstrapIdx
		s.bootstrapIdx++
		if idx < len(s.bootstrapErrs) {
			return s.bootstrapErrs[idx]
		}
		return nil
	}
	return s.bootstrapErr
}

func rootOwner(_ os.FileInfo) (int, int, bool) {
	return 0, 0, true
}

func writeFakeBinary(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestUninstallStrictOrderWithDisplayRestore(t *testing.T) {
	tmp := t.TempDir()
	adminHome := filepath.Join(tmp, "Users", "alice")
	stateDir := filepath.Join(adminHome, store.StateDirName)
	statePath := filepath.Join(stateDir, store.StateFileName)
	plistPath := filepath.Join(tmp, "com.lid-awake.daemon.plist")
	daemonDir := filepath.Join(tmp, "Library", "Application Support", "lid-awake")
	daemonBinPath := filepath.Join(daemonDir, "lid-awake")
	sockPath := filepath.Join(tmp, "lid-awake.sock")
	bootPath := filepath.Join(tmp, "db", "daemon.json")

	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(daemonDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plistPath, []byte(`<plist/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(daemonBinPath, []byte("fake-daemon-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sockPath, []byte{}, 0o666); err != nil {
		t.Fatal(err)
	}
	capturedAt := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	if err := store.SaveBootstrap(bootPath, core.BootstrapConfig{
		SchemaVersion: 1,
		StatePath:     statePath,
		OwnerUID:      501,
		OwnerGID:      20,
		OwnerHome:     adminHome,
		OwnerUser:     "alice",
		OriginalDisplaySleep: &core.CapturedDisplaySleepProfile{
			AC:         15,
			Battery:    5,
			CapturedAt: &capturedAt,
		},
	}); err != nil {
		t.Fatal(err)
	}

	var events []string
	var stderr bytes.Buffer
	pwr := &spyPower{events: &events, disabled: true}
	disp := &spyDisplay{events: &events, profile: core.DisplaySleepProfile{AC: 1, Battery: 1}}
	deps := Deps{
		EUID:             func() int { return 0 },
		Power:            pwr,
		Display:          disp,
		Launchctl:        &spyLaunchctl{events: &events},
		PlistPath:        plistPath,
		DaemonBinaryPath: daemonBinPath,
		SocketPath:       sockPath,
		BootstrapPath:    bootPath,
		Stderr:           &stderr,
		Remove: func(path string) error {
			events = append(events, "remove:"+path)
			return os.Remove(path)
		},
	}

	res, err := Uninstall(context.Background(), deps)
	if err != nil {
		t.Fatalf("Uninstall error: %v", err)
	}
	if !res.DisplaySleepRestored {
		t.Fatalf("expected DisplaySleepRestored=true")
	}
	if pwr.disabled {
		t.Fatalf("expected final SleepDisabled=false")
	}
	if disp.profile != (core.DisplaySleepProfile{AC: 15, Battery: 5}) {
		t.Fatalf("expected final displaysleep profile {15, 5}, got %+v", disp.profile)
	}

	// Spec section 3.3.6 & 9.2:
	// SetSleepDisabled(false) -> RestoreDisplaySleepProfile(original) -> bootout -> file deletions!
	if len(events) < 6 {
		t.Fatalf("expected at least 6 recorded operations, got %v", events)
	}
	if events[0] != "pmset:0" {
		t.Fatalf("1st action must be pmset:0, got %v", events)
	}
	if events[1] != "display:restore:15/5" {
		t.Fatalf("2nd action must be display:restore:15/5, got %v", events)
	}
	if events[2] != "bootout:system/"+DaemonLabel {
		t.Fatalf("3rd action must be launchctl bootout, got %v", events)
	}
	for _, ev := range events[3:] {
		if !strings.HasPrefix(ev, "remove:") {
			t.Fatalf("expected only remove actions after bootout, got %v", events)
		}
	}
	for _, p := range []string{plistPath, daemonBinPath, daemonDir, sockPath, bootPath, statePath} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected %s removed on uninstall", p)
		}
	}
}

func TestUninstallMissingOriginalDisplaySleepDegradesGracefully(t *testing.T) {
	tmp := t.TempDir()
	adminHome := filepath.Join(tmp, "Users", "alice")
	stateDir := filepath.Join(adminHome, store.StateDirName)
	statePath := filepath.Join(stateDir, store.StateFileName)
	plistPath := filepath.Join(tmp, "com.lid-awake.daemon.plist")
	sockPath := filepath.Join(tmp, "lid-awake.sock")
	bootPath := filepath.Join(tmp, "db", "daemon.json")

	_ = os.MkdirAll(stateDir, 0o700)
	_ = os.WriteFile(statePath, []byte(`{}`), 0o600)
	_ = os.WriteFile(plistPath, []byte(`<plist/>`), 0o644)
	_ = os.WriteFile(sockPath, []byte{}, 0o666)
	_ = store.SaveBootstrap(bootPath, core.BootstrapConfig{
		SchemaVersion: 1,
		StatePath:     statePath,
		OwnerUID:      501,
		OwnerGID:      20,
		OwnerHome:     adminHome,
		OwnerUser:     "alice",
		// OriginalDisplaySleep intentionally nil (legacy MVP upgrade)
	})

	var events []string
	var stderr bytes.Buffer
	deps := Deps{
		EUID:          func() int { return 0 },
		Power:         &spyPower{events: &events},
		Display:       &spyDisplay{events: &events},
		Launchctl:     &spyLaunchctl{events: &events},
		PlistPath:     plistPath,
		SocketPath:    sockPath,
		BootstrapPath: bootPath,
		Stderr:        &stderr,
		Remove: func(path string) error {
			events = append(events, "remove:"+path)
			return os.Remove(path)
		},
	}

	res, err := Uninstall(context.Background(), deps)
	if err != nil {
		t.Fatalf("Uninstall without original_display_sleep should succeed, got: %v", err)
	}
	if res.DisplaySleepRestored {
		t.Fatalf("expected DisplaySleepRestored=false when snapshot missing")
	}
	if !strings.Contains(stderr.String(), "未记录安装前 displaysleep") {
		t.Fatalf("expected non-blocking hint on stderr, got: %q", stderr.String())
	}
	if events[0] != "pmset:0" || events[1] != "bootout:system/"+DaemonLabel {
		t.Fatalf("expected pmset:0 then bootout without blind display restore, got %v", events)
	}
}

func TestUninstallFailsWhenDisplayRestoreFails(t *testing.T) {
	tmp := t.TempDir()
	bootPath := filepath.Join(tmp, "db", "daemon.json")
	_ = store.SaveBootstrap(bootPath, core.BootstrapConfig{
		SchemaVersion: 1,
		StatePath:     filepath.Join(tmp, ".lid-awake", "state.json"),
		OwnerUID:      501,
		OwnerGID:      20,
		OwnerHome:     tmp,
		OwnerUser:     "alice",
		OriginalDisplaySleep: &core.CapturedDisplaySleepProfile{
			AC:      15,
			Battery: 5,
		},
	})

	var events []string
	deps := Deps{
		EUID:          func() int { return 0 },
		Power:         &spyPower{events: &events},
		Display:       &spyDisplay{events: &events, restoreErr: errors.New("pmset failed")},
		Launchctl:     &spyLaunchctl{events: &events},
		BootstrapPath: bootPath,
	}

	_, err := Uninstall(context.Background(), deps)
	if err == nil {
		t.Fatalf("expected error when display restore fails")
	}
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Fatalf("expected exit code 1, got %v", err)
	}
	if !strings.Contains(err.Error(), "sudo pmset -c displaysleep 15 && sudo pmset -b displaysleep 5") {
		t.Fatalf("error must include manual recovery command, got: %s", err.Error())
	}
	if len(events) != 2 || events[0] != "pmset:0" || events[1] != "display:restore:15/5" {
		t.Fatalf("uninstall should abort before bootout when display restore fails, got %v", events)
	}
}

func TestUninstallFailsFastWhenPMSetFails(t *testing.T) {
	var events []string
	deps := Deps{
		EUID:      func() int { return 0 },
		Power:     &spyPower{events: &events, setErr: errors.New("pmset failed")},
		Display:   &spyDisplay{events: &events},
		Launchctl: &spyLaunchctl{events: &events},
	}

	_, err := Uninstall(context.Background(), deps)
	if err == nil {
		t.Fatalf("expected error when pmset fails")
	}
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Fatalf("expected ExitError code 1, got %v", err)
	}
	if !strings.Contains(err.Error(), "sudo pmset -a disablesleep 0") {
		t.Fatalf("error must include manual recovery command, got: %s", err.Error())
	}
	if len(events) != 1 || events[0] != "pmset:0" {
		t.Fatalf("uninstall should abort before bootout when pmset fails, got %v", events)
	}
}

func TestInstallValidationSnapshotAndReinstallProtection(t *testing.T) {
	t.Run("rejects_non_apple_silicon", func(t *testing.T) {
		_, err := Install(context.Background(), Deps{
			GOOS:   "linux",
			GOARCH: "amd64",
			EUID:   func() int { return 0 },
		})
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 3 {
			t.Fatalf("expected exit code 3 on non-darwin/arm64, got %v", err)
		}
	})

	t.Run("rejects_non_root", func(t *testing.T) {
		_, err := Install(context.Background(), Deps{
			GOOS:   "darwin",
			GOARCH: "arm64",
			EUID:   func() int { return 501 },
		})
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 3 {
			t.Fatalf("expected exit code 3 for non-root, got %v", err)
		}
		if !strings.Contains(err.Error(), "sudo lid-awake install") {
			t.Fatalf("expected actionable sudo hint, got: %s", err.Error())
		}
	})

	t.Run("happy_path_and_reinstall_preserves_original_display_sleep", func(t *testing.T) {
		tmp := t.TempDir()
		adminHome := filepath.Join(tmp, "Users", "alice")
		if err := os.MkdirAll(adminHome, 0o755); err != nil {
			t.Fatal(err)
		}
		plistPath := filepath.Join(tmp, "LaunchDaemons", "com.lid-awake.daemon.plist")
		bootPath := filepath.Join(tmp, "db", "daemon.json")
		srcBin := writeFakeBinary(t, tmp, "opt/homebrew/Cellar/lid-awake/0.1.6/bin/lid-awake", "bin-v0.1.6")
		daemonRoot := filepath.Join(tmp, "root-managed")
		if err := os.MkdirAll(daemonRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		daemonBin := filepath.Join(daemonRoot, "Application Support", "lid-awake", "lid-awake")

		var events []string
		disp := &spyDisplay{
			events:  &events,
			profile: core.DisplaySleepProfile{AC: 15, Battery: 5},
		}
		deps := Deps{
			GOOS:             "darwin",
			GOARCH:           "arm64",
			EUID:             func() int { return 0 },
			Display:          disp,
			Launchctl:        &spyLaunchctl{events: &events},
			PlistPath:        plistPath,
			DaemonBinaryPath: daemonBin,
			DaemonDirRoot:    daemonRoot,
			BootstrapPath:    bootPath,
			LogPath:          "/var/log/lid-awake.log",
			BinaryPath:       func() (string, error) { return srcBin, nil },
			ResolveAdmin: func() (AdminUser, error) {
				return AdminUser{Username: "alice", UID: 501, GID: 20, HomeDir: adminHome}, nil
			},
			PingDaemon:   func(_ context.Context) error { return nil },
			Chown:        func(_ string, _, _ int) error { return nil },
			StatOwner:    rootOwner,
			ReadyTimeout: time.Second,
			PollInterval: 10 * time.Millisecond,
		}

		admin, err := Install(context.Background(), deps)
		if err != nil {
			t.Fatalf("Install error: %v", err)
		}
		if admin.Username != "alice" {
			t.Fatalf("admin = %+v", admin)
		}

		bootCfg, err := store.LoadBootstrap(bootPath)
		if err != nil {
			t.Fatalf("LoadBootstrap: %v", err)
		}
		wantState := filepath.Join(adminHome, ".lid-awake", "state.json")
		if bootCfg.StatePath != wantState || bootCfg.OwnerUID != 501 || bootCfg.OwnerGID != 20 {
			t.Fatalf("unexpected bootstrap config: %+v", bootCfg)
		}
		if bootCfg.OriginalDisplaySleep == nil || bootCfg.OriginalDisplaySleep.AC != 15 || bootCfg.OriginalDisplaySleep.Battery != 5 {
			t.Fatalf("expected original_display_sleep={15, 5}, got %+v", bootCfg.OriginalDisplaySleep)
		}

		// Simulate active override where current pmset displaysleep is 1, then reinstall.
		// Reinstall MUST preserve original_display_sleep={15, 5} (spec section 3.3.6 & 9.2)!
		disp.profile = core.DisplaySleepProfile{AC: 1, Battery: 1}
		bootCfg.DisplaySleepOverrideActive = true
		bootCfg.PreOverrideDisplaySleep = &core.DisplaySleepProfile{AC: 15, Battery: 5}
		if err := store.SaveBootstrap(bootPath, bootCfg); err != nil {
			t.Fatal(err)
		}

		if _, err := Install(context.Background(), deps); err != nil {
			t.Fatalf("Reinstall error: %v", err)
		}
		bootAfter, err := store.LoadBootstrap(bootPath)
		if err != nil {
			t.Fatalf("LoadBootstrap after reinstall: %v", err)
		}
		if bootAfter.OriginalDisplaySleep == nil || bootAfter.OriginalDisplaySleep.AC != 15 || bootAfter.OriginalDisplaySleep.Battery != 5 {
			t.Fatalf("reinstall corrupted original_display_sleep: %+v", bootAfter.OriginalDisplaySleep)
		}
		if !bootAfter.DisplaySleepOverrideActive || bootAfter.PreOverrideDisplaySleep == nil || bootAfter.PreOverrideDisplaySleep.AC != 15 {
			t.Fatalf("reinstall lost in-progress override state: %+v", bootAfter)
		}
	})

	t.Run("reinstall_with_null_original_and_active_override_never_samples_override_value", func(t *testing.T) {
		tmp := t.TempDir()
		adminHome := filepath.Join(tmp, "Users", "alice")
		if err := os.MkdirAll(adminHome, 0o755); err != nil {
			t.Fatal(err)
		}
		plistPath := filepath.Join(tmp, "LaunchDaemons", "com.lid-awake.daemon.plist")
		bootPath := filepath.Join(tmp, "db", "daemon.json")
		statePath := filepath.Join(adminHome, ".lid-awake", "state.json")
		srcBin := writeFakeBinary(t, tmp, "opt/homebrew/bin/lid-awake", "bin-v0.1.6")
		daemonRoot := filepath.Join(tmp, "root-managed")
		if err := os.MkdirAll(daemonRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		daemonBin := filepath.Join(daemonRoot, "Application Support", "lid-awake", "lid-awake")

		// First install failed to capture original_display_sleep (nil), then daemon
		// applied override=1 while recording pre_override={10, 5}.
		if err := store.SaveBootstrap(bootPath, core.BootstrapConfig{
			SchemaVersion:              1,
			StatePath:                  statePath,
			OwnerUID:                   501,
			OwnerGID:                   20,
			OwnerHome:                  adminHome,
			OwnerUser:                  "alice",
			OriginalDisplaySleep:       nil,
			DisplaySleepOverrideActive: true,
			PreOverrideDisplaySleep:    &core.DisplaySleepProfile{AC: 10, Battery: 5},
		}); err != nil {
			t.Fatal(err)
		}

		var events []string
		var stderr bytes.Buffer
		disp := &spyDisplay{
			events:  &events,
			profile: core.DisplaySleepProfile{AC: 1, Battery: 1}, // currently overridden!
		}
		deps := Deps{
			GOOS:             "darwin",
			GOARCH:           "arm64",
			EUID:             func() int { return 0 },
			Display:          disp,
			Launchctl:        &spyLaunchctl{events: &events},
			PlistPath:        plistPath,
			DaemonBinaryPath: daemonBin,
			DaemonDirRoot:    daemonRoot,
			BootstrapPath:    bootPath,
			LogPath:          "/var/log/lid-awake.log",
			Stderr:           &stderr,
			BinaryPath:       func() (string, error) { return srcBin, nil },
			ResolveAdmin: func() (AdminUser, error) {
				return AdminUser{Username: "alice", UID: 501, GID: 20, HomeDir: adminHome}, nil
			},
			PingDaemon:   func(_ context.Context) error { return nil },
			Chown:        func(_ string, _, _ int) error { return nil },
			StatOwner:    rootOwner,
			ReadyTimeout: time.Second,
			PollInterval: 10 * time.Millisecond,
		}

		if _, err := Install(context.Background(), deps); err != nil {
			t.Fatalf("Reinstall error: %v", err)
		}
		bootAfter, err := store.LoadBootstrap(bootPath)
		if err != nil {
			t.Fatalf("LoadBootstrap after reinstall: %v", err)
		}
		if bootAfter.OriginalDisplaySleep != nil {
			t.Fatalf("reinstall during active override must NOT capture current 1 as original_display_sleep: %+v", bootAfter.OriginalDisplaySleep)
		}
		if !bootAfter.DisplaySleepOverrideActive {
			t.Fatalf("reinstall lost DisplaySleepOverrideActive=true")
		}
		if bootAfter.PreOverrideDisplaySleep == nil || *bootAfter.PreOverrideDisplaySleep != (core.DisplaySleepProfile{AC: 10, Battery: 5}) {
			t.Fatalf("reinstall lost PreOverrideDisplaySleep={10,5}: %+v", bootAfter.PreOverrideDisplaySleep)
		}

		// Once override ends (active=false), a later reinstall MAY backfill original_display_sleep.
		bootAfter.DisplaySleepOverrideActive = false
		bootAfter.PreOverrideDisplaySleep = nil
		if err := store.SaveBootstrap(bootPath, bootAfter); err != nil {
			t.Fatal(err)
		}
		disp.profile = core.DisplaySleepProfile{AC: 10, Battery: 5}
		if _, err := Install(context.Background(), deps); err != nil {
			t.Fatalf("Reinstall after override cleared error: %v", err)
		}
		bootFinal, err := store.LoadBootstrap(bootPath)
		if err != nil {
			t.Fatalf("LoadBootstrap final: %v", err)
		}
		if bootFinal.OriginalDisplaySleep == nil || bootFinal.OriginalDisplaySleep.AC != 10 || bootFinal.OriginalDisplaySleep.Battery != 5 {
			t.Fatalf("expected backfill original_display_sleep={10,5} when not overriding, got %+v", bootFinal.OriginalDisplaySleep)
		}
	})
}

func TestUninstallBootoutErrorsAndPostStopVerification(t *testing.T) {
	t.Run("ignores_confirmed_not_loaded_error", func(t *testing.T) {
		tmp := t.TempDir()
		plistPath := filepath.Join(tmp, "com.lid-awake.daemon.plist")
		bootPath := filepath.Join(tmp, "db", "daemon.json")
		statePath := filepath.Join(tmp, ".lid-awake", "state.json")
		_ = os.MkdirAll(filepath.Dir(statePath), 0o700)
		_ = os.WriteFile(statePath, []byte(`{}`), 0o600)
		_ = os.WriteFile(plistPath, []byte(`<plist/>`), 0o644)
		_ = store.SaveBootstrap(bootPath, core.BootstrapConfig{
			SchemaVersion: 1,
			StatePath:     statePath,
			OwnerUID:      501,
			OwnerGID:      20,
			OwnerHome:     tmp,
			OwnerUser:     "alice",
		})

		var events []string
		var stderr bytes.Buffer
		deps := Deps{
			EUID:          func() int { return 0 },
			Power:         &spyPower{events: &events},
			Display:       &spyDisplay{events: &events},
			Launchctl:     &spyLaunchctl{events: &events, bootoutErr: fmt.Errorf("%w: Boot-out failed: 3: No such process", ErrServiceNotLoaded)},
			PlistPath:     plistPath,
			SocketPath:    filepath.Join(tmp, "missing.sock"),
			BootstrapPath: bootPath,
			Stderr:        &stderr,
		}
		if _, err := Uninstall(context.Background(), deps); err != nil {
			t.Fatalf("confirmed not-loaded bootout error must be ignored, got: %v", err)
		}
		if _, err := os.Stat(plistPath); !os.IsNotExist(err) {
			t.Fatalf("expected plist removed when service was not loaded")
		}
	})

	t.Run("preserves_files_and_exits_1_on_real_bootout_error", func(t *testing.T) {
		tmp := t.TempDir()
		plistPath := filepath.Join(tmp, "com.lid-awake.daemon.plist")
		bootPath := filepath.Join(tmp, "db", "daemon.json")
		statePath := filepath.Join(tmp, ".lid-awake", "state.json")
		_ = os.MkdirAll(filepath.Dir(statePath), 0o700)
		_ = os.WriteFile(statePath, []byte(`{}`), 0o600)
		_ = os.WriteFile(plistPath, []byte(`<plist/>`), 0o644)
		_ = store.SaveBootstrap(bootPath, core.BootstrapConfig{
			SchemaVersion: 1,
			StatePath:     statePath,
			OwnerUID:      501,
			OwnerGID:      20,
			OwnerHome:     tmp,
			OwnerUser:     "alice",
		})

		var events []string
		var stderr bytes.Buffer
		deps := Deps{
			EUID:          func() int { return 0 },
			Power:         &spyPower{events: &events},
			Display:       &spyDisplay{events: &events},
			Launchctl:     &spyLaunchctl{events: &events, bootoutErr: errors.New("Boot-out failed: 1: Operation not permitted")},
			PlistPath:     plistPath,
			SocketPath:    filepath.Join(tmp, "missing.sock"),
			BootstrapPath: bootPath,
			Stderr:        &stderr,
		}
		_, err := Uninstall(context.Background(), deps)
		if err == nil {
			t.Fatalf("expected error on real bootout failure")
		}
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("expected exit code 1, got %v", err)
		}
		if !strings.Contains(err.Error(), "重试") {
			t.Fatalf("expected retry hint, got: %s", err.Error())
		}
		// All files must be preserved on real bootout failure!
		for _, p := range []string{plistPath, bootPath, statePath} {
			if _, statErr := os.Stat(p); statErr != nil {
				t.Fatalf("expected %s preserved when bootout fails, stat err: %v", p, statErr)
			}
		}
	})

	t.Run("post_stop_verification_heals_if_daemon_reapplied_during_bootout", func(t *testing.T) {
		tmp := t.TempDir()
		plistPath := filepath.Join(tmp, "com.lid-awake.daemon.plist")
		bootPath := filepath.Join(tmp, "db", "daemon.json")
		statePath := filepath.Join(tmp, ".lid-awake", "state.json")
		_ = os.MkdirAll(filepath.Dir(statePath), 0o700)
		_ = os.WriteFile(statePath, []byte(`{}`), 0o600)
		_ = os.WriteFile(plistPath, []byte(`<plist/>`), 0o644)
		_ = store.SaveBootstrap(bootPath, core.BootstrapConfig{
			SchemaVersion: 1,
			StatePath:     statePath,
			OwnerUID:      501,
			OwnerGID:      20,
			OwnerHome:     tmp,
			OwnerUser:     "alice",
			OriginalDisplaySleep: &core.CapturedDisplaySleepProfile{
				AC:      15,
				Battery: 5,
			},
		})

		var events []string
		pwr := &spyPower{events: &events, disabled: true}
		disp := &spyDisplay{events: &events, profile: core.DisplaySleepProfile{AC: 1, Battery: 1}}
		lc := &spyLaunchctl{
			events: &events,
			onBootout: func() {
				// Simulate an older daemon rewriting pmset while stopping!
				pwr.disabled = true
				disp.profile = core.DisplaySleepProfile{AC: 1, Battery: 1}
			},
		}
		deps := Deps{
			EUID:          func() int { return 0 },
			Power:         pwr,
			Display:       disp,
			Launchctl:     lc,
			PlistPath:     plistPath,
			SocketPath:    filepath.Join(tmp, "missing.sock"),
			BootstrapPath: bootPath,
			PauseDaemon:   func(_ context.Context) error { return nil },
		}

		res, err := Uninstall(context.Background(), deps)
		if err != nil {
			t.Fatalf("Uninstall error: %v", err)
		}
		if !res.DisplaySleepRestored {
			t.Fatalf("expected DisplaySleepRestored=true")
		}
		if pwr.disabled {
			t.Fatalf("post-stop verification must ensure SleepDisabled=false")
		}
		if disp.profile != (core.DisplaySleepProfile{AC: 15, Battery: 5}) {
			t.Fatalf("post-stop verification must ensure displaysleep={15,5}, got %+v", disp.profile)
		}
	})

	t.Run("exec_launchctl_bootout_classifies_not_loaded_vs_other_errors", func(t *testing.T) {
		notLoadedRunner := stubCmdRunner{
			out: []byte("Boot-out failed: 3: No such process\n"),
			err: errors.New("exit status 3"),
		}
		err := ExecLaunchctl{Runner: notLoadedRunner}.Bootout(context.Background(), "system/"+DaemonLabel)
		if !IsServiceNotLoaded(err) {
			t.Fatalf("expected IsServiceNotLoaded=true for exit 3 / No such process, got: %v", err)
		}

		permRunner := stubCmdRunner{
			out: []byte("Boot-out failed: 1: Operation not permitted\n"),
			err: errors.New("exit status 1"),
		}
		err = ExecLaunchctl{Runner: permRunner}.Bootout(context.Background(), "system/"+DaemonLabel)
		if err == nil || IsServiceNotLoaded(err) {
			t.Fatalf("expected non-not-loaded error for permission failure, got: %v", err)
		}
	})
}

type stubCmdRunner struct {
	out []byte
	err error
}

func (s stubCmdRunner) Run(_ context.Context, _ string, _ []string) (int, error) {
	if s.err != nil {
		return 1, s.err
	}
	return 0, nil
}

func (s stubCmdRunner) Output(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return s.out, s.err
}

func TestInstallBootoutBootstrapTimingAndRetry(t *testing.T) {
	newInstallDeps := func(t *testing.T, lc Launchctl, events *[]string) (Deps, string) {
		t.Helper()
		tmp := t.TempDir()
		adminHome := filepath.Join(tmp, "Users", "alice")
		if err := os.MkdirAll(adminHome, 0o755); err != nil {
			t.Fatal(err)
		}
		plistPath := filepath.Join(tmp, "LaunchDaemons", "com.lid-awake.daemon.plist")
		bootPath := filepath.Join(tmp, "db", "daemon.json")
		srcBin := writeFakeBinary(t, tmp, "opt/homebrew/bin/lid-awake", "bin-v0.1.6")
		daemonRoot := filepath.Join(tmp, "root-managed")
		if err := os.MkdirAll(daemonRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		daemonBin := filepath.Join(daemonRoot, "Application Support", "lid-awake", "lid-awake")
		deps := Deps{
			GOOS:             "darwin",
			GOARCH:           "arm64",
			EUID:             func() int { return 0 },
			Display:          &spyDisplay{profile: core.DisplaySleepProfile{AC: 10, Battery: 5}},
			Launchctl:        lc,
			PlistPath:        plistPath,
			DaemonBinaryPath: daemonBin,
			DaemonDirRoot:    daemonRoot,
			BootstrapPath:    bootPath,
			LogPath:          "/var/log/lid-awake.log",
			BinaryPath:       func() (string, error) { return srcBin, nil },
			ResolveAdmin: func() (AdminUser, error) {
				return AdminUser{Username: "alice", UID: 501, GID: 20, HomeDir: adminHome}, nil
			},
			PingDaemon: func(_ context.Context) error { return nil },
			Chown:      func(_ string, _, _ int) error { return nil },
			StatOwner:  rootOwner,
			Sleep: func(_ context.Context, d time.Duration) error {
				if d != DefaultBootoutWait {
					t.Errorf("unexpected sleep duration %v, want %v", d, DefaultBootoutWait)
				}
				*events = append(*events, "sleep")
				return nil
			},
			ReadyTimeout: time.Second,
			PollInterval: 10 * time.Millisecond,
		}
		return deps, plistPath
	}

	t.Run("first_bootstrap_eio_retries_once_and_succeeds", func(t *testing.T) {
		var events []string
		eioErr := fmt.Errorf("launchctl bootstrap failed: exit status 5 (output: Bootstrap failed: 5: Input/output error)")
		lc := &spyLaunchctl{
			events:        &events,
			bootstrapErrs: []error{eioErr, nil},
		}
		deps, plistPath := newInstallDeps(t, lc, &events)

		if _, err := Install(context.Background(), deps); err != nil {
			t.Fatalf("Install should succeed after EIO retry, got: %v", err)
		}
		want := []string{
			"bootout:system/" + DaemonLabel,
			"sleep",
			"bootstrap:system:" + plistPath,
			"bootout:system/" + DaemonLabel,
			"sleep",
			"bootstrap:system:" + plistPath,
		}
		if !reflect.DeepEqual(events, want) {
			t.Fatalf("events = %v, want %v", events, want)
		}
	})

	t.Run("first_bootstrap_succeeds_without_extra_wait_or_retry", func(t *testing.T) {
		var events []string
		lc := &spyLaunchctl{events: &events}
		deps, plistPath := newInstallDeps(t, lc, &events)

		if _, err := Install(context.Background(), deps); err != nil {
			t.Fatalf("Install error: %v", err)
		}
		want := []string{
			"bootout:system/" + DaemonLabel,
			"sleep",
			"bootstrap:system:" + plistPath,
		}
		if !reflect.DeepEqual(events, want) {
			t.Fatalf("events = %v, want %v", events, want)
		}
	})

	t.Run("non_eio_bootstrap_error_fails_without_retry", func(t *testing.T) {
		var events []string
		nonEIOErr := fmt.Errorf("launchctl bootstrap failed: exit status 1 (output: Bootstrap failed: 1: Operation not permitted)")
		lc := &spyLaunchctl{
			events:        &events,
			bootstrapErrs: []error{nonEIOErr, nil},
		}
		deps, plistPath := newInstallDeps(t, lc, &events)

		_, err := Install(context.Background(), deps)
		if err == nil {
			t.Fatalf("expected error on non-EIO bootstrap failure")
		}
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("expected exit code 1, got %v", err)
		}
		if !strings.Contains(err.Error(), "Bootstrap failed: 1: Operation not permitted") || !strings.Contains(err.Error(), "/var/log/lid-awake.log") {
			t.Fatalf("error must preserve launchctl output and log path, got: %s", err.Error())
		}
		want := []string{
			"bootout:system/" + DaemonLabel,
			"sleep",
			"bootstrap:system:" + plistPath,
		}
		if !reflect.DeepEqual(events, want) {
			t.Fatalf("non-EIO error must not retry: events = %v, want %v", events, want)
		}
	})

	t.Run("eio_retry_exhausted_returns_error_with_output_and_log_path", func(t *testing.T) {
		var events []string
		eioErr := fmt.Errorf("launchctl bootstrap failed: exit status 5 (output: Bootstrap failed: 5: Input/output error)")
		lc := &spyLaunchctl{
			events:        &events,
			bootstrapErrs: []error{eioErr, eioErr},
		}
		deps, plistPath := newInstallDeps(t, lc, &events)

		_, err := Install(context.Background(), deps)
		if err == nil {
			t.Fatalf("expected error when EIO persists after retry")
		}
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("expected exit code 1, got %v", err)
		}
		if !strings.Contains(err.Error(), "Bootstrap failed: 5: Input/output error") || !strings.Contains(err.Error(), "/var/log/lid-awake.log") {
			t.Fatalf("error must preserve launchctl output and log path, got: %s", err.Error())
		}
		want := []string{
			"bootout:system/" + DaemonLabel,
			"sleep",
			"bootstrap:system:" + plistPath,
			"bootout:system/" + DaemonLabel,
			"sleep",
			"bootstrap:system:" + plistPath,
		}
		if !reflect.DeepEqual(events, want) {
			t.Fatalf("events = %v, want %v", events, want)
		}
	})

	t.Run("is_bootstrap_eio_classification", func(t *testing.T) {
		cases := []struct {
			name string
			err  error
			want bool
		}{
			{"nil", nil, false},
			{"syscall_eio", fmt.Errorf("wrapped: %w", syscall.EIO), true},
			{"launchctl_eio_output", errors.New("launchctl bootstrap failed: exit status 5 (output: Bootstrap failed: 5: Input/output error)"), true},
			{"exit_status_5_alone", errors.New("launchctl bootstrap failed: exit status 5 (output: )"), true},
			{"exit_status_50_not_eio", errors.New("launchctl bootstrap failed: exit status 50 (output: other error)"), false},
			{"permission_denied", errors.New("launchctl bootstrap failed: exit status 1 (output: Bootstrap failed: 1: Operation not permitted)"), false},
		}
		for _, tc := range cases {
			if got := IsBootstrapEIO(tc.err); got != tc.want {
				t.Errorf("%s: IsBootstrapEIO(%v) = %v, want %v", tc.name, tc.err, got, tc.want)
			}
		}
	})
}
