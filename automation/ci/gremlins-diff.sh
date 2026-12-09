#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
set -euo pipefail

# Runs diff-scoped Go mutation testing with pinned gremlins on Go packages
# modified relative to BASE_SHA (default: origin/main).
# Usage: automation/ci/gremlins-diff.sh [base-sha] [packages...]
# If no packages are passed as positional args, derives changed Go packages from
# `git diff --name-only <base>...HEAD`.
base=${1:-${GREMLINS_BASE:-origin/main}}
if [ "$#" -gt 0 ]; then
  shift
fi

gremlins_bin="${PIG_GREMLINS:-$(automation/ci/install-gremlins.sh)}"

pkgs=()
if [ "$#" -gt 0 ]; then
  pkgs=("$@")
else
  # Collect unique root-module Go packages with non-test .go changes.
  while IFS= read -r file; do
    case "$file" in
      *.go)
        case "$file" in
          *_test.go) continue ;;
          extensions/sdk/* | test/extension-conformance/testdata/* | automation/ci/gocacheprog/* | automation/ci/hermeticcheck/*) continue ;;
        esac
        dir=$(dirname "$file")
        [ "$dir" = "." ] && pkg="./" || pkg="./$dir"
        pkgs+=("$pkg")
        ;;
    esac
  done < <(git diff --name-only --diff-filter=AM "$base...HEAD")
fi

if [ "${#pkgs[@]}" -eq 0 ]; then
  echo "gremlins-diff: no changed non-test Go packages relative to $base; skipping"
  exit 0
fi

# Deduplicate and filter to packages that actually exist in the current tree.
mapfile -t uniq_pkgs < <(printf '%s\n' "${pkgs[@]}" | sort -u)
valid_pkgs=()
for p in "${uniq_pkgs[@]}"; do
  dir="${p#./}"
  if [ -d "${dir:-.}" ]; then
    valid_pkgs+=("$p")
  fi
done

if [ "${#valid_pkgs[@]}" -eq 0 ]; then
  echo "gremlins-diff: no existing changed Go packages relative to $base; skipping"
  exit 0
fi

workers="${GREMLINS_WORKERS:-4}"
echo "gremlins-diff: running gremlins unleash --diff $base on ${#valid_pkgs[@]} package(s): ${valid_pkgs[*]}"
for pkg in "${valid_pkgs[@]}"; do
  echo "=== gremlins: $pkg ==="
  "$gremlins_bin" unleash --diff "$base" --workers "$workers" "$pkg"
done
