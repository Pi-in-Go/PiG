#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
set -euo pipefail

VERSION="1.4.2"
SHA256="36368faef7527875d5ffa52e53cd48021741f2a83eb6208a8dd64068d422a913"
ARCHIVE="${RUNNER_TEMP:-/tmp}/bun-linux-x64.zip"
DEST="${RUNNER_TEMP:-/tmp}/bun-bin"

curl -fsSL --retry 5 --retry-delay 3 --retry-all-errors "https://github.com/oven-sh/bun/releases/download/bun-v${VERSION}/bun-linux-x64.zip" -o "${ARCHIVE}"
echo "${SHA256}  ${ARCHIVE}" | sha256sum -c -
rm -rf "${DEST}"
mkdir -p "${DEST}"
unzip -q -o "${ARCHIVE}" -d "${DEST}"
mv "${DEST}/bun-linux-x64/bun" "${DEST}/bun"
chmod +x "${DEST}/bun"
if [ -n "${GITHUB_PATH:-}" ]; then
  echo "${DEST}" >> "${GITHUB_PATH}"
fi
"${DEST}/bun" --version
