#!/usr/bin/env sh
# Tapis single-binary installer for macOS and Linux.
# Downloads the official GitHub Release archive, verifies SHA-256 against checksums.txt,
# and installs `tapis` into /usr/local/bin (or TAPIS_INSTALL_DIR).
set -eu

REPO="tapis-dev/tapis"
INSTALL_DIR="${TAPIS_INSTALL_DIR:-/usr/local/bin}"
VERSION="${TAPIS_VERSION:-latest}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$OS" in
  darwin|linux) ;;
  *) echo "Unsupported OS: $OS (build from source or download Windows zip from GitHub Releases)" >&2; exit 1 ;;
esac
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "Unsupported CPU architecture: $ARCH" >&2; exit 1 ;;
esac

if [ "$VERSION" = "latest" ]; then
  # Resolve latest tag via HTML redirect to avoid unauthenticated GitHub REST API rate limits (60 req/hr).
  LATEST_URL="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest" || true)"
  TAG="$(printf '%s' "$LATEST_URL" | sed -n 's#.*/releases/tag/\([^/?]*\).*#\1#p')"
  if [ -z "$TAG" ]; then
    echo "No published GitHub Release found yet. Build from source with: git clone https://github.com/${REPO}.git && cd tapis && make build" >&2
    exit 1
  fi
else
  TAG="$VERSION"
fi

ARCHIVE="tapis_${TAG}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Downloading Tapis ${TAG} (${OS}/${ARCH})..."
curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TMP_DIR}/${ARCHIVE}"
curl -fsSL "${BASE_URL}/checksums.txt" -o "${TMP_DIR}/checksums.txt"

EXPECTED="$(grep " ${ARCHIVE}\$" "${TMP_DIR}/checksums.txt" | awk '{print $1}')"
if [ -z "$EXPECTED" ]; then
  echo "Checksum entry for ${ARCHIVE} not found in checksums.txt" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
else
  echo "Neither sha256sum nor shasum found; cannot verify archive integrity." >&2
  exit 1
fi

if [ "$EXPECTED" != "$ACTUAL" ]; then
  echo "SHA-256 verification failed! expected=${EXPECTED} actual=${ACTUAL}" >&2
  exit 1
fi

tar -xzf "${TMP_DIR}/${ARCHIVE}" -C "${TMP_DIR}"
if [ -d "${INSTALL_DIR}" ] && [ -w "${INSTALL_DIR}" ]; then
  install -m 0755 "${TMP_DIR}/tapis" "${INSTALL_DIR}/tapis"
elif mkdir -p "${INSTALL_DIR}" 2>/dev/null && [ -w "${INSTALL_DIR}" ]; then
  install -m 0755 "${TMP_DIR}/tapis" "${INSTALL_DIR}/tapis"
else
  sudo mkdir -p "${INSTALL_DIR}"
  sudo install -m 0755 "${TMP_DIR}/tapis" "${INSTALL_DIR}/tapis"
fi

echo "Installed Tapis ${TAG} to ${INSTALL_DIR}/tapis"
"${INSTALL_DIR}/tapis" version
