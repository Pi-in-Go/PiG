package runtime

import (
	"fmt"
	"os"
	"path/filepath"
)

var workspaceP4Plugins = []CoreP4PluginSpec{
	{
		ID:          "tools",
		PackageName: "@pig-roam/tools",
		Description: "PiG Roam active coding tools registry and harness capability inspector",
		ServerTS:    p4ToolsServerTS,
		WebTS:       p4ToolsWebTS,
	},
	{
		ID:          "things",
		PackageName: "@pig-roam/things",
		Description: "PiG Roam workspace objects and default app registry",
		ServerTS:    p4ThingsServerTS,
		WebTS:       p4ThingsWebTS,
	},
	{
		ID:          "notes",
		PackageName: "@pig-roam/notes",
		Description: "PiG Roam workspace scratchpad and persistent notes notebook",
		ServerTS:    p4NotesServerTS,
		WebTS:       p4NotesWebTS,
	},
	{
		ID:          "host-bridge",
		PackageName: "@pig-roam/host-bridge",
		Description: "PiG Roam browser and mygo desktop host metadata, safe-area insets, title sync, and shortcut bridge",
		ServerTS:    p4HostBridgeServerTS,
		WebTS:       p4HostBridgeWebTS,
	},
}

// WorkspaceP4Plugins returns the 4 workspace & desktop apps/p4 Chord plugin specs in stable order.
func WorkspaceP4Plugins() []CoreP4PluginSpec {
	out := make([]CoreP4PluginSpec, len(workspaceP4Plugins))
	copy(out, workspaceP4Plugins)
	return out
}

// WorkspaceP4PluginNames returns the canonical package names of the 4 workspace & desktop apps/p4 plugins.
func WorkspaceP4PluginNames() []string {
	names := make([]string, len(workspaceP4Plugins))
	for i, spec := range workspaceP4Plugins {
		names[i] = spec.PackageName
	}
	return names
}

// SeedWorkspaceP4Plugins writes the 4 workspace & desktop apps/p4 Chord plugins under root/<id>/.
// Built-in plugin source files are updated in place via writeFileIfChanged while preserving any extra files.
func SeedWorkspaceP4Plugins(root string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("create workspace plugins root %s: %w", root, err)
	}
	for _, spec := range workspaceP4Plugins {
		pluginDir := filepath.Join(root, spec.ID)
		if err := os.MkdirAll(pluginDir, 0o755); err != nil {
			return fmt.Errorf("create plugin dir %s: %w", spec.ID, err)
		}
		pkgJSON := fmt.Sprintf(
			"{\n  \"name\": %q,\n  \"version\": \"0.1.0\",\n  \"private\": true,\n  \"type\": \"module\",\n  \"description\": %q\n}\n",
			spec.PackageName,
			spec.Description,
		)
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
// 1. @pig-roam/tools (upstream apps/p4/plugins/tools)
// ---------------------------------------------------------------------------

const p4ToolsServerTS = `import { bool, constant, defineFacet, local, num, str } from "@pig-roam/app/v1";

export const ToolsRegistry = local("pig-roam.tools.registry", {
	version: 1,
	params: {},
	members: {
		builtinCount: num(),
		mcpEnabled: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(ToolsRegistry, () => ({
		builtinCount: constant(4),
		mcpEnabled: constant(true),
		status: constant("ready"),
	}));
});
`

const p4ToolsWebTS = `import { defineFacet, getShell, registerView } from "@pig-roam/app/v1/web";

interface ToolCapability {
	name: string;
	category: string;
	description: string;
	schema: string;
	enabled: boolean;
}

type ToolTickKey = "read" | "write" | "edit" | "bash" | "mcp";
type ToolTicks = Record<ToolTickKey, boolean>;

const TOOL_TICK_KEYS: ReadonlyArray<ToolTickKey> = ["read", "write", "edit", "bash", "mcp"];
const TOOL_TICKS_STORAGE_KEY = "pig-roam.tools.ticks.v1";

const DEFAULT_TOOL_TICKS: ToolTicks = {
	read: true,
	write: true,
	edit: true,
	bash: true,
	mcp: true,
};

const BUILTIN_CODING_TOOLS: ReadonlyArray<ToolCapability> = [
	{
		name: "read",
		category: "coding",
		description: "Read files, directories, and line ranges in the workspace",
		schema: "{ path: string, offset?: number, limit?: number } -> file content or directory listing",
		enabled: true,
	},
	{
		name: "write",
		category: "coding",
		description: "Create or overwrite files in the workspace",
		schema: "{ path: string, content: string } -> bytes written",
		enabled: true,
	},
	{
		name: "edit",
		category: "coding",
		description: "Apply targeted edits to existing workspace files",
		schema: "{ path: string, oldText: string, newText: string } -> patched diff",
		enabled: true,
	},
	{
		name: "bash",
		category: "coding",
		description: "Run shell commands, builds, and tests in the workspace",
		schema: "{ command: string, cwd?: string, timeoutMs?: number } -> stdout, stderr, exitCode",
		enabled: true,
	},
	{
		name: "mcp",
		category: "bridge",
		description: "Connect external Model Context Protocol tool servers",
		schema: "{ server: string, tool: string, arguments?: Record<string, unknown> } -> MCP tool result",
		enabled: true,
	},
];

function loadLocalTicks(): ToolTicks {
	try {
		const raw = localStorage.getItem(TOOL_TICKS_STORAGE_KEY);
		if (!raw) return { ...DEFAULT_TOOL_TICKS };
		const parsed = JSON.parse(raw) as Partial<ToolTicks>;
		return {
			read: typeof parsed.read === "boolean" ? parsed.read : true,
			write: typeof parsed.write === "boolean" ? parsed.write : true,
			edit: typeof parsed.edit === "boolean" ? parsed.edit : true,
			bash: typeof parsed.bash === "boolean" ? parsed.bash : true,
			mcp: typeof parsed.mcp === "boolean" ? parsed.mcp : true,
		};
	} catch {
		return { ...DEFAULT_TOOL_TICKS };
	}
}

function saveLocalTicks(ticks: ToolTicks): void {
	try {
		localStorage.setItem(TOOL_TICKS_STORAGE_KEY, JSON.stringify(ticks));
	} catch {
		// ignore storage quota errors
	}
}

function isTickKey(name: string): name is ToolTickKey {
	return name === "read" || name === "write" || name === "edit" || name === "bash" || name === "mcp";
}

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.tools.inspector",
		slot: "inspector",
		title: "Tools",
		order: 80,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const wrap = document.createElement("div");
			wrap.style.cssText = "display:flex;flex-direction:column;gap:8px;padding:10px;font-size:12.5px;color:var(--text);";

			const header = document.createElement("div");
			header.style.cssText =
				"display:flex;align-items:center;justify-content:space-between;gap:8px;" +
				"padding:8px 10px;background:var(--bg-elev);border:1px solid var(--border);border-radius:8px;";

			const titleBox = document.createElement("div");
			const titleEl = document.createElement("div");
			titleEl.textContent = "Active Tool Capabilities";
			titleEl.style.cssText = "font-weight:600;color:var(--text);";
			const subEl = document.createElement("div");
			subEl.textContent = "Backend: detecting...";
			subEl.style.cssText = "font-size:11.5px;color:var(--text-muted);margin-top:2px;";
			titleBox.append(titleEl, subEl);

			const refreshBtn = document.createElement("button");
			refreshBtn.type = "button";
			refreshBtn.textContent = "Refresh";
			refreshBtn.style.cssText =
				"background:var(--bg);color:var(--text);border:1px solid var(--border);" +
				"border-radius:7px;padding:4px 9px;font-size:11.5px;font-weight:600;cursor:pointer;";

			header.append(titleBox, refreshBtn);

			// Agent Tool-Tick Policy card
			const policyCard = document.createElement("div");
			policyCard.style.cssText =
				"display:flex;flex-direction:column;gap:6px;padding:8px 10px;" +
				"background:var(--bg-elev);border:1px solid var(--border);border-radius:8px;";

			const policyHead = document.createElement("div");
			policyHead.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:6px;";
			const policyTitle = document.createElement("span");
			policyTitle.textContent = "Agent Tool Policy";
			policyTitle.style.cssText = "font-size:11.5px;font-weight:600;color:var(--text);";
			const policyStatus = document.createElement("span");
			policyStatus.textContent = "syncing...";
			policyStatus.style.cssText = "font-size:10.5px;color:var(--text-muted);";
			policyHead.append(policyTitle, policyStatus);

			const pillsRow = document.createElement("div");
			pillsRow.style.cssText = "display:flex;flex-wrap:wrap;gap:6px;";

			policyCard.append(policyHead, pillsRow);

			// Search filter input
			const searchInput = document.createElement("input");
			searchInput.type = "search";
			searchInput.placeholder = "Filter tools by name, category, or capability...";
			searchInput.style.cssText =
				"width:100%;box-sizing:border-box;padding:6px 9px;border-radius:7px;font-size:12px;" +
				"background:var(--bg);color:var(--text);border:1px solid var(--border);outline:none;";

			const list = document.createElement("div");
			list.style.cssText = "display:flex;flex-direction:column;gap:6px;";

			wrap.append(header, policyCard, searchInput, list);
			el.append(wrap);

			let disposed = false;
			let ticks: ToolTicks = loadLocalTicks();
			let currentBackendLabel = "pig";
			let allCapabilities: ToolCapability[] = BUILTIN_CODING_TOOLS.map((t) => ({ ...t }));
			let searchQuery = "";
			const expandedTools = new Set<string>();

			const fetchJSON = async (path: string, init?: RequestInit) => {
				if (sh && typeof sh.apiFetch === "function") return sh.apiFetch(path, init);
				const res = await fetch(path, init);
				if (!res.ok) throw new Error(path + " returned HTTP " + res.status);
				return res.json();
			};

			const selectedBackendId = (): string => {
				const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
				if (st && st.activeHarness) return String(st.activeHarness);
				if (st && st.backend) return String(st.backend);
				if (st && st.harness) return String(st.harness);
				return "pig";
			};

			const setPolicyStatus = (msg: string, tone: "ok" | "warn" | "muted" = "muted") => {
				policyStatus.textContent = msg;
				policyStatus.style.color =
					tone === "ok" ? "var(--ok)" : tone === "warn" ? "var(--warn)" : "var(--text-muted)";
			};

			const persistTicks = async (nextTicks: ToolTicks) => {
				ticks = { ...nextTicks };
				saveLocalTicks(ticks);
				renderPolicyPills();
				renderCapabilities();
				setPolicyStatus("saving...", "muted");
				try {
					const res = await fetchJSON("/api/tools", {
						method: "PUT",
						headers: { "Content-Type": "application/json", Accept: "application/json" },
						body: JSON.stringify({ ticks }),
					});
					if (disposed) return;
					if (res && res.ticks && typeof res.ticks === "object") {
						for (const key of TOOL_TICK_KEYS) {
							if (typeof res.ticks[key] === "boolean") {
								ticks[key] = res.ticks[key];
							}
						}
						saveLocalTicks(ticks);
						renderPolicyPills();
						renderCapabilities();
					}
					setPolicyStatus("saved", "ok");
				} catch {
					if (!disposed) setPolicyStatus("saved locally (offline)", "warn");
				}
			};

			const renderPolicyPills = () => {
				pillsRow.innerHTML = "";
				for (const key of TOOL_TICK_KEYS) {
					const enabled = Boolean(ticks[key]);
					const pill = document.createElement("button");
					pill.type = "button";
					pill.textContent = (enabled ? "✓ " : "✕ ") + key;
					pill.setAttribute("aria-pressed", enabled ? "true" : "false");
					pill.style.cssText =
						"padding:3px 9px;border-radius:999px;font-size:11px;font-weight:600;cursor:pointer;" +
						"font-family:var(--mono,monospace);" +
						"border:1px solid " + (enabled ? "var(--ok)" : "var(--border)") + ";" +
						"background:" + (enabled ? "var(--bg)" : "transparent") + ";" +
						"color:" + (enabled ? "var(--ok)" : "var(--text-muted)") + ";";
					pill.onclick = () => {
						void persistTicks({ ...ticks, [key]: !enabled });
					};
					pillsRow.append(pill);
				}
			};

			const renderCapabilities = () => {
				const q = searchQuery.trim().toLowerCase();
				const filtered = allCapabilities.filter((tool) => {
					if (!q) return true;
					return (
						tool.name.toLowerCase().includes(q) ||
						tool.category.toLowerCase().includes(q) ||
						tool.description.toLowerCase().includes(q) ||
						tool.schema.toLowerCase().includes(q)
					);
				});

				const enabledCount = allCapabilities.filter((t) =>
					isTickKey(t.name) ? Boolean(ticks[t.name]) : t.enabled,
				).length;
				subEl.textContent =
					"Backend: " + currentBackendLabel + " · " + enabledCount + "/" + allCapabilities.length + " enabled";

				list.innerHTML = "";
				if (filtered.length === 0) {
					const empty = document.createElement("div");
					empty.textContent = "No tools match \"" + searchQuery.trim() + "\".";
					empty.style.cssText =
						"padding:10px;border-radius:8px;background:var(--bg-elev);border:1px solid var(--border);" +
						"color:var(--text-muted);font-size:11.5px;";
					list.append(empty);
					return;
				}

				for (const tool of filtered) {
					const isEnabled = isTickKey(tool.name) ? Boolean(ticks[tool.name]) : tool.enabled;
					const isExpanded = expandedTools.has(tool.name);

					const card = document.createElement("div");
					card.style.cssText =
						"display:flex;flex-direction:column;gap:6px;padding:8px 10px;cursor:pointer;" +
						"background:var(--bg-elev);border:1px solid var(--border);border-radius:8px;";

					const topRow = document.createElement("div");
					topRow.style.cssText = "display:flex;align-items:flex-start;justify-content:space-between;gap:8px;";

					const info = document.createElement("div");
					info.style.cssText = "min-width:0;flex:1;";

					const nameRow = document.createElement("div");
					nameRow.style.cssText = "display:flex;align-items:center;gap:6px;margin-bottom:2px;";
					const caret = document.createElement("span");
					caret.textContent = isExpanded ? "▾" : "▸";
					caret.style.cssText = "font-size:10px;color:var(--text-muted);";
					const nameEl = document.createElement("span");
					nameEl.textContent = tool.name;
					nameEl.style.cssText = "font-weight:600;color:var(--text);font-family:monospace;";
					const catEl = document.createElement("span");
					catEl.textContent = tool.category;
					catEl.style.cssText =
						"font-size:10.5px;padding:1px 6px;border-radius:999px;" +
						"border:1px solid var(--border);color:var(--text-muted);background:var(--bg);";
					nameRow.append(caret, nameEl, catEl);

					const descEl = document.createElement("div");
					descEl.textContent = tool.description;
					descEl.style.cssText = "font-size:11.5px;color:var(--text-muted);line-height:1.35;";
					info.append(nameRow, descEl);

					const badge = document.createElement("span");
					badge.textContent = isEnabled ? "ready" : "off";
					badge.style.cssText =
						"font-size:10.5px;font-weight:700;padding:2px 7px;border-radius:999px;flex-shrink:0;" +
						"border:1px solid " + (isEnabled ? "var(--ok)" : "var(--border)") + ";" +
						"color:" + (isEnabled ? "var(--ok)" : "var(--text-muted)") + ";";

					topRow.append(info, badge);
					card.append(topRow);

					if (isExpanded) {
						const details = document.createElement("div");
						details.style.cssText =
							"display:flex;flex-direction:column;gap:4px;padding:7px 8px;border-radius:6px;" +
							"background:var(--bg);border:1px solid var(--border);font-size:11px;";
						const schemaLabel = document.createElement("div");
						schemaLabel.textContent = "Capability Schema";
						schemaLabel.style.cssText = "font-weight:600;color:var(--text-muted);font-size:10.5px;";
						const schemaVal = document.createElement("div");
						schemaVal.textContent = tool.schema;
						schemaVal.style.cssText =
							"font-family:var(--mono,monospace);color:var(--text);word-break:break-word;line-height:1.4;";
						details.append(schemaLabel, schemaVal);
						card.append(details);
					}

					card.onclick = () => {
						if (expandedTools.has(tool.name)) {
							expandedTools.delete(tool.name);
						} else {
							expandedTools.add(tool.name);
						}
						renderCapabilities();
					};

					list.append(card);
				}
			};

			const load = async () => {
				const backendId = selectedBackendId();
				let backendLabel = backendId;
				const caps: ToolCapability[] = BUILTIN_CODING_TOOLS.map((t) => ({ ...t }));

				const [fleetRes, toolsRes] = await Promise.allSettled([
					fetchJSON("/api/fleet"),
					fetchJSON("/api/tools"),
				]);
				if (disposed) return;

				if (toolsRes.status === "fulfilled" && toolsRes.value && typeof toolsRes.value.ticks === "object") {
					const remote = toolsRes.value.ticks as Partial<ToolTicks>;
					for (const key of TOOL_TICK_KEYS) {
						if (typeof remote[key] === "boolean") {
							ticks[key] = remote[key] as boolean;
						}
					}
					saveLocalTicks(ticks);
					setPolicyStatus("synced", "ok");
				} else {
					ticks = loadLocalTicks();
					setPolicyStatus("local policy", "warn");
				}

				if (fleetRes.status === "fulfilled") {
					const fleet = fleetRes.value;
					const harnesses = Array.isArray(fleet?.harnesses) ? fleet.harnesses : [];
					const active =
						harnesses.find((h: Record<string, unknown>) => String(h.id || "") === backendId) || harnesses[0];
					if (active) {
						backendLabel = String(active.name || active.id || backendId);
						if (Array.isArray(active.tools)) {
							for (const extra of active.tools) {
								const name =
									typeof extra === "string"
										? extra
										: String((extra as Record<string, unknown>)?.name || "");
								if (!name || caps.some((c) => c.name === name)) continue;
								const extraObj =
									typeof extra === "object" && extra ? (extra as Record<string, unknown>) : null;
								caps.push({
									name,
									category: "harness",
									description:
										extraObj && extraObj.description
											? String(extraObj.description)
											: "Provided by " + backendLabel,
									schema:
										extraObj && extraObj.schema
											? typeof extraObj.schema === "string"
												? extraObj.schema
												: JSON.stringify(extraObj.schema)
											: "Harness-provided tool (" + backendLabel + ")",
									enabled: true,
								});
							}
						}
					}
				}

				currentBackendLabel = backendLabel;
				allCapabilities = caps;
				renderPolicyPills();
				renderCapabilities();
			};

			searchInput.oninput = () => {
				searchQuery = searchInput.value;
				renderCapabilities();
			};

			refreshBtn.onclick = () => {
				void load();
			};

			let unsub: (() => void) | undefined;
			if (sh && typeof sh.subscribe === "function") {
				unsub = sh.subscribe(() => {
					if (!disposed) void load();
				});
			}

			renderPolicyPills();
			void load();

			return () => {
				disposed = true;
				if (typeof unsub === "function") unsub();
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 2. @pig-roam/things (upstream apps/p4/plugins/things)
// ---------------------------------------------------------------------------

const p4ThingsServerTS = `import { constant, defineFacet, local, num, str } from "@pig-roam/app/v1";

export const ThingsRegistry = local("pig-roam.things.registry", {
	version: 1,
	params: {},
	members: {
		defaultApp: str(),
		kindCount: num(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(ThingsRegistry, () => ({
		defaultApp: constant("home.app"),
		kindCount: constant(5),
		status: constant("ready"),
	}));
});
`

const p4ThingsWebTS = `import { createActionError, createFoldedRows, defineFacet, getShell, nameOfThing, openAddThingSheet, openInviteSheet, openManageDialog, openMoveDialog, openSettingsSheet, openSheetFrame, openThingViaViewHost, openWhoIsHereSheet, openWhoMaySheet, PANE_OPENS, registerView } from "@pig-roam/app/v1/web";

interface WorkspaceThing {
	id: string;
	name: string;
	kind: string;
	route: string;
	description: string;
	pinned?: boolean;
}

const THINGS_STORAGE_SLOT = "pig-roam.things.v1";

const DEFAULT_WORKSPACE_THINGS: ReadonlyArray<WorkspaceThing> = [
	{
		id: "home",
		name: "Home",
		kind: "home.app",
		route: "home",
		description: "Default workspace landing surface and quick-start prompts",
		pinned: true,
	},
	{
		id: "coding",
		name: "Coding",
		kind: "coding.workspace",
		route: "coding",
		description: "Workspace files, git diff, and interactive coding session",
		pinned: true,
	},
	{
		id: "sessions",
		name: "Sessions",
		kind: "sessions.index",
		route: "coding",
		description: "Unified multi-harness conversation history and active runs",
		pinned: false,
	},
	{
		id: "notes",
		name: "Notes",
		kind: "notes.notes",
		route: "notes",
		description: "Persistent workspace scratchpad and shared notebooks",
		pinned: false,
	},
	{
		id: "plugins",
		name: "Plugins",
		kind: "plugins.catalog",
		route: "plugins",
		description: "Live-reloaded Chord server and browser facets",
		pinned: false,
	},
];

function makeThingId(): string {
	return "thing_" + Date.now().toString(36) + "_" + Math.random().toString(36).slice(2, 6);
}

function loadLocalThings(): WorkspaceThing[] {
	try {
		const raw = localStorage.getItem(THINGS_STORAGE_SLOT);
		if (!raw) return DEFAULT_WORKSPACE_THINGS.map((t) => ({ ...t }));
		const parsed = JSON.parse(raw);
		if (Array.isArray(parsed) && parsed.length > 0) {
			return parsed.map((item: Partial<WorkspaceThing>) => ({
				id: String(item.id || makeThingId()),
				name: String(item.name || "Untitled"),
				kind: String(item.kind || "workspace.object"),
				route: String(item.route || "home"),
				description: String(item.description || ""),
				pinned: Boolean(item.pinned),
			}));
		}
	} catch {
		// fall through to defaults
	}
	return DEFAULT_WORKSPACE_THINGS.map((t) => ({ ...t }));
}

function saveLocalThings(things: ReadonlyArray<WorkspaceThing>): void {
	try {
		localStorage.setItem(THINGS_STORAGE_SLOT, JSON.stringify(things));
	} catch {
		// ignore storage quota errors
	}
}

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.things.inspector",
		slot: "inspector",
		title: "Things",
		order: 90,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const wrap = document.createElement("div");
			wrap.style.cssText = "display:flex;flex-direction:column;gap:8px;padding:10px;font-size:12.5px;color:var(--text);";

			const summary = document.createElement("div");
			summary.style.cssText =
				"display:flex;align-items:center;justify-content:space-between;gap:8px;" +
				"padding:8px 10px;background:var(--bg-elev);border:1px solid var(--border);border-radius:8px;";

			const titleGroup = document.createElement("div");
			const titleEl = document.createElement("div");
			titleEl.textContent = "Workspace Objects & Apps";
			titleEl.style.cssText = "font-weight:600;color:var(--text);";
			const countEl = document.createElement("div");
			countEl.textContent = "loading...";
			countEl.style.cssText = "font-size:11px;color:var(--text-muted);margin-top:1px;";
			titleGroup.append(titleEl, countEl);

			const newBtn = document.createElement("button");
			newBtn.type = "button";
			newBtn.textContent = "+ New Thing";
			newBtn.style.cssText =
				"padding:4px 9px;border-radius:7px;border:1px solid var(--accent);cursor:pointer;" +
				"font-size:11.5px;font-weight:600;background:var(--accent);color:var(--on-accent);flex-shrink:0;";

			summary.append(titleGroup, newBtn);

			// Inline Create Form
			const createForm = document.createElement("form");
			createForm.style.cssText =
				"display:none;flex-direction:column;gap:6px;padding:9px 10px;border-radius:8px;" +
				"background:var(--bg-panel);border:1px solid var(--border);";

			const makeInput = (placeholder: string, defaultValue = "") => {
				const inp = document.createElement("input");
				inp.type = "text";
				inp.placeholder = placeholder;
				inp.value = defaultValue;
				inp.style.cssText =
					"width:100%;box-sizing:border-box;padding:5px 8px;border-radius:6px;font-size:11.5px;" +
					"background:var(--bg);color:var(--text);border:1px solid var(--border);outline:none;";
				return inp;
			};

			const nameInput = makeInput("Name (e.g. Deploy Runbook)");
			nameInput.required = true;
			const kindInput = makeInput("Kind (e.g. workspace.app, notes.notes)", "workspace.object");
			const routeInput = makeInput("Route (home, coding, notes, plugins)", "home");
			const descInput = makeInput("Short description");

			const formActions = document.createElement("div");
			formActions.style.cssText = "display:flex;align-items:center;justify-content:flex-end;gap:6px;margin-top:2px;";

			const cancelBtn = document.createElement("button");
			cancelBtn.type = "button";
			cancelBtn.textContent = "Cancel";
			cancelBtn.style.cssText =
				"padding:4px 9px;border-radius:6px;font-size:11.5px;cursor:pointer;" +
				"background:var(--bg);color:var(--text-muted);border:1px solid var(--border);";

			const submitBtn = document.createElement("button");
			submitBtn.type = "submit";
			submitBtn.textContent = "Create";
			submitBtn.style.cssText =
				"padding:4px 10px;border-radius:6px;font-size:11.5px;font-weight:600;cursor:pointer;" +
				"background:var(--accent);color:var(--on-accent);border:0;";

			formActions.append(cancelBtn, submitBtn);
			createForm.append(nameInput, kindInput, routeInput, descInput, formActions);

			// Search & Kind filter bar
			const searchInput = document.createElement("input");
			searchInput.type = "search";
			searchInput.placeholder = "Search things by name, kind, or route...";
			searchInput.style.cssText =
				"width:100%;box-sizing:border-box;padding:6px 9px;border-radius:7px;font-size:12px;" +
				"background:var(--bg);color:var(--text);border:1px solid var(--border);outline:none;";

			const kindBar = document.createElement("div");
			kindBar.style.cssText = "display:flex;flex-wrap:wrap;gap:5px;";

			const list = document.createElement("div");
			list.style.cssText = "display:flex;flex-direction:column;gap:6px;";

			// Upstream apps/p4/plugins/things/what-is-here.tsx:37-160 & folded-rows.tsx:20-70 & from-label.tsx:14-30.
			const managedBar = document.createElement("label");
			managedBar.style.cssText =
				"display:flex;align-items:center;justify-content:space-between;gap:8px;padding:6px 9px;" +
				"border-radius:8px;background:var(--bg-elev);border:1px solid var(--border);font-size:11.5px;color:var(--text);cursor:pointer;";
			const showsLbl = document.createElement("span");
			showsLbl.textContent = "Show things from above";
			const showsInput = document.createElement("input");
			showsInput.type = "checkbox";
			showsInput.checked = true;
			showsInput.dataset.thingsShowsThings = "";
			managedBar.append(showsLbl, showsInput);
			// Upstream apps/p4/plugins/things/manage-dialog.tsx:12-28, who-is-here.tsx:57, share-and-ticks.tsx:62, invite-dialog.tsx:28.
			const peopleActions = document.createElement("div");
			peopleActions.style.cssText = "display:flex;flex-wrap:wrap;gap:6px;";
			const addThingBtn = document.createElement("button");
			addThingBtn.type = "button";
			addThingBtn.dataset.thingsOpenAdd = "";
			addThingBtn.setAttribute(PANE_OPENS, "add");
			addThingBtn.textContent = "Add";
			addThingBtn.style.cssText = "padding:4px 9px;border-radius:6px;font-size:11.5px;font-weight:600;cursor:pointer;background:var(--bg-elev);color:var(--text);border:1px solid var(--border);";
			addThingBtn.onclick = () => openAddThingSheet({ triggerEl: addThingBtn, onAdded: () => { void loadManaged(); void loadThings(); } });
			const whatIsHereBtn = document.createElement("button");
			whatIsHereBtn.type = "button";
			whatIsHereBtn.dataset.thingsOpenWhat = "";
			whatIsHereBtn.setAttribute(PANE_OPENS, "manage:what");
			whatIsHereBtn.textContent = "What is here";
			whatIsHereBtn.style.cssText = "padding:4px 9px;border-radius:6px;font-size:11.5px;font-weight:600;cursor:pointer;background:var(--bg-elev);color:var(--text);border:1px solid var(--border);";
			whatIsHereBtn.onclick = () => openManageDialog({ workspace: "", part: "what", triggerEl: whatIsHereBtn, onChanged: () => { void loadManaged(); void loadThings(); } });
			const settingsBtn = document.createElement("button");
			settingsBtn.type = "button";
			settingsBtn.dataset.thingsOpenSettings = "";
			settingsBtn.setAttribute(PANE_OPENS, "settings");
			settingsBtn.textContent = "Settings";
			settingsBtn.style.cssText = "padding:4px 9px;border-radius:6px;font-size:11.5px;font-weight:600;cursor:pointer;background:var(--bg-elev);color:var(--text);border:1px solid var(--border);";
			settingsBtn.onclick = () => openSettingsSheet({ target: { kind: "workspace", workspace: "" }, triggerEl: settingsBtn, onChanged: () => { void loadManaged(); void loadThings(); } });
			const whoIsHereBtn = document.createElement("button");
			whoIsHereBtn.type = "button";
			whoIsHereBtn.dataset.thingsOpenPeople = "";
			whoIsHereBtn.setAttribute(PANE_OPENS, "people");
			whoIsHereBtn.textContent = "Who is here";
			whoIsHereBtn.style.cssText = "padding:4px 9px;border-radius:6px;font-size:11.5px;font-weight:600;cursor:pointer;background:var(--bg-elev);color:var(--text);border:1px solid var(--border);";
			whoIsHereBtn.onclick = () => openWhoIsHereSheet("", whoIsHereBtn);
			const whoMayBtn = document.createElement("button");
			whoMayBtn.type = "button";
			whoMayBtn.dataset.thingsOpenShare = "";
			whoMayBtn.setAttribute(PANE_OPENS, "share");
			whoMayBtn.textContent = "Who may";
			whoMayBtn.style.cssText = "padding:4px 9px;border-radius:6px;font-size:11.5px;font-weight:600;cursor:pointer;background:var(--bg-elev);color:var(--text);border:1px solid var(--border);";
			whoMayBtn.onclick = () => openWhoMaySheet("", "", "Who may", whoMayBtn);
			const inviteBtn = document.createElement("button");
			inviteBtn.type = "button";
			inviteBtn.dataset.thingsOpenInvite = "";
			inviteBtn.setAttribute(PANE_OPENS, "invite");
			inviteBtn.textContent = "Invite";
			inviteBtn.style.cssText = "padding:4px 9px;border-radius:6px;font-size:11.5px;font-weight:600;cursor:pointer;background:var(--bg-elev);color:var(--text);border:1px solid var(--border);";
			inviteBtn.onclick = () => openInviteSheet("", "PiG Roam", inviteBtn);
			const moveBtn = document.createElement("button");
			moveBtn.type = "button";
			moveBtn.dataset.thingsOpenMove = "";
			moveBtn.setAttribute(PANE_OPENS, "move");
			moveBtn.textContent = "Move";
			moveBtn.style.cssText = "padding:4px 9px;border-radius:6px;font-size:11.5px;font-weight:600;cursor:pointer;background:var(--bg-elev);color:var(--text);border:1px solid var(--border);";
			moveBtn.onclick = async () => {
				try {
					const root = await requestJSON("/api/things/workspaces");
					const children: Array<{ workspace: string; kind: string; name: string }> = Array.isArray(root?.children) ? root.children : [];
					if (!root?.info?.workspace || children.length === 0) {
						actionErr.set("No child workspaces to move.");
						return;
					}
					actionErr.clear();
					const first = children[0];
					openMoveDialog({
						parent: root.info.workspace,
						workspace: first.workspace,
						kind: first.kind,
						name: first.name,
						triggerEl: moveBtn,
						onMoved: () => { void loadManaged(); },
					});
				} catch (err: any) {
					actionErr.set(err?.message ? String(err.message) : String(err));
				}
			};
			peopleActions.append(addThingBtn, whatIsHereBtn, settingsBtn, whoIsHereBtn, whoMayBtn, inviteBtn, moveBtn);
			const actionErr = createActionError();
			wrap.append(summary, managedBar, peopleActions, actionErr.el, searchInput, kindBar, list);
			el.append(wrap);

			let disposed = false;
			let things: WorkspaceThing[] = loadLocalThings();
			let searchQuery = "";
			let activeKind = "all";
			let offlineMode = false;
			let pageLimit = 25;
			interface ManagedMeta {
				here: boolean;
				from?: string;
				hidden: boolean;
				letIn: boolean;
				onlyHere: boolean;
			}
			let managedById = new Map<string, ManagedMeta>();
			const loadManaged = async () => {
				try {
					const snap = await requestJSON("/api/things/managed");
					if (disposed || !snap) return;
					showsInput.checked = Boolean(snap.showsThings);
					const nextMap = new Map<string, ManagedMeta>();
					for (const row of [...(snap.here || []), ...(snap.above || [])]) {
						if (row && row.id) {
							nextMap.set(String(row.id), {
								here: Boolean(row.here),
								from: row.from ? String(row.from) : undefined,
								hidden: Boolean(row.hidden),
								letIn: row.letIn !== false,
								onlyHere: Boolean(row.onlyHere),
							});
						}
					}
					managedById = nextMap;
					renderList();
				} catch {}
			};
			showsInput.onchange = async () => {
				const nextVal = showsInput.checked;
				showsInput.disabled = true;
				try {
					await requestJSON("/api/things/managed", {
						method: "PATCH",
						headers: { "Content-Type": "application/json", Accept: "application/json" },
						body: JSON.stringify({ showsThings: nextVal }),
					});
					actionErr.clear();
				} catch (err: any) {
					showsInput.checked = !nextVal;
					actionErr.set(err?.message ? String(err.message) : String(err));
				} finally {
					showsInput.disabled = false;
				}
			};

			const requestJSON = async (path: string, init?: RequestInit) => {
				if (sh && typeof sh.apiFetch === "function") return sh.apiFetch(path, init);
				const res = await fetch(path, init);
				if (!res.ok) throw new Error(path + " returned HTTP " + res.status);
				return res.json();
			};

			const openThing = (item: WorkspaceThing) => {
				if (item.route === "notes") {
					window.dispatchEvent(
						new CustomEvent("pig-roam:open-inspector", {
							detail: { viewId: "pig-roam.notes.scratchpad" },
						}),
					);
				} else if (sh && typeof sh.setRoute === "function") {
					sh.setRoute(item.route);
				}
				window.dispatchEvent(
					new CustomEvent("pig-roam:open-thing", {
						detail: { id: item.id, name: item.name, kind: item.kind, route: item.route },
					}),
				);
			};

			const renderKindFilters = () => {
				kindBar.innerHTML = "";
				const kinds = Array.from(new Set(things.map((t) => t.kind).filter(Boolean))).sort();
				if (activeKind !== "all" && !kinds.includes(activeKind)) {
					activeKind = "all";
				}
				const choices = ["all", ...kinds];
				for (const kind of choices) {
					const pill = document.createElement("button");
					pill.type = "button";
					pill.textContent = kind === "all" ? "All" : kind;
					const selected = activeKind === kind;
					pill.style.cssText =
						"padding:2px 8px;border-radius:999px;font-size:10.5px;font-weight:600;cursor:pointer;" +
						"border:1px solid " + (selected ? "var(--accent)" : "var(--border)") + ";" +
						"background:" + (selected ? "var(--bg-elev)" : "var(--bg)") + ";" +
						"color:" + (selected ? "var(--accent)" : "var(--text-muted)") + ";";
					pill.onclick = () => {
						activeKind = kind;
						renderKindFilters();
						renderList();
					};
					kindBar.append(pill);
				}
			};

			const renderList = () => {
				countEl.textContent =
					things.length + " registered" + (offlineMode ? " · local fallback" : "");
				list.innerHTML = "";

				const q = searchQuery.trim().toLowerCase();
				const filtered = things.filter((item) => {
					if (activeKind !== "all" && item.kind !== activeKind) return false;
					if (!q) return true;
					return (
						item.name.toLowerCase().includes(q) ||
						item.kind.toLowerCase().includes(q) ||
						item.route.toLowerCase().includes(q) ||
						item.description.toLowerCase().includes(q)
					);
				});

				const shown = filtered.slice(0, pageLimit);
				const rowsEl = createFoldedRows({
					hold: { kind: "ready", rows: shown },
					order: (a, b) => {
						const pinDiff = Number(Boolean(b.pinned)) - Number(Boolean(a.pinned));
						return pinDiff !== 0 ? pinDiff : a.name.localeCompare(b.name);
					},
					hidden: (item) => Boolean(managedById.get(item.id)?.hidden),
					empty: "No workspace things match the current filter.",
					marker: "inspector",
					more: {
						moreAfter: filtered.length > pageLimit,
						more: async () => {
							pageLimit += 25;
							renderList();
						},
					},
					render: (item) => {
						const li = document.createElement("li");
						const card = document.createElement("div");
						card.style.cssText =
							"display:flex;flex-direction:column;gap:4px;padding:8px 10px;" +
							"background:var(--bg-elev);border:1px solid var(--border);border-radius:8px;";

						const top = document.createElement("div");
						top.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:6px;";

						const openBtn = document.createElement("button");
						openBtn.type = "button";
						openBtn.style.cssText =
							"display:flex;align-items:center;gap:6px;flex:1;min-width:0;text-align:left;" +
							"background:transparent;border:0;padding:0;cursor:pointer;color:var(--text);";

						const nameEl = document.createElement("span");
						nameEl.textContent = nameOfThing(item.kind, item.name);
						nameEl.style.cssText =
							"font-weight:600;color:var(--text);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
						const kindEl = document.createElement("span");
						kindEl.textContent = item.kind;
						kindEl.style.cssText =
							"font-size:10.5px;font-family:monospace;color:var(--text-muted);flex-shrink:0;";
						openBtn.append(nameEl, kindEl);
						openBtn.onclick = () => openThing(item);

						const controls = document.createElement("div");
						controls.style.cssText = "display:flex;align-items:center;gap:4px;flex-shrink:0;";

						const pinBtn = document.createElement("button");
						pinBtn.type = "button";
						pinBtn.title = item.pinned ? "Unpin" : "Pin";
						pinBtn.textContent = item.pinned ? "★" : "☆";
						pinBtn.style.cssText =
							"padding:2px 6px;border-radius:6px;border:1px solid var(--border);cursor:pointer;" +
							"background:var(--bg);font-size:11.5px;color:" +
							(item.pinned ? "var(--warn)" : "var(--text-muted)") + ";";
						pinBtn.onclick = () => { void togglePin(item); };

						const delBtn = document.createElement("button");
						delBtn.type = "button";
						delBtn.textContent = "Delete";
						delBtn.style.cssText =
							"padding:2px 7px;border-radius:6px;border:1px solid var(--border);cursor:pointer;" +
							"background:var(--bg);font-size:10.5px;color:var(--err);";
						delBtn.onclick = () => { void deleteThing(item); };

						const meta = managedById.get(item.id);
						const fromEl = document.createElement("span");
						if (meta && !meta.here) {
							fromEl.dataset.thingsFrom = "above";
							fromEl.textContent = meta.from ? ("from " + meta.from) : "from above";
						} else {
							fromEl.dataset.thingsFrom = "here";
							fromEl.textContent = "set here";
						}
						fromEl.style.cssText = "font-size:10px;color:var(--text-dim);flex-shrink:0;";

						const itemSettingsBtn = document.createElement("button");
						itemSettingsBtn.type = "button";
						itemSettingsBtn.dataset.thingsItemSettings = item.id;
						itemSettingsBtn.setAttribute(PANE_OPENS, "thing:" + item.id);
						itemSettingsBtn.title = "Settings";
						itemSettingsBtn.textContent = "⚙";
						itemSettingsBtn.style.cssText =
							"padding:2px 6px;border-radius:6px;border:1px solid var(--border);cursor:pointer;" +
							"background:var(--bg);font-size:11px;color:var(--text-muted);";
						itemSettingsBtn.onclick = () => openSettingsSheet({
							target: { kind: "thing", workspace: "", thing: item.id },
							triggerEl: itemSettingsBtn,
							onChanged: () => { void loadManaged(); void loadThings(); },
						});
						controls.append(fromEl, itemSettingsBtn, pinBtn, delBtn);
						top.append(openBtn, controls);

						const desc = document.createElement("div");
						desc.textContent = item.description || ("Opens route: " + item.route);
						desc.style.cssText = "font-size:11.5px;color:var(--text-muted);line-height:1.35;cursor:pointer;";
						desc.onclick = () => openThing(item);

						card.append(top, desc);
						li.append(card);
						return li;
					},
				});
				if (rowsEl) list.append(rowsEl);
			};

			const loadThings = async () => {
				try {
					const data = await requestJSON("/api/things");
					if (disposed) return;
					if (data && Array.isArray(data.things)) {
						things = data.things.map((item: Partial<WorkspaceThing>) => ({
							id: String(item.id || makeThingId()),
							name: String(item.name || "Untitled"),
							kind: String(item.kind || "workspace.object"),
							route: String(item.route || "home"),
							description: String(item.description || ""),
							pinned: Boolean(item.pinned),
						}));
						offlineMode = false;
						saveLocalThings(things);
					} else {
						things = loadLocalThings();
						offlineMode = true;
					}
				} catch {
					if (disposed) return;
					things = loadLocalThings();
					offlineMode = true;
				}
				renderKindFilters();
				renderList();
			};

			const createThing = async (payload: Omit<WorkspaceThing, "id">) => {
				try {
					const res = await requestJSON("/api/things", {
						method: "POST",
						headers: { "Content-Type": "application/json", Accept: "application/json" },
						body: JSON.stringify(payload),
					});
					if (disposed) return;
					if (res && Array.isArray(res.things)) {
						things = res.things;
					} else {
						const created = (res && res.thing ? res.thing : res) as Partial<WorkspaceThing>;
						things = [
							...things,
							{
								id: String(created?.id || makeThingId()),
								name: String(created?.name || payload.name),
								kind: String(created?.kind || payload.kind),
								route: String(created?.route || payload.route),
								description: String(created?.description || payload.description),
								pinned: Boolean(created?.pinned),
							},
						];
					}
					offlineMode = false;
					actionErr.clear();
				} catch (err: any) {
					if (disposed) return;
					actionErr.set(err?.message ? String(err.message) : String(err));
					offlineMode = true;
				}
				renderKindFilters();
				renderList();
			};

			const togglePin = async (item: WorkspaceThing) => {
				const nextPinned = !item.pinned;
				things = things.map((t) => (t.id === item.id ? { ...t, pinned: nextPinned } : t));
				saveLocalThings(things);
				renderList();
				try {
					await requestJSON("/api/things/" + encodeURIComponent(item.id), {
						method: "PATCH",
						headers: { "Content-Type": "application/json", Accept: "application/json" },
						body: JSON.stringify({ pinned: nextPinned }),
					});
					if (!disposed) { offlineMode = false; actionErr.clear(); }
				} catch (err: any) {
					if (!disposed) {
						actionErr.set(err?.message ? String(err.message) : String(err));
						offlineMode = true;
					}
				}
			};

			const deleteThing = async (item: WorkspaceThing) => {
				things = things.filter((t) => t.id !== item.id);
				saveLocalThings(things);
				renderKindFilters();
				renderList();
				try {
					await requestJSON("/api/things/" + encodeURIComponent(item.id), {
						method: "DELETE",
						headers: { Accept: "application/json" },
					});
					if (!disposed) { offlineMode = false; actionErr.clear(); }
				} catch (err: any) {
					if (!disposed) {
						actionErr.set(err?.message ? String(err.message) : String(err));
						offlineMode = true;
					}
				}
			};

			let activeCreateSheet: { close: () => void } | null = null;
			newBtn.onclick = () => {
				if (activeCreateSheet) {
					activeCreateSheet.close();
					activeCreateSheet = null;
					return;
				}
				createForm.style.display = "flex";
				activeCreateSheet = openSheetFrame({
					title: "Add to Workspace",
					children: createForm,
					triggerEl: newBtn,
					onClose: () => {
						activeCreateSheet = null;
					},
				});
				nameInput.focus();
			};

			cancelBtn.onclick = () => {
				if (activeCreateSheet) {
					activeCreateSheet.close();
					activeCreateSheet = null;
				}
			};

			createForm.onsubmit = (ev) => {
				ev.preventDefault();
				const name = nameInput.value.trim();
				if (!name) return;
				const kind = kindInput.value.trim() || "workspace.object";
				const route = routeInput.value.trim() || "home";
				const description = descInput.value.trim();
				nameInput.value = "";
				descInput.value = "";
				if (activeCreateSheet) {
					activeCreateSheet.close();
					activeCreateSheet = null;
				}
				void createThing({ name, kind, route, description, pinned: false });
			};

			searchInput.oninput = () => {
				searchQuery = searchInput.value;
				renderList();
			};

			renderKindFilters();
			renderList();
			void loadThings();
			void loadManaged();

			return () => {
				disposed = true;
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 3. @pig-roam/notes (upstream apps/p4/plugins/notes)
// ---------------------------------------------------------------------------

const p4NotesServerTS = `import { constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const NotesStore = local("pig-roam.notes.store", {
	version: 1,
	params: {},
	members: {
		storage: str(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(NotesStore, () => ({
		storage: constant("localStorage"),
		status: constant("ready"),
	}));
});
`

const p4NotesWebTS = `import {
	apiFetch,
	createActionError,
	defineFacet,
	registerPluginTitle,
	registerThingKindTitle,
	registerThingKindView,
	registerThingMakeStep,
	registerThingSettingsPart,
	registerTranslations,
	registerView,
} from "@pig-roam/app/v1/web";

registerPluginTitle("p4.notes", "Notes");
registerThingKindTitle("p4.notes.notes", "Notebook");
registerTranslations({
	namespace: "p4.notes",
	locale: "en",
	messages: {
		"notes.plugin": "Notes",
		"notes.kindTitle": "Notebook",
		"notes.view": "Notes",
		"notes.tickRead": "Read",
		"notes.tickWrite": "Write",
		"notes.newest": "Newest first",
		"notes.oldest": "Oldest first",
		"notes.order": "Order",
		"notes.loading": "Loading…",
		"notes.empty": "No notes yet.",
		"notes.more": "More notes",
		"notes.newNote": "A new note",
		"notes.add": "Add",
		"notes.edit": "Edit",
		"notes.remove": "Delete",
		"notes.save": "Save",
		"notes.cancel": "Cancel",
		"notes.byPi": "PiG Roam",
		"notes.noNote": "This note is not here any more.",
		"notes.orderChanged": "The notebook's order changed; read it again from the start.",
	},
});

function formatNoteAuthor(author: any): string {
	if (!author || typeof author !== "object") return "PiG Roam";
	if (author.kind === "person") return String(author.name || "Someone");
	if (author.kind === "agent") return author.session ? ("Agent " + String(author.session).slice(0, 8)) : "an agent";
	return "PiG Roam";
}

function formatNoteWritten(author: any, writtenAt: number): string {
	const who = formatNoteAuthor(author);
	let when = "";
	try {
		when = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(new Date(writtenAt));
	} catch {
		when = new Date(writtenAt).toISOString();
	}
	return who + " · " + when;
}

function renderNotesSettings(
	container: HTMLElement,
	ctx: { workspace: string; thing: string; readOnly?: boolean; onChanged?: () => void }
): () => void {
	let disposed = false;
	container.innerHTML = "";
	const wrap = document.createElement("div");
	wrap.className = "pg-notes-order-row";
	const lbl = document.createElement("span");
	lbl.textContent = "Order";
	const errBox = createActionError();
	const valEl = document.createElement("span");
	valEl.className = "pg-notes-faded";
	valEl.textContent = "Loading…";
	wrap.append(lbl, valEl);
	container.append(wrap, errBox.el);

	void apiFetch<any>("/api/notes?workspace=" + encodeURIComponent(ctx.workspace || "") + "&notebook=" + encodeURIComponent(ctx.thing))
		.then((page) => {
			if (disposed) return;
			const order = page?.order === "oldest" ? "oldest" : "newest";
			const canWrite = Boolean(page?.canWrite) && !ctx.readOnly;
			wrap.innerHTML = "";
			wrap.append(lbl);
			if (!canWrite) {
				const ro = document.createElement("span");
				ro.dataset.notesOrder = order;
				ro.textContent = order === "oldest" ? "Oldest first" : "Newest first";
				wrap.append(ro);
				return;
			}
			const sel = document.createElement("select");
			sel.className = "pg-ops-input";
			sel.dataset.notesOrder = "";
			sel.setAttribute("aria-label", "Order");
			for (const opt of [
				{ value: "newest", label: "Newest first" },
				{ value: "oldest", label: "Oldest first" },
			]) {
				const o = document.createElement("option");
				o.value = opt.value;
				o.textContent = opt.label;
				if (opt.value === order) o.selected = true;
				sel.append(o);
			}
			sel.onchange = async () => {
				sel.disabled = true;
				errBox.clear();
				try {
					await apiFetch("/api/notes/order", {
						method: "PUT",
						body: JSON.stringify({ workspace: ctx.workspace, notebook: ctx.thing, order: sel.value }),
					});
					ctx.onChanged?.();
				} catch (e: any) {
					errBox.set(e?.message || "Could not update notebook order.");
				} finally {
					sel.disabled = false;
				}
			};
			wrap.append(sel);
		})
		.catch((e: any) => {
			if (disposed) return;
			valEl.textContent = "Not available";
			errBox.set(e?.message || "Could not load notebook settings.");
		});

	return () => {
		disposed = true;
	};
}

function renderNotesScreen(
	container: HTMLElement,
	ctx: { workspace: string; notebook: string; onOrderChanged?: () => void }
): () => void {
	let disposed = false;
	const root = document.createElement("section");
	root.className = "pg-notes-part";
	root.dataset.notesScreen = ctx.notebook;
	container.innerHTML = "";
	container.append(root);

	let rows: any[] = [];
	let nextCursor = "";
	let moreAfter = false;
	let canWrite = false;
	let currentOrder = "newest";
	let loading = true;
	let editingNoteId: string | null = null;
	let editingText = "";
	const errBox = createActionError();

	const render = () => {
		if (disposed) return;
		root.innerHTML = "";

		if (canWrite) {
			const addForm = document.createElement("form");
			addForm.className = "pg-notes-add";
			addForm.dataset.notesAdd = "";
			const ta = document.createElement("textarea");
			ta.className = "pg-notes-textarea";
			ta.placeholder = "A new note";
			ta.setAttribute("aria-label", "A new note");
			const addRow = document.createElement("div");
			addRow.className = "pg-notes-controls";
			const addBtn = document.createElement("button");
			addBtn.type = "submit";
			addBtn.className = "pg-ops-btn-primary";
			addBtn.dataset.notesAddBtn = "";
			addBtn.textContent = "Add";
			addBtn.disabled = true;
			ta.oninput = () => {
				addBtn.disabled = ta.value.trim() === "";
			};
			addForm.onsubmit = async (ev: SubmitEvent) => {
				ev.preventDefault();
				const txt = ta.value;
				if (txt.trim() === "") return;
				addBtn.disabled = true;
				errBox.clear();
				try {
					await apiFetch("/api/notes", {
						method: "POST",
						body: JSON.stringify({ workspace: ctx.workspace, notebook: ctx.notebook, text: txt }),
					});
					ta.value = "";
					await loadPage(false);
				} catch (e: any) {
					errBox.set(e?.message || "Could not add note.");
					addBtn.disabled = ta.value.trim() === "";
				}
			};
			addRow.append(addBtn);
			addForm.append(ta, addRow);
			root.append(addForm);
		}

		if (loading) {
			const l = document.createElement("div");
			l.className = "pg-notes-faded";
			l.textContent = "Loading…";
			root.append(l);
		} else if (rows.length === 0) {
			const empty = document.createElement("div");
			empty.className = "pg-notes-faded";
			empty.textContent = "No notes yet.";
			root.append(empty);
		} else {
			const ul = document.createElement("ul");
			ul.className = "pg-notes-rows";
			for (const note of rows) {
				const li = document.createElement("li");
				li.className = "pg-notes-row";
				li.dataset.notesRow = String(note.note);
				if (canWrite && editingNoteId === note.note) {
					li.classList.add("pg-notes-row-editing");
					const editTa = document.createElement("textarea");
					editTa.className = "pg-notes-textarea";
					editTa.setAttribute("aria-label", "Edit");
					editTa.value = editingText;
					editTa.oninput = () => { editingText = editTa.value; };
					const editBtns = document.createElement("div");
					editBtns.className = "pg-notes-controls";
					const saveBtn = document.createElement("button");
					saveBtn.type = "button";
					saveBtn.className = "pg-ops-btn-primary";
					saveBtn.textContent = "Save";
					saveBtn.onclick = async () => {
						if (editingText.trim() === "") return;
						saveBtn.disabled = true;
						errBox.clear();
						try {
							await apiFetch("/api/notes", {
								method: "PATCH",
								body: JSON.stringify({
									workspace: ctx.workspace,
									notebook: ctx.notebook,
									note: note.note,
									text: editingText,
								}),
							});
							editingNoteId = null;
							await loadPage(false);
						} catch (e: any) {
							errBox.set(e?.message || "Could not save note.");
							saveBtn.disabled = false;
						}
					};
					const cancelBtn = document.createElement("button");
					cancelBtn.type = "button";
					cancelBtn.className = "pg-ops-btn";
					cancelBtn.textContent = "Cancel";
					cancelBtn.onclick = () => {
						editingNoteId = null;
						render();
					};
					editBtns.append(saveBtn, cancelBtn);
					li.append(editTa, editBtns);
				} else {
					const body = document.createElement("div");
					body.className = "pg-notes-body";
					const txt = document.createElement("div");
					txt.className = "pg-notes-text";
					txt.textContent = String(note.text || "");
					const meta = document.createElement("span");
					meta.className = "pg-notes-written";
					meta.textContent = formatNoteWritten(note.author, Number(note.writtenAt || 0));
					body.append(txt, meta);
					li.append(body);
					if (canWrite) {
						const ctrls = document.createElement("div");
						ctrls.className = "pg-notes-controls";
						const editBtn = document.createElement("button");
						editBtn.type = "button";
						editBtn.className = "pg-ops-btn";
						editBtn.setAttribute("aria-label", "Edit");
						editBtn.textContent = "Edit";
						editBtn.onclick = () => {
							editingNoteId = note.note;
							editingText = String(note.text || "");
							render();
						};
						const delBtn = document.createElement("button");
						delBtn.type = "button";
						delBtn.className = "pg-ops-btn-danger";
						delBtn.setAttribute("aria-label", "Delete");
						delBtn.textContent = "Delete";
						delBtn.onclick = async () => {
							delBtn.disabled = true;
							errBox.clear();
							try {
								await apiFetch("/api/notes", {
									method: "DELETE",
									body: JSON.stringify({
										workspace: ctx.workspace,
										notebook: ctx.notebook,
										note: note.note,
									}),
								});
								await loadPage(false);
							} catch (e: any) {
								errBox.set(e?.message || "Could not delete note.");
								delBtn.disabled = false;
							}
						};
						ctrls.append(editBtn, delBtn);
						li.append(ctrls);
					}
				}
				ul.append(li);
			}
			root.append(ul);
		}

		if (moreAfter && nextCursor) {
			const moreBtn = document.createElement("button");
			moreBtn.type = "button";
			moreBtn.className = "pg-ops-btn";
			moreBtn.dataset.notesMore = "";
			moreBtn.textContent = "More notes";
			moreBtn.onclick = () => { void loadPage(true); };
			root.append(moreBtn);
		}

		// Order control (Settings part inline)
		const orderRow = document.createElement("div");
		orderRow.className = "pg-notes-order-row";
		const ordLbl = document.createElement("span");
		ordLbl.textContent = "Order";
		if (!canWrite) {
			const ro = document.createElement("span");
			ro.className = "pg-notes-faded";
			ro.dataset.notesOrder = currentOrder;
			ro.textContent = currentOrder === "oldest" ? "Oldest first" : "Newest first";
			orderRow.append(ordLbl, ro);
		} else {
			const ordSel = document.createElement("select");
			ordSel.className = "pg-ops-input";
			ordSel.dataset.notesOrder = "";
			ordSel.setAttribute("aria-label", "Order");
			for (const o of [
				{ value: "newest", label: "Newest first" },
				{ value: "oldest", label: "Oldest first" },
			]) {
				const opt = document.createElement("option");
				opt.value = o.value;
				opt.textContent = o.label;
				if (o.value === currentOrder) opt.selected = true;
				ordSel.append(opt);
			}
			ordSel.onchange = async () => {
				ordSel.disabled = true;
				errBox.clear();
				try {
					await apiFetch("/api/notes/order", {
						method: "PUT",
						body: JSON.stringify({ workspace: ctx.workspace, notebook: ctx.notebook, order: ordSel.value }),
					});
					ctx.onOrderChanged?.();
					await loadPage(false);
				} catch (e: any) {
					errBox.set(e?.message || "Could not change order.");
					ordSel.disabled = false;
				}
			};
			orderRow.append(ordLbl, ordSel);
		}
		root.append(orderRow, errBox.el);
	};

	const loadPage = async (append: boolean) => {
		if (!append) {
			loading = true;
			render();
		}
		errBox.clear();
		try {
			const qs = new URLSearchParams({ workspace: ctx.workspace || "", notebook: ctx.notebook });
			if (append && nextCursor) qs.set("after", nextCursor);
			const page = await apiFetch<any>("/api/notes?" + qs.toString());
			if (disposed) return;
			const incoming: any[] = Array.isArray(page?.rows) ? page.rows : [];
			rows = append ? [...rows, ...incoming] : incoming;
			nextCursor = String(page?.next || "");
			moreAfter = Boolean(page?.moreAfter && nextCursor);
			canWrite = Boolean(page?.canWrite);
			currentOrder = page?.order === "oldest" ? "oldest" : "newest";
			loading = false;
			render();
		} catch (e: any) {
			if (disposed) return;
			loading = false;
			errBox.set(e?.message || "Could not load notes.");
			render();
		}
	};

	void loadPage(false);
	return () => {
		disposed = true;
	};
}

registerThingKindView("p4.notes.notes", {
	view: "p4.notes.notes",
	title: "Notes",
	plugin: "p4.notes",
	render(container, props) {
		if (!props.thing) return;
		return renderNotesScreen(container, { workspace: props.workspace, notebook: props.thing });
	},
}, "Notebook");
registerThingSettingsPart("p4.notes.notes", renderNotesSettings);
registerThingMakeStep("p4.notes.notes", (container, ctx) => {
	const ta = document.createElement("textarea");
	ta.className = "pg-notes-textarea";
	ta.placeholder = "First note (optional)";
	ta.setAttribute("aria-label", "First note");
	ctx.setInput({}, true);
	ta.oninput = () => {
		const v = ta.value;
		ctx.setInput(v.trim() ? { text: v } : {}, true);
	};
	container.append(ta);
});

const NOTES_STORAGE_KEY = "pig-roam.notes.v2";
const LEGACY_V1_KEY = "piggy.notes.v1";
const LEGACY_SCRATCHPAD_KEY = "piggy.notes.scratchpad";

interface NoteDoc {
	id: string;
	title: string;
	body: string;
	updatedAt: number;
}

interface NotesState {
	activeId: string;
	notes: NoteDoc[];
}

function makeNoteId(): string {
	return "note_" + Date.now().toString(36) + "_" + Math.random().toString(36).slice(2, 7);
}

function createDefaultNote(title = "Scratchpad", body = ""): NoteDoc {
	return {
		id: makeNoteId(),
		title,
		body,
		updatedAt: Date.now(),
	};
}

function loadNotesState(): NotesState {
	try {
		const raw = localStorage.getItem(NOTES_STORAGE_KEY);
		if (raw) {
			const parsed = JSON.parse(raw);
			const list: NoteDoc[] = Array.isArray(parsed?.notes)
				? parsed.notes
						.filter((n: unknown): n is Record<string, unknown> => Boolean(n && typeof n === "object"))
						.map((n: Record<string, unknown>, idx: number) => ({
							id: typeof n.id === "string" && n.id ? n.id : makeNoteId(),
							title: typeof n.title === "string" && n.title.trim() ? n.title.trim() : "Note " + (idx + 1),
							body: typeof n.body === "string" ? n.body : typeof n.text === "string" ? n.text : "",
							updatedAt: typeof n.updatedAt === "number" ? n.updatedAt : Date.now(),
						}))
				: [];
			if (list.length > 0) {
				const activeId =
					typeof parsed?.activeId === "string" && list.some((n) => n.id === parsed.activeId)
						? parsed.activeId
						: list[0].id;
				return { activeId, notes: list };
			}
		}
	} catch {}

	const migrated: NoteDoc[] = [];

	// Auto-migrate legacy scratchpad string into a "Scratchpad" note.
	try {
		const legacyScratch = localStorage.getItem(LEGACY_SCRATCHPAD_KEY);
		if (legacyScratch && legacyScratch.trim()) {
			migrated.push(createDefaultNote("Scratchpad", legacyScratch));
		}
	} catch {}

	// Auto-migrate legacy piggy.notes.v1 array entries.
	try {
		const legacyV1 = localStorage.getItem(LEGACY_V1_KEY);
		if (legacyV1) {
			const parsed = JSON.parse(legacyV1);
			if (Array.isArray(parsed)) {
				let idx = 1;
				for (const item of parsed) {
					if (!item || typeof item.text !== "string") continue;
					const firstLine = item.text.split(/\r?\n/)[0]?.trim() || "";
					const title = firstLine ? firstLine.slice(0, 32) : "Note " + idx;
					migrated.push({
						id: typeof item.id === "string" && item.id ? item.id : makeNoteId(),
						title,
						body: item.text,
						updatedAt: typeof item.updatedAt === "number" ? item.updatedAt : Date.now(),
					});
					idx++;
				}
			}
		}
	} catch {}

	if (migrated.length === 0) {
		migrated.push(createDefaultNote("Scratchpad", ""));
	}

	const state: NotesState = { activeId: migrated[0].id, notes: migrated };
	saveNotesState(state);
	return state;
}

function saveNotesState(state: NotesState): void {
	try {
		localStorage.setItem(NOTES_STORAGE_KEY, JSON.stringify(state));
	} catch {}
}

function slugifyFilename(title: string): string {
	const clean = title
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, "-")
		.replace(/^-+|-+$/g, "");
	return (clean || "note") + ".md";
}

function countWords(text: string): number {
	const trimmed = text.trim();
	if (!trimmed) return 0;
	return trimmed.split(/\s+/).length;
}

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.notes.scratchpad",
		slot: "inspector",
		title: "Notes",
		order: 100,
		render(el: HTMLElement) {
			el.innerHTML = "";

			let state: NotesState = loadNotesState();

			const wrap = document.createElement("div");
			wrap.style.cssText =
				"display:flex;flex-direction:column;gap:8px;padding:10px;font-size:12.5px;color:var(--text);height:100%;box-sizing:border-box;";

			// Top header + New Note
			const header = document.createElement("div");
			header.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;";

			const titleEl = document.createElement("div");
			titleEl.textContent = "Workspace Notes";
			titleEl.style.cssText = "font-weight:700;font-size:13px;color:var(--text);";

			const newBtn = document.createElement("button");
			newBtn.type = "button";
			newBtn.textContent = "+ New Note";
			newBtn.style.cssText =
				"background:var(--accent);color:var(--on-accent);border:0;border-radius:7px;" +
				"padding:5px 10px;font-size:11.5px;font-weight:700;cursor:pointer;flex-shrink:0;";

			header.append(titleEl, newBtn);

			// Switcher row (dropdown + chips)
			const switcherRow = document.createElement("div");
			switcherRow.style.cssText = "display:flex;align-items:center;gap:6px;";

			const noteSelect = document.createElement("select");
			noteSelect.setAttribute("aria-label", "Select note");
			noteSelect.style.cssText =
				"flex:1;min-width:0;padding:5px 8px;border-radius:7px;font-size:12px;font-weight:600;" +
				"background:var(--bg-elev);color:var(--text);border:1px solid var(--border);cursor:pointer;";

			const renameBtn = document.createElement("button");
			renameBtn.type = "button";
			renameBtn.textContent = "Rename";
			renameBtn.style.cssText =
				"background:var(--bg-elev);color:var(--text);border:1px solid var(--border);" +
				"border-radius:7px;padding:5px 8px;font-size:11.5px;font-weight:600;cursor:pointer;flex-shrink:0;";

			const deleteBtn = document.createElement("button");
			deleteBtn.type = "button";
			deleteBtn.textContent = "Delete";
			deleteBtn.style.cssText =
				"background:var(--bg-elev);color:var(--err);border:1px solid var(--border);" +
				"border-radius:7px;padding:5px 8px;font-size:11.5px;font-weight:600;cursor:pointer;flex-shrink:0;";

			switcherRow.append(noteSelect, renameBtn, deleteBtn);

			// Inline rename bar (hidden by default)
			const renameRow = document.createElement("div");
			renameRow.style.cssText =
				"display:none;align-items:center;gap:6px;padding:6px 8px;border-radius:7px;" +
				"background:var(--bg-elev);border:1px solid var(--accent);";

			const renameInput = document.createElement("input");
			renameInput.type = "text";
			renameInput.placeholder = "Note title...";
			renameInput.style.cssText =
				"flex:1;min-width:0;padding:4px 7px;border-radius:6px;font-size:12px;" +
				"background:var(--bg);color:var(--text);border:1px solid var(--border);";

			const renameSaveBtn = document.createElement("button");
			renameSaveBtn.type = "button";
			renameSaveBtn.textContent = "Save";
			renameSaveBtn.style.cssText =
				"background:var(--accent);color:var(--on-accent);border:0;border-radius:6px;" +
				"padding:4px 9px;font-size:11px;font-weight:700;cursor:pointer;";

			const renameCancelBtn = document.createElement("button");
			renameCancelBtn.type = "button";
			renameCancelBtn.textContent = "Cancel";
			renameCancelBtn.style.cssText =
				"background:var(--bg);color:var(--text-muted);border:1px solid var(--border);" +
				"border-radius:6px;padding:4px 8px;font-size:11px;cursor:pointer;";

			renameRow.append(renameInput, renameSaveBtn, renameCancelBtn);

			// Sidebar chips strip for quick switching
			const chipsRow = document.createElement("div");
			chipsRow.style.cssText =
				"display:flex;flex-wrap:wrap;gap:5px;max-height:76px;overflow-y:auto;";

			// Editor textarea
			const editor = document.createElement("textarea");
			editor.rows = 12;
			editor.placeholder = "Write markdown notes for this workspace...";
			editor.style.cssText =
				"width:100%;flex:1;min-height:180px;box-sizing:border-box;resize:vertical;padding:9px 10px;" +
				"border-radius:8px;border:1px solid var(--border);background:var(--bg-elev);color:var(--text);" +
				"font-family:var(--mono,monospace);font-size:12px;line-height:1.5;";

			// Footer: live word/char count + timestamp + Download .md
			const footer = document.createElement("div");
			footer.style.cssText =
				"display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;";

			const statsEl = document.createElement("div");
			statsEl.style.cssText = "font-size:11px;color:var(--text-muted);";

			const downloadBtn = document.createElement("button");
			downloadBtn.type = "button";
			downloadBtn.textContent = "Download .md";
			downloadBtn.style.cssText =
				"background:var(--bg-elev);color:var(--text);border:1px solid var(--border);" +
				"border-radius:7px;padding:4px 9px;font-size:11.5px;font-weight:600;cursor:pointer;";

			footer.append(statsEl, downloadBtn);

			wrap.append(header, switcherRow, renameRow, chipsRow, editor, footer);
			const serverHost = document.createElement("div");
			serverHost.className = "pg-ops-card";
			serverHost.dataset.notesNotebooks = "";
			const nbHead = document.createElement("div");
			nbHead.className = "pg-notes-head";
			const nbTitle = document.createElement("div");
			nbTitle.className = "pg-notes-title";
			nbTitle.textContent = "Workspace Notebooks";
			const nbMakeBtn = document.createElement("button");
			nbMakeBtn.type = "button";
			nbMakeBtn.className = "pg-ops-btn-primary";
			nbMakeBtn.dataset.notesNewNotebook = "";
			nbMakeBtn.textContent = "+ New Notebook";
			nbHead.append(nbTitle, nbMakeBtn);
			const nbBar = document.createElement("div");
			nbBar.className = "pg-notes-nb-bar";
			const nbSel = document.createElement("select");
			nbSel.className = "pg-ops-input";
			nbSel.setAttribute("aria-label", "Select notebook");
			nbBar.append(nbSel);
			const nbBody = document.createElement("div");
			const nbErr = createActionError();
			serverHost.append(nbHead, nbBar, nbErr.el, nbBody);

			const localDetails = document.createElement("details");
			localDetails.className = "pg-backup-fold";
			const localSummary = document.createElement("summary");
			localSummary.className = "pg-backup-fold-summary";
			localSummary.textContent = "Local Browser Scratchpad";
			localDetails.append(localSummary, wrap);

			el.append(serverHost, localDetails);

			let disposed = false;
			let activeScreenCleanup: (() => void) | null = null;
			const loadNotebooks = async (selectId?: string) => {
				try {
					const snap = await apiFetch<any>("/api/notes/notebooks");
					if (disposed) return;
					const nbs: any[] = Array.isArray(snap?.notebooks) ? snap.notebooks : [];
					nbMakeBtn.hidden = !snap?.mayMake;
					nbSel.innerHTML = "";
					if (activeScreenCleanup) {
						activeScreenCleanup();
						activeScreenCleanup = null;
					}
					nbBody.innerHTML = "";
					if (nbs.length === 0) {
						nbBar.hidden = true;
						const empty = document.createElement("div");
						empty.className = "pg-notes-faded";
						empty.textContent = "No notebooks here yet.";
						nbBody.append(empty);
						return;
					}
					nbBar.hidden = false;
					for (const nb of nbs) {
						const o = document.createElement("option");
						o.value = String(nb.thing);
						o.textContent = String(nb.name || nb.thing);
						nbSel.append(o);
					}
					const targetId = (selectId && nbs.some((n) => n.thing === selectId)) ? selectId : String(nbs[0].thing);
					nbSel.value = targetId;
					const mountSelected = () => {
						if (activeScreenCleanup) {
							activeScreenCleanup();
							activeScreenCleanup = null;
						}
						activeScreenCleanup = renderNotesScreen(nbBody, {
							workspace: snap.workspace || "",
							notebook: nbSel.value,
						});
					};
					nbSel.onchange = mountSelected;
					mountSelected();
				} catch {
					if (!disposed) {
						serverHost.hidden = true;
						localDetails.open = true;
					}
				}
			};
			nbMakeBtn.onclick = async () => {
				nbMakeBtn.disabled = true;
				nbErr.clear();
				try {
					const res = await apiFetch<any>("/api/notes/notebooks", {
						method: "POST",
						body: JSON.stringify({ name: "Notebook" }),
					});
					await loadNotebooks(res?.notebook?.thing);
				} catch (e: any) {
					nbErr.set(e?.message || "Could not create notebook.");
				} finally {
					nbMakeBtn.disabled = false;
				}
			};
			void loadNotebooks();

			const getActiveNote = (): NoteDoc => {
				const found = state.notes.find((n) => n.id === state.activeId);
				if (found) return found;
				if (state.notes.length === 0) {
					const fresh = createDefaultNote("Scratchpad", "");
					state.notes.push(fresh);
				}
				state.activeId = state.notes[0].id;
				return state.notes[0];
			};

			const updateStats = (note: NoteDoc) => {
				const words = countWords(note.body);
				const chars = note.body.length;
				const ts = new Date(note.updatedAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
				statsEl.textContent =
					words + (words === 1 ? " word" : " words") + " · " +
					chars + (chars === 1 ? " char" : " chars") + " · saved " + ts;
			};

			const closeRename = () => {
				renameRow.style.display = "none";
			};

			const openRename = () => {
				const active = getActiveNote();
				renameInput.value = active.title;
				renameRow.style.display = "flex";
				renameInput.focus();
				renameInput.select();
			};

			const renderAll = () => {
				const active = getActiveNote();

				// Populate select dropdown
				noteSelect.innerHTML = "";
				for (const note of state.notes) {
					const opt = document.createElement("option");
					opt.value = note.id;
					opt.textContent = note.title;
					if (note.id === active.id) opt.selected = true;
					noteSelect.append(opt);
				}

				// Populate quick-switch chips
				chipsRow.innerHTML = "";
				for (const note of state.notes) {
					const chip = document.createElement("button");
					chip.type = "button";
					chip.textContent = note.title;
					const isActive = note.id === active.id;
					chip.style.cssText =
						"padding:3px 9px;border-radius:999px;font-size:11px;font-weight:600;cursor:pointer;" +
						"max-width:140px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" +
						(isActive
							? "background:var(--accent);color:var(--on-accent);border:1px solid var(--accent);"
							: "background:var(--bg-elev);color:var(--text-muted);border:1px solid var(--border);");
					chip.onclick = () => {
						closeRename();
						state.activeId = note.id;
						saveNotesState(state);
						renderAll();
					};
					chipsRow.append(chip);
				}

				if (editor.value !== active.body) {
					editor.value = active.body;
				}
				deleteBtn.disabled = state.notes.length <= 1;
				deleteBtn.style.opacity = state.notes.length <= 1 ? "0.45" : "1";
				updateStats(active);
			};

			const commitRename = () => {
				const nextTitle = renameInput.value.trim();
				if (nextTitle) {
					const active = getActiveNote();
					active.title = nextTitle;
					active.updatedAt = Date.now();
					saveNotesState(state);
				}
				closeRename();
				renderAll();
			};

			noteSelect.onchange = () => {
				closeRename();
				state.activeId = noteSelect.value;
				saveNotesState(state);
				renderAll();
			};

			newBtn.onclick = () => {
				closeRename();
				const next = createDefaultNote("Note " + (state.notes.length + 1), "");
				state.notes.unshift(next);
				state.activeId = next.id;
				saveNotesState(state);
				renderAll();
				openRename();
			};

			renameBtn.onclick = () => {
				if (renameRow.style.display === "flex") {
					closeRename();
				} else {
					openRename();
				}
			};
			renameSaveBtn.onclick = commitRename;
			renameCancelBtn.onclick = closeRename;
			renameInput.onkeydown = (ev: KeyboardEvent) => {
				if (ev.key === "Enter") {
					ev.preventDefault();
					commitRename();
				} else if (ev.key === "Escape") {
					ev.preventDefault();
					closeRename();
				}
			};

			deleteBtn.onclick = () => {
				if (state.notes.length <= 1) return;
				closeRename();
				const active = getActiveNote();
				state.notes = state.notes.filter((n) => n.id !== active.id);
				state.activeId = state.notes[0].id;
				saveNotesState(state);
				renderAll();
			};

			editor.oninput = () => {
				const active = getActiveNote();
				active.body = editor.value;
				active.updatedAt = Date.now();
				saveNotesState(state);
				updateStats(active);
			};

			downloadBtn.onclick = () => {
				const active = getActiveNote();
				const md = "# " + active.title + "\n\n" + active.body + (active.body.endsWith("\n") ? "" : "\n");
				const blob = new Blob([md], { type: "text/markdown;charset=utf-8" });
				const url = URL.createObjectURL(blob);
				const a = document.createElement("a");
				a.href = url;
				a.download = slugifyFilename(active.title);
				document.body.append(a);
				a.click();
				a.remove();
				URL.revokeObjectURL(url);
			};

			const onStorage = (ev: StorageEvent) => {
				if (ev.key === NOTES_STORAGE_KEY) {
					state = loadNotesState();
					renderAll();
				}
			};
			window.addEventListener("storage", onStorage);

			renderAll();

			return () => {
				disposed = true;
				if (activeScreenCleanup) {
					activeScreenCleanup();
					activeScreenCleanup = null;
				}
				window.removeEventListener("storage", onStorage);
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 4. @pig-roam/host-bridge (upstream apps/p4/plugins/host-bridge)
// ---------------------------------------------------------------------------

const p4HostBridgeServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const HostBridgeInfo = local("pig-roam.hostbridge.info", {
	version: 1,
	params: {},
	members: {
		shell: str(),
		safeArea: bool(),
		floatingControls: bool(),
		singleInstance: bool(),
		nativeMenu: bool(),
		systemTray: bool(),
		deepLinks: bool(),
	},
});

export default defineFacet((host) => {
	host.serve(HostBridgeInfo, () => ({
		shell: constant("mygo"),
		safeArea: constant(true),
		floatingControls: constant(true),
		singleInstance: constant(true),
		nativeMenu: constant(true),
		systemTray: constant(true),
		deepLinks: constant(true),
	}));
});
`

const p4HostBridgeWebTS = `import { defineFacet, getShell, registerView } from "@pig-roam/app/v1/web";

const VERSION = 1;
const CHANNEL = "pi-host";
const HOST_EVENT = "pi-host";
const HANDLER = "piHost";
const CAPABILITIES_MAX = 16;
const CAPABILITY_NAME_MAX = 64;
const LENGTH_MAX = 100_000;
const KEY_MAX = 2_048;
const TITLE_MAX = 256;

const SAFE_AREA_PROPS = [
	"--safe-area-inset-top",
	"--safe-area-inset-right",
	"--safe-area-inset-bottom",
	"--safe-area-inset-left",
	"--titlebar-area-x",
	"--titlebar-area-y",
	"--titlebar-area-width",
	"--titlebar-area-height",
] as const;

type Appearance = "system" | "light" | "dark";
type RouteEntry = "push" | "replace";

interface Point {
	readonly x: number;
	readonly y: number;
}

interface Rect {
	readonly x: number;
	readonly y: number;
	readonly width: number;
	readonly height: number;
}

interface HostBridgeRegion {
	readonly id: string;
	readonly x: number;
	readonly y: number;
	readonly width: number;
	readonly height: number;
}

interface HostBridgeValues {
	readonly insets: { readonly top: number; readonly right: number; readonly bottom: number; readonly left: number };
	readonly titlebarArea: Rect;
	readonly regions: readonly HostBridgeRegion[];
	readonly linkBase?: string;
}

type HostMessage =
	| { readonly kind: "hello"; readonly version: 1; readonly sequence: number; readonly values: HostBridgeValues; readonly capabilities: readonly string[] }
	| { readonly kind: "values"; readonly version: 1; readonly sequence: number; readonly values: HostBridgeValues }
	| { readonly kind: "pointer"; readonly version: 1; readonly ask: number; readonly at: Point | null }
	| { readonly kind: "navigate"; readonly version: 1; readonly key: string; readonly entry: RouteEntry };

type PageMessage =
	| { readonly kind: "hello"; readonly version: 1; readonly appearance: Appearance }
	| { readonly kind: "ready"; readonly version: 1; readonly sequence: number }
	| { readonly kind: "appearance"; readonly version: 1; readonly preference: Appearance }
	| { readonly kind: "bye"; readonly version: 1 }
	| { readonly kind: "pointer"; readonly version: 1; readonly sequence: number; readonly ask: number; readonly control: Rect | null }
	| { readonly kind: "route"; readonly version: 1; readonly key: string; readonly title: string; readonly entry: RouteEntry }
	| { readonly kind: "signedOut"; readonly version: 1; readonly sequence: number };

interface SafeAreaInsets {
	top: number;
	right: number;
	bottom: number;
	left: number;
}

interface BridgeChannel {
	postMessage(message: unknown): void;
}

interface HostTransport {
	send(message: PageMessage): void;
	depart(): void;
	arrive(): void;
	listen(read: (v: unknown) => HostMessage | undefined, received: (msg: HostMessage, origin: string | undefined) => void): () => void;
}

function codePointsEnd(text: string, max: number): number {
	if (text.length <= max) return text.length;
	let end = 0;
	for (let count = 0; count < max && end < text.length; count++) {
		const unit = text.charCodeAt(end);
		const low = end + 1 < text.length ? text.charCodeAt(end + 1) : 0;
		end += unit >= 0xd800 && unit <= 0xdbff && low >= 0xdc00 && low <= 0xdfff ? 2 : 1;
	}
	return end;
}

export function isHostBridgeRouteKey(key: string): boolean {
	if (typeof key !== "string" || key === "" || codePointsEnd(key, KEY_MAX) < key.length) return false;
	if (!key.startsWith("/") || key.startsWith("//")) return false;
	if (/[\\#\u0000-\u001f\u007f]/u.test(key)) return false;
	const [path = ""] = key.split("?", 1);
	return path.split("/").every((segment) => {
		try {
			const decoded = decodeURIComponent(segment);
			return decoded !== "." && decoded !== ".." && !decoded.includes("\\");
		} catch {
			return false;
		}
	});
}

function isSafeSeq(v: unknown): v is number {
	return typeof v === "number" && Number.isSafeInteger(v) && v >= 0;
}

function isLength(v: unknown): v is number {
	return typeof v === "number" && Number.isFinite(v) && v >= 0 && v <= LENGTH_MAX;
}

function isRectObj(v: unknown): v is Rect {
	if (typeof v !== "object" || v === null || Array.isArray(v)) return false;
	const keys = Object.keys(v);
	const r = v as Record<string, unknown>;
	return keys.length === 4 && isLength(r.x) && isLength(r.y) && isLength(r.width) && isLength(r.height);
}

function isValuesObj(v: unknown): v is HostBridgeValues {
	if (typeof v !== "object" || v === null || Array.isArray(v)) return false;
	const obj = v as Record<string, unknown>;
	const keys = Object.keys(obj);
	if (keys.length < 3 || keys.length > 4) return false;
	for (const k of keys) {
		if (k !== "insets" && k !== "titlebarArea" && k !== "regions" && k !== "linkBase") return false;
	}
	if (typeof obj.insets !== "object" || obj.insets === null || Array.isArray(obj.insets)) return false;
	const ins = obj.insets as Record<string, unknown>;
	if (Object.keys(ins).length !== 4 || !isLength(ins.top) || !isLength(ins.right) || !isLength(ins.bottom) || !isLength(ins.left)) return false;
	if (!isRectObj(obj.titlebarArea)) return false;
	if (!Array.isArray(obj.regions) || obj.regions.length > 16) return false;
	const seen = new Set<string>();
	for (const reg of obj.regions) {
		if (typeof reg !== "object" || reg === null || Array.isArray(reg)) return false;
		const r = reg as Record<string, unknown>;
		if (Object.keys(r).length !== 5 || typeof r.id !== "string" || r.id.length === 0 || codePointsEnd(r.id, 64) < r.id.length) return false;
		if (!isLength(r.x) || !isLength(r.y) || !isLength(r.width) || !isLength(r.height)) return false;
		if (seen.has(r.id)) return false;
		seen.add(r.id);
	}
	if (obj.linkBase !== undefined) {
		if (typeof obj.linkBase !== "string" || obj.linkBase.length === 0 || codePointsEnd(obj.linkBase, 2048) < obj.linkBase.length) return false;
	}
	return true;
}

export function readHostBridgeMessage(value: unknown): HostMessage | undefined {
	if (typeof value !== "object" || value === null || Array.isArray(value)) return undefined;
	const obj = value as Record<string, unknown>;
	if (obj.version !== VERSION || typeof obj.kind !== "string") return undefined;
	const keys = Object.keys(obj);
	switch (obj.kind) {
		case "hello": {
			if (keys.length !== 5 || !isSafeSeq(obj.sequence) || !isValuesObj(obj.values)) return undefined;
			if (!Array.isArray(obj.capabilities) || obj.capabilities.length > CAPABILITIES_MAX) return undefined;
			for (const c of obj.capabilities) {
				if (typeof c !== "string" || c === "" || codePointsEnd(c, CAPABILITY_NAME_MAX) < c.length) return undefined;
			}
			return obj as unknown as HostMessage;
		}
		case "values": {
			if (keys.length !== 4 || !isSafeSeq(obj.sequence) || !isValuesObj(obj.values)) return undefined;
			return obj as unknown as HostMessage;
		}
		case "pointer": {
			if (keys.length !== 4 || !isSafeSeq(obj.ask)) return undefined;
			if (obj.at !== null) {
				if (typeof obj.at !== "object" || obj.at === null || Array.isArray(obj.at)) return undefined;
				const pt = obj.at as Record<string, unknown>;
				if (Object.keys(pt).length !== 2 || !isLength(pt.x) || !isLength(pt.y)) return undefined;
			}
			return obj as unknown as HostMessage;
		}
		case "navigate": {
			if (keys.length !== 4 || typeof obj.key !== "string" || !isHostBridgeRouteKey(obj.key)) return undefined;
			if (obj.entry !== "push" && obj.entry !== "replace") return undefined;
			return obj as unknown as HostMessage;
		}
		default:
			return undefined;
	}
}

function appChannel(): BridgeChannel | undefined {
	const page = globalThis as unknown as {
		readonly webkit?: { readonly messageHandlers?: Record<string, BridgeChannel | undefined> };
		readonly chrome?: { readonly webview?: BridgeChannel };
	};
	const channel = page.webkit?.messageHandlers?.[HANDLER] ?? page.chrome?.webview;
	return typeof channel?.postMessage === "function" ? channel : undefined;
}

function crossOriginParent(): Window | undefined {
	if (typeof window === "undefined" || window.parent === window) return undefined;
	try {
		void window.parent.location.href;
		return undefined;
	} catch {
		return window.parent;
	}
}

function createHostTransport(): HostTransport | undefined {
	const channel = appChannel();
	if (channel !== undefined) {
		let hidden = false;
		const send = (message: PageMessage) => channel.postMessage(message);
		return {
			send,
			depart: () => {
				hidden = true;
				send({ kind: "bye", version: VERSION });
			},
			arrive: () => {
				hidden = false;
			},
			listen: (read, received) => {
				const listener = (event: Event) => {
					if (hidden) return;
					const msg = read((event as CustomEvent<unknown>).detail);
					if (msg !== undefined) received(msg, undefined);
				};
				window.addEventListener(HOST_EVENT, listener);
				return () => window.removeEventListener(HOST_EVENT, listener);
			},
		};
	}
	const parent = crossOriginParent();
	if (parent === undefined) return undefined;
	let origin: string | undefined;
	let departure: MessagePort | undefined;
	let hidden = false;
	const post = (message: PageMessage, targetOrigin: string) => {
		parent.postMessage({ channel: CHANNEL, message }, targetOrigin);
	};
	return {
		send: (message) => {
			if (origin !== undefined) post(message, origin);
			else if (message.kind === "hello") post(message, "*");
		},
		depart: () => {
			hidden = true;
			departure?.postMessage({ channel: CHANNEL, message: { kind: "bye", version: VERSION } });
		},
		arrive: () => {
			hidden = false;
		},
		listen: (read, received) => {
			const listener = (event: MessageEvent<unknown>) => {
				if (hidden || event.source !== parent || (origin !== undefined && event.origin !== origin)) return;
				const data = event.data;
				if (typeof data !== "object" || data === null) return;
				const envKeys = Object.keys(data);
				const env = data as { channel?: unknown; message?: unknown };
				if (envKeys.length !== 2 || env.channel !== CHANNEL || !("message" in env)) return;
				const msg = read(env.message);
				if (msg === undefined) return;
				if (msg.kind === "hello") {
					origin = event.origin;
					if (event.ports && event.ports.length === 1) {
						departure?.close();
						departure = event.ports[0];
					}
				}
				received(msg, event.origin);
			};
			window.addEventListener("message", listener);
			return () => {
				window.removeEventListener("message", listener);
				departure?.close();
				departure = undefined;
			};
		},
	};
}

function afterFrames(count: number, done: () => void): () => void {
	let frame = 0;
	let timer: ReturnType<typeof setTimeout> | undefined;
	const step = (left: number) => {
		frame = requestAnimationFrame(() => {
			timer = setTimeout(() => (left > 1 ? step(left - 1) : done()), 0);
		});
	};
	step(count);
	return () => {
		cancelAnimationFrame(frame);
		if (timer !== undefined) clearTimeout(timer);
	};
}

function whenShown(done: () => void): () => void {
	if (typeof PerformanceObserver !== "undefined" && Array.isArray(PerformanceObserver.supportedEntryTypes) && PerformanceObserver.supportedEntryTypes.includes("paint")) {
		let cancelFrames = () => {};
		const paints = new PerformanceObserver((list, observer) => {
			if (list.getEntriesByName("first-contentful-paint").length === 0) return;
			observer.disconnect();
			cancelFrames = afterFrames(1, done);
		});
		paints.observe({ type: "paint", buffered: true });
		return () => {
			paints.disconnect();
			cancelFrames();
		};
	}
	return afterFrames(2, done);
}

const INTERACTIVE_SELECTOR = [
	":any-link",
	"button",
	"input",
	"textarea",
	"select",
	"summary",
	"label",
	'[role~="button" i]',
	'[role~="link" i]',
	'[role~="tab" i]',
	'[role~="menuitem" i]',
	'[role~="menuitemcheckbox" i]',
	'[role~="menuitemradio" i]',
	'[role~="option" i]',
	'[role~="treeitem" i]',
	'[role~="checkbox" i]',
	'[role~="radio" i]',
	'[role~="switch" i]',
	'[role~="slider" i]',
	'[role~="combobox" i]',
	'[role~="textbox" i]',
	'[role~="searchbox" i]',
	'[role~="spinbutton" i]',
	'[tabindex]:not([tabindex="-1"])',
	'[contenteditable]:not([contenteditable="false" i])',
	"iframe",
	"video",
	"audio",
].join(", ");

function regionOf(element: Element): string {
	return getComputedStyle(element).getPropertyValue("--app-region").trim();
}

function controlAt(at: Point): Rect | null {
	const hit = document.elementFromPoint(at.x, at.y);
	if (hit === null) return { x: Math.floor(at.x), y: Math.floor(at.y), width: 1, height: 1 };
	let control: Element | null = hit.closest(INTERACTIVE_SELECTOR);
	if (control === null) {
		const reg = regionOf(hit);
		if (reg === "drag") return null;
		if (reg === "no-drag") {
			let outer = hit;
			while (outer.parentElement !== null && regionOf(outer.parentElement) === "no-drag") outer = outer.parentElement;
			control = outer;
		} else {
			control = hit;
		}
	}
	const root = document.documentElement;
	const viewport: Rect = { x: 0, y: 0, width: root.clientWidth, height: root.clientHeight };
	for (const element of [control, hit]) {
		const raw = element.getBoundingClientRect();
		const left = Math.max(raw.x, viewport.x);
		const top = Math.max(raw.y, viewport.y);
		const right = Math.min(raw.x + raw.width, viewport.x + viewport.width);
		const bottom = Math.min(raw.y + raw.height, viewport.y + viewport.height);
		if (right > left && bottom > top) {
			const x = Math.floor(left);
			const y = Math.floor(top);
			const box: Rect = { x, y, width: Math.ceil(right) - x, height: Math.ceil(bottom) - y };
			if (at.x >= box.x && at.x < box.x + box.width && at.y >= box.y && at.y < box.y + box.height) return box;
		}
	}
	return { x: Math.floor(at.x), y: Math.floor(at.y), width: 1, height: 1 };
}

class TitlebarControls {
	private readonly report: (ask: number, control: Rect | null) => void;
	private at: { readonly point: Point; readonly ask: number } | undefined;
	private last: Rect | null | undefined;
	private frame = 0;

	constructor(report: (ask: number, control: Rect | null) => void) {
		this.report = report;
	}

	pointer(ask: number, at: Point | null): void {
		cancelAnimationFrame(this.frame);
		this.frame = 0;
		this.at = at === null ? undefined : { point: at, ask };
		this.last = undefined;
		this.answer();
	}

	stop(): void {
		cancelAnimationFrame(this.frame);
		this.frame = 0;
	}

	private answer(): void {
		const at = this.at;
		if (at === undefined) return;
		const control = controlAt(at.point);
		const last = this.last;
		const changed = last === undefined || (last === null || control === null
			? last !== control
			: (last.x !== control.x || last.y !== control.y || last.width !== control.width || last.height !== control.height));
		if (changed) {
			this.last = control;
			this.report(at.ask, control);
		}
		this.frame = requestAnimationFrame(() => this.answer());
	}
}

function checkedLinkBase(base: string, origin: string): string | null {
	try {
		const url = new URL(base);
		if (url.origin !== origin || /[?#]/u.test(base) || !/^https?:$/u.test(url.protocol)) return null;
		return url.href.replace(/\/$/u, "");
	} catch {
		return null;
	}
}

function detectHostShell(): string {
	const w = window as unknown as Record<string, unknown>;
	if (w.__MYGO__ || w.mygo) return "mygo";
	const webkit = w.webkit as { messageHandlers?: Record<string, unknown> } | undefined;
	if (webkit?.messageHandlers?.piHost || webkit?.messageHandlers?.mygo || webkit?.messageHandlers?.hostBridge) return "mygo";
	if (typeof navigator !== "undefined" && /mygo/i.test(navigator.userAgent || "")) return "mygo";
	return "browser";
}

function readSafeAreaInsets(): SafeAreaInsets {
	const insets: SafeAreaInsets = { top: 0, right: 0, bottom: 0, left: 0 };
	const w = window as unknown as {
		__PIG_ROAM_SAFE_AREA__?: Partial<SafeAreaInsets>;
		__PIGGY_SAFE_AREA__?: Partial<SafeAreaInsets>;
	};
	const src = w.__PIG_ROAM_SAFE_AREA__ || w.__PIGGY_SAFE_AREA__;
	if (src) {
		insets.top = Number(src.top) || 0;
		insets.right = Number(src.right) || 0;
		insets.bottom = Number(src.bottom) || 0;
		insets.left = Number(src.left) || 0;
		return insets;
	}
	const nav = navigator as unknown as {
		windowControlsOverlay?: { visible?: boolean; getTitlebarAreaRect?: () => DOMRect };
	};
	if (nav?.windowControlsOverlay?.visible && typeof nav.windowControlsOverlay.getTitlebarAreaRect === "function") {
		const rect = nav.windowControlsOverlay.getTitlebarAreaRect();
		if (rect) {
			insets.top = Math.max(0, Math.round(rect.y || 0));
			insets.left = Math.max(0, Math.round(rect.x || 0));
		}
	}
	return insets;
}

export default defineFacet(() => {
	const sh = getShell();
	const root = document.documentElement;

	const prevHostShell = root.dataset.hostShell;
	const prevTitle = document.title;
	const prevProps = new Map<string, string>();
	for (const prop of SAFE_AREA_PROPS) {
		prevProps.set(prop, root.style.getPropertyValue(prop));
	}

	const hostShell = detectHostShell();
	root.dataset.hostShell = hostShell;

	let hasBridgeValues = false;
	const applyBridgeValues = (values: HostBridgeValues, origin: string | undefined) => {
		hasBridgeValues = true;
		root.style.setProperty("--safe-area-inset-top", values.insets.top + "px");
		root.style.setProperty("--safe-area-inset-right", values.insets.right + "px");
		root.style.setProperty("--safe-area-inset-bottom", values.insets.bottom + "px");
		root.style.setProperty("--safe-area-inset-left", values.insets.left + "px");
		root.style.setProperty("--titlebar-area-x", values.titlebarArea.x + "px");
		root.style.setProperty("--titlebar-area-y", values.titlebarArea.y + "px");
		root.style.setProperty("--titlebar-area-width", values.titlebarArea.width + "px");
		root.style.setProperty("--titlebar-area-height", values.titlebarArea.height + "px");
		const base = values.linkBase !== undefined && origin !== undefined ? checkedLinkBase(values.linkBase, origin) : null;
		root.dataset.hostLinkBase = base ?? "";
	};

	const applySafeArea = () => {
		if (hasBridgeValues) return;
		const insets = readSafeAreaInsets();
		root.style.setProperty("--safe-area-inset-top", insets.top + "px");
		root.style.setProperty("--safe-area-inset-right", insets.right + "px");
		root.style.setProperty("--safe-area-inset-bottom", insets.bottom + "px");
		root.style.setProperty("--safe-area-inset-left", insets.left + "px");
	};

	const syncTitle = () => {
		const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
		const route = st && (st.activeRoute || st.route) ? String(st.activeRoute || st.route) : "";
		const nextTitle = route ? "PiG Roam · " + route.charAt(0).toUpperCase() + route.slice(1) : "PiG Roam";
		if (document.title !== nextTitle) {
			document.title = nextTitle;
		}
		window.dispatchEvent(new CustomEvent("pig-roam:host-title", { detail: { title: nextTitle, shell: hostShell } }));
		if (window.parent && window.parent !== window && !hasBridgeValues) {
			try {
				window.parent.postMessage({ type: "pig-roam:host-title", title: nextTitle, shell: hostShell }, "*");
			} catch {}
		}
	};

	// ERNDL-1474 host-bridge v1 handshake
	const transport = createHostTransport();
	let stopTransport = () => {};
	let cancelShown = () => {};
	let cancelSettle = () => {};
	let bridgeSeq = 0;
	let visitState: "waiting" | "owed" | "ready" = "waiting";
	let settled = false;
	let rendered = false;
	let bridgeCaps = new Set<string>();
	let lastRouteKey: string | undefined;
	let toldAppearance: Appearance = (() => {
		const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
		return st?.theme === "light" || st?.theme === "dark" ? st.theme : "system";
	})();
	let currentAppearance: Appearance = toldAppearance;
	const controls = new TitlebarControls((ask, control) => {
		transport?.send({ kind: "pointer", version: VERSION, sequence: bridgeSeq, ask, control });
	});

	const reportRoute = (entry: RouteEntry, force = false) => {
		if (!transport || !bridgeCaps.has("route")) return;
		const key = window.location.pathname + window.location.search;
		if ((key === lastRouteKey && entry === "replace" && !force) || !isHostBridgeRouteKey(key)) return;
		lastRouteKey = key;
		const title = document.title;
		transport.send({
			kind: "route",
			version: VERSION,
			key,
			title: title.slice(0, codePointsEnd(title, TITLE_MAX)),
			entry,
		});
	};

	const trySendReady = () => {
		if (!transport || visitState !== "owed" || !settled || !rendered) return;
		visitState = "ready";
		transport.send({ kind: "ready", version: VERSION, sequence: bridgeSeq });
	};

	const scheduleSettle = () => {
		cancelSettle();
		visitState = "owed";
		settled = false;
		cancelSettle = afterFrames(2, () => {
			settled = true;
			trySendReady();
		});
	};

	const onPageHide = () => {
		visitState = "waiting";
		cancelSettle();
		bridgeCaps = new Set();
		controls.stop();
		transport?.depart();
	};
	const onPageShow = (ev: PageTransitionEvent) => {
		if (!ev.persisted || !transport) return;
		transport.arrive();
		toldAppearance = currentAppearance;
		transport.send({ kind: "hello", version: VERSION, appearance: currentAppearance });
	};

	if (transport) {
		stopTransport = transport.listen(readHostBridgeMessage, (msg, origin) => {
			switch (msg.kind) {
				case "hello": {
					if (msg.sequence > bridgeSeq) {
						bridgeSeq = msg.sequence;
						applyBridgeValues(msg.values, origin);
					}
					scheduleSettle();
					bridgeCaps = new Set(msg.capabilities);
					if (!bridgeCaps.has("pointer")) controls.stop();
					if (bridgeCaps.has("route")) reportRoute("replace", true);
					if (currentAppearance !== toldAppearance) {
						toldAppearance = currentAppearance;
						transport.send({ kind: "appearance", version: VERSION, preference: currentAppearance });
					}
					return;
				}
				case "values": {
					if (visitState === "waiting" || msg.sequence <= bridgeSeq) return;
					bridgeSeq = msg.sequence;
					applyBridgeValues(msg.values, origin);
					if (visitState === "owed") scheduleSettle();
					return;
				}
				case "pointer": {
					if (visitState !== "waiting" && bridgeCaps.has("pointer")) {
						controls.pointer(msg.ask, msg.at);
					}
					return;
				}
				case "navigate": {
					if (visitState === "waiting" || !bridgeCaps.has("route") || !isHostBridgeRouteKey(msg.key)) return;
					const cur = window.location.pathname + window.location.search;
					if (msg.key === cur) {
						reportRoute("replace", true);
						return;
					}
					try {
						if (msg.entry === "push") window.history.pushState({}, "", msg.key);
						else window.history.replaceState({}, "", msg.key);
					} catch {}
					window.dispatchEvent(new PopStateEvent("popstate"));
					reportRoute(msg.entry, true);
					return;
				}
			}
		});
		window.addEventListener("pagehide", onPageHide);
		window.addEventListener("pageshow", onPageShow);
		transport.send({ kind: "hello", version: VERSION, appearance: currentAppearance });
		cancelShown = whenShown(() => {
			rendered = true;
			trySendReady();
		});
	}

	const onKeyDown = (ev: KeyboardEvent) => {
		if (!(ev.metaKey || ev.ctrlKey)) return;
		const key = ev.key.toLowerCase();
		let shortcut: string | null = null;
		if (key === "k") shortcut = "command-palette";
		else if (key === "b") shortcut = "toggle-sidebar";
		else if (key === "n" && !ev.shiftKey) shortcut = "new-session";
		else if (key === "r" && ev.shiftKey) shortcut = "apply-plugins";
		if (!shortcut) return;

		const detail = {
			shortcut,
			key,
			metaKey: ev.metaKey,
			ctrlKey: ev.ctrlKey,
			shiftKey: ev.shiftKey,
			shell: hostShell,
		};
		window.dispatchEvent(new CustomEvent("pig-roam:host-shortcut", { detail }));
		if (window.parent && window.parent !== window) {
			try {
				window.parent.postMessage({ type: "pig-roam:host-shortcut", ...detail }, "*");
			} catch {}
		}
	};

	const onResize = () => applySafeArea();
	const onRouteChange = () => {
		syncTitle();
		reportRoute("replace");
	};

	applySafeArea();
	syncTitle();

	window.addEventListener("resize", onResize);
	window.addEventListener("popstate", onRouteChange);
	window.addEventListener("hashchange", onRouteChange);
	window.addEventListener("keydown", onKeyDown);

	const wco = (navigator as unknown as {
		windowControlsOverlay?: EventTarget;
	})?.windowControlsOverlay;
	if (wco && typeof wco.addEventListener === "function") {
		wco.addEventListener("geometrychange", onResize);
	}

	let unsub: (() => void) | undefined;
	if (sh && typeof sh.subscribe === "function") {
		unsub = sh.subscribe((nextState) => {
			syncTitle();
			reportRoute("push");
			const nextApp: Appearance = nextState?.theme === "light" || nextState?.theme === "dark" ? nextState.theme : "system";
			if (nextApp !== currentAppearance) {
				currentAppearance = nextApp;
				if (transport && visitState !== "waiting" && currentAppearance !== toldAppearance) {
					toldAppearance = currentAppearance;
					transport.send({ kind: "appearance", version: VERSION, preference: currentAppearance });
				}
			}
		});
	}

	const isDesktopHost = hostShell === "mygo";
	const capabilities: ReadonlyArray<{ label: string; detail: string; active: boolean }> = [
		{ label: "Single-Instance Lock", detail: "Focus existing window & forward args", active: isDesktopHost },
		{ label: "Native Menu Bar", detail: "File, Edit, View, Window shortcuts", active: isDesktopHost },
		{ label: "System Tray", detail: "Quick switch & quit menu bar item", active: isDesktopHost },
		{ label: "pig:// Deep Links", detail: "home, coding, admin, session, durable", active: isDesktopHost },
	];

	const unregView = registerView({
		id: "pig-roam.hostbridge.inspector",
		slot: "inspector",
		title: "Host",
		order: 110,
		render(el: HTMLElement) {
			el.innerHTML = "";

			const wrap = document.createElement("div");
			wrap.style.cssText = "display:flex;flex-direction:column;gap:8px;padding:10px;font-size:12.5px;color:var(--text);";

			const header = document.createElement("div");
			header.style.cssText =
				"display:flex;align-items:center;justify-content:space-between;gap:8px;" +
				"padding:8px 10px;background:var(--bg-elev);border:1px solid var(--border);border-radius:8px;";

			const titleBox = document.createElement("div");
			const titleEl = document.createElement("div");
			titleEl.textContent = "Desktop Host Bridge";
			titleEl.style.cssText = "font-weight:600;color:var(--text);";
			const subEl = document.createElement("div");
			subEl.textContent = "Shell: " + hostShell + (isDesktopHost ? " (native desktop)" : " (web browser)");
			subEl.style.cssText = "font-size:11.5px;color:var(--text-muted);margin-top:2px;";
			titleBox.append(titleEl, subEl);

			const badge = document.createElement("span");
			badge.textContent = isDesktopHost ? "Native" : "Browser";
			badge.style.cssText =
				"padding:2px 8px;border-radius:999px;font-size:11px;font-weight:600;" +
				"border:1px solid var(--border);background:var(--bg);" +
				(isDesktopHost ? "color:var(--accent);" : "color:var(--text-muted);");
			header.append(titleBox, badge);

			const list = document.createElement("div");
			list.style.cssText = "display:flex;flex-direction:column;gap:6px;";
			for (const cap of capabilities) {
				const row = document.createElement("div");
				row.style.cssText =
					"display:flex;align-items:center;justify-content:space-between;gap:8px;" +
					"padding:7px 9px;background:var(--bg-elev);border:1px solid var(--border);border-radius:8px;";
				const left = document.createElement("div");
				const nameEl = document.createElement("div");
				nameEl.textContent = cap.label;
				nameEl.style.cssText = "font-weight:600;font-size:12px;color:var(--text);";
				const descEl = document.createElement("div");
				descEl.textContent = cap.detail;
				descEl.style.cssText = "font-size:11px;color:var(--text-muted);margin-top:1px;";
				left.append(nameEl, descEl);

				const status = document.createElement("span");
				status.textContent = cap.active ? "Active" : "Desktop only";
				status.style.cssText =
					"font-size:11px;font-weight:600;white-space:nowrap;" +
					(cap.active ? "color:var(--accent);" : "color:var(--text-muted);");
				row.append(left, status);
				list.append(row);
			}

			const actions = document.createElement("div");
			actions.style.cssText =
				"display:flex;flex-direction:column;gap:6px;padding:8px 10px;" +
				"background:var(--bg-elev);border:1px solid var(--border);border-radius:8px;";

			const testBtn = document.createElement("button");
			testBtn.type = "button";
			testBtn.textContent = "Test pig://admin/secrets";
			testBtn.style.cssText =
				"background:var(--bg);color:var(--text);border:1px solid var(--border);" +
				"border-radius:7px;padding:6px 10px;font-size:12px;font-weight:600;cursor:pointer;text-align:left;";

			const statusEl = document.createElement("div");
			statusEl.textContent = "Dispatches pig-roam:deeplink into the active shell.";
			statusEl.style.cssText = "font-size:11px;color:var(--text-muted);";

			testBtn.onclick = () => {
				const detail = { url: "pig://admin/secrets", route: "admin", tab: "secrets" };
				window.dispatchEvent(new CustomEvent("pig-roam:deeplink", { detail }));
				statusEl.textContent = "Dispatched pig://admin/secrets";
			};

			actions.append(testBtn, statusEl);
			wrap.append(header, list, actions);
			el.append(wrap);
		},
	});

	return () => {
		if (typeof unregView === "function") unregView();
		if (transport) {
			transport.send({ kind: "bye", version: VERSION });
			stopTransport();
			window.removeEventListener("pagehide", onPageHide);
			window.removeEventListener("pageshow", onPageShow);
		}
		cancelShown();
		cancelSettle();
		controls.stop();
		window.removeEventListener("resize", onResize);
		window.removeEventListener("popstate", onRouteChange);
		window.removeEventListener("hashchange", onRouteChange);
		window.removeEventListener("keydown", onKeyDown);
		if (wco && typeof wco.removeEventListener === "function") {
			wco.removeEventListener("geometrychange", onResize);
		}
		if (typeof unsub === "function") unsub();

		if (prevHostShell === undefined) {
			delete root.dataset.hostShell;
		} else {
			root.dataset.hostShell = prevHostShell;
		}
		delete root.dataset.hostLinkBase;
		for (const prop of SAFE_AREA_PROPS) {
			const prev = prevProps.get(prop) || "";
			if (prev) {
				root.style.setProperty(prop, prev);
			} else {
				root.style.removeProperty(prop);
			}
		}
		document.title = prevTitle;
	};
});
`
