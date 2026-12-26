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

	// Deprecated `def post_install` must not be present; Formula must use declarative `post_install_steps`.
	if regexp.MustCompile(`(?m)^\s*def\s+post_install\b`).MatchString(content) {
		t.Fatalf("Formula must not define deprecated `def post_install`; use `post_install_steps` instead")
	}

	// post_install_steps: non-privileged, non-blocking, declarative hook calling `install --from-brew` (spec §8 & §13).
	postInstallBlockRe := regexp.MustCompile(`(?s)\n  post_install_steps do\b(.*?)\n  end`)
	postInstallMatch := postInstallBlockRe.FindStringSubmatch(content)
	if len(postInstallMatch) != 2 {
		t.Fatalf("Formula missing post_install_steps block")
	}
	if err := validatePostInstallVersion(ver, minHookVer); err != nil {
		t.Fatal(err)
	}
	postInstallBody := postInstallMatch[1]
	for _, req := range []string{
		`if_path_exists "lid-awake", base: :opt_bin do`,
		`run "lid-awake",`,
		`args:`,
		`["install", "--from-brew"]`,
		`must_succeed: false`,
		`print_stdout: true`,
	} {
		if !strings.Contains(postInstallBody, req) {
			t.Fatalf("Formula post_install_steps block missing %q, got:\n%s", req, postInstallBody)
		}
	}
	if !regexp.MustCompile(`(?s)run\s+"lid-awake",.*?base:\s*:opt_bin`).MatchString(postInstallBody) {
		t.Fatalf("Formula post_install_steps run step missing `base: :opt_bin`, got:\n%s", postInstallBody)
	}
	installIdx := strings.Index(content, "\n  def install\n")
	postStepsIdx := strings.Index(content, "\n  post_install_steps do")
	caveatsIdx := strings.Index(content, "\n  def caveats\n")
	if installIdx < 0 || postStepsIdx < 0 || caveatsIdx < 0 || !(installIdx < postStepsIdx && postStepsIdx < caveatsIdx) {
		t.Fatalf("Formula component order invalid: expected def install (%d) < post_install_steps (%d) < def caveats (%d)",
			installIdx, postStepsIdx, caveatsIdx)
	}
	var execLines []string
	for _, line := range strings.Split(postInstallBody, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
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
		"opoo",
		"Kernel.",
		"ENV[",
		"File.write",
		"IO.write",
		"FileUtils",
		"write_file",
		"remove",
		"set_permissions",
		"set_ownership",
		"terminate_process",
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
			t.Fatalf("Formula post_install_steps must not contain %q, got:\n%s", forbidden, execBody)
		}
	}
	bareSystemRe := regexp.MustCompile(`(^|[^.])\bsystem\s*[\("']`)
	if bareSystemRe.MatchString(execBody) {
		t.Fatalf("Formula post_install_steps must use declarative `run` instead of `system`:\n%s", execBody)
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
require "open3"

class InstallStepsDSL < BasicObject
  def initialize
    @steps = []
    @guards = []
  end

  attr_reader :steps

  def if_path_exists(path, base:, &block)
    prev = @guards
    @guards = prev + [{ condition: "if_exists", path: path.to_s, base: base.to_sym }]
    instance_eval(&block)
  ensure
    @guards = prev
  end

  def run(command, args: [], base: nil, env: {}, sudo: false, must_succeed: true, print_stdout: false, print_stderr: true)
    @steps << {
      type: "run",
      command: command.to_s,
      base: base ? base.to_sym : nil,
      args: args.map(&:to_s),
      env: env,
      sudo: sudo,
      must_succeed: must_succeed,
      print_stdout: print_stdout,
      print_stderr: print_stderr,
      guards: @guards.dup,
    }
  end
end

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

    def post_install_steps(&block)
      @post_install_steps ||= []
      return @post_install_steps unless block

      dsl = InstallStepsDSL.new
      dsl.instance_eval(&block)
      @post_install_steps.concat(dsl.steps)
    end
  end

  attr_reader :completion_calls, :version, :step_runs

  def initialize(bin_dir, opt_bin_dir, ver_override = nil)
    @bin = Pathname.new(bin_dir)
    @opt_bin = Pathname.new(opt_bin_dir)
    @version = ver_override || self.class.declared_version
    @completion_calls = []
    @step_runs = []
  end

  def bin
    @bin
  end

  def opt_bin
    @opt_bin
  end

  def post_install_steps
    self.class.post_install_steps
  end

  def generate_completions_from_executable(exe, *args)
    @completion_calls << [exe.to_s, *args]
    unless Kernel.system(exe.to_s, *args, "bash", out: File::NULL, err: File::NULL)
      raise "generate_completions_from_executable failed for #{exe}"
    end
  end

  def run_post_install_steps
    @step_runs.clear
    post_install_steps.each do |step|
      guards_ok = step[:guards].all? do |g|
        raise "unsupported guard: #{g.inspect}" unless g[:condition] == "if_exists"
        target = public_send(g[:base]) / g[:path]
        target.exist?
      end
      next unless guards_ok

      raise "unexpected step type: #{step[:type]}" unless step[:type] == "run"
      raise "post_install_steps must never use sudo" if step[:sudo]

      exe = step[:base] ? (public_send(step[:base]) / step[:command]).to_s : step[:command]
      stdout, stderr, status = Open3.capture3(step[:env], exe, *step[:args])
      @step_runs << { exe: exe, args: step[:args], stdout: stdout, stderr: stderr, exitstatus: status.exitstatus }
      if !status.success? && step[:must_succeed]
        raise "step failed with exit #{status.exitstatus}: #{exe} #{step[:args].join(' ')}"
      end
    end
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

# 0. Verify Formula uses declarative post_install_steps and does NOT define deprecated post_install.
assert_eq(LidAwake.instance_methods(false).include?(:post_install), false, "deprecated def post_install must be absent")
steps = LidAwake.post_install_steps
assert_eq(steps.length, 1, "post_install_steps count")
step = steps[0]
assert_eq(step[:type], "run", "step type")
assert_eq(step[:command], "lid-awake", "step command")
assert_eq(step[:base], :opt_bin, "step base")
assert_eq(step[:args], ["install", "--from-brew"], "step args")
assert_eq(step[:sudo], false, "step sudo must be false")
assert_eq(step[:must_succeed], false, "step must_succeed must be false")
assert_eq(step[:print_stdout], true, "step print_stdout must be true")
assert_eq(step[:print_stderr], true, "step print_stderr must be true")
assert_eq(step[:guards], [{ condition: "if_exists", path: "lid-awake", base: :opt_bin }], "step guards")

ENV["LID_AWAKE_SOCKET"] = File.join(work_dir, "nonexistent.sock")
ENV["LID_AWAKE_LANG"] = "en"
ENV.delete("HOMEBREW_LID_AWAKE_SKIP_INSTALL")
ENV.delete("LID_AWAKE_SKIP_BREW_INSTALL")

# 1. Version < MIN_HOOK_VERSION gating for completions and caveats.
hdir = setup_bin_dir(work_dir, "head-bin", head_bin)
f_old_ver = LidAwake.new(hdir, hdir, "0.1.6")
f_old_ver.instance_variable_set(:@bin, hdir)
f_old_ver.install
assert_eq(f_old_ver.completion_calls.length, 0, "version < MIN_HOOK_VERSION must skip completions")
cav_old = f_old_ver.caveats
raise "< MIN_HOOK_VERSION caveats must mention min version" unless cav_old.include?("v#{min_hook_ver}")
raise "< MIN_HOOK_VERSION caveats must not claim /Library/Application Support deploy yet" if cav_old.include?("/Library/Application Support/lid-awake/lid-awake")

if !tag_bin.empty? && Gem::Version.new(LidAwake.declared_version) < Gem::Version.new(min_hook_ver)
  bdir = setup_bin_dir(work_dir, "tag-bin", tag_bin)
  f_def = LidAwake.new(bdir, bdir, min_hook_ver)
  f_def.instance_variable_set(:@bin, bdir)
  f_def.install
  assert_eq(f_def.completion_calls.length, 0, "old binary must skip completions via capability probe")
end

# 2. Real HEAD CLI with version >= MIN_HOOK_VERSION: install generates completions;
#    post_install_steps invokes the real CLI with skip env (safe under any user) and without skip env (non-root only).
f_head = LidAwake.new(hdir, hdir, min_hook_ver)
f_head.instance_variable_set(:@bin, hdir)
f_head.install
assert_eq(f_head.completion_calls.length, 1, "HEAD install must generate completions")
assert_eq(f_head.completion_calls[0][1], "completion", "HEAD completion subcommand")

["1", "true", "YES", " true "].each do |val|
  ENV["HOMEBREW_LID_AWAKE_SKIP_INSTALL"] = val
  f_head.run_post_install_steps
  assert_eq(f_head.step_runs.length, 1, "skip(#{val}) step run count")
  assert_eq(f_head.step_runs[0][:exitstatus], 0, "skip(#{val}) exit status")
  raise "skip(#{val}) stdout missing skipped notice: #{f_head.step_runs[0][:stdout].inspect}" unless f_head.step_runs[0][:stdout].include?("Skipped background service check")
end
ENV.delete("HOMEBREW_LID_AWAKE_SKIP_INSTALL")

if Process.euid != 0
  f_head.run_post_install_steps
  assert_eq(f_head.step_runs.length, 1, "non-root HEAD post_install_steps run count")
  assert_eq(f_head.step_runs[0][:exitstatus], 0, "non-root HEAD post_install_steps must exit 0")
end

cav_head = f_head.caveats
raise "HEAD caveats missing root fixed path" unless cav_head.include?("/Library/Application Support/lid-awake/lid-awake")
raise "HEAD caveats missing skip env" unless cav_head.include?("HOMEBREW_LID_AWAKE_SKIP_INSTALL=1")

# 3. Missing binary at opt_bin: if_path_exists guard skips execution cleanly.
empty_dir = File.join(work_dir, "empty-opt-bin")
FileUtils.mkdir_p(empty_dir)
f_missing = LidAwake.new(hdir, empty_dir, min_hook_ver)
f_missing.run_post_install_steps
assert_eq(f_missing.step_runs.length, 0, "missing binary must be skipped by if_path_exists")

# 4. Non-zero exit from binary: must_succeed: false keeps post_install_steps non-blocking,
#    and binary_supports_completion? skips completion generation cleanly.
fail_dir = File.join(work_dir, "fail-opt-bin")
FileUtils.mkdir_p(fail_dir)
fail_bin = File.join(fail_dir, "lid-awake")
File.write(fail_bin, "#!/bin/sh\necho simulated-failure >&2\nexit 42\n")
File.chmod(0755, fail_bin)
f_fail = LidAwake.new(fail_dir, fail_dir, min_hook_ver)
f_fail.instance_variable_set(:@bin, BinProxy.new(fail_dir))
f_fail.install
assert_eq(f_fail.completion_calls.length, 0, "failing binary must skip completions via capability probe")
f_fail.run_post_install_steps
assert_eq(f_fail.step_runs.length, 1, "failing binary step run count")
assert_eq(f_fail.step_runs[0][:exitstatus], 42, "failing binary exit status observed without raising")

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

// Declarative steps are registered independently of supports_brew_hooks?.
func validatePostInstallVersion(ver, minHookVer string) error {
	cmp, ok := version.CompareSemver(ver, minHookVer)
	if !ok || cmp < 0 {
		return fmt.Errorf("Formula declaring post_install_steps requires version %s >= MIN_HOOK_VERSION %s with valid SemVer", ver, minHookVer)
	}
	return nil
}

func TestPostInstallVersionContract(t *testing.T) {
	for _, tc := range []struct {
		name, ver, minimum string
		wantError          bool
	}{
		{"rollback", "0.1.6", "0.1.7", true},
		{"equal", "0.1.7", "0.1.7", false},
		{"newer", "0.1.10", "0.1.7", false},
		{"prerelease", "0.1.7-rc.1", "0.1.7", true},
		{"invalid_version", "invalid", "0.1.7", true},
		{"invalid_minimum", "0.1.7", "invalid", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validatePostInstallVersion(tc.ver, tc.minimum); (err != nil) != tc.wantError {
				t.Fatalf("validatePostInstallVersion(%q, %q) = %v, wantError %v", tc.ver, tc.minimum, err, tc.wantError)
			}
		})
	}
}
