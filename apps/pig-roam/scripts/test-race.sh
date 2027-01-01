#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
# Runs every Go test of the module with the race detector: ./scripts/test-race.sh
# internal/server's tests each start a whole server and mostly wait, one after another. They run in three parts at the
# same time, after the other packages; every test is in exactly one part.
set -euo pipefail
export GOWORK="${GOWORK:-off}"
cd "$(dirname "${BASH_SOURCE[0]}")/.."
if [[ -n ${PIG_ROAM_EXPECT_PIG:-} ]]; then
	pig=$(go list -m -f '{{.Dir}}' github.com/Pi-in-Go/PiG)
	if [[ $pig != "$PIG_ROAM_EXPECT_PIG" ]]; then
		echo "Expected PiG at $PIG_ROAM_EXPECT_PIG, got $pig" >&2
		exit 1
	fi
fi
parts=3

out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

# The CLI starts a full server in a child process and fleet times process-group cancellation. Keep their real deadlines independent of the other packages' race builds and plugin startups.
probes=(./internal/cli ./internal/fleet)
go list "${probes[@]}" ./internal/server >"$out/separate"
go test -count=1 -race "${probes[@]}"
go list ./... | grep -Fvx -f "$out/separate" | xargs go test -count=1 -race
go test -c -race -o "$out/server.test" ./internal/server
cd internal/server
"$out/server.test" -test.list '.*' | grep -E '^(Test|Fuzz|Example)' >"$out/all"
pids=()
for ((k = 0; k < parts; k++)); do
	awk -v k="$k" -v n="$parts" 'NR % n == k' "$out/all" >"$out/part$k"
	[ -s "$out/part$k" ] || { echo "part $k of internal/server has no tests" >&2; exit 1; }
	"$out/server.test" -test.count=1 -test.timeout 10m -test.run "^($(paste -sd'|' - <"$out/part$k"))\$" >"$out/log$k" 2>&1 &
	pids+=("$!")
done
failed=0
for ((k = 0; k < parts; k++)); do
	if wait "${pids[k]}"; then
		echo "ok   internal/server, part $((k + 1)) of $parts: $(wc -l <"$out/part$k" | tr -d ' ') tests"
	else
		failed=1
		echo "FAIL internal/server, part $((k + 1)) of $parts"
		cat "$out/log$k"
	fi
done
exit "$failed"
