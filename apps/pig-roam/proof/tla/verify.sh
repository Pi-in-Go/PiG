#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
# Runs TLC on every TLA+ spec, every committed invariant-killing mutant, and
# verifies that proof/tla/tables/model_tables.txt has zero drift from the specs.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TLA2TOOLS_VERSION="v1.8.0"
TLA2TOOLS_URL="https://github.com/tlaplus/tlaplus/releases/download/${TLA2TOOLS_VERSION}/tla2tools.jar"
TLA2TOOLS_SHA256="31fe0a81bb10c68f42b1a3fbfb9b3134122e866bfe6191869291b4d41a55191c"
TLA2TOOLS_JAR="${TLA2TOOLS_JAR:-${TMPDIR:-/tmp}/tla2tools-${TLA2TOOLS_VERSION}-${TLA2TOOLS_SHA256}.jar}"

if [[ ! -f "$TLA2TOOLS_JAR" ]]; then
  echo "Downloading tla2tools.jar ${TLA2TOOLS_VERSION}..."
  curl -fsSL -o "$TLA2TOOLS_JAR" "$TLA2TOOLS_URL"
fi

if command -v sha256sum >/dev/null 2>&1; then
  echo "${TLA2TOOLS_SHA256}  ${TLA2TOOLS_JAR}" | sha256sum -c -
else
  echo "${TLA2TOOLS_SHA256}  ${TLA2TOOLS_JAR}" | shasum -a 256 -c -
fi

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/roam-tlc-XXXXXX")"
trap 'rm -rf "$WORK_DIR"' EXIT

TLC_TIMEOUT="${TLC_TIMEOUT:-300}"
TLC_EXIT_SAFETY_VIOLATION=12
TIMEOUT_CMD=""
if command -v timeout >/dev/null 2>&1; then
  TIMEOUT_CMD="timeout"
elif command -v gtimeout >/dev/null 2>&1; then
  TIMEOUT_CMD="gtimeout"
fi

run_tlc() {
  local out="$1"
  shift
  if [[ -n "$TIMEOUT_CMD" ]]; then
    "$TIMEOUT_CMD" -k 10 "$TLC_TIMEOUT" java -XX:+UseParallelGC -cp "$TLA2TOOLS_JAR" tlc2.TLC "$@" >"$out" 2>&1
  else
    java -XX:+UseParallelGC -cp "$TLA2TOOLS_JAR" tlc2.TLC "$@" >"$out" 2>&1
  fi
}

SPECS=(
  RemoteLoopbackPrivilege
  ChordSyncApplyOrdering
  MultiLaneCredentialIsolation
  SessionTurnCompaction
  ThingsCapabilityGraph
)

echo "=== Step 1: Model-check all ${#SPECS[@]} base specs ==="
for spec in "${SPECS[@]}"; do
  out="$WORK_DIR/${spec}.out"
  meta="$WORK_DIR/meta-${spec}"
  mkdir -p "$meta"
  set +e
  run_tlc "$out" -workers auto -deadlock -metadir "$meta" \
    -config "$SCRIPT_DIR/${spec}.cfg" "$SCRIPT_DIR/${spec}.tla"
  rc=$?
  set -e
  if [[ $rc -eq 124 || $rc -eq 137 ]]; then
    echo "FAIL base spec ${spec}: TLC timed out after ${TLC_TIMEOUT}s (exit ${rc})"
    cat "$out"
    exit 1
  fi
  if [[ $rc -ne 0 ]]; then
    echo "FAIL base spec ${spec}: TLC exited with status ${rc}"
    cat "$out"
    exit 1
  fi
  if ! grep -Fq "Model checking completed. No error has been found." "$out"; then
    echo "FAIL base spec ${spec} did not complete cleanly:"
    cat "$out"
    exit 1
  fi
  summary="$(grep -E "distinct states found|Finished in" "$out" | tr '\n' ' ')"
  echo "PASS base spec ${spec}: ${summary}"
done

echo "=== Step 2: Verify every committed mutant is rejected by its intended invariant ==="
expected_file="$WORK_DIR/expected_mutants.txt"
actual_file="$WORK_DIR/actual_mutants.txt"
: > "$expected_file"
: > "$actual_file"

for spec in "${SPECS[@]}"; do
  cfg="$SCRIPT_DIR/${spec}.cfg"
  if [[ ! -f "$cfg" ]]; then
    echo "FAIL: missing config file ${cfg}"
    exit 1
  fi
  spec_invs="$WORK_DIR/invs-${spec}.txt"
  awk -v spec="$spec" '
    {
      sub(/\\\*.*$/, "")
      n = split($0, tok, /[[:space:]]+/)
      for (i = 1; i <= n; i++) {
        t = tok[i]
        if (t == "") continue
        if (t == "INVARIANTS" || t == "INVARIANT") {
          in_inv = 1
          continue
        }
        if (t ~ /^(SPECIFICATION|INIT|NEXT|CONSTANT|CONSTANTS|PROPERTY|PROPERTIES|SYMMETRY|VIEW|CONSTRAINT|CONSTRAINTS|ACTION_CONSTRAINT|ACTION_CONSTRAINTS|CHECK_DEADLOCK|ALIAS|POSTCONDITION|OVERRIDE)$/) {
          in_inv = 0
          continue
        }
        if (in_inv && t != "TypeOK") {
          print spec "__" t
        }
      }
    }
  ' "$cfg" > "$spec_invs"
  if [[ ! -s "$spec_invs" ]]; then
    echo "FAIL: no non-TypeOK INVARIANTS found in ${cfg}"
    exit 1
  fi
  cat "$spec_invs" >> "$expected_file"
done

LC_ALL=C sort "$expected_file" > "$WORK_DIR/expected_mutants.sorted"
mv "$WORK_DIR/expected_mutants.sorted" "$expected_file"
LC_ALL=C sort -u "$expected_file" > "$WORK_DIR/expected_mutants.uniq"
if ! cmp -s "$expected_file" "$WORK_DIR/expected_mutants.uniq"; then
  echo "FAIL: duplicate invariants found across spec configs"
  exit 1
fi

shopt -s nullglob
patch_files=("$SCRIPT_DIR"/mutants/*.patch)
shopt -u nullglob
for patch_file in "${patch_files[@]}"; do
  basename "$patch_file" .patch >> "$actual_file"
done
LC_ALL=C sort "$actual_file" > "$WORK_DIR/actual_mutants.sorted"
mv "$WORK_DIR/actual_mutants.sorted" "$actual_file"

if ! diff -u "$expected_file" "$actual_file"; then
  echo "FAIL: committed mutants in proof/tla/mutants/ do not match config INVARIANTS (excluding TypeOK) 1:1"
  exit 1
fi

mutant_count=0
while IFS= read -r base_name; do
  mutant_count=$((mutant_count + 1))
  patch_file="$SCRIPT_DIR/mutants/${base_name}.patch"
  spec="${base_name%%__*}"
  inv="${base_name#*__}"

  mdir="$WORK_DIR/mut-${base_name}"
  mkdir -p "$mdir/meta"
  cp "$SCRIPT_DIR/${spec}.tla" "$mdir/${spec}.tla"
  cp "$SCRIPT_DIR/${spec}.cfg" "$mdir/${spec}.cfg"
  if ! patch -s -N "$mdir/${spec}.tla" < "$patch_file"; then
    echo "FAIL mutant ${base_name}: patch did not apply cleanly"
    exit 1
  fi
  if cmp -s "$SCRIPT_DIR/${spec}.tla" "$mdir/${spec}.tla"; then
    echo "FAIL mutant ${base_name}: patch made no changes to ${spec}.tla"
    exit 1
  fi

  out="$mdir/tlc.out"
  set +e
  run_tlc "$out" -workers auto -deadlock -metadir "$mdir/meta" \
    -config "$mdir/${spec}.cfg" "$mdir/${spec}.tla"
  rc=$?
  set -e

  if [[ $rc -eq 124 || $rc -eq 137 ]]; then
    echo "FAIL mutant ${base_name}: TLC timed out after ${TLC_TIMEOUT}s (exit ${rc})"
    cat "$out"
    exit 1
  fi
  if [[ $rc -eq 0 ]]; then
    echo "FAIL mutant ${base_name}: TLC unexpectedly passed (invariant ${inv} is not falsifiable!)"
    cat "$out"
    exit 1
  fi
  if [[ $rc -ne $TLC_EXIT_SAFETY_VIOLATION ]]; then
    echo "FAIL mutant ${base_name}: expected TLC safety violation exit ${TLC_EXIT_SAFETY_VIOLATION}, got ${rc} (parse/syntax/config/runtime error)"
    cat "$out"
    exit 1
  fi
  if grep -qE "Parsing or semantic analysis failed|Semantic errors:|Lexical error|Parse error|Syntax error" "$out"; then
    echo "FAIL mutant ${base_name}: TLC reported parse/syntax error:"
    cat "$out"
    exit 1
  fi
  if ! grep -qE "^Error: Invariant ${inv} is violated(\.| by the initial state:)" "$out"; then
    echo "FAIL mutant ${base_name}: TLC exited ${rc}, but did not violate expected invariant ${inv}:"
    grep -E "Error:|Invariant" "$out" || cat "$out"
    exit 1
  fi
  echo "PASS mutant ${base_name}: rejected by Invariant ${inv} (exit ${rc})"
done < "$expected_file"

echo "=== Step 3: Verify exported model tables have zero drift ==="
tdir="$WORK_DIR/tables"
mkdir -p "$tdir/meta"
cp "$SCRIPT_DIR"/*.tla "$SCRIPT_DIR"/*.cfg "$tdir/"
export_out="$tdir/export.out"
set +e
run_tlc "$export_out" -workers 1 -deadlock -metadir "$tdir/meta" \
  -config "$tdir/ExportTables.cfg" "$tdir/ExportTables.tla"
rc=$?
set -e
if [[ $rc -eq 124 || $rc -eq 137 ]]; then
  echo "FAIL ExportTables: TLC timed out after ${TLC_TIMEOUT}s (exit ${rc})"
  cat "$export_out"
  exit 1
fi
if [[ $rc -ne 0 ]]; then
  echo "FAIL ExportTables: TLC exited with status ${rc}"
  cat "$export_out"
  exit 1
fi
if ! grep -Fq "Model checking completed. No error has been found." "$export_out"; then
  echo "FAIL ExportTables did not complete cleanly:"
  cat "$export_out"
  exit 1
fi
sed -n 's/^"\(ADMIT|.*\)"$/\1/p; s/^"\(MAYASK|.*\)"$/\1/p; s/^"\(FENCE|.*\)"$/\1/p; s/^"\(KEYFOR|.*\)"$/\1/p; s/^"\(MIGRATE|.*\)"$/\1/p' "$export_out" \
  | LC_ALL=C sort > "$tdir/generated.txt"

if ! diff -u "$SCRIPT_DIR/tables/model_tables.txt" "$tdir/generated.txt"; then
  echo "FAIL: proof/tla/tables/model_tables.txt drifted from TLA+ specs!"
  exit 1
fi
echo "PASS model tables: $(wc -l < "$tdir/generated.txt") rows match TLA+ specs exactly"
echo "ALL FORMAL VERIFICATION CHECKS PASSED (${#SPECS[@]} specs, ${mutant_count} killing mutants, 0 table drift)"
