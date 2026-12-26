package upgrade

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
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

	// def install: binary + static completions only; zero privileged commands.
	installBlockRe := regexp.MustCompile(`(?s)def install\b(.*?)\n  end`)
	installMatch := installBlockRe.FindStringSubmatch(content)
	if len(installMatch) != 2 {
		t.Fatalf("Formula missing def install block")
	}
	installBody := installMatch[1]
	for _, req := range []string{
		`bin.install "lid-awake"`,
		`generate_completions_from_executable(bin/"lid-awake", "completion")`,
	} {
		if !strings.Contains(installBody, req) {
			t.Fatalf("Formula install block missing %q, got:\n%s", req, installBody)
		}
	}
	for _, forbidden := range []string{"sudo", "launchctl", "pmset", "bootstrap", "bootout"} {
		if strings.Contains(installBody, forbidden) {
			t.Fatalf("Formula install block must not invoke privileged command %q", forbidden)
		}
	}

	// def post_install: non-privileged, non-blocking, skip-env-aware hook calling `install --from-brew` (spec §8 & §13).
	postInstallBlockRe := regexp.MustCompile(`(?s)def post_install\b(.*?)\n  end`)
	postInstallMatch := postInstallBlockRe.FindStringSubmatch(content)
	if len(postInstallMatch) != 2 {
		t.Fatalf("Formula missing def post_install block")
	}
	postInstallBody := postInstallMatch[1]
	for _, req := range []string{
		`ENV["HOMEBREW_LID_AWAKE_SKIP_INSTALL"]`,
		`Kernel.system((opt_bin/"lid-awake").to_s, "install", "--from-brew")`,
		`rescue StandardError`,
		`opoo `,
	} {
		if !strings.Contains(postInstallBody, req) {
			t.Fatalf("Formula post_install block missing %q, got:\n%s", req, postInstallBody)
		}
	}
	// Strip human-readable opoo warning strings before checking executable statements for forbidden calls.
	var execLines []string
	for _, line := range strings.Split(postInstallBody, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "opoo ") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		execLines = append(execLines, trimmed)
	}
	execBody := strings.Join(execLines, "\n")
	for _, forbidden := range []string{
		"sudo",
		"pmset",
		"launchctl",
		"bootstrap",
		"bootout",
		"raise",
		"odie",
		"File.write",
		"IO.write",
		"FileUtils",
		"/Library/LaunchDaemons",
		"/Library/Application Support",
		"/var/db/lid-awake",
		"`",
		"%x",
		"Open3",
		"spawn",
		"exec(",
	} {
		if strings.Contains(execBody, forbidden) {
			t.Fatalf("Formula post_install executable code must not contain %q, got:\n%s", forbidden, execBody)
		}
	}
	// Disallow Homebrew's raising `system(...)` helper; must use non-throwing `Kernel.system(...)`.
	bareSystemRe := regexp.MustCompile(`(^|[^.])\bsystem\s*[\("']`)
	if bareSystemRe.MatchString(execBody) {
		t.Fatalf("Formula post_install must use non-throwing Kernel.system instead of Formula#system:\n%s", execBody)
	}

	// def caveats: must document fixed root path, skip switch, install/upgrade/uninstall boundaries.
	caveatsBlockRe := regexp.MustCompile(`(?s)def caveats\b(.*?)\n  end`)
	caveatsMatch := caveatsBlockRe.FindStringSubmatch(content)
	if len(caveatsMatch) != 2 {
		t.Fatalf("Formula missing def caveats block")
	}
	caveatsBody := caveatsMatch[1]
	for _, req := range []string{
		"sudo lid-awake install",
		"/Library/Application Support/lid-awake/lid-awake",
		"brew upgrade lid-awake",
		"HOMEBREW_LID_AWAKE_SKIP_INSTALL=1",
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

	// Run `ruby -c` syntax check and runtime non-blocking behavior verification when ruby is available.
	if rubyBin, err := exec.LookPath("ruby"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		out, err := exec.CommandContext(ctx, rubyBin, "-c", formulaPath).CombinedOutput()
		if err != nil {
			t.Fatalf("ruby -c %s failed: %v\n%s", formulaPath, err, string(out))
		}

		// Runtime verification of post_install skip switch & non-blocking error handling via minimal Formula stub.
		rubyHarness := `
require "pathname"

class Formula
  class << self
    def desc(*); end
    def homepage(*); end
    def url(*); end
    def version(*); end
    def sha256(*); end
    def depends_on(*); end
    def test(&_block); end
  end

  attr_reader :warnings

  def initialize(opt_bin_path)
    @opt_bin = Pathname.new(opt_bin_path)
    @warnings = []
  end

  def opt_bin
    @opt_bin
  end

  def opoo(msg)
    @warnings << msg
  end
end

load ARGV[0]

$calls = []
$mode = :ok

module Kernel
  alias_method :orig_system, :system
  def system(*args)
    $calls << args
    case $mode
    when :ok
      true
    when :false
      false
    when :nil
      nil
    when :raise
      raise Errno::ENOENT, "simulated missing binary"
    end
  end
  module_function :system
end

def assert_eq(got, want, label)
  raise "#{label}: got #{got.inspect}, want #{want.inspect}" unless got == want
end

# 1. Skip env 1 / true / YES / padded -> zero Kernel.system calls, zero warnings.
["1", "true", "YES", " true "].each do |val|
  ENV["HOMEBREW_LID_AWAKE_SKIP_INSTALL"] = val
  $calls.clear
  f = LidAwake.new("/opt/homebrew/opt/lid-awake/bin")
  f.post_install
  assert_eq($calls.length, 0, "skip(#{val}) calls")
  assert_eq(f.warnings.length, 0, "skip(#{val}) warnings")
end
ENV.delete("HOMEBREW_LID_AWAKE_SKIP_INSTALL")

# 2. Normal success -> invokes opt_bin/lid-awake install --from-brew with no warnings.
$mode = :ok
$calls.clear
f = LidAwake.new("/opt/homebrew/opt/lid-awake/bin")
f.post_install
assert_eq($calls, [["/opt/homebrew/opt/lid-awake/bin/lid-awake", "install", "--from-brew"]], "ok calls")
assert_eq(f.warnings.length, 0, "ok warnings")

# 3. Non-zero exit (false) -> warns via opoo, does NOT raise.
$mode = :false
$calls.clear
f = LidAwake.new("/opt/homebrew/opt/lid-awake/bin")
f.post_install
assert_eq(f.warnings.length, 1, "false warnings")
raise "missing sudo hint" unless f.warnings[0].include?("sudo lid-awake install")

# 4. Command execution nil (binary missing) -> warns via opoo, does NOT raise.
$mode = :nil
f = LidAwake.new("/opt/homebrew/opt/lid-awake/bin")
f.post_install
assert_eq(f.warnings.length, 1, "nil warnings")

# 5. Raised StandardError -> rescued, warns via opoo, does NOT raise.
$mode = :raise
f = LidAwake.new("/opt/homebrew/opt/lid-awake/bin")
f.post_install
assert_eq(f.warnings.length, 1, "raise warnings")
raise "missing error class" unless f.warnings[0].include?("Errno::ENOENT")

puts "RUBY_POST_INSTALL_OK"
`
		out, err = exec.CommandContext(ctx, rubyBin, "-e", rubyHarness, formulaPath).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "RUBY_POST_INSTALL_OK") {
			t.Fatalf("ruby post_install harness failed: %v\n%s", err, string(out))
		}
	}
}
