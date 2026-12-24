package upgrade

import (
	"bufio"
	"bytes"
	"fmt"
	"path"
	"regexp"
	"strings"
)

var (
	formulaSemverRe       = regexp.MustCompile(`^\d+\.\d+\.\d+([-.][0-9A-Za-z.]+)?$`)
	formulaSHA256Re       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	formulaVersionLineRe  = regexp.MustCompile(`(?m)^([ \t]*)version[ \t]+"([^"]+)"[ \t]*$`)
	formulaURLLineRe      = regexp.MustCompile(`(?m)^([ \t]*)url[ \t]+"([^"]+)"[ \t]*$`)
	formulaSHA256LineRe   = regexp.MustCompile(`(?m)^([ \t]*)sha256[ \t]+"([^"]+)"[ \t]*$`)
	formulaInstallBlockRe = regexp.MustCompile(`(?s)def install\b(.*?)\n  end`)
	formulaCaveatsBlockRe = regexp.MustCompile(`(?s)def caveats\b(.*?)\n  end`)
	formulaTestBlockRe    = regexp.MustCompile(`(?s)test do\b(.*?)\n  end`)
)

// ExtractReleaseSHA256 strictly extracts the 64-char lowercase hex SHA-256 digest
// for assetName from standard `sha256sum` / `shasum -a 256` output.
// It fails if the entry is missing, malformed, or has conflicting duplicate digests.
func ExtractReleaseSHA256(sumsData []byte, assetName string) (string, error) {
	target := strings.TrimSpace(assetName)
	if target == "" {
		return "", fmt.Errorf("asset name must not be empty")
	}

	var matched string
	scanner := bufio.NewScanner(bytes.NewReader(sumsData))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}

		rawName := strings.Join(fields[1:], " ")
		rawName = strings.TrimPrefix(rawName, "*")
		rawName = strings.TrimPrefix(rawName, "./")
		if rawName == "" {
			continue
		}
		base := path.Base(strings.ReplaceAll(rawName, "\\", "/"))
		if rawName != target && base != target {
			continue
		}

		digest := strings.ToLower(fields[0])
		if !isSHA256Hex(digest) {
			return "", fmt.Errorf("invalid sha256 digest for %s: %q", target, fields[0])
		}
		if matched != "" && matched != digest {
			return "", fmt.Errorf("conflicting sha256 entries for %s: %s vs %s", target, matched, digest)
		}
		matched = digest
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("scan SHA256SUMS: %w", err)
	}
	if matched == "" {
		return "", fmt.Errorf("checksum entry for %s not found in SHA256SUMS", target)
	}
	return matched, nil
}

// ValidateFormulaContract verifies that a Homebrew Formula preserves lid-awake's
// release metadata consistency and install/uninstall security boundaries.
func ValidateFormulaContract(raw []byte) error {
	content := string(raw)

	verMatches := formulaVersionLineRe.FindAllStringSubmatch(content, -1)
	if len(verMatches) != 1 {
		return fmt.Errorf("Formula must have exactly one version declaration, found %d", len(verMatches))
	}
	ver := verMatches[0][2]
	if ver == "0.0.0" {
		return fmt.Errorf("Formula version must reference a published release, not placeholder %q", ver)
	}
	if !formulaSemverRe.MatchString(ver) {
		return fmt.Errorf("Formula version %q is not a valid semver without leading v", ver)
	}

	tag := "v" + ver
	wantAsset := ArchiveAssetName(tag, SupportedOS, SupportedArch)
	wantURL := fmt.Sprintf("https://github.com/%s/%s/releases/download/%s/%s", DefaultRepoOwner, DefaultRepoName, tag, wantAsset)

	urlMatches := formulaURLLineRe.FindAllStringSubmatch(content, -1)
	if len(urlMatches) != 1 {
		return fmt.Errorf("Formula must have exactly one url declaration, found %d", len(urlMatches))
	}
	if urlMatches[0][2] != wantURL {
		return fmt.Errorf("Formula url = %q, want %q", urlMatches[0][2], wantURL)
	}

	shaMatches := formulaSHA256LineRe.FindAllStringSubmatch(content, -1)
	if len(shaMatches) != 1 {
		return fmt.Errorf("Formula must have exactly one sha256 declaration, found %d", len(shaMatches))
	}
	if !formulaSHA256Re.MatchString(shaMatches[0][2]) {
		return fmt.Errorf("Formula sha256 = %q, must be a real 64-char lowercase hex digest", shaMatches[0][2])
	}

	for _, req := range []string{
		"depends_on :macos",
		"depends_on arch: :arm64",
	} {
		if !strings.Contains(content, req) {
			return fmt.Errorf("Formula missing platform constraint %q", req)
		}
	}

	if strings.Contains(content, "def post_install") {
		return fmt.Errorf("Formula must not define privileged post_install")
	}

	installMatch := formulaInstallBlockRe.FindStringSubmatch(content)
	if len(installMatch) != 2 {
		return fmt.Errorf("Formula missing def install block")
	}
	installBody := installMatch[1]
	if !strings.Contains(installBody, `bin.install "lid-awake"`) {
		return fmt.Errorf("Formula install block must install lid-awake binary")
	}
	for _, forbidden := range []string{"sudo", "launchctl", "pmset"} {
		if strings.Contains(installBody, forbidden) {
			return fmt.Errorf("Formula install block must not invoke privileged command %q", forbidden)
		}
	}

	caveatsMatch := formulaCaveatsBlockRe.FindStringSubmatch(content)
	if len(caveatsMatch) != 2 {
		return fmt.Errorf("Formula missing def caveats block")
	}
	caveatsBody := caveatsMatch[1]
	for _, req := range []string{
		"sudo lid-awake install",
		"brew upgrade lid-awake",
		"sudo lid-awake uninstall",
		"brew uninstall lid-awake",
	} {
		if !strings.Contains(caveatsBody, req) {
			return fmt.Errorf("Formula caveats missing %q", req)
		}
	}

	testMatch := formulaTestBlockRe.FindStringSubmatch(content)
	if len(testMatch) != 2 {
		return fmt.Errorf("Formula missing test do block")
	}
	if !strings.Contains(testMatch[1], "lid-awake version") {
		return fmt.Errorf("Formula test block should verify `lid-awake version`")
	}

	return nil
}

// UpdateFormula renders an updated Homebrew Formula from template for the given
// release tag (e.g. "v0.1.5"), extracting the darwin/arm64 archive checksum strictly
// from sumsData and updating only the url, version, and sha256 declarations.
func UpdateFormula(template []byte, tag string, sumsData []byte) ([]byte, error) {
	tag = strings.TrimSpace(tag)
	if !strings.HasPrefix(tag, "v") {
		return nil, fmt.Errorf("release tag %q must start with 'v'", tag)
	}
	ver := strings.TrimPrefix(tag, "v")
	if ver == "0.0.0" || !formulaSemverRe.MatchString(ver) {
		return nil, fmt.Errorf("release tag %q does not contain a valid semver version", tag)
	}

	assetName := ArchiveAssetName(tag, SupportedOS, SupportedArch)
	sha, err := ExtractReleaseSHA256(sumsData, assetName)
	if err != nil {
		return nil, err
	}
	wantURL := fmt.Sprintf("https://github.com/%s/%s/releases/download/%s/%s", DefaultRepoOwner, DefaultRepoName, tag, assetName)

	rendered, err := replaceSingleFormulaField(string(template), formulaURLLineRe, "url", wantURL)
	if err != nil {
		return nil, err
	}
	rendered, err = replaceSingleFormulaField(rendered, formulaVersionLineRe, "version", ver)
	if err != nil {
		return nil, err
	}
	rendered, err = replaceSingleFormulaField(rendered, formulaSHA256LineRe, "sha256", sha)
	if err != nil {
		return nil, err
	}

	out := []byte(rendered)
	if err := ValidateFormulaContract(out); err != nil {
		return nil, fmt.Errorf("rendered formula failed contract validation: %w", err)
	}
	return out, nil
}

func replaceSingleFormulaField(content string, re *regexp.Regexp, field, value string) (string, error) {
	matches := re.FindAllStringSubmatchIndex(content, -1)
	if len(matches) != 1 {
		return "", fmt.Errorf("Formula template must contain exactly one %s declaration, found %d", field, len(matches))
	}
	m := matches[0]
	indent := content[m[2]:m[3]]
	replacement := fmt.Sprintf(`%s%s %q`, indent, field, value)
	return content[:m[0]] + replacement + content[m[1]:], nil
}
