class LidAwake < Formula
  desc "Keep a Mac awake when the lid is closed"
  homepage "https://github.com/fimreal/lid-awake"
  url "https://github.com/fimreal/lid-awake/releases/download/v0.0.0/lid-awake_v0.0.0_darwin_arm64.tar.gz"
  version "0.0.0"
  sha256 "REPLACE_WITH_SHA256_FROM_SHA256SUMS"

  depends_on arch: :arm64
  depends_on macos: :ventura

  def install
    bin.install "lid-awake"
  end

  def caveats
    <<~EOS
      Register the privileged background service and capture the current display sleep settings:
        sudo lid-awake install

      Before removing the formula, restore settings and remove the service:
        sudo lid-awake uninstall

      Upgrade Homebrew-managed installations with:
        brew upgrade lid-awake
    EOS
  end
end
