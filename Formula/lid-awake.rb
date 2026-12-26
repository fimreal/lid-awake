class LidAwake < Formula
  desc "Keep a Mac awake when the lid is closed"
  homepage "https://github.com/fimreal/lid-awake"
  url "https://github.com/fimreal/lid-awake/releases/download/v0.1.7/lid-awake_v0.1.7_darwin_arm64.tar.gz"
  version "0.1.7"
  sha256 "4738b9c6b96aa860f497f2e29b45318f1b9a3e3860cb34ed667ae6564e8751d7"

  depends_on :macos
  depends_on arch: :arm64

  # `completion`, `install --from-brew`, and root-managed fixed daemon path are available from v0.1.7+.
  MIN_HOOK_VERSION = "0.1.7"

  def install
    bin.install "lid-awake"
    if supports_brew_hooks? && binary_supports_completion?(bin/"lid-awake")
      generate_completions_from_executable(bin/"lid-awake", "completion")
    end
  end

  def post_install
    return if %w[1 true yes].include?(ENV["HOMEBREW_LID_AWAKE_SKIP_INSTALL"].to_s.strip.downcase)
    return unless supports_brew_hooks?

    ok = Kernel.system((opt_bin/"lid-awake").to_s, "install", "--from-brew")
    unless ok
      opoo "lid-awake post-install check skipped; run `sudo lid-awake install` manually if needed."
    end
  rescue StandardError => e
    opoo "lid-awake post-install check skipped (#{e.class}); run `sudo lid-awake install` manually if needed."
  end

  def caveats
    if supports_brew_hooks?
      <<~EOS
        Register the privileged background service, deploy the daemon binary to
        /Library/Application Support/lid-awake/lid-awake, and capture the current display sleep settings:
          sudo lid-awake install

        Upgrade Homebrew-managed installations with:
          brew upgrade lid-awake
        Homebrew automatically runs a non-blocking, idempotent post-install service check
        (disable with HOMEBREW_LID_AWAKE_SKIP_INSTALL=1). Homebrew does not replace the
        root-managed daemon binary; run `sudo lid-awake install` after upgrading to deploy
        the new daemon binary or migrate a legacy plist (`launchctl kickstart` alone does not
        replace the deployed binary; existing original_display_sleep and state.json are preserved).

        Before removing the formula, restore settings and remove the service first:
          sudo lid-awake uninstall
          brew uninstall lid-awake
      EOS
    else
      <<~EOS
        Register the privileged background service and capture the current display sleep settings:
          sudo lid-awake install

        Upgrade Homebrew-managed installations with:
          brew upgrade lid-awake
        If the background service is installed, re-run `sudo lid-awake install` after upgrading
        to update the LaunchDaemon binary path and restart the daemon (existing original_display_sleep is preserved).
        Note: shell completion installation and automatic post-install service checks (with
        HOMEBREW_LID_AWAKE_SKIP_INSTALL=1) require lid-awake v#{MIN_HOOK_VERSION} or later.

        Before removing the formula, restore settings and remove the service first:
          sudo lid-awake uninstall
          brew uninstall lid-awake
      EOS
    end
  end

  test do
    assert_match "lid-awake v#{version}", shell_output("#{bin}/lid-awake version")
  end

  private

  def supports_brew_hooks?
    Gem::Version.new(version.to_s) >= Gem::Version.new(MIN_HOOK_VERSION)
  end

  def binary_supports_completion?(exe)
    Kernel.system(exe.to_s, "completion", "--help", out: File::NULL, err: File::NULL) == true
  rescue StandardError
    false
  end
end
