package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.epurs.com/multica_agents/lid-awake/internal/core"
	"git.epurs.com/multica_agents/lid-awake/internal/store"
)

type spyPower struct {
	events *[]string
	setErr error
}

func (s *spyPower) GetSleepDisabled(_ context.Context) (bool, error) {
	return false, nil
}

func (s *spyPower) SetSleepDisabled(_ context.Context, disabled bool) error {
	if disabled {
		*s.events = append(*s.events, "pmset:1")
	} else {
		*s.events = append(*s.events, "pmset:0")
	}
	return s.setErr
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
	if s.events != nil {
		*s.events = append(*s.events, "display:get_profile")
	}
	if s.profileErr != nil {
		return core.DisplaySleepProfile{}, s.profileErr
	}
	return s.profile, nil
}

func (s *spyDisplay) SetDisplaySleepAll(_ context.Context, minutes int) error {
	if s.events != nil {
		*s.events = append(*s.events, fmt.Sprintf("display:set:%d", minutes))
	}
	return nil
}

func (s *spyDisplay) RestoreDisplaySleepProfile(_ context.Context, profile core.DisplaySleepProfile) error {
	if s.events != nil {
		*s.events = append(*s.events, fmt.Sprintf("display:restore:%d/%d", profile.AC, profile.Battery))
	}
	return s.restoreErr
}

func (s *spyDisplay) DisplaySleepNow(_ context.Context) error {
	return nil
}

type spyLaunchctl struct {
	events       *[]string
	bootstrapErr error
}

func (s *spyLaunchctl) Bootout(_ context.Context, target string) error {
	*s.events = append(*s.events, "bootout:"+target)
	return nil
}

func (s *spyLaunchctl) Bootstrap(_ context.Context, domain, plist string) error {
	*s.events = append(*s.events, "bootstrap:"+domain+":"+plist)
	return s.bootstrapErr
}

func TestUninstallStrictOrderWithDisplayRestore(t *testing.T) {
	tmp := t.TempDir()
	adminHome := filepath.Join(tmp, "Users", "alice")
	stateDir := filepath.Join(adminHome, store.StateDirName)
	statePath := filepath.Join(stateDir, store.StateFileName)
	plistPath := filepath.Join(tmp, "com.lid-awake.daemon.plist")
	sockPath := filepath.Join(tmp, "lid-awake.sock")
	bootPath := filepath.Join(tmp, "db", "daemon.json")

	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plistPath, []byte(`<plist/>`), 0o644); err != nil {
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

	if err := Uninstall(context.Background(), deps); err != nil {
		t.Fatalf("Uninstall error: %v", err)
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
	for _, p := range []string{plistPath, sockPath, bootPath, statePath} {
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

	if err := Uninstall(context.Background(), deps); err != nil {
		t.Fatalf("Uninstall without original_display_sleep should succeed, got: %v", err)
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

	err := Uninstall(context.Background(), deps)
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

	err := Uninstall(context.Background(), deps)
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

		var events []string
		disp := &spyDisplay{
			events:  &events,
			profile: core.DisplaySleepProfile{AC: 15, Battery: 5},
		}
		deps := Deps{
			GOOS:          "darwin",
			GOARCH:        "arm64",
			EUID:          func() int { return 0 },
			Display:       disp,
			Launchctl:     &spyLaunchctl{events: &events},
			PlistPath:     plistPath,
			BootstrapPath: bootPath,
			LogPath:       "/var/log/lid-awake.log",
			BinaryPath:    func() (string, error) { return "/opt/homebrew/bin/lid-awake", nil },
			ResolveAdmin: func() (AdminUser, error) {
				return AdminUser{Username: "alice", UID: 501, GID: 20, HomeDir: adminHome}, nil
			},
			PingDaemon:   func(_ context.Context) error { return nil },
			Chown:        func(_ string, _, _ int) error { return nil },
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
}
