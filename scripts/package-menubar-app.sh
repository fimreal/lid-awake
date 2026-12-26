#!/usr/bin/env bash
set -euo pipefail

BIN_PATH=""
VERSION="0.1.0"
OUT_APP="dist/Lid Awake.app"
OUT_ZIP=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --bin)
      BIN_PATH="${2:-}"
      shift 2
      ;;
    --version)
      VERSION="${2:-}"
      shift 2
      ;;
    --out-app)
      OUT_APP="${2:-}"
      shift 2
      ;;
    --out-zip)
      OUT_ZIP="${2:-}"
      shift 2
      ;;
    *)
      echo "Unknown argument: $1" >&2
      exit 2
      ;;
  esac
done

if [[ -z "${BIN_PATH}" || ! -f "${BIN_PATH}" ]]; then
  echo "Missing or non-existent --bin path: ${BIN_PATH}" >&2
  exit 2
fi

BUNDLE_VERSION="${VERSION#v}"
BUNDLE_VERSION="${BUNDLE_VERSION%%[-+]*}"
if [[ ! "${BUNDLE_VERSION}" =~ ^[0-9]+(\.[0-9]+){0,2}$ ]]; then
  BUNDLE_VERSION="0.1.0"
fi

rm -rf "${OUT_APP}"
mkdir -p "${OUT_APP}/Contents/MacOS"
cp "${BIN_PATH}" "${OUT_APP}/Contents/MacOS/lid-awake-menubar"
chmod 0755 "${OUT_APP}/Contents/MacOS/lid-awake-menubar"

cat > "${OUT_APP}/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleDisplayName</key>
  <string>Lid Awake</string>
  <key>CFBundleExecutable</key>
  <string>lid-awake-menubar</string>
  <key>CFBundleIdentifier</key>
  <string>com.lid-awake.menubar</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>Lid Awake</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>${BUNDLE_VERSION}</string>
  <key>CFBundleVersion</key>
  <string>${BUNDLE_VERSION}</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>LSUIElement</key>
  <true/>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF

if command -v plutil >/dev/null 2>&1; then
  plutil -lint "${OUT_APP}/Contents/Info.plist"
fi

if command -v codesign >/dev/null 2>&1; then
  codesign --force --sign - "${OUT_APP}"
  codesign --verify --strict "${OUT_APP}"
fi

if [[ -n "${OUT_ZIP}" ]]; then
  mkdir -p "$(dirname "${OUT_ZIP}")"
  rm -f "${OUT_ZIP}"
  ditto -c -k --sequesterRsrc --keepParent "${OUT_APP}" "${OUT_ZIP}"
fi
