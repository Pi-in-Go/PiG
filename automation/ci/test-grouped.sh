#!/usr/bin/env bash
set -euo pipefail

ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$ROOT"

FAST_PARALLEL=${TEST_FAST_PARALLEL:-12}
# Subprocess-heavy packages launch real extension processes and bind Unix
# sockets. With per-test isolated socket dirs (see integration_test.go and
# conformance_test.go), package-level parallelism of 2 is safe. Raise via
# TEST_SUBPROCESS_PARALLEL only after proving with -count=3 first.
SUBPROCESS_PARALLEL=${TEST_SUBPROCESS_PARALLEL:-2}
SERIAL_PARALLEL=${TEST_SERIAL_PARALLEL:-1}
STRESS_COUNT=${TEST_STRESS_COUNT:-3}
detect_cpus() {
  local cpus=4
  if command -v nproc >/dev/null 2>&1; then
    cpus=$(nproc 2>/dev/null || echo 4)
  elif command -v getconf >/dev/null 2>&1; then
    cpus=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 4)
  elif command -v sysctl >/dev/null 2>&1; then
    cpus=$(sysctl -n hw.ncpu 2>/dev/null || echo 4)
  fi
  [[ "$cpus" =~ ^[0-9]+$ && "$cpus" -ge 1 ]] || cpus=4
  echo "$cpus"
}
# Concurrent shard execution cap for run_sharded_pkg / run_cli_shards / run_sharded:
# defaults to min(nproc, FAST_PARALLEL) so a 4-CPU CI runner runs up to 4 shards
# concurrently (bounded by TEST_FAST_PARALLEL), while TEST_SHARD_PARALLEL overrides.
HOST_CPUS=$(detect_cpus)
if [[ -n "${TEST_SHARD_PARALLEL:-}" ]]; then
  SHARD_PARALLEL="$TEST_SHARD_PARALLEL"
elif (( HOST_CPUS <= 4 )); then
  # Cap <= 4-vCPU runners (GitHub free ubuntu-24.04) to at most 2 concurrent shard
  # processes so concurrent `go test -race` runs do not oversubscribe 4 vCPUs and
  # trigger Linux ETXTBSY or timeout flakes. High-core hosts keep min(HOST_CPUS, FAST_PARALLEL).
  SHARD_PARALLEL=$(( HOST_CPUS > 1 ? 2 : 1 ))
  if (( FAST_PARALLEL < SHARD_PARALLEL )); then
    SHARD_PARALLEL="$FAST_PARALLEL"
  fi
elif (( HOST_CPUS < FAST_PARALLEL )); then
  SHARD_PARALLEL="$HOST_CPUS"
else
  SHARD_PARALLEL="$FAST_PARALLEL"
fi
# cmd/pig runs as CLI_SHARDS separate go test processes (test-shard-pattern.sh), each under go test's 10-minute package timeout. One process for the whole package needs more than 10 minutes on a 4-CPU runner. The Windows cli-1 to cli-8 jobs in .github/workflows/ci.yml run the same shards, one parallel job each; test/ci-images checks that the two agree.
CLI_SHARDS=8
CLI_PKG=./coding/cli
SUBPROCESS_PKG=./coding/extension/host/subprocess
CONFORMANCE_PKG=./test/extension-conformance
# Heavy packages that run as several go test processes, each under its own package timeout and each warm from the shared Go and Cargo caches, like cmd/pig: <package>:<shards>. test-shard-pattern.sh partitions each package's tests by name hash, with the slowest pinned to shards by automation/ci/test-shard-weights.txt for the shard count declared here, and run_sharded_pkg refuses to run a package unless its shard patterns select every listed test exactly once. changed mode runs these packages whole.
# A count bounds two things: a shard's time, and the length of its -run pattern, which lists every test of the shard by name and which test-shard-pattern.sh refuses past 24000 characters (the Windows command line). A package whose tests fit its time can still outgrow its pattern: in November 2026 the third extension host shard needed 24209 characters and make test-subprocess ran no test, with ./internal/codingagent at 23863, ./coding at 22892, ./tui at 21158 and ./ai at 21008. So each count here keeps the longest pattern at or under 70% of the limit (16800 characters) as measured then (./internal/codingagent 16796, ./tui 16059, ./coding 15116, the extension host 15034, ./ai 14599); raise a count when a pattern of its package passes 80% (19200), before test-shard-pattern.sh stops the run. The extension host count is also the Windows extension-host jobs' (.github/workflows/ci.yml, automation/ci/ci-tiers.txt), the macOS units' (automation/ci/macos-units.sh) and its pins' (automation/ci/test-shard-weights.txt); test/ci-images checks that they agree.
SHARDED_SPEC=(
  ./ai:10
  ./coding:6
  ./internal/codingagent:13
  ./test/parity/interface-closure/autobind:4
  ./test/parity/cmd/portmapcheck:4
  ./codemode:2
  ./durable/codemode:2
  ./coding/extension/host/subprocess:5
  ./test/extension-conformance:20
  ./tui/internal/hljs:2
  ./tui:8
)
# Under -race a package runs several times slower, so make test-changed multiplies the shard count of an edited sharded package by this factor (the shard patterns partition the package for any count; the weights apply only to the count CI uses).
RACE_SHARD_FACTOR=${TEST_CHANGED_RACE_SHARDS:-3}
MODE=${1:-default}
COUNT_FLAG=()
# CI restores the Go build cache, test results included, from earlier commits, and the scratch paths below are stable, so a result could replay there. The cache key misses inputs a child process reads (a script, a Node or Python oracle, a fixture build), so CI runs every test.
if [[ -n "${CI:-}" ]]; then
  COUNT_FLAG=(-count=1)
fi
RUN_FLAG=()
SHORT_FLAG=()
RACE_FLAG=()
# A run under -race takes the nightly race gate's timeout (race-timeout.sh, PIG_RACE_TIMEOUT); a plain run takes plain-timeout.sh (PIG_PLAIN_TIMEOUT) so no whole-package go test falls back to go test's 10-minute default.
# shellcheck source=automation/ci/race-timeout.sh
source "$ROOT/automation/ci/race-timeout.sh"
# shellcheck source=automation/ci/plain-timeout.sh
source "$ROOT/automation/ci/plain-timeout.sh"
# changed mode streams go test -json into test-json-report.py and keeps each group's raw events under JSON_DIR.
# PIG_TEST_JSON_DIR (ci.yml, linux-impact) asks any mode for that.
JSON_DIR=${PIG_TEST_JSON_DIR:-}
JSON_LABEL=
TAG_FLAG=()

HEAVY_PKGS=(
  "$CLI_PKG"
  ./coding/extension/host/subprocess
  ./test/extension-conformance
)
# Packages that start real processes and gate what those use, and need the machine to themselves: they run after the parallel groups, one package at a time, each with every CPU. test/perfgate runs pig under a pseudo-terminal and cross-builds the release binaries in one go test process under the default 10-minute package timeout. Beside the 12-way pool of the fast group on a 4-CPU runner it took 390-494 s, 96 s with the machine to itself; a run that cold-built more of the binaries took 597 s, and the hang bounds that testbudget.Wait derives from the package deadline then cut its last tests short and killed their pig children.
SERIAL_PKGS=(
  ./test/perfgate
)
# Tree-wide invariant guard packages that the light PR run (TEST_CHANGED_FOR=fast-parallel) always runs, even when the diff did not touch them directly.
GUARD_PKGS=(
  ./internal/testenv
  ./test/ci-images
  ./test/docs-drift
)
# Core packages exercised by the pure-Go fast-unit tier (go test -short).
FAST_UNIT_PKGS=(
  ./ai
  ./agent
  ./tui
  ./coding
  ./internal/codingagent
  ./internal/testenv
  ./coding/cli
  ./coding/extension/host/subprocess
)

all_pkgs=$(go list ./...)
ALL_PKGS=()
while IFS= read -r pkg; do ALL_PKGS+=("$pkg"); done <<<"$all_pkgs"
heavy_pkgs=$(go list "${HEAVY_PKGS[@]}")
HEAVY_PKGS=()
while IFS= read -r pkg; do HEAVY_PKGS+=("$pkg"); done <<<"$heavy_pkgs"
CLI_PKG=$(go list "$CLI_PKG")
SUBPROCESS_PKG=$(go list "$SUBPROCESS_PKG")
CONFORMANCE_PKG=$(go list "$CONFORMANCE_PKG")
if [[ ${#SERIAL_PKGS[@]} -gt 0 ]]; then
  serial_pkgs=$(go list "${SERIAL_PKGS[@]}")
  SERIAL_PKGS=()
  while IFS= read -r pkg; do SERIAL_PKGS+=("$pkg"); done <<<"$serial_pkgs"
fi
if [[ ${#GUARD_PKGS[@]} -gt 0 ]]; then
  guard_pkgs=$(go list "${GUARD_PKGS[@]}")
  GUARD_PKGS=()
  while IFS= read -r pkg; do GUARD_PKGS+=("$pkg"); done <<<"$guard_pkgs"
fi
exclude_pkg() {
  local pkg="$1"
  for heavy in "${HEAVY_PKGS[@]}"; do
    [[ "$pkg" == "$heavy" ]] && return 0
  done
  for serial in "${SERIAL_PKGS[@]}"; do
    [[ "$pkg" == "$serial" ]] && return 0
  done
  return 1
}

FAST_PKGS=()
for pkg in "${ALL_PKGS[@]}"; do
  if ! exclude_pkg "$pkg"; then
    FAST_PKGS+=("$pkg")
  fi
done

# changed mode: test only the packages the change can affect (automation/ci/changed-packages.py), under the race detector for the packages the change edits directly.
# TEST_CHANGED_FOR=fast-parallel is the light pull-request run's test-fast shard (make ci-test-changed): it tests only what the full run's fast-parallel mode tests,
# from the committed diff (the build steps before it leave untracked files), and runs that mode whole when the change touches go.mod, go.sum, go.work or
# go.work.sum or a file no package test reads. The sharded and heavy packages are other rows of ci-tiers.txt, so this mode leaves them to those rows.
DIRECT_PKGS=()
if [[ "$MODE" == changed ]]; then
  case "${TEST_CHANGED_FOR:-}" in
    "" | fast-parallel) ;;
    *) echo "TEST_CHANGED_FOR must be empty or fast-parallel" >&2; exit 2 ;;
  esac
  selection=$(python3 "$ROOT/automation/ci/changed-packages.py" ${TEST_BASE:+--base "$TEST_BASE"} ${TEST_CHANGED_FOR:+--committed} ${GITHUB_STEP_SUMMARY:+--summary "$GITHUB_STEP_SUMMARY"})
  AFFECTED=()
  FULL_REASON=()
  while read -r kind entry; do
    case "$kind" in
      direct) DIRECT_PKGS+=("$entry") ;;
      affected) AFFECTED+=("$entry") ;;
      tagged) echo "[test-grouped] changed: $entry builds only under a tag; run its own target (make parity-family, make test-integration)" ;;
      unmapped) echo "[test-grouped] changed: no package test reads $entry; CI's full suite covers it"; FULL_REASON+=("$entry is read by no package test") ;;
      module-wide) echo "[test-grouped] changed: $entry changes every package"; FULL_REASON+=("$entry changes every package") ;;
    esac
  done <<<"$selection"
  in_list() {
    local needle="$1" item
    shift
    for item in "$@"; do [[ "$item" == "$needle" ]] && return 0; done
    return 1
  }
  if [[ -n "${TEST_CHANGED_FOR:-}" && ${#FULL_REASON[@]} -gt 0 ]]; then
    echo "[test-grouped] changed: running the full $TEST_CHANGED_FOR: ${FULL_REASON[*]}"
    [[ -z "${GITHUB_STEP_SUMMARY:-}" ]] || printf '\n**Full %s run**: %s.\n' "$TEST_CHANGED_FOR" "${FULL_REASON[*]}" >>"$GITHUB_STEP_SUMMARY"
    MODE=$TEST_CHANGED_FOR
  else
    if [[ -n "${TEST_CHANGED_FOR:-}" && -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
      printf '\n**Light %s run**: %s affected packages, no unmapped file and no change to go.mod, go.sum, go.work or go.work.sum. This shard runs the fast ones; the sharded, cmd/pig and extension host packages run in their own rows.\n' "$TEST_CHANGED_FOR" "${#AFFECTED[@]}" >>"$GITHUB_STEP_SUMMARY"
    fi
    case "${TEST_CHANGED_RACE:-direct}" in
      direct) ;;
      affected) DIRECT_PKGS=("${AFFECTED[@]}") ;;
      none) DIRECT_PKGS=() ;;
      *) echo "TEST_CHANGED_RACE must be direct, affected or none" >&2; exit 2 ;;
    esac
    kept=()
    for pkg in "${FAST_PKGS[@]}"; do
      if in_list "$pkg" "${AFFECTED[@]}" || { [[ -n "${TEST_CHANGED_FOR:-}" ]] && in_list "$pkg" "${GUARD_PKGS[@]}"; }; then
        kept+=("$pkg")
      fi
    done
    FAST_PKGS=("${kept[@]}")
    kept=()
    for pkg in "${HEAVY_PKGS[@]}"; do [[ -z "${TEST_CHANGED_FOR:-}" ]] && in_list "$pkg" "${AFFECTED[@]}" && kept+=("$pkg"); done
    HEAVY_PKGS=("${kept[@]}")
    kept=()
    for pkg in "${SERIAL_PKGS[@]}"; do in_list "$pkg" "${AFFECTED[@]}" && kept+=("$pkg"); done
    SERIAL_PKGS=("${kept[@]}")
    JSON_DIR="$ROOT/tmp/test-changed/$(date -u +%Y%m%dT%H%M%SZ)"
    mkdir -p "$JSON_DIR"
  fi
fi

# Bash 3.2 has no associative arrays. Keep the sharded package/count pairs in two
# parallel arrays; the list is short and only these helpers read it.
SHARD_COUNT_PKGS=()
SHARD_COUNT_SHARDS=()
shard_count_set() {
  SHARD_COUNT_PKGS+=("$1")
  SHARD_COUNT_SHARDS+=("$2")
}
shard_count_get() {
  local wanted=$1 i
  if [[ ${#SHARD_COUNT_PKGS[@]} -gt 0 ]]; then
    for i in "${!SHARD_COUNT_PKGS[@]}"; do
      [[ "${SHARD_COUNT_PKGS[$i]}" == "$wanted" ]] && { printf '%s\n' "${SHARD_COUNT_SHARDS[$i]}"; return 0; }
    done
  fi
  return 1
}

# Resolve the sharded packages that exist in this module and take them out of the whole-package groups. Changed mode shards them as CI does (SHARDED_SPEC, test-shard-pattern.sh and its weights): one go test process of a heavy package outlives go test's 10-minute timeout on a loaded host, especially under -race.
if [[ "$MODE" != report ]]; then
  for spec in "${SHARDED_SPEC[@]}"; do
    spec_pkg=$(go list "${spec%:*}")
    in_all=
    for pkg in "${ALL_PKGS[@]}"; do [[ "$pkg" == "$spec_pkg" ]] && in_all=1; done
    [[ -n "$in_all" ]] && shard_count_set "$spec_pkg" "${spec##*:}"
  done
  kept=()
  for pkg in "${FAST_PKGS[@]}"; do shard_count_get "$pkg" >/dev/null || kept+=("$pkg"); done
  FAST_PKGS=("${kept[@]}")
  kept=()
  for pkg in "${HEAVY_PKGS[@]}"; do shard_count_get "$pkg" >/dev/null || kept+=("$pkg"); done
  HEAVY_PKGS_WHOLE=("${kept[@]}")
else
  HEAVY_PKGS_WHOLE=("${HEAVY_PKGS[@]}")
fi

# Build once, then reuse everywhere. Agents should not rediscover build-cache
# contention between test packages; the scheduler handles it by default.
if [[ "$MODE" != "report" && "$MODE" != "fast-unit" ]]; then
  fixture_exports=$("$ROOT/automation/ci/test-fixtures.sh" --exports)
  eval "$fixture_exports"
fi

# Warm with go list -export: it compiles every package into the build cache and links nothing, where go build ./... links every command and discards it on each run.
# Tests that build Pig, a packed extension cell or a Piglet run their own `go build` in a child process. Those builds share no work with the `go test` action graph, so on a cold Go build cache (the first run after go.mod or go.sum changes) each one recompiles the whole dependency graph while the 12-way package pool competes for the same cores, and a build bounded by the 2-minute extension-validation deadline is killed. Compile each flag set once here so every child build links from the cache: -trimpath changes every package's action ID, and CGO_ENABLED changes every package that reaches net or os/user. The default set serves go test itself, the default-CGO -trimpath set serves `pig build` and native Piglet Binary builds (coding/cli/build_command.go, coding/pigletbuild/native_build.go), and the CGO_ENABLED=0 -trimpath set serves extension and packed-cell builds (coding/extension/host/subprocess/builder.go, coding/extension/host/runtimecell/go_packed.go). An extension or packed-cell build compiles PiG as a dependency module, and -trimpath then maps its source directories to github.com/Pi-in-Go/PiG@<version>/... where the main-module builds above map them to github.com/Pi-in-Go/PiG/..., so those builds share no compiled PiG package with them (about 60 packages for the Porter extension). Building the in-repo Porter extension module with GOWORK=off (the packed build's setting) compiles that dependency-module set once.
# Only the heavy packages run those child builds, so changed mode warms the cache only when it tests one of them.
# Callers that already warmed every flag set (for example CI after `make test-warm`) set PIG_GO_WARMED=1 to skip repeating the four `go list -export` passes.
# Local runs already have a warm Go build cache across invocations, so only warm automatically under CI (or when PIG_GO_WARM=1 is explicitly requested).
if [[ "${PIG_GO_WARMED:-0}" != 1 && ( -n "${CI:-}" || "${PIG_GO_WARM:-0}" == 1 ) && "$MODE" != "report" && "$MODE" != "fast-unit" && ( "$MODE" != changed || ${#HEAVY_PKGS[@]} -gt 0 ) ]]; then
  echo "[test-grouped] warming the Go build cache"
  go list -export -f '' ./... >/dev/null
  go list -trimpath -export -f '' ./... >/dev/null
  CGO_ENABLED=0 go list -trimpath -export -f '' ./... >/dev/null
  (cd piglets/porter/extensions/pig-porter && GOWORK=off CGO_ENABLED=0 go list -trimpath -export -f '' ./... >/dev/null)
fi

echo "[test-grouped] mode=$MODE"
echo "[test-grouped] fast-parallel ($FAST_PARALLEL): ${#FAST_PKGS[@]} packages"
echo "[test-grouped] subprocess-bounded ($SUBPROCESS_PARALLEL): ${#HEAVY_PKGS[@]} packages, $CLI_PKG in $CLI_SHARDS shards"
echo "[test-grouped] serial-exclusive ($SERIAL_PARALLEL): ${#SERIAL_PKGS[@]} packages"

SCRATCH=
AGENT_GUARD=
SCRATCH_SUFFIX=
SHARD_WORK_DIRS=()
# Every group of every run in this checkout uses the same scratch and agent-directory paths. Tests read TMPDIR and the agent-directory variables, and the go test cache keys a result on the values a test read, so a fresh random path per run made every result uncacheable: rerunning make test-changed with nothing changed took 3,764 CPU-seconds. The paths are emptied before each group and removed after it, and a lock keeps two runs in one checkout from sharing them.
STABLE_KEY=$(printf '%s' "$ROOT" | cksum | cut -d' ' -f1)
STABLE_BASE="${TMPDIR:-/tmp}"
STABLE_BASE=${STABLE_BASE%/}
if [[ "$MODE" != "report" ]]; then
  mkdir -p "$ROOT/tmp"
  # A fixed descriptor: Bash 3.2 has no {name}> allocation.
  exec 9>"$ROOT/tmp/test-grouped.lock"
  if command -v flock >/dev/null 2>&1 && ! flock -n 9; then
    echo "[test-grouped] another test-grouped.sh run is using this checkout; waiting for it" >&2
    flock 9
  fi
fi
cleanup_grouped() {
  [[ -z "$SCRATCH" ]] || rm -rf "$SCRATCH"
  [[ -z "$AGENT_GUARD" ]] || rm -rf "$AGENT_GUARD" "$AGENT_GUARD.manifest"
  if [[ ${#SHARD_WORK_DIRS[@]} -gt 0 ]]; then
    rm -rf "${SHARD_WORK_DIRS[@]}"
  fi
  rm -rf "$STABLE_BASE/pig-tests.$STABLE_KEY".* "$STABLE_BASE/pig-agent-guard.$STABLE_KEY".* 2>/dev/null || true
}
trap cleanup_grouped EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Optional opt-in hermetic pure-Go test-cache partition (PIG_GO_HERMETIC_TEST_CACHE=1):
# When enabled under CI on a pull_request event (never on schedule/nightly, push/main,
# release branches, merge_group, stress, or -race runs), omit -count=1 ONLY for packages
# statically proven hermetic pure-Go by automation/ci/hermeticcheck. Any failure to load
# the partition fails closed (keeps -count=1 for every package).
HERMETIC_CACHE_ACTIVE=0
HERMETIC_PKGS=()
hermetic_cache_should_enable() {
  [[ "${PIG_GO_HERMETIC_TEST_CACHE:-0}" == "1" ]] || return 1
  [[ -n "${CI:-}" ]] || return 1
  [[ "$MODE" != "stress" && "$MODE" != "report" && "$MODE" != "fast-unit" ]] || return 1
  # Only pull_request runs are eligible; release branches, nightly schedules, main pushes,
  # workflow_dispatch, merge_group, and unset events always enforce -count=1.
  [[ "${GITHUB_EVENT_NAME:-}" == "pull_request" ]] || return 1
  case "${GITHUB_REF:-}" in
    refs/heads/main|refs/heads/release/*|refs/tags/*) return 1 ;;
  esac
  case "${GITHUB_BASE_REF:-}" in
    release/*) return 1 ;;
  esac
  return 0
}
is_hermetic_pkg() {
  local needle="$1" item
  for item in ${HERMETIC_PKGS[@]+"${HERMETIC_PKGS[@]}"}; do
    [[ "$item" == "$needle" ]] && return 0
  done
  return 1
}
if hermetic_cache_should_enable; then
  hermetic_list=
  if [[ -n "${PIG_HERMETIC_PKGS_FILE:-}" && -f "$PIG_HERMETIC_PKGS_FILE" ]]; then
    hermetic_list=$(cat "$PIG_HERMETIC_PKGS_FILE") || hermetic_list=
  elif hermetic_list=$(cd "$ROOT/automation/ci/hermeticcheck" && GOWORK=off go run . --root "$ROOT" --list-hermetic 2>/dev/null); then
    :
  else
    echo "[test-grouped] hermeticcheck unavailable; failing closed with -count=1 for all packages" >&2
    hermetic_list=
  fi
  if [[ -n "$hermetic_list" ]]; then
    while IFS= read -r hpkg; do
      [[ -n "$hpkg" ]] && HERMETIC_PKGS+=("$hpkg")
    done <<<"$hermetic_list"
    if [[ ${#HERMETIC_PKGS[@]} -gt 0 ]]; then
      HERMETIC_CACHE_ACTIVE=1
      echo "[test-grouped] hermetic test cache active on PR (${#HERMETIC_PKGS[@]} provably hermetic packages omit -count=1; all others and -race enforce -count=1)"
    fi
  fi
fi

# shellcheck disable=SC2030,SC2031
run_group() {
  local label="$1" parallel="$2"
  shift 2
  local pkgs=("$@")
  [[ ${#pkgs[@]} -gt 0 ]] || return 0
  # When opt-in hermetic PR caching is active and this group is not under -race,
  # -tags, or custom -count (stress), split pkgs into provably hermetic (cacheable)
  # vs non-hermetic (forced -count=1). Fail closed on any ambiguity.
  if [[ "$HERMETIC_CACHE_ACTIVE" == "1" && ${#RACE_FLAG[@]} -eq 0 && ${#TAG_FLAG[@]} -eq 0 && ${#RUN_FLAG[@]} -eq 0 && "${COUNT_FLAG[*]:-}" == "-count=1" ]]; then
    local hermetic_subset=() nonhermetic_subset=() pkg
    for pkg in "${pkgs[@]}"; do
      if is_hermetic_pkg "$pkg"; then
        hermetic_subset+=("$pkg")
      else
        nonhermetic_subset+=("$pkg")
      fi
    done
    if [[ ${#hermetic_subset[@]} -gt 0 ]]; then
      local split_status=0
      if [[ ${#nonhermetic_subset[@]} -gt 0 && "$parallel" -gt 1 ]]; then
        # Overlap the hermetic (cached) and non-hermetic (-count=1) subsets with isolated
        # scratch/agent-guard directories and buffered logs instead of running them serially.
        local work_dir nonherm_pid herm_pid nonherm_rc=0 herm_rc=0 nonherm_json=0 herm_json=0
        work_dir=$(mktemp -d "$STABLE_BASE/pig-split-logs.$STABLE_KEY.XXXXXX")
        SHARD_WORK_DIRS+=("$work_dir")
        if [[ -n "$JSON_DIR" ]]; then
          JSON_LABEL=$((JSON_LABEL + 1))
          nonherm_json=$JSON_LABEL
          JSON_LABEL=$((JSON_LABEL + 1))
          herm_json=$JSON_LABEL
        fi
        (
          SCRATCH=
          AGENT_GUARD=
          SCRATCH_SUFFIX=".nonhermetic"
          SHARD_WORK_DIRS=()
          trap '[[ -z "$SCRATCH" ]] || rm -rf "$SCRATCH"; [[ -z "$AGENT_GUARD" ]] || rm -rf "$AGENT_GUARD" "$AGENT_GUARD.manifest"' EXIT
          [[ -z "$JSON_DIR" ]] || JSON_LABEL=$((nonherm_json - 1))
          run_group_raw "$label (non-hermetic -count=1)" "$parallel" "${nonhermetic_subset[@]}"
        ) 9>&- >"$work_dir/nonhermetic.log" 2>&1 &
        nonherm_pid=$!
        (
          SCRATCH=
          AGENT_GUARD=
          SCRATCH_SUFFIX=".hermetic"
          SHARD_WORK_DIRS=()
          trap '[[ -z "$SCRATCH" ]] || rm -rf "$SCRATCH"; [[ -z "$AGENT_GUARD" ]] || rm -rf "$AGENT_GUARD" "$AGENT_GUARD.manifest"' EXIT
          COUNT_FLAG=()
          [[ -z "$JSON_DIR" ]] || JSON_LABEL=$((herm_json - 1))
          run_group_raw "$label (hermetic cached)" "$parallel" "${hermetic_subset[@]}"
        ) 9>&- >"$work_dir/hermetic.log" 2>&1 &
        herm_pid=$!
        wait "$nonherm_pid" || nonherm_rc=$?
        wait "$herm_pid" || herm_rc=$?
        cat "$work_dir/nonhermetic.log"
        cat "$work_dir/hermetic.log"
        rm -rf "$work_dir"
        if [[ "$nonherm_rc" -ne 0 ]]; then
          split_status=$nonherm_rc
        elif [[ "$herm_rc" -ne 0 ]]; then
          split_status=$herm_rc
        fi
        return "$split_status"
      fi
      if [[ ${#nonhermetic_subset[@]} -gt 0 ]]; then
        run_group_raw "$label (non-hermetic -count=1)" "$parallel" "${nonhermetic_subset[@]}" || split_status=$?
      fi
      local saved_count=("${COUNT_FLAG[@]}")
      COUNT_FLAG=()
      run_group_raw "$label (hermetic cached)" "$parallel" "${hermetic_subset[@]}" || split_status=$?
      COUNT_FLAG=("${saved_count[@]}")
      return "$split_status"
    fi
  fi
  run_group_raw "$label" "$parallel" "${pkgs[@]}"
}

# shellcheck disable=SC2030,SC2031
run_group_raw() {
  local label="$1" parallel="$2"
  shift 2
  local pkgs=("$@")
  [[ ${#pkgs[@]} -gt 0 ]] || return 0
  local test_timeout=(-timeout "$PIG_PLAIN_TIMEOUT")
  [[ ${#RACE_FLAG[@]} -eq 0 ]] || test_timeout=(-timeout "$PIG_RACE_TIMEOUT")
  if [[ ${#pkgs[@]} -eq 0 ]]; then
    return 0
  fi
  echo "[test-grouped] >>> $label"
  # Run under a private temporary directory so a test that leaks scratch files or directories fails this group instead of filling the shared one, and remove it on every exit path.
  local status=0
  # The paths are predictable, so each must be a fresh directory this run created: a path another user holds fails the group instead of receiving its files. run_group runs under || in changed mode, where set -e does not apply.
  local suffix="${SCRATCH_SUFFIX:-}"
  SCRATCH="$STABLE_BASE/pig-tests.$STABLE_KEY$suffix"
  # Run under seeded agent directories. A lane or a developer exports PIG_CODING_AGENT_DIR for the pig that is running the tests, and a test that does not replace it writes that real directory. The guard fails the group when any seeded file changes or appears, whether or not the tests passed.
  AGENT_GUARD="$STABLE_BASE/pig-agent-guard.$STABLE_KEY$suffix"
  if ! { rm -rf "$SCRATCH" "$AGENT_GUARD" "$AGENT_GUARD.manifest" && (umask 077 && mkdir "$SCRATCH" "$AGENT_GUARD"); }; then
    echo "[test-grouped] cannot create the scratch directories $SCRATCH and $AGENT_GUARD for $label" >&2
    SCRATCH=
    AGENT_GUARD=
    return 1
  fi
  # A failed seed leaves the caller's agent directories exported, so the group fails without running go test.
  local exports
  if exports=$("$ROOT/automation/ci/agent-dir-guard.sh" seed "$AGENT_GUARD"); then
    eval "$exports"
  else
    status=$?
    echo "[test-grouped] could not seed isolated agent directories for $label" >&2
    rm -rf "$SCRATCH" "$AGENT_GUARD" "$AGENT_GUARD.manifest"
    SCRATCH=
    AGENT_GUARD=
    return "$status"
  fi
  local flake_retry_active=0
  local failed_summary=""
  if [[ "${PIG_TEST_FLAKE_RETRY:-0}" == "1" && ${#RACE_FLAG[@]} -eq 0 && "$MODE" != "stress" ]]; then
    flake_retry_active=1
    failed_summary="$AGENT_GUARD.failed.json"
  fi
  if [[ -n "$JSON_DIR" ]]; then
    JSON_LABEL=$((JSON_LABEL + 1))
    # The tests get no copy of the checkout lock: a process they leak would otherwise hold it and block every later run here.
    TMPDIR="$SCRATCH" go test -json -p "$parallel" ${SHORT_FLAG[@]+"${SHORT_FLAG[@]}"} ${TAG_FLAG[@]+"${TAG_FLAG[@]}"} ${COUNT_FLAG[@]+"${COUNT_FLAG[@]}"} ${RACE_FLAG[@]+"${RACE_FLAG[@]}"} ${test_timeout[@]+"${test_timeout[@]}"} ${RUN_FLAG[@]+"${RUN_FLAG[@]}"} "${pkgs[@]}" 9>&- | python3 "$ROOT/automation/ci/test-json-report.py" --out "$JSON_DIR/$JSON_LABEL-${label//[^A-Za-z0-9]/-}.json" ${failed_summary:+--failed-out "$failed_summary"} || status=$?
  elif [[ "$flake_retry_active" == "1" ]]; then
    TMPDIR="$SCRATCH" go test -json -p "$parallel" ${SHORT_FLAG[@]+"${SHORT_FLAG[@]}"} ${TAG_FLAG[@]+"${TAG_FLAG[@]}"} ${COUNT_FLAG[@]+"${COUNT_FLAG[@]}"} ${RACE_FLAG[@]+"${RACE_FLAG[@]}"} ${test_timeout[@]+"${test_timeout[@]}"} ${RUN_FLAG[@]+"${RUN_FLAG[@]}"} "${pkgs[@]}" 9>&- | python3 "$ROOT/automation/ci/test-json-report.py" --failed-out "$failed_summary" || status=$?
  else
    TMPDIR="$SCRATCH" go test -p "$parallel" ${SHORT_FLAG[@]+"${SHORT_FLAG[@]}"} ${TAG_FLAG[@]+"${TAG_FLAG[@]}"} ${COUNT_FLAG[@]+"${COUNT_FLAG[@]}"} ${RACE_FLAG[@]+"${RACE_FLAG[@]}"} ${test_timeout[@]+"${test_timeout[@]}"} ${RUN_FLAG[@]+"${RUN_FLAG[@]}"} "${pkgs[@]}" 9>&- || status=$?
  fi
  if [[ $status -ne 0 && "$flake_retry_active" == "1" && -f "$failed_summary" ]]; then
    if TMPDIR="$SCRATCH" python3 "$ROOT/automation/ci/go-test-retry.py" --failed-json "$failed_summary" --flake-log "${PIG_TEST_FLAKE_LOG:-$ROOT/build/flakes.jsonl}" -- ${TAG_FLAG[@]+"${TAG_FLAG[@]}"} ${test_timeout[@]+"${test_timeout[@]}"} 9>&-; then
      status=0
    fi
  fi
  rm -f "$AGENT_GUARD.failed.json"
  "$ROOT/automation/ci/reap-test-processes.sh" "$SCRATCH" || status=$?
  "$ROOT/automation/ci/agent-dir-guard.sh" check "$AGENT_GUARD" || status=$?
  if [[ $status -eq 0 ]]; then
    "$ROOT/automation/ci/assert-clean-tmp.sh" "$SCRATCH" || status=$?
  fi
  rm -rf "$SCRATCH" "$AGENT_GUARD" "$AGENT_GUARD.manifest"
  SCRATCH=
  AGENT_GUARD=
  return "$status"
}

# run_shard_pool <concurrency> <go_parallel>: execute the shards queued in POOL_LABELS, POOL_PKGS,
# and POOL_PATTERNS with up to <concurrency> concurrent workers, each with isolated TMPDIR and
# agent-dir-guard directories and buffered log output, continuing past failures so one run reports all.
POOL_LABELS=()
POOL_PKGS=()
POOL_PATTERNS=()
# shellcheck disable=SC2030,SC2031
run_shard_pool() {
  local concurrency="$1" go_parallel="$2" total="${#POOL_LABELS[@]}" status=0 slot
  [[ "$total" -gt 0 ]] || return 0
  if (( concurrency <= 1 || total == 1 )); then
    for ((slot = 0; slot < total; slot++)); do
      RUN_FLAG=(-run "${POOL_PATTERNS[$slot]}")
      run_group "${POOL_LABELS[$slot]}" "$go_parallel" "${POOL_PKGS[$slot]}" || status=$?
      RUN_FLAG=()
    done
    return "$status"
  fi
  local work_dir has_wait_n=0
  work_dir=$(mktemp -d "$STABLE_BASE/pig-shard-logs.$STABLE_KEY.XXXXXX")
  SHARD_WORK_DIRS+=("$work_dir")
  if (( BASH_VERSINFO[0] > 4 || (BASH_VERSINFO[0] == 4 && BASH_VERSINFO[1] >= 3) )); then
    has_wait_n=1
  fi
  local active_pids=() active_slots=() next_pids=() next_slots=() i pid aslot rc slot_json_label=0
  reap_shard_pool() {
    next_pids=()
    next_slots=()
    if [[ ${#active_pids[@]} -gt 0 ]]; then
      for i in "${!active_pids[@]}"; do
        pid="${active_pids[$i]}"
        aslot="${active_slots[$i]}"
        if [[ -f "$work_dir/$aslot.rc" ]] || ! kill -0 "$pid" 2>/dev/null; then
          wait "$pid" 2>/dev/null || true
          rc=1
          if [[ -f "$work_dir/$aslot.rc" ]]; then
            rc=$(cat "$work_dir/$aslot.rc")
          fi
          [[ ! -f "$work_dir/$aslot.log" ]] || cat "$work_dir/$aslot.log"
          if [[ "$rc" -ne 0 ]]; then
            status=$rc
          fi
        else
          next_pids+=("$pid")
          next_slots+=("$aslot")
        fi
      done
    fi
    active_pids=(${next_pids[@]+"${next_pids[@]}"})
    active_slots=(${next_slots[@]+"${next_slots[@]}"})
  }
  for ((slot = 0; slot < total; slot++)); do
    while (( ${#active_pids[@]} >= concurrency )); do
      if (( has_wait_n == 1 )); then
        wait -n 2>/dev/null || true
      else
        wait "${active_pids[0]}" 2>/dev/null || true
      fi
      reap_shard_pool
    done
    if [[ -n "$JSON_DIR" ]]; then
      JSON_LABEL=$((JSON_LABEL + 1))
      slot_json_label=$JSON_LABEL
    fi
    (
      SCRATCH=
      AGENT_GUARD=
      SCRATCH_SUFFIX=".s$((slot + 1))"
      SHARD_WORK_DIRS=()
      trap '[[ -z "$SCRATCH" ]] || rm -rf "$SCRATCH"; [[ -z "$AGENT_GUARD" ]] || rm -rf "$AGENT_GUARD" "$AGENT_GUARD.manifest"' EXIT
      RUN_FLAG=(-run "${POOL_PATTERNS[$slot]}")
      [[ -z "$JSON_DIR" ]] || JSON_LABEL=$((slot_json_label - 1))
      shard_rc=0
      run_group "${POOL_LABELS[$slot]}" "$go_parallel" "${POOL_PKGS[$slot]}" || shard_rc=$?
      printf '%s\n' "$shard_rc" >"$work_dir/$slot.rc"
      exit "$shard_rc"
    ) 9>&- >"$work_dir/$slot.log" 2>&1 &
    active_pids+=("$!")
    active_slots+=("$slot")
  done
  if [[ ${#active_pids[@]} -gt 0 ]]; then
    for i in "${!active_pids[@]}"; do
      wait "${active_pids[$i]}" 2>/dev/null || true
    done
    reap_shard_pool
  fi
  rm -rf "$work_dir"
  return "$status"
}

# shard_concurrency_for_pkg <pkg>: subprocess/conformance shards stay bounded by SUBPROCESS_PARALLEL;
# other sharded packages use SHARD_PARALLEL (bounded by min(nproc, TEST_FAST_PARALLEL)).
shard_concurrency_for_pkg() {
  local pkg="$1" cap="$SHARD_PARALLEL"
  if [[ "$pkg" == "$SUBPROCESS_PKG" || "$pkg" == "$CONFORMANCE_PKG" ]]; then
    if (( SUBPROCESS_PARALLEL < cap )); then
      cap="$SUBPROCESS_PARALLEL"
    fi
  fi
  echo "$cap"
}

# run_cli_shards <parallel> [<first> <last>]: run the cmd/pig shards first..last (default every shard), continuing past a failing shard so one run reports all of them.
run_cli_shards() {
  local parallel="$1" first="${2:-1}" last="${3:-$CLI_SHARDS}" shard pattern
  if ! [[ "$first" =~ ^[0-9]+$ && "$last" =~ ^[0-9]+$ ]] || (( first < 1 || last > CLI_SHARDS || first > last )); then
    echo "[test-grouped] cli: shard range $first..$last is not within 1..$CLI_SHARDS" >&2
    return 2
  fi
  POOL_LABELS=()
  POOL_PKGS=()
  POOL_PATTERNS=()
  for ((shard = first; shard <= last; shard++)); do
    pattern=$("$ROOT/automation/ci/test-shard-pattern.sh" "$shard" "$CLI_SHARDS" "$CLI_PKG")
    POOL_LABELS+=("cli shard $shard of $CLI_SHARDS")
    POOL_PKGS+=("$CLI_PKG")
    POOL_PATTERNS+=("$pattern")
  done
  run_shard_pool "$SHARD_PARALLEL" "$parallel"
}

# run_sharded_pkg <label> <parallel> <package> <shards> [<first> <last>]: run each shard of the package, or the shards first..last, as its own go test process, continuing past a failing shard, after proving the shard patterns select every listed test exactly once.
run_sharded_pkg() {
  local label="$1" parallel="$2" pkg="$3" shards="$4" first="${5:-1}" last="${6:-$4}" shard pattern concurrency
  if ! [[ "$first" =~ ^[0-9]+$ && "$last" =~ ^[0-9]+$ ]] || (( first < 1 || last > shards || first > last )); then
    echo "[test-grouped] $pkg: shard range $first..$last is not within 1..$shards" >&2
    return 2
  fi
  "$ROOT/automation/ci/check-shard-union.sh" "$pkg" "$shards" || return $?
  POOL_LABELS=()
  POOL_PKGS=()
  POOL_PATTERNS=()
  for ((shard = first; shard <= last; shard++)); do
    pattern=$("$ROOT/automation/ci/test-shard-pattern.sh" "$shard" "$shards" "$pkg")
    POOL_LABELS+=("$label $pkg shard $shard of $shards")
    POOL_PKGS+=("$pkg")
    POOL_PATTERNS+=("$pattern")
  done
  concurrency=$(shard_concurrency_for_pkg "$pkg")
  run_shard_pool "$concurrency" "$parallel"
}

# run_sharded <parallel> [<package>...]: run the sharded packages, or only the named ones.
# Fast-sharded packages share one bounded worker pool so slow tail shards of one package do not stall the next.
run_sharded() {
  local parallel="$1" status=0 pkg shards shard pattern
  shift
  local only=("$@") fast_pool_pkgs=() bounded_pkgs=()
  for pkg in ${SHARD_COUNT_PKGS[@]+"${SHARD_COUNT_PKGS[@]}"}; do
    if [[ ${#only[@]} -gt 0 ]]; then
      local hit=
      for o in "${only[@]}"; do [[ "$o" == "$pkg" ]] && hit=1; done
      [[ -n "$hit" ]] || continue
    fi
    if [[ "$pkg" == "$SUBPROCESS_PKG" || "$pkg" == "$CONFORMANCE_PKG" ]]; then
      bounded_pkgs+=("$pkg")
    else
      fast_pool_pkgs+=("$pkg")
    fi
  done
  if [[ ${#fast_pool_pkgs[@]} -gt 0 ]]; then
    POOL_LABELS=()
    POOL_PKGS=()
    POOL_PATTERNS=()
    for pkg in "${fast_pool_pkgs[@]}"; do
      shards=$(shard_count_get "$pkg")
      if ! "$ROOT/automation/ci/check-shard-union.sh" "$pkg" "$shards"; then
        status=$?
        continue
      fi
      for ((shard = 1; shard <= shards; shard++)); do
        pattern=$("$ROOT/automation/ci/test-shard-pattern.sh" "$shard" "$shards" "$pkg")
        POOL_LABELS+=("sharded $pkg shard $shard of $shards")
        POOL_PKGS+=("$pkg")
        POOL_PATTERNS+=("$pattern")
      done
    done
    run_shard_pool "$SHARD_PARALLEL" "$parallel" || status=$?
  fi
  for pkg in ${bounded_pkgs[@]+"${bounded_pkgs[@]}"}; do
    run_sharded_pkg sharded "$parallel" "$pkg" "$(shard_count_get "$pkg")" || status=$?
  done
  return "$status"
}

# run_fault_group: the Pi tests that need ControlledStorage run in the pigfault build (durable/core/driver/fault_on.go): the owner goroutine is held
# between a step's commits. The production build has no such entry point; the normal run of the package skips these files. The filter names exactly the tests the tagged files declare, so every one runs and the package's untagged tests, which the normal run covers, do not run twice.
run_fault_group() {
  local tests
  tests=$(grep -l '^//go:build pigfault' "$ROOT"/durable/core/driver/*_test.go | xargs sed -n 's/^func \(Test[A-Za-z0-9_]*\)(t \*testing\.T).*/\1/p' | paste -sd'|' -)
  if [[ -z "$tests" ]]; then
    echo "[test-grouped] core-fault: no test in the pigfault-tagged files of ./durable/core/driver" >&2
    return 1
  fi
  TAG_FLAG=(-tags pigfault)
  RUN_FLAG=(-run "^($tests)\$")
  local status=0
  run_group core-fault "$1" ./durable/core/driver || status=$?
  # The flags belong to this group alone, failed or not: a group that runs after it must not inherit them.
  TAG_FLAG=()
  RUN_FLAG=()
  return "$status"
}

# The other heavy packages run as one group; cmd/pig runs in its shards.
OTHER_HEAVY_PKGS=()
for pkg in "${HEAVY_PKGS_WHOLE[@]}"; do
  [[ "$pkg" == "$CLI_PKG" ]] || OTHER_HEAVY_PKGS+=("$pkg")
done

case "$MODE" in
  default)
    run_group fast-parallel "$FAST_PARALLEL" ${FAST_PKGS[@]+"${FAST_PKGS[@]}"}
    run_sharded "$SUBPROCESS_PARALLEL"
    run_fault_group "$SERIAL_PARALLEL"
    run_group subprocess-bounded "$SUBPROCESS_PARALLEL" ${OTHER_HEAVY_PKGS[@]+"${OTHER_HEAVY_PKGS[@]}"}
    run_cli_shards "$SUBPROCESS_PARALLEL"
    run_group serial-exclusive "$SERIAL_PARALLEL" ${SERIAL_PKGS[@]+"${SERIAL_PKGS[@]}"}
    ;;
  fast|fast-parallel|fast-sharded)
    # fast is fast-parallel and fast-sharded in one run. CI runs fast-parallel on one job and splits fast-sharded
    # into two halves (fast-sharded 1 2 and fast-sharded 2 2) so each stays within 60% of the 60-minute limit fast
    # and under 85% on the slow pool. make test-fast-sharded runs all fast-sharded packages (no range).
    # Every group runs even when an earlier one failed, so one run reports all the failing groups: a failure in the parallel group must not hide one in the serial packages.
    status=0
    if [[ "$MODE" != fast-sharded ]]; then
      run_group fast-parallel "$FAST_PARALLEL" ${FAST_PKGS[@]+"${FAST_PKGS[@]}"} || status=$?
    fi
    if [[ "$MODE" != fast-parallel ]]; then
      # Every sharded package but the extension host and the conformance suite, which test-subprocess and test-conformance run.
      fast_sharded=()
      for pkg in ${SHARD_COUNT_PKGS[@]+"${SHARD_COUNT_PKGS[@]}"}; do [[ "$pkg" == "$SUBPROCESS_PKG" || "$pkg" == "$CONFORMANCE_PKG" ]] || fast_sharded+=("$pkg"); done
      if [[ "$MODE" == fast-sharded && $# -gt 1 ]]; then
        half_idx="${2:-}"
        half_total="${3:-}"
        if ! [[ "$half_idx" =~ ^[0-9]+$ && "$half_total" =~ ^[0-9]+$ ]] || (( half_total != 2 || half_idx < 1 || half_idx > half_total )); then
          echo "[test-grouped] fast-sharded: slice $half_idx/$half_total is not 1/2 or 2/2" >&2
          exit 2
        fi
        # Partition the fast-sharded packages into two balanced halves by measured CI wall time (run 44880357753):
        # half 1: ./ai, ./tui, ./tui/internal/hljs (~17.7 m tests); half 2: every other fast-sharded package (~15.5 m tests).
        # Any newly added SHARDED_SPEC package lands in half 2 automatically so the union always equals fast_sharded.
        selected_sharded=()
        for pkg in ${fast_sharded[@]+"${fast_sharded[@]}"}; do
          case "$pkg" in
            */ai|*/tui|*/tui/internal/hljs) pkg_half=1 ;;
            *) pkg_half=2 ;;
          esac
          if (( pkg_half == half_idx )); then
            selected_sharded+=("$pkg")
          fi
        done
        fast_sharded=("${selected_sharded[@]}")
      fi
      [[ ${#fast_sharded[@]} -eq 0 ]] || run_sharded "$SUBPROCESS_PARALLEL" "${fast_sharded[@]}" || status=$?
    fi
    if [[ "$MODE" != fast-sharded ]]; then
      run_fault_group "$SERIAL_PARALLEL" || status=$?
      run_group serial-exclusive "$SERIAL_PARALLEL" ${SERIAL_PKGS[@]+"${SERIAL_PKGS[@]}"} || status=$?
    fi
    exit "$status"
    ;;
  fast-unit)
    # Pure-Go fast unit tier: runs go test -short across core packages so
    # subprocess-spawning E2E/oracle tests skip via testenv.RequireSubprocess.
    # Local developer inner-loop only; never used by queue or full-run CI jobs.
    fast_unit_pkgs=()
    while IFS= read -r pkg; do [[ -n "$pkg" ]] && fast_unit_pkgs+=("$pkg"); done < <(go list "${FAST_UNIT_PKGS[@]}")
    SHORT_FLAG=(-short)
    run_group fast-unit "$FAST_PARALLEL" "${fast_unit_pkgs[@]}"
    ;;
  cli)
    # cli [<first> <last>]: CI runs the shards in two jobs; make test-cli runs all of them.
    run_cli_shards "$SUBPROCESS_PARALLEL" "${2:-1}" "${3:-$CLI_SHARDS}"
    ;;
  subprocess|conformance)
    case "$MODE" in
      subprocess) selected=./coding/extension/host/subprocess ;;
      conformance) selected=./test/extension-conformance ;;
    esac
    selected=$(go list "$selected")
    # subprocess|conformance [<first> <last>]: CI runs the conformance shards in four jobs; make test-conformance runs all of them.
    if shard_count_get "$selected" >/dev/null; then
      run_sharded_pkg sharded "$SUBPROCESS_PARALLEL" "$selected" "$(shard_count_get "$selected")" "${2:-1}" "${3:-$(shard_count_get "$selected")}"
    elif [[ $# -gt 1 ]]; then
      echo "[test-grouped] $MODE is not sharded; a shard range does not apply" >&2
      exit 2
    else
      run_group "$MODE" "$SUBPROCESS_PARALLEL" "$selected"
    fi
    ;;
  stress)
    # Bypass the test cache and force N repeats so the scheduler is
    # actually exercised under contention. Higher parallelism on the
    # heavy bucket is also exercised here.
    echo "[test-grouped] stress: -count=$STRESS_COUNT"
    COUNT_FLAG=(-count="$STRESS_COUNT")
    run_group fast-parallel 8 ${FAST_PKGS[@]+"${FAST_PKGS[@]}"}
    run_fault_group 1
    run_sharded 4
    run_group subprocess-bounded 4 ${OTHER_HEAVY_PKGS[@]+"${OTHER_HEAVY_PKGS[@]}"}
    run_cli_shards 4
    run_group serial-exclusive 1 ${SERIAL_PKGS[@]+"${SERIAL_PKGS[@]}"}
    ;;
  changed)
    echo "[test-grouped] changed: ${#DIRECT_PKGS[@]} edited packages run under -race (TEST_CHANGED_RACE=${TEST_CHANGED_RACE:-direct}); events in $JSON_DIR"
    status=0
    race_fast=() plain_fast=() race_heavy=() plain_heavy=()
    for pkg in "${FAST_PKGS[@]}"; do
      if in_list "$pkg" "${DIRECT_PKGS[@]}"; then race_fast+=("$pkg"); else plain_fast+=("$pkg"); fi
    done
    for pkg in "${OTHER_HEAVY_PKGS[@]}"; do
      if in_list "$pkg" "${DIRECT_PKGS[@]}"; then race_heavy+=("$pkg"); else plain_heavy+=("$pkg"); fi
    done
    RACE_FLAG=(-race)
    run_group "changed fast-parallel race" "$FAST_PARALLEL" ${race_fast[@]+"${race_fast[@]}"} || status=$?
    run_group "changed subprocess-bounded race" "$SUBPROCESS_PARALLEL" ${race_heavy[@]+"${race_heavy[@]}"} || status=$?
    RACE_FLAG=()
    run_group "changed fast-parallel" "$FAST_PARALLEL" ${plain_fast[@]+"${plain_fast[@]}"} || status=$?
    run_group "changed subprocess-bounded" "$SUBPROCESS_PARALLEL" ${plain_heavy[@]+"${plain_heavy[@]}"} || status=$?
    # The sharded packages the change affects run in the shards of SHARDED_SPEC, edited ones under -race. The scoped light run leaves them to the test-fast-sharded row.
    sharded_run=0
    if [[ -z "${TEST_CHANGED_FOR:-}" ]]; then
      sharded_pkgs=()
      while IFS= read -r pkg; do [[ -n "$pkg" ]] && sharded_pkgs+=("$pkg"); done < <(printf '%s\n' ${SHARD_COUNT_PKGS[@]+"${SHARD_COUNT_PKGS[@]}"} | sort)
      for pkg in ${sharded_pkgs[@]+"${sharded_pkgs[@]}"}; do
        in_list "$pkg" "${AFFECTED[@]}" || continue
        sharded_run=$((sharded_run + 1))
        shards=$(shard_count_get "$pkg")
        if in_list "$pkg" "${DIRECT_PKGS[@]}"; then
          RACE_FLAG=(-race)
          shards=$((shards * RACE_SHARD_FACTOR))
        fi
        run_sharded_pkg changed "$SUBPROCESS_PARALLEL" "$pkg" "$shards" || status=$?
        RACE_FLAG=()
      done
    fi
    if in_list "$CLI_PKG" "${HEAVY_PKGS[@]}"; then
      in_list "$CLI_PKG" "${DIRECT_PKGS[@]}" && RACE_FLAG=(-race)
      run_cli_shards "$SUBPROCESS_PARALLEL" || status=$?
      RACE_FLAG=()
    fi
    # The full run's fast-parallel mode also runs the pigfault-tagged tests of the durable driver; the untagged run above skips them.
    fault=
    if [[ -n "${TEST_CHANGED_FOR:-}" ]] && in_list "$(go list ./durable/core/driver)" "${AFFECTED[@]}"; then
      fault=1
      run_fault_group "$SERIAL_PARALLEL" || status=$?
    fi
    run_group "changed serial-exclusive" "$SERIAL_PARALLEL" ${SERIAL_PKGS[@]+"${SERIAL_PKGS[@]}"} || status=$?
    if [[ ${#FAST_PKGS[@]} -eq 0 && ${#HEAVY_PKGS[@]} -eq 0 && ${#SERIAL_PKGS[@]} -eq 0 && $sharded_run -eq 0 && -z "$fault" ]]; then echo "[test-grouped] changed: no Go package is affected"; fi
    exit "$status"
    ;;
  report)
    printf '[test-grouped] fast packages:\n'; printf '  %s\n' "${FAST_PKGS[@]}"
    printf '[test-grouped] subprocess packages:\n'; printf '  %s\n' "${OTHER_HEAVY_PKGS[@]}"
    printf '[test-grouped] sharded packages:\n  %s (%s shards)\n' "$CLI_PKG" "$CLI_SHARDS"
    printf '  %s\n' "${SHARDED_SPEC[@]}"
    printf '[test-grouped] serial packages:\n';
    if [[ ${#SERIAL_PKGS[@]} -eq 0 ]]; then echo '  (none)'; else printf '  %s\n' "${SERIAL_PKGS[@]}"; fi
    ;;
  *)
    echo "usage: $0 [default|fast|fast-parallel|fast-sharded [<part> <total>]|fast-unit|cli [<first> <last>]|subprocess [<first> <last>]|conformance [<first> <last>]|changed|stress|report]" >&2
    exit 2
    ;;
esac
