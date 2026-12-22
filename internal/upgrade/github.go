package upgrade

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultAPITimeout      = 15 * time.Second
	defaultDownloadTimeout = 120 * time.Second
)

// GitHubReleaseSource fetches releases from the GitHub Releases REST API.
type GitHubReleaseSource struct {
	BaseURL    string
	Owner      string
	Repo       string
	Token      string
	UserAgent  string
	HTTPClient *http.Client
}

// NewGitHubReleaseSource constructs a GitHubReleaseSource for fimreal/lid-awake.
func NewGitHubReleaseSource(userAgent, token string) *GitHubReleaseSource {
	return &GitHubReleaseSource{
		BaseURL:    DefaultAPIBaseURL,
		Owner:      DefaultRepoOwner,
		Repo:       DefaultRepoName,
		Token:      token,
		UserAgent:  userAgent,
		HTTPClient: &http.Client{Timeout: defaultAPITimeout},
	}
}

func (s *GitHubReleaseSource) baseURL() string {
	if s.BaseURL != "" {
		return strings.TrimRight(s.BaseURL, "/")
	}
	return DefaultAPIBaseURL
}

func (s *GitHubReleaseSource) owner() string {
	if s.Owner != "" {
		return s.Owner
	}
	return DefaultRepoOwner
}

func (s *GitHubReleaseSource) repo() string {
	if s.Repo != "" {
		return s.Repo
	}
	return DefaultRepoName
}

func (s *GitHubReleaseSource) client() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return &http.Client{Timeout: defaultAPITimeout}
}

func (s *GitHubReleaseSource) userAgent() string {
	if s.UserAgent != "" {
		return s.UserAgent
	}
	return "lid-awake"
}

// LatestRelease queries /repos/{owner}/{repo}/releases/latest.
func (s *GitHubReleaseSource) LatestRelease(ctx context.Context) (Release, error) {
	endpoint := fmt.Sprintf("%s/repos/%s/%s/releases/latest", s.baseURL(), s.owner(), s.repo())
	return s.fetchRelease(ctx, endpoint, "")
}

// ReleaseByTag queries /repos/{owner}/{repo}/releases/tags/{tag}.
func (s *GitHubReleaseSource) ReleaseByTag(ctx context.Context, tag string) (Release, error) {
	if err := ValidateTag(tag); err != nil {
		return Release{}, err
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/releases/tags/%s", s.baseURL(), s.owner(), s.repo(), url.PathEscape(tag))
	return s.fetchRelease(ctx, endpoint, tag)
}

func (s *GitHubReleaseSource) fetchRelease(ctx context.Context, endpoint, tag string) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Release{}, &Error{Kind: ErrAPI, Tag: tag, Message: "构造 GitHub API 请求失败", Cause: err}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", s.userAgent())
	if s.Token != "" {
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}

	resp, err := s.client().Do(req)
	if err != nil {
		return Release{}, &Error{Kind: ErrNetwork, Tag: tag, Message: fmt.Sprintf("无法连接 GitHub API：%v", err), Cause: err}
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if readErr != nil {
		return Release{}, &Error{Kind: ErrNetwork, Tag: tag, Message: fmt.Sprintf("读取 GitHub API 响应失败：%v", readErr), Cause: readErr}
	}

	if resp.StatusCode != http.StatusOK {
		return Release{}, classifyAPIError(resp, body, tag)
	}

	var rel Release
	if err := json.Unmarshal(body, &rel); err != nil {
		return Release{}, &Error{Kind: ErrAPI, Tag: tag, Message: fmt.Sprintf("解析 GitHub Release JSON 失败：%v", err), Cause: err}
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return Release{}, &Error{Kind: ErrAPI, Tag: tag, Message: "GitHub Release 响应缺少 tag_name"}
	}
	return rel, nil
}

func classifyAPIError(resp *http.Response, body []byte, tag string) error {
	var apiMsg struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &apiMsg)
	detail := strings.TrimSpace(apiMsg.Message)
	if detail == "" {
		detail = resp.Status
	}

	switch resp.StatusCode {
	case http.StatusNotFound:
		if tag != "" {
			return &Error{Kind: ErrNotFound, Tag: tag, Message: fmt.Sprintf("未找到 Release 版本 %s（HTTP 404）", tag)}
		}
		return &Error{Kind: ErrNotFound, Message: "未找到可用的 GitHub Release（HTTP 404）"}
	case http.StatusTooManyRequests:
		return &Error{Kind: ErrRateLimit, Tag: tag, Message: fmt.Sprintf("GitHub API 请求受限（HTTP 429：%s）", detail)}
	case http.StatusForbidden:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" || strings.Contains(strings.ToLower(detail), "rate limit") {
			return &Error{Kind: ErrRateLimit, Tag: tag, Message: fmt.Sprintf("GitHub API 速率受限（HTTP 403：%s）", detail)}
		}
		return &Error{Kind: ErrAPI, Tag: tag, Message: fmt.Sprintf("GitHub API 拒绝访问（HTTP 403：%s）", detail)}
	default:
		return &Error{Kind: ErrAPI, Tag: tag, Message: fmt.Sprintf("GitHub API 返回异常（HTTP %d：%s）", resp.StatusCode, detail)}
	}
}

// HTTPAssetDownloader downloads release asset bytes over HTTP(S).
type HTTPAssetDownloader struct {
	UserAgent  string
	HTTPClient *http.Client
}

// NewHTTPAssetDownloader returns a default HTTPAssetDownloader.
func NewHTTPAssetDownloader(userAgent string) *HTTPAssetDownloader {
	return &HTTPAssetDownloader{
		UserAgent:  userAgent,
		HTTPClient: &http.Client{Timeout: defaultDownloadTimeout},
	}
}

func (d *HTTPAssetDownloader) client() *http.Client {
	if d.HTTPClient != nil {
		return d.HTTPClient
	}
	return &http.Client{Timeout: defaultDownloadTimeout}
}

func (d *HTTPAssetDownloader) userAgent() string {
	if d.UserAgent != "" {
		return d.UserAgent
	}
	return "lid-awake"
}

// Download fetches url and enforces maxBytes to guard against unexpectedly huge payloads.
func (d *HTTPAssetDownloader) Download(ctx context.Context, downloadURL string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, &Error{Kind: ErrAPI, Message: fmt.Sprintf("无效下载地址：%v", err), Cause: err}
	}
	req.Header.Set("User-Agent", d.userAgent())

	resp, err := d.client().Do(req)
	if err != nil {
		return nil, &Error{Kind: ErrNetwork, Message: fmt.Sprintf("下载产物失败：%v", err), Cause: err}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, &Error{Kind: ErrAPI, Message: fmt.Sprintf("下载产物返回 HTTP %d（%s）", resp.StatusCode, resp.Status)}
	}

	if maxBytes <= 0 {
		maxBytes = MaxArchiveBytes
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, &Error{Kind: ErrNetwork, Message: fmt.Sprintf("读取下载数据失败：%v", err), Cause: err}
	}
	if int64(len(data)) > maxBytes {
		return nil, &Error{Kind: ErrAPI, Message: fmt.Sprintf("下载文件超过大小限制（%d 字节）", maxBytes)}
	}
	return data, nil
}
