package install

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	DefaultDaemonDir        = "/Library/Application Support/lid-awake"
	DefaultDaemonBinaryPath = "/Library/Application Support/lid-awake/lid-awake"
	DaemonDirPerm           = 0o755
	DaemonBinaryPerm        = 0o755
)

func defaultStatOwner(fi os.FileInfo) (int, int, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return 0, 0, false
	}
	return int(st.Uid), int(st.Gid), true
}

// validateDaemonDeployTarget performs read-only preflight validation of srcPath,
// the existing target directory chain, and dstPath before Install mutates any
// state directory or daemon.json (spec §13.3).
func validateDaemonDeployTarget(deps Deps, srcPath, dstPath string) error {
	srcPath, dstPath, dstDir, chain, err := prepareDeployPaths(deps, srcPath, dstPath)
	if err != nil {
		return err
	}

	// Verify source binary exists and is a regular file.
	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return fmt.Errorf("打开源二进制 %s 失败: %w", srcPath, err)
	}
	if !srcInfo.Mode().IsRegular() {
		return fmt.Errorf("拒绝部署：源路径 %s 不是常规文件", srcPath)
	}

	// Verify every existing component in the directory chain without creating or modifying anything.
	for _, dir := range chain {
		isLeaf := dir == dstDir
		fi, lstatErr := os.Lstat(dir)
		if errors.Is(lstatErr, os.ErrNotExist) {
			break
		}
		if lstatErr != nil {
			return fmt.Errorf("检查目录 %s 失败: %w", dir, lstatErr)
		}
		if err := verifyDirEntry(deps, dir, fi, isLeaf); err != nil {
			return err
		}
	}

	return verifyTargetBinaryEntry(dstPath)
}

func prepareDeployPaths(deps Deps, srcPath, dstPath string) (string, string, string, []string, error) {
	srcPath = filepath.Clean(strings.TrimSpace(srcPath))
	dstPath = filepath.Clean(strings.TrimSpace(dstPath))
	if srcPath == "" || !filepath.IsAbs(srcPath) {
		return "", "", "", nil, fmt.Errorf("无效的源可执行文件路径 %q", srcPath)
	}
	if dstPath == "" || !filepath.IsAbs(dstPath) {
		return "", "", "", nil, fmt.Errorf("无效的目标后台服务路径 %q", dstPath)
	}

	dstDir := filepath.Dir(dstPath)
	chainRoot := strings.TrimSpace(deps.DaemonDirRoot)
	if chainRoot == "" {
		chainRoot = string(filepath.Separator)
	}
	chainRoot = filepath.Clean(chainRoot)

	chain, err := buildDirChain(chainRoot, dstDir)
	if err != nil {
		return "", "", "", nil, err
	}
	return srcPath, dstPath, dstDir, chain, nil
}

// verifyDirEntry distinguishes system ancestor directories (root-owned, non-group/world-writable,
// e.g. macOS /Library/Application Support which is root:admin 0755) from the application leaf
// directory (/Library/Application Support/lid-awake, which must be root:wheel with no group/other write bits).
func verifyDirEntry(deps Deps, dir string, fi os.FileInfo, isLeaf bool) error {
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("拒绝部署：目录链 %s 包含符号链接", dir)
	}
	if !fi.IsDir() {
		return fmt.Errorf("拒绝部署：%s 不是目录", dir)
	}
	if perm := fi.Mode().Perm(); perm&0o022 != 0 {
		return fmt.Errorf("拒绝部署：目录 %s 权限过于宽松（%04o），不允许组或其他用户可写", dir, perm)
	}
	uid, gid, ok := deps.StatOwner(fi)
	if !ok {
		return fmt.Errorf("拒绝部署：无法校验目录 %s 属主", dir)
	}
	if uid != 0 {
		return fmt.Errorf("拒绝部署：目录 %s 属主 UID=%d 非 root", dir, uid)
	}
	if isLeaf && gid != 0 {
		return fmt.Errorf("拒绝部署：目标目录 %s 属组 GID=%d 非 wheel(0)", dir, gid)
	}
	return nil
}

func verifyTargetBinaryEntry(dstPath string) error {
	if fi, err := os.Lstat(dstPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("拒绝部署：目标路径 %s 不允许为符号链接", dstPath)
		}
		if fi.IsDir() {
			return fmt.Errorf("拒绝部署：目标路径 %s 是目录", dstPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("检查目标路径 %s 失败: %w", dstPath, err)
	}
	return nil
}

// deployDaemonBinary atomically deploys the administrator-invoked binary to the
// root-managed fixed path (default /Library/Application Support/lid-awake/lid-awake)
// per spec sections 2.2, 3.3.6, and 13.3:
//  1. Verify every directory in the chain has no symlinks, is owned by root (uid 0),
//     and is not group/world writable (mode & 0o022 == 0). The leaf daemon directory
//     must be owned by root:wheel (uid 0, gid 0) and have exact mode 0755 (stricter
//     modes like 0700 on a verified root:wheel directory are normalized to 0755; looser
//     modes with group/other write bits are rejected).
//  2. Verify the target binary path is not a symlink or directory.
//  3. Copy to a temporary file in the same directory -> chown root:wheel -> chmod 0755
//     -> fsync -> atomic os.Rename -> best-effort parent directory fsync.
func deployDaemonBinary(deps Deps, srcPath, dstPath string) error {
	srcPath, dstPath, dstDir, chain, err := prepareDeployPaths(deps, srcPath, dstPath)
	if err != nil {
		return err
	}

	for _, dir := range chain {
		isLeaf := dir == dstDir
		fi, lstatErr := os.Lstat(dir)
		if errors.Is(lstatErr, os.ErrNotExist) {
			if err := os.Mkdir(dir, DaemonDirPerm); err != nil {
				return fmt.Errorf("创建 root 托管目录 %s 失败: %w", dir, err)
			}
			if err := deps.Chown(dir, 0, 0); err != nil {
				return fmt.Errorf("设置目录属主 %s 失败: %w", dir, err)
			}
			if err := os.Chmod(dir, DaemonDirPerm); err != nil {
				return fmt.Errorf("设置目录权限 %s 失败: %w", dir, err)
			}
			fi, lstatErr = os.Lstat(dir)
		}
		if lstatErr != nil {
			return fmt.Errorf("检查目录 %s 失败: %w", dir, lstatErr)
		}
		if err := verifyDirEntry(deps, dir, fi, isLeaf); err != nil {
			return err
		}
		// Ensure leaf application directory is strictly 0755 per spec §13.3 (e.g. normalize 0700 -> 0755
		// after verifying root:wheel ownership and zero group/other write bits).
		if isLeaf && fi.Mode().Perm() != DaemonDirPerm {
			if err := os.Chmod(dir, DaemonDirPerm); err != nil {
				return fmt.Errorf("规范目标目录 %s 权限为 0755 失败: %w", dir, err)
			}
			fi, lstatErr = os.Lstat(dir)
			if lstatErr != nil {
				return fmt.Errorf("复核目录 %s 失败: %w", dir, lstatErr)
			}
			if err := verifyDirEntry(deps, dir, fi, true); err != nil {
				return err
			}
			if fi.Mode().Perm() != DaemonDirPerm {
				return fmt.Errorf("拒绝部署：目标目录 %s 权限为 %04o，要求 0755", dir, fi.Mode().Perm())
			}
		}
	}

	// Target binary path must not be a symlink or directory.
	if err := verifyTargetBinaryEntry(dstPath); err != nil {
		return err
	}

	srcFile, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("打开源二进制 %s 失败: %w", srcPath, err)
	}
	srcInfo, err := srcFile.Stat()
	if err != nil {
		_ = srcFile.Close()
		return fmt.Errorf("读取源二进制信息失败: %w", err)
	}
	if !srcInfo.Mode().IsRegular() {
		_ = srcFile.Close()
		return fmt.Errorf("拒绝部署：源路径 %s 不是常规文件", srcPath)
	}

	tmpFile, err := os.CreateTemp(dstDir, ".lid-awake-deploy-*.tmp")
	if err != nil {
		_ = srcFile.Close()
		return fmt.Errorf("创建临时部署文件失败: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	_, copyErr := io.Copy(tmpFile, srcFile)
	_ = srcFile.Close()
	if copyErr != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("复制后台服务二进制失败: %w", copyErr)
	}
	if err := deps.Chown(tmpPath, 0, 0); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("设置后台服务二进制属主失败: %w", err)
	}
	if err := tmpFile.Chmod(DaemonBinaryPerm); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("设置后台服务二进制权限失败: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("刷盘后台服务二进制失败: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("关闭临时部署文件失败: %w", err)
	}

	if err := os.Rename(tmpPath, dstPath); err != nil {
		return fmt.Errorf("原子替换后台服务二进制 %s 失败: %w", dstPath, err)
	}
	cleanupTmp = false

	// Best-effort parent directory fsync.
	if dirFile, err := os.Open(dstDir); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}
	return nil
}

func buildDirChain(root, target string) ([]string, error) {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return nil, fmt.Errorf("校验目录链失败: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("目标目录 %s 不在受控根路径 %s 下", target, root)
	}
	chain := []string{root}
	if rel == "." {
		return chain, nil
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		chain = append(chain, cur)
	}
	return chain, nil
}

// ParsePlistProgramArgument0 extracts ProgramArguments[0] (or Program fallback)
// from a LaunchDaemon XML plist file.
func ParsePlistProgramArgument0(data []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))

	// Advance to <plist> then top-level <dict>.
	inPlist := false
	inTopDict := false
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return "", errors.New("plist missing top-level dict")
			}
			return "", fmt.Errorf("parse plist xml: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if !inPlist {
			if se.Name.Local == "plist" {
				inPlist = true
			}
			continue
		}
		if se.Name.Local == "dict" {
			inTopDict = true
			break
		}
		if err := dec.Skip(); err != nil {
			return "", fmt.Errorf("skip plist element: %w", err)
		}
	}
	if !inTopDict {
		return "", errors.New("plist missing top-level dict")
	}

	var fallbackProgram string
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("parse plist dict: %w", err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if t.Name.Local == "dict" {
				if fallbackProgram != "" {
					return fallbackProgram, nil
				}
				return "", errors.New("plist missing ProgramArguments")
			}
		case xml.StartElement:
			if t.Name.Local != "key" {
				if err := dec.Skip(); err != nil {
					return "", fmt.Errorf("skip plist element: %w", err)
				}
				continue
			}
			var key string
			if err := dec.DecodeElement(&key, &t); err != nil {
				return "", fmt.Errorf("decode plist key: %w", err)
			}

			valStart, err := nextStartElement(dec)
			if err != nil {
				return "", fmt.Errorf("read plist value for key %q: %w", key, err)
			}
			switch key {
			case "ProgramArguments":
				if valStart.Name.Local != "array" {
					if err := dec.Skip(); err != nil {
						return "", err
					}
					continue
				}
				first, err := decodeFirstStringInArray(dec)
				if err != nil {
					return "", err
				}
				return first, nil
			case "Program":
				if valStart.Name.Local == "string" {
					var s string
					if err := dec.DecodeElement(&s, &valStart); err != nil {
						return "", err
					}
					fallbackProgram = s
				} else if err := dec.Skip(); err != nil {
					return "", err
				}
			default:
				if err := dec.Skip(); err != nil {
					return "", fmt.Errorf("skip plist value for %q: %w", key, err)
				}
			}
		}
	}
}

func nextStartElement(dec *xml.Decoder) (xml.StartElement, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.StartElement{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return t, nil
		case xml.EndElement:
			return xml.StartElement{}, fmt.Errorf("unexpected end element </%s>", t.Name.Local)
		}
	}
}

func decodeFirstStringInArray(dec *xml.Decoder) (string, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("parse ProgramArguments array: %w", err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if t.Name.Local == "array" {
				return "", errors.New("plist ProgramArguments array is empty")
			}
		case xml.StartElement:
			if t.Name.Local == "string" {
				var s string
				if err := dec.DecodeElement(&s, &t); err != nil {
					return "", err
				}
				return s, nil
			}
			if err := dec.Skip(); err != nil {
				return "", err
			}
		}
	}
}
