package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/ipc"
	"git.epurs.com/agentteams/lid-awake/internal/upgrade"
	"git.epurs.com/agentteams/lid-awake/internal/version"
)

// UpgradeDeps allows tests to inject mock/httptest sources, replacers, platform, and version info.
type UpgradeDeps struct {
	Source         upgrade.ReleaseSource
	Downloader     upgrade.AssetDownloader
	Replacer       upgrade.BinaryReplacer
	Daemon         upgrade.DaemonChecker
	CurrentVersion string
	CurrentCommit  string
	ExecutablePath string
	GOOS           string
	GOARCH         string
}

type udsDaemonChecker struct {
	socketPath string
}

func (c udsDaemonChecker) IsDaemonRunning(ctx context.Context) bool {
	if c.socketPath == "" {
		return false
	}
	pingCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	_, err := ipc.NewClient(c.socketPath).Ping(pingCtx)
	if err == nil {
		return true
	}
	// If the socket responded with an IPC error (e.g. unauthorized), daemon is still running.
	return !ipc.IsDaemonUnavailable(err)
}

func (a *App) cmdUpgrade(ctx context.Context, args []string) int {
	var targetTag string
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			_, _ = io.WriteString(a.Stdout, localizedHelp(CurrentLanguage(), "upgrade", upgradeHelp))
			return ExitOK
		}
		if strings.HasPrefix(arg, "-") {
			_, _ = fmt.Fprintf(a.Stderr, "参数错误：upgrade 不支持参数 %q。用法：lid-awake upgrade [tag]\n", arg)
			return ExitInvalidArg
		}
		if targetTag != "" {
			_, _ = fmt.Fprintln(a.Stderr, "参数错误：upgrade 最多接受一个版本标签参数。用法：lid-awake upgrade [tag]")
			return ExitInvalidArg
		}
		targetTag = arg
	}

	if err := upgrade.ValidateTag(targetTag); err != nil {
		_, _ = fmt.Fprintf(a.Stderr, "参数错误：%v\n", err)
		return ExitInvalidArg
	}

	ua := "lid-awake/" + version.Version
	deps := UpgradeDeps{}
	if a.UpgradeDeps != nil {
		deps = *a.UpgradeDeps
	}
	if deps.Source == nil {
		deps.Source = upgrade.NewGitHubReleaseSource(ua, os.Getenv("GITHUB_TOKEN"))
	}
	if deps.Downloader == nil {
		deps.Downloader = upgrade.NewHTTPAssetDownloader(ua)
	}
	if deps.Replacer == nil {
		deps.Replacer = upgrade.NewOSBinaryReplacer()
	}
	if deps.Daemon == nil {
		deps.Daemon = udsDaemonChecker{socketPath: a.socketPath()}
	}
	if deps.ExecutablePath == "" {
		deps.ExecutablePath = a.Executable
	}

	u := &upgrade.Upgrader{
		Source:     deps.Source,
		Downloader: deps.Downloader,
		Replacer:   deps.Replacer,
		Daemon:     deps.Daemon,
	}

	res, err := u.Run(ctx, upgrade.Options{
		TargetTag:      targetTag,
		CurrentVersion: deps.CurrentVersion,
		CurrentCommit:  deps.CurrentCommit,
		ExecutablePath: deps.ExecutablePath,
		GOOS:           deps.GOOS,
		GOARCH:         deps.GOARCH,
	})
	if err != nil {
		return a.handleUpgradeError(targetTag, err)
	}

	a.printUpgradeResult(res, targetTag != "")
	return ExitOK
}

func (a *App) printUpgradeResult(res upgrade.Result, explicitTag bool) {
	switch res.Decision {
	case version.DecisionUpToDate:
		if explicitTag {
			_, _ = fmt.Fprintf(a.Stdout, "当前已是目标版本 %s，无需重复下载。\n", res.TargetTag)
		} else {
			_, _ = fmt.Fprintf(a.Stdout, "当前已是最新版本（%s），无需更新。\n", res.TargetTag)
		}
		return
	case version.DecisionAheadOfLatest:
		_, _ = fmt.Fprintf(a.Stdout, "当前版本（%s）已高于最新 Release（%s），未执行降级。如需切换至指定版本，请运行：lid-awake upgrade %s\n",
			res.CurrentVersion, res.TargetTag, res.TargetTag)
		return
	}

	action := "升级"
	if res.Decision == version.DecisionDowngrade {
		action = "降级"
	}

	if res.Decision == version.DecisionDowngrade {
		a.warn("正在执行降级：这会安装较旧版本，若需恢复请使用 upgrade <tag>。")
	}

	_, _ = fmt.Fprintf(a.Stdout, "✓ 已完成%s：%s -> %s\n", action, res.CurrentVersion, res.TargetTag)
	_, _ = fmt.Fprintf(a.Stdout, "二进制路径：%s\n", res.TargetPath)
	_, _ = fmt.Fprintf(a.Stdout, "SHA256 校验：通过（%s）\n", res.SHA256)
	if res.BackupPath != "" {
		_, _ = fmt.Fprintf(a.Stdout, "旧版本备份：%s（回滚命令：mv %s %s）\n", res.BackupPath, res.BackupPath, res.TargetPath)
	}
	_, _ = fmt.Fprintln(a.Stdout, "用户配置保留：~/.lid-awake 配置与状态未修改。")

	if res.DaemonRunning {
		a.warn("检测到后台服务正在运行，仍会继续使用旧版二进制；升级后需要手动重启服务。")
		_, _ = fmt.Fprintln(a.Stdout, "")
		_, _ = fmt.Fprintln(a.Stdout, "注意：检测到后台服务正在运行（仍执行旧版二进制）。本次升级采用原子替换且不会自动执行 install 或重启服务；")
		_, _ = fmt.Fprintln(a.Stdout, "升级完成后请按需手动重启后台服务以切换至新版本：")
		_, _ = fmt.Fprintln(a.Stdout, "  sudo launchctl kickstart -k system/com.lid-awake.daemon")
		_, _ = fmt.Fprintln(a.Stdout, "  或：sudo lid-awake install")
	}

	a.warn("GitHub Release 产物目前未正式签名/未公证（仅 ad-hoc 签名）；首次运行可能被 macOS Gatekeeper 拦截。")
	_, _ = fmt.Fprintln(a.Stdout, "")
	_, _ = fmt.Fprintln(a.Stdout, "签名提示：首次运行如被 macOS Gatekeeper 拦截，请在 Finder 中右键打开，或在终端执行：")
	_, _ = fmt.Fprintf(a.Stdout, "  xattr -d com.apple.quarantine %s\n", res.TargetPath)
}

func (a *App) warn(message string) {
	_, _ = fmt.Fprintf(a.Stderr, "警告：%s\n", message)
}

func (a *App) handleUpgradeError(targetTag string, err error) int {
	ue, ok := upgrade.AsError(err)
	if !ok {
		_, _ = fmt.Fprintf(a.Stderr, "升级失败：%v\n", err)
		return ExitRuntime
	}

	tagSuffix := ""
	if targetTag != "" {
		tagSuffix = " " + targetTag
	}

	switch ue.Kind {
	case upgrade.ErrInvalidTag:
		_, _ = fmt.Fprintf(a.Stderr, "参数错误：%s。用法：lid-awake upgrade [tag]\n", ue.Message)
		return ExitInvalidArg
	case upgrade.ErrUnsupportedPlatform:
		_, _ = fmt.Fprintf(a.Stderr, "环境不支持：%s\n", ue.Message)
		return ExitEnvOrPerm
	case upgrade.ErrHomebrew:
		_, _ = fmt.Fprintf(a.Stderr, "%s\n", ue.Message)
		return ExitEnvOrPerm
	case upgrade.ErrPermission:
		_, _ = fmt.Fprintf(a.Stderr, "权限不足：无法写入 %s。请使用管理员权限运行：sudo lid-awake upgrade%s\n", ue.Path, tagSuffix)
		return ExitEnvOrPerm
	case upgrade.ErrNetwork:
		_, _ = fmt.Fprintf(a.Stderr, "查询或下载 GitHub Release 失败（%s）。请检查网络连接或稍后重试。\n", ue.Message)
		return ExitRuntime
	case upgrade.ErrNotFound:
		_, _ = fmt.Fprintf(a.Stderr, "%s。请确认版本号或查看 https://github.com/fimreal/lid-awake/releases 。\n", ue.Message)
		return ExitRuntime
	case upgrade.ErrRateLimit:
		_, _ = fmt.Fprintf(a.Stderr, "%s。请稍后重试，或设置 GITHUB_TOKEN 环境变量后重试。\n", ue.Message)
		return ExitRuntime
	case upgrade.ErrAPI:
		_, _ = fmt.Fprintf(a.Stderr, "查询 GitHub Release 失败（%s）。请稍后重试或查看 https://github.com/fimreal/lid-awake/releases 。\n", ue.Message)
		return ExitRuntime
	case upgrade.ErrNoAsset:
		_, _ = fmt.Fprintf(a.Stderr, "Release %s 缺少适配产物 %s 或 SHA256SUMS，请检查 https://github.com/fimreal/lid-awake/releases 确认发布资产。\n", ue.Tag, ue.Asset)
		return ExitRuntime
	case upgrade.ErrChecksumMismatch:
		_, _ = fmt.Fprintf(a.Stderr, "校验失败：%s（已中止替换，当前二进制未修改）。请重新尝试或手动核验 Release 页面。\n", ue.Message)
		return ExitRuntime
	case upgrade.ErrExtract:
		_, _ = fmt.Fprintf(a.Stderr, "解包产物失败：%s（已中止替换，当前二进制未修改）。\n", ue.Message)
		return ExitRuntime
	default:
		_, _ = fmt.Fprintf(a.Stderr, "升级失败：%s\n", ue.Message)
		return ExitRuntime
	}
}
