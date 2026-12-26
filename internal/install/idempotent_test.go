package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/core"
	"git.epurs.com/agentteams/lid-awake/internal/ipc"
	"git.epurs.com/agentteams/lid-awake/internal/store"
)

func TestDeployDaemonBinarySecurityAndBrewCleanupLifecycle(t *testing.T) {
	t.Run("deploys_to_fixed_root_path_survives_brew_cleanup_and_migrates_on_explicit_install", func(t *testing.T) {
		tmp := t.TempDir()
		adminHome := filepath.Join(tmp, "Users", "alice")
		if err := os.MkdirAll(adminHome, 0o755); err != nil {
			t.Fatal(err)
		}
		daemonRoot := filepath.Join(tmp, "Library")
		appSupportDir := filepath.Join(daemonRoot, "Application Support")
		if err := os.MkdirAll(appSupportDir, 0o755); err != nil {
			t.Fatal(err)
		}
		daemonBin := filepath.Join(appSupportDir, "lid-awake", "lid-awake")
		plistPath := filepath.Join(tmp, "LaunchDaemons", "com.lid-awake.daemon.plist")
		bootPath := filepath.Join(tmp, "db", "daemon.json")

		// Simulate Homebrew Cellar v0.1.6 + opt symlink.
		cellarV1 := writeFakeBinary(t, tmp, "opt/homebrew/Cellar/lid-awake/0.1.6/bin/lid-awake", "binary-v0.1.6")
		optLink := filepath.Join(tmp, "opt/homebrew/opt/lid-awake/bin/lid-awake")
		if err := os.MkdirAll(filepath.Dir(optLink), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(cellarV1, optLink); err != nil {
			t.Fatal(err)
		}

		// Ancestor /Library/Application Support is root:admin (gid 80, mode 0755) on macOS;
		// leaf /Library/Application Support/lid-awake must be root:wheel (gid 0, mode 0755).
		var chowned []string
		statFn := func(fi os.FileInfo) (int, int, bool) {
			if fi.Name() == "Application Support" {
				return 0, 80, true
			}
			return 0, 0, true
		}

		var events []string
		curSrc := cellarV1
		deps := Deps{
			GOOS:             "darwin",
			GOARCH:           "arm64",
			EUID:             func() int { return 0 },
			Display:          &spyDisplay{profile: core.DisplaySleepProfile{AC: 10, Battery: 5}},
			Launchctl:        &spyLaunchctl{events: &events},
			PlistPath:        plistPath,
			DaemonBinaryPath: daemonBin,
			DaemonDirRoot:    daemonRoot,
			BootstrapPath:    bootPath,
			LogPath:          "/var/log/lid-awake.log",
			BinaryPath:       func() (string, error) { return curSrc, nil },
			ResolveAdmin: func() (AdminUser, error) {
				return AdminUser{Username: "alice", UID: 501, GID: 20, HomeDir: adminHome}, nil
			},
			PingDaemon: func(_ context.Context) error { return nil },
			Chown: func(path string, uid, gid int) error {
				chowned = append(chowned, fmt.Sprintf("%s:%d:%d", filepath.Base(path), uid, gid))
				return nil
			},
			StatOwner:    statFn,
			Sleep:        func(_ context.Context, _ time.Duration) error { return nil },
			ReadyTimeout: time.Second,
			PollInterval: 10 * time.Millisecond,
		}

		if _, err := Install(context.Background(), deps); err != nil {
			t.Fatalf("initial Install error: %v", err)
		}

		// Deployed binary matches v0.1.6 with mode 0755.
		deployed, err := os.ReadFile(daemonBin)
		if err != nil {
			t.Fatalf("read deployed daemon binary: %v", err)
		}
		if string(deployed) != "binary-v0.1.6" {
			t.Fatalf("deployed binary = %q, want binary-v0.1.6", string(deployed))
		}
		fi, err := os.Lstat(daemonBin)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm() != DaemonBinaryPerm {
			t.Fatalf("deployed binary mode = %v err=%v, want regular 0755", fi.Mode(), err)
		}

		// Plist ProgramArguments[0] must strictly reference the root-managed fixed path.
		plistBytes, err := os.ReadFile(plistPath)
		if err != nil {
			t.Fatalf("read plist: %v", err)
		}
		prog0, err := ParsePlistProgramArgument0(plistBytes)
		if err != nil {
			t.Fatalf("ParsePlistProgramArgument0: %v", err)
		}
		if prog0 != daemonBin {
			t.Fatalf("plist ProgramArguments[0] = %q, want %q", prog0, daemonBin)
		}

		// Simulate `brew upgrade` installing v0.2.0, switching opt symlink, and `brew cleanup` deleting v0.1.6.
		cellarV2 := writeFakeBinary(t, tmp, "opt/homebrew/Cellar/lid-awake/0.2.0/bin/lid-awake", "binary-v0.2.0")
		_ = os.Remove(optLink)
		if err := os.Symlink(cellarV2, optLink); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(tmp, "opt/homebrew/Cellar/lid-awake/0.1.6")); err != nil {
			t.Fatal(err)
		}

		// After `brew cleanup`, the previously approved root-managed daemon binary is still intact!
		stillDeployed, err := os.ReadFile(daemonBin)
		if err != nil || string(stillDeployed) != "binary-v0.1.6" {
			t.Fatalf("brew cleanup must not disturb root-managed daemon binary: content=%q err=%v", string(stillDeployed), err)
		}

		// Running `--from-brew` sees daemon running at v0.1.6 < CLI v0.2.0: zero writes, reports VersionLag.
		brewDeps := deps
		brewDeps.EUID = func() int { return 501 }
		brewDeps.CurrentVersion = "v0.2.0"
		brewDeps.Launchctl = &spyLaunchctl{loaded: true}
		brewDeps.PingDaemonInfo = func(_ context.Context) (ipc.PingResponse, error) {
			return ipc.PingResponse{Status: "ok", Version: "v0.1.6"}, nil
		}
		res, err := InstallIdempotent(context.Background(), brewDeps, ModeFromBrew)
		if err != nil {
			t.Fatalf("InstallIdempotent(--from-brew) error: %v", err)
		}
		if res.Outcome != OutcomeAlreadyRunning || !res.VersionLag || res.PlistLegacyPath || res.PlistMissing {
			t.Fatalf("unexpected from-brew result: %+v", res)
		}
		// Still v0.1.6 until explicit `sudo lid-awake install`.
		if b, _ := os.ReadFile(daemonBin); string(b) != "binary-v0.1.6" {
			t.Fatalf("from-brew must not overwrite root daemon binary, got %q", string(b))
		}

		// Explicit `sudo lid-awake install` atomically deploys v0.2.0 to fixed root path.
		curSrc = cellarV2
		if _, err := Install(context.Background(), deps); err != nil {
			t.Fatalf("explicit upgrade Install error: %v", err)
		}
		if b, _ := os.ReadFile(daemonBin); string(b) != "binary-v0.2.0" {
			t.Fatalf("expected root daemon binary updated to v0.2.0, got %q", string(b))
		}
		if len(chowned) == 0 {
			t.Fatalf("expected chown to be invoked for root:wheel ownership")
		}
	})

	t.Run("rejects_symlink_in_directory_chain", func(t *testing.T) {
		tmp := t.TempDir()
		daemonRoot := filepath.Join(tmp, "root")
		realTarget := filepath.Join(tmp, "elsewhere")
		_ = os.MkdirAll(daemonRoot, 0o755)
		_ = os.MkdirAll(realTarget, 0o755)
		if err := os.Symlink(realTarget, filepath.Join(daemonRoot, "Application Support")); err != nil {
			t.Fatal(err)
		}
		srcBin := writeFakeBinary(t, tmp, "src/lid-awake", "bin")
		deps := Deps{
			DaemonDirRoot: daemonRoot,
			Chown:         func(string, int, int) error { return nil },
			StatOwner:     rootOwner,
		}
		err := deployDaemonBinary(deps, srcBin, filepath.Join(daemonRoot, "Application Support", "lid-awake", "lid-awake"))
		if err == nil || !strings.Contains(err.Error(), "符号链接") {
			t.Fatalf("expected symlink rejection error, got: %v", err)
		}
	})

	t.Run("rejects_symlink_target_binary", func(t *testing.T) {
		tmp := t.TempDir()
		daemonRoot := filepath.Join(tmp, "root")
		leafDir := filepath.Join(daemonRoot, "lid-awake")
		_ = os.MkdirAll(leafDir, 0o755)
		dstPath := filepath.Join(leafDir, "lid-awake")
		if err := os.Symlink("/bin/sh", dstPath); err != nil {
			t.Fatal(err)
		}
		srcBin := writeFakeBinary(t, tmp, "src/lid-awake", "bin")
		deps := Deps{
			DaemonDirRoot: daemonRoot,
			Chown:         func(string, int, int) error { return nil },
			StatOwner:     rootOwner,
		}
		err := deployDaemonBinary(deps, srcBin, dstPath)
		if err == nil || !strings.Contains(err.Error(), "符号链接") {
			t.Fatalf("expected target symlink rejection error, got: %v", err)
		}
	})

	t.Run("rejects_group_or_world_writable_directory", func(t *testing.T) {
		for _, perm := range []os.FileMode{0o775, 0o777, 0o757} {
			tmp := t.TempDir()
			daemonRoot := filepath.Join(tmp, "root")
			leafDir := filepath.Join(daemonRoot, "lid-awake")
			_ = os.MkdirAll(leafDir, 0o755)
			if err := os.Chmod(leafDir, perm); err != nil {
				t.Fatal(err)
			}
			srcBin := writeFakeBinary(t, tmp, "src/lid-awake", "bin")
			deps := Deps{
				DaemonDirRoot: daemonRoot,
				Chown:         func(string, int, int) error { return nil },
				StatOwner:     rootOwner,
			}
			err := deployDaemonBinary(deps, srcBin, filepath.Join(leafDir, "lid-awake"))
			if err == nil || !strings.Contains(err.Error(), "权限过于宽松") {
				t.Fatalf("perm %04o: expected loose permission rejection, got: %v", perm, err)
			}
		}
	})

	t.Run("rejects_non_root_owner_and_non_wheel_leaf_group", func(t *testing.T) {
		tmp := t.TempDir()
		daemonRoot := filepath.Join(tmp, "root")
		leafDir := filepath.Join(daemonRoot, "lid-awake")
		_ = os.MkdirAll(leafDir, 0o755)
		srcBin := writeFakeBinary(t, tmp, "src/lid-awake", "bin")

		// Non-root UID rejected.
		err := deployDaemonBinary(Deps{
			DaemonDirRoot: daemonRoot,
			Chown:         func(string, int, int) error { return nil },
			StatOwner:     func(os.FileInfo) (int, int, bool) { return 501, 20, true },
		}, srcBin, filepath.Join(leafDir, "lid-awake"))
		if err == nil || !strings.Contains(err.Error(), "非 root") {
			t.Fatalf("expected non-root rejection, got: %v", err)
		}

		// Leaf dir owned by root:admin (gid 80) rejected.
		err = deployDaemonBinary(Deps{
			DaemonDirRoot: daemonRoot,
			Chown:         func(string, int, int) error { return nil },
			StatOwner: func(fi os.FileInfo) (int, int, bool) {
				if fi.Name() == "lid-awake" {
					return 0, 80, true
				}
				return 0, 0, true
			},
		}, srcBin, filepath.Join(leafDir, "lid-awake"))
		if err == nil || !strings.Contains(err.Error(), "非 wheel") {
			t.Fatalf("expected non-wheel leaf group rejection, got: %v", err)
		}
	})

	t.Run("normalizes_stricter_0700_root_wheel_leaf_dir_to_0755", func(t *testing.T) {
		tmp := t.TempDir()
		daemonRoot := filepath.Join(tmp, "root")
		leafDir := filepath.Join(daemonRoot, "lid-awake")
		_ = os.MkdirAll(leafDir, 0o755)
		if err := os.Chmod(leafDir, 0o700); err != nil {
			t.Fatal(err)
		}
		srcBin := writeFakeBinary(t, tmp, "src/lid-awake", "bin-v0.2.0")
		dstPath := filepath.Join(leafDir, "lid-awake")
		err := deployDaemonBinary(Deps{
			DaemonDirRoot: daemonRoot,
			Chown:         func(string, int, int) error { return nil },
			StatOwner:     rootOwner,
		}, srcBin, dstPath)
		if err != nil {
			t.Fatalf("deployDaemonBinary on 0700 root:wheel leaf dir failed: %v", err)
		}
		fi, err := os.Lstat(leafDir)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != DaemonDirPerm {
			t.Fatalf("leaf dir mode = %04o, want normalized %04o", fi.Mode().Perm(), DaemonDirPerm)
		}
	})

	t.Run("preflight_rejection_never_modifies_existing_daemon_json", func(t *testing.T) {
		tmp := t.TempDir()
		adminHome := filepath.Join(tmp, "Users", "alice")
		_ = os.MkdirAll(adminHome, 0o755)
		bootPath := filepath.Join(tmp, "db", "daemon.json")
		origCfg := core.BootstrapConfig{
			SchemaVersion: 1,
			StatePath:     filepath.Join(adminHome, ".lid-awake", "state.json"),
			OwnerUID:      501,
			OwnerGID:      20,
			OwnerHome:     adminHome,
			OwnerUser:     "alice",
			OriginalDisplaySleep: &core.CapturedDisplaySleepProfile{
				AC:      12,
				Battery: 4,
			},
		}
		if err := store.SaveBootstrap(bootPath, origCfg); err != nil {
			t.Fatal(err)
		}
		beforeBytes, err := os.ReadFile(bootPath)
		if err != nil {
			t.Fatal(err)
		}

		// Create a symlink in the deploy target directory chain to force rejection.
		daemonRoot := filepath.Join(tmp, "Library")
		_ = os.MkdirAll(daemonRoot, 0o755)
		realDir := filepath.Join(tmp, "elsewhere")
		_ = os.MkdirAll(realDir, 0o755)
		if err := os.Symlink(realDir, filepath.Join(daemonRoot, "Application Support")); err != nil {
			t.Fatal(err)
		}
		srcBin := writeFakeBinary(t, tmp, "src/lid-awake", "bin-v0.2.0")

		_, err = Install(context.Background(), Deps{
			GOOS:             "darwin",
			GOARCH:           "arm64",
			EUID:             func() int { return 0 },
			Display:          &spyDisplay{profile: core.DisplaySleepProfile{AC: 99, Battery: 99}},
			Launchctl:        &spyLaunchctl{},
			PlistPath:        filepath.Join(tmp, "LaunchDaemons", "com.lid-awake.daemon.plist"),
			DaemonBinaryPath: filepath.Join(daemonRoot, "Application Support", "lid-awake", "lid-awake"),
			DaemonDirRoot:    daemonRoot,
			BootstrapPath:    bootPath,
			BinaryPath:       func() (string, error) { return srcBin, nil },
			ResolveAdmin: func() (AdminUser, error) {
				return AdminUser{Username: "bob", UID: 502, GID: 20, HomeDir: filepath.Join(tmp, "Users", "bob")}, nil
			},
			Chown:     func(string, int, int) error { return nil },
			StatOwner: rootOwner,
		})
		if err == nil || !strings.Contains(err.Error(), "符号链接") {
			t.Fatalf("expected symlink rejection error, got: %v", err)
		}
		afterBytes, err := os.ReadFile(bootPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(beforeBytes, afterBytes) {
			t.Fatalf("preflight deploy rejection must not modify daemon.json:\nbefore=%s\nafter=%s", string(beforeBytes), string(afterBytes))
		}
		if _, statErr := os.Stat(filepath.Join(tmp, "Users", "bob", ".lid-awake")); !os.IsNotExist(statErr) {
			t.Fatalf("preflight deploy rejection must not create new state dir")
		}
	})
}

func TestParsePlistProgramArgument0(t *testing.T) {
	t.Run("standard_generated_plist", func(t *testing.T) {
		plist := GeneratePlist(DefaultDaemonBinaryPath, DefaultLogPath)
		got, err := ParsePlistProgramArgument0([]byte(plist))
		if err != nil {
			t.Fatalf("ParsePlistProgramArgument0 error: %v", err)
		}
		if got != DefaultDaemonBinaryPath {
			t.Fatalf("got %q, want %q", got, DefaultDaemonBinaryPath)
		}
	})

	t.Run("legacy_cellar_path_and_nested_dict_ignored", func(t *testing.T) {
		raw := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
  <key>EnvironmentVariables</key>
  <dict>
    <key>ProgramArguments</key>
    <string>/should/be/ignored</string>
  </dict>
  <key>ProgramArguments</key>
  <array>
    <string>/opt/homebrew/Cellar/lid-awake/0.1.5/bin/lid-awake</string>
    <string>daemon</string>
  </array>
</dict>
</plist>`
		got, err := ParsePlistProgramArgument0([]byte(raw))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "/opt/homebrew/Cellar/lid-awake/0.1.5/bin/lid-awake" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("program_key_fallback", func(t *testing.T) {
		raw := `<plist version="1.0"><dict><key>Program</key><string>/usr/local/bin/lid-awake</string></dict></plist>`
		got, err := ParsePlistProgramArgument0([]byte(raw))
		if err != nil || got != "/usr/local/bin/lid-awake" {
			t.Fatalf("got %q err=%v", got, err)
		}
	})

	t.Run("malformed_or_missing", func(t *testing.T) {
		if _, err := ParsePlistProgramArgument0([]byte(`<plist><dict></dict></plist>`)); err == nil {
			t.Fatal("expected error for missing ProgramArguments")
		}
		if _, err := ParsePlistProgramArgument0([]byte(`not xml`)); err == nil {
			t.Fatal("expected error for invalid xml")
		}
	})
}

func TestExecLaunchctlIsLoadedClassification(t *testing.T) {
	t.Run("loaded", func(t *testing.T) {
		lc := ExecLaunchctl{Runner: stubCmdRunner{out: []byte("system/com.lid-awake.daemon = { state = running }")}}
		ok, err := lc.IsLoaded(context.Background(), "system/"+DaemonLabel)
		if err != nil || !ok {
			t.Fatalf("got ok=%v err=%v, want true, nil", ok, err)
		}
	})

	t.Run("not_loaded_exit_113", func(t *testing.T) {
		lc := ExecLaunchctl{Runner: stubCmdRunner{
			out: []byte("Bad request.\nCould not find service \"com.lid-awake.daemon\" in domain for system\n"),
			err: errors.New("exit status 113"),
		}}
		ok, err := lc.IsLoaded(context.Background(), "system/"+DaemonLabel)
		if ok || !IsServiceNotLoaded(err) {
			t.Fatalf("expected IsServiceNotLoaded=true, got ok=%v err=%v", ok, err)
		}
	})

	t.Run("permission_denied", func(t *testing.T) {
		lc := ExecLaunchctl{Runner: stubCmdRunner{
			out: []byte("Operation not permitted"),
			err: errors.New("exit status 1"),
		}}
		ok, err := lc.IsLoaded(context.Background(), "system/"+DaemonLabel)
		if ok || !IsProbePermissionDenied(err) {
			t.Fatalf("expected IsProbePermissionDenied=true, got ok=%v err=%v", ok, err)
		}
	})

	t.Run("context_timeout", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		lc := ExecLaunchctl{Runner: stubCmdRunner{err: context.DeadlineExceeded}}
		ok, err := lc.IsLoaded(ctx, "system/"+DaemonLabel)
		if ok || !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context error, got ok=%v err=%v", ok, err)
		}
	})
}

func TestInstallIdempotentPriorityMatrix(t *testing.T) {
	newMatrixEnv := func(t *testing.T) (string, string, string, string, string, *int, *[]string) {
		t.Helper()
		tmp := t.TempDir()
		adminHome := filepath.Join(tmp, "Users", "alice")
		_ = os.MkdirAll(filepath.Join(adminHome, store.StateDirName), 0o700)
		plistPath := filepath.Join(tmp, "LaunchDaemons", "com.lid-awake.daemon.plist")
		daemonRoot := filepath.Join(tmp, "Library")
		_ = os.MkdirAll(filepath.Join(daemonRoot, "Application Support"), 0o755)
		daemonBin := filepath.Join(daemonRoot, "Application Support", "lid-awake", "lid-awake")
		bootPath := filepath.Join(tmp, "db", "daemon.json")
		srcBin := writeFakeBinary(t, tmp, "opt/homebrew/bin/lid-awake", "bin-v0.2.0")
		writes := 0
		var events []string
		return adminHome, plistPath, daemonBin, daemonRoot, bootPath + "|" + srcBin, &writes, &events
	}

	t.Run("P0_skip_env_skips_from_brew_only_with_zero_probes_and_writes", func(t *testing.T) {
		for _, envCase := range []struct {
			key, val string
		}{
			{EnvHomebrewSkipInstall, "1"},
			{EnvHomebrewSkipInstall, "true"},
			{EnvHomebrewSkipInstall, "YES"},
			{EnvHomebrewSkipInstall, " true "},
			{EnvSkipBrewInstall, "1"},
		} {
			var events []string
			pingCalled := false
			deps := Deps{
				GOOS:   "darwin",
				GOARCH: "arm64",
				EUID:   func() int { return 0 },
				Launchctl: &spyLaunchctl{
					events: &events,
					loaded: false,
				},
				PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
					pingCalled = true
					return ipc.PingResponse{}, ipc.ErrDaemonUnavailable
				},
				Getenv: func(k string) string {
					if k == envCase.key {
						return envCase.val
					}
					return ""
				},
			}
			res, err := InstallIdempotent(context.Background(), deps, ModeFromBrew)
			if err != nil || res.Outcome != OutcomeSkippedEnv {
				t.Fatalf("%s=%q: got outcome=%q err=%v", envCase.key, envCase.val, res.Outcome, err)
			}
			if len(events) != 0 || pingCalled {
				t.Fatalf("%s=%q: expected zero probes/actions, events=%v ping=%v", envCase.key, envCase.val, events, pingCalled)
			}

			// --idempotent must NOT be skipped by Homebrew skip env vars.
			deps.EUID = func() int { return 501 }
			deps.Launchctl = &spyLaunchctl{isLoadedErr: ErrServiceNotLoaded}
			_, idempErr := InstallIdempotent(context.Background(), deps, ModeIdempotent)
			var exitErr *ExitError
			if !errors.As(idempErr, &exitErr) || exitErr.Code != 3 {
				t.Fatalf("%s=%q: --idempotent must ignore brew skip env and exit 3 as non-root, got %v", envCase.key, envCase.val, idempErr)
			}
		}
	})

	t.Run("P1_either_probe_active_skips_with_zero_writes_even_as_root_or_missing_plist_or_conflict", func(t *testing.T) {
		cases := []struct {
			name            string
			euid            int
			launchdLoaded   bool
			launchdErr      error
			pingResp        ipc.PingResponse
			pingErr         error
			writePlistPath  string // "" = missing plist
			cliVersion      string
			wantVersionLag  bool
			wantPlistMiss   bool
			wantLegacyPath  bool
			wantConflict    bool
		}{
			{
				name:           "both_active_non_root_current",
				euid:           501,
				launchdLoaded:  true,
				pingResp:       ipc.PingResponse{Status: "ok", Version: "v0.2.0"},
				writePlistPath: "FIXED",
				cliVersion:     "v0.2.0",
			},
			{
				name:           "both_active_root_missing_plist_still_zero_writes",
				euid:           0,
				launchdLoaded:  true,
				pingResp:       ipc.PingResponse{Status: "ok", Version: "v0.2.0"},
				writePlistPath: "",
				cliVersion:     "v0.2.0",
				wantPlistMiss:  true,
			},
			{
				name:           "both_active_legacy_cellar_plist_and_version_lag",
				euid:           501,
				launchdLoaded:  true,
				pingResp:       ipc.PingResponse{Status: "ok", Version: "v0.1.6"},
				writePlistPath: "/opt/homebrew/Cellar/lid-awake/0.1.6/bin/lid-awake",
				cliVersion:     "v0.2.0",
				wantVersionLag: true,
				wantLegacyPath: true,
			},
			{
				name:           "legacy_usr_local_bin_plist",
				euid:           501,
				launchdLoaded:  true,
				pingResp:       ipc.PingResponse{Status: "ok", Version: "v0.2.0"},
				writePlistPath: "/usr/local/bin/lid-awake",
				cliVersion:     "v0.2.0",
				wantLegacyPath: true,
			},
			{
				name:           "conflict_launchd_active_ping_inactive_as_root",
				euid:           0,
				launchdLoaded:  true,
				pingErr:        ipc.ErrDaemonUnavailable,
				writePlistPath: "FIXED",
				cliVersion:     "v0.2.0",
				wantConflict:   true,
			},
			{
				name:           "conflict_launchd_inactive_ping_active_as_root",
				euid:           0,
				launchdErr:     ErrServiceNotLoaded,
				pingResp:       ipc.PingResponse{Status: "ok", Version: "v0.1.6"},
				writePlistPath: "FIXED",
				cliVersion:     "v0.2.0",
				wantVersionLag: true,
				wantConflict:   true,
			},
			{
				name:           "conflict_launchd_active_ping_unknown_still_P1",
				euid:           0,
				launchdLoaded:  true,
				pingErr:        context.DeadlineExceeded,
				writePlistPath: "FIXED",
				cliVersion:     "v0.2.0",
				wantConflict:   true,
			},
			{
				name:           "conflict_launchd_unknown_ping_active_still_P1",
				euid:           0,
				launchdErr:     errors.New("launchctl error"),
				pingResp:       ipc.PingResponse{Status: "ok", Version: "v0.2.0"},
				writePlistPath: "FIXED",
				cliVersion:     "v0.2.0",
				wantConflict:   true,
			},
		}

		for _, tc := range cases {
			for _, mode := range []InstallMode{ModeFromBrew, ModeIdempotent} {
				t.Run(fmt.Sprintf("%s_mode_%d", tc.name, mode), func(t *testing.T) {
					adminHome, plistPath, daemonBin, daemonRoot, paths, writes, events := newMatrixEnv(t)
					parts := strings.Split(paths, "|")
					bootPath, srcBin := parts[0], parts[1]

					// Create disabled state.json to assert P1 never flips enabled=false -> true.
					statePath := filepath.Join(adminHome, store.StateDirName, store.StateFileName)
					st := core.DefaultState(time.Now().UTC())
					st.Enabled = false
					if err := store.NewFileStateStore(statePath, -1, -1).Save(st); err != nil {
						t.Fatal(err)
					}

					if tc.writePlistPath != "" {
						prog := tc.writePlistPath
						if prog == "FIXED" {
							prog = daemonBin
						}
						_ = os.MkdirAll(filepath.Dir(plistPath), 0o755)
						_ = os.WriteFile(plistPath, []byte(GeneratePlist(prog, DefaultLogPath)), 0o644)
					}

					lc := &spyLaunchctl{
						events:      events,
						loaded:      tc.launchdLoaded,
						isLoadedErr: tc.launchdErr,
					}
					deps := Deps{
						GOOS:             "darwin",
						GOARCH:           "arm64",
						EUID:             func() int { return tc.euid },
						Launchctl:        lc,
						PlistPath:        plistPath,
						DaemonBinaryPath: daemonBin,
						DaemonDirRoot:    daemonRoot,
						BootstrapPath:    bootPath,
						CurrentVersion:   tc.cliVersion,
						BinaryPath:       func() (string, error) { return srcBin, nil },
						PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
							return tc.pingResp, tc.pingErr
						},
						WriteFile: func(p string, data []byte, perm os.FileMode) error {
							*writes++
							return os.WriteFile(p, data, perm)
						},
						StatOwner: rootOwner,
					}

					res, err := InstallIdempotent(context.Background(), deps, mode)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					if res.Outcome != OutcomeAlreadyRunning {
						t.Fatalf("outcome = %q, want %q", res.Outcome, OutcomeAlreadyRunning)
					}
					if res.VersionLag != tc.wantVersionLag || res.PlistMissing != tc.wantPlistMiss ||
						res.PlistLegacyPath != tc.wantLegacyPath || res.ProbeConflict != tc.wantConflict {
						t.Fatalf("advisories = %+v, want lag=%v miss=%v legacy=%v conflict=%v",
							res, tc.wantVersionLag, tc.wantPlistMiss, tc.wantLegacyPath, tc.wantConflict)
					}
					// Strictly zero writes and zero bootout/bootstrap!
					if *writes != 0 {
						t.Fatalf("expected 0 WriteFile calls, got %d", *writes)
					}
					for _, ev := range *events {
						if strings.HasPrefix(ev, "bootout:") || strings.HasPrefix(ev, "bootstrap:") {
							t.Fatalf("P1 must never call bootout/bootstrap, got events: %v", *events)
						}
					}
					if _, statErr := os.Stat(daemonBin); !os.IsNotExist(statErr) {
						t.Fatalf("P1 must not create daemon binary")
					}
					if _, statErr := os.Stat(bootPath); !os.IsNotExist(statErr) {
						t.Fatalf("P1 must not create daemon.json")
					}
					afterState, err := store.ReadState(statePath)
					if err != nil || afterState.Enabled {
						t.Fatalf("P1 must preserve enabled=false in state.json: st=%+v err=%v", afterState, err)
					}
				})
			}
		}
	})

	t.Run("P2_unknown_state_fails_safe_with_zero_writes", func(t *testing.T) {
		cases := []struct {
			name          string
			launchdErr    error
			pingResp      ipc.PingResponse
			pingErr       error
			wantIdempCode int
		}{
			{
				name:          "launchd_timeout_ping_inactive",
				launchdErr:    context.DeadlineExceeded,
				pingErr:       ipc.ErrDaemonUnavailable,
				wantIdempCode: 1,
			},
			{
				name:          "launchd_inactive_ping_timeout",
				launchdErr:    ErrServiceNotLoaded,
				pingErr:       context.DeadlineExceeded,
				wantIdempCode: 1,
			},
			{
				name:          "launchd_inactive_ping_dial_eio",
				launchdErr:    ErrServiceNotLoaded,
				pingErr:       fmt.Errorf("dial /var/run/lid-awake.sock: %w", syscall.EIO),
				wantIdempCode: 1,
			},
			{
				name:          "launchd_inactive_ping_empty_status",
				launchdErr:    ErrServiceNotLoaded,
				pingResp:      ipc.PingResponse{Status: ""},
				pingErr:       nil,
				wantIdempCode: 1,
			},
			{
				name:          "launchd_inactive_ping_non_ok_status",
				launchdErr:    ErrServiceNotLoaded,
				pingResp:      ipc.PingResponse{Status: "degraded"},
				pingErr:       nil,
				wantIdempCode: 1,
			},
			{
				name:          "launchd_eacces_ping_inactive",
				launchdErr:    fmt.Errorf("launchctl print: %w", syscall.EACCES),
				pingErr:       ipc.ErrDaemonUnavailable,
				wantIdempCode: 3,
			},
			{
				name:          "launchd_inactive_ping_unauthorized",
				launchdErr:    ErrServiceNotLoaded,
				pingErr:       &ipc.RemoteError{Code: ipc.ErrCodeUnauthorized, Message: "unauthorized peer"},
				wantIdempCode: 3,
			},
			{
				name:          "launchd_runtime_ping_eperm",
				launchdErr:    errors.New("exec error"),
				pingErr:       fmt.Errorf("dial: %w", syscall.EPERM),
				wantIdempCode: 3,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, plistPath, daemonBin, daemonRoot, paths, writes, events := newMatrixEnv(t)
				parts := strings.Split(paths, "|")
				bootPath, srcBin := parts[0], parts[1]

				deps := Deps{
					GOOS:             "darwin",
					GOARCH:           "arm64",
					EUID:             func() int { return 0 }, // even as root, unknown MUST fail-safe!
					Launchctl:        &spyLaunchctl{events: events, isLoadedErr: tc.launchdErr},
					PlistPath:        plistPath,
					DaemonBinaryPath: daemonBin,
					DaemonDirRoot:    daemonRoot,
					BootstrapPath:    bootPath,
					BinaryPath:       func() (string, error) { return srcBin, nil },
					PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
						return tc.pingResp, tc.pingErr
					},
					WriteFile: func(p string, data []byte, perm os.FileMode) error {
						*writes++
						return os.WriteFile(p, data, perm)
					},
					StatOwner: rootOwner,
				}

				// --from-brew degrades cleanly with exit 0 (nil error) and zero writes.
				res, err := InstallIdempotent(context.Background(), deps, ModeFromBrew)
				if err != nil || res.Outcome != OutcomeUnknownDegraded {
					t.Fatalf("--from-brew got outcome=%q err=%v, want unknown-degraded nil", res.Outcome, err)
				}
				// --idempotent returns exact exit code (3 for perm, 1 for timeout/runtime/dial EIO/empty status).
				_, err = InstallIdempotent(context.Background(), deps, ModeIdempotent)
				var exitErr *ExitError
				if !errors.As(err, &exitErr) || exitErr.Code != tc.wantIdempCode {
					t.Fatalf("--idempotent got err=%v, want exit code %d", err, tc.wantIdempCode)
				}
				if *writes != 0 {
					t.Fatalf("P2 must perform 0 writes, got %d", *writes)
				}
				for _, ev := range *events {
					if strings.HasPrefix(ev, "bootout:") || strings.HasPrefix(ev, "bootstrap:") {
						t.Fatalf("P2 must never bootout/bootstrap, got %v", *events)
					}
				}
				if _, statErr := os.Stat(daemonBin); !os.IsNotExist(statErr) {
					t.Fatalf("P2 must not create daemon binary")
				}
				if _, statErr := os.Stat(bootPath); !os.IsNotExist(statErr) {
					t.Fatalf("P2 must not create daemon.json")
				}
			})
		}
	})

	t.Run("P3_both_inactive_non_root_never_installs_after_uninstall", func(t *testing.T) {
		_, plistPath, daemonBin, daemonRoot, paths, writes, events := newMatrixEnv(t)
		parts := strings.Split(paths, "|")
		bootPath, srcBin := parts[0], parts[1]

		deps := Deps{
			GOOS:             "darwin",
			GOARCH:           "arm64",
			EUID:             func() int { return 501 },
			Launchctl:        &spyLaunchctl{events: events, isLoadedErr: ErrServiceNotLoaded},
			PlistPath:        plistPath,
			DaemonBinaryPath: daemonBin,
			DaemonDirRoot:    daemonRoot,
			BootstrapPath:    bootPath,
			BinaryPath:       func() (string, error) { return srcBin, nil },
			PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
				return ipc.PingResponse{}, ipc.ErrDaemonUnavailable
			},
			WriteFile: func(p string, data []byte, perm os.FileMode) error {
				*writes++
				return os.WriteFile(p, data, perm)
			},
		}

		// After `sudo lid-awake uninstall`, subsequent `brew upgrade` triggers `--from-brew` as non-root:
		// must NOT reinstall LaunchDaemon, must return OutcomeNeedsSudo with exit 0.
		res, err := InstallIdempotent(context.Background(), deps, ModeFromBrew)
		if err != nil || res.Outcome != OutcomeNeedsSudo {
			t.Fatalf("--from-brew non-root got outcome=%q err=%v", res.Outcome, err)
		}
		// `--idempotent` as non-root returns exit code 3.
		_, err = InstallIdempotent(context.Background(), deps, ModeIdempotent)
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 3 {
			t.Fatalf("--idempotent non-root got err=%v, want exit 3", err)
		}
		if *writes != 0 {
			t.Fatalf("non-root P3 must perform 0 writes, got %d", *writes)
		}
	})

	t.Run("P3_both_inactive_unsupported_platform", func(t *testing.T) {
		deps := Deps{
			GOOS:      "linux",
			GOARCH:    "amd64",
			EUID:      func() int { return 0 },
			Launchctl: &spyLaunchctl{isLoadedErr: ErrServiceNotLoaded},
			PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
				return ipc.PingResponse{}, ipc.ErrDaemonUnavailable
			},
		}
		res, err := InstallIdempotent(context.Background(), deps, ModeFromBrew)
		if err != nil || res.Outcome != OutcomeUnsupportedPlatform {
			t.Fatalf("--from-brew unsupported got outcome=%q err=%v", res.Outcome, err)
		}
		_, err = InstallIdempotent(context.Background(), deps, ModeIdempotent)
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 3 {
			t.Fatalf("--idempotent unsupported got err=%v, want exit 3", err)
		}
	})

	t.Run("P3_both_inactive_root_runs_standard_install_with_eio_retry_and_reinstall_protection", func(t *testing.T) {
		adminHome, plistPath, daemonBin, daemonRoot, paths, _, events := newMatrixEnv(t)
		parts := strings.Split(paths, "|")
		bootPath, srcBin := parts[0], parts[1]

		// Pre-populate daemon.json with original_display_sleep to verify reinstall protection still holds.
		if err := store.SaveBootstrap(bootPath, core.BootstrapConfig{
			SchemaVersion: 1,
			StatePath:     filepath.Join(adminHome, store.StateDirName, store.StateFileName),
			OwnerUID:      501,
			OwnerGID:      20,
			OwnerHome:     adminHome,
			OwnerUser:     "alice",
			OriginalDisplaySleep: &core.CapturedDisplaySleepProfile{
				AC:      12,
				Battery: 4,
			},
		}); err != nil {
			t.Fatal(err)
		}

		eioErr := errors.New("launchctl bootstrap failed: exit status 5 (output: Bootstrap failed: 5: Input/output error)")
		lc := &spyLaunchctl{
			events:        events,
			isLoadedErr:   ErrServiceNotLoaded,
			bootstrapErrs: []error{eioErr, nil},
		}
		pingCalls := 0
		deps := Deps{
			GOOS:             "darwin",
			GOARCH:           "arm64",
			EUID:             func() int { return 0 },
			Display:          &spyDisplay{profile: core.DisplaySleepProfile{AC: 1, Battery: 1}},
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
			PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
				pingCalls++
				if pingCalls == 1 {
					return ipc.PingResponse{}, ipc.ErrDaemonUnavailable // initial probe: inactive
				}
				return ipc.PingResponse{Status: "ok", Version: "v0.2.0"}, nil // post-bootstrap ready wait
			},
			Chown:        func(_ string, _, _ int) error { return nil },
			StatOwner:    rootOwner,
			Sleep:        func(_ context.Context, _ time.Duration) error { return nil },
			ReadyTimeout: time.Second,
			PollInterval: 10 * time.Millisecond,
		}

		res, err := InstallIdempotent(context.Background(), deps, ModeIdempotent)
		if err != nil || res.Outcome != OutcomeInstalled || res.Admin.Username != "alice" {
			t.Fatalf("P3 root install got outcome=%q admin=%+v err=%v", res.Outcome, res.Admin, err)
		}
		if b, err := os.ReadFile(daemonBin); err != nil || string(b) != "bin-v0.2.0" {
			t.Fatalf("expected deployed binary, got %q err=%v", string(b), err)
		}
		bootCfg, err := store.LoadBootstrap(bootPath)
		if err != nil || bootCfg.OriginalDisplaySleep == nil || bootCfg.OriginalDisplaySleep.AC != 12 || bootCfg.OriginalDisplaySleep.Battery != 4 {
			t.Fatalf("original_display_sleep not preserved: %+v err=%v", bootCfg, err)
		}
	})

	t.Run("P3_root_install_failure_degrades_under_from_brew_and_fails_under_idempotent", func(t *testing.T) {
		var stderr bytes.Buffer
		deps := Deps{
			GOOS:      "darwin",
			GOARCH:    "arm64",
			EUID:      func() int { return 0 },
			Launchctl: &spyLaunchctl{isLoadedErr: ErrServiceNotLoaded},
			PingDaemonInfo: func(_ context.Context) (ipc.PingResponse, error) {
				return ipc.PingResponse{}, ipc.ErrDaemonUnavailable
			},
			ResolveAdmin: func() (AdminUser, error) {
				return AdminUser{}, &ExitError{Code: 3, Err: errors.New("no sudo user")}
			},
			Stderr: &stderr,
		}

		res, err := InstallIdempotent(context.Background(), deps, ModeFromBrew)
		if err != nil || res.Outcome != OutcomeInstallFailedDegraded || res.InstallErr == nil {
			t.Fatalf("--from-brew root failure must degrade to nil error, got outcome=%q err=%v", res.Outcome, err)
		}
		_, err = InstallIdempotent(context.Background(), deps, ModeIdempotent)
		var exitErr *ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 3 {
			t.Fatalf("--idempotent root failure must return ExitError 3, got %v", err)
		}
	})
}
