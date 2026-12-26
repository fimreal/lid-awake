package upgrade

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"git.epurs.com/agentteams/lid-awake/internal/version"
)

func TestHomebrewFormulaContract(t *testing.T) {
	repoRoot := filepath.Join("..", "..")
	formulaPath := filepath.Join(repoRoot, "Formula", "lid-awake.rb")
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

	minHookRe := regexp.MustCompile(`(?m)^\s*MIN_HOOK_VERSION\s*=\s*"([^"]+)"\s*$`)
	minHookMatch := minHookRe.FindStringSubmatch(content)
	if len(minHookMatch) != 2 {
		t.Fatalf("Formula missing MIN_HOOK_VERSION constant")
	}
	minHookVer := minHookMatch[1]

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

	// def install: binary + version/capability-gated static completions only; zero privileged commands.
	installBlockRe := regexp.MustCompile(`(?s)def install\b(.*?)\n  end`)
	installMatch := installBlockRe.FindStringSubmatch(content)
	if len(installMatch) != 2 {
		t.Fatalf("Formula missing def install block")
	}
	installBody := installMatch[1]
	for _, req := range []string{
		`bin.install "lid-awake"`,
		`supports_brew_hooks?`,
		`binary_supports_completion?(bin/"lid-awake")`,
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

	// def post_install: non-privileged, non-blocking, version-gated, skip-env-aware hook calling `install --from-brew` (spec §8 & §13).
	postInstallBlockRe := regexp.MustCompile(`(?s)def post_install\b(.*?)\n  end`)
	postInstallMatch := postInstallBlockRe.FindStringSubmatch(content)
	if len(postInstallMatch) != 2 {
		t.Fatalf("Formula missing def post_install block")
	}
	postInstallBody := postInstallMatch[1]
	for _, req := range []string{
		`ENV["HOMEBREW_LID_AWAKE_SKIP_INSTALL"]`,
		`supports_brew_hooks?`,
		`Kernel.system((opt_bin/"lid-awake").to_s, "install", "--from-brew")`,
		`rescue StandardError`,
		`opoo `,
	} {
		if !strings.Contains(postInstallBody, req) {
			t.Fatalf("Formula post_install block missing %q, got:\n%s", req, postInstallBody)
		}
	}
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
	bareSystemRe := regexp.MustCompile(`(^|[^.])\bsystem\s*[\("']`)
	if bareSystemRe.MatchString(execBody) {
		t.Fatalf("Formula post_install must use non-throwing Kernel.system instead of Formula#system:\n%s", execBody)
	}

	// def caveats: must distinguish < MIN_HOOK_VERSION vs >= MIN_HOOK_VERSION and include core install/upgrade/uninstall boundaries.
	caveatsBlockRe := regexp.MustCompile(`(?s)def caveats\b(.*?)\n  end`)
	caveatsMatch := caveatsBlockRe.FindStringSubmatch(content)
	if len(caveatsMatch) != 2 {
		t.Fatalf("Formula missing def caveats block")
	}
	caveatsBody := caveatsMatch[1]
	for _, req := range []string{
		"supports_brew_hooks?",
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

	// Build and execute real CLIs: current HEAD binary AND the Formula-declared release tag binary (when tag exists in git).
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	tmpDir := t.TempDir()
	headBin := buildCLIBinary(t, ctx, repoRoot, filepath.Join(tmpDir, "lid-awake-head"), "v"+minHookVer)
	verifyHeadCLIHooks(t, ctx, headBin, tmpDir)

	formulaHooksEnabled := false
	if cmp, ok := version.CompareSemver(ver, minHookVer); ok && cmp >= 0 {
		formulaHooksEnabled = true
	}

	tagBin := ""
	if gitTagExists(ctx, repoRoot, tag) {
		tagSrc := extractGitTag(t, ctx, repoRoot, tag, filepath.Join(tmpDir, "tag-src"))
		tagBin = buildCLIBinary(t, ctx, tagSrc, filepath.Join(tmpDir, "lid-awake-"+tag), tag)

		// Verify real CLI built from the exact version declared in Formula/lid-awake.rb.
		verOut, err := exec.CommandContext(ctx, tagBin, "version").CombinedOutput()
		if err != nil || !strings.Contains(string(verOut), "lid-awake "+tag) {
			t.Fatalf("%s version failed: err=%v out=%q", tag, err, string(verOut))
		}

		compCmd := exec.CommandContext(ctx, tagBin, "completion", "bash")
		compErr := compCmd.Run()
		brewCmd := exec.CommandContext(ctx, tagBin, "install", "--from-brew")
		brewCmd.Env = append(os.Environ(),
			"HOMEBREW_LID_AWAKE_SKIP_INSTALL=1",
			"LID_AWAKE_SOCKET="+filepath.Join(tmpDir, "nonexistent.sock"),
		)
		brewErr := brewCmd.Run()

		if formulaHooksEnabled {
			if compErr != nil {
				t.Fatalf("Formula declares version %s (>= %s), so `completion bash` must succeed, got: %v", ver, minHookVer, compErr)
			}
			if brewErr != nil {
				t.Fatalf("Formula declares version %s (>= %s), so `install --from-brew` must succeed, got: %v", ver, minHookVer, brewErr)
			}
		} else {
			// Confirms Formula's declared version genuinely lacks these subcommands/flags,
			// so version/capability gating in Formula is mandatory to avoid breaking brew install/upgrade.
			if compErr == nil || brewErr == nil {
				t.Fatalf("Formula version %s (< %s) unexpectedly succeeded: compErr=%v brewErr=%v", ver, minHookVer, compErr, brewErr)
			}
		}
	} else {
		t.Logf("git tag %s not present in local checkout; skipping tag CLI build", tag)
	}

	// Run `ruby -c` syntax check and real-CLI + stub Formula execution harness when ruby is available.
	if rubyBin, err := exec.LookPath("ruby"); err == nil {
		out, err := exec.CommandContext(ctx, rubyBin, "-c", formulaPath).CombinedOutput()
		if err != nil {
			t.Fatalf("ruby -c %s failed: %v\n%s", formulaPath, err, string(out))
		}

		rubyHarness := `
require "pathname"
require "fileutils"

class Formula
  class << self
    attr_reader :declared_version
    def desc(*); end
    def homepage(*); end
    def url(*); end
    def version(v = nil)
      @declared_version = v if v
      @declared_version
    end
    def sha256(*); end
    def depends_on(*); end
    def test(&_block); end
  end

  attr_reader :warnings, :completion_calls, :version

  def initialize(bin_dir, opt_bin_dir, ver_override = nil)
    @bin = Pathname.new(bin_dir)
    @opt_bin = Pathname.new(opt_bin_dir)
    @version = ver_override || self.class.declared_version
    @warnings = []
    @completion_calls = []
  end

  def bin
    @bin
  end

  def opt_bin
    @opt_bin
  end

  def generate_completions_from_executable(exe, *args)
    @completion_calls << [exe.to_s, *args]
    unless Kernel.system(exe.to_s, *args, "bash", out: File::NULL, err: File::NULL)
      raise "generate_completions_from_executable failed for #{exe}"
    end
  end

  def opoo(msg)
    @warnings << msg
  end
end

class BinProxy < Pathname
  def install(_name)
    # Binary is already placed at target dir by the test harness.
  end
end

load ARGV[0]
head_bin = ARGV[1]
tag_bin = ARGV[2]
work_dir = ARGV[3]
min_hook_ver = LidAwake::MIN_HOOK_VERSION

def assert_eq(got, want, label)
  raise "#{label}: got #{got.inspect}, want #{want.inspect}" unless got == want
end

def setup_bin_dir(base, name, src)
  dir = File.join(base, name)
  FileUtils.mkdir_p(dir)
  dst = File.join(dir, "lid-awake")
  FileUtils.cp(src, dst)
  File.chmod(0755, dst)
  BinProxy.new(dir)
end

ENV["LID_AWAKE_SOCKET"] = File.join(work_dir, "nonexistent.sock")
ENV.delete("HOMEBREW_LID_AWAKE_SKIP_INSTALL")

# 1. Real declared-version CLI (e.g. v0.1.6): install & post_install must succeed without calling unsupported commands.
if !tag_bin.empty? && Gem::Version.new(LidAwake.declared_version) < Gem::Version.new(min_hook_ver)
  bdir = setup_bin_dir(work_dir, "tag-bin", tag_bin)
  f = LidAwake.new(bdir, bdir)
  f.instance_variable_set(:@bin, bdir)
  f.install
  assert_eq(f.completion_calls.length, 0, "v0.1.6 install must skip completions")
  f.post_install
  assert_eq(f.warnings.length, 0, "v0.1.6 post_install must skip cleanly with zero warnings")
  cav = f.caveats
  raise "v0.1.6 caveats must mention min version" unless cav.include?("v#{min_hook_ver}")
  raise "v0.1.6 caveats must not claim /Library/Application Support deploy yet" if cav.include?("/Library/Application Support/lid-awake/lid-awake")

  # Defensive check: even if version >= min_hook_ver, binary_supports_completion? prevents install crash on an old binary.
  f_def = LidAwake.new(bdir, bdir, min_hook_ver)
  f_def.instance_variable_set(:@bin, bdir)
  f_def.install
  assert_eq(f_def.completion_calls.length, 0, "old binary must skip completions via capability probe")
end

# 2. Real HEAD CLI with version >= MIN_HOOK_VERSION: install generates completions;
#    post_install executes the real CLI ONLY when non-root so running tests as root on darwin/arm64
#    can NEVER reach an unisolated P3 system install (root P3 is covered by isolated Go unit tests).
hdir = setup_bin_dir(work_dir, "head-bin", head_bin)
f_head = LidAwake.new(hdir, hdir, min_hook_ver)
f_head.instance_variable_set(:@bin, hdir)
f_head.install
assert_eq(f_head.completion_calls.length, 1, "HEAD install must generate completions")
assert_eq(f_head.completion_calls[0][1], "completion", "HEAD completion subcommand")
if Process.euid == 0
  ENV["HOMEBREW_LID_AWAKE_SKIP_INSTALL"] = "1"
  f_head.post_install
  assert_eq(f_head.warnings.length, 0, "HEAD post_install with skip env under root must exit 0 with zero warnings")
  ENV.delete("HOMEBREW_LID_AWAKE_SKIP_INSTALL")
else
  f_head.post_install
  assert_eq(f_head.warnings.length, 0, "HEAD post_install with real non-root CLI must exit 0 with zero warnings")
end
cav_head = f_head.caveats
raise "HEAD caveats missing root fixed path" unless cav_head.include?("/Library/Application Support/lid-awake/lid-awake")
raise "HEAD caveats missing skip env" unless cav_head.include?("HOMEBREW_LID_AWAKE_SKIP_INSTALL=1")

# 3. Stubbed Kernel.system verification for skip env and non-blocking error handling on >= MIN_HOOK_VERSION.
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

["1", "true", "YES", " true "].each do |val|
  ENV["HOMEBREW_LID_AWAKE_SKIP_INSTALL"] = val
  $calls.clear
  f = LidAwake.new("/opt/homebrew/bin", "/opt/homebrew/opt/lid-awake/bin", min_hook_ver)
  f.post_install
  assert_eq($calls.length, 0, "skip(#{val}) calls")
  assert_eq(f.warnings.length, 0, "skip(#{val}) warnings")
end
ENV.delete("HOMEBREW_LID_AWAKE_SKIP_INSTALL")

$mode = :false
f = LidAwake.new("/opt/homebrew/bin", "/opt/homebrew/opt/lid-awake/bin", min_hook_ver)
f.post_install
assert_eq(f.warnings.length, 1, "false warnings")
raise "missing sudo hint" unless f.warnings[0].include?("sudo lid-awake install")

$mode = :nil
f = LidAwake.new("/opt/homebrew/bin", "/opt/homebrew/opt/lid-awake/bin", min_hook_ver)
f.post_install
assert_eq(f.warnings.length, 1, "nil warnings")

$mode = :raise
f = LidAwake.new("/opt/homebrew/bin", "/opt/homebrew/opt/lid-awake/bin", min_hook_ver)
f.post_install
assert_eq(f.warnings.length, 1, "raise warnings")
raise "missing error class" unless f.warnings[0].include?("Errno::ENOENT")

puts "RUBY_FORMULA_REAL_CLI_OK"
`
		out, err = exec.CommandContext(ctx, rubyBin, "-e", rubyHarness, formulaPath, headBin, tagBin, filepath.Join(tmpDir, "ruby-work")).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "RUBY_FORMULA_REAL_CLI_OK") {
			t.Fatalf("ruby formula real-CLI harness failed: %v\n%s", err, string(out))
		}
	}
}

func buildCLIBinary(t *testing.T, ctx context.Context, srcDir, outPath, verTag string) string {
	t.Helper()
	cmd := exec.CommandContext(ctx, "go", "build",
		"-ldflags", fmt.Sprintf("-X git.epurs.com/agentteams/lid-awake/internal/version.Version=%s", verTag),
		"-o", outPath,
		"./cmd/lid-awake",
	)
	cmd.Dir = srcDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build (%s in %s) failed: %v\n%s", verTag, srcDir, err, string(out))
	}
	return outPath
}

func verifyHeadCLIHooks(t *testing.T, ctx context.Context, headBin, tmpDir string) {
	t.Helper()
	if out, err := exec.CommandContext(ctx, headBin, "completion", "--help").CombinedOutput(); err != nil {
		t.Fatalf("head CLI completion --help failed: %v\n%s", err, string(out))
	}
	if out, err := exec.CommandContext(ctx, headBin, "completion", "bash").CombinedOutput(); err != nil || !strings.Contains(string(out), "_lid_awake") {
		t.Fatalf("head CLI completion bash failed: %v\n%s", err, string(out))
	}

	skipCmd := exec.CommandContext(ctx, headBin, "install", "--from-brew")
	skipCmd.Env = append(os.Environ(), "HOMEBREW_LID_AWAKE_SKIP_INSTALL=1")
	if out, err := skipCmd.CombinedOutput(); err != nil {
		t.Fatalf("head CLI install --from-brew (skip env) failed: %v\n%s", err, string(out))
	}

	// Never execute unisolated real `install --from-brew` without skip env as root
	// (especially on darwin/arm64 where P3 could install to system paths); root P3 is
	// verified with isolated temp dirs and injected dependencies in internal/install & internal/cli.
	if os.Geteuid() == 0 {
		t.Logf("skipping unisolated real `install --from-brew` execution under root (euid=0, %s/%s)", runtime.GOOS, runtime.GOARCH)
		return
	}
	nonBlockCmd := exec.CommandContext(ctx, headBin, "install", "--from-brew")
	nonBlockCmd.Env = append(os.Environ(),
		"HOMEBREW_LID_AWAKE_SKIP_INSTALL=",
		"LID_AWAKE_SKIP_BREW_INSTALL=",
		"LID_AWAKE_SOCKET="+filepath.Join(tmpDir, "nonexistent.sock"),
	)
	if out, err := nonBlockCmd.CombinedOutput(); err != nil {
		t.Fatalf("head CLI install --from-brew (non-blocking) failed: %v\n%s", err, string(out))
	}
}

func gitTagExists(ctx context.Context, repoRoot, tag string) bool {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "refs/tags/"+tag)
	cmd.Dir = repoRoot
	return cmd.Run() == nil
}

func extractGitTag(t *testing.T, ctx context.Context, repoRoot, tag, dstDir string) string {
	t.Helper()
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "git", "archive", "--format=tar", tag)
	cmd.Dir = repoRoot
	tarBytes, err := cmd.Output()
	if err != nil {
		t.Fatalf("git archive %s failed: %v", tag, err)
	}
	tr := tar.NewReader(bytes.NewReader(tarBytes))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read tar for %s: %v", tag, err)
		}
		clean := filepath.Clean(hdr.Name)
		if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			continue
		}
		target := filepath.Join(dstDir, clean)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o777)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.Copy(f, tr); err != nil {
				_ = f.Close()
				t.Fatal(err)
			}
			_ = f.Close()
		}
	}
	return dstDir
}
