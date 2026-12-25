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
	lang := CurrentLanguage()
	m := catalogFor(lang)
	var targetTag string
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			txt, _ := CommandHelpFor(lang, "upgrade")
			_, _ = io.WriteString(a.Stdout, txt)
			return ExitOK
		}
		if strings.HasPrefix(arg, "-") {
			_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeUnsupportedArgFmt, arg)
			return ExitInvalidArg
		}
		if targetTag != "" {
			_, _ = fmt.Fprintln(a.Stderr, m.ErrUpgradeTooManyArgs)
			return ExitInvalidArg
		}
		targetTag = arg
	}

	if err := upgrade.ValidateTag(targetTag); err != nil {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeInvalidTagFmt, err)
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
	m := currentCatalog()
	switch res.Decision {
	case version.DecisionUpToDate:
		if explicitTag {
			_, _ = fmt.Fprintf(a.Stdout, m.MsgUpgradeAlreadyTargetFmt, res.TargetTag)
		} else {
			_, _ = fmt.Fprintf(a.Stdout, m.MsgUpgradeAlreadyLatestFmt, res.TargetTag)
		}
		return
	case version.DecisionAheadOfLatest:
		_, _ = fmt.Fprintf(a.Stdout, m.MsgUpgradeAheadOfLatestFmt,
			res.CurrentVersion, res.TargetTag, res.TargetTag)
		return
	}

	action := m.UpgradeActionUpgrade
	if res.Decision == version.DecisionDowngrade {
		action = m.UpgradeActionDowngrade
	}

	if res.Decision == version.DecisionDowngrade {
		a.warn(m.WarnUpgradeDowngrade)
	}

	_, _ = fmt.Fprintf(a.Stdout, m.MsgUpgradeDoneFmt, action, res.CurrentVersion, res.TargetTag)
	_, _ = fmt.Fprintf(a.Stdout, m.MsgUpgradeBinaryPathFmt, res.TargetPath)
	_, _ = fmt.Fprintf(a.Stdout, m.MsgUpgradeSHA256OKFmt, res.SHA256)
	if res.BackupPath != "" {
		_, _ = fmt.Fprintf(a.Stdout, m.MsgUpgradeBackupFmt, res.BackupPath, res.BackupPath, res.TargetPath)
	}
	_, _ = fmt.Fprintln(a.Stdout, m.MsgUpgradeConfigPreserved)

	if res.DaemonRunning {
		a.warn(m.WarnUpgradeDaemonRunning)
		_, _ = fmt.Fprintln(a.Stdout, "")
		_, _ = fmt.Fprintln(a.Stdout, m.MsgUpgradeDaemonNoticeLine1)
		_, _ = fmt.Fprintln(a.Stdout, m.MsgUpgradeDaemonNoticeLine2)
		_, _ = fmt.Fprintln(a.Stdout, "  sudo launchctl kickstart -k system/com.lid-awake.daemon")
		_, _ = fmt.Fprintln(a.Stdout, m.MsgUpgradeDaemonAltInstall)
	}

	a.warn(m.WarnUpgradeGatekeeper)
	_, _ = fmt.Fprintln(a.Stdout, "")
	_, _ = fmt.Fprintln(a.Stdout, m.MsgUpgradeGatekeeperHint)
	_, _ = fmt.Fprintf(a.Stdout, "  xattr -d com.apple.quarantine %s\n", res.TargetPath)
}

func (a *App) warn(message string) {
	m := currentCatalog()
	_, _ = fmt.Fprintf(a.Stderr, m.WarnPrefix, message)
}

func (a *App) handleUpgradeError(targetTag string, err error) int {
	m := currentCatalog()
	ue, ok := upgrade.AsError(err)
	if !ok {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeFailedFmt, err)
		return ExitRuntime
	}

	tagSuffix := ""
	if targetTag != "" {
		tagSuffix = " " + targetTag
	}

	switch ue.Kind {
	case upgrade.ErrInvalidTag:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeInvalidTagDetailFmt, ue.Message)
		return ExitInvalidArg
	case upgrade.ErrUnsupportedPlatform:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeUnsupportedPlatFmt, ue.Message)
		return ExitEnvOrPerm
	case upgrade.ErrHomebrew:
		if ue.Path != "" {
			_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeHomebrewFmt, ue.Path)
		} else {
			_, _ = fmt.Fprintf(a.Stderr, "%s\n", ue.Message)
		}
		return ExitEnvOrPerm
	case upgrade.ErrPermission:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradePermissionFmt, ue.Path, tagSuffix)
		return ExitEnvOrPerm
	case upgrade.ErrNetwork:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeNetworkFmt, ue.Message)
		return ExitRuntime
	case upgrade.ErrNotFound:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeNotFoundFmt, ue.Message)
		return ExitRuntime
	case upgrade.ErrRateLimit:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeRateLimitFmt, ue.Message)
		return ExitRuntime
	case upgrade.ErrAPI:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeAPIFmt, ue.Message)
		return ExitRuntime
	case upgrade.ErrNoAsset:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeNoAssetFmt, ue.Tag, ue.Asset)
		return ExitRuntime
	case upgrade.ErrChecksumMismatch:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeChecksumFmt, ue.Message)
		return ExitRuntime
	case upgrade.ErrExtract:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeExtractFmt, ue.Message)
		return ExitRuntime
	default:
		_, _ = fmt.Fprintf(a.Stderr, m.ErrUpgradeFailedFmt, ue.Message)
		return ExitRuntime
	}
}
