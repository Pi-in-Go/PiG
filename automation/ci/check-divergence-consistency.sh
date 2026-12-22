#!/usr/bin/env bash
# Enforce unique ledger IDs and typed source markers.

set -euo pipefail

ROOT="${PIG_DIVERGENCE_ROOT:-$(cd "$(dirname "$0")/../.." && pwd)}"
cd "$ROOT"

if [[ ! -f docs/parity/DIVERGENCES.md ]]; then
  echo "FAIL: docs/parity/DIVERGENCES.md missing"
  exit 1
fi

headings() {
  local path=$1
  [[ -f "$path" ]] || return 0
  grep -oE '^## D[0-9]+' "$path" | grep -oE 'D[0-9]+' || true
}

# Read exact submodule paths declared in .gitmodules so external submodules
# (e.g. apps/piggy) are skipped without hiding any identically named directory
# elsewhere in this repository.
submodule_paths=()
if [[ -f .gitmodules ]]; then
  while IFS= read -r sm_path; do
    sm_path="${sm_path#./}"
    sm_path="${sm_path%/}"
    [[ -n "$sm_path" ]] && submodule_paths+=("$sm_path")
  done < <(git config -f .gitmodules --get-regexp '^submodule\..*\.path$' 2>/dev/null | awk '{$1=""; sub(/^ /, ""); print}')
fi

source_files() {
  local include_tests=$1
  local find_args=(.)
  local prune_expr=(-path '*/.git' -o -path '*/.upstream' -o -path '*/.next' -o -path '*/node_modules' -o -path '*/out' -o -path './apps/pig-roam')
  if [[ "${#submodule_paths[@]}" -gt 0 ]]; then
    local sm
    for sm in "${submodule_paths[@]}"; do
      prune_expr+=(-o -path "./${sm}")
    done
  fi
  find_args+=(\( "${prune_expr[@]}" \) -prune -o -type f \( -name '*.go' -o -name '*.js' -o -name '*.mjs' -o -name '*.py' -o -name '*.rs' \))
  if [[ "$include_tests" == "no" ]]; then
    find_args+=(! -name '*_test.go')
  fi
  find_args+=(-print0)
  find "${find_args[@]}"
}

markers() {
  local kind=$1
  source_files no | xargs -0 -r grep -ohE "pig ${kind} \(D[0-9]+\)" 2>/dev/null     | grep -oE 'D[0-9]+' | sort -u || true
}

core=$(headings docs/parity/DIVERGENCES.md | sort -u)
additive=$(headings docs/additive-features.md | sort -u)
all=$(printf '%s\n%s\n' "$core" "$additive" | sed '/^$/d' | sort)
divergence_refs=$(markers divergence)
additive_refs=$(markers additive)
untyped_markers=$(source_files yes | xargs -0 -r grep -HnE '^[[:space:]]*(//|#).*pig (divergence|additive)(:| [^(])' 2>/dev/null || true)

duplicates=$(printf '%s\n' "$all" | uniq -d)
missing_divergence=$(comm -23 <(printf '%s\n' "$core") <(printf '%s\n' "$divergence_refs"))
unknown_divergence=$(comm -13 <(printf '%s\n' "$core") <(printf '%s\n' "$divergence_refs"))
missing_additive=$(comm -23 <(printf '%s\n' "$additive") <(printf '%s\n' "$additive_refs"))
unknown_additive=$(comm -13 <(printf '%s\n' "$additive") <(printf '%s\n' "$additive_refs"))

# bullets prints each line of $1 as a "  - " list item.
bullets() {
  while IFS= read -r line; do
    printf '  - %s\n' "$line"
  done <<<"$1"
}

failed=0
if [[ -n "$untyped_markers" ]]; then
  echo "FAIL: untyped divergence/additive comments:"
  bullets "$untyped_markers"
  failed=1
fi
if [[ -n "$duplicates" ]]; then
  echo "FAIL: divergence/additive IDs must be globally unique across all ledgers:"
  bullets "$duplicates"
  failed=1
fi
if [[ -n "$missing_divergence" ]]; then
  echo "FAIL: core divergences without 'pig divergence' source markers:"
  bullets "$missing_divergence"
  failed=1
fi
if [[ -n "$unknown_divergence" ]]; then
  echo "FAIL: 'pig divergence' markers without core divergence records:"
  bullets "$unknown_divergence"
  failed=1
fi
if [[ -n "$missing_additive" ]]; then
  echo "FAIL: additive features without 'pig additive' source markers:"
  bullets "$missing_additive"
  failed=1
fi
if [[ -n "$unknown_additive" ]]; then
  echo "FAIL: 'pig additive' markers without additive feature records:"
  bullets "$unknown_additive"
  failed=1
fi
if (( failed )); then
  exit 1
fi

count=$(printf '%s\n' "$all" | sed '/^$/d' | wc -l | tr -d ' ')
echo "divergence consistency: OK ($count typed records with source markers)"
