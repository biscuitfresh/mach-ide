#!/usr/bin/env bash
set -euo pipefail

# Mach Cross-OS Release Packager (M12)
# Cross-compiles pure-Go (CGO_ENABLED=0) mach-cli for Linux, macOS, and Windows,
# stages Linux .deb/desktop metadata, writes SHA256SUMS.txt, and optionally runs
# an operator-configured signing command via MACH_SIGN_CMD.

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${1:-0.2.0-beta.1}"
OUT_DIR="${ROOT_DIR}/dist/${VERSION}"

mkdir -p "${OUT_DIR}"
cd "${ROOT_DIR}"

TARGETS=(
  "linux amd64 mach-cli"
  "linux arm64 mach-cli"
  "darwin arm64 mach-cli"
  "darwin amd64 mach-cli"
  "windows amd64 mach-cli.exe"
)

echo "==> Building Mach Engine CLI (${VERSION}, CGO_ENABLED=0) for ${#TARGETS[@]} targets..."
for spec in "${TARGETS[@]}"; do
  read -r goos goarch bin_name <<< "${spec}"
  stage_dir="${OUT_DIR}/mach-${VERSION}-${goos}-${goarch}"
  mkdir -p "${stage_dir}/bin"
  GOOS="${goos}" GOARCH="${goarch}" CGO_ENABLED=0 \
    go build -trimpath -ldflags="-s -w" -o "${stage_dir}/bin/${bin_name}" ./cmd/mach-cli
  cp "${ROOT_DIR}/LICENSE" "${ROOT_DIR}/README.md" "${stage_dir}/" 2>/dev/null || true
  if [[ "${goos}" == "linux" ]]; then
    install -Dm644 "${ROOT_DIR}/packaging/linux/mach.desktop" "${stage_dir}/share/applications/mach.desktop"
    install -Dm644 "${ROOT_DIR}/packaging/linux/dev.mach.IDE.metainfo.xml" "${stage_dir}/share/metainfo/dev.mach.IDE.metainfo.xml"
  elif [[ "${goos}" == "darwin" ]]; then
    sed "s/{{VERSION}}/${VERSION}/g" "${ROOT_DIR}/packaging/macos/Info.plist.tmpl" > "${stage_dir}/Info.plist"
  elif [[ "${goos}" == "windows" ]]; then
    sed "s/{{VERSION}}/${VERSION%%-*}/g" "${ROOT_DIR}/packaging/windows/AppxManifest.xml.tmpl" > "${stage_dir}/AppxManifest.xml"
  fi
  tar -C "${OUT_DIR}" -czf "${OUT_DIR}/mach-${VERSION}-${goos}-${goarch}.tar.gz" "mach-${VERSION}-${goos}-${goarch}"
  echo "  -> ${OUT_DIR}/mach-${VERSION}-${goos}-${goarch}.tar.gz"
done

# Build Debian .deb package when dpkg-deb is installed on Linux.
if command -v dpkg-deb >/dev/null 2>&1; then
  deb_root="${OUT_DIR}/deb-amd64"
  mkdir -p "${deb_root}/DEBIAN" "${deb_root}/usr/bin" "${deb_root}/usr/share/applications" \
    "${deb_root}/usr/share/icons/hicolor/scalable/apps" "${deb_root}/usr/share/metainfo"
  cp "${OUT_DIR}/mach-${VERSION}-linux-amd64/bin/mach-cli" "${deb_root}/usr/bin/mach-cli"
  sed -e "s/{{VERSION}}/${VERSION}/g" \
    "${ROOT_DIR}/packaging/linux/mach-desktop.tmpl" > "${deb_root}/usr/bin/mach-desktop"
  chmod 0755 "${deb_root}/usr/bin/mach-desktop"
  ln -sf "mach-desktop" "${deb_root}/usr/bin/mach"
  install -Dm0644 "${ROOT_DIR}/packaging/linux/mach.desktop" "${deb_root}/usr/share/applications/dev.mach.IDE.desktop"
  install -Dm0644 "${ROOT_DIR}/packaging/linux/dev.mach.IDE.svg" "${deb_root}/usr/share/icons/hicolor/scalable/apps/dev.mach.IDE.svg"
  install -Dm0644 "${ROOT_DIR}/packaging/linux/dev.mach.IDE.metainfo.xml" "${deb_root}/usr/share/metainfo/dev.mach.IDE.metainfo.xml"
  install -Dm0755 "${ROOT_DIR}/packaging/linux/deb-postinst" "${deb_root}/DEBIAN/postinst"
  install -Dm0755 "${ROOT_DIR}/packaging/linux/deb-postrm" "${deb_root}/DEBIAN/postrm"
  installed_size="$(du -sk "${deb_root}" | awk '{print $1}')"
  sed -e "s/{{VERSION}}/${VERSION}/g" -e "s/{{ARCH}}/amd64/g" -e "s/{{INSTALLED_SIZE}}/${installed_size}/g" \
    "${ROOT_DIR}/packaging/linux/deb-control.tmpl" > "${deb_root}/DEBIAN/control"
  dpkg-deb --root-owner-group --build "${deb_root}" "${OUT_DIR}/mach-ide_${VERSION}_amd64.deb" >/dev/null
  echo "  -> ${OUT_DIR}/mach-ide_${VERSION}_amd64.deb"
fi

(cd "${OUT_DIR}" && sha256sum *.tar.gz *.deb 2>/dev/null || sha256sum *.tar.gz) > "${OUT_DIR}/SHA256SUMS.txt"
echo "==> Checksums written to ${OUT_DIR}/SHA256SUMS.txt"

if [[ -n "${MACH_SIGN_CMD:-}" ]]; then
  echo "==> Signing release checksums via MACH_SIGN_CMD..."
  ${MACH_SIGN_CMD} "${OUT_DIR}/SHA256SUMS.txt"
fi
