# Compare PiG Roam with Pi Roam

Use the [root pin](../../../../.upstream/pin), not the tip of the upstream repository. From the PiG root, run `make upstream-mirror` and `make port-map-drift`. The [current file inventory](../../../../docs/parity/PORT_MAP_ROAM.md) distinguishes uncited files from known gaps. An inventory match does not mean the feature works.

## Run the same task on both applications

Use two empty data directories and the same synthetic input. Start the reference from a prepared [Pi checkout](https://github.com/earendil-works/pi/tree/main/apps/roam) at the pinned commit, with the Node version and dependencies its README requires. In a separate terminal, start PiG Roam with an isolated root. Keep both listeners on loopback.

```sh
# From the pinned Pi checkout
scratch=$(mktemp -d)
mkdir -m 700 "$scratch/home" "$scratch/data"
cd apps/roam
HOME="$scratch/home" node --conditions=source src/bin.ts server --dir "$scratch/data" --port 18910
```

```sh
# From the PiG checkout
scratch=$(mktemp -d)
mkdir -m 700 "$scratch/home" "$scratch/work"
cd apps/pig-roam
GOWORK=off go build -o "$scratch/pig-roam" ./cmd/pig-roam
HOME="$scratch/home" PIG_HOME="$scratch/home/pig" PI_HOME="$scratch/home/pi" PIG_CODING_AGENT_DIR="$scratch/home/pig/agent" PI_CODING_AGENT_DIR="$scratch/home/pi/agent" "$scratch/pig-roam" server --isolated-root "$scratch/instance" --cwd "$scratch/work" --port 18912
```

Compare what the user sees, operation order, errors, and state after restarting. For UI changes, use the same viewport, theme, data, and navigation state. Check desktop and phone widths. For a mismatch, keep the smallest failing input and verify the fix through the original entry point. Do not include sign-in links in screenshots or logs.

## What the checks establish

- `make portmap-check` checks the historical [file ledger](PORT_MAP.md), named declarations, the plugin interface inventory, and browser request registration. It does not run the named behavior tests.
- `make test-e2e` exercises the installed browser flows against the PiG Roam server. It does not compare those flows with Pi or verify native window controls.
- [Recorded differences](DIVERGENCES.md) distinguish the implementation choices from the reference. A different rendering is not automatically an accepted difference.
