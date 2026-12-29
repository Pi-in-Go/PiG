package runtime

import (
	"fmt"
	"os"
	"path/filepath"
)

var platformP4Plugins = []CoreP4PluginSpec{
	{
		ID:          "environments",
		PackageName: "@pig-roam/environments",
		Description: "PiG Roam execution environments: local machine, active workspace cwd, and pluggable remote/sandbox slots",
		ServerTS:    p4EnvironmentsServerTS,
		WebTS:       p4EnvironmentsWebTS,
	},
	{
		ID:          "providers",
		PackageName: "@pig-roam/providers",
		Description: "PiG Roam LLM provider catalog, model routing slots, and active harness backend overview",
		ServerTS:    p4ProvidersServerTS,
		WebTS:       p4ProvidersWebTS,
	},
	{
		ID:          "secrets",
		PackageName: "@pig-roam/secrets",
		Description: "PiG Roam redacted secrets vault contract and masked credential slot inspector",
		ServerTS:    p4SecretsServerTS,
		WebTS:       p4SecretsWebTS,
	},
	{
		ID:          "sign-in",
		PackageName: "@pig-roam/sign-in",
		Description: "PiG Roam local owner session contract, identity badge, and single-use owner-link info",
		ServerTS:    p4SignInServerTS,
		WebTS:       p4SignInWebTS,
	},
}

// PlatformP4Plugins returns a copy of the 4 platform apps/p4 plugin specs in stable order.
func PlatformP4Plugins() []CoreP4PluginSpec {
	out := make([]CoreP4PluginSpec, len(platformP4Plugins))
	copy(out, platformP4Plugins)
	return out
}

// PlatformP4PluginNames returns the canonical package names of the 4 platform apps/p4 plugins in stable order.
func PlatformP4PluginNames() []string {
	names := make([]string, len(platformP4Plugins))
	for i, spec := range platformP4Plugins {
		names[i] = spec.PackageName
	}
	return names
}

// SeedPlatformP4Plugins writes the 4 platform apps/p4 Chord plugins under root/<id>/.
// Built-in plugin source files are updated in place via writeFileIfChanged while
// preserving any extra files in the directory. User plugins live in <dataDir>/plugins/.
func SeedPlatformP4Plugins(root string) error {
	return seedPlatformPluginSpecs(root, platformP4Plugins)
}

func seedPlatformPluginSpecs(root string, specs []CoreP4PluginSpec) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("create platform plugins root %s: %w", root, err)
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
// 1. @pig-roam/environments (upstream apps/p4/plugins/environments)
// ---------------------------------------------------------------------------

const p4EnvironmentsServerTS = `import { constant, defineFacet, local, num, str } from "@pig-roam/app/v1";

export const EnvironmentsList = local("pig-roam.environments.list", {
	version: 1,
	params: {},
	members: {
		defaultEnv: str(),
		count: num(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(EnvironmentsList, () => ({
		defaultEnv: constant("local"),
		count: constant(1),
		status: constant("ready"),
	}));
});
`

const p4EnvironmentsWebTS = `import { defineFacet, registerView, getShell } from "@pig-roam/app/v1/web";

interface EnvSlot {
	id: string;
	name: string;
	kind: string;
	detail: string;
	status: "ready" | "pluggable";
}

const PLUGGABLE_SLOTS: EnvSlot[] = [
	{
		id: "ssh",
		name: "SSH Remote Host",
		kind: "remote",
		detail: "Connect a remote Linux/macOS host over SSH with workspace sync.",
		status: "pluggable",
	},
	{
		id: "sandbox",
		name: "Isolated Sandbox",
		kind: "sandbox",
		detail: "Ephemeral container or VM execution slot with bounded filesystem access.",
		status: "pluggable",
	},
];

function formatBytes(bytes: number): string {
	if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
	if (bytes >= 1024 * 1024 * 1024) return (bytes / (1024 * 1024 * 1024)).toFixed(1) + " GB";
	if (bytes >= 1024 * 1024) return (bytes / (1024 * 1024)).toFixed(1) + " MB";
	if (bytes >= 1024) return (bytes / 1024).toFixed(1) + " KB";
	return bytes + " B";
}

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.environments.inspector",
		slot: "inspector",
		title: "Environments",
		order: 40,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const wrap = document.createElement("div");
			wrap.style.cssText =
				"display:flex;flex-direction:column;gap:10px;padding:10px;font-size:12.5px;color:var(--text);";

			const header = document.createElement("div");
			header.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;";

			const title = document.createElement("div");
			title.textContent = "Execution Environments";
			title.style.cssText = "font-weight:700;font-size:13px;color:var(--text);";

			const refreshBtn = document.createElement("button");
			refreshBtn.type = "button";
			refreshBtn.textContent = "Refresh";
			refreshBtn.style.cssText =
				"padding:4px 9px;border-radius:7px;font-size:11.5px;font-weight:600;cursor:pointer;" +
				"border:1px solid var(--border);background:var(--bg-elev);color:var(--text);";

			header.append(title, refreshBtn);

			const makeBadge = (text: string, tone: "ok" | "warn" | "muted") => {
				const b = document.createElement("span");
				b.textContent = text;
				const color = tone === "ok" ? "var(--ok)" : tone === "warn" ? "var(--warn)" : "var(--text-muted)";
				const border = tone === "ok" ? "var(--ok)" : tone === "warn" ? "var(--warn)" : "var(--border)";
				b.style.cssText =
					"font-size:10.5px;font-weight:700;padding:1px 7px;border-radius:999px;" +
					"background:var(--bg);border:1px solid " + border + ";color:" + color + ";";
				return b;
			};

			// Local machine card ("This device")
			const localCard = document.createElement("div");
			localCard.style.cssText =
				"padding:10px;background:var(--bg-elev);border:1px solid var(--border);border-radius:10px;" +
				"display:flex;flex-direction:column;gap:7px;";

			const localHead = document.createElement("div");
			localHead.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;";

			const localName = document.createElement("div");
			localName.textContent = "This device (local)";
			localName.style.cssText = "font-weight:600;color:var(--text);";

			const statusBadges = document.createElement("div");
			statusBadges.style.cssText = "display:flex;flex-wrap:wrap;gap:5px;";
			statusBadges.append(makeBadge("default: local", "ok"));

			localHead.append(localName, statusBadges);

			const cwdLabel = document.createElement("div");
			cwdLabel.textContent = "Workspace directory";
			cwdLabel.style.cssText = "font-size:11px;color:var(--text-muted);";

			const cwdValue = document.createElement("code");
			cwdValue.style.cssText =
				"display:block;padding:6px 8px;border-radius:6px;background:var(--bg);" +
				"border:1px solid var(--border);color:var(--accent);font-size:11.5px;" +
				"overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";

			const metaRow = document.createElement("div");
			metaRow.style.cssText =
				"display:flex;flex-wrap:wrap;gap:6px;font-size:11px;color:var(--text-muted);";

			const updateCWD = (cwd?: string) => {
				const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
				const active = cwd || (st && st.cwd ? String(st.cwd) : "") || "(host default)";
				cwdValue.textContent = active;
				cwdValue.title = active;
			};
			updateCWD();

			localCard.append(localHead, cwdLabel, cwdValue, metaRow);

			// Discovered local harnesses card
			const fleetHeading = document.createElement("div");
			fleetHeading.style.cssText =
				"display:flex;align-items:center;justify-content:space-between;gap:8px;margin-top:2px;";
			const fleetTitle = document.createElement("div");
			fleetTitle.textContent = "Local Harnesses";
			fleetTitle.style.cssText =
				"font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:0.04em;color:var(--text-muted);";
			const fleetStats = document.createElement("span");
			fleetStats.textContent = "scanning...";
			fleetStats.style.cssText = "font-size:11px;color:var(--text-muted);";
			fleetHeading.append(fleetTitle, fleetStats);

			const fleetList = document.createElement("div");
			fleetList.style.cssText = "display:flex;flex-direction:column;gap:6px;";

			// Pluggable remote / sandbox slots
			const slotsHeading = document.createElement("div");
			slotsHeading.textContent = "Pluggable Remote & Sandbox Slots";
			slotsHeading.style.cssText =
				"font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:0.04em;" +
				"color:var(--text-muted);margin-top:2px;";

			const slotsList = document.createElement("div");
			slotsList.style.cssText = "display:flex;flex-direction:column;gap:6px;";

			for (const slot of PLUGGABLE_SLOTS) {
				const card = document.createElement("div");
				card.style.cssText =
					"padding:8px 10px;background:var(--bg-elev);border:1px dashed var(--border);border-radius:8px;";

				const row = document.createElement("div");
				row.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;margin-bottom:3px;";

				const nameEl = document.createElement("span");
				nameEl.textContent = slot.name;
				nameEl.style.cssText = "font-weight:600;color:var(--text);";

				const tag = document.createElement("span");
				tag.textContent = slot.kind;
				tag.style.cssText =
					"font-size:10.5px;padding:1px 7px;border-radius:999px;" +
					"background:var(--bg);border:1px solid var(--border);color:var(--text-muted);";

				const desc = document.createElement("div");
				desc.textContent = slot.detail;
				desc.style.cssText = "font-size:11.5px;color:var(--text-muted);line-height:1.4;";

				row.append(nameEl, tag);
				card.append(row, desc);
				slotsList.append(card);
			}

			wrap.append(header, localCard, fleetHeading, fleetList, slotsHeading, slotsList);
			el.append(wrap);

			let disposed = false;

			const fetchJSON = async (path: string) => {
				if (sh && typeof sh.apiFetch === "function") return sh.apiFetch(path);
				const res = await fetch(path, { headers: { Accept: "application/json" } });
				if (!res.ok) throw new Error(path + " HTTP " + res.status);
				return res.json();
			};

			const renderRuntimeMeta = (rt: any) => {
				const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
				const theme = String(st?.theme || document.documentElement.dataset.theme || "pig.dark");
				const platform = String(
					rt?.platform ||
					(typeof navigator !== "undefined" ? navigator.platform : "") ||
					"local",
				);
				statusBadges.innerHTML = "";
				statusBadges.append(
					makeBadge(rt?.chordActive ? "Chord Live" : "Chord Offline", rt?.chordActive ? "ok" : "warn"),
					makeBadge(rt?.durableActive ? "Durable Live" : "Durable Offline", rt?.durableActive ? "ok" : "warn"),
				);
				metaRow.innerHTML = "";
				const items = [
					"Platform: " + platform,
					"Theme: " + theme,
					rt?.durableSessions != null ? "Sessions: " + String(rt.durableSessions) : null,
				].filter(Boolean) as string[];
				for (const text of items) {
					const chip = document.createElement("span");
					chip.textContent = text;
					chip.style.cssText =
						"padding:2px 7px;border-radius:6px;background:var(--bg);border:1px solid var(--border);";
					metaRow.append(chip);
				}
			};

			const renderFleet = (fleet: any) => {
				const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
				const activeId = String(st?.activeHarness || "pig");
				const harnesses: any[] = Array.isArray(fleet?.harnesses) ? fleet.harnesses : [];
				let totalBytes = 0;
				for (const h of harnesses) {
					totalBytes += Number(h?.sizeBytes ?? h?.size ?? h?.diskBytes ?? 0) || 0;
				}
				fleetStats.textContent =
					harnesses.length + " discovered" + (totalBytes > 0 ? " · " + formatBytes(totalBytes) : "");

				fleetList.innerHTML = "";
				if (harnesses.length === 0) {
					const empty = document.createElement("div");
					empty.textContent = "No local harnesses discovered.";
					empty.style.cssText =
						"padding:8px 10px;border-radius:8px;background:var(--bg-elev);" +
						"border:1px solid var(--border);color:var(--text-muted);font-size:11.5px;";
					fleetList.append(empty);
					return;
				}

				for (const h of harnesses) {
					const id = String(h?.id || h?.name || "harness");
					const name = String(h?.name || id);
					const isActive = id === activeId;
					const sizeBytes = Number(h?.sizeBytes ?? h?.size ?? h?.diskBytes ?? 0) || 0;
					const caps: string[] = [];
					if (Array.isArray(h?.capabilities)) {
						for (const c of h.capabilities) caps.push(String(c));
					} else if (Array.isArray(h?.tools)) {
						for (const t of h.tools) {
							caps.push(typeof t === "string" ? t : String(t?.name || ""));
						}
					}
					const cleanCaps = caps.filter(Boolean).slice(0, 4);

					const card = document.createElement("div");
					card.style.cssText =
						"display:flex;align-items:center;justify-content:space-between;gap:8px;" +
						"padding:8px 10px;background:var(--bg-elev);border-radius:8px;" +
						"border:1px solid " + (isActive ? "var(--accent)" : "var(--border)") + ";";

					const info = document.createElement("div");
					info.style.cssText = "min-width:0;flex:1;display:flex;flex-direction:column;gap:2px;";

					const top = document.createElement("div");
					top.style.cssText = "display:flex;align-items:center;gap:6px;";
					const nameEl = document.createElement("span");
					nameEl.textContent = name;
					nameEl.style.cssText = "font-weight:600;color:var(--text);";
					top.append(nameEl);
					if (sizeBytes > 0) {
						const sz = document.createElement("span");
						sz.textContent = formatBytes(sizeBytes);
						sz.style.cssText = "font-size:10.5px;color:var(--text-muted);";
						top.append(sz);
					}

					const sub = document.createElement("div");
					sub.textContent = cleanCaps.length > 0
						? cleanCaps.join(" · ")
						: String(h?.status || (h?.available === false ? "unavailable" : "ready"));
					sub.style.cssText =
						"font-size:11px;color:var(--text-muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";

					info.append(top, sub);

					const switchBtn = document.createElement("button");
					switchBtn.type = "button";
					switchBtn.textContent = isActive ? "Active" : "Switch";
					switchBtn.style.cssText =
						"padding:4px 9px;border-radius:7px;font-size:11px;font-weight:700;cursor:pointer;flex-shrink:0;" +
						(isActive
							? "background:var(--accent);color:var(--on-accent);border:1px solid var(--accent);"
							: "background:var(--bg);color:var(--text);border:1px solid var(--border);");
					switchBtn.onclick = () => {
						if (sh && typeof sh.setHarness === "function") {
							sh.setHarness(id);
						} else if (sh && typeof sh.setState === "function") {
							sh.setState({ activeHarness: id });
						}
						if (sh && typeof sh.setRoute === "function") {
							sh.setRoute("coding");
						} else if (sh && typeof sh.setState === "function") {
							sh.setState({ activeRoute: "coding" });
						}
					};

					card.append(info, switchBtn);
					fleetList.append(card);
				}
			};

			let lastRuntime: any = null;
			let lastFleet: any = null;

			const syncAll = async () => {
				refreshBtn.disabled = true;
				try {
					const [rt, fleet] = await Promise.all([
						fetchJSON("/api/runtime").catch(() => null),
						fetchJSON("/api/fleet").catch(() => null),
					]);
					if (disposed) return;
					if (rt) {
						lastRuntime = rt;
						if (rt.workspaceDir && (!sh?.getState?.()?.cwd)) {
							updateCWD(String(rt.workspaceDir));
						}
						renderRuntimeMeta(rt);
					}
					if (fleet) {
						lastFleet = fleet;
						renderFleet(fleet);
					}
				} finally {
					if (!disposed) refreshBtn.disabled = false;
				}
			};

			refreshBtn.onclick = () => {
				void syncAll();
			};

			let unsub: (() => void) | null = null;
			if (sh && typeof sh.subscribe === "function") {
				unsub = sh.subscribe((st) => {
					if (disposed) return;
					updateCWD(st?.cwd);
					if (lastRuntime) renderRuntimeMeta(lastRuntime);
					if (lastFleet) renderFleet(lastFleet);
				});
			}

			void syncAll();

			return () => {
				disposed = true;
				if (unsub) unsub();
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 2. @pig-roam/providers (upstream apps/p4/plugins/providers)
// ---------------------------------------------------------------------------

const p4ProvidersServerTS = `import { constant, defineFacet, local, num, str } from "@pig-roam/app/v1";

export const ProvidersCatalog = local("pig-roam.providers.catalog", {
	version: 1,
	params: {},
	members: {
		defaultProvider: str(),
		count: num(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(ProvidersCatalog, () => ({
		defaultProvider: constant("pig"),
		count: constant(6),
		status: constant("ready"),
	}));
});
`

const p4ProvidersWebTS = `import {
	defineFacet,
	getShell,
	registerInterfaceHeading,
	registerTranslations,
	registerView,
	rewriteProviderAuthError,
	t,
} from "@pig-roam/app/v1/web";

registerInterfaceHeading("p4.environments.model-provider", "Model providers");
registerTranslations({
	namespace: "p4.providers",
	locale: "en",
	messages: {
		"providers.heading": "Model providers",
		"providers.model": "Model",
		"providers.chooseModel": "Choose a model",
		"providers.loadingModels": "Loading models",
		"providers.noneFound": "No models found.",
		"providers.notAvailable": "Not available here",
		"providers.noProviders": "No models here: a model provider in this workspace or above gives them",
		"providers.noModels": "No models for this account.",
		"providers.noModel": "No model",
		"providers.thinking": "Thinking",
		"providers.provider": "Provider",
		"providers.status": "Status",
		"providers.signedIn": "Signed in",
		"providers.signInAgain": "Sign in again",
		"providers.signingIn": "Signing in…",
		"providers.noSignIn": "This provider has no sign-in here.",
		"providers.tryAgain": "Try again",
		"providers.cancel": "Cancel",
		"providers.submit": "Save",
		"providers.showSecret": "Show",
		"providers.hideSecret": "Hide",
	},
});

interface RoleSlot {
	role: string;
	provider: string;
	model: string;
	thinking: string;
}

const THINKING_LEVELS = ["off", "minimal", "low", "medium", "high", "xhigh"];
const ROLE_NAMES = ["coding", "planning", "review", "fast"];
const PROVIDER_OPTIONS = ["pig", "anthropic", "openai", "google", "github-copilot", "openrouter"];

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.providers.inspector",
		slot: "inspector",
		title: "Providers",
		order: 50,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const apiJSON = async (path: string, opts?: RequestInit) => {
				if (sh && typeof sh.apiFetch === "function") return sh.apiFetch(path, opts);
				const res = await fetch(path, {
					...opts,
					headers: {
						Accept: "application/json",
						...(opts?.body ? { "Content-Type": "application/json" } : {}),
						...(opts?.headers || {}),
					},
				});
				const text = await res.text();
				let data: any = null;
				try { data = text ? JSON.parse(text) : null; } catch { data = text; }
				if (!res.ok) throw new Error((data && data.error) || ("HTTP " + res.status));
				return data;
			};

			const wrap = document.createElement("div");
			wrap.style.cssText =
				"display:flex;flex-direction:column;gap:10px;padding:10px;font-size:12px;color:var(--text);";

			const header = document.createElement("div");
			header.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;";

			const title = document.createElement("div");
			title.textContent = "Providers & Routing";
			title.style.cssText = "font-weight:700;font-size:13px;color:var(--text);";

			const modelsBadge = document.createElement("span");
			modelsBadge.textContent = "loading...";
			modelsBadge.style.cssText =
				"font-size:10.5px;font-weight:700;padding:2px 8px;border-radius:999px;" +
				"background:var(--bg-elev);border:1px solid var(--border);color:var(--accent);white-space:nowrap;";

			header.append(title, modelsBadge);

			const inputStyle =
				"width:100%;box-sizing:border-box;padding:6px 8px;border-radius:7px;font-size:11.5px;" +
				"background:var(--bg);color:var(--text);border:1px solid var(--border);outline:none;";

			const makeField = (labelText: string, control: HTMLElement) => {
				const box = document.createElement("label");
				box.style.cssText = "display:flex;flex-direction:column;gap:4px;";
				const lbl = document.createElement("span");
				lbl.textContent = labelText;
				lbl.style.cssText = "font-size:11px;font-weight:600;color:var(--text-muted);";
				box.append(lbl, control);
				return box;
			};

			const defaultsCard = document.createElement("div");
			defaultsCard.style.cssText =
				"display:flex;flex-direction:column;gap:8px;padding:10px;border-radius:9px;" +
				"background:var(--bg-panel);border:1px solid var(--border);";

			const defaultsHead = document.createElement("div");
			defaultsHead.textContent = "Default Configuration";
			defaultsHead.style.cssText = "font-weight:600;font-size:12px;color:var(--text);";

			const modelListId = "pig-roam-providers-models-list";
			const modelDataList = document.createElement("datalist");
			modelDataList.id = modelListId;

			const defaultModelInput = document.createElement("input");
			defaultModelInput.type = "text";
			defaultModelInput.setAttribute("list", modelListId);
			defaultModelInput.placeholder = "e.g. claude-sonnet-4-5 or gpt-5";
			defaultModelInput.style.cssText = inputStyle;

			const defaultThinkingSelect = document.createElement("select");
			defaultThinkingSelect.style.cssText = inputStyle;
			for (const lvl of THINKING_LEVELS) {
				const opt = document.createElement("option");
				opt.value = lvl;
				opt.textContent = lvl;
				defaultThinkingSelect.append(opt);
			}

			const defaultBackendSelect = document.createElement("select");
			defaultBackendSelect.style.cssText = inputStyle;
			const fallbackHarnessOpt = document.createElement("option");
			fallbackHarnessOpt.value = "pig";
			fallbackHarnessOpt.textContent = "pig (PiG Local Harness)";
			defaultBackendSelect.append(fallbackHarnessOpt);

			defaultsCard.append(
				defaultsHead,
				modelDataList,
				makeField("Default Model", defaultModelInput),
				makeField("Default Thinking Level", defaultThinkingSelect),
				makeField("Default Backend", defaultBackendSelect),
			);

			const rolesCard = document.createElement("div");
			rolesCard.style.cssText =
				"display:flex;flex-direction:column;gap:8px;padding:10px;border-radius:9px;" +
				"background:var(--bg-panel);border:1px solid var(--border);";

			const rolesHead = document.createElement("div");
			rolesHead.textContent = "Role Slots";
			rolesHead.style.cssText = "font-weight:600;font-size:12px;color:var(--text);";

			const rolesList = document.createElement("div");
			rolesList.style.cssText = "display:flex;flex-direction:column;gap:8px;";
			rolesCard.append(rolesHead, rolesList);

			type SlotControls = {
				role: string;
				providerEl: HTMLSelectElement;
				modelEl: HTMLInputElement;
				thinkingEl: HTMLSelectElement;
			};
			const slotControls: SlotControls[] = [];

			for (const role of ROLE_NAMES) {
				const rowCard = document.createElement("div");
				rowCard.style.cssText =
					"display:flex;flex-direction:column;gap:6px;padding:8px;border-radius:8px;" +
					"background:var(--bg-elev);border:1px solid var(--border);";

				const roleLabel = document.createElement("div");
				roleLabel.textContent = role;
				roleLabel.style.cssText =
					"font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:0.04em;color:var(--accent);";

				const grid = document.createElement("div");
				grid.style.cssText = "display:grid;grid-template-columns:1fr 1fr;gap:6px;";

				const providerEl = document.createElement("select");
				providerEl.style.cssText = inputStyle;
				for (const prov of PROVIDER_OPTIONS) {
					const opt = document.createElement("option");
					opt.value = prov;
					opt.textContent = prov;
					providerEl.append(opt);
				}

				const thinkingEl = document.createElement("select");
				thinkingEl.style.cssText = inputStyle;
				for (const lvl of THINKING_LEVELS) {
					const opt = document.createElement("option");
					opt.value = lvl;
					opt.textContent = lvl;
					thinkingEl.append(opt);
				}

				grid.append(makeField("Provider", providerEl), makeField("Thinking", thinkingEl));

				const modelEl = document.createElement("input");
				modelEl.type = "text";
				modelEl.setAttribute("list", modelListId);
				modelEl.placeholder = "Model override (optional)";
				modelEl.style.cssText = inputStyle;

				rowCard.append(roleLabel, grid, makeField("Model", modelEl));
				rolesList.append(rowCard);
				slotControls.push({ role, providerEl, modelEl, thinkingEl });
			}

			const saveBar = document.createElement("div");
			saveBar.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;";

			const saveBtn = document.createElement("button");
			saveBtn.type = "button";
			saveBtn.textContent = "Save Provider Config";
			saveBtn.style.cssText =
				"padding:7px 12px;border-radius:8px;border:0;cursor:pointer;font-size:12px;font-weight:600;" +
				"background:var(--accent);color:var(--on-accent);";

			const saveStatus = document.createElement("div");
			saveStatus.style.cssText = "font-size:11.5px;color:var(--text-muted);text-align:right;";
			saveStatus.textContent = "Ready";

			saveBar.append(saveBtn, saveStatus);

			const fleetHeading = document.createElement("div");
			fleetHeading.textContent = "Active Harness Backends (/api/fleet)";
			fleetHeading.style.cssText =
				"font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:0.04em;" +
				"color:var(--text-muted);margin-top:2px;";

			const fleetList = document.createElement("div");
			fleetList.textContent = "Loading harness fleet...";
			fleetList.style.cssText = "display:flex;flex-direction:column;gap:6px;color:var(--text-muted);";

			// Multi-step SignInForm guidance & API-key flow card (apps/p4/plugins/auth/sign-in-form.tsx, providers/sign-in-make.tsx).
			const SIGNIN_PROVIDERS: ReadonlyArray<{ id: string; label: string; envVar: string; cliHint: string }> = [
				{ id: "anthropic", label: "Anthropic", envVar: "ANTHROPIC_API_KEY", cliHint: "claude login or export ANTHROPIC_API_KEY" },
				{ id: "openai", label: "OpenAI", envVar: "OPENAI_API_KEY", cliHint: "codex login or export OPENAI_API_KEY" },
				{ id: "gemini", label: "Google Gemini", envVar: "GEMINI_API_KEY", cliHint: "gemini auth or export GEMINI_API_KEY" },
				{ id: "openrouter", label: "OpenRouter", envVar: "OPENROUTER_API_KEY", cliHint: "export OPENROUTER_API_KEY" },
				{ id: "deepseek", label: "DeepSeek", envVar: "DEEPSEEK_API_KEY", cliHint: "export DEEPSEEK_API_KEY" },
				{ id: "xai", label: "xAI", envVar: "XAI_API_KEY", cliHint: "export XAI_API_KEY" },
				{ id: "groq", label: "Groq", envVar: "GROQ_API_KEY", cliHint: "export GROQ_API_KEY" },
				{ id: "mistral", label: "Mistral", envVar: "MISTRAL_API_KEY", cliHint: "export MISTRAL_API_KEY" },
			];
			const signInCard = document.createElement("div");
			signInCard.className = "pg-signin-card";
			signInCard.dataset.providersSignIn = SIGNIN_PROVIDERS[0].id;
			const signInHead = document.createElement("div");
			signInHead.className = "pg-ops-head";
			const signInTitle = document.createElement("span");
			signInTitle.className = "pg-ops-title";
			signInTitle.textContent = "Provider Sign-In";
			const signInStateBadge = document.createElement("span");
			signInStateBadge.className = "pg-ops-badge";
			signInStateBadge.textContent = "Ready";
			signInHead.append(signInTitle, signInStateBadge);

			const signInProvSel = document.createElement("select");
			signInProvSel.className = "pg-ops-input";
			signInProvSel.dataset.providersSignInProvider = "";
			for (const sp of SIGNIN_PROVIDERS) {
				const opt = document.createElement("option");
				opt.value = sp.id;
				opt.textContent = sp.label + " (" + sp.envVar + ")";
				signInProvSel.append(opt);
			}

			const methodTabs = document.createElement("div");
			methodTabs.className = "pg-signin-methods";
			let signInMethod: "api_key" | "cli_oauth" = "api_key";
			let signInAttemptState: "idle" | "working" | "done" | "ended" = "idle";
			let signInMessage = "";
			const apiKeyMethodBtn = document.createElement("button");
			apiKeyMethodBtn.type = "button";
			apiKeyMethodBtn.dataset.providersMethodItem = "api_key";
			apiKeyMethodBtn.textContent = "API Key (Vault)";
			const cliMethodBtn = document.createElement("button");
			cliMethodBtn.type = "button";
			cliMethodBtn.dataset.providersMethodItem = "cli_oauth";
			cliMethodBtn.textContent = "CLI / OAuth Guidance";
			methodTabs.append(apiKeyMethodBtn, cliMethodBtn);

			const signInSteps = document.createElement("div");
			signInSteps.className = "pg-signin-steps";
			const signInStatus = document.createElement("div");
			signInStatus.className = "pg-signin-status";
			const signInKeyInput = document.createElement("input");
			signInKeyInput.type = "password";
			signInKeyInput.className = "pg-ops-input";
			signInKeyInput.autocomplete = "new-password";
			signInKeyInput.dataset.providersSecretInput = "";

			const renderSignInForm = () => {
				const chosen = SIGNIN_PROVIDERS.find((p) => p.id === signInProvSel.value) || SIGNIN_PROVIDERS[0];
				signInCard.dataset.providersSignIn = chosen.id;
				apiKeyMethodBtn.className = "pg-signin-method-btn" + (signInMethod === "api_key" ? " pg-signin-method-active" : "");
				cliMethodBtn.className = "pg-signin-method-btn" + (signInMethod === "cli_oauth" ? " pg-signin-method-active" : "");
				signInSteps.innerHTML = "";

				const addStep = (num: number, content: HTMLElement | string) => {
					const row = document.createElement("div");
					row.className = "pg-signin-step";
					const n = document.createElement("span");
					n.className = "pg-signin-step-num";
					n.textContent = String(num);
					const body = document.createElement("div");
					body.className = "pg-ops-row-main";
					if (typeof content === "string") body.textContent = content;
					else body.append(content);
					row.append(n, body);
					signInSteps.append(row);
				};

				if (signInMethod === "api_key") {
					addStep(1, "Obtain an API key from " + chosen.label + " and store it encrypted in the AES-256-GCM vault under " + chosen.envVar + ".");
					const promptBox = document.createElement("div");
					promptBox.className = "pg-ops-list";
					const promptLbl = document.createElement("span");
					promptLbl.textContent = "Enter " + chosen.label + " API Key";
					const inputRow = document.createElement("div");
					inputRow.className = "pg-signin-input-row";
					signInKeyInput.placeholder = "Paste " + chosen.envVar + " secret";
					const showToggle = document.createElement("button");
					showToggle.type = "button";
					showToggle.className = "pg-ops-btn";
					showToggle.dataset.providersSecretToggle = "";
					showToggle.textContent = signInKeyInput.type === "password" ? "Show" : "Hide";
					showToggle.onclick = () => {
						signInKeyInput.type = signInKeyInput.type === "password" ? "text" : "password";
						showToggle.textContent = signInKeyInput.type === "password" ? "Show" : "Hide";
					};
					inputRow.append(signInKeyInput, showToggle);
					const submitKeyBtn = document.createElement("button");
					submitKeyBtn.type = "button";
					submitKeyBtn.className = "pg-ops-btn-primary";
					submitKeyBtn.dataset.providersSignInSubmit = "";
					submitKeyBtn.textContent = signInAttemptState === "working" ? "Signing in…" : "Save & Connect";
					submitKeyBtn.disabled = signInAttemptState === "working";
					submitKeyBtn.onclick = async () => {
						const val = signInKeyInput.value.trim();
						if (!val) {
							signInAttemptState = "ended";
							signInMessage = "API key is required.";
							renderSignInForm();
							return;
						}
						signInAttemptState = "working";
						signInMessage = "Signing in…";
						renderSignInForm();
						try {
							await apiJSON("/api/secrets", {
								method: "POST",
								body: JSON.stringify({ key: chosen.envVar, value: val }),
							});
							if (disposed) return;
							signInKeyInput.value = "";
							signInAttemptState = "done";
							signInMessage = "Signed in · Stored " + chosen.envVar + " in encrypted vault.";
							renderSignInForm();
							void loadAll();
						} catch (err) {
							if (disposed) return;
							const rw = rewriteProviderAuthError(chosen.label, String(err));
							signInAttemptState = "ended";
							signInMessage = rw.category !== "unknown" ? (rw.message + " " + rw.action) : String(err);
							renderSignInForm();
						}
					};
					promptBox.append(promptLbl, inputRow, submitKeyBtn);
					addStep(2, promptBox);
				} else {
					addStep(1, "Authenticate via local CLI or shell environment: " + chosen.cliHint);
					const checkBox = document.createElement("div");
					checkBox.className = "pg-ops-row-actions";
					const recheckBtn = document.createElement("button");
					recheckBtn.type = "button";
					recheckBtn.className = "pg-ops-btn-primary";
					recheckBtn.textContent = "Re-check Environment & Models";
					recheckBtn.onclick = async () => {
						signInAttemptState = "working";
						signInMessage = "Checking detected provider environment…";
						renderSignInForm();
						await loadAll();
						if (!disposed) {
							signInAttemptState = "done";
							signInMessage = "Environment check refreshed for " + chosen.label + ".";
							renderSignInForm();
						}
					};
					checkBox.append(recheckBtn);
					addStep(2, checkBox);
				}

				signInStateBadge.className = "pg-ops-badge " + (
					signInAttemptState === "done"
						? "pg-ops-badge-ok"
						: signInAttemptState === "ended"
							? "pg-ops-badge-err"
							: signInAttemptState === "working"
								? "pg-ops-badge-warn"
								: ""
				);
				signInStateBadge.textContent =
					signInAttemptState === "done"
						? "Signed in"
						: signInAttemptState === "working"
							? "Signing in…"
							: signInAttemptState === "ended"
								? "Action needed"
								: "Ready";
				signInStatus.innerHTML = "";
				if (signInMessage) {
					const msgSpan = document.createElement("span");
					msgSpan.textContent = signInMessage;
					signInStatus.append(msgSpan);
					if (signInAttemptState === "ended") {
						const retryBtn = document.createElement("button");
						retryBtn.type = "button";
						retryBtn.className = "pg-ops-btn";
						retryBtn.textContent = "Try again";
						retryBtn.onclick = () => {
							signInAttemptState = "idle";
							signInMessage = "";
							renderSignInForm();
						};
						signInStatus.append(" ", retryBtn);
					}
				}
			};

			apiKeyMethodBtn.onclick = () => {
				signInMethod = "api_key";
				signInAttemptState = "idle";
				signInMessage = "";
				renderSignInForm();
			};
			cliMethodBtn.onclick = () => {
				signInMethod = "cli_oauth";
				signInAttemptState = "idle";
				signInMessage = "";
				renderSignInForm();
			};
			signInProvSel.onchange = () => {
				signInAttemptState = "idle";
				signInMessage = "";
				renderSignInForm();
			};
			signInCard.append(signInHead, signInProvSel, methodTabs, signInSteps, signInStatus);
			renderSignInForm();

			// Detected environment keys card (login-import / shell-env; booleans only, never secret values).
			const detectedCard = document.createElement("div");
			detectedCard.className = "pg-detected-card";
			detectedCard.dataset.providersDetected = "";
			const detectedHead = document.createElement("div");
			detectedHead.textContent = t("detectedEnvTitle");
			detectedHead.className = "pg-things-make-title";
			const detectedList = document.createElement("div");
			detectedList.className = "pg-detected-card";
			detectedList.textContent = t("loading");
			detectedCard.append(detectedHead, detectedList);

			wrap.append(header, signInCard, defaultsCard, rolesCard, saveBar, detectedCard, fleetHeading, fleetList);
			el.append(wrap);

			let disposed = false;

			const setStatus = (msg: string, tone: "ok" | "warn" | "err" | "muted" = "muted") => {
				if (disposed) return;
				saveStatus.textContent = msg;
				saveStatus.style.color =
					tone === "ok"
						? "var(--ok)"
						: tone === "warn"
							? "var(--warn)"
							: tone === "err"
								? "var(--err)"
								: "var(--text-muted)";
			};

			const ensureSelectOption = (sel: HTMLSelectElement, val: string, label?: string) => {
				if (!val) return;
				for (let i = 0; i < sel.options.length; i++) {
					if (sel.options[i].value === val) return;
				}
				const opt = document.createElement("option");
				opt.value = val;
				opt.textContent = label || val;
				sel.append(opt);
			};

			const applyProvidersConfig = (cfg: any, modelsCount?: number) => {
				if (!cfg || disposed) return;
				if (typeof cfg.defaultModel === "string") defaultModelInput.value = cfg.defaultModel;
				if (typeof cfg.defaultThinking === "string" && cfg.defaultThinking) {
					ensureSelectOption(defaultThinkingSelect, cfg.defaultThinking);
					defaultThinkingSelect.value = cfg.defaultThinking;
				}
				if (typeof cfg.defaultHarness === "string" && cfg.defaultHarness) {
					ensureSelectOption(defaultBackendSelect, cfg.defaultHarness);
					defaultBackendSelect.value = cfg.defaultHarness;
				}
				const slots: RoleSlot[] = Array.isArray(cfg.slots) ? cfg.slots : [];
				const byRole = new Map<string, RoleSlot>();
				for (const s of slots) {
					if (s && s.role) byRole.set(String(s.role), s);
				}
				for (const ctrl of slotControls) {
					const s = byRole.get(ctrl.role);
					if (!s) continue;
					if (s.provider) {
						ensureSelectOption(ctrl.providerEl, s.provider);
						ctrl.providerEl.value = s.provider;
					}
					if (typeof s.model === "string") ctrl.modelEl.value = s.model;
					if (s.thinking) {
						ensureSelectOption(ctrl.thinkingEl, s.thinking);
						ctrl.thinkingEl.value = s.thinking;
					}
				}
				const count = Number(cfg.availableModelsCount ?? modelsCount ?? 0);
				modelsBadge.textContent = count + " model" + (count === 1 ? "" : "s");
			};

			const loadAll = async () => {
				setStatus("Loading providers...", "muted");
				const [provRes, modelsRes, fleetRes, detectedRes] = await Promise.allSettled([
					apiJSON("/api/providers"),
					apiJSON("/api/models"),
					apiJSON("/api/fleet"),
					apiJSON("/api/providers/detected"),
				]);
				if (disposed) return;

				detectedList.innerHTML = "";
				if (detectedRes.status === "fulfilled" && Array.isArray(detectedRes.value?.providers)) {
					for (const item of detectedRes.value.providers) {
						const row = document.createElement("div");
						row.className = "pg-detected-row";
						row.dataset.detectedProvider = String(item.provider || "");
						row.dataset.detectedEnv = String(item.envVar || "");
						row.dataset.configured = item.configured ? "true" : "false";
						const left = document.createElement("div");
						const nameSpan = document.createElement("strong");
						nameSpan.textContent = String(item.provider || "") + " ";
						const envSpan = document.createElement("span");
						envSpan.className = "pg-detected-env";
						envSpan.textContent = String(item.envVar || "");
						left.append(nameSpan, envSpan);
						const rightActs = document.createElement("div");
						rightActs.className = "pg-ops-row-actions";
						const badge = document.createElement("span");
						badge.className = "pg-detected-badge " + (item.configured ? "pg-detected-badge-on" : "pg-detected-badge-off");
						badge.textContent = item.configured ? t("configured") : t("notConfigured");
						const cfgBtn = document.createElement("button");
						cfgBtn.type = "button";
						cfgBtn.className = "pg-ops-btn";
						cfgBtn.textContent = item.configured ? "Sign in again" : "Sign in";
						cfgBtn.onclick = () => {
							signInProvSel.value = String(item.provider || "anthropic");
							signInMethod = "api_key";
							signInAttemptState = "idle";
							signInMessage = "";
							renderSignInForm();
							signInKeyInput.focus();
						};
						rightActs.append(badge, cfgBtn);
						row.append(left, rightActs);
						detectedList.append(row);
					}
				} else {
					const note = document.createElement("div");
					note.className = "pg-detected-env";
					note.textContent = "Environment detection unavailable.";
					detectedList.append(note);
				}

				let discoveredCount = 0;
				if (modelsRes.status === "fulfilled" && modelsRes.value) {
					const models = Array.isArray(modelsRes.value.models) ? modelsRes.value.models : [];
					discoveredCount = Number(modelsRes.value.count ?? models.length);
					modelDataList.innerHTML = "";
					for (const m of models) {
						const id = String(m?.id || m?.name || "").trim();
						if (!id) continue;
						const opt = document.createElement("option");
						opt.value = id;
						if (m?.provider) opt.label = id + " (" + String(m.provider) + ")";
						modelDataList.append(opt);
					}
					if (!defaultModelInput.value && modelsRes.value.defaultModel) {
						defaultModelInput.value = String(modelsRes.value.defaultModel);
					}
				}

				if (fleetRes.status === "fulfilled" && fleetRes.value) {
					fleetList.innerHTML = "";
					const activeId = sh && typeof sh.getState === "function" ? sh.getState()?.activeHarness : "";
					const harnesses = Array.isArray(fleetRes.value.harnesses) ? fleetRes.value.harnesses : [];
					if (harnesses.length > 0) {
						defaultBackendSelect.innerHTML = "";
						for (const h of harnesses) {
							const id = String(h?.id || "").trim();
							if (!id) continue;
							ensureSelectOption(defaultBackendSelect, id, (h.name || id) + " (" + id + ")");
						}
					}
					if (harnesses.length === 0) {
						fleetList.textContent = "No harness binaries reported by /api/fleet.";
					} else {
						for (const h of harnesses) {
							const isActive = Boolean(activeId && h.id === activeId);
							const row = document.createElement("div");
							row.style.cssText =
								"padding:8px 10px;background:var(--bg-elev);border-radius:8px;" +
								"border:1px solid " + (isActive ? "var(--accent)" : "var(--border)") + ";";

							const top = document.createElement("div");
							top.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;";

							const hName = document.createElement("span");
							hName.textContent = (h.name || h.id) + " (" + h.id + ")";
							hName.style.cssText = "font-weight:600;color:var(--text);";

							const hStatus = document.createElement("span");
							hStatus.textContent = isActive ? "active" : "available";
							hStatus.style.cssText =
								"font-size:10.5px;font-weight:700;padding:1px 7px;border-radius:999px;" +
								"background:var(--bg);border:1px solid " + (isActive ? "var(--ok)" : "var(--border)") + ";" +
								"color:" + (isActive ? "var(--ok)" : "var(--text-muted)") + ";";

							const desc = document.createElement("div");
							desc.textContent = h.description || h.binaryPath || "Local harness backend";
							desc.style.cssText = "font-size:11px;color:var(--text-muted);margin-top:2px;";

							top.append(hName, hStatus);
							row.append(top, desc);
							fleetList.append(row);
						}
					}
				} else {
					fleetList.textContent = "Unable to query /api/fleet.";
					fleetList.style.color = "var(--err)";
				}

				if (provRes.status === "fulfilled" && provRes.value) {
					applyProvidersConfig(provRes.value, discoveredCount);
					setStatus("Loaded", "muted");
				} else {
					modelsBadge.textContent = discoveredCount + " model" + (discoveredCount === 1 ? "" : "s");
					setStatus("Using local defaults (/api/providers unavailable)", "warn");
				}
			};

			saveBtn.onclick = async () => {
				saveBtn.disabled = true;
				setStatus("Saving...", "warn");
				try {
					const slots: RoleSlot[] = slotControls.map((ctrl) => ({
						role: ctrl.role,
						provider: ctrl.providerEl.value,
						model: ctrl.modelEl.value.trim(),
						thinking: ctrl.thinkingEl.value,
					}));
					const payload = {
						defaultModel: defaultModelInput.value.trim(),
						defaultThinking: defaultThinkingSelect.value,
						defaultHarness: defaultBackendSelect.value,
						slots,
					};
					const updated = await apiJSON("/api/providers", {
						method: "PUT",
						body: JSON.stringify(payload),
					});
					if (disposed) return;
					applyProvidersConfig(updated);
					setStatus("Saved at " + new Date().toLocaleTimeString(), "ok");
				} catch (err) {
					const rw = rewriteProviderAuthError("provider", String(err));
					setStatus(rw.category !== "unknown" ? (rw.message + " " + rw.action) : ("Save failed: " + String(err)), "err");
				} finally {
					if (!disposed) saveBtn.disabled = false;
				}
			};

			void loadAll();

			return () => {
				disposed = true;
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 3. @pig-roam/secrets (upstream apps/p4/plugins/secrets)
// ---------------------------------------------------------------------------

const p4SecretsServerTS = `import { constant, defineFacet, local, bool, str } from "@pig-roam/app/v1";

export const SecretsVault = local("pig-roam.secrets.vault", {
	version: 1,
	params: {},
	members: {
		backend: str(),
		locked: bool(),
		redacted: bool(),
	},
});

export default defineFacet((host) => {
	host.serve(SecretsVault, () => ({
		backend: constant("local-env"),
		locked: constant(false),
		redacted: constant(true),
	}));
});
`

const p4SecretsWebTS = `import { defineFacet, registerTranslations, registerView, rewriteProviderAuthError, getShell } from "@pig-roam/app/v1/web";

registerTranslations({
	namespace: "p4.secrets",
	locale: "en",
	messages: {
		"secrets.itemMissing": "The saved value is no longer available.",
		"secrets.keyMissing": "The saved value can no longer be unlocked.",
		"secrets.accessDenied": "You do not have access to this saved value.",
		"secrets.vaultFailed": "The saved value could not be accessed. Try again.",
		"secrets.changed": "The saved value changed. Try again.",
	},
});

interface SecretEntry {
	key: string;
	maskedValue: string;
	updatedAt?: string;
	source?: string;
}

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.secrets.inspector",
		slot: "inspector",
		title: "Secrets",
		order: 60,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const apiJSON = async (path: string, opts?: RequestInit) => {
				if (sh && typeof sh.apiFetch === "function") return sh.apiFetch(path, opts);
				const res = await fetch(path, {
					...opts,
					headers: {
						Accept: "application/json",
						...(opts?.body ? { "Content-Type": "application/json" } : {}),
						...(opts?.headers || {}),
					},
				});
				const text = await res.text();
				let data: any = null;
				try { data = text ? JSON.parse(text) : null; } catch { data = text; }
				if (!res.ok) throw new Error((data && data.error) || ("HTTP " + res.status));
				return data;
			};

			const wrap = document.createElement("div");
			wrap.style.cssText =
				"display:flex;flex-direction:column;gap:10px;padding:10px;font-size:12px;color:var(--text);";

			const header = document.createElement("div");
			header.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;";

			const title = document.createElement("div");
			title.textContent = "Secrets Vault";
			title.style.cssText = "font-weight:700;font-size:13px;color:var(--text);";

			const vaultBadge = document.createElement("span");
			vaultBadge.textContent = "AES-256-GCM vault";
			vaultBadge.style.cssText =
				"font-size:10.5px;font-weight:700;padding:2px 8px;border-radius:999px;" +
				"background:var(--bg-elev);border:1px solid var(--ok);color:var(--ok);white-space:nowrap;";

			header.append(title, vaultBadge);

			const notice = document.createElement("div");
			notice.textContent =
				"Redacted custody active: secrets are encrypted with AES-256-GCM at rest and raw values are never returned to the browser.";
			notice.style.cssText =
				"padding:8px 10px;background:var(--bg-elev);border:1px solid var(--border);border-radius:8px;" +
				"font-size:11.5px;color:var(--text-muted);line-height:1.4;";

			// Add / Update Secret form
			const form = document.createElement("form");
			form.style.cssText =
				"display:flex;flex-direction:column;gap:8px;padding:10px;border-radius:9px;" +
				"background:var(--bg-panel);border:1px solid var(--border);";

			const formHead = document.createElement("div");
			formHead.textContent = "Add / Update Secret";
			formHead.style.cssText = "font-weight:600;font-size:12px;color:var(--text);";

			const inputStyle =
				"width:100%;box-sizing:border-box;padding:6px 8px;border-radius:7px;font-size:11.5px;" +
				"background:var(--bg);color:var(--text);border:1px solid var(--border);outline:none;";

			const keyInput = document.createElement("input");
			keyInput.type = "text";
			keyInput.placeholder = "Key name (e.g. ANTHROPIC_API_KEY)";
			keyInput.autocomplete = "off";
			keyInput.spellcheck = false;
			keyInput.style.cssText = inputStyle + "font-family:var(--mono,monospace);";

			const valueInput = document.createElement("input");
			valueInput.type = "password";
			valueInput.placeholder = "Secret value";
			valueInput.autocomplete = "new-password";
			valueInput.style.cssText = inputStyle;

			const formActions = document.createElement("div");
			formActions.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;";

			const saveBtn = document.createElement("button");
			saveBtn.type = "submit";
			saveBtn.textContent = "Save Secret";
			saveBtn.style.cssText =
				"padding:6px 12px;border-radius:7px;border:0;cursor:pointer;font-size:12px;font-weight:600;" +
				"background:var(--accent);color:var(--on-accent);";

			const statusEl = document.createElement("div");
			statusEl.style.cssText = "font-size:11.5px;color:var(--text-muted);text-align:right;";

			formActions.append(saveBtn, statusEl);
			form.append(formHead, keyInput, valueInput, formActions);

			const listHead = document.createElement("div");
			listHead.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;";

			const listTitle = document.createElement("span");
			listTitle.textContent = "Stored & Environment Keys";
			listTitle.style.cssText =
				"font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:0.04em;color:var(--text-muted);";

			const countEl = document.createElement("span");
			countEl.textContent = "0 keys";
			countEl.style.cssText = "font-size:11px;color:var(--text-muted);";
			listHead.append(listTitle, countEl);

			const list = document.createElement("div");
			list.style.cssText = "display:flex;flex-direction:column;gap:6px;";
			list.textContent = "Loading secrets...";

			wrap.append(header, notice, form, listHead, list);
			el.append(wrap);

			let disposed = false;

			const setStatus = (msg: string, tone: "ok" | "warn" | "err" | "muted" = "muted") => {
				if (disposed) return;
				statusEl.textContent = msg;
				statusEl.style.color =
					tone === "ok"
						? "var(--ok)"
						: tone === "warn"
							? "var(--warn)"
							: tone === "err"
								? "var(--err)"
								: "var(--text-muted)";
			};

			const renderSecrets = (entries: SecretEntry[], backend: string, count: number) => {
				if (disposed) return;
				vaultBadge.textContent = backend === "aes-256-gcm" ? "AES-256-GCM vault" : String(backend || "AES-256-GCM vault");
				countEl.textContent = count + " key" + (count === 1 ? "" : "s");
				list.innerHTML = "";

				if (entries.length === 0) {
					const empty = document.createElement("div");
					empty.textContent = "No secrets configured yet. Add a key above to store it encrypted in the vault.";
					empty.style.cssText =
						"padding:8px 10px;border-radius:8px;background:var(--bg-elev);border:1px solid var(--border);" +
						"font-size:11.5px;color:var(--text-muted);";
					list.append(empty);
					return;
				}

				for (const item of entries) {
					const card = document.createElement("div");
					card.style.cssText =
						"padding:8px 10px;background:var(--bg-elev);border:1px solid var(--border);border-radius:8px;" +
						"display:flex;align-items:center;justify-content:space-between;gap:8px;";

					const left = document.createElement("div");
					left.style.cssText = "min-width:0;flex:1;";

					const keyEl = document.createElement("div");
					keyEl.textContent = item.key;
					keyEl.style.cssText =
						"font-weight:600;font-size:12px;font-family:var(--mono,monospace);color:var(--text);" +
						"overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";

					const metaParts: string[] = [];
					if (item.source) metaParts.push(item.source);
					if (item.updatedAt) metaParts.push("updated " + item.updatedAt);
					const subEl = document.createElement("div");
					subEl.textContent = metaParts.join(" · ") || "redacted";
					subEl.style.cssText = "font-size:11px;color:var(--text-muted);margin-top:2px;";

					left.append(keyEl, subEl);

					const right = document.createElement("div");
					right.style.cssText = "display:flex;align-items:center;gap:6px;flex-shrink:0;";

					const mask = document.createElement("span");
					mask.textContent = item.maskedValue || "••••••••";
					mask.style.cssText =
						"font-size:10.5px;font-weight:600;padding:2px 7px;border-radius:999px;font-family:var(--mono,monospace);" +
						"background:var(--bg);border:1px solid var(--border);color:var(--warn);white-space:nowrap;";

					right.append(mask);

					const src = String(item.source || "vault").toLowerCase();
					if (src !== "env" && src !== "environment") {
						const delBtn = document.createElement("button");
						delBtn.type = "button";
						delBtn.textContent = "Delete";
						delBtn.style.cssText =
							"padding:2px 8px;border-radius:6px;font-size:11px;font-weight:600;cursor:pointer;" +
							"background:var(--bg);border:1px solid var(--err);color:var(--err);";
						delBtn.onclick = async () => {
							delBtn.disabled = true;
							setStatus("Deleting " + item.key + "...", "warn");
							try {
								await apiJSON("/api/secrets?key=" + encodeURIComponent(item.key), { method: "DELETE" });
								if (disposed) return;
								setStatus("Deleted " + item.key, "ok");
								await loadSecrets();
							} catch (err) {
								const rw = rewriteProviderAuthError(item.key, String(err));
								setStatus(rw.category !== "unknown" ? (rw.message + " " + rw.action) : ("Delete failed: " + String(err)), "err");
								if (!disposed) delBtn.disabled = false;
							}
						};
						right.append(delBtn);
					}

					card.append(left, right);
					list.append(card);
				}
			};

			const loadSecrets = async () => {
				try {
					const data = await apiJSON("/api/secrets");
					if (disposed) return;
					const entries: SecretEntry[] = Array.isArray(data?.secrets) ? data.secrets : [];
					const backend = String(data?.backend || "aes-256-gcm");
					const count = Number(data?.count ?? entries.length);
					renderSecrets(entries, backend, count);
				} catch (err) {
					if (!disposed) {
						list.innerHTML = "";
						const errEl = document.createElement("div");
						errEl.textContent = "Unable to load /api/secrets: " + String(err);
						errEl.style.cssText =
							"padding:8px 10px;border-radius:8px;background:var(--bg-elev);border:1px solid var(--border);color:var(--err);";
						list.append(errEl);
					}
				}
			};

			form.onsubmit = async (ev) => {
				ev.preventDefault();
				const key = keyInput.value.trim();
				const value = valueInput.value;
				if (!key || !value) {
					setStatus("Enter both key and secret value.", "warn");
					return;
				}
				saveBtn.disabled = true;
				setStatus("Encrypting & saving...", "warn");
				try {
					await apiJSON("/api/secrets", {
						method: "POST",
						body: JSON.stringify({ key, value }),
					});
					valueInput.value = "";
					if (disposed) return;
					setStatus("Saved " + key, "ok");
					await loadSecrets();
				} catch (err) {
					const rw = rewriteProviderAuthError(key, String(err));
					setStatus(rw.category !== "unknown" ? (rw.message + " " + rw.action) : ("Save failed: " + String(err)), "err");
				} finally {
					if (!disposed) saveBtn.disabled = false;
				}
			};

			void loadSecrets();

			return () => {
				disposed = true;
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 4. @pig-roam/sign-in (upstream apps/p4/plugins/sign-in)
// ---------------------------------------------------------------------------

const p4SignInServerTS = `import { constant, defineFacet, local, bool, str } from "@pig-roam/app/v1";

export const SignInSession = local("pig-roam.signin.session", {
	version: 1,
	params: {},
	members: {
		principal: str(),
		authMode: str(),
		signedIn: bool(),
	},
});

export default defineFacet((host) => {
	host.serve(SignInSession, () => ({
		principal: constant("owner"),
		authMode: constant("local-owner"),
		signedIn: constant(true),
	}));
});
`

const p4SignInWebTS = `import { defineFacet, registerTranslations, registerView, getShell } from "@pig-roam/app/v1/web";

registerTranslations({
	namespace: "p4.sign-in",
	locale: "en",
	messages: {
		"signInVia.owner": "Owner link",
		"signInVia.invite": "Invite link",
		"signIn.signingIn": "Signing in…",
		"signIn.linkUsed": "This link is used up or expired.",
		"signIn.yourName": "Your name",
		"signIn.join": "Join",
	},
});

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.signin.inspector",
		slot: "inspector",
		title: "Sign-In",
		order: 70,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const apiJSON = async (path: string) => {
				if (sh && typeof sh.apiFetch === "function") return sh.apiFetch(path);
				const res = await fetch(path, { headers: { Accept: "application/json" } });
				const text = await res.text();
				let data: any = null;
				try { data = text ? JSON.parse(text) : null; } catch { data = text; }
				if (!res.ok) throw new Error((data && data.error) || ("HTTP " + res.status));
				return data;
			};

			const wrap = document.createElement("div");
			wrap.style.cssText =
				"display:flex;flex-direction:column;gap:10px;padding:10px;font-size:12px;color:var(--text);";

			const identityCard = document.createElement("div");
			identityCard.style.cssText =
				"padding:10px;background:var(--bg-panel);border:1px solid var(--border);border-radius:10px;" +
				"display:flex;align-items:center;justify-content:space-between;gap:10px;";

			const left = document.createElement("div");
			left.style.cssText = "display:flex;align-items:center;gap:8px;min-width:0;";

			const avatar = document.createElement("span");
			avatar.textContent = "O";
			avatar.style.cssText =
				"width:26px;height:26px;border-radius:999px;display:inline-flex;align-items:center;" +
				"justify-content:center;font-weight:700;font-size:12px;" +
				"background:var(--bg);border:1px solid var(--accent);color:var(--accent);flex-shrink:0;";

			const who = document.createElement("div");
			const principalEl = document.createElement("div");
			principalEl.textContent = "owner";
			principalEl.style.cssText = "font-weight:700;color:var(--text);";
			const modeEl = document.createElement("div");
			modeEl.textContent = "authMode: local-owner";
			modeEl.style.cssText = "font-size:11px;color:var(--text-muted);";
			who.append(principalEl, modeEl);

			left.append(avatar, who);

			const badgesCol = document.createElement("div");
			badgesCol.style.cssText = "display:flex;flex-direction:column;align-items:flex-end;gap:4px;flex-shrink:0;";

			const statusPill = document.createElement("span");
			statusPill.textContent = "Signed in";
			statusPill.style.cssText =
				"font-size:10.5px;font-weight:700;padding:2px 8px;border-radius:999px;" +
				"background:var(--bg);border:1px solid var(--ok);color:var(--ok);white-space:nowrap;";

			const chordPill = document.createElement("span");
			chordPill.textContent = "Chord: checking...";
			chordPill.style.cssText =
				"font-size:10.5px;font-weight:700;padding:2px 8px;border-radius:999px;" +
				"background:var(--bg);border:1px solid var(--border);color:var(--text-muted);white-space:nowrap;";

			badgesCol.append(statusPill, chordPill);
			identityCard.append(left, badgesCol);

			const sessionCard = document.createElement("div");
			sessionCard.style.cssText =
				"padding:9px 10px;background:var(--bg-elev);border:1px solid var(--border);border-radius:8px;" +
				"display:flex;flex-direction:column;gap:4px;";

			const sessionTitle = document.createElement("div");
			sessionTitle.textContent = "Local Owner Session";
			sessionTitle.style.cssText = "font-weight:600;font-size:12px;color:var(--text);";

			const sessionDetail = document.createElement("div");
			sessionDetail.textContent =
				"Authenticated as this machine's local owner over the loopback workspace session.";
			sessionDetail.style.cssText = "font-size:11.5px;color:var(--text-muted);line-height:1.4;";

			sessionCard.append(sessionTitle, sessionDetail);

			const linkCard = document.createElement("div");
			linkCard.style.cssText =
				"padding:10px;background:var(--bg-panel);border:1px solid var(--border);border-radius:9px;" +
				"display:flex;flex-direction:column;gap:8px;";

			const linkTitle = document.createElement("div");
			linkTitle.textContent = "Single-Use Owner Link";
			linkTitle.style.cssText = "font-weight:600;font-size:12px;color:var(--text);";

			const linkDetail = document.createElement("div");
			linkDetail.textContent =
				"Owner sign-in links (owner-link) remain redacted until revealed from loopback. Copy cleanly to authenticate another local tab or device.";
			linkDetail.style.cssText = "font-size:11.5px;color:var(--text-muted);line-height:1.4;";

			const copyBtn = document.createElement("button");
			copyBtn.type = "button";
			copyBtn.textContent = "Copy Owner Link";
			copyBtn.style.cssText =
				"padding:7px 10px;border-radius:8px;border:0;cursor:pointer;font-size:12px;font-weight:600;" +
				"background:var(--accent);color:var(--on-accent);align-self:flex-start;";

			const linkStatus = document.createElement("div");
			linkStatus.style.cssText = "font-size:11.5px;color:var(--text-muted);word-break:break-word;";
			linkStatus.textContent = "Provider: owner · TTL: 10m · Single use";

			linkCard.append(linkTitle, linkDetail, copyBtn, linkStatus);

			wrap.append(identityCard, sessionCard, linkCard);
			el.append(wrap);

			let disposed = false;

			const setLinkStatus = (msg: string, tone: "ok" | "warn" | "err" | "muted" = "muted") => {
				if (disposed) return;
				linkStatus.textContent = msg;
				linkStatus.style.color =
					tone === "ok"
						? "var(--ok)"
						: tone === "warn"
							? "var(--warn)"
							: tone === "err"
								? "var(--err)"
								: "var(--text-muted)";
			};

			const syncSignIn = async () => {
				try {
					const info = await apiJSON("/api/signin");
					if (disposed || !info) return;
					const principal = String(info.principal || "owner");
					const authMode = String(info.authMode || "local-owner");
					const signedIn = info.signedIn !== false;
					const chordActive = Boolean(info.chordActive);
					const hasOwnerLink = Boolean(info.hasOwnerLink);

					principalEl.textContent = principal;
					avatar.textContent = principal.slice(0, 1).toUpperCase() || "O";
					modeEl.textContent = "authMode: " + authMode;

					statusPill.textContent = signedIn ? "Signed in" : "Signed out";
					statusPill.style.color = signedIn ? "var(--ok)" : "var(--warn)";
					statusPill.style.borderColor = signedIn ? "var(--ok)" : "var(--warn)";

					chordPill.textContent = chordActive ? "Chord active" : "Chord offline";
					chordPill.style.color = chordActive ? "var(--ok)" : "var(--warn)";
					chordPill.style.borderColor = chordActive ? "var(--ok)" : "var(--warn)";

					copyBtn.disabled = !hasOwnerLink && info.hasOwnerLink === false;
					if (info.hasOwnerLink === false) {
						setLinkStatus("No owner link available on this runtime.", "muted");
					}
				} catch (err) {
					if (!disposed) {
						chordPill.textContent = "Status unavailable";
						chordPill.style.color = "var(--warn)";
						setLinkStatus("Unable to query /api/signin: " + String(err), "warn");
					}
				}
			};

			copyBtn.onclick = async () => {
				copyBtn.disabled = true;
				setLinkStatus("Revealing owner link...", "warn");
				try {
					const revealed = await apiJSON("/api/signin?reveal=1");
					if (disposed) return;
					const link = String(revealed?.ownerLink || revealed?.url || revealed?.link || "").trim();
					if (!link) {
						setLinkStatus("No owner link returned (must be requested from loopback).", "warn");
						return;
					}
					if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
						await navigator.clipboard.writeText(link);
						setLinkStatus("Owner link copied to clipboard.", "ok");
					} else {
						const ta = document.createElement("textarea");
						ta.value = link;
						ta.style.cssText = "position:fixed;opacity:0;pointer-events:none;";
						document.body.append(ta);
						ta.select();
						document.execCommand("copy");
						ta.remove();
						setLinkStatus("Owner link copied to clipboard.", "ok");
					}
				} catch (err) {
					setLinkStatus("Copy failed: " + String(err), "err");
				} finally {
					if (!disposed) copyBtn.disabled = false;
				}
			};

			void syncSignIn();

			return () => {
				disposed = true;
				el.innerHTML = "";
			};
		},
	});
});
`
