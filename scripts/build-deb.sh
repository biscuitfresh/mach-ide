#!/usr/bin/env bash
# Build a full, installable Debian/Ubuntu .deb package for Mach IDE
# containing BOTH the CGO_ENABLED=0 Go Engine (`mach-cli`) and the
# AOT release Flutter Linux Desktop bundle (`/opt/mach-ide/desktop`).
#
# Usage:
#   ./scripts/build-deb.sh [version]
#
# Example:
#   ./scripts/build-deb.sh 1.10.0
#   sudo apt install ./dist/mach-ide_1.10.0_amd64.deb

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${1:-1.10.0}"
OUT_DIR="${ROOT_DIR}/dist"

if ! command -v dpkg-deb >/dev/null 2>&1; then
  echo "build-deb: dpkg-deb is required (install dpkg)" >&2
  exit 1
fi
if ! command -v go >/dev/null 2>&1; then
  echo "build-deb: go toolchain is required on PATH" >&2
  exit 1
fi

resolve_flutter() {
  if [[ -n "${FLUTTER_BIN:-}" && -x "$FLUTTER_BIN" ]]; then
    echo "$FLUTTER_BIN"
    return 0
  fi
  if command -v flutter >/dev/null 2>&1; then
    command -v flutter
    return 0
  fi
  if [[ -n "${FLUTTER_ROOT:-}" && -x "$FLUTTER_ROOT/bin/flutter" ]]; then
    echo "$FLUTTER_ROOT/bin/flutter"
    return 0
  fi
  for candidate in "$HOME/dev/tools/flutter/bin/flutter" "$HOME/flutter/bin/flutter"; do
    if [[ -x "$candidate" ]]; then
      echo "$candidate"
      return 0
    fi
  done
  return 1
}

FLUTTER="$(resolve_flutter || true)"
if [[ -z "$FLUTTER" ]]; then
  echo "build-deb: could not find 'flutter' (set FLUTTER_BIN or FLUTTER_ROOT)" >&2
  exit 1
fi

DEB_ARCH="$(dpkg --print-architecture)"
case "$DEB_ARCH" in
  amd64)
    GOARCH="amd64"
    FLUTTER_BUNDLE_ARCH="x64"
    ;;
  arm64)
    GOARCH="arm64"
    FLUTTER_BUNDLE_ARCH="arm64"
    ;;
  *)
    echo "build-deb: unsupported Debian architecture: $DEB_ARCH" >&2
    exit 1
    ;;
esac

STAGE_DIR="$(mktemp -d "${TMPDIR:-/tmp}/mach-deb.XXXXXX")"
cleanup() {
  rm -rf "$STAGE_DIR"
}
trap cleanup EXIT

DEB_ROOT="${STAGE_DIR}/mach-ide_${VERSION}_${DEB_ARCH}"
mkdir -p \
  "${DEB_ROOT}/DEBIAN" \
  "${DEB_ROOT}/opt/mach-ide/desktop" \
  "${DEB_ROOT}/usr/bin" \
  "${DEB_ROOT}/usr/share/applications" \
  "${DEB_ROOT}/usr/share/icons/hicolor/256x256/apps" \
  "${DEB_ROOT}/usr/share/metainfo" \
  "${DEB_ROOT}/usr/share/doc/mach-ide" \
  "${OUT_DIR}"

echo "==> [1/4] Building Mach Engine CLI (CGO_ENABLED=0, linux/${GOARCH})..."
(
  cd "${ROOT_DIR}"
  GOOS=linux GOARCH="${GOARCH}" CGO_ENABLED=0 \
    go build -trimpath -ldflags="-s -w" -o "${DEB_ROOT}/usr/bin/mach-cli" ./cmd/mach-cli
)
chmod 0755 "${DEB_ROOT}/usr/bin/mach-cli"

echo "==> [2/4] Building Flutter Linux Desktop AOT release bundle..."
(
  cd "${ROOT_DIR}/apps/mach_desktop"
  "$FLUTTER" build linux --release
)

BUNDLE_DIR="${ROOT_DIR}/apps/mach_desktop/build/linux/${FLUTTER_BUNDLE_ARCH}/release/bundle"
if [[ ! -x "${BUNDLE_DIR}/mach_desktop" ]]; then
  echo "build-deb: expected Flutter bundle at ${BUNDLE_DIR}/mach_desktop" >&2
  exit 1
fi

echo "==> [3/4] Staging .deb filesystem tree..."
cp -a "${BUNDLE_DIR}/." "${DEB_ROOT}/opt/mach-ide/desktop/"
chmod 0755 "${DEB_ROOT}/opt/mach-ide/desktop/mach_desktop"

# Install system launcher (/usr/bin/mach-desktop) and short alias (/usr/bin/mach)
sed -e "s/{{VERSION}}/${VERSION}/g" \
  "${ROOT_DIR}/packaging/linux/mach-desktop.tmpl" > "${DEB_ROOT}/usr/bin/mach-desktop"
chmod 0755 "${DEB_ROOT}/usr/bin/mach-desktop"
ln -sf "mach-desktop" "${DEB_ROOT}/usr/bin/mach"

# Desktop entry, 256px PNG app icon, AppStream metainfo, and docs
install -Dm0644 "${ROOT_DIR}/packaging/linux/mach.desktop" \
  "${DEB_ROOT}/usr/share/applications/dev.mach.IDE.desktop"
install -Dm0644 "${ROOT_DIR}/packaging/linux/dev.mach.IDE.png" \
  "${DEB_ROOT}/usr/share/icons/hicolor/256x256/apps/dev.mach.IDE.png"
install -Dm0644 "${ROOT_DIR}/packaging/linux/dev.mach.IDE.metainfo.xml" \
  "${DEB_ROOT}/usr/share/metainfo/dev.mach.IDE.metainfo.xml"
if [[ -f "${ROOT_DIR}/LICENSE" ]]; then
  install -Dm0644 "${ROOT_DIR}/LICENSE" "${DEB_ROOT}/usr/share/doc/mach-ide/copyright"
fi

# Maintainer scripts
install -Dm0755 "${ROOT_DIR}/packaging/linux/deb-postinst" "${DEB_ROOT}/DEBIAN/postinst"
install -Dm0755 "${ROOT_DIR}/packaging/linux/deb-postrm" "${DEB_ROOT}/DEBIAN/postrm"

# Compute Installed-Size (KiB) and render DEBIAN/control
INSTALLED_SIZE="$(du -sk "${DEB_ROOT}" | awk '{print $1}')"
sed \
  -e "s/{{VERSION}}/${VERSION}/g" \
  -e "s/{{ARCH}}/${DEB_ARCH}/g" \
  -e "s/{{INSTALLED_SIZE}}/${INSTALLED_SIZE}/g" \
  "${ROOT_DIR}/packaging/linux/deb-control.tmpl" > "${DEB_ROOT}/DEBIAN/control"
chmod 0644 "${DEB_ROOT}/DEBIAN/control"
find "${DEB_ROOT}" -type d -exec chmod 0755 {} +

DEB_PATH="${OUT_DIR}/mach-ide_${VERSION}_${DEB_ARCH}.deb"
echo "==> [4/4] Packing ${DEB_PATH}..."
dpkg-deb --root-owner-group --build "${DEB_ROOT}" "${DEB_PATH}"

echo ""
echo "==> Package metadata:"
dpkg-deb --info "${DEB_PATH}"
echo ""
echo "==> Built: ${DEB_PATH}"
echo "Install with:"
echo "  sudo apt install \"${DEB_PATH}\""
