#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
# Adapted from PiG's automation/release/android-binary.sh (Copyright Michael Kinsy).
set -euo pipefail
export LC_ALL=C

die() {
  echo "android-binary: $*" >&2
  exit 1
}

# Use the same cgo configuration for the build and its dependency notices.
ndk_go() {
  local ndk=${ANDROID_NDK_LATEST_HOME:-${ANDROID_NDK_HOME:-}} api=${PIG_ROAM_ANDROID_API:-${PIGGY_ANDROID_API:-24}}
  local cc="$ndk/toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android${api}-clang"
  [[ -n "$ndk" ]] || die 'set ANDROID_NDK_LATEST_HOME or ANDROID_NDK_HOME'
  [[ -x "$cc" ]] || die "missing NDK compiler: $cc"
  echo "android-binary: $(grep '^Pkg.Revision' "$ndk/source.properties"), API $api" >&2
  CGO_ENABLED=1 GOOS=android GOARCH=arm64 CC="$cc" go "$@"
}

# Termux requires a PIE executable linked against Android's bionic libc.
check() {
  local binary=$1 header program dynamic needed library
  header=$(readelf -h "$binary")
  grep -Eq 'Machine: +AArch64' <<<"$header" || die "$binary is not AArch64"
  grep -Eq 'Type: +DYN' <<<"$header" || die "$binary is not position independent"
  program=$(readelf -lW "$binary")
  grep -Fq 'Requesting program interpreter: /system/bin/linker64]' <<<"$program" ||
    die "$binary does not request /system/bin/linker64"
  dynamic=$(readelf -dW "$binary")
  needed=$(sed -n 's/.*(NEEDED).*Shared library: \[\(.*\)\]/\1/p' <<<"$dynamic")
  grep -Fxq 'libc.so' <<<"$needed" || die "$binary does not link bionic libc"
  while IFS= read -r library; do
    case "$library" in
      libc.so|libdl.so|libm.so|liblog.so) ;;
      *) die "$binary requires unsupported library: $library" ;;
    esac
  done <<<"$needed"
  echo "android-binary: $binary passed Termux ELF checks"
}

case "${1:-}" in
  build|list) ndk_go "$@" ;;
  check) [[ $# == 2 ]] || die "usage: $0 check BINARY"; check "$2" ;;
  *) die "usage: $0 build|list [go arguments...] | check BINARY" ;;
esac
