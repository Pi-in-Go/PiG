# PiG Roam Parity Harness & Inventory

This directory tracks feature, layout, and behaviour parity between PiG Roam's stock web UI (`internal/runtime/plugins_p4.go`, `internal/runtime/web_entry.go`) and upstream `apps/p4`.

## Running Upstream `apps/p4` Locally for Side-by-Side Comparison

Keep a reusable startup script outside this repository (example path: `/tmp/example-parity/start-upstream-p4.sh`):

```bash
#!/usr/bin/env bash
# Usage: UPSTREAM_P4_REPO=/path/to/pi-monorepo ./start-upstream-p4.sh [port] [data_dir] [home_dir]
set -euo pipefail
REPO="${UPSTREAM_P4_REPO:?set UPSTREAM_P4_REPO to the upstream monorepo root}"
PORT="${1:-18910}"
DATA_DIR="${2:-/tmp/example-p4-data}"
HOME_DIR="${3:-/tmp/example-p4-home}"
mkdir -p "$DATA_DIR" "$HOME_DIR"
chmod 700 "$DATA_DIR"
cd "$REPO/apps/p4"
exec env HOME="$HOME_DIR" node --conditions=source --disable-warning=ExperimentalWarning src/bin.ts server --dir "$DATA_DIR" --port "$PORT"
```

Start PiG Roam in full isolation beside it using `--isolated-root` (example paths):

```bash
pig-roam server --isolated-root /tmp/example-pig-roam-iso --cwd /tmp/example-pig-roam-ws --port 18912
```

Capture dark/light × `1440×900` and `390×844` screenshots and DOM dumps against both servers for Home, Coding (empty and populated), and Admin.

## Admin Workbench vs Upstream Super Admin

PiG Roam's Admin view uses a multi-tab recursive split/tab `PaneLayout` workbench (introduced deliberately in commits `76d0ff8` and `9233e13` as Milestone 3/4 UX: drag-to-dock tabs, split panes, and middle-click close) covering Plugins, Providers & Models, Secrets, Backup, Sign-In, Control, Runtime Admin, Environments, Tools, Things, and Notes. Upstream `apps/p4` renders a single-column Super Admin tree + tab grid (`apps/p4/plugins/admin/admin-app.tsx`). Because PiG Roam's multi-tab workbench is a deliberate extension, pixel diffs on Admin (`8.8%–14.2%`) reflect that intentional layout divergence rather than a regression.
