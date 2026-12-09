#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
set -euo pipefail

# Installs the pinned gremlins (github.com/go-gremlins/gremlins, sha256-verified release binary)
# into ~/.cache/pig-gremlins/<version>/bin/gremlins (or $PIG_GREMLINS_CACHE) and prints the binary path.
# Keeping gremlins out of root go.mod avoids pulling its dependencies into the root module graph
# and preserves module-size / TestReleaseBinaryLinksOnlyAllowedPackages.
version=0.7.0
sha256_linux_amd64=fea655ddc0719109637698dae8bdca4b7d286e6d3975d7db8666fac2a2664686
sha256_linux_arm64=4aa8b314bee05faba5eabd237d4f2989e3da168a4f1d21f479b01c9fea7df169
sha256_darwin_amd64=ef057b4e62c05ce3c3deebb9568506de18d5139057f6732ed749613110f9a8c6
sha256_darwin_arm64=38b70286ad1c6aa7eaeac71c3c874f989bced701bc5258b2ee5a9e8779e43a5a

if [ "${1:-}" = --print-version ]; then
  echo "$version"
  exit 0
fi
if [ "$#" -ne 0 ]; then
  echo "usage: automation/ci/install-gremlins.sh [--print-version]" >&2
  exit 2
fi

if [ "${PIG_CI_PREBAKED:-}" = "1" ] && prebaked="$(command -v gremlins 2>/dev/null || true)" && [ -n "$prebaked" ] && [ -x "$prebaked" ]; then
  echo "$prebaked"
  exit 0
fi

case "$(uname -s)/$(uname -m)" in
  Linux/x86_64)   os=linux;  arch=amd64; expected=$sha256_linux_amd64 ;;
  Linux/aarch64 | Linux/arm64) os=linux;  arch=arm64; expected=$sha256_linux_arm64 ;;
  Darwin/x86_64)  os=darwin; arch=amd64; expected=$sha256_darwin_amd64 ;;
  Darwin/arm64)   os=darwin; arch=arm64; expected=$sha256_darwin_arm64 ;;
  *)
    echo "install-gremlins.sh: no pinned gremlins $version binary for $(uname -s)/$(uname -m)" >&2
    exit 1
    ;;
esac

cache_root="${PIG_GREMLINS_CACHE:-$HOME/.cache/pig-gremlins}"
bin_dir="$cache_root/$version/bin"
bin_path="$bin_dir/gremlins"
if [ -x "$bin_path" ]; then
  echo "$bin_path"
  exit 0
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
archive="gremlins_${version}_${os}_${arch}.tar.gz"
"$(dirname "${BASH_SOURCE[0]}")/fetch-pinned.sh" "$expected" "$work/$archive" \
  "https://github.com/go-gremlins/gremlins/releases/download/v${version}/${archive}" \
  || { echo "install-gremlins.sh: $archive has no source with sha256 $expected (pinned)" >&2; exit 1; }
tar -xzf "$work/$archive" -C "$work" gremlins
mkdir -p "$bin_dir"
install -m 0755 "$work/gremlins" "$bin_path"
echo "$bin_path"
