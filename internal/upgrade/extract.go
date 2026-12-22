package upgrade

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// ExtractBinaryFromTarGz extracts the target regular binary file from a .tar.gz archive.
// It rejects path traversal entries and enforces maxBinaryBytes to guard against archive bombs.
func ExtractBinaryFromTarGz(archiveData []byte, binaryName string, maxBinaryBytes int64) ([]byte, error) {
	if maxBinaryBytes <= 0 {
		maxBinaryBytes = MaxBinaryBytes
	}

	gz, err := gzip.NewReader(bytes.NewReader(archiveData))
	if err != nil {
		return nil, &Error{Kind: ErrExtract, Message: fmt.Sprintf("解压 gzip 失败：%v", err), Cause: err}
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, &Error{Kind: ErrExtract, Message: fmt.Sprintf("读取 tar 归档失败：%v", err), Cause: err}
		}

		cleanName, ok := sanitizeTarEntryName(hdr.Name)
		if !ok {
			return nil, &Error{Kind: ErrExtract, Message: fmt.Sprintf("归档包含非法路径 %q（已中止解压）", hdr.Name)}
		}

		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}

		if !matchesBinaryPath(cleanName, binaryName) {
			continue
		}

		if hdr.Size <= 0 {
			return nil, &Error{Kind: ErrExtract, Message: fmt.Sprintf("归档中的 %s 文件为空", binaryName)}
		}
		if hdr.Size > maxBinaryBytes {
			return nil, &Error{Kind: ErrExtract, Message: fmt.Sprintf("归档中的 %s 超过大小限制（%d 字节）", binaryName, maxBinaryBytes)}
		}

		bin, err := io.ReadAll(io.LimitReader(tr, maxBinaryBytes+1))
		if err != nil {
			return nil, &Error{Kind: ErrExtract, Message: fmt.Sprintf("读取归档中的 %s 失败：%v", binaryName, err), Cause: err}
		}
		if int64(len(bin)) > maxBinaryBytes {
			return nil, &Error{Kind: ErrExtract, Message: fmt.Sprintf("归档中的 %s 超过大小限制（%d 字节）", binaryName, maxBinaryBytes)}
		}
		if len(bin) == 0 {
			return nil, &Error{Kind: ErrExtract, Message: fmt.Sprintf("归档中的 %s 文件为空", binaryName)}
		}
		return bin, nil
	}

	return nil, &Error{Kind: ErrExtract, Message: fmt.Sprintf("归档中未找到可执行文件 %s", binaryName)}
}

// sanitizeTarEntryName normalizes a tar path and rejects absolute paths or parent traversal.
func sanitizeTarEntryName(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	norm := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(norm, "/") {
		return "", false
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", false
		}
	}
	cleaned := path.Clean(norm)
	if cleaned == "." {
		return ".", true
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", false
	}
	return cleaned, true
}

func matchesBinaryPath(cleanName, binaryName string) bool {
	if cleanName == binaryName {
		return true
	}
	// Allow one wrapper directory like "lid-awake/lid-awake" or "bin/lid-awake".
	parts := strings.Split(cleanName, "/")
	return len(parts) == 2 && parts[1] == binaryName
}
