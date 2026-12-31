# PORT_MAP

Historical file map for Pi Roam 1.10.0. Keep this baseline for regression checks. Use the [current source map](../../../../docs/parity/PORT_MAP_ROAM.md) for the repository pin. Neither a file match nor a named test proves runtime behavior.

- **Upstream pin:** `earendil-works/pi` `v1.10.0` (`23b38e60d3506a7fefc2b31db65e680f4d7a8350`)
- **Scope:** Every non-test source file under `apps/p4/` at `v1.10.0` (`1,193` files, zero duplicates).
- **Status legend:** `✅` ported · `🟡` partial · `⬜` unported · `n/a` not applicable / host-provided (see `docs/parity/DIVERGENCES.md`).
- **Verification:** Validated by `python3 scripts/check-portmap.py` (`make portmap-check`) and `porter portmap-check --repo . --file proof/portmap.json`.

## Summary

- **Total upstream `apps/p4` non-test files (`v1.10.0`):** 1193
- **Status breakdown:** `✅` 975 · `🟡` 58 · `⬜` 0 · `n/a` 160

## `apps/p4/bench/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/bench/apply.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/archive.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/backup.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/codemode.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/compare/checkout.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/compare/compare.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/compare/process.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/compare/report.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/compare/verdict.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/environments.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/harness.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/lists.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/move.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/cmbench/contract.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/cmbench/plugin.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/cmbench/result.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/cmbench/server.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/cmbench/worker.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/gc/server.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/hbench/contract.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/hbench/plugin.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/hbench/server.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/hbench/worker.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/heap/server.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/worker-start/contract.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/worker-start/plugin.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/worker-start/server.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/worker-start/version.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/plugins/worker-start/worker.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/providers.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/route.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/runner.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/session-lists.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/sessions.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/skeleton.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/support/fleet.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/support/frame-script.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/support/launched.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/support/memory.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/support/result.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/support/stub.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/support/team.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/things.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |
| `apps/p4/bench/transcript.ts` | (benchmark harness; see DIVERGENCES.md) | n/a |

## `apps/p4/docs/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/docs/recipes/rc-counter/contract.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-counter/messages.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-counter/plugin.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-counter/server.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-counter/web.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-gauge/alarm.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-gauge/contract.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-gauge/messages.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-gauge/plugin.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-gauge/server.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-gauge/store.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-gauge/web.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-gauge/worker.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-ops/setup.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/contract-v2.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/contract.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/counting.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/messages.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/plugin.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/seen.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/server.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/store.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/tally-route.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/tally-settings.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/tally-view.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/web.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-tally/worker.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/badge.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/coding.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/contract.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/filing.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/hub-app.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/hub-route.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/invite-button.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/messages.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/move-board.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/new-notebook.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/overview.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/plugin.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/server.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/session-chip.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/sessions.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/store.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/team-board.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/team-rows.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/team-settings.ts` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/web.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |
| `apps/p4/docs/recipes/rc-team/write-switches.tsx` | (upstream documentation; see DIVERGENCES.md) | n/a |

## `apps/p4/plugins/auth/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/auth/contract.server.ts` | `internal/roamauth/contract_server.go` | ✅ |
| `apps/p4/plugins/auth/contract.ts` | `internal/roamauth/contract.go` | ✅ |
| `apps/p4/plugins/auth/contract.web.ts` | `internal/roamauth/contract_web.go` | ✅ |
| `apps/p4/plugins/auth/credential-sign-ins.ts` | `internal/roamauth/credential_sign_ins.go`, `internal/providers/credential_sign_ins.go` | ✅ |
| `apps/p4/plugins/auth/messages.ts` | `internal/roamauth/messages.go`, `internal/roamauth/pi_ai_texts.go` | ✅ |
| `apps/p4/plugins/auth/oauth-returns.ts` | `internal/roamauth/oauth_returns.go`, `internal/providers/auth_errors.go` | ✅ |
| `apps/p4/plugins/auth/plugin.ts` | `internal/roamauth/plugin.go` | ✅ |
| `apps/p4/plugins/auth/server.ts` | `internal/roamauth/server.go`, `internal/server/slice7_api.go` | ✅ |
| `apps/p4/plugins/auth/sign-in-form.tsx` | `internal/runtime/roamgui/auth_providers/sign_in_form.ts`, `internal/runtime/roam_gui_auth_providers.go`, `internal/runtime/plugins_roam_platform.go` | 🟡 |
| `apps/p4/plugins/auth/web.tsx` | `internal/runtime/roamgui/auth_providers/web.ts`, `internal/runtime/roam_gui_auth_providers.go`, `internal/runtime/plugins_roam_platform.go` | 🟡 |

## `apps/p4/plugins/backup/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/backup/backup-settings.tsx` | `internal/runtime/plugins_roam_ops.go`, `internal/runtime/session_defaults_notes.go`, `internal/server/session_defaults_notes.go` | ✅ |
| `apps/p4/plugins/backup/catch-up.ts` | `internal/backup/contract.go`, `internal/backup/server.go`, `internal/backup/store.go` | ✅ |
| `apps/p4/plugins/backup/chunked-remote.ts` | `internal/roambackup/chunked_remote.go` | ✅ |
| `apps/p4/plugins/backup/commands.ts` | `internal/roambackup/commands.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/plugins/backup/contract.ts` | `internal/backup/contract.go`, `internal/runtime/plugins_roam_ops.go` | ✅ |
| `apps/p4/plugins/backup/contract.web.ts` | `internal/roambackup/contract_web.go` | ✅ |
| `apps/p4/plugins/backup/deletions.ts` | `internal/backup/server.go` | ✅ |
| `apps/p4/plugins/backup/device.ts` | `internal/backup/store.go` | ✅ |
| `apps/p4/plugins/backup/folder.ts` | `internal/backup/targets.go` | ✅ |
| `apps/p4/plugins/backup/messages.ts` | `internal/roambackup/messages.go` | ✅ |
| `apps/p4/plugins/backup/onboarding.ts` | `internal/roambackup/onboarding.go` | ✅ |
| `apps/p4/plugins/backup/own.ts` | `internal/roambackup/own.go` | ✅ |
| `apps/p4/plugins/backup/pause.ts` | `internal/backup/pause.go` | ✅ |
| `apps/p4/plugins/backup/plugin.ts` | `internal/roambackup/plugin.go`, `internal/runtime/plugins_roam_ops.go` | ✅ |
| `apps/p4/plugins/backup/radius-remote.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/backup/radius.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/backup/restore-card.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/backup-restore-card.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go` | ✅ |
| `apps/p4/plugins/backup/restore.ts` | `internal/backup/restore.go`, `internal/runtime/backup_ops.go` | ✅ |
| `apps/p4/plugins/backup/server-backup.ts` | `internal/backup/server.go` | ✅ |
| `apps/p4/plugins/backup/server.ts` | `internal/roambackup/server.go`, `internal/backup/server.go`, `internal/runtime/session_defaults_notes.go` | ✅ |
| `apps/p4/plugins/backup/store-uploads.ts` | `internal/roambackup/store_uploads.go` | ✅ |
| `apps/p4/plugins/backup/store.ts` | `internal/backup/store.go`, `internal/runtime/backup_ops.go` | ✅ |
| `apps/p4/plugins/backup/streamed-upload.ts` | `internal/roambackup/streamed_upload.go` | ✅ |
| `apps/p4/plugins/backup/targets.ts` | `internal/backup/targets.go` | ✅ |
| `apps/p4/plugins/backup/uploader.ts` | `internal/roambackup/uploader.go` | ✅ |
| `apps/p4/plugins/backup/uploads.ts` | `internal/backup/uploads.go` | ✅ |
| `apps/p4/plugins/backup/web.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/backup-panel.ts`, `internal/runtime/roamgui/mcp_ssh_backup/web.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go`, `internal/runtime/plugins_roam_ops.go` | 🟡 |
| `apps/p4/plugins/backup/worker.ts` | `internal/backup/uploader.go` | ✅ |

## `apps/p4/plugins/chrome/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/chrome/account-menu.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/chrome/app-switcher.tsx` | `internal/runtime/roamgui/chrome_shell/app-switcher.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/app-tiles.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/chrome/chip-state.ts` | `internal/chrome/chip_state.go` | ✅ |
| `apps/p4/plugins/chrome/chrome-menu.tsx` | `internal/runtime/roamgui/chrome_shell/chrome-menu.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/compact-tip.tsx` | `internal/runtime/roamgui/chrome_shell/compact-tip.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/connection.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/chrome/contract.web.ts` | `internal/chrome/contract_web.go` | ✅ |
| `apps/p4/plugins/chrome/corner-button.tsx` | `internal/runtime/roamgui/chrome_shell/corner-button.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/entry-positions.ts` | `internal/chrome/entry_positions.go` | ✅ |
| `apps/p4/plugins/chrome/entry-scroll.ts` | `internal/chrome/entry_scroll.go` | ✅ |
| `apps/p4/plugins/chrome/frame.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/chrome/hold-boundary.tsx` | `internal/runtime/roamgui/chrome_shell/hold-boundary.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/language-preference.ts` | `internal/chrome/preferences.go`, `internal/server/prompt_sources_preferences.go` | ✅ |
| `apps/p4/plugins/chrome/language.tsx` | `internal/runtime/roamgui/chrome_shell/language.ts`, `internal/runtime/roam_gui_chrome_shell.go`, `internal/runtime/web_entry.go`, `internal/server/prompt_sources_preferences.go` | ✅ |
| `apps/p4/plugins/chrome/me-page.tsx` | `internal/runtime/web_entry.go`, `internal/server/people_whomay_signin.go` | ✅ |
| `apps/p4/plugins/chrome/messages.ts` | `internal/chrome/messages.go` | ✅ |
| `apps/p4/plugins/chrome/page-sheets.tsx` | `internal/runtime/roamgui/chrome_shell/page-sheets.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/person-initial.tsx` | `internal/runtime/roamgui/chrome_shell/person-initial.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/phone-bar.tsx` | `internal/runtime/roamgui/chrome_shell/phone-bar.ts`, `internal/runtime/roam_gui_chrome_shell.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/chrome/plugin.ts` | `internal/chrome/plugin.go` | ✅ |
| `apps/p4/plugins/chrome/plugins-chip.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/chrome/plugins-page.tsx` | `internal/runtime/roamgui/chrome_shell/plugins-page.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/preferences.ts` | `internal/chrome/preferences.go`, `internal/server/prompt_sources_preferences.go` | ✅ |
| `apps/p4/plugins/chrome/restore.ts` | `internal/chrome/restore.go` | ✅ |
| `apps/p4/plugins/chrome/server.ts` | `internal/chrome/server.go`, `internal/server/slice7_api.go` | ✅ |
| `apps/p4/plugins/chrome/shown-page.ts` | `internal/chrome/shown_page.go` | ✅ |
| `apps/p4/plugins/chrome/sign-out.ts` | `internal/chrome/sign_out.go`, `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/chrome/switcher.ts` | `internal/chrome/switcher.go` | ✅ |
| `apps/p4/plugins/chrome/target-title.tsx` | `internal/runtime/roamgui/chrome_shell/target-title.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/text-size.tsx` | `internal/runtime/roamgui/chrome_shell/text-size.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/theme.tsx` | `internal/runtime/roamgui/chrome_shell/theme.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/top-bar-slot.tsx` | `internal/runtime/roamgui/chrome_shell/top-bar-slot.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/plugins/chrome/top-bar.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/chrome/view-boundary.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/chrome/web.tsx` | `internal/runtime/roamgui/chrome_shell/web.ts`, `internal/runtime/roam_gui_chrome_shell.go` | 🟡 |

## `apps/p4/plugins/coding/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/coding/app-frame.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/coding/app-route.ts` | `internal/coding/app_route.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/coding/area-grid.ts` | `internal/coding/area_grid.go`, `internal/coding/panetree.go`, `internal/runtime/roamgui/chrome_shell/area-grid.ts` | ✅ |
| `apps/p4/plugins/coding/area-moves.ts` | `internal/coding/area_moves.go` | ✅ |
| `apps/p4/plugins/coding/coding-app.tsx` | `internal/runtime/roamgui/coding/coding-app.ts`, `internal/runtime/roam_gui_coding.go`, `internal/runtime/plugins_roam.go` | 🟡 |
| `apps/p4/plugins/coding/contract.ts` | `internal/coding/contract.go`, `internal/runtime/coding_projects.go`, `internal/server/coding_projects.go` | ✅ |
| `apps/p4/plugins/coding/contract.web.ts` | `internal/coding/contract_web.go` | ✅ |
| `apps/p4/plugins/coding/drag-gesture.ts` | `internal/coding/drag_gesture.go` | ✅ |
| `apps/p4/plugins/coding/empty.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/coding/fixtures/rail.ts` | (test fixture; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/coding/focus-header.tsx` | `internal/runtime/roamgui/coding/focus-header.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/main-header.tsx` | `internal/runtime/roamgui/coding/main-header.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/mark-read.ts` | `internal/coding/mark_read.go`, `internal/runtime/parity_contracts.go`, `internal/server/parity_contracts.go` | ✅ |
| `apps/p4/plugins/coding/messages.ts` | `internal/coding/messages.go` | ✅ |
| `apps/p4/plugins/coding/open-dialog.ts` | `internal/coding/open_dialog.go` | ✅ |
| `apps/p4/plugins/coding/place-picker.tsx` | `internal/runtime/roamgui/coding/place-picker.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/plugin.ts` | `internal/coding/plugin.go` | ✅ |
| `apps/p4/plugins/coding/project-make.tsx` | `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/coding/project-screen.tsx` | `internal/runtime/plugins_roam.go`, `internal/server/coding_projects.go` | ✅ |
| `apps/p4/plugins/coding/project.ts` | `internal/coding/project.go`, `internal/runtime/coding_projects.go`, `internal/server/coding_projects.go` | ✅ |
| `apps/p4/plugins/coding/rail-data.tsx` | `internal/runtime/roamgui/coding/rail-data.ts`, `internal/runtime/roam_gui_coding.go`, `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/coding/rail-dialogs.tsx` | `internal/runtime/roamgui/coding/rail-dialogs.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/rail-foot.tsx` | `internal/runtime/roamgui/coding/rail-foot.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/rail-menu.tsx` | `internal/runtime/roamgui/coding/rail-menu.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/rail-model.ts` | `internal/coding/rail_model.go` | ✅ |
| `apps/p4/plugins/coding/rail-row-view.tsx` | `internal/runtime/roamgui/coding/rail-row-view.ts`, `internal/runtime/roam_gui_coding.go`, `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/coding/rail-sections.tsx` | `internal/runtime/roamgui/coding/rail-sections.ts`, `internal/runtime/roam_gui_coding.go`, `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/coding/rail-swipe.ts` | `internal/coding/rail_swipe.go` | ✅ |
| `apps/p4/plugins/coding/rail-switches.ts` | `internal/coding/rail_switches.go` | ✅ |
| `apps/p4/plugins/coding/rail-view.tsx` | `internal/runtime/roamgui/coding/rail-view.ts`, `internal/runtime/roam_gui_coding.go`, `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/coding/rail-width.ts` | `internal/coding/rail_width.go` | ✅ |
| `apps/p4/plugins/coding/registries.ts` | `internal/coding/registries.go` | ✅ |
| `apps/p4/plugins/coding/server.ts` | `internal/coding/server.go`, `internal/server/slice7_api.go` | ✅ |
| `apps/p4/plugins/coding/session-area.tsx` | `internal/runtime/roamgui/coding/session-area.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/session-frame.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/coding/session-header.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/coding/session-here.tsx` | `internal/runtime/roamgui/coding/session-here.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/session-parts.ts` | `internal/coding/session_parts.go` | ✅ |
| `apps/p4/plugins/coding/session-rows.tsx` | `internal/runtime/roamgui/coding/session-rows.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/session-strip.tsx` | `internal/runtime/roamgui/coding/session-strip.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/session-things-rows.ts` | `internal/coding/session_things_rows.go` | ✅ |
| `apps/p4/plugins/coding/session-things.tsx` | `internal/runtime/roamgui/coding/session-things.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/settings-route.tsx` | `internal/runtime/roamgui/coding/settings-route.ts`, `internal/runtime/roam_gui_coding.go`, `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/coding/start-composer.tsx` | `internal/runtime/roamgui/coding/start-composer.ts`, `internal/runtime/roam_gui_coding.go` | ✅ |
| `apps/p4/plugins/coding/start.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/coding/starter.ts` | `internal/coding/starter.go`, `internal/runtime/coding_projects.go` | ✅ |
| `apps/p4/plugins/coding/thing-place.ts` | `internal/coding/thing_place.go` | ✅ |
| `apps/p4/plugins/coding/web.tsx` | `internal/runtime/roamgui/coding/web.ts`, `internal/runtime/roam_gui_coding.go`, `internal/runtime/plugins_roam.go` | 🟡 |
| `apps/p4/plugins/coding/worker.ts` | `internal/coding/worker.go` | ✅ |

## `apps/p4/plugins/control/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/control/agent-contract.ts` | `internal/control/agent_contract.go` | ✅ |
| `apps/p4/plugins/control/agent-plugins.ts` | `internal/control/agent_plugins.go` | ✅ |
| `apps/p4/plugins/control/answer.ts` | `internal/control/answer.go`, `internal/cli/cli.go` | ✅ |
| `apps/p4/plugins/control/cards.tsx` | `internal/runtime/roamgui/subagents_ops/control-cards.ts`, `internal/runtime/roam_gui_subagents_ops.go` | ✅ |
| `apps/p4/plugins/control/contract.ts` | `internal/control/contract.go`, `internal/harness/control/control.go` | ✅ |
| `apps/p4/plugins/control/messages.ts` | `internal/control/messages.go` | ✅ |
| `apps/p4/plugins/control/plugin.ts` | `internal/control/plugin.go` | ✅ |
| `apps/p4/plugins/control/plugins-object.ts` | `internal/control/plugins_object.go`, `internal/harness/control/control.go` | ✅ |
| `apps/p4/plugins/control/restart.ts` | `internal/control/restart.go` | ✅ |
| `apps/p4/plugins/control/server.ts` | `internal/control/server.go`, `internal/server/slice7_api.go` | ✅ |
| `apps/p4/plugins/control/tool-names.ts` | `internal/control/tool_names.go` | ✅ |
| `apps/p4/plugins/control/web.tsx` | `internal/runtime/roamgui/subagents_ops/web.ts`, `internal/runtime/roam_gui_subagents_ops.go` | 🟡 |
| `apps/p4/plugins/control/worker.ts` | `internal/control/worker.go` | ✅ |

## `apps/p4/plugins/environments/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/environments/contract.server.ts` | `internal/harness/environments/environments.go` | ✅ |
| `apps/p4/plugins/environments/contract.ts` | `internal/harness/environments/environments.go`, `internal/runtime/plugins_roam_platform.go` | ✅ |
| `apps/p4/plugins/environments/contract.web.ts` | `internal/environments/contract_web.go` | ✅ |
| `apps/p4/plugins/environments/contract.worker.ts` | `internal/harness/environments/environments.go` | ✅ |
| `apps/p4/plugins/environments/hosts.ts` | `internal/environments/hosts.go` | ✅ |
| `apps/p4/plugins/environments/keeper.ts` | `internal/environments/keeper.go` | ✅ |
| `apps/p4/plugins/environments/kept-terminals.ts` | `internal/environments/kept_terminals.go` | ✅ |
| `apps/p4/plugins/environments/local-mode.ts` | `internal/environments/local_mode.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/plugins/environments/machine-settings-parts.ts` | `internal/environments/machine_settings_parts.go` | ✅ |
| `apps/p4/plugins/environments/machines.ts` | `internal/harness/environments/environments.go` | ✅ |
| `apps/p4/plugins/environments/messages.ts` | `internal/environments/messages.go` | ✅ |
| `apps/p4/plugins/environments/node-process.ts` | `internal/environments/node_process.go`, `internal/environments/node_process_unix.go`, `internal/environments/node_process_windows.go` | ✅ |
| `apps/p4/plugins/environments/own.server.ts` | `internal/environments/own_server.go` | ✅ |
| `apps/p4/plugins/environments/plugin.ts` | `internal/environments/plugin.go`, `internal/runtime/plugins_roam_platform.go` | ✅ |
| `apps/p4/plugins/environments/server.ts` | `internal/harness/environments/environments.go`, `internal/runtime/plugins_roam_platform.go` | ✅ |
| `apps/p4/plugins/environments/this-device.ts` | `internal/environments/this_device.go` | ✅ |
| `apps/p4/plugins/environments/web.tsx` | `internal/runtime/roamgui/subagents_ops/environments-panel.ts`, `internal/runtime/roamgui/subagents_ops/web.ts`, `internal/runtime/roam_gui_subagents_ops.go`, `internal/runtime/plugins_roam_platform.go` | 🟡 |
| `apps/p4/plugins/environments/worker.ts` | `internal/harness/environments/environments.go` | ✅ |

## `apps/p4/plugins/files/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/files/answer.tsx` | `internal/runtime/roamgui/files_prompt/answer.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/files/attach.tsx` | `internal/runtime/roamgui/files_prompt/attach.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/files/attachments.ts` | `internal/files/attachments.go` | ✅ |
| `apps/p4/plugins/files/complete.ts` | `internal/files/complete.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/files/contract.ts` | `internal/files/contract.go` | ✅ |
| `apps/p4/plugins/files/contract.web.ts` | `internal/files/contract_web.go` | ✅ |
| `apps/p4/plugins/files/crumbs.tsx` | `internal/runtime/roamgui/files_prompt/crumbs.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/files/dotted.ts` | `internal/files/dotted.go` | ✅ |
| `apps/p4/plugins/files/download.ts` | `internal/files/containment.go`, `internal/server/files_download.go` | ✅ |
| `apps/p4/plugins/files/file-expansion.ts` | `internal/files/file_expansion.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/files/file-index.ts` | `internal/files/file_index.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/files/file-link.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/files/file-mention-web.tsx` | `internal/runtime/roamgui/files_prompt/mentions.ts`, `internal/runtime/roam_gui_files_prompt.go`, `internal/runtime/web_entry.go` | 🟡 |
| `apps/p4/plugins/files/file-mention.ts` | `internal/files/contract.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/files/file-open.ts` | `internal/files/file_open.go` | ✅ |
| `apps/p4/plugins/files/file-pane.tsx` | `internal/runtime/roamgui/files_prompt/file_view.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/files/file-path.ts` | `internal/files/file_path.go` | ✅ |
| `apps/p4/plugins/files/file-preview.tsx` | `internal/runtime/roamgui/files_prompt/file_view.ts`, `internal/runtime/roam_gui_files_prompt.go`, `internal/runtime/web_entry.go`, `internal/server/files_download.go` | ✅ |
| `apps/p4/plugins/files/file-source.ts` | `internal/files/file_source.go`, `internal/files/file_path.go` | ✅ |
| `apps/p4/plugins/files/file-type.ts` | `internal/files/file_type.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/files/file-view.tsx` | `internal/runtime/roamgui/files_prompt/file_view.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/files/files-object.ts` | `internal/files/files_service.go` | ✅ |
| `apps/p4/plugins/files/files-pane.tsx` | `internal/runtime/roamgui/files_prompt/files_browser.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/files/files-rows.tsx` | `internal/runtime/roamgui/files_prompt/files_browser.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/files/files-tree.tsx` | `internal/runtime/roamgui/files_prompt/files_browser.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/files/folders.ts` | `internal/files/folders.go` | ✅ |
| `apps/p4/plugins/files/machine-files.ts` | `internal/files/machine_files.go` | ✅ |
| `apps/p4/plugins/files/media-viewer.tsx` | `internal/runtime/roamgui/files_prompt/viewers.ts`, `internal/runtime/roam_gui_files_prompt.go`, `internal/runtime/web_entry.go`, `internal/server/files_download.go` | 🟡 |
| `apps/p4/plugins/files/messages.ts` | `internal/files/messages.go` | ✅ |
| `apps/p4/plugins/files/own.ts` | `internal/files/contract_web.go` | ✅ |
| `apps/p4/plugins/files/page-viewer.tsx` | `internal/runtime/roamgui/files_prompt/viewers.ts`, `internal/runtime/roam_gui_files_prompt.go`, `internal/runtime/web_entry.go` | 🟡 |
| `apps/p4/plugins/files/pdf-viewer.tsx` | `internal/runtime/roamgui/files_prompt/viewers.ts`, `internal/runtime/roam_gui_files_prompt.go`, `internal/runtime/web_entry.go` | 🟡 |
| `apps/p4/plugins/files/picker.tsx` | `internal/runtime/roamgui/files_prompt/files_browser.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/files/picture-viewer.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/files/places.ts` | `internal/files/places.go` | ✅ |
| `apps/p4/plugins/files/plugin.ts` | `internal/files/contract.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/files/search.ts` | `internal/files/search.go`, `internal/server/shell_api_batch.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/files/send.ts` | `internal/files/uploads.go` | ✅ |
| `apps/p4/plugins/files/server.ts` | `internal/files/files_service.go`, `internal/server/files_download.go`, `internal/server/server.go`, `internal/server/shell_api_batch.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/files/size.ts` | `internal/files/size.go` | ✅ |
| `apps/p4/plugins/files/spot.ts` | `internal/files/spot.go` | ✅ |
| `apps/p4/plugins/files/start.ts` | `internal/files/start.go` | ✅ |
| `apps/p4/plugins/files/text-viewer.tsx` | `internal/runtime/roamgui/files_prompt/viewers.ts`, `internal/runtime/roam_gui_files_prompt.go`, `internal/runtime/web_entry.go`, `internal/server/server.go` | ✅ |
| `apps/p4/plugins/files/transfer.ts` | `internal/files/transfer.go` | ✅ |
| `apps/p4/plugins/files/upload-card.tsx` | `internal/runtime/roamgui/files_prompt/upload_card.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/files/upload.ts` | `internal/files/transfer.go` | ✅ |
| `apps/p4/plugins/files/uploads.ts` | `internal/files/uploads.go` | ✅ |
| `apps/p4/plugins/files/viewer-load.ts` | `internal/files/viewer_load.go` | ✅ |
| `apps/p4/plugins/files/viewer-pick.ts` | `internal/files/viewer_pick.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/files/web.tsx` | `internal/runtime/roamgui/files_prompt/web.ts`, `internal/runtime/roam_gui_files_prompt.go`, `internal/runtime/plugins_roam_workspace.go`, `internal/runtime/web_entry.go` | 🟡 |
| `apps/p4/plugins/files/worker.ts` | `internal/files/worker.go` | ✅ |

## `apps/p4/plugins/harness/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/harness/again-when.ts` | `internal/harness/parts_helpers.go` | ✅ |
| `apps/p4/plugins/harness/agent-make.ts` | `internal/roamharness/agent_make.go` | ✅ |
| `apps/p4/plugins/harness/agent-parts.ts` | `internal/harness/agent_parts.go` | ✅ |
| `apps/p4/plugins/harness/agent-tools.ts` | `internal/roamharness/agent_tools.go` | ✅ |
| `apps/p4/plugins/harness/codemode.ts` | `internal/harness/codemode.go` | ✅ |
| `apps/p4/plugins/harness/compose.ts` | `internal/roamharness/compose.go` | ✅ |
| `apps/p4/plugins/harness/contract.ts` | `internal/harness/contract.go`, `internal/runtime/durable_ops.go`, `internal/runtime/providers_ops.go` | ✅ |
| `apps/p4/plugins/harness/contract.worker.ts` | `internal/harness/contract_worker.go`, `internal/runtime/plugins_roam.go`, `internal/runtime/runtime.go` | ✅ |
| `apps/p4/plugins/harness/effects.ts` | `internal/harness/parts_helpers.go` | ✅ |
| `apps/p4/plugins/harness/follow.ts` | `internal/roamharness/follow.go` | ✅ |
| `apps/p4/plugins/harness/get-thing.ts` | `internal/roamharness/get_thing.go` | ✅ |
| `apps/p4/plugins/harness/given-waits.ts` | `internal/roamharness/given_waits.go` | ✅ |
| `apps/p4/plugins/harness/harness-part.ts` | `internal/roamharness/harness_part.go` | ✅ |
| `apps/p4/plugins/harness/installed-tool.ts` | `internal/harness/parts_helpers.go` | ✅ |
| `apps/p4/plugins/harness/installs.ts` | `internal/harness/installs.go` | ✅ |
| `apps/p4/plugins/harness/messages.ts` | `internal/roamharness/messages.go` | ✅ |
| `apps/p4/plugins/harness/open-card.tsx` | `internal/runtime/roamgui/subagents_ops/harness-cards.ts`, `internal/runtime/roam_gui_subagents_ops.go` | ✅ |
| `apps/p4/plugins/harness/open-shown.ts` | `internal/roamharness/open_shown.go` | ✅ |
| `apps/p4/plugins/harness/open-tool.ts` | `internal/roamharness/open_tool.go` | ✅ |
| `apps/p4/plugins/harness/own.ts` | `internal/roamharness/own.go` | ✅ |
| `apps/p4/plugins/harness/pair.ts` | `internal/roamharness/pair.go` | ✅ |
| `apps/p4/plugins/harness/plugin.ts` | `internal/roamharness/plugin.go`, `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/harness/remove-card.ts` | `internal/roamharness/remove_card.go` | ✅ |
| `apps/p4/plugins/harness/remove-tool.ts` | `internal/roamharness/remove_tool.go` | ✅ |
| `apps/p4/plugins/harness/rename-card.ts` | `internal/roamharness/rename_card.go` | ✅ |
| `apps/p4/plugins/harness/rename-tool.ts` | `internal/roamharness/rename_tool.go` | ✅ |
| `apps/p4/plugins/harness/reply.ts` | `internal/roamharness/reply.go` | ✅ |
| `apps/p4/plugins/harness/runtime.ts` | `internal/harness/runtime.go`, `internal/runtime/durable_ops.go`, `internal/runtime/runtime.go`, `internal/runtime/workers.go` | ✅ |
| `apps/p4/plugins/harness/senders.ts` | `internal/harness/parts_helpers.go` | ✅ |
| `apps/p4/plugins/harness/settings.ts` | `internal/harness/settings.go` | ✅ |
| `apps/p4/plugins/harness/thing-harness.ts` | `internal/roamharness/thing_harness.go` | ✅ |
| `apps/p4/plugins/harness/thing-parts.ts` | `internal/roamharness/thing_parts.go` | ✅ |
| `apps/p4/plugins/harness/thing-tools.ts` | `internal/roamharness/thing_tools.go` | ✅ |
| `apps/p4/plugins/harness/tool-allowlist.ts` | `internal/roamharness/tool_allowlist.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/plugins/harness/tool-names.ts` | `internal/roamharness/tool_names.go` | ✅ |
| `apps/p4/plugins/harness/waits.ts` | `internal/roamharness/waits.go` | ✅ |
| `apps/p4/plugins/harness/wakeups.ts` | `internal/harness/wakeups.go` | ✅ |
| `apps/p4/plugins/harness/web.tsx` | `internal/runtime/roamgui/subagents_ops/web.ts`, `internal/runtime/roam_gui_subagents_ops.go` | 🟡 |
| `apps/p4/plugins/harness/worker.ts` | `internal/roamharness/worker.go` | ✅ |

## `apps/p4/plugins/home/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/home/about-radius.tsx` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/home/contract.ts` | `internal/home/contract.go` | ✅ |
| `apps/p4/plugins/home/home-app.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/home/messages.ts` | `internal/home/messages.go` | ✅ |
| `apps/p4/plugins/home/plugin.ts` | `internal/home/plugin.go` | ✅ |
| `apps/p4/plugins/home/server.ts` | `internal/home/server.go`, `internal/server/slice7_api.go` | ✅ |
| `apps/p4/plugins/home/web.tsx` | `internal/runtime/plugins_roam.go` | ✅ |

## `apps/p4/plugins/host-bridge/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/host-bridge/controls.ts` | `internal/hostbridge/controls.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/host-bridge/frames.ts` | `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/host-bridge/handshake.ts` | `cmd/pig-roam-desktop/host_bridge.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/host-bridge/plugin.ts` | `internal/hostbridge/plugin.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/host-bridge/route.ts` | `cmd/pig-roam-desktop/host_bridge.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/host-bridge/safe-areas.ts` | `internal/hostbridge/safe_areas.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/host-bridge/server.ts` | `internal/signin/link_page.go` | ✅ |
| `apps/p4/plugins/host-bridge/signed-in.ts` | `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/host-bridge/signed-out.generated.ts` | `internal/signin/link_page.go` | ✅ |
| `apps/p4/plugins/host-bridge/signed-out.ts` | `internal/signin/link_page.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/host-bridge/spec/conformance.ts` | `internal/hostbridge/conformance.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/plugins/host-bridge/spec/fixture/build.ts` | `internal/hostbridge/fixture_build.go` | ✅ |
| `apps/p4/plugins/host-bridge/spec/fixture/shim-v1-web.ts` | `internal/hostbridge/fixture_shim.go` | ✅ |
| `apps/p4/plugins/host-bridge/spec/fixture/shim-v1.ts` | `internal/hostbridge/fixture_shim.go` | ✅ |
| `apps/p4/plugins/host-bridge/spec/fixture/stand-in-signed-out.ts` | `internal/hostbridge/fixture_standin.go` | ✅ |
| `apps/p4/plugins/host-bridge/spec/fixture/stand-in.ts` | `internal/hostbridge/fixture_standin.go` | ✅ |
| `apps/p4/plugins/host-bridge/spec/reference-host.ts` | `internal/hostbridge/reference_host.go` | ✅ |
| `apps/p4/plugins/host-bridge/spec/reference-window.ts` | `internal/hostbridge/reference_window.go` | ✅ |
| `apps/p4/plugins/host-bridge/spec/schemas.ts` | `internal/hostbridge/schemas.go` | ✅ |
| `apps/p4/plugins/host-bridge/spec/wire.ts` | `internal/hostbridge/wire.go` | ✅ |
| `apps/p4/plugins/host-bridge/transport.ts` | `internal/hostbridge/transport.go`, `cmd/pig-roam-desktop/host_bridge.go`, `cmd/pig-roam-desktop/main.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/host-bridge/web.tsx` | `internal/runtime/roamgui/subagents_ops/host-bridge-panel.ts`, `internal/runtime/roamgui/subagents_ops/web.ts`, `internal/runtime/roam_gui_subagents_ops.go`, `internal/runtime/plugins_roam_workspace.go` | 🟡 |

## `apps/p4/plugins/layout/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/layout/contract.web.ts` | `internal/layout/contract_web.go` | ✅ |
| `apps/p4/plugins/layout/grid-store.ts` | `internal/layout/grid_store.go` | ✅ |
| `apps/p4/plugins/layout/messages.ts` | `internal/layout/messages.go` | ✅ |
| `apps/p4/plugins/layout/pane-chips.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/layout/pane-drag.ts` | `internal/layout/pane_drag.go`, `internal/runtime/roamgui/chrome_shell/pane-grid.ts` | ✅ |
| `apps/p4/plugins/layout/pane-layout.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/layout/pane-splits.tsx` | `internal/runtime/roamgui/chrome_shell/pane-splits.ts`, `internal/runtime/roamgui/chrome_shell/pane-grid.ts`, `internal/runtime/roam_gui_chrome_shell.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/layout/plugin.ts` | `internal/layout/plugin.go` | ✅ |
| `apps/p4/plugins/layout/tab-bar.tsx` | `internal/runtime/roamgui/chrome_shell/pane-grid.ts`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/layout/tree.ts` | `internal/layout/tree.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/layout/web.tsx` | `internal/runtime/roamgui/chrome_shell/web.ts`, `internal/runtime/roam_gui_chrome_shell.go` | 🟡 |

## `apps/p4/plugins/login-import/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/login-import/contract.ts` | `internal/loginimport/contract.go` | ✅ |
| `apps/p4/plugins/login-import/contract.web.ts` | `internal/runtime/roamgui/auth_providers/login_import.ts`, `internal/runtime/roam_gui_auth_providers.go`, `internal/loginimport/contract_web.go` | ✅ |
| `apps/p4/plugins/login-import/env-follow.ts` | `internal/loginimport/env_follow.go` | ✅ |
| `apps/p4/plugins/login-import/env-variables.ts` | `internal/loginimport/env_variables.go`, `internal/server/providers_detected.go` | ✅ |
| `apps/p4/plugins/login-import/found.ts` | `internal/loginimport/found.go`, `internal/server/providers_detected.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/login-import/import-logins.tsx` | `internal/runtime/roamgui/auth_providers/login_import.ts`, `internal/runtime/roam_gui_auth_providers.go`, `internal/runtime/plugins_roam_platform.go` | 🟡 |
| `apps/p4/plugins/login-import/messages.ts` | `internal/loginimport/messages.go` | ✅ |
| `apps/p4/plugins/login-import/own.server.ts` | `internal/loginimport/own_server.go` | ✅ |
| `apps/p4/plugins/login-import/own.ts` | `internal/loginimport/own.go` | ✅ |
| `apps/p4/plugins/login-import/plugin.ts` | `internal/loginimport/plugin.go`, `internal/runtime/plugins_roam_platform.go` | ✅ |
| `apps/p4/plugins/login-import/server.ts` | `internal/loginimport/server.go`, `internal/server/providers_detected.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/login-import/sources.ts` | `internal/loginimport/sources.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/login-import/web.tsx` | `internal/runtime/roamgui/auth_providers/web.ts`, `internal/runtime/roam_gui_auth_providers.go`, `internal/runtime/plugins_roam_platform.go` | 🟡 |

## `apps/p4/plugins/mcp/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/mcp/code-mode-tools.ts` | `internal/mcp/code_mode_tools.go` | ✅ |
| `apps/p4/plugins/mcp/command-line.ts` | `internal/mcp/command_line.go` | ✅ |
| `apps/p4/plugins/mcp/connection.ts` | `internal/mcp/connection.go` | ✅ |
| `apps/p4/plugins/mcp/contract.server.ts` | `internal/mcp/contract_server.go` | ✅ |
| `apps/p4/plugins/mcp/contract.ts` | `internal/mcp/contract.go` | ✅ |
| `apps/p4/plugins/mcp/credential.ts` | `internal/mcp/credential.go` | ✅ |
| `apps/p4/plugins/mcp/file-config.ts` | `internal/mcp/file_config.go`, `internal/server/mcp_config.go` | ✅ |
| `apps/p4/plugins/mcp/file-server.ts` | `internal/mcp/file_server.go` | ✅ |
| `apps/p4/plugins/mcp/file-servers.ts` | `internal/mcp/file_servers.go` | ✅ |
| `apps/p4/plugins/mcp/file-status-object.ts` | `internal/mcp/file_status_object.go` | ✅ |
| `apps/p4/plugins/mcp/file-status.ts` | `internal/mcp/file_status.go` | ✅ |
| `apps/p4/plugins/mcp/file-tools.ts` | `internal/mcp/file_tools.go` | ✅ |
| `apps/p4/plugins/mcp/files-kind.ts` | `internal/mcp/files_kind.go` | ✅ |
| `apps/p4/plugins/mcp/files-settings.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/mcp-files-settings.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go` | 🟡 |
| `apps/p4/plugins/mcp/files-store.ts` | `internal/mcp/files_store.go` | ✅ |
| `apps/p4/plugins/mcp/mcp-server.ts` | `internal/mcp/mcp_server.go` | ✅ |
| `apps/p4/plugins/mcp/mcp-session.ts` | `internal/mcp/mcp_session.go` | ✅ |
| `apps/p4/plugins/mcp/messages.ts` | `internal/mcp/messages.go` | ✅ |
| `apps/p4/plugins/mcp/own.ts` | `internal/mcp/own.go` | ✅ |
| `apps/p4/plugins/mcp/plugin.ts` | `internal/mcp/plugin.go` | ✅ |
| `apps/p4/plugins/mcp/problems.ts` | `internal/mcp/problems.go` | ✅ |
| `apps/p4/plugins/mcp/server-make.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/mcp-server-make.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go` | 🟡 |
| `apps/p4/plugins/mcp/server-settings.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/mcp-server-settings.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go` | 🟡 |
| `apps/p4/plugins/mcp/server.ts` | `internal/mcp/server.go`, `internal/server/slice7_api.go` | ✅ |
| `apps/p4/plugins/mcp/sign-in-flow.ts` | `internal/mcp/sign_in_flow.go` | ✅ |
| `apps/p4/plugins/mcp/sign-in-http.ts` | `internal/mcp/sign_in_http.go` | ✅ |
| `apps/p4/plugins/mcp/sign-ins.ts` | `internal/mcp/sign_ins.go` | ✅ |
| `apps/p4/plugins/mcp/store.ts` | `internal/mcp/store.go` | ✅ |
| `apps/p4/plugins/mcp/transport-draft.ts` | `internal/mcp/transport_draft.go` | ✅ |
| `apps/p4/plugins/mcp/transport-fields.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/mcp-transport-fields.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go` | ✅ |
| `apps/p4/plugins/mcp/web.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/mcp-panel.ts`, `internal/runtime/roamgui/mcp_ssh_backup/web.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go`, `internal/runtime/plugins_roam_ops.go` | 🟡 |
| `apps/p4/plugins/mcp/worker.ts` | `internal/mcp/worker.go` | ✅ |

## `apps/p4/plugins/mentions/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/mentions/contract.ts` | `internal/mentions/contract.go` | ✅ |
| `apps/p4/plugins/mentions/contract.web.ts` | `internal/mentions/contract_web.go` | ✅ |
| `apps/p4/plugins/mentions/contract.worker.ts` | `internal/mentions/contract_worker.go` | ✅ |
| `apps/p4/plugins/mentions/expansion.ts` | `internal/mentions/expansion.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/mentions/mention-search.ts` | `internal/mentions/rank.go`, `internal/mentions/tokenizer.go`, `internal/server/slice6_api.go`, `internal/runtime/web_entry.go`, `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/mentions/mentions-object.ts` | `internal/mentions/expansion.go` | ✅ |
| `apps/p4/plugins/mentions/messages.ts` | `internal/mentions/messages.go` | ✅ |
| `apps/p4/plugins/mentions/own.web.ts` | `internal/mentions/contract_web.go` | ✅ |
| `apps/p4/plugins/mentions/party-web.tsx` | `internal/runtime/roamgui/files_prompt/mentions.ts`, `internal/runtime/roam_gui_files_prompt.go` | 🟡 |
| `apps/p4/plugins/mentions/party.ts` | `internal/mentions/sources.go` | ✅ |
| `apps/p4/plugins/mentions/plugin.ts` | `internal/mentions/contract.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/mentions/rank.ts` | `internal/mentions/rank.go` | ✅ |
| `apps/p4/plugins/mentions/section.ts` | `internal/mentions/expansion.go` | ✅ |
| `apps/p4/plugins/mentions/sent-value.ts` | `internal/mentions/sources.go` | ✅ |
| `apps/p4/plugins/mentions/thing-subject.ts` | `internal/mentions/contract.go` | ✅ |
| `apps/p4/plugins/mentions/things-type.ts` | `internal/mentions/sources.go` | ✅ |
| `apps/p4/plugins/mentions/things-web.ts` | `internal/mentions/sources.go` | ✅ |
| `apps/p4/plugins/mentions/web.tsx` | `internal/runtime/roamgui/files_prompt/mentions.ts`, `internal/runtime/roamgui/files_prompt/web.ts`, `internal/runtime/roam_gui_files_prompt.go`, `internal/runtime/web_entry.go`, `internal/runtime/plugins_roam.go` | 🟡 |
| `apps/p4/plugins/mentions/worker.ts` | `internal/mentions/worker.go` | ✅ |
| `apps/p4/plugins/mentions/workspace-web.ts` | `internal/mentions/sources.go` | ✅ |
| `apps/p4/plugins/mentions/workspace.ts` | `internal/mentions/sources.go` | ✅ |

## `apps/p4/plugins/notes/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/notes/contract.ts` | `internal/notes/contract.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/notes/messages.ts` | `internal/roamcore/plugin_notes_messages.go` | ✅ |
| `apps/p4/plugins/notes/notes-settings.tsx` | `internal/runtime/plugins_roam_workspace.go`, `internal/runtime/session_defaults_notes.go`, `internal/server/session_defaults_notes.go` | ✅ |
| `apps/p4/plugins/notes/notes-view.tsx` | `internal/runtime/roamgui/sessions_notes_tools/notes-view.ts`, `internal/runtime/roam_gui_sessions_notes_tools.go`, `internal/runtime/plugins_roam_workspace.go`, `internal/runtime/session_defaults_notes.go`, `internal/server/session_defaults_notes.go` | ✅ |
| `apps/p4/plugins/notes/plugin.ts` | `internal/roamcore/plugin_notes.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/notes/server.ts` | `internal/notes/server.go` | ✅ |
| `apps/p4/plugins/notes/store.ts` | `internal/notes/store.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/notes/web.tsx` | `internal/runtime/roamgui/sessions_notes_tools/web.ts`, `internal/runtime/roam_gui_sessions_notes_tools.go`, `internal/runtime/plugins_roam_workspace.go` | 🟡 |
| `apps/p4/plugins/notes/worker.ts` | `internal/notes/worker.go` | ✅ |

## `apps/p4/plugins/preferences/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/preferences/contract.server.ts` | `internal/preferences/contract_server.go` | ✅ |
| `apps/p4/plugins/preferences/contract.ts` | `internal/preferences/contract.go`, `internal/server/prompt_sources_preferences.go` | ✅ |
| `apps/p4/plugins/preferences/contract.web.ts` | `internal/preferences/contract_web.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/preferences/messages.ts` | `internal/preferences/messages.go` | ✅ |
| `apps/p4/plugins/preferences/plugin.ts` | `internal/preferences/plugin.go`, `internal/server/prompt_sources_preferences.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/preferences/server.ts` | `internal/preferences/server.go`, `internal/server/prompt_sources_preferences.go` | ✅ |
| `apps/p4/plugins/preferences/store.ts` | `internal/preferences/store.go`, `internal/server/prompt_sources_preferences.go` | ✅ |
| `apps/p4/plugins/preferences/web.tsx` | `internal/runtime/roamgui/auth_providers/preferences.ts`, `internal/runtime/roamgui/auth_providers/web.ts`, `internal/runtime/roam_gui_auth_providers.go`, `internal/preferences/contract_web.go`, `internal/runtime/web_entry.go` | 🟡 |

## `apps/p4/plugins/prompt/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/prompt/agents-files-form.tsx` | `internal/runtime/roamgui/files_prompt/prompt_forms.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/prompt/agents-files-found.ts` | `internal/prompt/agents_files_found.go`, `internal/server/prompt_sources_preferences.go` | ✅ |
| `apps/p4/plugins/prompt/agents-files-list.ts` | `internal/prompt/agents_files_list.go` | ✅ |
| `apps/p4/plugins/prompt/agents-files-object.ts` | `internal/prompt/agents_files_object.go` | ✅ |
| `apps/p4/plugins/prompt/agents-files-store.ts` | `internal/prompt/agents_files_store.go` | ✅ |
| `apps/p4/plugins/prompt/composer-place.tsx` | `internal/runtime/roamgui/files_prompt/prompt_forms.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/prompt/contract.ts` | `internal/prompt/contract.go` | ✅ |
| `apps/p4/plugins/prompt/found-search.ts` | `internal/prompt/found_search.go` | ✅ |
| `apps/p4/plugins/prompt/frontmatter.ts` | `internal/prompt/frontmatter.go` | ✅ |
| `apps/p4/plugins/prompt/held-switches.ts` | `internal/prompt/held_switches.go` | ✅ |
| `apps/p4/plugins/prompt/instructions-settings.tsx` | `internal/runtime/roamgui/files_prompt/prompt_forms.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/prompt/listed-location.ts` | `internal/prompt/listed_location.go` | ✅ |
| `apps/p4/plugins/prompt/loads.ts` | `internal/prompt/loads.go` | ✅ |
| `apps/p4/plugins/prompt/location-lists.ts` | `internal/prompt/location_lists.go` | ✅ |
| `apps/p4/plugins/prompt/machine-paths.ts` | `internal/prompt/machine_paths.go` | ✅ |
| `apps/p4/plugins/prompt/messages.ts` | `internal/prompt/messages.go` | ✅ |
| `apps/p4/plugins/prompt/offered.ts` | `internal/prompt/offered.go` | ✅ |
| `apps/p4/plugins/prompt/place-location.tsx` | `internal/runtime/roamgui/files_prompt/prompt_forms.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/prompt/plugin.ts` | `internal/prompt/plugin.go` | ✅ |
| `apps/p4/plugins/prompt/project-context.ts` | `internal/prompt/project_context.go`, `internal/server/prompt_sources_preferences.go` | ✅ |
| `apps/p4/plugins/prompt/server.ts` | `internal/prompt/server.go`, `internal/server/slice7_api.go` | ✅ |
| `apps/p4/plugins/prompt/skill-expansion.ts` | `internal/prompt/skill_expansion.go` | ✅ |
| `apps/p4/plugins/prompt/skill-file.ts` | `internal/prompt/skill_file.go` | ✅ |
| `apps/p4/plugins/prompt/skill-mention-web.tsx` | `internal/runtime/roamgui/files_prompt/prompt_forms.ts`, `internal/runtime/roam_gui_files_prompt.go` | 🟡 |
| `apps/p4/plugins/prompt/skill-mention.ts` | `internal/prompt/skill_mention.go` | ✅ |
| `apps/p4/plugins/prompt/skills-form.tsx` | `internal/runtime/roamgui/files_prompt/prompt_forms.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/prompt/skills-found.ts` | `internal/prompt/skills_found.go`, `internal/server/prompt_sources_preferences.go` | ✅ |
| `apps/p4/plugins/prompt/skills-held.ts` | `internal/prompt/skills_held.go` | ✅ |
| `apps/p4/plugins/prompt/skills-list.ts` | `internal/prompt/skills_list.go` | ✅ |
| `apps/p4/plugins/prompt/skills-object.ts` | `internal/prompt/skills_object.go` | ✅ |
| `apps/p4/plugins/prompt/skills-section.ts` | `internal/prompt/skills_section.go` | ✅ |
| `apps/p4/plugins/prompt/store.ts` | `internal/prompt/store.go` | ✅ |
| `apps/p4/plugins/prompt/switches-form.tsx` | `internal/runtime/roamgui/files_prompt/prompt_forms.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/prompt/switches-store.ts` | `internal/prompt/switches_store.go` | ✅ |
| `apps/p4/plugins/prompt/template-args.ts` | `internal/prompt/template_args.go` | ✅ |
| `apps/p4/plugins/prompt/template-completion.tsx` | `internal/runtime/roamgui/files_prompt/prompt_forms.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/prompt/template-file.ts` | `internal/prompt/template_file.go` | ✅ |
| `apps/p4/plugins/prompt/template-fill.ts` | `internal/prompt/template_fill.go` | ✅ |
| `apps/p4/plugins/prompt/templates-form.tsx` | `internal/runtime/roamgui/files_prompt/prompt_forms.ts`, `internal/runtime/roam_gui_files_prompt.go` | ✅ |
| `apps/p4/plugins/prompt/templates-found.ts` | `internal/prompt/templates_found.go`, `internal/server/prompt_sources_preferences.go` | ✅ |
| `apps/p4/plugins/prompt/templates-list.ts` | `internal/prompt/templates_list.go` | ✅ |
| `apps/p4/plugins/prompt/templates-object.ts` | `internal/prompt/templates_object.go` | ✅ |
| `apps/p4/plugins/prompt/web.tsx` | `internal/runtime/roamgui/files_prompt/web.ts`, `internal/runtime/roam_gui_files_prompt.go`, `internal/runtime/web_entry.go`, `internal/runtime/plugins_roam.go` | 🟡 |
| `apps/p4/plugins/prompt/worker.ts` | `internal/prompt/worker.go` | ✅ |

## `apps/p4/plugins/providers/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/providers/contract.server.ts` | `internal/providers/contract_server.go`, `internal/runtime/providers_ops.go` | ✅ |
| `apps/p4/plugins/providers/contract.ts` | `internal/roamproviders/contract.go`, `internal/providers/contract.go`, `internal/providers/credential_sign_ins.go`, `internal/providers/server.go` | ✅ |
| `apps/p4/plugins/providers/contract.web.ts` | `internal/roamproviders/contract_web.go` | ✅ |
| `apps/p4/plugins/providers/contract.worker.ts` | `internal/providers/contract_server.go` | ✅ |
| `apps/p4/plugins/providers/credential-flows.ts` | `internal/providers/credential_flows_and_account.go` | ✅ |
| `apps/p4/plugins/providers/env-logins.ts` | `internal/roamproviders/env_logins.go`, `internal/server/providers_detected.go`, `internal/runtime/plugins_roam_platform.go` | ✅ |
| `apps/p4/plugins/providers/held-provider.ts` | `internal/providers/worker.go` | ✅ |
| `apps/p4/plugins/providers/kinds.ts` | `internal/providers/kinds.go`, `internal/runtime/plugins_roam_platform.go` | ✅ |
| `apps/p4/plugins/providers/list-offers.ts` | `internal/roamproviders/list_offers.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/plugins/providers/messages.ts` | `internal/providers/messages.go` | ✅ |
| `apps/p4/plugins/providers/model-expansion.ts` | `internal/roamproviders/model_expansion.go` | ✅ |
| `apps/p4/plugins/providers/model-list.ts` | `internal/roamproviders/model_list.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/providers/model-mention-web.ts` | `internal/roamproviders/model_mention_web.go` | ✅ |
| `apps/p4/plugins/providers/model-mention.ts` | `internal/roamproviders/model_mention.go` | ✅ |
| `apps/p4/plugins/providers/model-offer.ts` | `internal/roamproviders/model_offer.go` | ✅ |
| `apps/p4/plugins/providers/model-picker.tsx` | `internal/runtime/roamgui/auth_providers/model_picker.ts`, `internal/runtime/roam_gui_auth_providers.go`, `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/providers/model-provider-account.ts` | `internal/providers/credential_flows_and_account.go` | ✅ |
| `apps/p4/plugins/providers/model-provider-models.ts` | `internal/roamproviders/model_provider_models.go` | ✅ |
| `apps/p4/plugins/providers/model-provider-settings.tsx` | `internal/runtime/roamgui/auth_providers/provider_settings.ts`, `internal/runtime/roam_gui_auth_providers.go`, `internal/runtime/plugins_roam_platform.go` | ✅ |
| `apps/p4/plugins/providers/model-provider-store.ts` | `internal/providers/model_provider_store.go`, `internal/runtime/providers_ops.go`, `internal/runtime/secrets_vault.go` | ✅ |
| `apps/p4/plugins/providers/model-provider.ts` | `internal/roamproviders/model_provider.go` | ✅ |
| `apps/p4/plugins/providers/models-in-use.ts` | `internal/providers/worker.go` | ✅ |
| `apps/p4/plugins/providers/own.server.ts` | `internal/roamproviders/own_server.go` | ✅ |
| `apps/p4/plugins/providers/own.ts` | `internal/roamproviders/own.go` | ✅ |
| `apps/p4/plugins/providers/plugin.ts` | `internal/roamproviders/plugin.go`, `internal/runtime/plugins_roam_platform.go` | ✅ |
| `apps/p4/plugins/providers/registries.ts` | `internal/providers/registries.go` | ✅ |
| `apps/p4/plugins/providers/return-focus.ts` | `internal/roamproviders/return_focus.go` | ✅ |
| `apps/p4/plugins/providers/search.ts` | `internal/providers/search.go` | ✅ |
| `apps/p4/plugins/providers/server.ts` | `internal/providers/server.go` | ✅ |
| `apps/p4/plugins/providers/session-models.ts` | `internal/roamproviders/session_models.go` | ✅ |
| `apps/p4/plugins/providers/sign-in-make.tsx` | `internal/runtime/roamgui/auth_providers/sign_in_make.ts`, `internal/runtime/roam_gui_auth_providers.go`, `internal/runtime/plugins_roam_platform.go` | 🟡 |
| `apps/p4/plugins/providers/tools.ts` | `internal/providers/worker.go` | ✅ |
| `apps/p4/plugins/providers/turns.ts` | `internal/providers/turns.go` | ✅ |
| `apps/p4/plugins/providers/web.tsx` | `internal/runtime/roamgui/auth_providers/web.ts`, `internal/runtime/roam_gui_auth_providers.go` | 🟡 |
| `apps/p4/plugins/providers/worker.ts` | `internal/providers/worker.go` | ✅ |

## `apps/p4/plugins/radius/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/radius/account-machines.tsx` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/account-remote.tsx` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/account-settings.tsx` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/account-switches.tsx` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/account.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/channel.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/commands.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/connector.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/contract.server.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/contract.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/enrollment-sheet.tsx` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/kept-thing.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/machine-channels.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/machine-connections.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/machine-settings.tsx` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/machine.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/machines.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/mcp-sync.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/messages.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/model-provider-settings.tsx` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/model-provider.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/models.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/oauth.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/own.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/owner.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/plugin.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/problem-notice.tsx` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/problems.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/provider-sync.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/radius-api.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/relay.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/relayed.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/remote-channel.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/remote-http.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/remote-link.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/remote-mark.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/remote-protocol.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/remote-sign-in.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/remote-socket.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/remote.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/server.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/sign-in.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/store.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/sync.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/targets.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/web.tsx` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/worker.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/radius/works.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |

## `apps/p4/plugins/runner/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/runner/local-runner.ts` | `internal/runner/local_runner.go` | ✅ |
| `apps/p4/plugins/runner/plugin.ts` | `internal/roamcore/plugin_runner.go`, `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/runner/server.ts` | `internal/runner/local_runner.go`, `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/runner/worker-process.ts` | `internal/runner/worker_process.go` | ✅ |
| `apps/p4/plugins/runner/worker.ts` | `internal/runner/local_runner.go`, `internal/runtime/workers.go` | ✅ |

## `apps/p4/plugins/secrets/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/secrets/contract.server.ts` | `internal/runtime/secrets_vault.go`, `internal/secrets/contract.go`, `internal/secrets/server.go` | ✅ |
| `apps/p4/plugins/secrets/contract.ts` | `internal/secrets/plugin.go` | ✅ |
| `apps/p4/plugins/secrets/encrypted-value-store.ts` | `internal/runtime/secrets_vault.go`, `internal/secrets/encrypted_value_store.go` | ✅ |
| `apps/p4/plugins/secrets/file-vault.ts` | `internal/runtime/secrets_vault.go`, `internal/secrets/file_vault.go` | ✅ |
| `apps/p4/plugins/secrets/messages.ts` | `internal/roamsecrets/messages.go`, `internal/secrets/errors.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/secrets/own.server.ts` | `internal/roamsecrets/own_server.go` | ✅ |
| `apps/p4/plugins/secrets/plugin.ts` | `internal/roamsecrets/plugin.go`, `internal/runtime/plugins_roam_platform.go` | ✅ |
| `apps/p4/plugins/secrets/secret-encryption.ts` | `internal/runtime/secrets_vault.go`, `internal/secrets/encryption.go` | ✅ |
| `apps/p4/plugins/secrets/server.ts` | `internal/roamsecrets/server.go`, `internal/secrets/contract.go`, `internal/secrets/server.go` | ✅ |
| `apps/p4/plugins/secrets/vault-backends.ts` | `internal/runtime/secrets_vault.go`, `internal/secrets/errors.go` | ✅ |
| `apps/p4/plugins/secrets/vault-migration.ts` | `internal/roamsecrets/vault_migration.go` | ✅ |
| `apps/p4/plugins/secrets/vault-selection.ts` | `internal/roamsecrets/vault_selection.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/plugins/secrets/web.ts` | `internal/roamsecrets/web.go`, `internal/runtime/plugins_roam_platform.go`, `internal/secrets/errors.go` | ✅ |

## `apps/p4/plugins/sessions/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/sessions/agent-conversation.ts` | `internal/sessions/worker_conversation.go` | ✅ |
| `apps/p4/plugins/sessions/agent-thing.ts` | `internal/sessions/server.go` | ✅ |
| `apps/p4/plugins/sessions/agent-things.ts` | `internal/roamsessions/agent_things.go` | ✅ |
| `apps/p4/plugins/sessions/choice-checks.ts` | `internal/sessions/choice_checks.go` | ✅ |
| `apps/p4/plugins/sessions/contract.server.ts` | `internal/sessions/contract.go` | ✅ |
| `apps/p4/plugins/sessions/contract.ts` | `internal/runtime/durable_ops.go`, `internal/server/server.go`, `internal/sessions/agent_thing.go`, `internal/sessions/contract.go`, `internal/sessions/own_agent.go`, `internal/sessions/worker_conversation.go` | ✅ |
| `apps/p4/plugins/sessions/contract.web.ts` | `internal/roamsessions/contract_web.go` | ✅ |
| `apps/p4/plugins/sessions/contract.worker.ts` | `internal/sessions/contract.go` | ✅ |
| `apps/p4/plugins/sessions/conversation-location.ts` | `internal/sessions/worker_conversation.go` | ✅ |
| `apps/p4/plugins/sessions/defaults-form.tsx` | `internal/runtime/plugins_roam.go`, `internal/runtime/session_defaults_notes.go`, `internal/server/session_defaults_notes.go` | ✅ |
| `apps/p4/plugins/sessions/defaults.ts` | `internal/sessions/defaults.go`, `internal/sessions/tables.go` | ✅ |
| `apps/p4/plugins/sessions/facts.ts` | `internal/sessions/facts.go` | ✅ |
| `apps/p4/plugins/sessions/first-login.tsx` | `internal/runtime/roamgui/sessions_notes_tools/first-login.ts`, `internal/runtime/roam_gui_sessions_notes_tools.go` | ✅ |
| `apps/p4/plugins/sessions/first-message-name.ts` | `internal/roamsessions/first_message_name.go` | ✅ |
| `apps/p4/plugins/sessions/follow-folder.ts` | `internal/runtime/session_defaults_notes.go`, `internal/server/session_defaults_notes.go` | ✅ |
| `apps/p4/plugins/sessions/holding.ts` | `internal/sessions/worker.go` | ✅ |
| `apps/p4/plugins/sessions/image-references.ts` | `internal/sessions/image_references.go` | ✅ |
| `apps/p4/plugins/sessions/image-size.ts` | `internal/roamsessions/image_size.go` | ✅ |
| `apps/p4/plugins/sessions/location-picker.tsx` | `internal/runtime/roamgui/sessions_notes_tools/location-picker.ts`, `internal/runtime/roam_gui_sessions_notes_tools.go` | ✅ |
| `apps/p4/plugins/sessions/location-sheet.tsx` | `internal/runtime/roamgui/sessions_notes_tools/location-sheet.ts`, `internal/runtime/roam_gui_sessions_notes_tools.go` | ✅ |
| `apps/p4/plugins/sessions/location-words.tsx` | `internal/runtime/roamgui/sessions_notes_tools/location-words.ts`, `internal/runtime/roam_gui_sessions_notes_tools.go` | ✅ |
| `apps/p4/plugins/sessions/messages.ts` | `internal/roamsessions/messages.go` | ✅ |
| `apps/p4/plugins/sessions/move-work.ts` | `internal/roamsessions/move_work.go` | ✅ |
| `apps/p4/plugins/sessions/naming.ts` | `internal/roamsessions/naming.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/plugins/sessions/nearest-defaults.ts` | `internal/runtime/session_defaults_notes.go` | ✅ |
| `apps/p4/plugins/sessions/own-agent.ts` | `internal/sessions/own_agent.go` | ✅ |
| `apps/p4/plugins/sessions/own.ts` | `internal/roamsessions/own.go` | ✅ |
| `apps/p4/plugins/sessions/pages.ts` | `internal/roamsessions/pages.go` | ✅ |
| `apps/p4/plugins/sessions/place.ts` | `internal/roamsessions/place.go` | ✅ |
| `apps/p4/plugins/sessions/plugin.ts` | `internal/roamsessions/plugin.go`, `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/sessions/presence.ts` | `internal/roamsessions/presence.go` | ✅ |
| `apps/p4/plugins/sessions/recent.ts` | `internal/roamsessions/recent.go` | ✅ |
| `apps/p4/plugins/sessions/references.ts` | `internal/sessions/references.go` | ✅ |
| `apps/p4/plugins/sessions/reporter.ts` | `internal/sessions/worker.go` | ✅ |
| `apps/p4/plugins/sessions/server.ts` | `internal/sessions/server.go` | ✅ |
| `apps/p4/plugins/sessions/session-access.ts` | `internal/runtime/workers.go`, `internal/sessions/session_access.go` | ✅ |
| `apps/p4/plugins/sessions/session-agent.ts` | `internal/roamsessions/session_agent.go` | ✅ |
| `apps/p4/plugins/sessions/session-location.tsx` | `internal/runtime/roamgui/sessions_notes_tools/session-location.ts`, `internal/runtime/roam_gui_sessions_notes_tools.go` | ✅ |
| `apps/p4/plugins/sessions/session-mark.tsx` | `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/sessions/session-tools.ts` | `internal/roamsessions/session_tools.go` | ✅ |
| `apps/p4/plugins/sessions/session-worker.ts` | `internal/roamsessions/session_worker.go` | ✅ |
| `apps/p4/plugins/sessions/session.ts` | `internal/sessions/session.go` | ✅ |
| `apps/p4/plugins/sessions/settings.ts` | `internal/sessions/worker.go` | ✅ |
| `apps/p4/plugins/sessions/start-location.ts` | `internal/sessions/choice_checks.go` | ✅ |
| `apps/p4/plugins/sessions/start-pass.ts` | `internal/sessions/start_pass.go` | ✅ |
| `apps/p4/plugins/sessions/start.ts` | `internal/roamsessions/start.go` | ✅ |
| `apps/p4/plugins/sessions/status.ts` | `internal/roamsessions/status.go` | ✅ |
| `apps/p4/plugins/sessions/stop.ts` | `internal/roamsessions/stop.go` | ✅ |
| `apps/p4/plugins/sessions/store.ts` | `internal/sessions/store.go` | ✅ |
| `apps/p4/plugins/sessions/sweep.ts` | `internal/sessions/start_pass.go` | ✅ |
| `apps/p4/plugins/sessions/tables.ts` | `internal/sessions/tables.go` | ✅ |
| `apps/p4/plugins/sessions/time-ago.ts` | `internal/roamsessions/time_ago.go` | ✅ |
| `apps/p4/plugins/sessions/tools.ts` | `internal/roamsessions/tools.go` | ✅ |
| `apps/p4/plugins/sessions/web.tsx` | `internal/runtime/roamgui/sessions_notes_tools/web.ts`, `internal/runtime/roam_gui_sessions_notes_tools.go`, `internal/runtime/plugins_roam.go` | 🟡 |
| `apps/p4/plugins/sessions/worker.ts` | `internal/sessions/worker.go` | ✅ |

## `apps/p4/plugins/shell-env/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/shell-env/contract.server.ts` | `internal/shellenv/contract_server.go` | ✅ |
| `apps/p4/plugins/shell-env/env-watch.ts` | `internal/shellenv/env_watch.go` | ✅ |
| `apps/p4/plugins/shell-env/login-shell-env.ts` | `internal/shellenv/login_shell_env.go`, `internal/shellenv/login_shell_env_unix.go`, `internal/shellenv/login_shell_env_windows.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/shell-env/plugin.ts` | `internal/shellenv/plugin.go`, `internal/server/providers_detected.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/shell-env/registry-watch.ts` | `internal/shellenv/registry_watch.go` | ✅ |
| `apps/p4/plugins/shell-env/server.ts` | `internal/shellenv/server.go`, `internal/server/providers_detected.go`, `internal/server/slice6_api.go` | ✅ |

## `apps/p4/plugins/sign-in/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/sign-in/browser-label.ts` | `internal/signin/browser_label.go` | ✅ |
| `apps/p4/plugins/sign-in/contract.server.ts` | `internal/signin/flow.go`, `internal/signin/providers.go`, `internal/signin/sign_ins.go` | ✅ |
| `apps/p4/plugins/sign-in/contract.ts` | `internal/runtime/plugins_roam_platform.go`, `internal/signin/contract.go` | ✅ |
| `apps/p4/plugins/sign-in/contract.web.ts` | `internal/roamsignin/contract_web.go` | ✅ |
| `apps/p4/plugins/sign-in/flow.ts` | `internal/signin/sign_ins.go` | ✅ |
| `apps/p4/plugins/sign-in/invite.ts` | `internal/signin/providers.go` | ✅ |
| `apps/p4/plugins/sign-in/link-page.ts` | `internal/signin/link_page.go` | ✅ |
| `apps/p4/plugins/sign-in/messages.ts` | `internal/roamsignin/messages.go` | ✅ |
| `apps/p4/plugins/sign-in/mine.ts` | `internal/roamsignin/mine.go` | ✅ |
| `apps/p4/plugins/sign-in/owner.ts` | `internal/runtime/runtime.go`, `internal/server/server.go`, `internal/signin/providers.go` | ✅ |
| `apps/p4/plugins/sign-in/people.ts` | `internal/roamsignin/people.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/plugins/sign-in/plugin.ts` | `internal/roamsignin/plugin.go`, `internal/runtime/plugins_roam_platform.go` | ✅ |
| `apps/p4/plugins/sign-in/providers.ts` | `internal/signin/providers.go` | ✅ |
| `apps/p4/plugins/sign-in/server.ts` | `internal/roamsignin/server.go`, `internal/signin/flow.go`, `internal/signin/sign_ins.go` | ✅ |
| `apps/p4/plugins/sign-in/sign-ins.ts` | `internal/signin/sign_ins.go` | ✅ |
| `apps/p4/plugins/sign-in/sign-out.ts` | `internal/signin/providers.go` | ✅ |
| `apps/p4/plugins/sign-in/web.ts` | `internal/roamsignin/web.go`, `internal/runtime/plugins_roam_platform.go` | ✅ |

## `apps/p4/plugins/ssh/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/ssh/access.ts` | `internal/ssh/access.go` | ✅ |
| `apps/p4/plugins/ssh/address-fields.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/ssh-address-fields.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go` | ✅ |
| `apps/p4/plugins/ssh/agent.ts` | `internal/ssh/agent.go` | ✅ |
| `apps/p4/plugins/ssh/askpass.ts` | `internal/ssh/askpass.go`, `internal/ssh/askpass_unix.go`, `internal/ssh/askpass_windows.go` | ✅ |
| `apps/p4/plugins/ssh/config-hosts.ts` | `internal/ssh/config_hosts.go`, `internal/server/ssh_hosts.go` | ✅ |
| `apps/p4/plugins/ssh/connector.ts` | `internal/ssh/connector.go` | ✅ |
| `apps/p4/plugins/ssh/contract.ts` | `internal/ssh/contract.go` | ✅ |
| `apps/p4/plugins/ssh/draft.ts` | `internal/ssh/draft.go` | ✅ |
| `apps/p4/plugins/ssh/fingerprint.ts` | `internal/ssh/fingerprint.go` | ✅ |
| `apps/p4/plugins/ssh/host-connections.ts` | `internal/ssh/host_connections.go` | ✅ |
| `apps/p4/plugins/ssh/managed-key.ts` | `internal/ssh/managed_key.go` | ✅ |
| `apps/p4/plugins/ssh/master.ts` | `internal/ssh/master.go`, `internal/ssh/master_unix.go`, `internal/ssh/master_windows.go` | ✅ |
| `apps/p4/plugins/ssh/messages.ts` | `internal/ssh/messages.go` | ✅ |
| `apps/p4/plugins/ssh/own.ts` | `internal/ssh/own.go` | ✅ |
| `apps/p4/plugins/ssh/plugin.ts` | `internal/ssh/plugin.go` | ✅ |
| `apps/p4/plugins/ssh/problems.ts` | `internal/ssh/problems.go` | ✅ |
| `apps/p4/plugins/ssh/route.ts` | `internal/ssh/route.go` | ✅ |
| `apps/p4/plugins/ssh/runtime.ts` | `internal/ssh/runtime.go` | ✅ |
| `apps/p4/plugins/ssh/server.ts` | `internal/ssh/server.go`, `internal/server/slice7_api.go` | ✅ |
| `apps/p4/plugins/ssh/sign-in-fields.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/ssh-sign-in-fields.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go` | 🟡 |
| `apps/p4/plugins/ssh/ssh-connection.ts` | `internal/ssh/ssh_connection.go` | ✅ |
| `apps/p4/plugins/ssh/ssh-host-make.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/ssh-host-make.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go` | 🟡 |
| `apps/p4/plugins/ssh/ssh-host-settings.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/ssh-host-settings.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go`, `internal/runtime/plugins_roam_ops.go` | 🟡 |
| `apps/p4/plugins/ssh/ssh-host.ts` | `internal/ssh/ssh_host.go`, `internal/server/ssh_hosts.go` | ✅ |
| `apps/p4/plugins/ssh/staging.ts` | `internal/ssh/staging.go` | ✅ |
| `apps/p4/plugins/ssh/stale.ts` | `internal/ssh/stale.go`, `internal/ssh/stale_darwin.go`, `internal/ssh/stale_unix.go`, `internal/ssh/stale_windows.go` | ✅ |
| `apps/p4/plugins/ssh/store.ts` | `internal/ssh/store.go` | ✅ |
| `apps/p4/plugins/ssh/targets.ts` | `internal/ssh/targets.go` | ✅ |
| `apps/p4/plugins/ssh/test-panel.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/ssh-test-panel.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go` | 🟡 |
| `apps/p4/plugins/ssh/tester.ts` | `internal/ssh/tester.go`, `internal/server/ssh_hosts.go` | ✅ |
| `apps/p4/plugins/ssh/web.tsx` | `internal/runtime/roamgui/mcp_ssh_backup/ssh-panel.ts`, `internal/runtime/roamgui/mcp_ssh_backup/web.ts`, `internal/runtime/roam_gui_mcp_ssh_backup.go`, `internal/runtime/plugins_roam_ops.go` | 🟡 |
| `apps/p4/plugins/ssh/worker.ts` | `internal/ssh/worker.go` | ✅ |

## `apps/p4/plugins/subagents/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/subagents/agent-list.tsx` | `internal/runtime/roamgui/subagents_ops/subagents-bar.ts`, `internal/runtime/roam_gui_subagents_ops.go` | ✅ |
| `apps/p4/plugins/subagents/agents.ts` | `internal/subagents/agents.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/plugins/subagents/card-words.ts` | `internal/subagents/card_words.go` | ✅ |
| `apps/p4/plugins/subagents/card.tsx` | `internal/runtime/roamgui/subagents_ops/subagents-bar.ts`, `internal/runtime/roam_gui_subagents_ops.go` | ✅ |
| `apps/p4/plugins/subagents/contract.ts` | `internal/subagents/contract.go` | ✅ |
| `apps/p4/plugins/subagents/contract.web.ts` | `internal/subagents/contract_web.go` | ✅ |
| `apps/p4/plugins/subagents/legacy.ts` | `internal/subagents/legacy.go` | ✅ |
| `apps/p4/plugins/subagents/messages.ts` | `internal/subagents/messages.go` | ✅ |
| `apps/p4/plugins/subagents/names.ts` | `internal/subagents/names.go` | ✅ |
| `apps/p4/plugins/subagents/orphans.ts` | `internal/subagents/orphans.go` | ✅ |
| `apps/p4/plugins/subagents/outcome.ts` | `internal/subagents/outcome.go` | ✅ |
| `apps/p4/plugins/subagents/plugin.ts` | `internal/subagents/plugin.go` | ✅ |
| `apps/p4/plugins/subagents/server.ts` | `internal/subagents/server.go` | ✅ |
| `apps/p4/plugins/subagents/subagent-title.tsx` | `internal/runtime/roamgui/subagents_ops/subagents-bar.ts`, `internal/runtime/roam_gui_subagents_ops.go` | ✅ |
| `apps/p4/plugins/subagents/subagents-bar.tsx` | `internal/runtime/roamgui/subagents_ops/subagents-bar.ts`, `internal/runtime/roam_gui_subagents_ops.go` | ✅ |
| `apps/p4/plugins/subagents/tasks.ts` | `internal/subagents/tasks.go`, `internal/subagents/host.go` | 🟡 |
| `apps/p4/plugins/subagents/tool.ts` | `internal/subagents/tool.go`, `internal/subagents/host.go` | 🟡 |
| `apps/p4/plugins/subagents/web.tsx` | `internal/runtime/roamgui/subagents_ops/web.ts`, `internal/runtime/roam_gui_subagents_ops.go` | 🟡 |
| `apps/p4/plugins/subagents/worker.ts` | `internal/subagents/worker.go`, `internal/subagents/host.go` | 🟡 |

## `apps/p4/plugins/terminals/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/terminals/attach-socket.ts` | `internal/server/terminal.go` | 🟡 |
| `apps/p4/plugins/terminals/attach.ts` | `internal/terminals/attach.go` | ✅ |
| `apps/p4/plugins/terminals/call-line.ts` | `internal/terminals/call_line.go` | ✅ |
| `apps/p4/plugins/terminals/color-levels.ts` | `internal/terminals/color_levels.go` | ✅ |
| `apps/p4/plugins/terminals/color-space.ts` | `internal/terminals/color_space.go` | ✅ |
| `apps/p4/plugins/terminals/contract.ts` | `internal/terminals/contract.go` | ✅ |
| `apps/p4/plugins/terminals/contract.web.ts` | `internal/server/static/terminal-pane.js`, `internal/server/server.go` | ✅ |
| `apps/p4/plugins/terminals/empty-pane.tsx` | `internal/runtime/roamgui/terminals_ui/empty-pane.ts`, `internal/runtime/roam_gui_terminals_ui.go` | ✅ |
| `apps/p4/plugins/terminals/ghostty-module.ts` | (JS/WASM glue; server-side Go binding; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/terminals/ghostty-wasm.ts` | (JS/WASM glue; server-side Go binding; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/terminals/ghostty.ts` | (JS/WASM glue; server-side Go binding; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/terminals/host.ts` | `internal/terminals/host.go`, `internal/server/terminal.go` | ✅ |
| `apps/p4/plugins/terminals/kept-tag.ts` | `internal/terminals/kept_tag.go` | ✅ |
| `apps/p4/plugins/terminals/key-row.tsx` | `internal/runtime/roamgui/terminals_ui/key-row.ts`, `internal/runtime/roam_gui_terminals_ui.go` | ✅ |
| `apps/p4/plugins/terminals/keyboard-input.ts` | `internal/server/static/terminal-input.js`, `internal/server/terminal_cells.go` | ✅ |
| `apps/p4/plugins/terminals/keys.ts` | `internal/terminals/keys.go` | ✅ |
| `apps/p4/plugins/terminals/list-width.ts` | `internal/server/static/terminal-pane.js`, `internal/server/terminal_cells.go` | ✅ |
| `apps/p4/plugins/terminals/location-words.ts` | `internal/terminals/location_words.go` | ✅ |
| `apps/p4/plugins/terminals/locations.ts` | `internal/terminals/locations.go` | ✅ |
| `apps/p4/plugins/terminals/machine-terminals-part.tsx` | `internal/runtime/roamgui/terminals_ui/machine-terminals-part.ts`, `internal/runtime/roam_gui_terminals_ui.go` | ✅ |
| `apps/p4/plugins/terminals/machine-terminals.ts` | `internal/terminals/machine_terminals.go` | ✅ |
| `apps/p4/plugins/terminals/messages.ts` | `internal/terminals/contract.go` | ✅ |
| `apps/p4/plugins/terminals/new-terminal.tsx` | `internal/runtime/roamgui/terminals_ui/new-terminal.ts`, `internal/runtime/roam_gui_terminals_ui.go` | ✅ |
| `apps/p4/plugins/terminals/output-pump.ts` | `internal/terminals/output_pump.go` | ✅ |
| `apps/p4/plugins/terminals/output-ring.ts` | `internal/terminals/output_ring.go` | ✅ |
| `apps/p4/plugins/terminals/output-wait.ts` | `internal/terminals/output_wait.go` | ✅ |
| `apps/p4/plugins/terminals/own.ts` | `internal/terminals/own.go` | ✅ |
| `apps/p4/plugins/terminals/pane-button.tsx` | `internal/runtime/roamgui/terminals_ui/pane-button.ts`, `internal/runtime/roam_gui_terminals_ui.go` | ✅ |
| `apps/p4/plugins/terminals/pane-controls.ts` | `internal/server/static/terminal-pane.js`, `internal/server/terminal.go` | ✅ |
| `apps/p4/plugins/terminals/plain-text.ts` | `internal/terminals/plain_text.go` | ✅ |
| `apps/p4/plugins/terminals/plugin.ts` | `internal/terminals/contract.go` | ✅ |
| `apps/p4/plugins/terminals/pointer-input.ts` | `internal/server/static/terminal-input.js`, `internal/terminals/terminal_mouse.go` | ✅ |
| `apps/p4/plugins/terminals/row-drawing.ts` | `internal/server/static/terminal-screen.js`, `internal/server/terminal_cells.go` | ✅ |
| `apps/p4/plugins/terminals/running.ts` | `internal/terminals/running.go` | ✅ |
| `apps/p4/plugins/terminals/screen-capture.ts` | `internal/terminals/screen_capture.go`, `internal/terminals/vt.go` | ✅ |
| `apps/p4/plugins/terminals/screen.ts` | `internal/server/static/terminal-screen.js`, `internal/server/terminal_cells.go` | ✅ |
| `apps/p4/plugins/terminals/selection-hold.ts` | `internal/server/static/terminal-input.js`, `internal/server/terminal_cells.go` | ✅ |
| `apps/p4/plugins/terminals/server.ts` | `internal/server/terminal.go`, `internal/server/terminal_cells.go`, `internal/terminals/tools_server.go` | 🟡 |
| `apps/p4/plugins/terminals/session-location.ts` | `internal/server/static/terminal-pane.js`, `internal/server/terminal.go` | ✅ |
| `apps/p4/plugins/terminals/socket-protocol.ts` | `internal/terminals/socket_protocol.go` | ✅ |
| `apps/p4/plugins/terminals/store.ts` | `internal/terminals/store.go` | ✅ |
| `apps/p4/plugins/terminals/terminal-footer.tsx` | `internal/runtime/roamgui/terminals_ui/terminal-footer.ts`, `internal/runtime/roam_gui_terminals_ui.go` | ✅ |
| `apps/p4/plugins/terminals/terminal-list.tsx` | `internal/runtime/roamgui/terminals_ui/terminal-list.ts`, `internal/runtime/roam_gui_terminals_ui.go` | ✅ |
| `apps/p4/plugins/terminals/terminal-mark.tsx` | `internal/runtime/roamgui/terminals_ui/terminal-mark.ts`, `internal/runtime/roam_gui_terminals_ui.go` | ✅ |
| `apps/p4/plugins/terminals/terminal-palette.ts` | `internal/terminals/terminal_palette.go` | ✅ |
| `apps/p4/plugins/terminals/terminal-route.ts` | `internal/terminals/terminal_route.go` | ✅ |
| `apps/p4/plugins/terminals/terminal-session.ts` | `internal/terminals/terminal_session.go` | ✅ |
| `apps/p4/plugins/terminals/terminal-switcher.tsx` | `internal/runtime/roamgui/terminals_ui/terminal-switcher.ts`, `internal/runtime/roam_gui_terminals_ui.go` | ✅ |
| `apps/p4/plugins/terminals/terminal-theme.ts` | `internal/terminals/terminal_theme.go` | 🟡 |
| `apps/p4/plugins/terminals/terminal-view.tsx` | `internal/runtime/roamgui/terminals_ui/terminal-view.ts`, `internal/runtime/roam_gui_terminals_ui.go`, `internal/runtime/plugins_roam_ops.go`, `internal/runtime/web_entry.go` | 🟡 |
| `apps/p4/plugins/terminals/terminals-object.ts` | `internal/terminals/terminals_object.go` | ✅ |
| `apps/p4/plugins/terminals/terminals-pane.tsx` | `internal/runtime/roamgui/terminals_ui/terminals-pane.ts`, `internal/runtime/roam_gui_terminals_ui.go`, `internal/runtime/plugins_roam_ops.go`, `internal/runtime/web_entry.go`, `skins/dsh/terminal.ts`, `skins/hermes/terminal.ts`, `skins/opencode/terminal.ts` | 🟡 |
| `apps/p4/plugins/terminals/tool-answers.ts` | `internal/terminals/tool_answers.go` | ✅ |
| `apps/p4/plugins/terminals/tool-cards.tsx` | `internal/runtime/roamgui/terminals_ui/tool-cards.ts`, `internal/runtime/roam_gui_terminals_ui.go` | ✅ |
| `apps/p4/plugins/terminals/tool-names.ts` | `internal/terminals/tool_names.go` | ✅ |
| `apps/p4/plugins/terminals/tool-text.ts` | `internal/terminals/tool_text.go` | ✅ |
| `apps/p4/plugins/terminals/tool-wait.ts` | `internal/terminals/tool_wait.go` | ✅ |
| `apps/p4/plugins/terminals/tools-object.ts` | `internal/terminals/tools_object.go` | ✅ |
| `apps/p4/plugins/terminals/tools.ts` | `internal/terminals/tools.go` | ✅ |
| `apps/p4/plugins/terminals/typed-change.ts` | `internal/terminals/typed_change.go` | ✅ |
| `apps/p4/plugins/terminals/unseen.ts` | `internal/terminals/unseen.go` | ✅ |
| `apps/p4/plugins/terminals/viewer.ts` | `internal/terminals/viewer.go`, `internal/terminals/vt.go` | ✅ |
| `apps/p4/plugins/terminals/web.tsx` | `internal/runtime/roamgui/terminals_ui/web.ts`, `internal/runtime/roam_gui_terminals_ui.go`, `internal/runtime/plugins_roam_ops.go` | 🟡 |
| `apps/p4/plugins/terminals/worker.ts` | `internal/terminals/worker.go` | ✅ |

## `apps/p4/plugins/things/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/things/add-offers.ts` | `internal/roamthings/plugin_add_offers.go` | ✅ |
| `apps/p4/plugins/things/add-people.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/add-thing.tsx` | `internal/runtime/plugins_roam_workspace.go`, `internal/runtime/web_entry.go`, `internal/server/move_workspace.go` | ✅ |
| `apps/p4/plugins/things/app-cannot-show.tsx` | `internal/runtime/roamgui/things/boundaries.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/contract.ts` | `internal/roamthings/plugin.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/things/debounced.ts` | `internal/roamthings/plugin_debounced.go` | ✅ |
| `apps/p4/plugins/things/error-line.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/from-label.tsx` | `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/things/group-view.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/hosted-view.tsx` | `internal/runtime/roamgui/things/boundaries.ts`, `internal/runtime/roam_gui_things.go`, `internal/runtime/web_entry.go` | 🟡 |
| `apps/p4/plugins/things/invite-dialog.tsx` | `internal/runtime/web_entry.go`, `internal/server/people_whomay_signin.go` | ✅ |
| `apps/p4/plugins/things/invite-preview.ts` | `internal/roamthings/plugin_invite_preview.go` | ✅ |
| `apps/p4/plugins/things/link-rows.tsx` | `internal/runtime/roamgui/things/sheets-and-links.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/make-group.tsx` | `internal/runtime/web_entry.go`, `internal/server/people_whomay_signin.go` | ✅ |
| `apps/p4/plugins/things/manage-dialog.tsx` | `internal/runtime/plugins_roam_workspace.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/move-dialog.tsx` | `internal/runtime/web_entry.go`, `internal/server/move_workspace.go` | ✅ |
| `apps/p4/plugins/things/moved-notice.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/not-available.tsx` | `internal/runtime/plugins_roam_ops.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/offers-hold.tsx` | `internal/runtime/roamgui/things/sheets-and-links.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/opens-with-choice.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/page-messages.ts` | `internal/roamthings/plugin_page_messages.go` | ✅ |
| `apps/p4/plugins/things/page-view.tsx` | `internal/runtime/roamgui/things/boundaries.ts`, `internal/runtime/roam_gui_things.go`, `internal/runtime/web_entry.go` | 🟡 |
| `apps/p4/plugins/things/party-label.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/party-picker.tsx` | `internal/runtime/web_entry.go`, `internal/server/people_whomay_signin.go` | ✅ |
| `apps/p4/plugins/things/people-lines.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/person-details.tsx` | `internal/runtime/web_entry.go`, `internal/server/people_whomay_signin.go` | ✅ |
| `apps/p4/plugins/things/person-manage.tsx` | `internal/runtime/roamgui/things/people.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/person-row.tsx` | `internal/runtime/roamgui/things/people.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/person-view.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/pi-overviews.tsx` | `internal/runtime/roamgui/things/people.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/pick-sheet.tsx` | `internal/runtime/roamgui/things/picker-shell.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/picker-shell.tsx` | `internal/runtime/roamgui/things/picker-shell.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/plugin.ts` | `internal/roamthings/plugin.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/things/private-choice.tsx` | `internal/runtime/roamgui/things/privacy-share.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/private-switch.tsx` | `internal/runtime/roamgui/things/privacy-share.ts`, `internal/runtime/roam_gui_things.go` | 🟡 |
| `apps/p4/plugins/things/row-sheet.tsx` | `internal/runtime/roamgui/things/row-sheet.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/rows.tsx` | `internal/runtime/roamgui/things/rows.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/settings-up.tsx` | `internal/runtime/roamgui/things/boundaries.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/settings-view.tsx` | `internal/runtime/plugins_roam_workspace.go`, `internal/runtime/web_entry.go`, `internal/server/move_workspace.go` | ✅ |
| `apps/p4/plugins/things/share-order.ts` | `internal/roamthings/plugin_share_order.go` | ✅ |
| `apps/p4/plugins/things/share-rows.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/share-ticks.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/share-why.tsx` | `internal/runtime/roamgui/things/privacy-share.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/share.ts` | `internal/roamthings/plugin_share.go` | ✅ |
| `apps/p4/plugins/things/sheet-frame.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/things/thing-row-sheet.tsx` | `internal/runtime/roamgui/things/row-sheet.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/thing-settings.tsx` | `internal/runtime/web_entry.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/things/thing-title.tsx` | `internal/runtime/roamgui/things/title-row.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/title-in-place.tsx` | `internal/runtime/roamgui/things/title-row.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/title-row.tsx` | `internal/runtime/roamgui/things/title-row.ts`, `internal/runtime/roam_gui_things.go` | ✅ |
| `apps/p4/plugins/things/web.tsx` | `internal/runtime/roamgui/things/panel.ts`, `internal/runtime/roamgui/things/web.ts`, `internal/runtime/roam_gui_things.go`, `internal/runtime/plugins_roam_workspace.go`, `internal/runtime/web_entry.go` | 🟡 |
| `apps/p4/plugins/things/workspace-settings.tsx` | `internal/runtime/web_entry.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |

## `apps/p4/plugins/tools/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/tools/agent-tools.ts` | `internal/roamcore/plugin_tools_agent.go` | ✅ |
| `apps/p4/plugins/tools/coding-cards.tsx` | `internal/runtime/roamgui/transcript/own-cards.ts`, `internal/runtime/web_entry.go`, `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/tools/coding-words.ts` | `internal/runtime/roamgui/transcript/own-cards.ts`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/tools/contract.ts` | `internal/harness/tools/tools.go`, `internal/runtime/things_tools_ops.go` | ✅ |
| `apps/p4/plugins/tools/messages.ts` | `internal/roamcore/plugin_tools_messages.go` | ✅ |
| `apps/p4/plugins/tools/plugin.ts` | `internal/roamcore/plugin_tools.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/tools/server.ts` | `internal/harness/tools/tools.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |
| `apps/p4/plugins/tools/switches.tsx` | `internal/runtime/roamgui/sessions_notes_tools/tools-switches.ts`, `internal/runtime/roam_gui_sessions_notes_tools.go` | ✅ |
| `apps/p4/plugins/tools/web.tsx` | `internal/runtime/roamgui/sessions_notes_tools/web.ts`, `internal/runtime/roam_gui_sessions_notes_tools.go`, `internal/runtime/plugins_roam_workspace.go` | 🟡 |
| `apps/p4/plugins/tools/worker.ts` | `internal/harness/tools/tools.go`, `internal/runtime/plugins_roam_workspace.go` | ✅ |

## `apps/p4/plugins/transcript/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/transcript/answer-chips.tsx` | `internal/runtime/roamgui/transcript/answer-chips.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/answer-markdown.tsx` | `internal/runtime/roamgui/transcript/answer-markdown.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/answer-mentions.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/arrivals.ts` | `internal/transcript/arrivals.go` | ✅ |
| `apps/p4/plugins/transcript/attach-drop.tsx` | `internal/runtime/roamgui/transcript/attach-drop.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/attachers.tsx` | `internal/runtime/roamgui/transcript/attachers.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/call-words.tsx` | `internal/runtime/roamgui/transcript/call-words.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/cards.ts` | `internal/transcript/cards.go` | ✅ |
| `apps/p4/plugins/transcript/chip-scopes.ts` | `internal/transcript/chip_scopes.go` | ✅ |
| `apps/p4/plugins/transcript/chips.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/codemode-card.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/composer-buttons.tsx` | `internal/runtime/roamgui/transcript/composer-buttons.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/composer-parts.ts` | `internal/transcript/composer_parts.go` | ✅ |
| `apps/p4/plugins/transcript/composer.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/content.ts` | `internal/transcript/content.go` | ✅ |
| `apps/p4/plugins/transcript/contract.ts` | `internal/transcript/plugin.go` | ✅ |
| `apps/p4/plugins/transcript/contract.web.ts` | `internal/transcript/contract_web.go`, `internal/runtime/plugins_roam.go` | 🟡 |
| `apps/p4/plugins/transcript/conversation-figures.ts` | `internal/transcript/conversation_figures.go`, `internal/runtime/roamgui/transcript/conversation-figures.ts` | ✅ |
| `apps/p4/plugins/transcript/conversation-model.ts` | `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/detail-picker.tsx` | `internal/runtime/roamgui/transcript/detail-picker.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/detail.ts` | `internal/transcript/plugin.go` | ✅ |
| `apps/p4/plugins/transcript/draft.ts` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/figures.tsx` | `internal/runtime/roamgui/transcript/figures.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/in-place.ts` | `internal/transcript/plugin.go` | ✅ |
| `apps/p4/plugins/transcript/known-mentions.ts` | `internal/transcript/known_mentions.go` | ✅ |
| `apps/p4/plugins/transcript/list/estimate.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/list/glide.ts` | `internal/transcript/plugin.go` | ✅ |
| `apps/p4/plugins/transcript/list/heights.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/list/layout.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/list/virtual-list.tsx` | `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/live-store.ts` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/mark-read.ts` | `internal/runtime/parity_contracts.go`, `internal/server/parity_contracts.go` | ✅ |
| `apps/p4/plugins/transcript/mention-chip.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/mention-marks.ts` | `internal/transcript/mention_marks.go` | ✅ |
| `apps/p4/plugins/transcript/message-labels.ts` | `internal/transcript/plugin.go` | ✅ |
| `apps/p4/plugins/transcript/message-sender.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/message-time.ts` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/messages.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/model-choice.ts` | `internal/transcript/model_choice.go` | ✅ |
| `apps/p4/plugins/transcript/named-mention.ts` | `internal/transcript/named_mention.go` | ✅ |
| `apps/p4/plugins/transcript/path-mentions.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/path-reader.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/plugin.ts` | `internal/transcript/plugin.go` | ✅ |
| `apps/p4/plugins/transcript/quote-text.ts` | `internal/transcript/quote_text.go`, `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/reveals.ts` | `internal/transcript/reveals.go` | ✅ |
| `apps/p4/plugins/transcript/row-cache.ts` | `internal/transcript/row_cache.go`, `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/rows.ts` | `internal/transcript/rows.go` | ✅ |
| `apps/p4/plugins/transcript/rows/activity-row.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/rows/answer-row.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/rows/call-row.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/rows/edge-row.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/rows/entry-row.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/rows/images.tsx` | `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/rows/live-rows.tsx` | `internal/runtime/durable_ops.go`, `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/rows/marker-row.tsx` | `internal/runtime/roamgui/transcript/rows/marker-row.ts`, `internal/runtime/roam_gui_transcript.go`, `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/rows/nested-row.tsx` | `internal/runtime/roamgui/transcript/rows/nested-row.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/rows/results-row.tsx` | `internal/runtime/roamgui/transcript/rows/results-row.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/rows/row-view.tsx` | `internal/runtime/roamgui/transcript/rows/row-view.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/rows/step-row.tsx` | `internal/runtime/roamgui/transcript/rows/step-row.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/rows/thought-row.tsx` | `internal/runtime/roamgui/transcript/rows/thought-row.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/rows/user-row.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/script-detail.tsx` | `internal/runtime/roamgui/transcript/script-detail.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/send-menu.tsx` | `internal/runtime/roamgui/transcript/send-menu.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/senders.ts` | `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/server.ts` | `internal/transcript/plugin.go`, `internal/server/slice7_api.go` | ✅ |
| `apps/p4/plugins/transcript/session-composer.tsx` | `internal/runtime/roamgui/transcript/session-composer.ts`, `internal/runtime/roam_gui_transcript.go`, `internal/runtime/plugins_roam.go` | 🟡 |
| `apps/p4/plugins/transcript/session-parts.ts` | `internal/transcript/session_parts.go` | ✅ |
| `apps/p4/plugins/transcript/session-view.tsx` | `internal/runtime/roamgui/transcript/session-view.ts`, `internal/runtime/roam_gui_transcript.go` | 🟡 |
| `apps/p4/plugins/transcript/shown.ts` | `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/stand-ins/timeline.tsx` | `internal/runtime/roamgui/transcript/stand-ins/timeline.ts`, `internal/runtime/roam_gui_transcript.go` | 🟡 |
| `apps/p4/plugins/transcript/steps-route.ts` | `internal/transcript/steps_route.go` | ✅ |
| `apps/p4/plugins/transcript/steps-shown.ts` | `internal/transcript/plugin.go` | ✅ |
| `apps/p4/plugins/transcript/steps-view.tsx` | `internal/runtime/roamgui/transcript/steps-view.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/streaming-steps.ts` | `internal/transcript/streaming_steps.go` | ✅ |
| `apps/p4/plugins/transcript/suggestions.tsx` | `internal/runtime/plugins_roam.go` | ✅ |
| `apps/p4/plugins/transcript/touch.ts` | `internal/transcript/plugin.go` | ✅ |
| `apps/p4/plugins/transcript/transcript-context.ts` | (React-only state; see DIVERGENCES.md) | n/a |
| `apps/p4/plugins/transcript/transcript-view.tsx` | `internal/runtime/plugins_roam.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/plugins/transcript/upload-notices.tsx` | `internal/runtime/roamgui/transcript/upload-notices.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |
| `apps/p4/plugins/transcript/uploads.ts` | `internal/transcript/uploads.go` | ✅ |
| `apps/p4/plugins/transcript/web.tsx` | `internal/runtime/roamgui/transcript/web.ts`, `internal/runtime/roam_gui_transcript.go`, `internal/runtime/plugins_roam.go` | 🟡 |
| `apps/p4/plugins/transcript/written-in.tsx` | `internal/runtime/roamgui/transcript/written-in.ts`, `internal/runtime/roam_gui_transcript.go` | ✅ |

## `apps/p4/plugins/translations-de/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/plugins/translations-de/catalogs.ts` | `internal/i18n/de/catalogs.go`, `internal/i18n/de/format.go`, `internal/server/slice6_api.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/auth.ts` | `internal/i18n/de/catalog_auth.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/backup.ts` | `internal/i18n/de/catalog_backup.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/chrome.ts` | `internal/i18n/de/catalog_chrome.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/coding.ts` | `internal/i18n/de/catalog_coding.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/control.ts` | `internal/i18n/de/catalog_control.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/environments.ts` | `internal/i18n/de/catalog_environments.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/files.ts` | `internal/i18n/de/catalog_files.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/harness.ts` | `internal/i18n/de/catalog_harness.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/home.ts` | `internal/i18n/de/catalog_home.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/layout.ts` | `internal/i18n/de/catalog_layout.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/login-import.ts` | `internal/i18n/de/catalog_login_import.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/mcp.ts` | `internal/i18n/de/catalog_mcp.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/mentions.ts` | `internal/i18n/de/catalog_mentions.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/notes.ts` | `internal/i18n/de/catalog_notes.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/preferences.ts` | `internal/i18n/de/catalog_preferences.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/prompt.ts` | `internal/i18n/de/catalog_prompt.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/providers.ts` | `internal/i18n/de/catalog_providers.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/radius.ts` | `internal/i18n/de/catalog_radius.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/secrets.ts` | `internal/i18n/de/catalog_secrets.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/sessions.ts` | `internal/i18n/de/catalog_sessions.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/sign-in.ts` | `internal/i18n/de/catalog_sign_in.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/ssh.ts` | `internal/i18n/de/catalog_ssh.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/subagents.ts` | `internal/i18n/de/catalog_subagents.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/terminals.ts` | `internal/i18n/de/catalog_terminals.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/things-page.ts` | `internal/i18n/de/catalog_things_page.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/things.ts` | `internal/i18n/de/catalog_things.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/tools.ts` | `internal/i18n/de/catalog_tools.go` | ✅ |
| `apps/p4/plugins/translations-de/catalogs/transcript.ts` | `internal/i18n/de/catalog_transcript.go` | ✅ |
| `apps/p4/plugins/translations-de/web.ts` | `internal/i18n/de/web.go`, `internal/server/slice6_api.go` | ✅ |

## `apps/p4/scripts/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/scripts/build-release.ts` | (upstream tooling; see DIVERGENCES.md) | n/a |
| `apps/p4/scripts/release-local.ts` | (upstream tooling; see DIVERGENCES.md) | n/a |
| `apps/p4/scripts/release-lock.ts` | (upstream tooling; see DIVERGENCES.md) | n/a |

## `apps/p4/src/`

| upstream | pig-roam | status |
|---|---|---|
| `apps/p4/src/api/v1/index.ts` | `internal/roamapi/index.go`, `internal/base/app.go`, `internal/runtime/runtime.go`, `internal/runtime/workers.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/src/api/v1/server.ts` | `internal/roamapi/server.go`, `internal/base/app.go`, `internal/base/registries.go`, `internal/runtime/workers.go` | ✅ |
| `apps/p4/src/api/v1/shared/agent-names.ts` | `internal/roamapi/agent_names.go` | ✅ |
| `apps/p4/src/api/v1/shared/check-value.ts` | `internal/roamapi/check_value.go` | ✅ |
| `apps/p4/src/api/v1/shared/control.ts` | `internal/roamapi/control.go` | ✅ |
| `apps/p4/src/api/v1/shared/described.ts` | `internal/roamapi/described.go` | ✅ |
| `apps/p4/src/api/v1/shared/ids.ts` | `internal/roamapi/ids.go` | ✅ |
| `apps/p4/src/api/v1/shared/plugin-state.ts` | `internal/roamapi/plugin_state.go` | ✅ |
| `apps/p4/src/api/v1/shared/plugin.ts` | `internal/roamapi/plugin.go` | ✅ |
| `apps/p4/src/api/v1/shared/problem.ts` | `internal/roamapi/problem.go` | ✅ |
| `apps/p4/src/api/v1/shared/providers.ts` | `internal/roamapi/providers.go` | ✅ |
| `apps/p4/src/api/v1/shared/session-access.ts` | `internal/roamapi/session_access.go` | ✅ |
| `apps/p4/src/api/v1/shared/with-ticks.ts` | `internal/roamapi/with_ticks.go` | ✅ |
| `apps/p4/src/api/v1/testing.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/src/api/v1/testing/browser.ts` | (browser test harness; see DIVERGENCES.md) | n/a |
| `apps/p4/src/api/v1/testing/faux-model-provider/contract.ts` | `internal/roamapi/testingkit/faux_model_provider.go` | ✅ |
| `apps/p4/src/api/v1/testing/faux-model-provider/server.ts` | `internal/roamapi/testingkit/faux_model_provider.go` | ✅ |
| `apps/p4/src/api/v1/testing/faux-model-provider/worker.ts` | `internal/roamapi/testingkit/faux_model_provider.go` | ✅ |
| `apps/p4/src/api/v1/testing/frames.ts` | `internal/roamapi/testingkit/frames.go` | ✅ |
| `apps/p4/src/api/v1/testing/identities.ts` | `internal/roamapi/testingkit/identities.go` | ✅ |
| `apps/p4/src/api/v1/testing/kind-server.ts` | `internal/roamapi/testingkit/kind_server.go` | ✅ |
| `apps/p4/src/api/v1/testing/machine-kit.ts` | `internal/roamapi/testingkit/machine_kit.go` | ✅ |
| `apps/p4/src/api/v1/testing/model-provider-kit.ts` | `internal/roamapi/testingkit/model_provider_kit.go` | ✅ |
| `apps/p4/src/api/v1/testing/open-page.ts` | (browser test harness; see DIVERGENCES.md) | n/a |
| `apps/p4/src/api/v1/testing/page-world.ts` | `internal/roamapi/testingkit/page_world.go` | ✅ |
| `apps/p4/src/api/v1/testing/places/contract.ts` | `internal/roamapi/testingkit/places.go` | ✅ |
| `apps/p4/src/api/v1/testing/places/plugin.ts` | `internal/roamapi/testingkit/places.go` | ✅ |
| `apps/p4/src/api/v1/testing/places/server.ts` | `internal/roamapi/testingkit/places.go` | ✅ |
| `apps/p4/src/api/v1/testing/places/web.tsx` | `internal/runtime/roamgui/chrome_shell/places.ts`, `internal/runtime/roamgui/chrome_shell/web.ts`, `internal/runtime/roam_gui_chrome_shell.go` | ✅ |
| `apps/p4/src/api/v1/testing/places/worker.ts` | `internal/roamapi/testingkit/places.go` | ✅ |
| `apps/p4/src/api/v1/testing/plugin-facet.ts` | `internal/roamapi/testingkit/plugin_facet.go` | ✅ |
| `apps/p4/src/api/v1/testing/test-harness.ts` | `internal/roamapi/testingkit/test_harness.go` | ✅ |
| `apps/p4/src/api/v1/testing/test-ids.ts` | `internal/roamapi/testingkit/test_ids.go` | ✅ |
| `apps/p4/src/api/v1/testing/test-model-provider.ts` | `internal/roamapi/testingkit/test_model_provider.go` | ✅ |
| `apps/p4/src/api/v1/testing/test-places.ts` | `internal/roamapi/testingkit/test_places.go` | ✅ |
| `apps/p4/src/api/v1/testing/test-server.ts` | `internal/roamapi/testingkit/test_server.go` | ✅ |
| `apps/p4/src/api/v1/testing/things-host.ts` | `internal/roamapi/testingkit/things_host.go` | ✅ |
| `apps/p4/src/api/v1/testing/things-store.ts` | `internal/roamapi/testingkit/things_store.go` | ✅ |
| `apps/p4/src/api/v1/testing/vault-kit.ts` | `internal/roamapi/testingkit/vault_kit.go` | ✅ |
| `apps/p4/src/api/v1/testing/waits.ts` | `internal/roamapi/testingkit/waits.go` | ✅ |
| `apps/p4/src/api/v1/web.ts` | `internal/roamapi/web.go`, `internal/base/registries.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/api/v1/web/css.d.ts` | (TypeScript declaration; see DIVERGENCES.md) | n/a |
| `apps/p4/src/api/v1/web/held.ts` | `internal/roamapi/web_held.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/api/v1/web/links.ts` | `internal/roamapi/web_links.go` | ✅ |
| `apps/p4/src/api/v1/web/named.ts` | `internal/roamapi/web_named.go` | ✅ |
| `apps/p4/src/api/v1/web/page-history.ts` | `internal/roamapi/web_page_history.go` | ✅ |
| `apps/p4/src/api/v1/web/pi-mark.ts` | `internal/roamapi/web_pi_mark.go` | ✅ |
| `apps/p4/src/api/v1/web/popup.ts` | `internal/roamapi/web_popup.go` | ✅ |
| `apps/p4/src/api/v1/web/route.ts` | `internal/roamapi/web_route.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/api/v1/web/sheet.ts` | `internal/roamapi/web_sheet.go` | ✅ |
| `apps/p4/src/api/v1/web/viewport.ts` | `internal/roamapi/web_viewport.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/api/v1/worker.ts` | `internal/roamapi/worker.go`, `internal/base/registries.go`, `internal/runtime/workers.go` | ✅ |
| `apps/p4/src/api/v1/worker/admit-by-session-access.ts` | `internal/roamapi/worker_admit.go` | ✅ |
| `apps/p4/src/api/v1/worker/chord-scope.ts` | `internal/roamapi/worker_chord_scope.go` | ✅ |
| `apps/p4/src/app.ts` | `internal/roamcore/app.go`, `internal/base/app.go`, `internal/runtime/runtime.go` | ✅ |
| `apps/p4/src/apply-records.ts` | `internal/base/apply_records.go`, `internal/runtime/runtime.go` | ✅ |
| `apps/p4/src/applying.ts` | `internal/base/apply_records.go`, `internal/runtime/runtime.go` | ✅ |
| `apps/p4/src/base-code-changes.ts` | `internal/roamcore/base_code_changes.go` | ✅ |
| `apps/p4/src/base-code.ts` | `internal/roamcore/base_code.go` | ✅ |
| `apps/p4/src/bin.ts` | `internal/cli/cli.go`, `internal/runtime/process_windows.go` | ✅ |
| `apps/p4/src/closing-link.ts` | `internal/roamcore/closing_link.go` | ✅ |
| `apps/p4/src/codemode-worker.ts` | `internal/roamcore/codemode_worker.go` | ✅ |
| `apps/p4/src/current-workers.ts` | `internal/base/current_workers.go` | ✅ |
| `apps/p4/src/daemons.ts` | `internal/roamcore/daemons.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/src/failure-lines.ts` | `internal/base/plugin_failures.go` | ✅ |
| `apps/p4/src/files.ts` | `internal/base/files.go`, `internal/runtime/runtime.go` | ✅ |
| `apps/p4/src/followed-value.ts` | `internal/base/followed_value.go` | ✅ |
| `apps/p4/src/idle-plugins-view.ts` | `internal/roamcore/idle_plugins_view.go` | ✅ |
| `apps/p4/src/install.ts` | `internal/roamcore/install.go` | ✅ |
| `apps/p4/src/installable.ts` | `internal/roamcore/installable.go` | ✅ |
| `apps/p4/src/links.ts` | `internal/base/links.go` | ✅ |
| `apps/p4/src/local-socket.ts` | `internal/base/local_socket.go`, `internal/base/supervisor.go`, `internal/runtime/runtime.go` | ✅ |
| `apps/p4/src/minimum-node.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/src/observed-plugins.ts` | `internal/roamcore/observed_plugins.go` | ✅ |
| `apps/p4/src/plugin-failures.ts` | `internal/roamcore/plugin_failures.go`, `internal/base/plugin_failures.go`, `internal/runtime/runtime.go` | ✅ |
| `apps/p4/src/route-recovery.ts` | (not applicable / host-provided; see DIVERGENCES.md) | n/a |
| `apps/p4/src/server.ts` | `internal/roamcore/server.go`, `internal/base/registries.go`, `internal/base/session_access.go`, `internal/runtime/runtime.go`, `internal/runtime/web_entry.go`, `internal/runtime/workers.go` | ✅ |
| `apps/p4/src/supervisor.ts` | `internal/base/supervisor.go` | ✅ |
| `apps/p4/src/things/access-rules.ts` | `internal/things/rules.go` | ✅ |
| `apps/p4/src/things/admission.ts` | `internal/things/lifecycle.go` | ✅ |
| `apps/p4/src/things/all-groups.ts` | `internal/things/queries.go` | ✅ |
| `apps/p4/src/things/all-people.ts` | `internal/things/queries.go` | ✅ |
| `apps/p4/src/things/app-order.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/apps.ts` | `internal/things/queries.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/archive.ts` | `internal/things/mutations.go` | ✅ |
| `apps/p4/src/things/archived-lists.ts` | `internal/roamthings/archived_lists.go` | ✅ |
| `apps/p4/src/things/binding.ts` | `internal/roamthings/binding.go` | ✅ |
| `apps/p4/src/things/caches.ts` | `internal/roamthings/caches.go` | ✅ |
| `apps/p4/src/things/callers.ts` | `internal/things/contract.go` | ✅ |
| `apps/p4/src/things/checks.ts` | `internal/things/rules.go` | ✅ |
| `apps/p4/src/things/cleanup.ts` | `internal/things/mutations.go` | ✅ |
| `apps/p4/src/things/collect.ts` | `internal/things/collect.go` | ✅ |
| `apps/p4/src/things/contract.server.ts` | `internal/things/contract.go` | ✅ |
| `apps/p4/src/things/contract.ts` | `internal/things/contract.go` | ✅ |
| `apps/p4/src/things/contract.web.ts` | `internal/roamthings/contract_web.go` | ✅ |
| `apps/p4/src/things/declaration.ts` | `internal/things/declaration.go` | ✅ |
| `apps/p4/src/things/default-app-object.ts` | `internal/roamthings/default_app_object.go` | ✅ |
| `apps/p4/src/things/default-app.ts` | `internal/things/mutations.go` | ✅ |
| `apps/p4/src/things/dialog.ts` | `internal/roamthings/dialog.go` | ✅ |
| `apps/p4/src/things/entries.ts` | `internal/roamthings/entries.go` | ✅ |
| `apps/p4/src/things/expiries.ts` | `internal/things/expiries.go` | ✅ |
| `apps/p4/src/things/filed-below.ts` | `internal/roamthings/filed_below.go` | ✅ |
| `apps/p4/src/things/fold.ts` | `internal/things/fold.go` | ✅ |
| `apps/p4/src/things/group-object.ts` | `internal/roamthings/group_object.go` | ✅ |
| `apps/p4/src/things/group.ts` | `internal/things/mutations.go`, `internal/things/queries.go` | ✅ |
| `apps/p4/src/things/held-make.ts` | `internal/roamthings/held_make.go` | ✅ |
| `apps/p4/src/things/hooks.ts` | `internal/things/world.go`, `internal/things/lifecycle.go` | ✅ |
| `apps/p4/src/things/hosted-route.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/hosted-view-scope.ts` | `internal/roamthings/hosted_view_scope.go` | ✅ |
| `apps/p4/src/things/interface-accepts.ts` | `internal/things/interface_accepts.go` | ✅ |
| `apps/p4/src/things/interface-ref.ts` | `internal/roamthings/interface_ref.go` | ✅ |
| `apps/p4/src/things/interface.ts` | `internal/things/interface.go` | ✅ |
| `apps/p4/src/things/invite-links.ts` | `internal/things/mutations.go`, `internal/server/people_whomay_signin.go` | ✅ |
| `apps/p4/src/things/invites.ts` | `internal/things/mutations.go` | ✅ |
| `apps/p4/src/things/jobs.ts` | `internal/things/lifecycle.go` | ✅ |
| `apps/p4/src/things/keyed-sets.ts` | `internal/roamthings/keyed_sets.go` | ✅ |
| `apps/p4/src/things/kind-forms.ts` | `internal/roamthings/kind_forms.go` | ✅ |
| `apps/p4/src/things/kind-groups.ts` | `internal/roamthings/kind_groups.go` | ✅ |
| `apps/p4/src/things/kind.ts` | `internal/things/kind.go` | ✅ |
| `apps/p4/src/things/kinds-view.ts` | `internal/things/queries.go` | ✅ |
| `apps/p4/src/things/labels.ts` | `internal/roamthings/labels.go` | ✅ |
| `apps/p4/src/things/lifecycle.ts` | `internal/things/lifecycle.go` | ✅ |
| `apps/p4/src/things/line-infos.ts` | `internal/roamthings/line_infos.go` | ✅ |
| `apps/p4/src/things/list-objects.ts` | `internal/roamthings/list_objects.go` | ✅ |
| `apps/p4/src/things/list-rows.ts` | `internal/roamthings/list_rows.go` | ✅ |
| `apps/p4/src/things/list-watches.ts` | `internal/roamthings/list_watches.go` | ✅ |
| `apps/p4/src/things/lists-page.ts` | `internal/roamthings/lists_page.go` | ✅ |
| `apps/p4/src/things/lists.ts` | `internal/things/queries.go`, `internal/things/lists_extra.go` | ✅ |
| `apps/p4/src/things/locate.ts` | `internal/things/queries.go`, `internal/runtime/parity_contracts.go`, `internal/server/parity_contracts.go` | ✅ |
| `apps/p4/src/things/located.ts` | `internal/things/queries.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/lookup.ts` | `internal/things/kind.go` | ✅ |
| `apps/p4/src/things/make-elsewhere.ts` | `internal/roamthings/make_elsewhere.go` | ✅ |
| `apps/p4/src/things/make-state.ts` | `internal/roamthings/make_state.go` | ✅ |
| `apps/p4/src/things/make.ts` | `internal/things/mutations.go` | ✅ |
| `apps/p4/src/things/makes.ts` | `internal/things/makes.go` | ✅ |
| `apps/p4/src/things/marks.ts` | `internal/things/mutations.go`, `internal/things/world.go` | ✅ |
| `apps/p4/src/things/me-object.ts` | `internal/roamthings/me_object.go` | ✅ |
| `apps/p4/src/things/me.ts` | `internal/things/queries.go` | ✅ |
| `apps/p4/src/things/messages.ts` | `internal/things/messages.go` | ✅ |
| `apps/p4/src/things/move-drag.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/move-drop.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/move-options.ts` | `internal/roamthings/move_options.go`, `internal/runtime/session_defaults_notes.go`, `internal/server/session_defaults_notes.go` | ✅ |
| `apps/p4/src/things/move-read.ts` | `internal/roamthings/move_read.go` | ✅ |
| `apps/p4/src/things/move-report.ts` | `internal/things/queries.go`, `internal/server/move_workspace.go` | ✅ |
| `apps/p4/src/things/moves.ts` | `internal/things/mutations.go` | ✅ |
| `apps/p4/src/things/my-marks.ts` | `internal/things/mutations.go` | ✅ |
| `apps/p4/src/things/names.ts` | `internal/things/world.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/one-per-place-state.ts` | `internal/roamthings/one_per_place_state.go` | ✅ |
| `apps/p4/src/things/one.ts` | `internal/things/lifecycle.go` | ✅ |
| `apps/p4/src/things/overridden-start.ts` | `internal/roamthings/overridden_start.go` | ✅ |
| `apps/p4/src/things/override-state.ts` | `internal/roamthings/override_state.go` | ✅ |
| `apps/p4/src/things/owner-access.ts` | `internal/roamthings/owner_access.go` | ✅ |
| `apps/p4/src/things/page-holds.ts` | `internal/roamthings/page_holds.go` | ✅ |
| `apps/p4/src/things/page-registries.ts` | `internal/roamthings/page_registries.go` | ✅ |
| `apps/p4/src/things/page-view.ts` | `internal/roamthings/page_view.go` | ✅ |
| `apps/p4/src/things/path-rows.ts` | `internal/roamthings/path_rows.go` | ✅ |
| `apps/p4/src/things/pending-makes.ts` | `internal/roamthings/pending_makes.go` | ✅ |
| `apps/p4/src/things/people-page.ts` | `internal/roamthings/people_page.go` | ✅ |
| `apps/p4/src/things/people.ts` | `internal/things/queries.go`, `internal/things/mutations.go` | ✅ |
| `apps/p4/src/things/person-object.ts` | `internal/roamthings/person_object.go` | ✅ |
| `apps/p4/src/things/person.ts` | `internal/things/mutations.go`, `internal/things/queries.go` | ✅ |
| `apps/p4/src/things/persons-removed.ts` | `internal/roamthings/persons_removed.go` | ✅ |
| `apps/p4/src/things/pi-settings.ts` | `internal/roamthings/pi_settings.go` | ✅ |
| `apps/p4/src/things/picker.ts` | `internal/things/queries.go`, `internal/server/people_whomay_signin.go` | ✅ |
| `apps/p4/src/things/plugin.ts` | `internal/roamthings/plugin.go` | ✅ |
| `apps/p4/src/things/presence-paths.ts` | `internal/things/world.go` | ✅ |
| `apps/p4/src/things/read-all.ts` | `internal/roamthings/read_all.go` | ✅ |
| `apps/p4/src/things/recommended.ts` | `internal/roamthings/recommended.go` | ✅ |
| `apps/p4/src/things/removal.ts` | `internal/roamthings/removal.go` | ✅ |
| `apps/p4/src/things/requires.ts` | `internal/roamthings/requires.go` | ✅ |
| `apps/p4/src/things/role-at.ts` | `internal/roamthings/role_at.go` | ✅ |
| `apps/p4/src/things/role-places.ts` | `internal/roamthings/role_places.go` | ✅ |
| `apps/p4/src/things/role-rows.ts` | `internal/roamthings/role_rows.go` | ✅ |
| `apps/p4/src/things/row-facts.ts` | `internal/roamthings/row_facts.go` | ✅ |
| `apps/p4/src/things/row-tokens.ts` | `internal/roamthings/row_tokens.go` | ✅ |
| `apps/p4/src/things/rules.ts` | `internal/things/rules.go` | ✅ |
| `apps/p4/src/things/rung-table.ts` | `internal/roamthings/rung_table.go` | ✅ |
| `apps/p4/src/things/rungs.ts` | `internal/roamthings/rungs.go`, `internal/server/slice8_api.go` | ✅ |
| `apps/p4/src/things/selection-list.ts` | `internal/things/selection_engine.go`, `internal/things/world.go` | ✅ |
| `apps/p4/src/things/selection-spec.ts` | `internal/things/selection_engine.go`, `internal/things/world.go` | ✅ |
| `apps/p4/src/things/server.ts` | `internal/things/server_facet.go`, `internal/things/chord_adapter.go` | ✅ |
| `apps/p4/src/things/shown-targets.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/store.ts` | `internal/things/world.go` | ✅ |
| `apps/p4/src/things/summaries.ts` | `internal/things/summary.go`, `internal/things/lifecycle.go` | ✅ |
| `apps/p4/src/things/summary.ts` | `internal/things/summary.go` | ✅ |
| `apps/p4/src/things/tables.ts` | `internal/things/tables.go` | ✅ |
| `apps/p4/src/things/texts.ts` | `internal/things/messages.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/thing-as-page.ts` | `internal/roamthings/thing_as_page.go` | ✅ |
| `apps/p4/src/things/thing-as.ts` | `internal/roamthings/thing_as.go` | ✅ |
| `apps/p4/src/things/thing-interface.ts` | `internal/roamthings/thing_interface.go` | ✅ |
| `apps/p4/src/things/thing-page.ts` | `internal/roamthings/thing_page.go` | ✅ |
| `apps/p4/src/things/thing-part.ts` | `internal/roamthings/thing_part.go` | ✅ |
| `apps/p4/src/things/thing-place.ts` | `internal/roamthings/thing_place.go` | ✅ |
| `apps/p4/src/things/thing-records.ts` | `internal/roamthings/thing_records.go` | ✅ |
| `apps/p4/src/things/thing-references.ts` | `internal/roamthings/thing_references.go` | ✅ |
| `apps/p4/src/things/thing-rung.ts` | `internal/roamthings/thing_rung.go` | ✅ |
| `apps/p4/src/things/thing-server.ts` | `internal/roamthings/thing_server.go` | ✅ |
| `apps/p4/src/things/thing-value.ts` | `internal/roamthings/thing_value.go` | ✅ |
| `apps/p4/src/things/things-object.ts` | `internal/roamthings/things_object.go` | ✅ |
| `apps/p4/src/things/tree.ts` | `internal/things/world.go` | ✅ |
| `apps/p4/src/things/use-move.ts` | (React-only state; see DIVERGENCES.md) | n/a |
| `apps/p4/src/things/use-opens-with.ts` | (React-only state; see DIVERGENCES.md) | n/a |
| `apps/p4/src/things/use-view-order.ts` | (React-only state; see DIVERGENCES.md) | n/a |
| `apps/p4/src/things/view-host.ts` | `internal/roamthings/view_host.go`, `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/view-order.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/views.ts` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/things/workspace-object.ts` | `internal/roamthings/workspace_object.go` | ✅ |
| `apps/p4/src/things/workspace.ts` | `internal/things/workspace_kinds.go`, `internal/things/mutations.go` | ✅ |
| `apps/p4/src/things/world-rows.ts` | `internal/things/queries.go` | ✅ |
| `apps/p4/src/things/world-view.ts` | `internal/things/queries.go` | ✅ |
| `apps/p4/src/things/world-views.ts` | `internal/things/queries.go` | ✅ |
| `apps/p4/src/things/world.ts` | `internal/things/world.go` | ✅ |
| `apps/p4/src/web/components.ts` | `internal/roamcore/web_components.go` | ✅ |
| `apps/p4/src/web/engines.ts` | `internal/roamcore/web_engines.go` | ✅ |
| `apps/p4/src/web/messages.ts` | `internal/roamcore/web_messages.go` | ✅ |
| `apps/p4/src/web/page.tsx` | `internal/runtime/roamgui/chrome_shell/page.ts`, `internal/runtime/roam_gui_chrome_shell.go`, `internal/runtime/web_entry.go`, `internal/server/server.go` | 🟡 |
| `apps/p4/src/web/signed-out.tsx` | `internal/runtime/roamgui/chrome_shell/signed-out.ts`, `internal/runtime/roam_gui_chrome_shell.go`, `internal/signin/link_page.go`, `internal/runtime/plugins_roam_workspace.go` | 🟡 |
| `apps/p4/src/web/too-old.tsx` | `internal/runtime/web_entry.go` | ✅ |
| `apps/p4/src/worker.ts` | `internal/roamcore/worker.go`, `internal/runtime/workers.go` | ✅ |
