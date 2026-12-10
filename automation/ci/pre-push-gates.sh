#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Run the full local pre-push verification gate set in parallel with isolated
# per-gate TMPDIR/PIG_TMP directories and per-gate logs under tmp/pre-push-gates/.
set -euo pipefail

root=$(git rev-parse --show-toplevel)
cd "$root"

log_dir="${PIG_PRE_PUSH_LOG_DIR:-tmp/pre-push-gates}"
mkdir -p "$log_dir"

tmp_root=$(mktemp -d "${TMPDIR:-/tmp}/pig-pre-push-gates.XXXXXX")
declare -a child_pids=()

cleanup() {
  local pid
  for pid in "${child_pids[@]:-}"; do
    if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
    fi
  done
  wait 2>/dev/null || true
  rm -rf "$tmp_root"
}
trap cleanup EXIT INT TERM

resolve_tinygo() {
  if [ -n "${TINYGO:-}" ] && [ -x "${TINYGO}" ]; then
    export TINYGO
    return 0
  fi
  local found=""
  if found=$(command -v tinygo 2>/dev/null) && [ -n "$found" ]; then
    export TINYGO="$found"
    return 0
  fi
  local cache="${DCORE_TINYGO_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/pig-dev/tinygo}"
  local candidate
  for candidate in "$cache"/tinygo*/bin/tinygo "$cache"/bin/tinygo /opt/pig-ci/tinygo/bin/tinygo /usr/local/bin/tinygo; do
    if [ -x "$candidate" ]; then
      export TINYGO="$candidate"
      return 0
    fi
  done
  return 0
}

resolve_tinygo

declare -a gates=(
  "perf-lint"
  "modulesize-test"
  "module-size"
  "examples-check"
  "durable-core-budget"
  "ci-durable-contract-test"
  "release-binary-size"
  "bug-ledger-check"
  "coverage-drift"
  "interface-go-drift"
  "interface-gaps"
  "alloc-baseline-changed"
  "go-fix-clean"
)

run_gate_cmd() {
  local gate=$1
  case "$gate" in
    perf-lint)                make -s perf-lint ;;
    modulesize-test)          go test -count=1 ./automation/release/modulesize ;;
    module-size)              make -s module-size ;;
    examples-check)           make -s examples-check ;;
    durable-core-budget)      make -s durable-core-budget ;;
    ci-durable-contract-test) make -s ci-durable-contract-test ;;
    release-binary-size)      go test -count=1 -run TestReleaseBinarySizeGate ./test/perfgate ;;
    bug-ledger-check)         make -s bug-ledger-check ;;
    coverage-drift)           make -s coverage-drift ;;
    interface-go-drift)       make -s interface-go-drift ;;
    interface-gaps)           make -s interface-gaps ;;
    alloc-baseline-changed)   make -s alloc-baseline-changed ;;
    go-fix-clean)             make -s go-fix-clean ;;
    *)
      echo "pre-push-gates: unknown gate: $gate" >&2
      return 2
      ;;
  esac
}

declare -A gate_pid=()
declare -A gate_status=()
declare -A gate_elapsed=()

wall_start=$(date +%s)

for gate in "${gates[@]}"; do
  log_file="$log_dir/$gate.log"
  if [ "$gate" = "examples-check" ] && ! command -v "${PIG_SBCL:-sbcl}" >/dev/null 2>&1; then
    printf 'WARN: skipping examples-check because %s is not installed on PATH\n' "${PIG_SBCL:-sbcl}" | tee "$log_file" >&2
    gate_status["$gate"]="WARN"
    gate_elapsed["$gate"]=0
    continue
  fi

  gate_tmp="$tmp_root/$gate"
  mkdir -p "$gate_tmp"
  meta_file="$tmp_root/$gate.meta"

  (
    set +e
    start_s=$(date +%s)
    TMPDIR="$gate_tmp" PIG_TMP="$gate_tmp" run_gate_cmd "$gate" >"$log_file" 2>&1
    rc=$?
    end_s=$(date +%s)
    elapsed=$((end_s - start_s))
    printf '%d %d\n' "$rc" "$elapsed" >"$meta_file"
    exit "$rc"
  ) &
  pid=$!
  gate_pid["$gate"]=$pid
  child_pids+=("$pid")
done

failed=0
for gate in "${gates[@]}"; do
  if [ "${gate_status[$gate]:-}" = "WARN" ]; then
    continue
  fi
  pid="${gate_pid[$gate]}"
  rc=0
  wait "$pid" || rc=$?
  elapsed=0
  meta_file="$tmp_root/$gate.meta"
  if [ -f "$meta_file" ]; then
    read -r _rc elapsed <"$meta_file" || true
  fi
  gate_elapsed["$gate"]="$elapsed"
  if [ "$rc" -eq 0 ]; then
    gate_status["$gate"]="PASS"
  else
    gate_status["$gate"]="FAIL($rc)"
    failed=$((failed + 1))
  fi
done

wall_end=$(date +%s)
wall_elapsed=$((wall_end - wall_start))
sum_elapsed=0

printf '\n%-26s %-10s %8s  %s\n' "GATE" "STATUS" "TIME" "LOG"
printf '%-26s %-10s %8s  %s\n' "--------------------------" "----------" "--------" "----------------------------------------"
for gate in "${gates[@]}"; do
  status="${gate_status[$gate]}"
  elapsed="${gate_elapsed[$gate]}"
  sum_elapsed=$((sum_elapsed + elapsed))
  printf '%-26s %-10s %7ds  %s\n' "$gate" "$status" "$elapsed" "$log_dir/$gate.log"
done
printf '\nTiming: wall=%ds  sum=%ds\n' "$wall_elapsed" "$sum_elapsed"

if [ "$failed" -gt 0 ]; then
  printf 'pre-push-gates: %d gate(s) failed; inspect logs under %s/\n' "$failed" "$log_dir" >&2
  exit 1
fi
