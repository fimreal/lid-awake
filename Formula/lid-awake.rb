class LidAwake < Formula
  desc "Keep a Mac awake when the lid is closed"
  homepage "https://github.com/fimreal/lid-awake"
  url "https://github.com/fimreal/lid-awake/releases/download/v0.1.6/lid-awake_v0.1.6_darwin_arm64.tar.gz"
  version "0.1.6"
  sha256 "47a75653395ef77e06fe9d192867890a95949a1826fab8c7276fa9eb1790d5f5"

  depends_on :macos
  depends_on arch: :arm64

  def install
    bin.install "lid-awake"
    generate_completions_from_executable(bin/"lid-awake", "completion")
  end

  def post_install
    return if %w[1 true yes].include?(ENV["HOMEBREW_LID_AWAKE_SKIP_INSTALL"].to_s.strip.downcase)

    ok = Kernel.system((opt_bin/"lid-awake").to_s, "install", "--from-brew")
    unless ok
      opoo "lid-awake post-install check skipped; run `sudo lid-awake install` manually if needed."
    end
  rescue StandardError => e
    opoo "lid-awake post-install check skipped (#{e.class}); run `sudo lid-awake install` manually if needed."
  end

  def caveats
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
  end

  test do
    assert_match "lid-awake v#{version}", shell_output("#{bin}/lid-awake version")
  end
end
