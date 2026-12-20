package install

import (
	"context"
	"errors"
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

func TestUninstallStrictOrder(t *testing.T) {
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
	if err := store.SaveBootstrap(bootPath, core.BootstrapConfig{
		SchemaVersion: 1,
		StatePath:     statePath,
		OwnerUID:      501,
		OwnerGID:      20,
		OwnerHome:     adminHome,
		OwnerUser:     "alice",
	}); err != nil {
		t.Fatal(err)
	}

	var events []string
	deps := Deps{
		EUID:          func() int { return 0 },
		Power:         &spyPower{events: &events},
		Launchctl:     &spyLaunchctl{events: &events},
		PlistPath:     plistPath,
		SocketPath:    sockPath,
		BootstrapPath: bootPath,
		Remove: func(path string) error {
			events = append(events, "remove:"+path)
			return os.Remove(path)
		},
	}

	if err := Uninstall(context.Background(), deps); err != nil {
		t.Fatalf("Uninstall error: %v", err)
	}

	if len(events) < 5 {
		t.Fatalf("expected at least 5 recorded operations, got %v", events)
	}
	// Spec section 3.3.6 & 9.2: SetSleepDisabled(false) MUST run strictly before bootout and file deletions!
	if events[0] != "pmset:0" {
		t.Fatalf("first action must be pmset:0, got %v", events)
	}
	if events[1] != "bootout:system/"+DaemonLabel {
		t.Fatalf("second action must be launchctl bootout, got %v", events)
	}
	for _, ev := range events[2:] {
		if !strings.HasPrefix(ev, "remove:") {
			t.Fatalf("expected only remove actions after bootout, got %v", events)
		}
	}
	// Verify state.json, plist, socket, bootstrap all removed.
	for _, p := range []string{plistPath, sockPath, bootPath, statePath} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected %s removed on uninstall", p)
		}
	}
}

func TestUninstallFailsFastWhenPMSetFails(t *testing.T) {
	var events []string
	deps := Deps{
		EUID:      func() int { return 0 },
		Power:     &spyPower{events: &events, setErr: errors.New("pmset failed")},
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

func TestInstallValidationAndHappyPath(t *testing.T) {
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

	t.Run("happy_path", func(t *testing.T) {
		tmp := t.TempDir()
		adminHome := filepath.Join(tmp, "Users", "alice")
		if err := os.MkdirAll(adminHome, 0o755); err != nil {
			t.Fatal(err)
		}
		plistPath := filepath.Join(tmp, "LaunchDaemons", "com.lid-awake.daemon.plist")
		bootPath := filepath.Join(tmp, "db", "daemon.json")

		var events []string
		deps := Deps{
			GOOS:          "darwin",
			GOARCH:        "arm64",
			EUID:          func() int { return 0 },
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

		// Verify bootstrap config points to ~/.lid-awake/state.json (NOT /var/root or /Library/Application Support).
		bootCfg, err := store.LoadBootstrap(bootPath)
		if err != nil {
			t.Fatalf("LoadBootstrap: %v", err)
		}
		wantState := filepath.Join(adminHome, ".lid-awake", "state.json")
		if bootCfg.StatePath != wantState || bootCfg.OwnerUID != 501 || bootCfg.OwnerGID != 20 {
			t.Fatalf("unexpected bootstrap config: %+v", bootCfg)
		}

		// Verify plist contents.
		plistBytes, err := os.ReadFile(plistPath)
		if err != nil {
			t.Fatalf("read plist: %v", err)
		}
		plistStr := string(plistBytes)
		for _, mustContain := range []string{
			DaemonLabel,
			"/opt/homebrew/bin/lid-awake",
			"<string>daemon</string>",
			"<key>RunAtLoad</key>",
			"<key>KeepAlive</key>",
		} {
			if !strings.Contains(plistStr, mustContain) {
				t.Fatalf("plist missing %q:\n%s", mustContain, plistStr)
			}
		}

		// Verify bootout then bootstrap order.
		if len(events) != 2 || events[0] != "bootout:system/"+DaemonLabel || !strings.HasPrefix(events[1], "bootstrap:system:") {
			t.Fatalf("unexpected launchctl sequence: %v", events)
		}
	})
}
