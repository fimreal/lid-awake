package upgrade

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestHomebrewFormulaContract(t *testing.T) {
	formulaPath := filepath.Join("..", "..", "Formula", "lid-awake.rb")
	raw, err := os.ReadFile(formulaPath)
	if err != nil {
		t.Fatalf("read %s: %v", formulaPath, err)
	}
	content := string(raw)

	versionRe := regexp.MustCompile(`(?m)^\s*version\s+"([^"]+)"\s*$`)
	verMatch := versionRe.FindStringSubmatch(content)
	if len(verMatch) != 2 {
		t.Fatalf("Formula missing version declaration")
	}
	ver := verMatch[1]
	if ver == "0.0.0" {
		t.Fatalf("Formula version must reference a published release, not placeholder %q", ver)
	}
	if !regexp.MustCompile(`^\d+\.\d+\.\d+([-.][0-9A-Za-z.]+)?$`).MatchString(ver) {
		t.Fatalf("Formula version %q is not a valid semver without leading v", ver)
	}

	tag := "v" + ver
	wantAsset := ArchiveAssetName(tag, SupportedOS, SupportedArch)
	wantURL := fmt.Sprintf("https://github.com/%s/%s/releases/download/%s/%s", DefaultRepoOwner, DefaultRepoName, tag, wantAsset)
	urlRe := regexp.MustCompile(`(?m)^\s*url\s+"([^"]+)"\s*$`)
	urlMatch := urlRe.FindStringSubmatch(content)
	if len(urlMatch) != 2 {
		t.Fatalf("Formula missing url declaration")
	}
	if urlMatch[1] != wantURL {
		t.Fatalf("Formula url = %q, want %q", urlMatch[1], wantURL)
	}

	shaRe := regexp.MustCompile(`(?m)^\s*sha256\s+"([^"]+)"\s*$`)
	shaMatch := shaRe.FindStringSubmatch(content)
	if len(shaMatch) != 2 {
		t.Fatalf("Formula missing sha256 declaration")
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(shaMatch[1]) {
		t.Fatalf("Formula sha256 = %q, must be a real 64-char lowercase hex digest", shaMatch[1])
	}

	for _, req := range []string{
		"depends_on :macos",
		"depends_on arch: :arm64",
	} {
		if !strings.Contains(content, req) {
			t.Fatalf("Formula missing platform constraint %q", req)
		}
	}

	if strings.Contains(content, "def post_install") {
		t.Fatalf("Formula must not define privileged post_install")
	}

	installBlockRe := regexp.MustCompile(`(?s)def install\b(.*?)\n  end`)
	installMatch := installBlockRe.FindStringSubmatch(content)
	if len(installMatch) != 2 {
		t.Fatalf("Formula missing def install block")
	}
	installBody := installMatch[1]
	if !strings.Contains(installBody, `bin.install "lid-awake"`) {
		t.Fatalf("Formula install block must install lid-awake binary, got:\n%s", installBody)
	}
	for _, forbidden := range []string{"sudo", "launchctl", "pmset"} {
		if strings.Contains(installBody, forbidden) {
			t.Fatalf("Formula install block must not invoke privileged command %q", forbidden)
		}
	}

	caveatsBlockRe := regexp.MustCompile(`(?s)def caveats\b(.*?)\n  end`)
	caveatsMatch := caveatsBlockRe.FindStringSubmatch(content)
	if len(caveatsMatch) != 2 {
		t.Fatalf("Formula missing def caveats block")
	}
	caveatsBody := caveatsMatch[1]
	for _, req := range []string{
		"sudo lid-awake install",
		"brew upgrade lid-awake",
		"sudo lid-awake uninstall",
		"brew uninstall lid-awake",
	} {
		if !strings.Contains(caveatsBody, req) {
			t.Fatalf("Formula caveats missing %q", req)
		}
	}

	testBlockRe := regexp.MustCompile(`(?s)test do\b(.*?)\n  end`)
	testMatch := testBlockRe.FindStringSubmatch(content)
	if len(testMatch) != 2 {
		t.Fatalf("Formula missing test do block")
	}
	if !strings.Contains(testMatch[1], "lid-awake version") {
		t.Fatalf("Formula test block should verify `lid-awake version`, got:\n%s", testMatch[1])
	}
}
