//go:build darwin && integration

package upgrade

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDarwinAtomicBinaryReplaceAndBackupIntegration(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Simulate existing installed binary + external symlink + user ~/.lid-awake/state.json.
	realBin := filepath.Join(binDir, "lid-awake")
	oldContent := []byte("#!/bin/sh\necho old-v0.2.0\n")
	if err := os.WriteFile(realBin, oldContent, 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkBin := filepath.Join(tmp, "lid-awake-link")
	if err := os.Symlink(realBin, symlinkBin); err != nil {
		t.Fatal(err)
	}

	stateDir := filepath.Join(tmp, "home", ".lid-awake")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(stateDir, "state.json")
	origState := []byte(`{"schema_version":1,"enabled":true,"on":"ac"}`)
	if err := os.WriteFile(statePath, origState, 0o600); err != nil {
		t.Fatal(err)
	}

	newContent := []byte("#!/bin/sh\necho new-v0.3.0\n")
	archive := buildTestTarGz(t, map[string][]byte{
		"./lid-awake": newContent,
		"./README.md": []byte("readme"),
		"./LICENSE":   []byte("license"),
	})
	sums := []byte(sha256Hex(archive) + "  lid-awake_v0.3.0_darwin_arm64.tar.gz\n")

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/fimreal/lid-awake/releases/latest":
			_ = json.NewEncoder(w).Encode(Release{
				TagName: "v0.3.0",
				Assets: []ReleaseAsset{
					{Name: "lid-awake_v0.3.0_darwin_arm64.tar.gz", BrowserDownloadURL: srv.URL + "/archive.tar.gz"},
					{Name: "SHA256SUMS", BrowserDownloadURL: srv.URL + "/SHA256SUMS"},
				},
			})
		case "/archive.tar.gz":
			_, _ = w.Write(archive)
		case "/SHA256SUMS":
			_, _ = w.Write(sums)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	u := &Upgrader{
		Source: &GitHubReleaseSource{
			BaseURL:    srv.URL,
			Owner:      DefaultRepoOwner,
			Repo:       DefaultRepoName,
			HTTPClient: srv.Client(),
		},
		Downloader: &HTTPAssetDownloader{HTTPClient: srv.Client()},
		Replacer:   NewOSBinaryReplacer(),
	}

	res, err := u.Run(context.Background(), Options{
		CurrentVersion: "v0.2.0",
		ExecutablePath: symlinkBin,
		GOOS:           "darwin",
		GOARCH:         "arm64",
	})
	if err != nil {
		t.Fatalf("Upgrader.Run failed: %v", err)
	}
	if !res.Upgraded {
		t.Fatalf("expected Upgraded=true, got %+v", res)
	}

	// Verify symlink was resolved to realBin (not overwritten as a regular file at symlinkBin).
	evalReal, _ := filepath.EvalSymlinks(realBin)
	if res.TargetPath != evalReal {
		t.Fatalf("TargetPath = %q, want %q", res.TargetPath, evalReal)
	}
	if linkTarget, err := os.Readlink(symlinkBin); err != nil || linkTarget != realBin {
		t.Fatalf("symlink should remain intact: target=%q err=%v", linkTarget, err)
	}

	// Verify target has new content and executable permission.
	gotNew, err := os.ReadFile(realBin)
	if err != nil || !bytes.Equal(gotNew, newContent) {
		t.Fatalf("target binary mismatch: got=%q err=%v", string(gotNew), err)
	}
	info, err := os.Stat(realBin)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("target binary perm = %o (err=%v), want 0755", info.Mode().Perm(), err)
	}

	// Verify .bak backup preserves exact old binary for rollback.
	gotBak, err := os.ReadFile(res.BackupPath)
	if err != nil || !bytes.Equal(gotBak, oldContent) {
		t.Fatalf("backup binary mismatch: got=%q err=%v", string(gotBak), err)
	}

	// Verify no leftover temp files in binDir.
	entries, err := os.ReadDir(binDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected exactly 2 files in binDir (lid-awake + lid-awake.bak), got %d", len(entries))
	}

	// Verify user state.json is completely untouched.
	gotState, err := os.ReadFile(statePath)
	if err != nil || !bytes.Equal(gotState, origState) {
		t.Fatalf("state.json was modified: got=%q err=%v", string(gotState), err)
	}
}

func TestDarwinReadOnlyDirPermissionErrorIntegration(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses read-only directory permission checks")
	}

	tmp := t.TempDir()
	roDir := filepath.Join(tmp, "ro")
	if err := os.MkdirAll(roDir, 0o755); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(roDir, "lid-awake")
	if err := os.WriteFile(binPath, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(roDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })

	replacer := NewOSBinaryReplacer()
	err := replacer.CheckWritable(binPath)
	ue, ok := AsError(err)
	if !ok || ue.Kind != ErrPermission {
		t.Fatalf("expected ErrPermission on 0555 dir, got %v", err)
	}
}
