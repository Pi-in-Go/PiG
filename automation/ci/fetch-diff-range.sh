#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Ensure BASE_SHA and HEAD_SHA (and their merge-base) are available in a shallow
# checkout without paying for a full fetch-depth: 0 clone on every run.
#
# Fail-closed: on pull_request / merge_group, missing SHAs or an unreachable
# merge-base after --unshallow exits non-zero so the job never reads as "no changes".
#
# Usage: fetch-diff-range.sh <event> <base-sha> <head-sha>
set -euo pipefail

event=${1:?event}
base=${2:-}
head=${3:-}

if [ "$event" != pull_request ] && [ "$event" != merge_group ]; then
  exit 0
fi

if [ -z "$base" ] || [ -z "$head" ]; then
  echo "fetch-diff-range: missing base ($base) or head ($head) SHA for $event" >&2
  exit 1
fi

if git merge-base "$base" "$head" >/dev/null 2>&1; then
  exit 0
fi

git_auth=()
if [ -n "${GH_TOKEN:-}" ]; then
  b64=$(printf 'x-access-token:%s' "$GH_TOKEN" | base64 | tr -d '\n')
  git_auth=(-c "http.https://github.com/.extraheader=AUTHORIZATION: basic $b64")
fi

# Fetch both tips shallowly first (no tags, blobless for speed; working tree already has HEAD blobs).
git "${git_auth[@]}" fetch --no-tags --filter=blob:none --depth=1 origin "$base" "$head"

for deepen in 16 64 128; do
  if git merge-base "$base" "$head" >/dev/null 2>&1; then
    exit 0
  fi
  git "${git_auth[@]}" fetch --no-tags --filter=blob:none --deepen="$deepen" origin "$base" "$head" || true
done

if ! git merge-base "$base" "$head" >/dev/null 2>&1; then
  # Deep branch: fall back to full blobless history so merge-base is guaranteed.
  git "${git_auth[@]}" fetch --no-tags --filter=blob:none --unshallow origin || git "${git_auth[@]}" fetch --no-tags --filter=blob:none origin "$base" "$head"
  if ! git merge-base "$base" "$head" >/dev/null 2>&1; then
    echo "fetch-diff-range: cannot reach merge-base between $base and $head even after --unshallow" >&2
    exit 1
  fi
fi
