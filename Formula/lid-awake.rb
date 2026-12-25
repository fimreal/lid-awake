class LidAwake < Formula
  desc "Keep a Mac awake when the lid is closed"
  homepage "https://github.com/fimreal/lid-awake"
  url "https://github.com/fimreal/lid-awake/releases/download/v0.1.5/lid-awake_v0.1.5_darwin_arm64.tar.gz"
  version "0.1.5"
  sha256 "8e42caed413c9dc5ab684b3647267c98477df4293c503c6b2bbcb9d0df713295"

  depends_on :macos
  depends_on arch: :arm64

  def install
    bin.install "lid-awake"
  end

  def caveats
    <<~EOS
      Register the privileged background service and capture the current display sleep settings:
        sudo lid-awake install

      Upgrade Homebrew-managed installations with:
        brew upgrade lid-awake
      If the background service is installed, re-run `sudo lid-awake install` after upgrading
      to update the LaunchDaemon binary path and restart the daemon (existing original_display_sleep is preserved).

      Before removing the formula, restore settings and remove the service first:
        sudo lid-awake uninstall
        brew uninstall lid-awake
    EOS
  end

  test do
    assert_match "lid-awake v#{version}", shell_output("#{bin}/lid-awake version")
  end
end
