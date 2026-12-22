package upgrade

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"git.epurs.com/agentteams/lid-awake/internal/version"
)

const (
	DefaultRepoOwner  = "fimreal"
	DefaultRepoName   = "lid-awake"
	DefaultAPIBaseURL = "https://api.github.com"

	ChecksumsAssetName = "SHA256SUMS"
	BinaryName         = "lid-awake"

	SupportedOS   = "darwin"
	SupportedArch = "arm64"

	MaxChecksumsBytes = 1 << 20   // 1 MiB
	MaxArchiveBytes   = 100 << 20 // 100 MiB
	MaxBinaryBytes    = 100 << 20 // 100 MiB
)

// ArchiveAssetName returns the GitHub Release tarball filename aligned with QEST-249.
func ArchiveAssetName(tag, goos, goarch string) string {
	return fmt.Sprintf("lid-awake_%s_%s_%s.tar.gz", tag, goos, goarch)
}

// Release represents the relevant subset of a GitHub Release response.
type Release struct {
	TagName         string         `json:"tag_name"`
	Name            string         `json:"name"`
	TargetCommitish string         `json:"target_commitish"`
	HTMLURL         string         `json:"html_url"`
	Assets          []ReleaseAsset `json:"assets"`
}

// FindAsset returns the first asset with the exact given name.
func (r Release) FindAsset(name string) (ReleaseAsset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return ReleaseAsset{}, false
}

// ReleaseAsset describes a downloadable file attached to a GitHub Release.
type ReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// ReplaceResult records paths involved in an atomic binary replacement.
type ReplaceResult struct {
	TargetPath string
	BackupPath string
}

// ReleaseSource queries release metadata (latest or by tag) from GitHub Releases.
type ReleaseSource interface {
	LatestRelease(ctx context.Context) (Release, error)
	ReleaseByTag(ctx context.Context, tag string) (Release, error)
}

// AssetDownloader downloads release archives and SHA256SUMS files.
type AssetDownloader interface {
	Download(ctx context.Context, url string, maxBytes int64) ([]byte, error)
}

// BinaryReplacer resolves target binary path, checks write permissions,
// backs up the old binary, and atomically replaces it with the new binary.
type BinaryReplacer interface {
	Resolve(exePath string) (resolvedPath string, err error)
	CheckWritable(resolvedPath string) error
	Replace(resolvedPath string, newBinary []byte) (ReplaceResult, error)
}

// DaemonChecker detects whether the local LaunchDaemon is currently running.
type DaemonChecker interface {
	IsDaemonRunning(ctx context.Context) bool
}

// Options configures a single upgrade execution.
type Options struct {
	TargetTag      string // empty means latest release
	CurrentVersion string
	CurrentCommit  string
	ExecutablePath string
	GOOS           string
	GOARCH         string
}

// Result summarizes the outcome of an upgrade run.
type Result struct {
	Decision       version.UpgradeDecision
	CurrentVersion string
	TargetTag      string
	ReleaseURL     string
	AssetName      string
	SHA256         string
	TargetPath     string
	BackupPath     string
	DaemonRunning  bool
	Upgraded       bool
}

// ErrorKind classifies upgrade failures for stable CLI exit codes and actionable hints.
type ErrorKind string

const (
	ErrInvalidTag          ErrorKind = "invalid_tag"
	ErrUnsupportedPlatform ErrorKind = "unsupported_platform"
	ErrHomebrew            ErrorKind = "homebrew_managed"
	ErrPermission          ErrorKind = "permission_denied"
	ErrNetwork             ErrorKind = "network_error"
	ErrNotFound            ErrorKind = "release_not_found"
	ErrRateLimit           ErrorKind = "api_rate_limit"
	ErrAPI                 ErrorKind = "api_error"
	ErrNoAsset             ErrorKind = "missing_asset"
	ErrChecksumMismatch    ErrorKind = "checksum_mismatch"
	ErrExtract             ErrorKind = "extract_error"
	ErrReplace             ErrorKind = "replace_error"
)

// Error is a typed upgrade error carrying classification and optional details.
type Error struct {
	Kind    ErrorKind
	Message string
	Path    string
	Tag     string
	Asset   string
	Cause   error
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return string(e.Kind)
}

func (e *Error) Unwrap() error {
	return e.Cause
}

// AsError extracts a typed *Error from err if present.
func AsError(err error) (*Error, bool) {
	var ue *Error
	if errors.As(err, &ue) {
		return ue, true
	}
	return nil, false
}

// ValidateTag ensures a user-provided release tag is safe for API path interpolation.
func ValidateTag(tag string) error {
	if tag == "" {
		return nil
	}
	if strings.TrimSpace(tag) != tag {
		return &Error{Kind: ErrInvalidTag, Tag: tag, Message: fmt.Sprintf("无效版本号 %q（不能包含前后空白）", tag)}
	}
	if strings.Contains(tag, "..") || strings.ContainsAny(tag, "/\\?#% \t\r\n") {
		return &Error{Kind: ErrInvalidTag, Tag: tag, Message: fmt.Sprintf("无效版本号 %q（仅允许合法 Git tag 字符，如 v0.2.0）", tag)}
	}
	for _, r := range tag {
		if r < 0x20 || r == 0x7f {
			return &Error{Kind: ErrInvalidTag, Tag: tag, Message: fmt.Sprintf("无效版本号 %q（包含控制字符）", tag)}
		}
	}
	return nil
}
