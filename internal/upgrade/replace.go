package upgrade

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// IsHomebrewManaged reports whether the binary path or its resolved symlink target
// is managed by Homebrew (Cellar / opt prefix).
func IsHomebrewManaged(exePath, resolvedPath string) bool {
	for _, raw := range []string{exePath, resolvedPath} {
		if raw == "" {
			continue
		}
		p := filepath.ToSlash(filepath.Clean(raw))
		if strings.Contains(p, "/Cellar/lid-awake/") ||
			strings.HasPrefix(p, "/opt/homebrew/Cellar/") ||
			strings.HasPrefix(p, "/usr/local/Cellar/") ||
			strings.HasPrefix(p, "/opt/homebrew/opt/lid-awake/") ||
			strings.HasPrefix(p, "/usr/local/opt/lid-awake/") ||
			strings.Contains(p, "/.linuxbrew/Cellar/") {
			return true
		}
	}
	return false
}

// OSBinaryReplacer implements atomic same-directory binary replacement with .bak backup.
type OSBinaryReplacer struct{}

// NewOSBinaryReplacer returns a production OSBinaryReplacer.
func NewOSBinaryReplacer() *OSBinaryReplacer {
	return &OSBinaryReplacer{}
}

// Resolve expands symlinks and converts exePath into an absolute path.
func (r *OSBinaryReplacer) Resolve(exePath string) (string, error) {
	if exePath == "" {
		p, err := os.Executable()
		if err != nil {
			return "", &Error{Kind: ErrReplace, Message: fmt.Sprintf("无法定位当前可执行文件路径：%v", err), Cause: err}
		}
		exePath = p
	}
	resolved := exePath
	if evaled, err := filepath.EvalSymlinks(exePath); err == nil {
		resolved = evaled
	}
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return "", &Error{Kind: ErrReplace, Path: resolved, Message: fmt.Sprintf("解析绝对路径失败：%v", err), Cause: err}
	}
	return abs, nil
}

// CheckWritable verifies that the directory containing resolvedPath allows creating temp files.
func (r *OSBinaryReplacer) CheckWritable(resolvedPath string) error {
	dir := filepath.Dir(resolvedPath)
	f, err := os.CreateTemp(dir, ".lid-awake-preflight-*.tmp")
	if err != nil {
		if isPermissionError(err) {
			return &Error{Kind: ErrPermission, Path: dir, Message: fmt.Sprintf("无法写入目录 %s", dir), Cause: err}
		}
		return &Error{Kind: ErrReplace, Path: dir, Message: fmt.Sprintf("检查目录 %s 写权限失败：%v", dir, err), Cause: err}
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

// Replace backs up the existing binary to <resolvedPath>.bak and atomically replaces
// resolvedPath using a same-directory temp file + fsync + os.Rename.
func (r *OSBinaryReplacer) Replace(resolvedPath string, newBinary []byte) (ReplaceResult, error) {
	dir := filepath.Dir(resolvedPath)
	oldInfo, statErr := os.Stat(resolvedPath)
	perm := os.FileMode(0o755)
	if statErr == nil {
		// Preserve existing permissions while ensuring owner execute bit.
		perm = oldInfo.Mode().Perm() | 0o100
	}

	// 1. Write new binary to a temp file in the same directory so os.Rename is atomic.
	newTmp, err := os.CreateTemp(dir, ".lid-awake-upgrade-*.tmp")
	if err != nil {
		if isPermissionError(err) {
			return ReplaceResult{}, &Error{Kind: ErrPermission, Path: dir, Message: fmt.Sprintf("无法写入目录 %s", dir), Cause: err}
		}
		return ReplaceResult{}, &Error{Kind: ErrReplace, Path: dir, Message: fmt.Sprintf("创建临时文件失败：%v", err), Cause: err}
	}
	newTmpPath := newTmp.Name()
	cleanupNewTmp := true
	defer func() {
		if cleanupNewTmp {
			_ = os.Remove(newTmpPath)
		}
	}()

	if _, err := newTmp.Write(newBinary); err != nil {
		_ = newTmp.Close()
		return ReplaceResult{}, &Error{Kind: ErrReplace, Path: newTmpPath, Message: fmt.Sprintf("写入新版本二进制失败：%v", err), Cause: err}
	}
	if err := newTmp.Chmod(perm); err != nil {
		_ = newTmp.Close()
		return ReplaceResult{}, &Error{Kind: ErrReplace, Path: newTmpPath, Message: fmt.Sprintf("设置可执行权限失败：%v", err), Cause: err}
	}
	if err := newTmp.Sync(); err != nil {
		_ = newTmp.Close()
		return ReplaceResult{}, &Error{Kind: ErrReplace, Path: newTmpPath, Message: fmt.Sprintf("刷新新版本二进制到磁盘失败：%v", err), Cause: err}
	}
	if err := newTmp.Close(); err != nil {
		return ReplaceResult{}, &Error{Kind: ErrReplace, Path: newTmpPath, Message: fmt.Sprintf("关闭临时文件失败：%v", err), Cause: err}
	}

	// 2. Back up the current binary to <resolvedPath>.bak via temp copy + rename so
	//    resolvedPath itself is never missing prior to the final atomic swap.
	backupPath := resolvedPath + ".bak"
	if statErr == nil && oldInfo.Mode().IsRegular() {
		if err := atomicCopyFile(resolvedPath, backupPath, oldInfo.Mode().Perm()); err != nil {
			if isPermissionError(err) {
				return ReplaceResult{}, &Error{Kind: ErrPermission, Path: dir, Message: fmt.Sprintf("备份旧版本到 %s 权限不足", backupPath), Cause: err}
			}
			return ReplaceResult{}, &Error{Kind: ErrReplace, Path: backupPath, Message: fmt.Sprintf("备份旧版本失败：%v", err), Cause: err}
		}
	}

	// 3. Atomic rename over resolvedPath.
	if err := os.Rename(newTmpPath, resolvedPath); err != nil {
		if isPermissionError(err) {
			return ReplaceResult{}, &Error{Kind: ErrPermission, Path: resolvedPath, Message: fmt.Sprintf("替换 %s 权限不足", resolvedPath), Cause: err}
		}
		return ReplaceResult{}, &Error{Kind: ErrReplace, Path: resolvedPath, Message: fmt.Sprintf("原子替换 %s 失败：%v", resolvedPath, err), Cause: err}
	}
	cleanupNewTmp = false

	// 4. Best-effort fsync on parent directory.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}

	return ReplaceResult{
		TargetPath: resolvedPath,
		BackupPath: backupPath,
	}, nil
}

func atomicCopyFile(srcPath, dstPath string, perm os.FileMode) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dir := filepath.Dir(dstPath)
	tmp, err := os.CreateTemp(dir, ".lid-awake-backup-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func isPermissionError(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, os.ErrPermission) ||
		errors.Is(err, syscall.EACCES) ||
		errors.Is(err, syscall.EPERM) ||
		errors.Is(err, syscall.EROFS)
}
