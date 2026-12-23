#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ANDROID_DIR="${ROOT_DIR}/taiji-android"
KEYSTORE_DIR="${ANDROID_DIR}/.keystore"
KEYSTORE_FILE="${TAIJI_KEYSTORE_FILE:-${KEYSTORE_DIR}/taiji-release.keystore}"
DIST_DIR="${ANDROID_DIR}/dist"
OUT_APK="${DIST_DIR}/taiji.apk"
IMAGE_NAME="${TAIJI_ANDROID_IMAGE:-taiji-android-builder:sdk35}"

mkdir -p "${KEYSTORE_DIR}" "${DIST_DIR}"

detect_runtime() {
  if [ -n "${CONTAINER_RUNTIME:-}" ]; then
    echo "${CONTAINER_RUNTIME}"
    return
  fi
  if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
    echo "docker"
    return
  fi
  if command -v podman >/dev/null 2>&1; then
    echo "podman"
    return
  fi
  echo ""
}

ensure_keystore_cmd='
  if [ ! -f /workspace/taiji-android/.keystore/taiji-release.keystore ]; then
    echo "==> Generating persistent Taiji Android release keystore..."
    keytool -genkeypair -v \
      -keystore /workspace/taiji-android/.keystore/taiji-release.keystore \
      -alias "${TAIJI_KEY_ALIAS:-taiji}" \
      -keyalg RSA -keysize 2048 -validity 10000 \
      -storepass "${TAIJI_KEYSTORE_PASSWORD:-taiji-local-keystore}" \
      -keypass "${TAIJI_KEY_PASSWORD:-taiji-local-keystore}" \
      -dname "CN=Taiji Local, OU=Mobile, O=Coditary, L=Local, ST=Local, C=DE"
  fi
'

if [ "${TAIJI_ANDROID_USE_LOCAL:-0}" = "1" ] && [ -n "${ANDROID_HOME:-}" ]; then
  echo "==> Building Taiji Android APK with local ANDROID_HOME=${ANDROID_HOME}"
  if [ ! -f "${KEYSTORE_FILE}" ]; then
    keytool -genkeypair -v \
      -keystore "${KEYSTORE_FILE}" \
      -alias "${TAIJI_KEY_ALIAS:-taiji}" \
      -keyalg RSA -keysize 2048 -validity 10000 \
      -storepass "${TAIJI_KEYSTORE_PASSWORD:-taiji-local-keystore}" \
      -keypass "${TAIJI_KEY_PASSWORD:-taiji-local-keystore}" \
      -dname "CN=Taiji Local, OU=Mobile, O=Coditary, L=Local, ST=Local, C=DE"
  fi
  cd "${ANDROID_DIR}"
  gradle testReleaseUnitTest assembleRelease
  cp "${ANDROID_DIR}/app/build/outputs/apk/release/app-release.apk" "${OUT_APK}"
  if command -v apksigner >/dev/null 2>&1; then
    apksigner verify --verbose "${OUT_APK}"
  fi
else
  RUNTIME="$(detect_runtime)"
  if [ -z "${RUNTIME}" ]; then
    echo "ERROR: Neither working docker/podman nor local ANDROID_HOME found." >&2
    exit 1
  fi

  echo "==> Using container runtime: ${RUNTIME}"
  if ! "${RUNTIME}" image inspect "${IMAGE_NAME}" >/dev/null 2>&1; then
    echo "==> Building Android SDK container image (${IMAGE_NAME}) — first run downloads SDK 35 + Gradle..."
    "${RUNTIME}" build -t "${IMAGE_NAME}" -f "${ROOT_DIR}/docker/android-build/Dockerfile" "${ROOT_DIR}/docker/android-build"
  fi

  echo "==> Running Android unit tests + release APK build inside ${IMAGE_NAME}..."
  "${RUNTIME}" run --rm \
    -v "${ROOT_DIR}:/workspace:Z" \
    -v "taiji-android-gradle-cache:/root/.gradle" \
    -e "TAIJI_KEYSTORE_PASSWORD=${TAIJI_KEYSTORE_PASSWORD:-taiji-local-keystore}" \
    -e "TAIJI_KEY_ALIAS=${TAIJI_KEY_ALIAS:-taiji}" \
    -e "TAIJI_KEY_PASSWORD=${TAIJI_KEY_PASSWORD:-taiji-local-keystore}" \
    "${IMAGE_NAME}" \
    bash -ceu "
      ${ensure_keystore_cmd}
      cd /workspace/taiji-android
      gradle --no-daemon testReleaseUnitTest assembleRelease
      cp /workspace/taiji-android/app/build/outputs/apk/release/app-release.apk /workspace/taiji-android/dist/taiji.apk
      apksigner verify --verbose /workspace/taiji-android/dist/taiji.apk
    "
fi

echo ""
echo "==> Built signed Android APK: ${OUT_APK}"
if [ -d "${XDG_DATA_HOME:-${HOME}/.local/share}" ]; then
  STATE_DIR="${XDG_DATA_HOME:-${HOME}/.local/share}/taiji"
  mkdir -p "${STATE_DIR}" 2>/dev/null || true
  cp "${OUT_APK}" "${STATE_DIR}/taiji.apk" 2>/dev/null && echo "==> Installed copy to ${STATE_DIR}/taiji.apk" || true
fi
