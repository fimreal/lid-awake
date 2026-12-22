package upgrade

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"strings"
)

// ParseSHA256SUMS parses standard `shasum -a 256` / `sha256sum` output into a map
// of filename -> lowercase 64-char hex digest.
func ParseSHA256SUMS(data []byte) map[string]string {
	result := make(map[string]string)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		digest := strings.ToLower(fields[0])
		if !isSHA256Hex(digest) {
			continue
		}
		// Standard shasum format may prefix binary-mode filename with '*' or './'.
		rawName := strings.Join(fields[1:], " ")
		rawName = strings.TrimPrefix(rawName, "*")
		rawName = strings.TrimPrefix(rawName, "./")
		if rawName == "" {
			continue
		}
		result[rawName] = digest
		base := path.Base(strings.ReplaceAll(rawName, "\\", "/"))
		if _, exists := result[base]; !exists {
			result[base] = digest
		}
	}
	return result
}

func isSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// VerifySHA256 verifies archiveData against the entry for assetName inside sumsData.
func VerifySHA256(archiveData, sumsData []byte, assetName string) (expected, actual string, err error) {
	sums := ParseSHA256SUMS(sumsData)
	expected, ok := sums[assetName]
	if !ok {
		return "", "", &Error{
			Kind:    ErrChecksumMismatch,
			Asset:   assetName,
			Message: fmt.Sprintf("SHA256SUMS 中未找到 %s 的校验条目", assetName),
		}
	}
	sum := sha256.Sum256(archiveData)
	actual = hex.EncodeToString(sum[:])
	if actual != expected {
		return expected, actual, &Error{
			Kind:    ErrChecksumMismatch,
			Asset:   assetName,
			Message: fmt.Sprintf("%s 的 SHA256 校验失败（期望 %s，实际 %s）", assetName, expected, actual),
		}
	}
	return expected, actual, nil
}
