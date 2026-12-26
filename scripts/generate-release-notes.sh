#!/usr/bin/env bash
set -euo pipefail

TAG=""
BUILD_MODE=""
OUT_FILE="RELEASE_NOTES.md"
PREV_TAG=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --tag)
      TAG="${2:-}"
      shift 2
      ;;
    --build-mode)
      BUILD_MODE="${2:-}"
      shift 2
      ;;
    --out)
      OUT_FILE="${2:-}"
      shift 2
      ;;
    --prev-tag)
      PREV_TAG="${2:-}"
      shift 2
      ;;
    *)
      echo "Unknown argument: $1" >&2
      exit 2
      ;;
  esac
done

if [[ -z "${TAG}" ]]; then
  echo "Missing --tag" >&2
  exit 2
fi

if [[ "${BUILD_MODE}" != "macos-native" && "${BUILD_MODE}" != "ubuntu-fallback" ]]; then
  echo "Unexpected build mode: ${BUILD_MODE}" >&2
  exit 1
fi

if [[ -z "${PREV_TAG}" ]]; then
  PREV_TAG="$(git describe --tags --abbrev=0 "${TAG}^" 2>/dev/null || true)"
fi

{
  echo "## 构建方式"
  case "${BUILD_MODE}" in
    macos-native)
      echo "- **构建方式**：macOS 原生构建（\`macos-14\` arm64，\`CGO_ENABLED=1\`，\`MACOSX_DEPLOYMENT_TARGET=12.0\`）"
      echo "- **功能说明**：已编入 cgo 主路径，合盖锁屏优先使用 \`SACLockScreenImmediate\`（失败仍自动回退 \`pmset displaysleepnow\`），合盖与电源事件启用 IOKit 实时监听；同时附带独立可选的 macOS 菜单栏 GUI 客户端 \`LidAwake_${TAG}_darwin_arm64.zip\`（内含 \`Lid Awake.app\`，\`LSUIElement=true\`）。"
      ;;
    ubuntu-fallback)
      echo "- **构建方式**：Ubuntu 交叉编译（\`ubuntu-24.04\` fallback，\`CGO_ENABLED=0\`）"
      echo "- **降级说明**：本次为 Ubuntu fallback 构建，不含菜单栏 GUI 产物（缺少 macOS AppKit SDK）；合盖锁屏自动回退至 \`pmset displaysleepnow\`（建议在「系统设置 → 锁定屏幕」将密码锁定设为**立即**），合盖与电源事件监听由定时轮询兜底；核心 \`pmset -a disablesleep 1/0\` 防睡保活、租约管理、低电量护栏、纯命令 \`notifyutil\` 温度护栏与 \`displaysleep\` 控屏能力保持完整可用。"
      ;;
  esac
  echo
  echo "## 变更"
  if [[ -n "${PREV_TAG}" ]]; then
    echo "From ${PREV_TAG} to ${TAG}:"
    git log --no-merges --pretty='- %h %s' "${PREV_TAG}..${TAG}" 2>/dev/null || true
  else
    git log --no-merges --pretty='- %h %s' -n 20 "${TAG}" 2>/dev/null || true
  fi
  echo
  echo "## 安装与校验"
  echo
  echo "### CLI（\`lid-awake_${TAG}_darwin_arm64.tar.gz\`）"
  echo
  echo "下载 \`lid-awake_${TAG}_darwin_arm64.tar.gz\` 与 \`SHA256SUMS\` 后执行以下失败即停命令链（条目缺失、重复或校验失败会自动中止，不会解压、解除隔离或执行）："
  echo '```sh'
  echo "ASSET=\"lid-awake_${TAG}_darwin_arm64.tar.gz\" && \\"
  echo '  ENTRY="$(awk -v f="${ASSET}" '\''$2 == f || $2 == "*" f { print }'\'' SHA256SUMS)" && \'
  echo '  test "$(printf '\''%s\n'\'' "${ENTRY}" | grep -c .)" -eq 1 && \'
  echo '  printf '\''%s\n'\'' "${ENTRY}" | shasum -a 256 -c - && \'
  echo '  mkdir -p lid-awake && \'
  echo '  tar -xzf "${ASSET}" -C lid-awake && \'
  echo '  (xattr -d com.apple.quarantine ./lid-awake/lid-awake 2>/dev/null || true) && \'
  echo '  ./lid-awake/lid-awake version'
  echo '```'
  if [[ "${BUILD_MODE}" == "macos-native" ]]; then
    echo
    echo "### 可选菜单栏 GUI（\`LidAwake_${TAG}_darwin_arm64.zip\`）"
    echo
    echo "下载 \`LidAwake_${TAG}_darwin_arm64.zip\` 与 \`SHA256SUMS\` 后执行以下独立失败即停命令链（条目缺失、重复或校验失败会自动中止，不会解压或解除隔离）："
    echo '```sh'
    echo "ASSET=\"LidAwake_${TAG}_darwin_arm64.zip\" && \\"
    echo '  ENTRY="$(awk -v f="${ASSET}" '\''$2 == f || $2 == "*" f { print }'\'' SHA256SUMS)" && \'
    echo '  test "$(printf '\''%s\n'\'' "${ENTRY}" | grep -c .)" -eq 1 && \'
    echo '  printf '\''%s\n'\'' "${ENTRY}" | shasum -a 256 -c - && \'
    echo '  ditto -x -k "${ASSET}" ./lid-awake-gui && \'
    echo '  (xattr -dr com.apple.quarantine "./lid-awake-gui/Lid Awake.app" 2>/dev/null || true)'
    echo '```'
  fi
  echo
  echo "## Homebrew formula synchronization"
  echo "Update \`Formula/lid-awake.rb\` in both this repository and \`fimreal/homebrew-tap\` after the release assets are published:"
  echo "- \`version\`: \`${TAG#v}\`"
  echo "- \`url\`: \`https://github.com/fimreal/lid-awake/releases/download/${TAG}/lid-awake_${TAG}_darwin_arm64.tar.gz\`"
  echo "- \`sha256\`: copy the 64-char hex digest for \`lid-awake_${TAG}_darwin_arm64.tar.gz\` from \`SHA256SUMS\`"
  echo
  echo "## 签名说明"
  echo "本构建未做 Apple Developer ID 签名与公证（仅含 ad-hoc 签名），首次运行前请务必先完成上方 SHA-256 校验，再在 Finder 中右键打开或通过上方命令中的 \`xattr\` 解除隔离。"
} > "${OUT_FILE}"
