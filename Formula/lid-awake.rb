class LidAwake < Formula
  desc "Keep a Mac awake when the lid is closed"
  homepage "https://github.com/fimreal/lid-awake"
  url "https://github.com/fimreal/lid-awake/releases/download/v0.1.3/lid-awake_v0.1.3_darwin_arm64.tar.gz"
  version "0.1.3"
  sha256 "8f5d53dc1bd9fce915a02cd408e5244f5360081bcd60d94e0f366486a01644ca"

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
