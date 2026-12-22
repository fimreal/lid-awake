package upgrade

import (
	"context"
	"fmt"
	"runtime"

	"git.epurs.com/agentteams/lid-awake/internal/version"
)

// Upgrader orchestrates checking, downloading, verifying, and atomically replacing lid-awake.
type Upgrader struct {
	Source     ReleaseSource
	Downloader AssetDownloader
	Replacer   BinaryReplacer
	Daemon     DaemonChecker
}

// Run executes the full self-upgrade workflow according to spec section 3.3.7.
func (u *Upgrader) Run(ctx context.Context, opts Options) (Result, error) {
	if err := ValidateTag(opts.TargetTag); err != nil {
		return Result{}, err
	}

	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	if goos != SupportedOS || goarch != SupportedArch {
		return Result{}, &Error{
			Kind:    ErrUnsupportedPlatform,
			Message: fmt.Sprintf("当前平台 %s/%s 暂不支持自更新（GitHub Release 仅提供 %s/%s 构建）", goos, goarch, SupportedOS, SupportedArch),
		}
	}

	replacer := u.Replacer
	if replacer == nil {
		replacer = NewOSBinaryReplacer()
	}

	resolvedPath, err := replacer.Resolve(opts.ExecutablePath)
	if err != nil {
		return Result{}, err
	}
	if IsHomebrewManaged(opts.ExecutablePath, resolvedPath) {
		return Result{}, &Error{
			Kind:    ErrHomebrew,
			Path:    resolvedPath,
			Message: fmt.Sprintf("检测到当前 lid-awake 通过 Homebrew 安装（%s），请使用 brew upgrade lid-awake 升级。", resolvedPath),
		}
	}

	if u.Source == nil {
		return Result{}, &Error{Kind: ErrAPI, Message: "内部错误：未配置 ReleaseSource"}
	}
	if u.Downloader == nil {
		return Result{}, &Error{Kind: ErrAPI, Message: "内部错误：未配置 AssetDownloader"}
	}

	curVersion := opts.CurrentVersion
	if curVersion == "" {
		curVersion = version.Version
	}
	curCommit := opts.CurrentCommit
	if curCommit == "" {
		curCommit = version.Commit
	}

	explicitTag := opts.TargetTag != ""
	var rel Release
	if explicitTag {
		rel, err = u.Source.ReleaseByTag(ctx, opts.TargetTag)
	} else {
		rel, err = u.Source.LatestRelease(ctx)
	}
	if err != nil {
		return Result{}, err
	}

	decision := version.CompareForUpgrade(curVersion, curCommit, rel.TagName, rel.TargetCommitish, explicitTag)
	res := Result{
		Decision:       decision,
		CurrentVersion: curVersion,
		TargetTag:      rel.TagName,
		ReleaseURL:     rel.HTMLURL,
		TargetPath:     resolvedPath,
	}

	if decision == version.DecisionUpToDate || decision == version.DecisionAheadOfLatest {
		return res, nil
	}

	// Match assets aligned with QEST-249 (.github/workflows/release.yml).
	archiveName := ArchiveAssetName(rel.TagName, goos, goarch)
	archiveAsset, ok := rel.FindAsset(archiveName)
	if !ok || archiveAsset.BrowserDownloadURL == "" {
		return Result{}, &Error{
			Kind:    ErrNoAsset,
			Tag:     rel.TagName,
			Asset:   archiveName,
			Message: fmt.Sprintf("Release %s 缺少适配产物 %s", rel.TagName, archiveName),
		}
	}
	sumsAsset, ok := rel.FindAsset(ChecksumsAssetName)
	if !ok || sumsAsset.BrowserDownloadURL == "" {
		return Result{}, &Error{
			Kind:    ErrNoAsset,
			Tag:     rel.TagName,
			Asset:   ChecksumsAssetName,
			Message: fmt.Sprintf("Release %s 缺少校验文件 %s", rel.TagName, ChecksumsAssetName),
		}
	}

	// Fail fast on target directory permission before downloading large archive.
	if err := replacer.CheckWritable(resolvedPath); err != nil {
		return Result{}, err
	}

	sumsData, err := u.Downloader.Download(ctx, sumsAsset.BrowserDownloadURL, MaxChecksumsBytes)
	if err != nil {
		return Result{}, err
	}
	archiveData, err := u.Downloader.Download(ctx, archiveAsset.BrowserDownloadURL, MaxArchiveBytes)
	if err != nil {
		return Result{}, err
	}

	_, actualHash, err := VerifySHA256(archiveData, sumsData, archiveName)
	if err != nil {
		return Result{}, err
	}

	newBinary, err := ExtractBinaryFromTarGz(archiveData, BinaryName, MaxBinaryBytes)
	if err != nil {
		return Result{}, err
	}

	if u.Daemon != nil {
		res.DaemonRunning = u.Daemon.IsDaemonRunning(ctx)
	}

	repRes, err := replacer.Replace(resolvedPath, newBinary)
	if err != nil {
		return Result{}, err
	}

	res.AssetName = archiveName
	res.SHA256 = actualHash
	res.TargetPath = repRes.TargetPath
	res.BackupPath = repRes.BackupPath
	res.Upgraded = true
	return res, nil
}
