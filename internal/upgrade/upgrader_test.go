package upgrade

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"git.epurs.com/agentteams/lid-awake/internal/version"
)

func buildTestTarGz(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range entries {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o755,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write tar header %s: %v", name, err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatalf("write tar body %s: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buf.Bytes()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type mockReplacer struct {
	resolvedPath string
	resolveErr   error
	writableErr  error
	replaceErr   error
	replacedData []byte
	replaceCalls int
}

func (m *mockReplacer) Resolve(exePath string) (string, error) {
	if m.resolveErr != nil {
		return "", m.resolveErr
	}
	if m.resolvedPath != "" {
		return m.resolvedPath, nil
	}
	return exePath, nil
}

func (m *mockReplacer) CheckWritable(_ string) error {
	return m.writableErr
}

func (m *mockReplacer) Replace(resolvedPath string, newBinary []byte) (ReplaceResult, error) {
	m.replaceCalls++
	if m.replaceErr != nil {
		return ReplaceResult{}, m.replaceErr
	}
	m.replacedData = append([]byte(nil), newBinary...)
	return ReplaceResult{
		TargetPath: resolvedPath,
		BackupPath: resolvedPath + ".bak",
	}, nil
}

type mockDaemonChecker struct {
	running bool
}

func (m mockDaemonChecker) IsDaemonRunning(_ context.Context) bool {
	return m.running
}

func TestParseAndVerifySHA256SUMS(t *testing.T) {
	archive := []byte("fake-tar-gz-payload")
	goodHash := sha256Hex(archive)
	sums := []byte("# comment\n" + strings.ToUpper(goodHash) + "  *./lid-awake_v0.2.0_darwin_arm64.tar.gz\n")

	exp, act, err := VerifySHA256(archive, sums, "lid-awake_v0.2.0_darwin_arm64.tar.gz")
	if err != nil {
		t.Fatalf("VerifySHA256 unexpected error: %v", err)
	}
	if exp != goodHash || act != goodHash {
		t.Fatalf("hashes = (%s, %s), want %s", exp, act, goodHash)
	}

	// Mismatch
	_, _, err = VerifySHA256([]byte("tampered"), sums, "lid-awake_v0.2.0_darwin_arm64.tar.gz")
	ue, ok := AsError(err)
	if !ok || ue.Kind != ErrChecksumMismatch {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}

	// Missing asset entry
	_, _, err = VerifySHA256(archive, sums, "lid-awake_v0.9.9_darwin_arm64.tar.gz")
	ue, ok = AsError(err)
	if !ok || ue.Kind != ErrChecksumMismatch {
		t.Fatalf("expected ErrChecksumMismatch for missing entry, got %v", err)
	}
}

func TestExtractBinaryFromTarGz(t *testing.T) {
	wantBin := []byte("#!/bin/sh\necho new-binary\n")

	for _, entryName := range []string{"lid-awake", "./lid-awake", "lid-awake/lid-awake"} {
		archive := buildTestTarGz(t, map[string][]byte{
			entryName:   wantBin,
			"README.md": []byte("readme"),
		})
		got, err := ExtractBinaryFromTarGz(archive, BinaryName, MaxBinaryBytes)
		if err != nil {
			t.Fatalf("entry %q failed: %v", entryName, err)
		}
		if !bytes.Equal(got, wantBin) {
			t.Fatalf("entry %q content mismatch", entryName)
		}
	}

	// Reject path traversal.
	evilArchive := buildTestTarGz(t, map[string][]byte{
		"../lid-awake": wantBin,
	})
	if _, err := ExtractBinaryFromTarGz(evilArchive, BinaryName, MaxBinaryBytes); err == nil {
		t.Fatalf("expected error on path traversal")
	} else if ue, ok := AsError(err); !ok || ue.Kind != ErrExtract {
		t.Fatalf("expected ErrExtract, got %v", err)
	}

	// Reject absolute path.
	absArchive := buildTestTarGz(t, map[string][]byte{
		"/usr/local/bin/lid-awake": wantBin,
	})
	if _, err := ExtractBinaryFromTarGz(absArchive, BinaryName, MaxBinaryBytes); err == nil {
		t.Fatalf("expected error on absolute path")
	}

	// Missing binary.
	missingArchive := buildTestTarGz(t, map[string][]byte{
		"README.md": []byte("only readme"),
	})
	if _, err := ExtractBinaryFromTarGz(missingArchive, BinaryName, MaxBinaryBytes); err == nil {
		t.Fatalf("expected error when binary missing")
	}

	// Corrupt gzip.
	if _, err := ExtractBinaryFromTarGz([]byte("not-gzip"), BinaryName, MaxBinaryBytes); err == nil {
		t.Fatalf("expected error on corrupt gzip")
	}
}

func TestIsHomebrewManaged(t *testing.T) {
	yesCases := [][2]string{
		{"/opt/homebrew/bin/lid-awake", "/opt/homebrew/Cellar/lid-awake/0.2.0/bin/lid-awake"},
		{"/usr/local/bin/lid-awake", "/usr/local/Cellar/lid-awake/0.2.0/bin/lid-awake"},
		{"/opt/homebrew/opt/lid-awake/bin/lid-awake", "/opt/homebrew/opt/lid-awake/bin/lid-awake"},
		{"/custom/brew/Cellar/lid-awake/0.2.0/bin/lid-awake", "/custom/brew/Cellar/lid-awake/0.2.0/bin/lid-awake"},
	}
	for _, tc := range yesCases {
		if !IsHomebrewManaged(tc[0], tc[1]) {
			t.Fatalf("expected IsHomebrewManaged(%q, %q) = true", tc[0], tc[1])
		}
	}

	noCases := [][2]string{
		{"/usr/local/bin/lid-awake", "/usr/local/bin/lid-awake"},
		{"/Users/alice/.local/bin/lid-awake", "/Users/alice/.local/bin/lid-awake"},
		{"/tmp/lid-awake", "/private/tmp/lid-awake"},
	}
	for _, tc := range noCases {
		if IsHomebrewManaged(tc[0], tc[1]) {
			t.Fatalf("expected IsHomebrewManaged(%q, %q) = false", tc[0], tc[1])
		}
	}
}

func TestUpgraderWithHTTPTestServer(t *testing.T) {
	newBin := []byte("mock-macho-binary-v0.3.0")
	archiveV3 := buildTestTarGz(t, map[string][]byte{
		"./lid-awake": newBin,
		"./README.md": []byte("readme"),
		"./LICENSE":   []byte("license"),
	})
	sumsV3 := []byte(sha256Hex(archiveV3) + "  lid-awake_v0.3.0_darwin_arm64.tar.gz\n")

	oldBin := []byte("mock-macho-binary-v0.2.0")
	archiveV2 := buildTestTarGz(t, map[string][]byte{
		"./lid-awake": oldBin,
	})
	sumsV2 := []byte(sha256Hex(archiveV2) + "  lid-awake_v0.2.0_darwin_arm64.tar.gz\n")

	var downloadCount atomic.Int32
	var gotAuthHeader atomic.Value

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/fimreal/lid-awake/releases/latest":
			gotAuthHeader.Store(r.Header.Get("Authorization"))
			_ = json.NewEncoder(w).Encode(Release{
				TagName:         "v0.3.0",
				TargetCommitish: "main",
				HTMLURL:         "https://github.com/fimreal/lid-awake/releases/tag/v0.3.0",
				Assets: []ReleaseAsset{
					{Name: "lid-awake_v0.3.0_darwin_arm64.tar.gz", BrowserDownloadURL: srv.URL + "/dl/v0.3.0.tar.gz"},
					{Name: "SHA256SUMS", BrowserDownloadURL: srv.URL + "/dl/v0.3.0.sums"},
				},
			})
		case "/repos/fimreal/lid-awake/releases/tags/v0.2.0":
			_ = json.NewEncoder(w).Encode(Release{
				TagName:         "v0.2.0",
				TargetCommitish: "main",
				HTMLURL:         "https://github.com/fimreal/lid-awake/releases/tag/v0.2.0",
				Assets: []ReleaseAsset{
					{Name: "lid-awake_v0.2.0_darwin_arm64.tar.gz", BrowserDownloadURL: srv.URL + "/dl/v0.2.0.tar.gz"},
					{Name: "SHA256SUMS", BrowserDownloadURL: srv.URL + "/dl/v0.2.0.sums"},
				},
			})
		case "/repos/fimreal/lid-awake/releases/tags/v0.9.9-missing":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		case "/repos/fimreal/lid-awake/releases/tags/v0.9.9-ratelimit":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
		case "/repos/fimreal/lid-awake/releases/tags/v0.9.9-noasset":
			_ = json.NewEncoder(w).Encode(Release{
				TagName: "v0.9.9-noasset",
				Assets:  []ReleaseAsset{{Name: "SHA256SUMS", BrowserDownloadURL: srv.URL + "/dl/v0.3.0.sums"}},
			})
		case "/repos/fimreal/lid-awake/releases/tags/v0.9.9-badhash":
			_ = json.NewEncoder(w).Encode(Release{
				TagName: "v0.9.9-badhash",
				Assets: []ReleaseAsset{
					{Name: "lid-awake_v0.9.9-badhash_darwin_arm64.tar.gz", BrowserDownloadURL: srv.URL + "/dl/v0.3.0.tar.gz"},
					{Name: "SHA256SUMS", BrowserDownloadURL: srv.URL + "/dl/bad.sums"},
				},
			})
		case "/dl/v0.3.0.tar.gz":
			downloadCount.Add(1)
			_, _ = w.Write(archiveV3)
		case "/dl/v0.3.0.sums":
			downloadCount.Add(1)
			_, _ = w.Write(sumsV3)
		case "/dl/v0.2.0.tar.gz":
			downloadCount.Add(1)
			_, _ = w.Write(archiveV2)
		case "/dl/v0.2.0.sums":
			downloadCount.Add(1)
			_, _ = w.Write(sumsV2)
		case "/dl/bad.sums":
			downloadCount.Add(1)
			_, _ = w.Write([]byte("0000000000000000000000000000000000000000000000000000000000000000  lid-awake_v0.9.9-badhash_darwin_arm64.tar.gz\n"))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	newSource := func(token string) *GitHubReleaseSource {
		return &GitHubReleaseSource{
			BaseURL:    srv.URL,
			Owner:      DefaultRepoOwner,
			Repo:       DefaultRepoName,
			Token:      token,
			UserAgent:  "lid-awake/test",
			HTTPClient: srv.Client(),
		}
	}
	newDownloader := func() *HTTPAssetDownloader {
		return &HTTPAssetDownloader{
			UserAgent:  "lid-awake/test",
			HTTPClient: srv.Client(),
		}
	}

	t.Run("latest_upgrade_happy_path_with_daemon_running", func(t *testing.T) {
		downloadCount.Store(0)
		rep := &mockReplacer{resolvedPath: "/usr/local/bin/lid-awake"}
		u := &Upgrader{
			Source:     newSource("test-secret-token"),
			Downloader: newDownloader(),
			Replacer:   rep,
			Daemon:     mockDaemonChecker{running: true},
		}
		res, err := u.Run(context.Background(), Options{
			CurrentVersion: "v0.2.0",
			CurrentCommit:  "1111111",
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if !res.Upgraded || res.Decision != version.DecisionUpgrade || res.TargetTag != "v0.3.0" {
			t.Fatalf("unexpected result: %+v", res)
		}
		if !res.DaemonRunning || res.BackupPath != "/usr/local/bin/lid-awake.bak" {
			t.Fatalf("expected DaemonRunning=true and .bak backup, got %+v", res)
		}
		if !bytes.Equal(rep.replacedData, newBin) {
			t.Fatalf("replaced binary bytes mismatch")
		}
		if downloadCount.Load() != 2 {
			t.Fatalf("downloadCount = %d, want 2 (SHA256SUMS + archive)", downloadCount.Load())
		}
		if gotAuthHeader.Load() != "Bearer test-secret-token" {
			t.Fatalf("expected Bearer auth header, got %v", gotAuthHeader.Load())
		}
	})

	t.Run("already_up_to_date_skips_download", func(t *testing.T) {
		downloadCount.Store(0)
		rep := &mockReplacer{resolvedPath: "/usr/local/bin/lid-awake"}
		u := &Upgrader{
			Source:     newSource(""),
			Downloader: newDownloader(),
			Replacer:   rep,
		}
		res, err := u.Run(context.Background(), Options{
			CurrentVersion: "v0.3.0",
			CurrentCommit:  "2222222",
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if res.Upgraded || res.Decision != version.DecisionUpToDate {
			t.Fatalf("expected up-to-date, got %+v", res)
		}
		if downloadCount.Load() != 0 || rep.replaceCalls != 0 {
			t.Fatalf("must not download or replace when up to date (dl=%d rep=%d)", downloadCount.Load(), rep.replaceCalls)
		}
	})

	t.Run("ahead_of_latest_skips_download", func(t *testing.T) {
		downloadCount.Store(0)
		rep := &mockReplacer{resolvedPath: "/usr/local/bin/lid-awake"}
		u := &Upgrader{Source: newSource(""), Downloader: newDownloader(), Replacer: rep}
		res, err := u.Run(context.Background(), Options{
			CurrentVersion: "v0.4.0",
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if res.Upgraded || res.Decision != version.DecisionAheadOfLatest || downloadCount.Load() != 0 {
			t.Fatalf("expected ahead-of-latest without download, got %+v (dl=%d)", res, downloadCount.Load())
		}
	})

	t.Run("explicit_tag_downgrade_rollback", func(t *testing.T) {
		downloadCount.Store(0)
		rep := &mockReplacer{resolvedPath: "/usr/local/bin/lid-awake"}
		u := &Upgrader{Source: newSource(""), Downloader: newDownloader(), Replacer: rep}
		res, err := u.Run(context.Background(), Options{
			TargetTag:      "v0.2.0",
			CurrentVersion: "v0.3.0",
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if !res.Upgraded || res.Decision != version.DecisionDowngrade || !bytes.Equal(rep.replacedData, oldBin) {
			t.Fatalf("expected downgrade to v0.2.0, got %+v", res)
		}
	})

	t.Run("checksum_mismatch_aborts_before_replace", func(t *testing.T) {
		rep := &mockReplacer{resolvedPath: "/usr/local/bin/lid-awake"}
		u := &Upgrader{Source: newSource(""), Downloader: newDownloader(), Replacer: rep}
		_, err := u.Run(context.Background(), Options{
			TargetTag:      "v0.9.9-badhash",
			CurrentVersion: "v0.2.0",
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		ue, ok := AsError(err)
		if !ok || ue.Kind != ErrChecksumMismatch || rep.replaceCalls != 0 {
			t.Fatalf("expected ErrChecksumMismatch and 0 replace calls, got err=%v calls=%d", err, rep.replaceCalls)
		}
	})

	t.Run("missing_asset_returns_err_no_asset", func(t *testing.T) {
		rep := &mockReplacer{resolvedPath: "/usr/local/bin/lid-awake"}
		u := &Upgrader{Source: newSource(""), Downloader: newDownloader(), Replacer: rep}
		_, err := u.Run(context.Background(), Options{
			TargetTag:      "v0.9.9-noasset",
			CurrentVersion: "v0.2.0",
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		ue, ok := AsError(err)
		if !ok || ue.Kind != ErrNoAsset {
			t.Fatalf("expected ErrNoAsset, got %v", err)
		}
	})

	t.Run("not_found_and_rate_limit", func(t *testing.T) {
		rep := &mockReplacer{resolvedPath: "/usr/local/bin/lid-awake"}
		u := &Upgrader{Source: newSource(""), Downloader: newDownloader(), Replacer: rep}

		_, err := u.Run(context.Background(), Options{
			TargetTag:      "v0.9.9-missing",
			CurrentVersion: "v0.2.0",
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if ue, ok := AsError(err); !ok || ue.Kind != ErrNotFound {
			t.Fatalf("expected ErrNotFound, got %v", err)
		}

		_, err = u.Run(context.Background(), Options{
			TargetTag:      "v0.9.9-ratelimit",
			CurrentVersion: "v0.2.0",
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if ue, ok := AsError(err); !ok || ue.Kind != ErrRateLimit {
			t.Fatalf("expected ErrRateLimit, got %v", err)
		}
	})

	t.Run("permission_denied_aborts_before_download", func(t *testing.T) {
		downloadCount.Store(0)
		rep := &mockReplacer{
			resolvedPath: "/usr/local/bin/lid-awake",
			writableErr:  &Error{Kind: ErrPermission, Path: "/usr/local/bin", Message: "denied"},
		}
		u := &Upgrader{Source: newSource(""), Downloader: newDownloader(), Replacer: rep}
		_, err := u.Run(context.Background(), Options{
			CurrentVersion: "v0.2.0",
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if ue, ok := AsError(err); !ok || ue.Kind != ErrPermission {
			t.Fatalf("expected ErrPermission, got %v", err)
		}
		if downloadCount.Load() != 0 || rep.replaceCalls != 0 {
			t.Fatalf("expected 0 downloads on permission preflight failure, got dl=%d", downloadCount.Load())
		}
	})

	t.Run("homebrew_installation_rejected_before_network", func(t *testing.T) {
		rep := &mockReplacer{resolvedPath: "/opt/homebrew/Cellar/lid-awake/0.2.0/bin/lid-awake"}
		u := &Upgrader{Source: newSource(""), Downloader: newDownloader(), Replacer: rep}
		_, err := u.Run(context.Background(), Options{
			CurrentVersion: "v0.2.0",
			ExecutablePath: "/opt/homebrew/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if ue, ok := AsError(err); !ok || ue.Kind != ErrHomebrew {
			t.Fatalf("expected ErrHomebrew, got %v", err)
		}
	})

	t.Run("unsupported_platform_rejected", func(t *testing.T) {
		u := &Upgrader{Source: newSource(""), Downloader: newDownloader(), Replacer: &mockReplacer{}}
		_, err := u.Run(context.Background(), Options{
			CurrentVersion: "v0.2.0",
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "linux",
			GOARCH:         "amd64",
		})
		if ue, ok := AsError(err); !ok || ue.Kind != ErrUnsupportedPlatform {
			t.Fatalf("expected ErrUnsupportedPlatform, got %v", err)
		}
	})

	t.Run("network_error_unreachable", func(t *testing.T) {
		deadSrv := httptest.NewServer(http.NotFoundHandler())
		deadURL := deadSrv.URL
		deadSrv.Close()

		src := &GitHubReleaseSource{BaseURL: deadURL, HTTPClient: deadSrv.Client()}
		u := &Upgrader{
			Source:     src,
			Downloader: newDownloader(),
			Replacer:   &mockReplacer{resolvedPath: "/usr/local/bin/lid-awake"},
		}
		_, err := u.Run(context.Background(), Options{
			CurrentVersion: "v0.2.0",
			ExecutablePath: "/usr/local/bin/lid-awake",
			GOOS:           "darwin",
			GOARCH:         "arm64",
		})
		if ue, ok := AsError(err); !ok || ue.Kind != ErrNetwork {
			t.Fatalf("expected ErrNetwork, got %v", err)
		}
	})
}
