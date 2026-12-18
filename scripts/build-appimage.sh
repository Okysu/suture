#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-0.1.0}"
OUT_DIR="${2:-dist}"
APPDIR="${OUT_DIR}/Suture.AppDir"

mkdir -p "${OUT_DIR}"
rm -rf "${APPDIR}"
mkdir -p "${APPDIR}/usr/bin" "${APPDIR}/usr/share/applications" "${APPDIR}/usr/share/icons/hicolor/256x256/apps"

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
  -trimpath \
  -ldflags="-s -w -X github.com/okysu/suture/internal/version.Version=v${VERSION}" \
  -o "${APPDIR}/usr/bin/suture" .

cp assets/icon.png "${APPDIR}/suture.png"
cp assets/icon.png "${APPDIR}/usr/share/icons/hicolor/256x256/apps/suture.png"

cat > "${APPDIR}/suture.desktop" <<'DESKTOP'
[Desktop Entry]
Type=Application
Name=Suture
Comment=Symmetric P2P KVM, Lazy Clipboard & SuperHub
Exec=suture
Icon=suture
Categories=Utility;Network;
Terminal=false
DESKTOP
cp "${APPDIR}/suture.desktop" "${APPDIR}/usr/share/applications/suture.desktop"

cat > "${APPDIR}/AppRun" <<'APPRUN'
#!/usr/bin/env sh
HERE="$(dirname "$(readlink -f "${0}")")"
exec "${HERE}/usr/bin/suture" "$@"
APPRUN
chmod +x "${APPDIR}/AppRun"

TOOL="${OUT_DIR}/appimagetool-x86_64.AppImage"
if ! command -v appimagetool >/dev/null 2>&1; then
  if [ ! -x "${TOOL}" ]; then
    curl -fSL -o "${TOOL}" "https://github.com/AppImage/appimagetool/releases/download/continuous/appimagetool-x86_64.AppImage"
    chmod +x "${TOOL}"
  fi
  APPIMAGETOOL="${TOOL}"
else
  APPIMAGETOOL="$(command -v appimagetool)"
fi

ARCH=x86_64 APPIMAGE_EXTRACT_AND_RUN=1 "${APPIMAGETOOL}" "${APPDIR}" "${OUT_DIR}/suture-${VERSION}-linux-amd64.AppImage"
rm -rf "${APPDIR}" "${TOOL}"
ls -lh "${OUT_DIR}/suture-${VERSION}-linux-amd64.AppImage"
