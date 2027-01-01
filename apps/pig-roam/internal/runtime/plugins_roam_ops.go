package runtime

import (
	"fmt"
	"os"
	"path/filepath"
)

var opsP4Plugins = []CoreP4PluginSpec{
	{
		ID:          "admin",
		PackageName: "@pig-roam/admin",
		Description: "PiG Roam super-admin runtime diagnostics, Chord/Durable status, and plugin roster health",
		ServerTS:    p4AdminServerTS,
		WebTS:       p4AdminWebTS,
	},
	{
		ID:          "backup",
		PackageName: "@pig-roam/backup",
		Description: "PiG Roam Durable SQLite backup status, client-side session snapshot export, and recovery guidance",
		ServerTS:    p4BackupServerTS,
		WebTS:       p4BackupWebTS,
	},
	{
		ID:          "control",
		PackageName: "@pig-roam/control",
		Description: "PiG Roam owner runtime controls for hot plugin apply, fleet/session refresh, and active turn stop",
		ServerTS:    p4ControlServerTS,
		WebTS:       p4ControlWebTS,
	},
}

// OpsP4Plugins returns the 3 operations apps/p4 plugin specifications in stable order.
func OpsP4Plugins() []CoreP4PluginSpec {
	out := make([]CoreP4PluginSpec, len(opsP4Plugins))
	copy(out, opsP4Plugins)
	return out
}

// OpsP4PluginNames returns the canonical package names of the 3 operations apps/p4 plugins in stable order.
func OpsP4PluginNames() []string {
	names := make([]string, len(opsP4Plugins))
	for i, spec := range opsP4Plugins {
		names[i] = spec.PackageName
	}
	return names
}

// SeedOpsP4Plugins writes the 3 operations apps/p4 Chord plugins under root/<id>/.
// Built-in plugin source files are updated in place via writeFileIfChanged while
// preserving any extra files in the directory. User plugins live in <dataDir>/plugins/.
func SeedOpsP4Plugins(root string) error {
	return seedOpsPluginSpecs(root, opsP4Plugins)
}

func seedOpsPluginSpecs(root string, specs []CoreP4PluginSpec) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("create builtin plugins root %s: %w", root, err)
	}
	for _, spec := range specs {
		pluginDir := filepath.Join(root, spec.ID)
		if err := os.MkdirAll(pluginDir, 0o755); err != nil {
			return fmt.Errorf("create plugin dir %s: %w", spec.ID, err)
		}
		pkgJSON := fmt.Sprintf("{\n  \"name\": %q,\n  \"version\": \"0.1.0\",\n  \"private\": true,\n  \"type\": \"module\",\n  \"description\": %q\n}\n", spec.PackageName, spec.Description)
		if err := writeFileIfChanged(filepath.Join(pluginDir, "package.json"), []byte(pkgJSON), 0o644); err != nil {
			return fmt.Errorf("write %s/package.json: %w", spec.ID, err)
		}
		if spec.ServerTS != "" {
			if err := writeFileIfChanged(filepath.Join(pluginDir, "server.ts"), []byte(spec.ServerTS), 0o644); err != nil {
				return fmt.Errorf("write %s/server.ts: %w", spec.ID, err)
			}
		}
		if spec.WebTS != "" {
			if err := writeFileIfChanged(filepath.Join(pluginDir, "web.ts"), []byte(spec.WebTS), 0o644); err != nil {
				return fmt.Errorf("write %s/web.ts: %w", spec.ID, err)
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 1. @pig-roam/admin (upstream apps/p4/plugins/admin)
// ---------------------------------------------------------------------------

const p4AdminServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const AdminStatus = local("pig-roam.admin.status", {
	version: 1,
	params: {},
	members: {
		role: str(),
		selfHosting: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(AdminStatus, () => ({
		role: constant("owner"),
		selfHosting: constant(true),
		status: constant("ready"),
	}));
});
`

const p4AdminWebTS = `import { createNotAvailable, defineFacet, PANE_OPENS, registerView, getShell } from "@pig-roam/app/v1/web";

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.admin.inspector",
		slot: "inspector",
		title: "Admin",
		order: 110,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const wrap = document.createElement("div");
			wrap.dataset.settingsPluginsTab = "~plugins";
			wrap.style.cssText =
				"display:flex;flex-direction:column;gap:10px;padding:10px;font-size:12px;color:var(--text);";

			const header = document.createElement("div");
			header.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;";

			const title = document.createElement("div");
			title.textContent = "Admin Diagnostics";
			title.style.cssText = "font-weight:700;font-size:13px;color:var(--text);";

			const refreshBtn = document.createElement("button");
			refreshBtn.type = "button";
			refreshBtn.textContent = "Refresh";
			refreshBtn.style.cssText =
				"padding:4px 9px;border-radius:7px;font-size:11.5px;font-weight:600;cursor:pointer;" +
				"border:1px solid var(--border);background:var(--bg-elev);color:var(--text);";

			header.append(title, refreshBtn);

			const content = document.createElement("div");
			content.style.cssText = "display:flex;flex-direction:column;gap:8px;";

			wrap.append(header, content);
			el.append(wrap);

			let disposed = false;

			const fetchJSON = async (path: string) => {
				if (sh && typeof sh.apiFetch === "function") return sh.apiFetch(path);
				const res = await fetch(path, { headers: { Accept: "application/json" } });
				if (!res.ok) throw new Error(path + " returned HTTP " + res.status);
				return res.json();
			};

			const makeBadge = (text: string, tone: "ok" | "warn" | "err" | "muted") => {
				const b = document.createElement("span");
				b.textContent = text;
				const color =
					tone === "ok"
						? "var(--ok)"
						: tone === "warn"
							? "var(--warn)"
							: tone === "err"
								? "var(--err)"
								: "var(--text-muted)";
				b.style.cssText =
					"font-size:10.5px;font-weight:700;padding:2px 7px;border-radius:999px;" +
					"border:1px solid var(--border);background:var(--bg);color:" + color + ";";
				return b;
			};

			const makeRow = (label: string, value: string, mono = false) => {
				const row = document.createElement("div");
				row.style.cssText = "display:flex;justify-content:space-between;gap:8px;align-items:flex-start;";
				const k = document.createElement("span");
				k.textContent = label;
				k.style.cssText = "color:var(--text-muted);flex-shrink:0;";
				const v = document.createElement("span");
				v.textContent = value;
				v.style.cssText =
					"color:var(--text);text-align:right;word-break:break-all;" +
					(mono ? "font-family:var(--mono,monospace);font-size:11px;" : "");
				row.append(k, v);
				return row;
			};

			const formatIdle = (ms: number) => {
				if (!Number.isFinite(ms) || ms <= 0) return "-";
				if (ms >= 60000) return Math.round(ms / 60000) + "m";
				if (ms >= 1000) return Math.round(ms / 1000) + "s";
				return ms + "ms";
			};

			const renderDiagnostics = async () => {
				refreshBtn.disabled = true;
				content.textContent = "Loading runtime diagnostics...";
				try {
					const [rt, health, workers, ctrl] = await Promise.all([
						fetchJSON("/api/runtime"),
						fetchJSON("/api/health"),
						fetchJSON("/api/workers").catch(() => null),
						fetchJSON("/api/control/plugins").catch(() => null),
					]);
					if (disposed) return;
					content.innerHTML = "";
					// Upstream apps/p4/plugins/admin/plugins-tab.tsx:34,52-66,95-128 & not-available.tsx:9.
					if (ctrl && ctrl.owner === false) {
						content.append(createNotAvailable());
						return;
					}
					if (ctrl && ctrl.marks && Array.isArray(ctrl.marks.base) && ctrl.marks.base.length > 0) {
						const restartCard = document.createElement("div");
						restartCard.dataset.adminRestart = "";
						restartCard.style.cssText =
							"display:flex;flex-direction:column;gap:4px;padding:10px;border-radius:9px;" +
							"background:var(--bg-panel);border:1px solid var(--warn);";
						const rHead = document.createElement("div");
						rHead.textContent = "Restart needed";
						rHead.style.cssText = "font-weight:700;color:var(--warn);";
						const rDesc = document.createElement("div");
						rDesc.textContent = "These base files changed and need a server restart:";
						rDesc.style.cssText = "font-size:11.5px;color:var(--text-muted);";
						restartCard.append(rHead, rDesc);
						for (const file of ctrl.marks.base) {
							const fEl = document.createElement("code");
							fEl.textContent = String(file);
							fEl.style.cssText = "font-size:11px;font-family:var(--mono,monospace);color:var(--text);";
							restartCard.append(fEl);
						}
						content.append(restartCard);
					}

					const statusCard = document.createElement("div");
					statusCard.style.cssText =
						"display:flex;flex-direction:column;gap:6px;padding:10px;border-radius:9px;" +
						"background:var(--bg-panel);border:1px solid var(--border);";

					const badges = document.createElement("div");
					badges.style.cssText = "display:flex;flex-wrap:wrap;gap:6px;margin-bottom:2px;";
					badges.append(
						makeBadge(health?.ok ? "Health OK" : "Health Degraded", health?.ok ? "ok" : "err"),
						makeBadge(rt?.chordActive ? "Chord Live" : "Chord Offline", rt?.chordActive ? "ok" : "warn"),
						makeBadge(rt?.durableActive ? "Durable Live" : "Durable Offline", rt?.durableActive ? "ok" : "warn"),
					);

					statusCard.append(
						badges,
						makeRow("Instance", String(rt?.name || health?.instance || "default")),
						makeRow("Version / PID", String(health?.version || "dev") + " · pid " + String(rt?.pid ?? "-")),
						makeRow("Data Dir", String(rt?.dataDir || "-"), true),
						makeRow("Plugins Dir", String(rt?.pluginsDir || "-"), true),
						makeRow("Chord URL", String(rt?.chordUrl || "inactive"), true),
						makeRow("Durable Sessions", String(rt?.durableSessions ?? 0)),
						makeRow("Active Runs", String(health?.activeRuns ?? 0)),
						makeRow("Applies", String(rt?.applyCount ?? 0)),
					);

					if (rt?.chordError) {
						const errEl = document.createElement("div");
						errEl.textContent = "Chord error: " + String(rt.chordError);
						errEl.style.cssText = "color:var(--err);font-size:11px;word-break:break-word;";
						statusCard.append(errEl);
					}
					if (rt?.durableError) {
						const errEl = document.createElement("div");
						errEl.textContent = "Durable error: " + String(rt.durableError);
						errEl.style.cssText = "color:var(--err);font-size:11px;word-break:break-word;";
						statusCard.append(errEl);
					}
					content.append(statusCard);

					// Chord Workers & Rollout Status card
					const workersCard = document.createElement("div");
					workersCard.style.cssText =
						"display:flex;flex-direction:column;gap:6px;padding:10px;border-radius:9px;" +
						"background:var(--bg-panel);border:1px solid var(--border);";

					const workersHead = document.createElement("div");
					workersHead.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:6px;";
					const workersTitle = document.createElement("span");
					workersTitle.textContent = "Chord Workers & Rollout";
					workersTitle.style.cssText = "font-weight:600;color:var(--text);";
					const workersEnabled = Boolean(workers?.enabled);
					const workerKinds = Array.isArray(workers?.kinds) && workers.kinds.length > 0 ? workers.kinds : ["session"];
					workersHead.append(
						workersTitle,
						makeBadge(workersEnabled ? "Workers Active" : "Workers Idle", workersEnabled ? "ok" : "muted"),
					);

					const rolloutRow = document.createElement("div");
					rolloutRow.style.cssText =
						"display:flex;align-items:center;gap:6px;flex-wrap:wrap;padding:6px 8px;border-radius:7px;" +
						"background:var(--bg-elev);border:1px solid var(--border);font-size:11px;";
					const serverTone = rt?.chordActive ? "ok" : "warn";
					const sessionTone = workersEnabled ? "ok" : "muted";
					const webTone = health?.ok ? "ok" : "warn";
					const arrow = () => {
						const a = document.createElement("span");
						a.textContent = "→";
						a.style.color = "var(--text-muted)";
						return a;
					};
					rolloutRow.append(
						makeBadge("server", serverTone),
						arrow(),
						makeBadge("session", sessionTone),
						arrow(),
						makeBadge("web", webTone),
					);

					workersCard.append(
						workersHead,
						rolloutRow,
						makeRow("Worker Kinds", workerKinds.join(", "), true),
						makeRow("Active Workers", String(workers?.activeWorkers ?? 0)),
						makeRow("Idle Timeout", formatIdle(Number(workers?.idleMs ?? 0))),
					);
					content.append(workersCard);

					const plugins = Array.isArray(rt?.plugins) ? rt.plugins : [];
					const getPluginStatus = (p: any): "clean" | "dirty" | "failed" => {
						const raw = String(p?.status || "").toLowerCase();
						if (p?.error || raw === "error" || raw === "failed") return "failed";
						if (p?.dirty || raw === "dirty") return "dirty";
						return "clean";
					};
					const dirtyCount = plugins.filter((p: any) => getPluginStatus(p) === "dirty").length;
					const errCount = plugins.filter((p: any) => getPluginStatus(p) === "failed").length;

					const rosterCard = document.createElement("div");
					rosterCard.style.cssText =
						"display:flex;flex-direction:column;gap:6px;padding:10px;border-radius:9px;" +
						"background:var(--bg-panel);border:1px solid var(--border);";

					const rosterHead = document.createElement("div");
					rosterHead.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:6px;";
					const rosterTitle = document.createElement("span");
					rosterTitle.textContent = "Plugin Roster (" + plugins.length + ")";
					rosterTitle.style.cssText = "font-weight:600;color:var(--text);";
					const rosterBadge = makeBadge(
						errCount > 0 ? errCount + " failed" : dirtyCount > 0 ? dirtyCount + " dirty" : "healthy",
						errCount > 0 ? "err" : dirtyCount > 0 ? "warn" : "ok",
					);
					rosterHead.append(rosterTitle, rosterBadge);
					rosterCard.append(rosterHead);

					const filterBar = document.createElement("div");
					filterBar.style.cssText = "display:flex;flex-wrap:wrap;gap:5px;";
					const pluginListEl = document.createElement("div");
					pluginListEl.style.cssText = "display:flex;flex-direction:column;gap:5px;";

					let statusFilter: "all" | "clean" | "dirty" | "failed" = "all";
					const expandedPlugins = new Set<string>();

					const renderPluginRoster = () => {
						filterBar.innerHTML = "";
						const filterOptions: ReadonlyArray<{ id: "all" | "clean" | "dirty" | "failed"; label: string }> = [
							{ id: "all", label: "All (" + plugins.length + ")" },
							{ id: "clean", label: "Clean (" + (plugins.length - dirtyCount - errCount) + ")" },
							{ id: "dirty", label: "Dirty (" + dirtyCount + ")" },
							{ id: "failed", label: "Failed (" + errCount + ")" },
						];
						for (const opt of filterOptions) {
							const btn = document.createElement("button");
							btn.type = "button";
							btn.textContent = opt.label;
							const selected = statusFilter === opt.id;
							btn.style.cssText =
								"padding:2px 8px;border-radius:999px;font-size:10.5px;font-weight:600;cursor:pointer;" +
								"border:1px solid " + (selected ? "var(--accent)" : "var(--border)") + ";" +
								"background:" + (selected ? "var(--bg-elev)" : "var(--bg)") + ";" +
								"color:" + (selected ? "var(--accent)" : "var(--text-muted)") + ";";
							btn.onclick = () => {
								statusFilter = opt.id;
								renderPluginRoster();
							};
							filterBar.append(btn);
						}

						pluginListEl.innerHTML = "";
						const visible = plugins.filter((p: any) =>
							statusFilter === "all" ? true : getPluginStatus(p) === statusFilter,
						);
						if (visible.length === 0) {
							const empty = document.createElement("div");
							empty.textContent =
								plugins.length === 0
									? "No plugins reported by runtime."
									: "No plugins match status \"" + statusFilter + "\".";
							empty.style.cssText = "color:var(--text-muted);font-size:11.5px;padding:4px 2px;";
							pluginListEl.append(empty);
							return;
						}

						for (const p of visible) {
							const key = String(p?.name || p?.id || p?.path || "plugin");
							const pStatus = getPluginStatus(p);
							const source = String(p?.source || "builtin") === "user" ? "user" : "builtin";
							const expanded = expandedPlugins.has(key);
							const tone = pStatus === "failed" ? "err" : pStatus === "dirty" ? "warn" : "ok";

							const item = document.createElement("div");
							item.setAttribute(PANE_OPENS, "plugin:" + key);
							item.style.cssText =
								"display:flex;flex-direction:column;gap:6px;padding:6px 8px;border-radius:7px;" +
								"background:var(--bg-elev);border:1px solid var(--border);cursor:pointer;";

							const row = document.createElement("div");
							row.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:6px;";

							const left = document.createElement("div");
							left.style.cssText = "display:flex;align-items:center;gap:5px;min-width:0;flex:1;";
							const caret = document.createElement("span");
							caret.textContent = expanded ? "▾" : "▸";
							caret.style.cssText = "font-size:10px;color:var(--text-muted);flex-shrink:0;";
							const name = document.createElement("div");
							name.textContent = key;
							name.style.cssText =
								"font-family:var(--mono,monospace);font-size:11px;color:var(--text);" +
								"overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
							left.append(caret, name);

							const rightBadges = document.createElement("div");
							rightBadges.style.cssText = "display:flex;align-items:center;gap:4px;flex-shrink:0;";
							rightBadges.append(makeBadge(source, "muted"), makeBadge(pStatus, tone));

							row.append(left, rightBadges);
							item.append(row);

							if (expanded) {
								const drawer = document.createElement("div");
								drawer.style.cssText =
									"display:flex;flex-direction:column;gap:4px;padding:6px 8px;border-radius:6px;" +
									"background:var(--bg);border:1px solid var(--border);font-size:11px;";
								drawer.append(
									makeRow("Source", source, true),
									makeRow("Status", pStatus, true),
									makeRow("Path", String(p?.path || "-"), true),
								);
								const errMsg = p?.error
									? String(p.error)
									: pStatus === "failed" && rt?.lastApplyError
										? String(rt.lastApplyError)
										: "";
								if (errMsg) {
									const errLine = document.createElement("div");
									errLine.textContent = "Error: " + errMsg;
									errLine.style.cssText =
										"color:var(--err);font-family:var(--mono,monospace);font-size:10.5px;word-break:break-word;margin-top:2px;";
									drawer.append(errLine);
								}
								item.append(drawer);
							}

							item.onclick = () => {
								if (expandedPlugins.has(key)) {
									expandedPlugins.delete(key);
								} else {
									expandedPlugins.add(key);
								}
								renderPluginRoster();
							};

							pluginListEl.append(item);
						}
					};

					rosterCard.append(filterBar, pluginListEl);
					renderPluginRoster();
					content.append(rosterCard);
					// Upstream apps/p4/plugins/admin/plugins-tab.tsx:110-128: Failing now per running host & discovery problems.
					if (ctrl && Array.isArray(ctrl.failures)) {
						const activeFails = ctrl.failures.filter((hf: any) => Array.isArray(hf?.failed) && hf.failed.length > 0);
						if (activeFails.length > 0) {
							const failCard = document.createElement("div");
							failCard.dataset.adminFailing = "";
							failCard.style.cssText =
								"display:flex;flex-direction:column;gap:6px;padding:10px;border-radius:9px;" +
								"background:var(--bg-panel);border:1px solid var(--err);";
							const fTitle = document.createElement("div");
							fTitle.textContent = "Failing now";
							fTitle.style.cssText = "font-weight:700;color:var(--err);";
							failCard.append(fTitle);
							for (const hf of activeFails) {
								for (const fp of hf.failed) {
									const line = document.createElement("div");
									line.textContent = String(fp.plugin || "") + ": " + (Array.isArray(fp.lines) ? fp.lines.join(" ") : "");
									line.style.cssText = "font-size:11px;font-family:var(--mono,monospace);color:var(--text);word-break:break-word;";
									failCard.append(line);
								}
							}
							content.append(failCard);
						}
					}
					if (ctrl && Array.isArray(ctrl.problems) && ctrl.problems.length > 0) {
						const probCard = document.createElement("div");
						probCard.dataset.adminProblems = "";
						probCard.style.cssText =
							"display:flex;flex-direction:column;gap:4px;padding:10px;border-radius:9px;" +
							"background:var(--bg-panel);border:1px solid var(--warn);";
						const pTitle = document.createElement("div");
						pTitle.textContent = "Discovery problems";
						pTitle.style.cssText = "font-weight:700;color:var(--warn);";
						probCard.append(pTitle);
						for (const prob of ctrl.problems) {
							const pLine = document.createElement("div");
							pLine.textContent = String(prob.root || "") + ": " + String(prob.error || "");
							pLine.style.cssText = "font-size:11px;font-family:var(--mono,monospace);color:var(--text);word-break:break-word;";
							probCard.append(pLine);
						}
						content.append(probCard);
					}
				} catch (err) {
					if (!disposed) {
						content.innerHTML = "";
						const errBox = document.createElement("div");
						errBox.textContent = "Failed to load diagnostics: " + String(err);
						errBox.style.cssText =
							"padding:8px 10px;border-radius:8px;background:var(--bg-elev);border:1px solid var(--border);color:var(--err);";
						content.append(errBox);
					}
				} finally {
					if (!disposed) refreshBtn.disabled = false;
				}
			};

			refreshBtn.onclick = () => {
				void renderDiagnostics();
			};
			void renderDiagnostics();

			return () => {
				disposed = true;
				disposeBackupSettings();
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 2. @pig-roam/backup (upstream apps/p4/plugins/backup)
// ---------------------------------------------------------------------------

const p4BackupServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const BackupStatus = local("pig-roam.backup.status", {
	version: 1,
	params: {},
	members: {
		format: str(),
		exportable: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(BackupStatus, () => ({
		format: constant("durable-sqlite"),
		exportable: constant(true),
		status: constant("ready"),
	}));
});
`

const p4BackupWebTS = `import {
	apiFetch,
	createActionError,
	defineFacet,
	getShell,
	isFullFolderPath,
	registerPluginTitle,
	registerThingKindTitle,
	registerThingSettingsPart,
	registerTranslations,
	registerView,
} from "@pig-roam/app/v1/web";

registerPluginTitle("p4.backup", "Backup");
registerThingKindTitle("p4.backup.backup", "Backup");
registerTranslations({
	namespace: "p4.backup",
	locale: "en",
	messages: {
		"backup.plugin": "Backup",
		"backup.kindTitle": "Backup",
		"backup.enable": "Back up this PiG Roam",
		"backup.serverLabel": "This PiG Roam's own data",
		"backup.notBackedUpYet": "Not backed up yet",
		"backup.uploading": "Uploading",
		"backup.backedUp": "Backed up",
		"backup.paused": "Paused",
		"backup.synced": "Synced",
		"backup.retrying": "Retrying",
		"backup.stopped": "Stopped",
		"backup.save": "Save",
		"backup.clear": "Clear",
		"backup.moreSessions": "More sessions",
		"backup.notFolder": "This backup uses a target type not shown here.",
	},
});

function formatBackupStatusText(st: any): string {
	if (!st || !st.state || !st.state.kind) return "Not backed up yet";
	const k = String(st.state.kind);
	const err = st.state.error ? String(st.state.error) : "";
	if (k === "uploading") return "Uploading";
	if (k === "synced") return "Backed up";
	if (k === "retrying") return err ? ("Retrying: " + err) : "Retrying";
	if (k === "paused") return "Paused";
	if (k === "stopped") return err ? ("Stopped: " + err) : "Stopped";
	return k;
}

function renderBackupSettings(
	container: HTMLElement,
	ctx: { workspace: string; thing?: string; readOnly?: boolean; onChanged?: () => void }
): () => void {
	let disposed = false;
	const root = document.createElement("div");
	root.className = "pg-ops-card";
	root.dataset.backupSettings = "";
	container.append(root);

	const errBox = createActionError();
	const load = async () => {
		root.innerHTML = "";
		const head = document.createElement("div");
		head.className = "pg-ops-head";
		const hTitle = document.createElement("span");
		hTitle.className = "pg-ops-title";
		hTitle.textContent = "Continuous Backup";
		const refBtn = document.createElement("button");
		refBtn.type = "button";
		refBtn.className = "pg-ops-btn";
		refBtn.textContent = "Refresh";
		refBtn.onclick = () => { void load(); };
		head.append(hTitle, refBtn);
		root.append(head, errBox.el);

		try {
			const qs = ctx.workspace ? ("?workspace=" + encodeURIComponent(ctx.workspace)) : "";
			const snap = await apiFetch<any>("/api/backup/settings" + qs);
			if (disposed) return;
			if (!snap?.canManage) {
				const hint = document.createElement("div");
				hint.className = "pg-ops-meta";
				hint.textContent = "Manage permission on Backup is required to change backup settings.";
				root.append(hint);
				return;
			}

			// 1. Enable switch ("Back up this PiG Roam")
			const switchRow = document.createElement("label");
			switchRow.className = "pg-ops-row";
			const swLbl = document.createElement("span");
			swLbl.textContent = "Back up this PiG Roam";
			const sw = document.createElement("input");
			sw.type = "checkbox";
			sw.checked = Boolean(snap.enabled);
			sw.dataset.backupEnabled = "";
			sw.disabled = Boolean(ctx.readOnly);
			sw.onchange = async () => {
				sw.disabled = true;
				errBox.clear();
				try {
					await apiFetch("/api/backup/settings", {
						method: "PUT",
						body: JSON.stringify({ workspace: snap.workspace, enabled: sw.checked }),
					});
					ctx.onChanged?.();
					await load();
				} catch (e: any) {
					sw.checked = !sw.checked;
					errBox.set(e?.message || "Could not update backup state.");
					sw.disabled = Boolean(ctx.readOnly);
				}
			};
			switchRow.append(swLbl, sw);
			root.append(switchRow);
			const scope = document.createElement("div");
			scope.className = "pg-ops-meta";
			scope.textContent = "Server and plugin data only. Use JSON export for conversations and session workers. Choose an existing private folder.";
			root.append(scope);

			// 2. TargetForm (Machine dropdown + folder path + Save/Clear)
			const targetForm = document.createElement("form");
			targetForm.className = "pg-ops-form";
			targetForm.dataset.backupTargetForm = "";
			const tgt = snap.target;
			if (tgt && tgt.type && tgt.type !== "folder") {
				const note = document.createElement("div");
				note.className = "pg-ops-meta";
				note.textContent = "This backup uses target type \"" + tgt.type + "\" which is not editable as a folder here.";
				targetForm.append(note);
			}
			const grid = document.createElement("div");
			grid.className = "pg-ops-grid";
			const machSel = document.createElement("select");
			machSel.className = "pg-ops-input";
			machSel.dataset.backupMachine = "";
			machSel.setAttribute("aria-label", "Backup machine");
			const machines: Array<{ thing: string; name: string }> = Array.isArray(snap.machines) ? snap.machines : [];
			for (const m of machines) {
				const o = document.createElement("option");
				o.value = m.thing;
				o.textContent = m.name || m.thing;
				machSel.append(o);
			}
			if (tgt?.settings?.machine && !machines.some((m) => m.thing === tgt.settings.machine)) {
				const o = document.createElement("option");
				o.value = String(tgt.settings.machine);
				o.textContent = String(tgt.settings.machine);
				machSel.append(o);
			}
			if (tgt?.settings?.machine) machSel.value = String(tgt.settings.machine);

			const pathIn = document.createElement("input");
			pathIn.type = "text";
			pathIn.className = "pg-ops-input";
			pathIn.dataset.backupFolder = "";
			pathIn.placeholder = "/path/to/backup-folder";
			pathIn.setAttribute("aria-label", "Backup folder");
			pathIn.value = tgt?.settings?.path ? String(tgt.settings.path) : "";
			grid.append(machSel, pathIn);

			const pathHint = document.createElement("div");
			pathHint.className = "pg-defaults-hint";
			pathHint.textContent = "The folder must be a full path.";

			const btnRow = document.createElement("div");
			btnRow.className = "pg-ops-row-actions";
			const saveBtn = document.createElement("button");
			saveBtn.type = "submit";
			saveBtn.className = "pg-ops-btn-primary";
			saveBtn.dataset.backupTargetSave = "";
			saveBtn.textContent = "Save";
			const syncSave = () => {
				const ok = Boolean(machSel.value) && isFullFolderPath(pathIn.value);
				pathHint.hidden = pathIn.value.trim() === "" || isFullFolderPath(pathIn.value);
				saveBtn.disabled = Boolean(ctx.readOnly) || !ok;
			};
			machSel.onchange = syncSave;
			pathIn.oninput = syncSave;
			syncSave();
			btnRow.append(saveBtn);

			if (tgt) {
				const clearBtn = document.createElement("button");
				clearBtn.type = "button";
				clearBtn.className = "pg-ops-btn-danger";
				clearBtn.dataset.backupTargetClear = "";
				clearBtn.textContent = "Clear";
				clearBtn.disabled = Boolean(ctx.readOnly);
				clearBtn.onclick = async () => {
					clearBtn.disabled = true;
					errBox.clear();
					try {
						await apiFetch("/api/backup/settings?workspace=" + encodeURIComponent(snap.workspace), {
							method: "DELETE",
						});
						ctx.onChanged?.();
						await load();
					} catch (e: any) {
						errBox.set(e?.message || "Could not clear backup target.");
						clearBtn.disabled = Boolean(ctx.readOnly);
					}
				};
				btnRow.append(clearBtn);
			}
			targetForm.onsubmit = async (ev: SubmitEvent) => {
				ev.preventDefault();
				if (saveBtn.disabled) return;
				saveBtn.disabled = true;
				errBox.clear();
				try {
					await apiFetch("/api/backup/settings", {
						method: "PUT",
						body: JSON.stringify({
							workspace: snap.workspace,
							machine: machSel.value,
							folder: pathIn.value.trim(),
						}),
					});
					ctx.onChanged?.();
					await load();
				} catch (e: any) {
					errBox.set(e?.message || "Could not save backup target.");
					syncSave();
				}
			};
			targetForm.append(grid, pathHint, btnRow);
			root.append(targetForm);

			// 3. Server store status ("This PiG Roam's own data")
			const srvRow = document.createElement("div");
			srvRow.className = "pg-ops-row";
			srvRow.dataset.backupServerStatus = "";
			const srvLbl = document.createElement("span");
			srvLbl.textContent = "This PiG Roam's own data";
			const srvVal = document.createElement("span");
			srvVal.className = "pg-ops-meta";
			srvVal.textContent = formatBackupStatusText(snap.server);
			srvRow.append(srvLbl, srvVal);
			root.append(srvRow);

			// 4. Session counts & collapsible state folds
			const counts = snap.counts || {};
			const states: Array<{ key: "synced" | "retrying" | "paused" | "stopped"; label: string; count: number }> = [
				{ key: "synced", label: "Synced", count: Number(counts.synced || 0) },
				{ key: "retrying", label: "Retrying", count: Number(counts.retrying || 0) },
				{ key: "paused", label: "Paused", count: Number(counts.paused || 0) },
				{ key: "stopped", label: "Stopped", count: Number(counts.stopped || 0) },
			];
			for (const st of states) {
				const det = document.createElement("details");
				det.className = "pg-backup-fold";
				det.dataset.backupFold = st.key;
				const sum = document.createElement("summary");
				sum.className = "pg-backup-fold-summary";
				sum.textContent = st.label + " (" + st.count + ")";
				const bodyList = document.createElement("div");
				bodyList.className = "pg-ops-list";
				det.append(sum, bodyList);
				let loaded = false;
				let nextCursor = "";
				const fetchFold = async (append: boolean) => {
					try {
						const qs2 = new URLSearchParams({
							workspace: snap.workspace,
							state: st.key,
						});
						if (append && nextCursor) qs2.set("after", nextCursor);
						const page = await apiFetch<any>("/api/backup/sessions?" + qs2.toString());
						if (disposed) return;
						if (!append) bodyList.innerHTML = "";
						const rows: any[] = Array.isArray(page?.rows) ? page.rows : [];
						if (!append && rows.length === 0) {
							const empty = document.createElement("div");
							empty.className = "pg-ops-meta";
							empty.textContent = "No sessions in this state.";
							bodyList.append(empty);
						} else {
							const existingMore = bodyList.querySelector("[data-backup-more]");
							if (existingMore) existingMore.remove();
							for (const r of rows) {
								const rowEl = document.createElement("div");
								rowEl.className = "pg-ops-row";
								const nm = document.createElement("span");
								nm.textContent = String(r.name || r.session);
								const detTxt = document.createElement("span");
								detTxt.className = "pg-ops-meta";
								const since = r.changedAt ? ("Since " + new Date(r.changedAt).toLocaleString()) : "";
								const detail = r.state?.error || r.state?.reason || "";
								detTxt.textContent = [detail, since].filter(Boolean).join(" · ");
								rowEl.append(nm, detTxt);
								bodyList.append(rowEl);
							}
							nextCursor = String(page?.next || "");
							if (page?.moreAfter && nextCursor) {
								const moreBtn = document.createElement("button");
								moreBtn.type = "button";
								moreBtn.className = "pg-ops-btn";
								moreBtn.dataset.backupMore = st.key;
								moreBtn.textContent = "More sessions";
								moreBtn.onclick = () => { void fetchFold(true); };
								bodyList.append(moreBtn);
							}
						}
					} catch (e: any) {
						if (!disposed) {
							bodyList.innerHTML = "";
							bodyList.append(createActionError(e?.message || "Failed to load sessions.").el);
						}
					}
				};
				det.addEventListener("toggle", () => {
					if (det.open && !loaded) {
						loaded = true;
						void fetchFold(false);
					}
				});
				root.append(det);
			}
		} catch (e: any) {
			if (!disposed) {
				errBox.set(e?.message || "Backup settings unavailable.");
			}
		}
	};
	void load();
	return () => {
		disposed = true;
	};
}

registerThingSettingsPart("p4.backup.backup", renderBackupSettings);

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.backup.inspector",
		slot: "inspector",
		title: "Backup",
		order: 120,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const wrap = document.createElement("div");
			wrap.dataset.settingsPluginsTab = "~plugins";
			wrap.style.cssText =
				"display:flex;flex-direction:column;gap:10px;padding:10px;font-size:12px;color:var(--text);";

			const title = document.createElement("div");
			title.textContent = "Backup & Restore";
			title.style.cssText = "font-weight:700;font-size:13px;color:var(--text);";

			const settingsHost = document.createElement("div");
			const disposeBackupSettings = renderBackupSettings(settingsHost, { workspace: "" });

			const storeCard = document.createElement("div");
			storeCard.style.cssText =
				"display:flex;flex-direction:column;gap:6px;padding:10px;border-radius:9px;" +
				"background:var(--bg-panel);border:1px solid var(--border);";

			const dbStatus = document.createElement("div");
			dbStatus.textContent = "Checking Durable SQLite storage...";
			dbStatus.style.color = "var(--text-muted)";

			const dbPathEl = document.createElement("div");
			dbPathEl.style.cssText =
				"font-family:var(--mono,monospace);font-size:11px;padding:6px 8px;border-radius:7px;" +
				"background:var(--bg);border:1px solid var(--border);color:var(--text);word-break:break-all;";
			dbPathEl.textContent = "-";

			storeCard.append(dbStatus, dbPathEl);

			// Full Chord + Durable Backup Export
			const exportCard = document.createElement("div");
			exportCard.style.cssText =
				"display:flex;flex-direction:column;gap:8px;padding:10px;border-radius:9px;" +
				"background:var(--bg-panel);border:1px solid var(--border);";

			const exportHead = document.createElement("div");
			exportHead.textContent = "Export Backup (Chord + Durable)";
			exportHead.style.cssText = "font-weight:600;color:var(--text);";

			const exportDesc = document.createElement("div");
			exportDesc.textContent =
				"Download a full JSON bundle containing Chord app state and Durable metadata as pig-roam-backup.json.";
			exportDesc.style.cssText = "font-size:11.5px;color:var(--text-muted);line-height:1.4;";

			const exportBtn = document.createElement("button");
			exportBtn.type = "button";
			exportBtn.textContent = "Export Backup JSON";
			exportBtn.style.cssText =
				"padding:7px 10px;border-radius:8px;border:0;cursor:pointer;font-size:12px;font-weight:600;" +
				"background:var(--accent);color:var(--on-accent);";

			const exportMsg = document.createElement("div");
			exportMsg.style.cssText = "font-size:11.5px;color:var(--text-muted);";

			exportCard.append(exportHead, exportDesc, exportBtn, exportMsg);

			// Import Backup Card
			const importCard = document.createElement("div");
			importCard.style.cssText =
				"display:flex;flex-direction:column;gap:8px;padding:10px;border-radius:9px;" +
				"background:var(--bg-panel);border:1px solid var(--border);";

			const importHead = document.createElement("div");
			importHead.textContent = "Import Backup";
			importHead.style.cssText = "font-weight:600;color:var(--text);";

			const importDesc = document.createElement("div");
			importDesc.textContent =
				"Restore a previously exported pig-roam-backup.json bundle into the active Chord runtime.";
			importDesc.style.cssText = "font-size:11.5px;color:var(--text-muted);line-height:1.4;";

			const fileInput = document.createElement("input");
			fileInput.type = "file";
			fileInput.accept = ".json";
			fileInput.style.cssText =
				"width:100%;box-sizing:border-box;padding:6px 8px;border-radius:7px;font-size:11.5px;" +
				"background:var(--bg);color:var(--text);border:1px solid var(--border);";

			const importBtn = document.createElement("button");
			importBtn.type = "button";
			importBtn.textContent = "Import Backup";
			importBtn.style.cssText =
				"padding:7px 10px;border-radius:8px;cursor:pointer;font-size:12px;font-weight:600;" +
				"background:var(--bg-elev);color:var(--text);border:1px solid var(--border);";

			const importMsg = document.createElement("div");
			importMsg.style.cssText = "font-size:11.5px;color:var(--text-muted);word-break:break-word;";
			importMsg.textContent = "Select a .json backup file to restore.";

			importCard.append(importHead, importDesc, fileInput, importBtn, importMsg);

			const guideCard = document.createElement("div");
			guideCard.style.cssText =
				"display:flex;flex-direction:column;gap:5px;padding:10px;border-radius:9px;" +
				"background:var(--bg-elev);border:1px solid var(--border);";

			const guideTitle = document.createElement("div");
			guideTitle.textContent = "Backup Guidance";
			guideTitle.style.cssText = "font-weight:600;color:var(--text);";

			const tips = [
				"Use sqlite3 <durablePath> \".backup backup.sqlite\" for a consistent hot SQLite backup.",
				"Preserve the plugins directory alongside the Durable SQLite file to restore custom Chord facets.",
				"JSON backups exported via /api/backup/export never include plaintext vault secrets.",
			];
			guideCard.append(guideTitle);
			for (const tip of tips) {
				const li = document.createElement("div");
				li.textContent = "• " + tip;
				li.style.cssText = "font-size:11.5px;color:var(--text-muted);line-height:1.45;";
				guideCard.append(li);
			}

			wrap.append(title, settingsHost, storeCard, exportCard, importCard, guideCard);
			el.append(wrap);

			let disposed = false;

			const fetchRuntime = async () => {
				try {
					const rt = sh && typeof sh.apiFetch === "function"
						? await sh.apiFetch("/api/runtime")
						: await fetch("/api/runtime").then((r) => r.json());
					if (disposed) return;
					const active = Boolean(rt?.durableActive);
					const count = Number(rt?.durableSessions ?? 0);
					dbStatus.textContent =
						(active ? "Durable SQLite active" : "Durable SQLite offline") +
						" · " + count + " session" + (count === 1 ? "" : "s");
					dbStatus.style.color = active ? "var(--ok)" : "var(--warn)";
					dbPathEl.textContent = String(rt?.durablePath || rt?.dataDir || "not configured");
				} catch (err) {
					if (!disposed) {
						dbStatus.textContent = "Unable to read runtime backup status: " + String(err);
						dbStatus.style.color = "var(--err)";
					}
				}
			};

			exportBtn.onclick = async () => {
				exportBtn.disabled = true;
				exportMsg.textContent = "Exporting backup from /api/backup/export...";
				exportMsg.style.color = "var(--warn)";
				try {
					const exported = await (sh && typeof sh.apiFetch === "function"
						? sh.apiFetch("/api/backup/export")
						: fetch("/api/backup/export", { headers: { Accept: "application/json" } }).then((r) => { if (!r.ok) throw new Error("HTTP " + r.status); return r.json(); }));
					const text = typeof exported === "string" ? exported : JSON.stringify(exported, null, 2);
					if (disposed) return;
					const blob = new Blob([text], { type: "application/json" });
					const url = URL.createObjectURL(blob);
					const link = document.createElement("a");
					link.href = url;
					link.download = "pig-roam-backup.json";
					document.body.append(link);
					link.click();
					link.remove();
					URL.revokeObjectURL(url);
					exportMsg.textContent = "Downloaded pig-roam-backup.json (" + blob.size + " bytes).";
					exportMsg.style.color = "var(--ok)";
				} catch (err) {
					if (!disposed) {
						exportMsg.textContent = "Export failed: " + String(err);
						exportMsg.style.color = "var(--err)";
					}
				} finally {
					if (!disposed) exportBtn.disabled = false;
				}
			};

			importBtn.onclick = async () => {
				const file = fileInput.files && fileInput.files[0];
				if (!file) {
					importMsg.textContent = "Choose a .json backup file first.";
					importMsg.style.color = "var(--warn)";
					return;
				}
				importBtn.disabled = true;
				importMsg.textContent = "Importing " + file.name + "...";
				importMsg.style.color = "var(--warn)";
				try {
					const raw = await file.text();
					const bundle = JSON.parse(raw);
					if (bundle?.pluginsArchiveBase64 && !window.confirm("Replace all JavaScript plugin data on this device?")) {
						importMsg.textContent = "Import canceled.";
						return;
					}
					const data = await (sh && typeof sh.apiFetch === "function"
						? sh.apiFetch("/api/backup/import", { method: "POST", body: raw })
						: fetch("/api/backup/import", {
							method: "POST",
							headers: { "Content-Type": "application/json", Accept: "application/json" },
							body: raw,
						}).then(async (r) => {
							const d = await r.json().catch(() => null);
							if (!r.ok) throw new Error((d && d.error) || ("HTTP " + r.status));
							return d;
						}));
					if (disposed) return;
					const importedKeys = Array.isArray(data?.importedKeys)
						? data.importedKeys.length
						: Number(data?.importedKeys ?? 0);
					const missing = Number(data?.missing ?? 0);
					importMsg.textContent = "Import complete: " + Number(data?.conversations ?? 0) + " conversations restored, " + Number(data?.kept ?? 0) + " already here, " + importedKeys + " items in all." +
						(missing ? " " + missing + " are not in this backup: it was made before backups held conversations." : "") +
						(data?.pluginsMissing ? " No JavaScript plugin store in this backup. It cannot restore all plugin data." : "");
					importMsg.style.color = "var(--ok)";
					fileInput.value = "";
					void fetchRuntime();
				} catch (err) {
					if (!disposed) {
						importMsg.textContent = "Import failed: " + String(err);
						importMsg.style.color = "var(--err)";
					}
				} finally {
					if (!disposed) importBtn.disabled = false;
				}
			};

			void fetchRuntime();

			return () => {
				disposed = true;
				disposeBackupSettings();
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 3. @pig-roam/control (upstream apps/p4/plugins/control)
// ---------------------------------------------------------------------------

const p4ControlServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const ControlStatus = local("pig-roam.control.status", {
	version: 1,
	params: {},
	members: {
		applyEnabled: bool(),
		stopEnabled: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(ControlStatus, () => ({
		applyEnabled: constant(true),
		stopEnabled: constant(true),
		status: constant("ready"),
	}));
});
`

const p4OpsWebTS = `
function mountOpsSettingsPanels(
	container: HTMLElement,
	fetchJSON: (path: string, opts?: RequestInit) => Promise<any>,
	isDisposed: () => boolean,
	sh: any,
	PANE_OPENS_ATTR: string,
): void {
	const makeOpsCard = (titleText: string, dataAttr: string) => {
		const card = document.createElement("section");
		card.className = "pg-ops-card";
		card.setAttribute(dataAttr, "");
		const head = document.createElement("div");
		head.className = "pg-ops-head";
		const hTitle = document.createElement("span");
		hTitle.className = "pg-ops-title";
		hTitle.textContent = titleText;
		const refresh = document.createElement("button");
		refresh.type = "button";
		refresh.className = "pg-ops-btn";
		refresh.textContent = "Refresh";
		head.append(hTitle, refresh);
		card.append(head);
		return { card, refresh };
	};

	// 1. SSH Hosts panel (/api/ssh/config-hosts, /api/ssh/hosts, /api/ssh/test)
	const sshSec = makeOpsCard("SSH Hosts", "data-ssh-settings");
	const sshCfgList = document.createElement("div");
	sshCfgList.className = "pg-ops-list";
	const sshSavedList = document.createElement("div");
	sshSavedList.className = "pg-ops-list";
	const sshStatus = document.createElement("div");
	sshStatus.className = "pg-ops-meta";

	const sshForm = document.createElement("form");
	sshForm.className = "pg-ops-form";
	const sshGrid = document.createElement("div");
	sshGrid.className = "pg-ops-grid";
	const sshAliasIn = document.createElement("input");
	sshAliasIn.className = "pg-ops-input";
	sshAliasIn.placeholder = "Alias (e.g. prod-box)";
	sshAliasIn.dataset.sshAlias = "";
	const sshHostIn = document.createElement("input");
	sshHostIn.className = "pg-ops-input";
	sshHostIn.placeholder = "Hostname or IP";
	sshHostIn.required = true;
	sshHostIn.dataset.sshHostname = "";
	const sshUserIn = document.createElement("input");
	sshUserIn.className = "pg-ops-input";
	sshUserIn.placeholder = "User (optional)";
	sshUserIn.dataset.sshUser = "";
	const sshPortIn = document.createElement("input");
	sshPortIn.className = "pg-ops-input";
	sshPortIn.type = "number";
	sshPortIn.min = "1";
	sshPortIn.max = "65535";
	sshPortIn.value = "22";
	sshPortIn.placeholder = "Port";
	sshPortIn.dataset.sshPort = "";
	sshGrid.append(sshAliasIn, sshHostIn, sshUserIn, sshPortIn);
	const sshFormBtns = document.createElement("div");
	sshFormBtns.className = "pg-ops-row-actions";
	const sshAddBtn = document.createElement("button");
	sshAddBtn.type = "submit";
	sshAddBtn.className = "pg-ops-btn-primary";
	sshAddBtn.textContent = "Save SSH Host";
	const sshProbeBtn = document.createElement("button");
	sshProbeBtn.type = "button";
	sshProbeBtn.className = "pg-ops-btn";
	sshProbeBtn.textContent = "Test TCP";
	sshProbeBtn.dataset.sshTestRun = "";
	sshFormBtns.append(sshAddBtn, sshProbeBtn);
	sshForm.append(sshGrid, sshFormBtns);
	sshSec.card.append(sshCfgList, sshSavedList, sshForm, sshStatus);

	const loadSSH = async () => {
		try {
			const [cfgRes, savedRes] = await Promise.all([
				fetchJSON("/api/ssh/config-hosts").catch(() => ({ hosts: [] })),
				fetchJSON("/api/ssh/hosts").catch(() => ({ hosts: [] })),
			]);
			if (isDisposed()) return;
			sshCfgList.innerHTML = "";
			const cfgHosts = Array.isArray(cfgRes?.hosts) ? cfgRes.hosts : [];
			if (cfgHosts.length > 0) {
				const sub = document.createElement("div");
				sub.className = "pg-ops-meta";
				sub.textContent = "Discovered ~/.ssh/config (" + cfgHosts.length + ")";
				sshCfgList.append(sub);
				for (const ch of cfgHosts) {
					const row = document.createElement("div");
					row.className = "pg-ops-row";
					row.dataset.sshConfigAlias = String(ch.alias || "");
					const main = document.createElement("div");
					main.className = "pg-ops-row-main";
					const title = document.createElement("span");
					title.textContent = String(ch.alias || "");
					const meta = document.createElement("span");
					meta.className = "pg-ops-meta";
					meta.textContent = (ch.user ? (ch.user + "@") : "") + (ch.hostname || ch.alias) + (ch.port ? (":" + ch.port) : "");
					main.append(title, meta);
					const useBtn = document.createElement("button");
					useBtn.type = "button";
					useBtn.className = "pg-ops-btn";
					useBtn.textContent = "Use";
					useBtn.onclick = () => {
						sshAliasIn.value = String(ch.alias || "");
						sshHostIn.value = String(ch.hostname || ch.alias || "");
						sshUserIn.value = String(ch.user || "");
						sshPortIn.value = String(ch.port || 22);
					};
					row.append(main, useBtn);
					sshCfgList.append(row);
				}
			}

			sshSavedList.innerHTML = "";
			const saved = Array.isArray(savedRes?.hosts) ? savedRes.hosts : [];
			if (saved.length === 0) {
				const empty = document.createElement("div");
				empty.className = "pg-ops-meta";
				empty.textContent = "No saved SSH hosts.";
				sshSavedList.append(empty);
			}
			for (const h of saved) {
				const row = document.createElement("div");
				row.className = "pg-ops-row";
				row.dataset.sshHostId = String(h.id || "");
				const main = document.createElement("div");
				main.className = "pg-ops-row-main";
				const title = document.createElement("span");
				title.textContent = String(h.alias || h.hostname || "");
				const meta = document.createElement("span");
				meta.className = "pg-ops-meta";
				meta.textContent = (h.user ? (h.user + "@") : "") + String(h.hostname || "") + ":" + String(h.port || 22);
				main.append(title, meta);
				const acts = document.createElement("div");
				acts.className = "pg-ops-row-actions";
				const testBtn = document.createElement("button");
				testBtn.type = "button";
				testBtn.className = "pg-ops-btn";
				testBtn.textContent = "Test";
				testBtn.onclick = async () => {
					testBtn.disabled = true;
					try {
						const res = await fetchJSON("/api/ssh/test", {
							method: "POST",
							body: JSON.stringify({ id: h.id, hostname: h.hostname, port: h.port }),
						});
						if (isDisposed()) return;
						sshStatus.textContent = res?.reachable
							? ("Reachable: " + h.hostname + ":" + h.port + " (" + res.latencyMs + "ms)")
							: ("Unreachable: " + h.hostname + ":" + h.port + (res?.error ? " · " + res.error : ""));
					} catch (e: any) {
						if (!isDisposed()) sshStatus.textContent = "Test failed: " + String(e?.message || e);
					} finally {
						if (!isDisposed()) testBtn.disabled = false;
					}
				};
				const delBtn = document.createElement("button");
				delBtn.type = "button";
				delBtn.className = "pg-ops-btn-danger";
				delBtn.textContent = "Remove";
				delBtn.onclick = async () => {
					delBtn.disabled = true;
					try {
						await fetchJSON("/api/ssh/hosts/" + encodeURIComponent(String(h.id)), { method: "DELETE" });
						await loadSSH();
					} catch (e: any) {
						if (!isDisposed()) sshStatus.textContent = "Remove failed: " + String(e?.message || e);
					}
				};
				acts.append(testBtn, delBtn);
				row.append(main, acts);
				sshSavedList.append(row);
			}
		} catch (e: any) {
			if (!isDisposed()) sshStatus.textContent = "SSH hosts error: " + String(e?.message || e);
		}
	};

	sshForm.onsubmit = async (ev) => {
		ev.preventDefault();
		sshAddBtn.disabled = true;
		sshStatus.textContent = "Saving SSH host...";
		try {
			await fetchJSON("/api/ssh/hosts", {
				method: "POST",
				body: JSON.stringify({
					alias: sshAliasIn.value.trim(),
					hostname: sshHostIn.value.trim(),
					user: sshUserIn.value.trim(),
					port: Number(sshPortIn.value || 22),
				}),
			});
			if (isDisposed()) return;
			sshAliasIn.value = "";
			sshHostIn.value = "";
			sshUserIn.value = "";
			sshPortIn.value = "22";
			sshStatus.textContent = "SSH host saved.";
			await loadSSH();
		} catch (e: any) {
			if (!isDisposed()) sshStatus.textContent = "Save failed: " + String(e?.message || e);
		} finally {
			if (!isDisposed()) sshAddBtn.disabled = false;
		}
	};
	sshProbeBtn.onclick = async () => {
		sshProbeBtn.disabled = true;
		sshStatus.textContent = "Probing TCP reachability...";
		try {
			const res = await fetchJSON("/api/ssh/test", {
				method: "POST",
				body: JSON.stringify({ hostname: sshHostIn.value.trim(), port: Number(sshPortIn.value || 22) }),
			});
			if (!isDisposed()) {
				sshStatus.textContent = res?.reachable
					? ("Reachable (" + res.latencyMs + "ms)")
					: ("Unreachable" + (res?.error ? ": " + res.error : ""));
			}
		} catch (e: any) {
			if (!isDisposed()) sshStatus.textContent = "Test error: " + String(e?.message || e);
		} finally {
			if (!isDisposed()) sshProbeBtn.disabled = false;
		}
	};
	sshSec.refresh.onclick = () => { void loadSSH(); };

	// 2. Port Forwards panel (/api/ports/forwards)
	const portsSec = makeOpsCard("Port Forwards", "data-ports-settings");
	const portsList = document.createElement("div");
	portsList.className = "pg-ops-list";
	const portsStatus = document.createElement("div");
	portsStatus.className = "pg-ops-meta";
	const portsForm = document.createElement("form");
	portsForm.className = "pg-ops-form";
	const portsGrid = document.createElement("div");
	portsGrid.className = "pg-ops-grid";
	const pfNameIn = document.createElement("input");
	pfNameIn.className = "pg-ops-input";
	pfNameIn.placeholder = "Name (e.g. Vite Dev)";
	pfNameIn.maxLength = 40;
	const pfHostIn = document.createElement("select");
	pfHostIn.className = "pg-ops-input";
	for (const hOpt of ["127.0.0.1", "::1"]) {
		const o = document.createElement("option");
		o.value = hOpt;
		o.textContent = hOpt;
		pfHostIn.append(o);
	}
	const pfLocalPortIn = document.createElement("input");
	pfLocalPortIn.className = "pg-ops-input";
	pfLocalPortIn.type = "number";
	pfLocalPortIn.min = "1";
	pfLocalPortIn.max = "65535";
	pfLocalPortIn.placeholder = "Local port (1..65535)";
	pfLocalPortIn.required = true;
	const pfTargetPortIn = document.createElement("input");
	pfTargetPortIn.className = "pg-ops-input";
	pfTargetPortIn.type = "number";
	pfTargetPortIn.min = "1";
	pfTargetPortIn.max = "65535";
	pfTargetPortIn.placeholder = "Target port (optional)";
	portsGrid.append(pfNameIn, pfHostIn, pfLocalPortIn, pfTargetPortIn);
	const pfSubmit = document.createElement("button");
	pfSubmit.type = "submit";
	pfSubmit.className = "pg-ops-btn-primary";
	pfSubmit.dataset.portsForwardPort = "";
	pfSubmit.textContent = "Forward a port";
	portsForm.append(portsGrid, pfSubmit);
	portsSec.card.append(portsList, portsForm, portsStatus);

	const loadPorts = async () => {
		try {
			const res = await fetchJSON("/api/ports/forwards?probe=1");
			if (isDisposed()) return;
			portsList.innerHTML = "";
			const rows = Array.isArray(res?.forwards) ? res.forwards : [];
			if (rows.length === 0) {
				const empty = document.createElement("div");
				empty.className = "pg-ops-meta";
				empty.textContent = "No port forwards registered.";
				portsList.append(empty);
			}
			for (const fw of rows) {
				const row = document.createElement("div");
				row.className = "pg-ops-row";
				row.dataset.portsForward = String(fw.id || "");
				const main = document.createElement("div");
				main.className = "pg-ops-row-main";
				const title = document.createElement("span");
				title.textContent = (fw.name ? (fw.name + " · ") : "") + "port " + String(fw.localPort);
				const meta = document.createElement("span");
				meta.className = "pg-ops-meta";
				meta.textContent = String(fw.url || "") + " → :" + String(fw.targetPort || fw.localPort);
				main.append(title, meta);
				const acts = document.createElement("div");
				acts.className = "pg-ops-row-actions";
				const badge = document.createElement("span");
				badge.className = "pg-ops-badge " + (fw.healthy ? "pg-ops-badge-ok" : "pg-ops-badge-warn");
				badge.textContent = fw.probed ? (fw.healthy ? ("healthy " + fw.latencyMs + "ms") : "offline") : "saved";
				const closeBtn = document.createElement("button");
				closeBtn.type = "button";
				closeBtn.className = "pg-ops-btn-danger";
				closeBtn.textContent = "Close";
				closeBtn.onclick = async () => {
					closeBtn.disabled = true;
					try {
						await fetchJSON("/api/ports/forwards/" + encodeURIComponent(String(fw.id)), { method: "DELETE" });
						await loadPorts();
					} catch (e: any) {
						if (!isDisposed()) portsStatus.textContent = "Close failed: " + String(e?.message || e);
					}
				};
				acts.append(badge, closeBtn);
				row.append(main, acts);
				portsList.append(row);
			}
		} catch (e: any) {
			if (!isDisposed()) portsStatus.textContent = "Ports error: " + String(e?.message || e);
		}
	};
	portsForm.onsubmit = async (ev) => {
		ev.preventDefault();
		pfSubmit.disabled = true;
		portsStatus.textContent = "Registering port forward...";
		try {
			await fetchJSON("/api/ports/forwards", {
				method: "POST",
				body: JSON.stringify({
					name: pfNameIn.value.trim(),
					localHost: pfHostIn.value,
					localPort: Number(pfLocalPortIn.value),
					targetPort: pfTargetPortIn.value ? Number(pfTargetPortIn.value) : 0,
					probe: true,
				}),
			});
			if (isDisposed()) return;
			pfNameIn.value = "";
			pfLocalPortIn.value = "";
			pfTargetPortIn.value = "";
			portsStatus.textContent = "Port forward saved.";
			await loadPorts();
		} catch (e: any) {
			if (!isDisposed()) portsStatus.textContent = "Save failed: " + String(e?.message || e);
		} finally {
			if (!isDisposed()) pfSubmit.disabled = false;
		}
	};
	portsSec.refresh.onclick = () => { void loadPorts(); };

	// 3. MCP Config Discovery panel (/api/mcp/config, redacted env & auth headers)
	const mcpSec = makeOpsCard("MCP Config (mcp.json)", "data-mcp-config");
	const mcpNotice = document.createElement("div");
	mcpNotice.className = "pg-ops-meta";
	mcpNotice.textContent = "Read-only discovery; env values and auth header values are redacted.";
	const mcpList = document.createElement("div");
	mcpList.className = "pg-ops-list";
	mcpSec.card.append(mcpNotice, mcpList);

	const loadMCPConfig = async () => {
		try {
			const res = await fetchJSON("/api/mcp/config");
			if (isDisposed()) return;
			mcpList.innerHTML = "";
			const servers = Array.isArray(res?.servers) ? res.servers : [];
			if (servers.length === 0) {
				const empty = document.createElement("div");
				empty.className = "pg-ops-meta";
				empty.textContent = "No mcp.json servers discovered.";
				mcpList.append(empty);
				return;
			}
			for (const srv of servers) {
				const row = document.createElement("div");
				row.className = "pg-ops-row";
				row.dataset.mcpServer = String(srv.name || "");
				const main = document.createElement("div");
				main.className = "pg-ops-row-main";
				const title = document.createElement("span");
				title.textContent = String(srv.name || "") + " (" + String(srv.transport || "stdio") + ")";
				const meta = document.createElement("span");
				meta.className = "pg-ops-meta";
				const envKeys = Array.isArray(srv.envKeys) && srv.envKeys.length > 0 ? ("env:[" + srv.envKeys.join(",") + "]") : "";
				const hdrs = Array.isArray(srv.configuredHeaders) && srv.configuredHeaders.length > 0 ? ("headers:[" + srv.configuredHeaders.join(",") + "]") : "";
				meta.textContent = [srv.source, srv.commandOrUrl, envKeys, hdrs].filter(Boolean).join(" · ");
				main.append(title, meta);
				const badge = document.createElement("span");
				badge.className = "pg-ops-badge " + (srv.enabled ? "pg-ops-badge-ok" : "pg-ops-badge-warn");
				badge.textContent = srv.enabled ? "enabled" : "disabled";
				row.append(main, badge);
				mcpList.append(row);
			}
		} catch (e: any) {
			if (!isDisposed()) {
				mcpList.textContent = "MCP discovery error: " + String(e?.message || e);
			}
		}
	};
	mcpSec.refresh.onclick = () => { void loadMCPConfig(); };

	// 4. Terminals quick list / New control with ERNDL-1770 data-pane-opens
	const termSec = makeOpsCard("Terminals", "data-terminals-pane");
	const termList = document.createElement("div");
	termList.className = "pg-ops-list";
	const termNewBtn = document.createElement("button");
	termNewBtn.type = "button";
	termNewBtn.className = "pg-ops-btn-primary";
	termNewBtn.dataset.terminalsNew = "";
	termNewBtn.setAttribute(PANE_OPENS_ATTR, "terminals:new");
	termNewBtn.textContent = "New Terminal";
	const termMsg = document.createElement("div");
	termMsg.className = "pg-ops-meta";
	termSec.card.append(termNewBtn, termList, termMsg);

	const loadTerminals = async () => {
		try {
			const res = sh && typeof sh.listTerminals === "function"
				? await sh.listTerminals()
				: await fetchJSON("/api/terminals");
			if (isDisposed()) return;
			termList.innerHTML = "";
			const items = Array.isArray(res?.terminals) ? res.terminals : [];
			if (items.length === 0) {
				const empty = document.createElement("div");
				empty.className = "pg-ops-meta";
				empty.textContent = res?.supported === false ? (res?.reason || "Terminals unavailable.") : "No active terminals.";
				termList.append(empty);
				return;
			}
			for (const item of items) {
				const row = document.createElement("div");
				row.className = "pg-ops-row";
				const openBtn = document.createElement("button");
				openBtn.type = "button";
				openBtn.className = "pg-ops-btn";
				openBtn.dataset.terminalsItem = String(item.id || "");
				openBtn.setAttribute(PANE_OPENS_ATTR, "terminal:" + String(item.id || ""));
				openBtn.textContent = String(item.id || "terminal") + (item.cwd ? (" · " + String(item.cwd)) : "");
				const closeBtn = document.createElement("button");
				closeBtn.type = "button";
				closeBtn.className = "pg-ops-btn-danger";
				closeBtn.textContent = "Kill";
				closeBtn.onclick = async () => {
					if (sh && typeof sh.closeTerminal === "function") await sh.closeTerminal(String(item.id));
					await loadTerminals();
				};
				row.append(openBtn, closeBtn);
				termList.append(row);
			}
		} catch (e: any) {
			if (!isDisposed()) termMsg.textContent = "Terminals unavailable: " + String(e?.message || e);
		}
	};
	termNewBtn.onclick = async () => {
		termNewBtn.disabled = true;
		try {
			if (sh && typeof sh.openTerminal === "function") {
				const opened = await sh.openTerminal();
				termMsg.textContent = "Opened terminal " + String(opened?.terminal?.id || "");
			}
			await loadTerminals();
		} catch (e: any) {
			if (!isDisposed()) termMsg.textContent = "Open terminal failed: " + String(e?.message || e);
		} finally {
			if (!isDisposed()) termNewBtn.disabled = false;
		}
	};
	termSec.refresh.onclick = () => { void loadTerminals(); };

	container.append(sshSec.card, portsSec.card, mcpSec.card, termSec.card);
	void loadSSH();
	void loadPorts();
	void loadMCPConfig();
	void loadTerminals();
}
`

const p4ControlWebTS = `import { defineFacet, PANE_OPENS, registerView, getShell } from "@pig-roam/app/v1/web";
` + p4OpsWebTS + `
export default defineFacet(() => {
	return registerView({
		id: "pig-roam.control.inspector",
		slot: "inspector",
		title: "Control",
		order: 130,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const fetchJSON = async (path: string, opts?: RequestInit) => {
				if (sh && typeof sh.apiFetch === "function") return sh.apiFetch(path, opts);
				const res = await fetch(path, {
					...opts,
					headers: {
						Accept: "application/json",
						...(opts?.body ? { "Content-Type": "application/json" } : {}),
						...(opts?.headers || {}),
					},
				});
				if (!res.ok) throw new Error(path + " returned HTTP " + res.status);
				return res.json();
			};

			const wrap = document.createElement("div");
			wrap.dataset.settingsPluginsTab = "~plugins";
			wrap.style.cssText =
				"display:flex;flex-direction:column;gap:10px;padding:10px;font-size:12px;color:var(--text);";

			const title = document.createElement("div");
			title.textContent = "Runtime Control";
			title.style.cssText = "font-weight:700;font-size:13px;color:var(--text);";

			const summary = document.createElement("div");
			summary.style.cssText =
				"padding:8px 10px;border-radius:8px;background:var(--bg-elev);border:1px solid var(--border);" +
				"font-size:11.5px;color:var(--text-muted);";

			const activeRunCard = document.createElement("div");
			activeRunCard.style.cssText =
				"display:none;align-items:center;justify-content:space-between;gap:8px;padding:8px 10px;" +
				"border-radius:8px;background:var(--bg-panel);border:1px solid var(--warn);";

			const activeRunInfo = document.createElement("div");
			activeRunInfo.style.cssText = "display:flex;flex-direction:column;gap:2px;min-width:0;flex:1;";
			const activeRunTitle = document.createElement("div");
			activeRunTitle.textContent = "Active Streaming Run";
			activeRunTitle.style.cssText = "font-size:11.5px;font-weight:700;color:var(--warn);";
			const activeRunIdEl = document.createElement("div");
			activeRunIdEl.style.cssText =
				"font-size:11px;font-family:var(--mono,monospace);color:var(--text);" +
				"overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
			activeRunInfo.append(activeRunTitle, activeRunIdEl);

			const stopRunBtn = document.createElement("button");
			stopRunBtn.type = "button";
			stopRunBtn.textContent = "Stop Run";
			stopRunBtn.style.cssText =
				"padding:5px 10px;border-radius:7px;font-size:11.5px;font-weight:600;cursor:pointer;" +
				"background:var(--bg-elev);color:var(--err);border:1px solid var(--err);flex-shrink:0;";

			activeRunCard.append(activeRunInfo, stopRunBtn);
			const rolloutCard = document.createElement("div");
			rolloutCard.style.cssText =
				"display:flex;flex-direction:column;gap:6px;padding:10px;border-radius:9px;" +
				"background:var(--bg-panel);border:1px solid var(--border);";

			const rolloutHead = document.createElement("div");
			rolloutHead.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:6px;";
			const rolloutTitle = document.createElement("span");
			rolloutTitle.textContent = "Rollout & Workers";
			rolloutTitle.style.cssText = "font-weight:600;color:var(--text);";
			const rolloutBadge = document.createElement("span");
			rolloutBadge.textContent = "checking...";
			rolloutBadge.style.cssText =
				"font-size:10.5px;font-weight:700;padding:2px 7px;border-radius:999px;" +
				"background:var(--bg);border:1px solid var(--border);color:var(--text-muted);";
			rolloutHead.append(rolloutTitle, rolloutBadge);

			const rolloutPipeline = document.createElement("div");
			rolloutPipeline.style.cssText =
				"font-size:11.5px;color:var(--text);padding:6px 8px;border-radius:7px;" +
				"background:var(--bg-elev);border:1px solid var(--border);font-family:var(--mono,monospace);";
			rolloutPipeline.textContent = "server → session → web";

			const workersDetail = document.createElement("div");
			workersDetail.style.cssText = "font-size:11px;color:var(--text-muted);";
			workersDetail.textContent = "Loading /api/workers...";

			rolloutCard.append(rolloutHead, rolloutPipeline, workersDetail);

			const actions = document.createElement("div");
			actions.style.cssText = "display:flex;flex-direction:column;gap:8px;";

			const makeButton = (label: string, accent: "primary" | "neutral" | "danger") => {
				const btn = document.createElement("button");
				btn.type = "button";
				btn.textContent = label;
				const bg = accent === "primary" ? "var(--accent)" : "var(--bg-elev)";
				const fg = accent === "primary" ? "var(--on-accent)" : accent === "danger" ? "var(--err)" : "var(--text)";
				const border = accent === "primary" ? "var(--accent)" : accent === "danger" ? "var(--err)" : "var(--border)";
				btn.style.cssText =
					"width:100%;padding:8px 10px;border-radius:8px;font-size:12px;font-weight:600;cursor:pointer;" +
					"text-align:left;background:" + bg + ";color:" + fg + ";border:1px solid " + border + ";";
				return btn;
			};

			const applyBtn = makeButton("Hot-Reload Plugins · Apply Plugins (pig-roam apply)", "primary");
			const refreshRuntimeBtn = makeButton("Refresh Runtime", "neutral");
			const refreshBtn = makeButton("Refresh Fleet & Sessions", "neutral");
			const stopBtn = makeButton("Stop Active Turn", "danger");

			actions.append(applyBtn, refreshRuntimeBtn, refreshBtn, stopBtn);

			const stepsBox = document.createElement("div");
			stepsBox.style.cssText =
				"display:none;flex-direction:column;gap:4px;padding:8px 10px;border-radius:8px;" +
				"background:var(--bg-panel);border:1px solid var(--border);font-size:11px;font-family:var(--mono,monospace);";

			const feedback = document.createElement("div");
			feedback.style.cssText =
				"padding:8px 10px;border-radius:8px;background:var(--bg);border:1px solid var(--border);" +
				"font-size:11.5px;color:var(--text-muted);min-height:20px;word-break:break-word;";
			feedback.textContent = "Ready.";

			wrap.append(title, summary, activeRunCard, rolloutCard, actions, stepsBox, feedback);
			el.append(wrap);

			let disposed = false;
			mountOpsSettingsPanels(wrap, fetchJSON, () => disposed, sh, PANE_OPENS);

			const setFeedback = (msg: string, tone: "ok" | "warn" | "err" | "muted" = "muted") => {
				if (disposed) return;
				feedback.textContent = msg;
				feedback.style.color =
					tone === "ok"
						? "var(--ok)"
						: tone === "warn"
							? "var(--warn)"
							: tone === "err"
								? "var(--err)"
								: "var(--text-muted)";
			};

			const resetSteps = () => {
				stepsBox.innerHTML = "";
				stepsBox.style.display = "flex";
			};

			const addStep = (label: string, tone: "ok" | "warn" | "err" | "muted" = "muted") => {
				if (disposed) return;
				const row = document.createElement("div");
				const icon = tone === "ok" ? "✓ " : tone === "err" ? "✗ " : tone === "warn" ? "▸ " : "· ";
				row.textContent = icon + label;
				row.style.color =
					tone === "ok"
						? "var(--ok)"
						: tone === "warn"
							? "var(--warn)"
							: tone === "err"
								? "var(--err)"
								: "var(--text-muted)";
				stepsBox.append(row);
			};

			const formatIdle = (ms: number) => {
				if (!Number.isFinite(ms) || ms <= 0) return "-";
				if (ms >= 60000) return Math.round(ms / 60000) + "m";
				if (ms >= 1000) return Math.round(ms / 1000) + "s";
				return ms + "ms";
			};

			const syncRolloutStatus = async () => {
				try {
					const [rt, health, workers] = await Promise.all([
						fetchJSON("/api/runtime"),
						fetchJSON("/api/health"),
						fetchJSON("/api/workers").catch(() => null),
					]);
					if (disposed) return;
					const srvState = rt?.chordActive ? "live" : "offline";
					const sessState = workers?.enabled ? "live" : "idle";
					const webState = health?.ok ? "live" : "degraded";
					rolloutPipeline.textContent =
						"server (" + srvState + ") → session (" + sessState + ") → web (" + webState + ")";

					const activeCount = Number(workers?.activeWorkers ?? 0);
					const kinds = Array.isArray(workers?.kinds) && workers.kinds.length > 0 ? workers.kinds.join(", ") : "session";
					const idleText = formatIdle(Number(workers?.idleMs ?? 0));
					workersDetail.textContent =
						"Workers: " + kinds + " · active: " + activeCount + " · idle timeout: " + idleText;

					const allGood = Boolean(rt?.chordActive && health?.ok);
					rolloutBadge.textContent = allGood ? "Synced" : "Degraded";
					rolloutBadge.style.color = allGood ? "var(--ok)" : "var(--warn)";
					rolloutBadge.style.borderColor = allGood ? "var(--ok)" : "var(--warn)";
				} catch {
					if (!disposed) {
						workersDetail.textContent = "Unable to query /api/workers or /api/runtime.";
						rolloutBadge.textContent = "Offline";
						rolloutBadge.style.color = "var(--err)";
					}
				}
			};

			const syncSummary = () => {
				if (disposed) return;
				const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
				const runId = st?.activeRunId ? String(st.activeRunId) : "";
				const activeRun = runId ? "running (" + runId + ")" : "idle";
				const reloads = Number(st?.hotReloadCount ?? sh?.hotReloadCount ?? 0);
				summary.textContent = "Turn: " + activeRun + " · Hot reloads: " + reloads;
				if (runId) {
					activeRunCard.style.display = "flex";
					activeRunIdEl.textContent = "Run ID: " + runId;
				} else {
					activeRunCard.style.display = "none";
					activeRunIdEl.textContent = "";
				}
			};

			applyBtn.onclick = async () => {
				applyBtn.disabled = true;
				resetSteps();
				addStep("1/3 Posting POST /api/plugins/apply...", "warn");
				setFeedback("Hot-reloading plugins...", "warn");
				try {
					let res: any;
					if (sh && typeof sh.applyPlugins === "function") {
						res = await sh.applyPlugins();
					} else {
						const r = await fetch("/api/plugins/apply", { method: "POST", headers: { "Content-Type": "application/json" } });
						res = await r.json();
					}
					if (disposed) return;
					if (res && res.ok === false) {
						addStep("2/3 Apply rejected: " + String(res.error || "unknown error"), "err");
						setFeedback("Apply failed: " + String(res.error || "unknown error"), "err");
					} else {
						const reloaded = Array.isArray(res?.reloadedPlugins) ? res.reloadedPlugins : [];
						addStep("2/3 Built & reloaded " + reloaded.length + " plugin(s)", "ok");
						addStep("3/3 Syncing runtime & worker rollout status...", "warn");
						await syncRolloutStatus();
						if (disposed) return;
						addStep("Done · Chord facets active", "ok");
						setFeedback("Hot-reload complete (" + reloaded.length + " reloaded).", "ok");
					}
					syncSummary();
				} catch (err) {
					addStep("Hot-reload failed: " + String(err), "err");
					setFeedback("Apply error: " + String(err), "err");
				} finally {
					if (!disposed) applyBtn.disabled = false;
				}
			};

			refreshRuntimeBtn.onclick = async () => {
				refreshRuntimeBtn.disabled = true;
				setFeedback("Refreshing runtime status...", "warn");
				try {
					await syncRolloutStatus();
					if (disposed) return;
					syncSummary();
					setFeedback("Runtime status refreshed.", "ok");
				} catch (err) {
					setFeedback("Runtime refresh error: " + String(err), "err");
				} finally {
					if (!disposed) refreshRuntimeBtn.disabled = false;
				}
			};

			refreshBtn.onclick = async () => {
				refreshBtn.disabled = true;
				setFeedback("Refreshing fleet and sessions...", "warn");
				try {
					if (sh && typeof sh.refreshData === "function") {
						await sh.refreshData();
					} else {
						await Promise.all([
							fetch("/api/fleet"),
							fetch("/api/sessions"),
							fetch("/api/runtime"),
						]);
					}
					if (disposed) return;
					setFeedback("Fleet and sessions refreshed.", "ok");
					syncSummary();
					void syncRolloutStatus();
				} catch (err) {
					setFeedback("Refresh error: " + String(err), "err");
				} finally {
					if (!disposed) refreshBtn.disabled = false;
				}
			};

			const handleStopRun = async () => {
				stopBtn.disabled = true;
				stopRunBtn.disabled = true;
				setFeedback("Stopping active turn...", "warn");
				try {
					const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
					const runId = st?.activeRunId ? String(st.activeRunId) : "";
					if (sh && typeof sh.apiFetch === "function") {
						await sh.apiFetch("/api/chat/stop", { method: "POST", body: JSON.stringify(runId ? { runId } : {}) });
					} else {
						const r = await fetch("/api/chat/stop", {
							method: "POST",
							headers: { "Content-Type": "application/json" },
							body: JSON.stringify(runId ? { runId } : {}),
						});
						if (!r.ok) throw new Error("HTTP " + r.status);
					}
					if (disposed) return;
					setFeedback(runId ? "Stop requested for run " + runId + "." : "Stop requested.", "ok");
					syncSummary();
				} catch (err) {
					setFeedback("Stop error: " + String(err), "err");
				} finally {
					if (!disposed) {
						stopBtn.disabled = false;
						stopRunBtn.disabled = false;
					}
				}
			};
			stopBtn.onclick = () => {
				void handleStopRun();
			};
			stopRunBtn.onclick = () => {
				void handleStopRun();
			};
			syncSummary();
			void syncRolloutStatus();
			const unsub = sh && typeof sh.subscribe === "function" ? sh.subscribe(() => syncSummary()) : null;

			return () => {
				disposed = true;
				if (unsub) unsub();
				el.innerHTML = "";
			};
		},
	});
});
`
