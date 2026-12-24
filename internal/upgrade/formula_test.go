package upgrade

import (
	"bytes"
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
	if err := ValidateFormulaContract(raw); err != nil {
		t.Fatalf("Formula contract check failed: %v", err)
	}
}

func TestExtractReleaseSHA256(t *testing.T) {
	const (
		asset      = "lid-awake_v0.1.5_darwin_arm64.tar.gz"
		validHex   = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		validUpper = "0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF"
		otherHex   = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	)

	cases := []struct {
		name    string
		sums    string
		asset   string
		want    string
		wantErr string
	}{
		{
			name:  "standard two-space sha256sum",
			sums:  validHex + "  " + asset + "\n",
			asset: asset,
			want:  validHex,
		},
		{
			name:  "binary asterisk prefix and uppercase hex",
			sums:  "# comment\n\n" + otherHex + "  other.tar.gz\n" + validUpper + " *" + asset + "\n",
			asset: asset,
			want:  validHex,
		},
		{
			name:  "dot-slash prefix",
			sums:  validHex + "  ./" + asset + "\n",
			asset: asset,
			want:  validHex,
		},
		{
			name:  "directory path prefix",
			sums:  validHex + "  dist/" + asset + "\n",
			asset: asset,
			want:  validHex,
		},
		{
			name:  "identical duplicate entries allowed",
			sums:  validHex + "  " + asset + "\n" + validUpper + "  ./" + asset + "\n",
			asset: asset,
			want:  validHex,
		},
		{
			name:    "conflicting duplicate entries rejected",
			sums:    validHex + "  " + asset + "\n" + otherHex + "  " + asset + "\n",
			asset:   asset,
			wantErr: "conflicting sha256 entries",
		},
		{
			name:    "missing target asset rejected",
			sums:    otherHex + "  lid-awake_v0.1.4_darwin_arm64.tar.gz\n",
			asset:   asset,
			wantErr: "not found in SHA256SUMS",
		},
		{
			name:    "malformed short digest rejected",
			sums:    "deadbeef  " + asset + "\n",
			asset:   asset,
			wantErr: "invalid sha256 digest",
		},
		{
			name:    "non-hex digest rejected",
			sums:    strings.Repeat("g", 64) + "  " + asset + "\n",
			asset:   asset,
			wantErr: "invalid sha256 digest",
		},
		{
			name:    "empty checksums rejected",
			sums:    "\n# only comment\n",
			asset:   asset,
			wantErr: "not found in SHA256SUMS",
		},
		{
			name:    "empty asset name rejected",
			sums:    validHex + "  " + asset + "\n",
			asset:   "   ",
			wantErr: "must not be empty",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExtractReleaseSHA256([]byte(tc.sums), tc.asset)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil (digest=%q)", tc.wantErr, got)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUpdateFormula(t *testing.T) {
	formulaPath := filepath.Join("..", "..", "Formula", "lid-awake.rb")
	template, err := os.ReadFile(formulaPath)
	if err != nil {
		t.Fatalf("read %s: %v", formulaPath, err)
	}

	const newSHA = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	sums := []byte(strings.ToUpper(newSHA) + "  lid-awake_v0.2.0_darwin_arm64.tar.gz\n")

	rendered, err := UpdateFormula(template, "v0.2.0", sums)
	if err != nil {
		t.Fatalf("UpdateFormula failed: %v", err)
	}

	if err := ValidateFormulaContract(rendered); err != nil {
		t.Fatalf("rendered formula contract failed: %v", err)
	}

	renderedStr := string(rendered)
	for _, want := range []string{
		`url "https://github.com/fimreal/lid-awake/releases/download/v0.2.0/lid-awake_v0.2.0_darwin_arm64.tar.gz"`,
		`version "0.2.0"`,
		`sha256 "` + newSHA + `"`,
	} {
		if !strings.Contains(renderedStr, want) {
			t.Fatalf("rendered formula missing %s:\n%s", want, renderedStr)
		}
	}

	// Verify everything after the sha256 line (platform, install, caveats, test) is unchanged byte-for-byte.
	splitMarker := "\n  depends_on :macos"
	origParts := strings.SplitN(string(template), splitMarker, 2)
	newParts := strings.SplitN(renderedStr, splitMarker, 2)
	if len(origParts) != 2 || len(newParts) != 2 {
		t.Fatalf("expected %q marker in both template and rendered formula", splitMarker)
	}
	if origParts[1] != newParts[1] {
		t.Fatalf("formula security/install/caveats/test body changed unexpectedly")
	}

	// Idempotency: re-rendering with the current v0.1.4 metadata matches Formula/lid-awake.rb byte-for-byte.
	const currentSHA = "751ce702612b9cf2fd6bc7c80bf643b2a2e2c6d36f3f70e705f485bcd4cd8865"
	sameSums := []byte(currentSHA + "  lid-awake_v0.1.4_darwin_arm64.tar.gz\n")
	idempotent, err := UpdateFormula(template, "v0.1.4", sameSums)
	if err != nil {
		t.Fatalf("idempotent UpdateFormula failed: %v", err)
	}
	if !bytes.Equal(idempotent, template) {
		t.Fatalf("idempotent render differed from Formula/lid-awake.rb:\n%s", string(idempotent))
	}
}

func TestUpdateFormulaRejectsInvalidInputs(t *testing.T) {
	formulaPath := filepath.Join("..", "..", "Formula", "lid-awake.rb")
	template, err := os.ReadFile(formulaPath)
	if err != nil {
		t.Fatalf("read %s: %v", formulaPath, err)
	}

	const validSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	validSums := []byte(validSHA + "  lid-awake_v0.2.0_darwin_arm64.tar.gz\n")

	cases := []struct {
		name     string
		template []byte
		tag      string
		sums     []byte
		wantErr  string
	}{
		{
			name:     "tag without leading v",
			template: template,
			tag:      "0.2.0",
			sums:     validSums,
			wantErr:  "must start with 'v'",
		},
		{
			name:     "placeholder tag v0.0.0",
			template: template,
			tag:      "v0.0.0",
			sums:     []byte(validSHA + "  lid-awake_v0.0.0_darwin_arm64.tar.gz\n"),
			wantErr:  "valid semver",
		},
		{
			name:     "non-semver tag",
			template: template,
			tag:      "vlatest",
			sums:     []byte(validSHA + "  lid-awake_vlatest_darwin_arm64.tar.gz\n"),
			wantErr:  "valid semver",
		},
		{
			name:     "missing checksum entry for tag",
			template: template,
			tag:      "v0.2.1",
			sums:     validSums,
			wantErr:  "not found in SHA256SUMS",
		},
		{
			name:     "template missing sha256 line",
			template: []byte(strings.Replace(string(template), `sha256 "751ce702612b9cf2fd6bc7c80bf643b2a2e2c6d36f3f70e705f485bcd4cd8865"`, "", 1)),
			tag:      "v0.2.0",
			sums:     validSums,
			wantErr:  "exactly one sha256 declaration",
		},
		{
			name:     "template with privileged post_install rejected",
			template: []byte(strings.Replace(string(template), "  def caveats", "  def post_install\n    system \"sudo\", \"true\"\n  end\n\n  def caveats", 1)),
			tag:      "v0.2.0",
			sums:     validSums,
			wantErr:  "post_install",
		},
		{
			name:     "template with sudo inside install rejected",
			template: []byte(strings.Replace(string(template), `bin.install "lid-awake"`, "bin.install \"lid-awake\"\n    system \"sudo\", \"lid-awake\", \"install\"", 1)),
			tag:      "v0.2.0",
			sums:     validSums,
			wantErr:  "privileged command",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := UpdateFormula(tc.template, tc.tag, tc.sums)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestReleaseWorkflowHomebrewSyncContract(t *testing.T) {
	workflowPath := filepath.Join("..", "..", ".github", "workflows", "release.yml")
	raw, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatalf("read %s: %v", workflowPath, err)
	}
	content := string(raw)

	// Steps must execute in order: Package -> Create GitHub Release -> Verify secret -> Sync Formula to Gitea tap.
	orderedSteps := []string{
		"- name: Package",
		"- name: Create GitHub Release",
		"- name: Verify Homebrew tap sync secret",
		"- name: Sync Formula to Gitea Homebrew tap",
	}
	prevIdx := -1
	for _, step := range orderedSteps {
		idx := strings.Index(content, step)
		if idx == -1 {
			t.Fatalf("release workflow missing step %q", step)
		}
		if idx <= prevIdx {
			t.Fatalf("release workflow step %q is out of order", step)
		}
		prevIdx = idx
	}

	// Verify secret check is never silently skipped via an `if:` guard.
	verifyStart := strings.Index(content, "- name: Verify Homebrew tap sync secret")
	syncStart := strings.Index(content, "- name: Sync Formula to Gitea Homebrew tap")
	verifyBlock := content[verifyStart:syncStart]
	if regexp.MustCompile(`(?m)^\s+if:`).MatchString(verifyBlock) {
		t.Fatalf("Verify Homebrew tap sync secret step must not silently skip with an if: condition")
	}
	for _, req := range []string{
		"HOMEBREW_TAP_TOKEN: ${{ secrets.HOMEBREW_TAP_TOKEN }}",
		"https://git.epurs.com/agentteams/homebrew-tap.git",
		"::error::",
		"exit 1",
	} {
		if !strings.Contains(verifyBlock, req) {
			t.Fatalf("Verify Homebrew tap sync secret block missing %q", req)
		}
	}

	// Verify Sync Formula step targets Gitea agentteams/homebrew-tap using env-scoped git auth,
	// uses release SHA256SUMS as sole source, invokes sync-formula CLI without exposing token,
	// and performs an idempotent git status check.
	syncBlock := content[syncStart:]
	for _, req := range []string{
		"TAP_REPO_URL: https://git.epurs.com/agentteams/homebrew-tap.git",
		"TAP_BRANCH: main",
		"CHECKSUMS_PATH: ${{ steps.package.outputs.checksums }}",
		"GIT_TERMINAL_PROMPT=0",
		`GIT_CONFIG_COUNT=1`,
		`GIT_CONFIG_KEY_0="http.https://git.epurs.com/.extraHeader"`,
		`GIT_CONFIG_VALUE_0="Authorization: token ${HOMEBREW_TAP_TOKEN}"`,
		"env -u HOMEBREW_TAP_TOKEN go run ./scripts/sync-formula",
		"-template Formula/lid-awake.rb",
		"-output .homebrew-tap/Formula/lid-awake.rb",
		"git status --porcelain -- Formula/lid-awake.rb",
		`git commit -m "lid-awake ${TAG#v}"`,
		`git push origin "HEAD:${TAP_BRANCH}"`,
	} {
		if !strings.Contains(syncBlock, req) {
			t.Fatalf("Sync Formula to Gitea Homebrew tap block missing %q", req)
		}
	}

	// Must not retain stale GitHub tap references.
	for _, stale := range []string{
		"fimreal/homebrew-tap",
		"fimreal/tap",
	} {
		if strings.Contains(content, stale) {
			t.Fatalf("release workflow contains stale GitHub tap reference %q", stale)
		}
	}

	// Release notes should also document the Homebrew 6.0+ trust step.
	if !strings.Contains(content, "brew trust --formula agentteams/tap/lid-awake") {
		t.Fatalf("release workflow notes missing Homebrew 6.0+ trust command")
	}

	// Token-leakage guards across the entire workflow.
	for _, forbidden := range []string{
		"set -x",
		"set -o xtrace",
		"x-access-token:${HOMEBREW_TAP_TOKEN}",
		"x-access-token:${{ secrets.HOMEBREW_TAP_TOKEN }}",
		"${HOMEBREW_TAP_TOKEN}@git.epurs.com",
		"${{ secrets.HOMEBREW_TAP_TOKEN }}@git.epurs.com",
		"${HOMEBREW_TAP_TOKEN}@github.com",
		"${{ secrets.HOMEBREW_TAP_TOKEN }}@github.com",
		"git config http.",
		"git config --global http.",
	} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("release workflow contains forbidden token-exposure pattern %q", forbidden)
		}
	}
	if regexp.MustCompile(`(?i)\b(echo|printf)\b[^\n]*(\$\{?\{?\s*(secrets\.)?HOMEBREW_TAP_TOKEN)`).MatchString(content) {
		t.Fatalf("release workflow must never print HOMEBREW_TAP_TOKEN value")
	}
}

func TestHomebrewDocsConsistency(t *testing.T) {
	const (
		giteaTapURL  = "https://git.epurs.com/agentteams/homebrew-tap.git"
		tapCmd       = "brew tap agentteams/tap https://git.epurs.com/agentteams/homebrew-tap.git"
		trustCmd     = "brew trust --formula agentteams/tap/lid-awake"
		qualifiedCmd = "brew install agentteams/tap/lid-awake"
	)

	readmePath := filepath.Join("..", "..", "README.md")
	readmeRaw, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatalf("read %s: %v", readmePath, err)
	}
	readme := string(readmeRaw)
	for _, req := range []string{
		tapCmd,
		trustCmd,
		"brew trust agentteams/tap",
		"brew install lid-awake",
		"sudo lid-awake install",
		qualifiedCmd,
	} {
		if !strings.Contains(readme, req) {
			t.Fatalf("README.md missing expected Homebrew entry %q", req)
		}
	}
	for _, stale := range []string{"fimreal/homebrew-tap", "brew tap fimreal/tap"} {
		if strings.Contains(readme, stale) {
			t.Fatalf("README.md still contains stale tap reference %q", stale)
		}
	}
	lineCount := strings.Count(readme, "\n")
	if lineCount > 130 {
		t.Fatalf("README.md should stay concise (<= 130 lines), got %d", lineCount)
	}

	specPath := filepath.Join("..", "..", "docs", "spec.md")
	specRaw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read %s: %v", specPath, err)
	}
	spec := string(specRaw)
	for _, req := range []string{
		giteaTapURL,
		tapCmd,
		trustCmd,
		qualifiedCmd,
		"agentteams/homebrew-tap",
		"Formula/lid-awake.rb",
		"HOMEBREW_TAP_TOKEN",
		"SHA256SUMS",
	} {
		if !strings.Contains(spec, req) {
			t.Fatalf("docs/spec.md missing expected Homebrew tap spec term %q", req)
		}
	}
	for _, stale := range []string{"fimreal/homebrew-tap", "brew tap fimreal/tap"} {
		if strings.Contains(spec, stale) {
			t.Fatalf("docs/spec.md still contains stale tap reference %q", stale)
		}
	}
}
