#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Prints the CI plan for one event as GITHUB_OUTPUT lines, from automation/ci/ci-tiers.txt:
#
#   full=true|false          the full run (every row), or the light pull-request run (the pr rows)
#   full-required=true|false the run's CI result passes only when the full run ran (label mode, pull request)
#   linux, windows, macos=   JSON matrix include lists of {"shard": ...} (linux rows add "target": the make target)
#   run-<job>=true|false     whether each single (non-matrix) job runs
#
# Every event but a pull request is the full run. A pull request is the full run when MODE is empty, and otherwise the light
# run unless FULL_REQUESTED is "true" (the pull request carries the ci:full label, or it was just marked ready for review):
#
#   MODE empty   no light run: every pull request runs the full set.
#   MODE queue   the merge queue runs the full set on merge_group, so the light run's CI result may pass.
#   MODE label   there is no merge queue: a light run's CI result fails (full-required=true), so only a full run on the
#                pull request's head can satisfy the required check.
#
# PORTMAP_REQUESTED (optional env var, default "false" on pull_request): portmap-1..12 mutation-replay shards run on
# schedule/release/** (and merge_group/workflow_dispatch/push), never on ordinary pull_request runs (even ci:full);
# PRs run fast static `portmapcheck -static` in Bookkeeping plus diff-scoped `gremlins unleash --diff`.
# PR_SWEEP_FULL=true (release/** PRs) restores portmap-1..12, test-conformance-1..4, and durable-* unconditionally.
# CONFORMANCE_REQUESTED (default "true" fail-closed) gates test-conformance-1..4 on non-release pull_request runs.
# DURABLE_REQUESTED (default "true" fail-closed) gates durable-cf-host and durable-contract on non-release pull_request runs.
#
# PR_DRAFT (optional env var, default "false"): when "true" on a pull_request event, the PR stays on the light plan and
# never launches the full matrix (even when MODE is empty or FULL_REQUESTED is "true"). Non-PR events ignore PR_DRAFT.
#
# PR_SWEEP_FULL (optional env var, default "false"): on a pull_request full run (not release/* branches, merge_group, push,
# schedule, or workflow_dispatch), Windows and macOS keep only the OS-specific native shards plus a single SDK smoke pass
# (windows: native-1..4 + sdk-smoke; macos: native + sdk-smoke) instead of sweeping every OS-independent shard. Set
# PR_SWEEP_FULL=true (e.g. for release/* PRs) to run the full Windows/macOS sweep on a pull_request.

# Usage: ci-plan.sh <event> <mode> <full-requested> [tiers-file]
set -euo pipefail

event=${1:?event}
mode=${2-}
requested=${3-}
table=${4:-$(dirname "$0")/ci-tiers.txt}
portmap_requested=${PORTMAP_REQUESTED:-true}
conformance_requested=${CONFORMANCE_REQUESTED:-true}
durable_requested=${DURABLE_REQUESTED:-true}
pr_draft=${PR_DRAFT:-false}
pr_sweep_full=${PR_SWEEP_FULL:-false}

case "$mode" in
  "" | queue | label) ;;
  *)
    echo "PIG_PR_CI_LIGHT is \"$mode\", want empty, queue or label" >&2
    exit 1
    ;;
esac

case "$portmap_requested" in
  true | false) ;;
  *)
    echo "PORTMAP_REQUESTED is \"$portmap_requested\", want true or false" >&2
    exit 1
    ;;
esac

case "$conformance_requested" in
  true | false) ;;
  *)
    echo "CONFORMANCE_REQUESTED is \"$conformance_requested\", want true or false" >&2
    exit 1
    ;;
esac

case "$durable_requested" in
  true | false) ;;
  *)
    echo "DURABLE_REQUESTED is \"$durable_requested\", want true or false" >&2
    exit 1
    ;;
esac

case "$pr_draft" in
  "" | false) pr_draft=false ;;
  true) ;;
  *)
    echo "PR_DRAFT is \"$pr_draft\", want true or false" >&2
    exit 1
    ;;
esac

case "$pr_sweep_full" in
  "" | false) pr_sweep_full=false ;;
  true) ;;
  *)
    echo "PR_SWEEP_FULL is \"$pr_sweep_full\", want true or false" >&2
    exit 1
    ;;
esac


full=true
required=false
if [ "$event" = pull_request ]; then
  if [ "$pr_draft" = true ]; then
    full=false
    [ "$mode" = label ] && required=true
  elif [ -n "$mode" ]; then
    [ "$requested" = true ] || full=false
    [ "$mode" = label ] && required=true
  fi
fi

# portmap-1..12 run on schedule, release/** (PR_SWEEP_FULL=true), merge_group, workflow_dispatch, push;
# omitted on non-release pull_request runs (PRs run fast static portmapcheck in bookkeeping + gremlins --diff).
include_portmap=true
if [ "$event" = pull_request ] && [ "$pr_sweep_full" != true ]; then
  include_portmap=false
fi

# Path-gate test-conformance-1..4 and durable-* on non-release pull_request runs.
include_conformance=true
if [ "$event" = pull_request ] && [ "$pr_sweep_full" != true ] && [ "$conformance_requested" = false ]; then
  include_conformance=false
fi

include_durable=true
if [ "$event" = pull_request ] && [ "$pr_sweep_full" != true ] && [ "$durable_requested" = false ]; then
  include_durable=false
fi

pr_os_trim=false
if [ "$event" = pull_request ] && [ "$full" = true ] && [ "$pr_sweep_full" != true ]; then
  pr_os_trim=true
fi

echo "full=$full"
echo "full-required=$required"
awk -F'|' -v full="$full" -v include_portmap="$include_portmap" -v include_conformance="$include_conformance" -v include_durable="$include_durable" -v pr_os_trim="$pr_os_trim" '
  function trim(s) { gsub(/^[ \t]+|[ \t]+$/, "", s); return s }
  /^[ \t]*(#|$)/ { next }
  {
    job = trim($1); shard = trim($2); tier = trim($3); light_target = trim($4)
    if (job !~ /^(linux|windows|macos|single)$/ || shard == "" || tier !~ /^(pr|queue)$/ || NF < 3 || NF > 4) {
      printf "ci-tiers.txt line %d: want \"job | shard | pr|queue [| make target]\", got: %s\n", NR, $0 > "/dev/stderr"; bad = 1; next
    }
    if (light_target != "" && job != "linux") {
      printf "ci-tiers.txt line %d: only a linux row has a light-run make target\n", NR > "/dev/stderr"; bad = 1; next
    }
    if (shard ~ /["\\]/) { printf "ci-tiers.txt line %d: shard has a quote or backslash\n", NR > "/dev/stderr"; bad = 1; next }
    if (seen[job SUBSEP shard]++) { printf "ci-tiers.txt line %d: duplicate row %s | %s\n", NR, job, shard > "/dev/stderr"; bad = 1; next }
    runs = (full == "true" || tier == "pr") ? 1 : 0
    if (job == "linux" && shard ~ /^portmap-/ && include_portmap == "false") runs = 0
    if (job == "linux" && shard ~ /^test-conformance-/ && include_conformance == "false") runs = 0
    if (job == "single" && shard ~ /^durable-/ && include_durable == "false") runs = 0
    if (pr_os_trim == "true" && job == "windows" && shard !~ /^native-/) runs = 0
    if (pr_os_trim == "true" && job == "macos" && shard != "native") runs = 0
    if (job == "single") { single[shard] = runs; singles[++nsingle] = shard; next }
    if (!runs) next
    if (job == "linux") {
      target = (full == "false" && light_target != "") ? light_target : "ci-" shard
      entry = "{\"shard\":\"" shard "\",\"target\":\"" target "\"}"
    } else {
      entry = "{\"shard\":\"" shard "\"}"
    }
    if (job in list) list[job] = list[job] ","
    list[job] = list[job] entry
  }
  END {
    if (bad) exit 1
    if (pr_os_trim == "true") {
      if ("windows" in list) list["windows"] = list["windows"] ",{\"shard\":\"sdk-smoke\"}"
      if ("macos" in list) list["macos"] = list["macos"] ",{\"shard\":\"sdk-smoke\"}"
    }
    n = split("linux windows macos", jobs, " ")
    for (i = 1; i <= n; i++) {
      # Linux always runs: it is the one runner of the light run. Windows and macOS rows are all queue rows, so the light run has none.
      if (!(jobs[i] in list) && (jobs[i] == "linux" || full == "true")) { printf "ci-tiers.txt: no %s row runs in this plan\n", jobs[i] > "/dev/stderr"; exit 1 }
      printf "%s=[%s]\n", jobs[i], list[jobs[i]]
    }
    for (i = 1; i <= nsingle; i++) printf "run-%s=%s\n", singles[i], (single[singles[i]] == 1 ? "true" : "false")
  }
' "$table"
