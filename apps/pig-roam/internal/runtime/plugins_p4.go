package runtime

import (
	"fmt"
	"os"
	"path/filepath"
)

// CoreP4PluginSpec defines one seeded built-in core apps/p4 Chord plugin.
type CoreP4PluginSpec struct {
	ID          string
	PackageName string
	Description string
	ServerTS    string
	WebTS       string
}

var coreP4Plugins = []CoreP4PluginSpec{
	{
		ID:          "chrome",
		PackageName: "@pig-roam/chrome",
		Description: "PiG Roam topbar chrome shell, brand mark, harness picker, theme toggle, and live reload pill",
		WebTS:       p4ChromeWebTS,
	},
	{
		ID:          "layout",
		PackageName: "@pig-roam/layout",
		Description: "PiG Roam responsive 3-pane AppFrame with persisted localStorage grid state and mobile drawer",
		WebTS:       p4LayoutWebTS,
	},
	{
		ID:          "home",
		PackageName: "@pig-roam/home",
		Description: "PiG Roam landing surface with status summary and quick-start prompt cards",
		ServerTS:    p4HomeServerTS,
		WebTS:       p4HomeWebTS,
	},
	{
		ID:          "sessions",
		PackageName: "@pig-roam/sessions",
		Description: "PiG Roam unified multi-harness session index and project-grouped sidebar rail",
		ServerTS:    p4SessionsServerTS,
		WebTS:       p4SessionsWebTS,
	},
	{
		ID:          "coding",
		PackageName: "@pig-roam/coding",
		Description: "PiG Roam workspace inspector with Files, Git Diff, Plugins, and Backends tabs",
		ServerTS:    p4CodingServerTS,
		WebTS:       p4CodingWebTS,
	},
	{
		ID:          "harness",
		PackageName: "@pig-roam/harness",
		Description: "PiG Roam local PiG and pluggable harness registry boundary",
		ServerTS:    p4HarnessServerTS,
	},
	{
		ID:          "runner",
		PackageName: "@pig-roam/runner",
		Description: "PiG Roam harness turn runner status contract",
		ServerTS:    p4RunnerServerTS,
	},
	{
		ID:          "transcript",
		PackageName: "@pig-roam/transcript",
		Description: "PiG Roam streaming conversation timeline and SSE prompt composer",
		WebTS:       p4TranscriptWebTS,
	},
}

// CoreP4PluginNames returns the canonical package names of the 8 core apps/p4 plugins in stable order.
func CoreP4PluginNames() []string {
	names := make([]string, len(coreP4Plugins))
	for i, spec := range coreP4Plugins {
		names[i] = spec.PackageName
	}
	return names
}

// SeedCoreP4Plugins writes the 8 core apps/p4 Chord plugins under root/<id>/.
// Built-in plugin source files are updated in place via writeFileIfChanged while
// preserving any extra files in the directory. User plugins live in <dataDir>/plugins/.
func SeedCoreP4Plugins(root string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("create builtin plugins root %s: %w", root, err)
	}
	for _, spec := range coreP4Plugins {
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

// SeedBuiltinPlugins seeds the core apps/p4 Chord plugins under root.
func SeedBuiltinPlugins(root string) error {
	return SeedCoreP4Plugins(root)
}

// ---------------------------------------------------------------------------
// 1. @pig-roam/chrome (upstream apps/p4/plugins/chrome)
// ---------------------------------------------------------------------------

const p4ChromeWebTS = `import { defineFacet, registerTranslations, registerView, getShell } from "@pig-roam/app/v1/web";

registerTranslations({
	namespace: "p4.chrome",
	locale: "en",
	messages: {
		"chrome.home": "Home",
		"chrome.coding": "Coding",
		"chrome.admin": "Admin",
		"chrome.me": "Your page",
		"chrome.signOut": "Sign out",
		"chrome.signedInAs": "Signed in as",
		"chrome.places": "Places",
		"chrome.view": "View",
		"chrome.settings": "Settings",
	},
});

const THEME_KEY = "pig-roam.theme";

const PIG_THEMES: Record<"dark" | "light", Record<string, string>> = {
	dark: {
		"--bg": "#101c1a",
		"--bg-elev": "#172824",
		"--bg-panel": "#172824",
		"--bg-hover": "#1d342b",
		"--bg-active": "#1d342b",
		"--border": "#30463e",
		"--border-strong": "#3f574e",
		"--text": "#e8f4f0",
		"--text-muted": "#a0b5ac",
		"--text-dim": "#7f958c",
		"--accent": "#25c99b",
		"--on-accent": "#101c1a",
		"--accent-soft": "rgba(37, 201, 155, 0.16)",
	},
	light: {
		"--bg": "#ffffff",
		"--bg-elev": "#eef4f1",
		"--bg-panel": "#f3f7f5",
		"--bg-hover": "#e4eee9",
		"--bg-active": "#dce8e2",
		"--border": "#dce5e0",
		"--border-strong": "#b4c5be",
		"--text": "#18302c",
		"--text-muted": "#52645e",
		"--text-dim": "#6f827b",
		"--accent": "#008567",
		"--on-accent": "#ffffff",
		"--accent-soft": "rgba(0, 133, 103, 0.12)",
	},
};

function resolveTheme(): "dark" | "light" {
	try {
		const saved = localStorage.getItem(THEME_KEY);
		if (saved === "light" || saved === "dark") return saved;
	} catch {}
	return window.matchMedia && window.matchMedia("(prefers-color-scheme: light)").matches
		? "light"
		: "dark";
}

function applyThemeTokens(mode: "dark" | "light"): void {
	document.documentElement.setAttribute("data-theme", mode);
	const tokens = PIG_THEMES[mode];
	for (const [k, v] of Object.entries(tokens)) {
		document.documentElement.style.setProperty(k, v);
	}
	const sh = getShell();
	if (sh && typeof sh.registerTheme === "function") {
		sh.registerTheme(tokens);
	}
	try {
		localStorage.setItem(THEME_KEY, mode);
	} catch {}
}

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.chrome.topbar",
		slot: "chrome",
		title: "PiG Roam Chrome",
		order: 10,
		render(el: HTMLElement) {
			const sh = getShell();
			let theme = resolveTheme();
			applyThemeTokens(theme);

			el.innerHTML = "";
			const bar = document.createElement("header");
			bar.className = "pig-roam-chrome-bar";
			const isMacDesktop = typeof navigator !== "undefined" && /Mac/i.test(navigator.platform || navigator.userAgent || "") && !/Chrome|Firefox/i.test(navigator.userAgent || "");
			bar.style.cssText =
				"display:flex;align-items:center;justify-content:space-between;gap:8px;" +
				"height:64px;padding:0 16px 0 " + (isMacDesktop ? "78px" : "16px") + ";" +
				"background:var(--bg-elev);border-bottom:1px solid var(--border);" +
				"flex-shrink:0;user-select:none;overflow:hidden;-webkit-app-region:drag;";
			const left = document.createElement("div");
			left.style.cssText = "display:flex;align-items:center;gap:8px;min-width:0;flex:1;overflow:hidden;-webkit-app-region:no-drag;";

			const drawerBtn = document.createElement("button");
			drawerBtn.type = "button";
			drawerBtn.className = "pig-roam-btn pig-roam-mobile-toggle";
			drawerBtn.textContent = "☰";
			drawerBtn.title = "Toggle sessions sidebar";
			drawerBtn.style.cssText =
				"background:transparent;color:var(--text-muted);border:1px solid transparent;" +
				"border-radius:7px;padding:3px 7px;cursor:pointer;font-size:13px;line-height:1;flex-shrink:0;";
			drawerBtn.onclick = () => {
				window.dispatchEvent(new CustomEvent("pig-roam:toggle-sidebar"));
			};

			const brand = document.createElement("button");
			brand.type = "button";
			brand.setAttribute("data-pig-roam-brand", "1");
			brand.title = "Go to Home";
			brand.style.cssText =
				"display:inline-flex;align-items:center;gap:7px;cursor:pointer;flex-shrink:0;" +
				"background:transparent;border:0;padding:2px 4px;border-radius:7px;color:var(--text);";
			brand.onclick = () => {
				if (sh && typeof sh.setRoute === "function") {
					sh.setRoute("home");
				} else if (sh && typeof sh.setState === "function") {
					sh.setState({ activeRoute: "home" });
				}
			};
			const logo = document.createElement("img");
			logo.src = "/logo.png";
			logo.alt = "PiG Roam";
			logo.width = 22;
			logo.height = 22;
			logo.style.cssText = "image-rendering:pixelated;border-radius:5px;display:block;";
			const title = document.createElement("span");
			title.textContent = "PiG Roam";
			title.style.cssText = "font-weight:700;font-size:14.5px;letter-spacing:-0.015em;color:var(--text);";
			brand.append(logo, title);

			// App Switcher (WorkspaceSwitcher parity: Home / Coding / Admin)
			const switcher = document.createElement("nav");
			switcher.setAttribute("aria-label", "App switcher");
			switcher.style.cssText =
				"display:inline-flex;align-items:center;gap:2px;padding:2px;border-radius:8px;" +
				"background:var(--bg);border:1px solid var(--border);flex-shrink:0;";
			const routes: Array<{ id: "home" | "coding" | "admin"; label: string }> = [
				{ id: "home", label: "Home" },
				{ id: "coding", label: "Coding" },
				{ id: "admin", label: "Admin" },
			];
			const routeBtns = new Map<string, HTMLButtonElement>();
			for (const r of routes) {
				const btn = document.createElement("button");
				btn.type = "button";
				btn.textContent = r.label;
				btn.style.cssText =
					"border:0;border-radius:6px;padding:3px 9px;font-size:12px;font-weight:600;cursor:pointer;" +
					"background:transparent;color:var(--text-muted);line-height:1.3;";
				btn.onclick = () => {
					if (sh && typeof sh.setRoute === "function") {
						sh.setRoute(r.id);
					} else if (sh && typeof sh.setState === "function") {
						sh.setState({ activeRoute: r.id });
					}
				};
				routeBtns.set(r.id, btn);
				switcher.append(btn);
			}

			// Breadcrumb (hidden on Home)
			const breadcrumb = document.createElement("div");
			breadcrumb.className = "pig-roam-breadcrumb";
			breadcrumb.style.cssText =
				"display:flex;align-items:center;gap:6px;min-width:0;overflow:hidden;" +
				"font-size:12px;color:var(--text-muted);white-space:nowrap;";
			const crumbSep1 = document.createElement("span");
			crumbSep1.textContent = "/";
			crumbSep1.style.color = "var(--text-dim)";
			const crumbApp = document.createElement("button");
			crumbApp.type = "button";
			crumbApp.textContent = "Coding";
			crumbApp.style.cssText = "border:0;background:transparent;padding:0;color:var(--text-muted);font-weight:500;flex-shrink:0;cursor:pointer;font-size:inherit;";
			crumbApp.onclick = () => {
				if (sh && typeof sh.setRoute === "function") {
					sh.setRoute(crumbApp.textContent === "Admin" ? "admin" : "coding");
				}
			};
			const crumbSep2 = document.createElement("span");
			crumbSep2.textContent = "/";
			crumbSep2.style.color = "var(--text-dim)";
			const crumbTitle = document.createElement("button");
			crumbTitle.type = "button";
			crumbTitle.className = "pig-roam-session-badge";
			crumbTitle.textContent = "New session";
			crumbTitle.style.cssText =
				"border:0;background:transparent;padding:0;cursor:pointer;font-size:inherit;" +
				"color:var(--text);font-weight:500;min-width:0;max-width:260px;" +
				"overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
			breadcrumb.append(crumbSep1, crumbApp, crumbSep2, crumbTitle);

			// Extensible top-bar toolbar slot (plugins contribute pills/buttons here)
			const toolbarSlot = document.createElement("div");
			toolbarSlot.className = "pig-roam-chrome-toolbar-slot";
			toolbarSlot.style.cssText = "display:inline-flex;align-items:center;gap:6px;flex-shrink:0;";
			const toolbarCleanups: Array<() => void> = [];
			const mountToolbarItems = () => {
				for (const fn of toolbarCleanups.splice(0)) {
					try { fn(); } catch {}
				}
				toolbarSlot.innerHTML = "";
				const items = sh && typeof sh.getChromeToolbarItems === "function" ? sh.getChromeToolbarItems() : [];
				for (const item of items) {
					const host = document.createElement("div");
					host.style.cssText = "display:inline-flex;align-items:center;";
					host.dataset.toolbarItemId = item.id;
					toolbarSlot.append(host);
					try {
						const cleanup = item.render(host, sh);
						if (typeof cleanup === "function") toolbarCleanups.push(cleanup);
					} catch {}
				}
			};
			mountToolbarItems();

			left.append(drawerBtn, brand, switcher, toolbarSlot, breadcrumb);
			const right = document.createElement("div");
			right.style.cssText = "display:flex;align-items:center;gap:6px;flex-shrink:0;-webkit-app-region:no-drag;";

			// Plugins / Apply chip (keeps "Live Reload" in title for test contract & clarity)
			const reloadBtn = document.createElement("button");
			reloadBtn.type = "button";
			reloadBtn.dataset.pigRoamApplyPill = "";
			reloadBtn.title = "Live Reload — Run pig-roam apply to hot-reload Chord plugins";
			reloadBtn.style.cssText =
				"display:inline-flex;align-items:center;gap:6px;background:var(--bg);color:var(--text);" +
				"border:1px solid var(--border);border-radius:999px;padding:3px 10px;font-size:11.5px;" +
				"font-weight:600;cursor:pointer;line-height:1.3;";
			const reloadDot = document.createElement("span");
			reloadDot.style.cssText =
				"width:7px;height:7px;border-radius:999px;background:var(--accent);flex-shrink:0;";
			const reloadLabel = document.createElement("span");
			reloadLabel.textContent = "Plugins · Apply";
			reloadBtn.append(reloadDot, reloadLabel);
			reloadBtn.onclick = async () => {
				reloadBtn.disabled = true;
				reloadLabel.textContent = "Applying...";
				try {
					if (sh && typeof sh.applyPlugins === "function") {
						await sh.applyPlugins();
					} else {
						await fetch("/api/plugins/apply", { method: "POST", headers: { "Content-Type": "application/json" } });
					}
					reloadLabel.textContent = "Applied";
					setTimeout(() => {
						if (!disposed) syncFromState(sh && typeof sh.getState === "function" ? sh.getState() : undefined);
					}, 1400);
				} catch {
					reloadLabel.textContent = "Apply Failed";
					setTimeout(() => {
						if (!disposed) syncFromState(sh && typeof sh.getState === "function" ? sh.getState() : undefined);
					}, 2000);
				} finally {
					reloadBtn.disabled = false;
				}
			};

			// Connection indicator
			const connChip = document.createElement("span");
			connChip.setAttribute("role", "status");
			connChip.setAttribute("aria-live", "polite");
			connChip.dataset.connection = "connected";
			connChip.title = "Connected to local PiG Roam Chord runtime";
			connChip.style.cssText =
				"display:inline-flex;align-items:center;gap:5px;padding:3px 8px;border-radius:999px;" +
				"font-size:11.5px;color:var(--text-muted);background:transparent;";
			const connDot = document.createElement("span");
			connDot.style.cssText =
				"width:7px;height:7px;border-radius:999px;background:var(--accent);flex-shrink:0;";
			const connText = document.createElement("span");
			connText.textContent = "Connected";
			connChip.append(connDot, connText);
			const themeBtn = document.createElement("button");
			themeBtn.type = "button";
			themeBtn.style.cssText =
				"background:var(--bg);color:var(--text-muted);border:1px solid var(--border);" +
				"border-radius:7px;padding:3px 9px;font-size:11.5px;font-weight:600;cursor:pointer;";
			const syncThemeLabel = () => {
				themeBtn.textContent = theme === "dark" ? "Light" : "Dark";
				themeBtn.title = theme === "dark" ? "Switch to pig.light" : "Switch to pig.dark";
			};
			syncThemeLabel();
			themeBtn.onclick = () => {
				theme = theme === "dark" ? "light" : "dark";
				applyThemeTokens(theme);
				if (sh && typeof sh.setState === "function") {
					sh.setState({ theme });
				}
				syncThemeLabel();
			};

			const inspectorBtn = document.createElement("button");
			inspectorBtn.type = "button";
			inspectorBtn.dataset.pigRoamInspectorBtn = "";
			inspectorBtn.textContent = "Inspector";
			inspectorBtn.style.cssText =
				"background:var(--bg);color:var(--text-muted);border:1px solid var(--border);" +
				"border-radius:7px;padding:3px 9px;font-size:11.5px;font-weight:600;cursor:pointer;";
			inspectorBtn.onclick = () => {
				window.dispatchEvent(new CustomEvent("pig-roam:toggle-inspector"));
			};
			const hostName = (window.location.hostname || "").toLowerCase();
			const isLoopbackHost = hostName === "localhost" || hostName === "127.0.0.1" || hostName === "::1" || hostName === "[::1]";
			let signOutBtn: HTMLButtonElement | null = null;
			let signOutErrEl: HTMLParagraphElement | null = null;
			if (!isLoopbackHost) {
				// Upstream apps/p4/plugins/chrome/sign-out.ts:11-18 & messages.ts:35-37:
				// map 403 -> signOutRefused, other failures -> signOutFailed, keep page signed in on error.
				signOutBtn = document.createElement("button");
				signOutBtn.type = "button";
				signOutBtn.dataset.pigRoamSignOutBtn = "";
				signOutBtn.dataset.accountSignOut = "";
				signOutBtn.textContent = "Sign out";
				signOutBtn.title = "Revoke this remote session and sign out";
				signOutBtn.style.cssText =
					"background:var(--bg);color:var(--text-muted);border:1px solid var(--border);" +
					"border-radius:7px;padding:3px 9px;font-size:11.5px;font-weight:600;cursor:pointer;";
				signOutErrEl = document.createElement("p");
				signOutErrEl.className = "pg-sign-out-error";
				signOutErrEl.setAttribute("role", "alert");
				signOutErrEl.hidden = true;
				signOutBtn.onclick = async () => {
					if (signOutBtn) signOutBtn.disabled = true;
					if (signOutErrEl) { signOutErrEl.textContent = ""; signOutErrEl.hidden = true; }
					try {
						const tok = (() => { try { return (localStorage.getItem("p4.sign-in") || "").trim(); } catch { return ""; } })();
						if (tok) {
							const resp = await fetch("/_p4/sign-out", {
								method: "POST",
								headers: { "Authorization": "Bearer " + tok },
							});
							if (!resp.ok && resp.status !== 401) {
								const msg = resp.status === 403
									? "This sign-in can't be ended here: another sign-in provider made it."
									: "Signing out didn't work. Check the connection and try again.";
								if (signOutErrEl) { signOutErrEl.textContent = msg; signOutErrEl.hidden = false; }
								if (signOutBtn) signOutBtn.disabled = false;
								return;
							}
						}
						try { localStorage.removeItem("p4.sign-in"); } catch {}
						window.location.replace("/_p4/sign-in/owner/");
					} catch {
						if (signOutErrEl) {
							signOutErrEl.textContent = "Signing out didn't work. Check the connection and try again.";
							signOutErrEl.hidden = false;
						}
						if (signOutBtn) signOutBtn.disabled = false;
					}
				};
			}
			const meBtn = document.createElement("button");
			meBtn.type = "button";
			meBtn.dataset.accountMe = "";
			meBtn.textContent = "Your page";
			meBtn.title = "Your page (/me)";
			meBtn.style.cssText =
				"background:var(--bg);color:var(--text-muted);border:1px solid var(--border);" +
				"border-radius:7px;padding:3px 9px;font-size:11.5px;font-weight:600;cursor:pointer;";
			meBtn.onclick = () => {
				shell.setRoute("me");
			};

			const accountMenuWrap = document.createElement("div");
			accountMenuWrap.className = "pg-account-menu";
			const accountBtn = document.createElement("button");
			accountBtn.type = "button";
			accountBtn.className = "pg-ops-btn";
			accountBtn.dataset.accountMenu = "";
			accountBtn.setAttribute("aria-haspopup", "menu");
			accountBtn.setAttribute("aria-expanded", "false");
			accountBtn.textContent = "Account ▾";
			const accountPop = document.createElement("div");
			accountPop.className = "pg-account-popover";
			accountPop.dataset.accountPopover = "";
			accountPop.hidden = true;
			const accountHead = document.createElement("div");
			accountHead.className = "pg-account-head";
			accountHead.textContent = "Signed in as owner";
			const accountMeLink = document.createElement("button");
			accountMeLink.type = "button";
			accountMeLink.className = "pg-ops-btn";
			accountMeLink.textContent = "Your page";
			accountMeLink.onclick = () => {
				accountPop.hidden = true;
				accountBtn.setAttribute("aria-expanded", "false");
				shell.setRoute("me");
			};
			accountPop.append(accountHead, accountMeLink);
			accountBtn.onclick = () => {
				const open = !accountPop.hidden;
				accountPop.hidden = open;
				accountBtn.setAttribute("aria-expanded", open ? "false" : "true");
			};
			accountMenuWrap.append(accountBtn, accountPop);

			void sh.apiFetch("/api/me/sign-ins?limit=1")
				.then((data: any) => {
					if (disposed || !data?.me?.name) return;
					const nm = String(data.me.name);
					accountBtn.textContent = nm + " ▾";
					accountHead.textContent = "Signed in as " + nm;
				})
				.catch(() => {});

			if (signOutBtn && signOutErrEl) {
				right.append(reloadBtn, connChip, themeBtn, inspectorBtn, accountMenuWrap, meBtn, signOutBtn, signOutErrEl);
			} else {
				right.append(reloadBtn, connChip, themeBtn, inspectorBtn, accountMenuWrap, meBtn);
			}
			bar.append(left, right);
			el.append(bar);
			let disposed = false;

			const formatBadgeTitle = (raw: string): string => {
				const t = (raw || "").trim();
				if (!t) return "New session";
				if (/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(t)) {
					return "Session " + t.slice(0, 8);
				}
				return t;
			};

			const syncFromState = (st: Record<string, any> | undefined) => {
				if (!st || disposed) return;
				const route = String(st.activeRoute || "coding");
				const isHome = route === "home";
				const isAdmin = route === "admin" || route === "plugins";
				const activeTabKey = isHome ? "home" : (isAdmin ? "admin" : "coding");

				if (st.theme === "dark" || st.theme === "light") {
					if (theme !== st.theme) {
						theme = st.theme;
						applyThemeTokens(theme);
					}
					syncThemeLabel();
				}

				drawerBtn.style.display = isHome || isAdmin ? "none" : "inline-flex";
				inspectorBtn.style.display = isHome ? "none" : "inline-flex";
				breadcrumb.style.display = isHome ? "none" : "flex";
				for (const [id, btn] of routeBtns.entries()) {
					const on = id === activeTabKey;
					btn.style.background = on ? "var(--bg-hover)" : "transparent";
					btn.style.color = on ? "var(--accent)" : "var(--text-muted)";
				}
				if (isAdmin) {
					crumbApp.textContent = "Admin";
					crumbSep2.style.display = "none";
					crumbTitle.style.display = "none";
				} else {
					crumbApp.textContent = "Coding";
					crumbSep2.style.display = "inline";
					crumbTitle.style.display = "inline";
					if (st.activeDurableId) {
						const rawTitle = (st.activeSessionTitle && String(st.activeSessionTitle)) ||
							("Durable " + String(st.activeDurableId).slice(0, 8));
						crumbTitle.textContent = "Durable · " + formatBadgeTitle(rawTitle);
						crumbTitle.title = rawTitle + " (" + String(st.activeDurableId) + ")";
					} else if (st.activeSessionId) {
						const found = Array.isArray(st.sessions)
							? st.sessions.find((s: any) => s.id === st.activeSessionId)
							: null;
						const rawTitle = (st.activeSessionTitle && String(st.activeSessionTitle)) ||
							(found && found.title ? String(found.title) : String(st.activeSessionId));
						crumbTitle.textContent = formatBadgeTitle(rawTitle);
						crumbTitle.title = rawTitle;
					} else {
						crumbTitle.textContent = "Start";
						crumbTitle.title = "";
					}
				}

				const pluginCount = Array.isArray(st.runtime?.plugins)
					? st.runtime.plugins.length
					: (Array.isArray(st.loadedPlugins) ? st.loadedPlugins.length : 0);
				const chordActive = st.runtime ? Boolean(st.runtime.chordActive) : true;
				const dirtyList = st.runtime && Array.isArray(st.runtime.dirtyPlugins)
					? st.runtime.dirtyPlugins
					: [];
				reloadDot.style.background = dirtyList.length > 0
					? "var(--warn, #f0c674)"
					: (chordActive ? "var(--accent)" : "var(--text-dim)");
				connDot.style.background = chordActive ? "var(--accent)" : "var(--text-dim)";
				connText.textContent = chordActive ? "Connected" : "Offline";
				connChip.dataset.connection = chordActive ? "connected" : "offline";
				connChip.setAttribute("aria-label", chordActive ? "Connected" : "Offline");
				if (!reloadBtn.disabled) {
					if (dirtyList.length > 0) {
						reloadLabel.textContent = "Apply (" + dirtyList.length + ")";
						reloadBtn.style.borderColor = "var(--accent)";
						reloadBtn.style.color = "var(--accent)";
					} else {
						reloadLabel.textContent = (pluginCount > 0 ? pluginCount + " plugins" : "Plugins") + " · Apply";
						reloadBtn.style.borderColor = "var(--border)";
						reloadBtn.style.color = "var(--text)";
					}
				}
			};

			if (sh && typeof sh.getState === "function") {
				syncFromState(sh.getState());
			}
			const unsub = sh && typeof sh.subscribe === "function" ? sh.subscribe(syncFromState) : undefined;
			const onRegistryChanged = (ev: Event) => {
				const detail = (ev as CustomEvent).detail || {};
				if (!detail.kind || detail.kind === "chromeToolbar") {
					mountToolbarItems();
				}
			};
			window.addEventListener("pig-roam:registry-changed", onRegistryChanged);

			return () => {
				disposed = true;
				for (const fn of toolbarCleanups.splice(0)) {
					try { fn(); } catch {}
				}
				window.removeEventListener("pig-roam:registry-changed", onRegistryChanged);
				if (typeof unsub === "function") unsub();
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 2. @pig-roam/layout (upstream apps/p4/plugins/layout)
// ---------------------------------------------------------------------------

const p4LayoutWebTS = `import { defineFacet, registerTranslations, registerView, getShell } from "@pig-roam/app/v1/web";

registerTranslations({
	namespace: "p4.layout",
	locale: "en",
	messages: {
		"layout.splitRight": "Split →",
		"layout.splitDown": "Split ↓",
		"layout.closeTab": "Close tab",
		"layout.closePane": "Close Pane",
		"layout.resetLayout": "Reset Layout",
		"layout.tabs": "Tabs",
		"layout.moveHere": "Move here",
		"layout.newPane": "New pane",
	},
});

const GRID_KEY = "pig-roam.layout.grid";

interface GridState {
	sidebarOpen: boolean;
	inspectorOpen: boolean;
	sidebarWidth: number;
	inspectorWidth: number;
}

function loadGrid(): GridState {
	// Match upstream apps/p4 Coding 2-pane default (18rem/280px left rail + main session view; right inspector opens on demand).
	const defaults: GridState = {
		sidebarOpen: true,
		inspectorOpen: false,
		sidebarWidth: 288,
		inspectorWidth: 340,
	};
	try {
		const raw = localStorage.getItem(GRID_KEY);
		if (!raw) return defaults;
		const parsed = JSON.parse(raw);
		const inspectorOpen = typeof parsed.inspectorOpen === "boolean"
			? parsed.inspectorOpen
			: defaults.inspectorOpen;
		return {
			sidebarOpen: typeof parsed.sidebarOpen === "boolean" ? parsed.sidebarOpen : defaults.sidebarOpen,
			inspectorOpen,
			sidebarWidth: typeof parsed.sidebarWidth === "number" ? parsed.sidebarWidth : defaults.sidebarWidth,
			inspectorWidth: typeof parsed.inspectorWidth === "number" ? parsed.inspectorWidth : defaults.inspectorWidth,
		};
	} catch {
		return defaults;
	}
}

function saveGrid(state: GridState): void {
	try {
		localStorage.setItem(GRID_KEY, JSON.stringify(state));
	} catch {}
}

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.layout.appframe",
		slot: "layout",
		title: "PiG Roam AppFrame",
		order: 10,
		render(el: HTMLElement) {
			const sh = getShell();
			const state = loadGrid();
			let mobileDrawerOpen = false;

			el.innerHTML = "";
			const frame = document.createElement("div");
			frame.className = "pig-roam-app-frame";
			frame.style.cssText =
				"display:grid;height:calc(100dvh - 64px);width:100%;overflow:hidden;position:relative;background:var(--bg);";
			const drawerBackdrop = document.createElement("div");
			drawerBackdrop.dataset.codingDrawerBackdrop = "";
			drawerBackdrop.style.cssText =
				"display:none;position:absolute;inset:0;z-index:25;background:rgba(0,0,0,0.45);";
			drawerBackdrop.onclick = () => {
				onCloseDrawer();
			};
			const sidebar = document.createElement("aside");
			sidebar.dataset.slot = "sidebar";
			sidebar.dataset.codingSidebar = "";
			sidebar.className = "pig-roam-pane-sidebar";
			sidebar.style.cssText =
				"background:var(--bg-elev);border-right:1px solid var(--border);overflow-y:auto;min-width:0;display:flex;flex-direction:column;";

			const main = document.createElement("main");
			main.dataset.slot = "main";
			main.className = "pig-roam-pane-main";
			main.style.cssText =
				"display:flex;flex-direction:column;min-width:0;min-height:0;overflow:hidden;background:var(--bg);isolation:isolate;";
			const homeSlot = document.createElement("section");
			homeSlot.dataset.slot = "home";
			homeSlot.style.cssText = "display:none;flex:1;overflow-y:auto;";

			const transcriptSlot = document.createElement("section");
			transcriptSlot.dataset.slot = "transcript";
			transcriptSlot.style.cssText = "flex:1;min-height:0;overflow-y:auto;display:flex;flex-direction:column;";

			const composerSlot = document.createElement("section");
			composerSlot.dataset.slot = "composer";
			composerSlot.style.cssText = "flex-shrink:0;";

			main.append(homeSlot, transcriptSlot, composerSlot);

			const inspector = document.createElement("aside");
			inspector.dataset.slot = "inspector";
			inspector.className = "pig-roam-pane-inspector";
			inspector.style.cssText =
				"background:var(--bg-elev);border-left:1px solid var(--border);overflow:hidden;min-width:0;display:flex;flex-direction:column;";

			frame.append(drawerBackdrop, sidebar, main, inspector);
			el.append(frame);
			const getRoute = (): string => {
				const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
				return st && st.activeRoute ? String(st.activeRoute) : "coding";
			};

			const applyGrid = () => {
				const route = getRoute();
				const isHome = route === "home";
				const isAdmin = route === "admin" || route === "plugins";
				if (isHome) {
					frame.style.gridTemplateColumns = "minmax(0, 1fr)";
					main.style.gridColumn = "1";
					sidebar.style.display = "none";
					inspector.style.display = "none";
					return;
				}
				const narrow = window.innerWidth < 900;
				if (narrow) {
					frame.style.gridTemplateColumns = "minmax(0, 1fr)";
					main.style.gridColumn = "1";
					sidebar.style.position = "absolute";
					sidebar.style.top = "0";
					sidebar.style.bottom = "0";
					sidebar.style.left = "0";
					sidebar.style.width = "min(85vw, 300px)";
					sidebar.style.zIndex = "30";
					sidebar.style.display = !isAdmin && mobileDrawerOpen ? "flex" : "none";
					drawerBackdrop.style.display = !isAdmin && mobileDrawerOpen ? "block" : "none";
					inspector.style.display = "none";
				} else {
					drawerBackdrop.style.display = "none";
					sidebar.style.position = "";
					sidebar.style.top = "";
					sidebar.style.bottom = "";
					sidebar.style.left = "";
					sidebar.style.width = "";
					sidebar.style.zIndex = "";
					const showLeft = !isAdmin && state.sidebarOpen;
					const leftCol = showLeft ? state.sidebarWidth + "px" : "0px";
					const rightCol = state.inspectorOpen ? state.inspectorWidth + "px" : "0px";
					frame.style.gridTemplateColumns = leftCol + " minmax(0, 1fr) " + rightCol;
					sidebar.style.gridColumn = "1";
					main.style.gridColumn = "2";
					inspector.style.gridColumn = "3";
					sidebar.style.display = showLeft ? "flex" : "none";
					inspector.style.display = state.inspectorOpen ? "flex" : "none";
				}
				saveGrid(state);
			};

			const onToggleInspector = () => {
				state.inspectorOpen = !state.inspectorOpen;
				applyGrid();
			};
			const onOpenInspector = () => {
				state.inspectorOpen = true;
				applyGrid();
			};
			let prevFocusBeforeDrawer: HTMLElement | null = null;
			const onToggleSidebar = () => {
				if (window.innerWidth < 900) {
					mobileDrawerOpen = !mobileDrawerOpen;
					if (mobileDrawerOpen) {
						prevFocusBeforeDrawer = document.activeElement as HTMLElement | null;
					} else if (prevFocusBeforeDrawer) {
						try { prevFocusBeforeDrawer.focus(); } catch {}
						prevFocusBeforeDrawer = null;
					}
				} else {
					state.sidebarOpen = !state.sidebarOpen;
				}
				applyGrid();
				if (window.innerWidth < 900 && mobileDrawerOpen) {
					const first = sidebar.querySelector<HTMLElement>("input, button");
					if (first) first.focus();
				}
			};
			const onCloseDrawer = () => {
				if (mobileDrawerOpen) {
					mobileDrawerOpen = false;
					applyGrid();
					if (prevFocusBeforeDrawer) {
						try { prevFocusBeforeDrawer.focus(); } catch {}
						prevFocusBeforeDrawer = null;
					}
				}
			};
			const onDrawerKeyDown = (ev: KeyboardEvent) => {
				if (ev.key === "Escape" && mobileDrawerOpen) {
					ev.preventDefault();
					onCloseDrawer();
				}
			};
			const onResize = () => applyGrid();

			window.addEventListener("pig-roam:toggle-inspector", onToggleInspector);
			window.addEventListener("pig-roam:open-inspector", onOpenInspector);
			window.addEventListener("pig-roam:toggle-sidebar", onToggleSidebar);
			window.addEventListener("pig-roam:close-drawer", onCloseDrawer);
			window.addEventListener("keydown", onDrawerKeyDown);
			window.addEventListener("resize", onResize);
			const unsub = sh && typeof sh.subscribe === "function" ? sh.subscribe(() => applyGrid()) : undefined;
			applyGrid();

			return () => {
				window.removeEventListener("pig-roam:toggle-inspector", onToggleInspector);
				window.removeEventListener("pig-roam:open-inspector", onOpenInspector);
				window.removeEventListener("pig-roam:toggle-sidebar", onToggleSidebar);
				window.removeEventListener("pig-roam:close-drawer", onCloseDrawer);
				window.removeEventListener("keydown", onDrawerKeyDown);
				window.removeEventListener("resize", onResize);
				if (typeof unsub === "function") unsub();
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 3. @pig-roam/home (upstream apps/p4/plugins/home)
// ---------------------------------------------------------------------------

const p4HomeServerTS = `import { constant, defineFacet, local, str, bool } from "@pig-roam/app/v1";

export const HomeInfo = local("pig-roam.home.info", {
	version: 1,
	params: {},
	members: {
		app: str(),
		title: str(),
		tagline: str(),
		ready: bool(),
	},
});

export default defineFacet((host) => {
	host.serve(HomeInfo, () => ({
		app: constant("pig-roam"),
		title: constant("PiG Roam"),
		tagline: constant("Self-hosting multi-harness Pi-in-Go workspace"),
		ready: constant(true),
	}));
});
`

const p4HomeWebTS = `import { defineFacet, registerTranslations, registerView, getShell } from "@pig-roam/app/v1/web";

registerTranslations({
	namespace: "p4.home",
	locale: "en",
	messages: {
		"home.title": "Home",
		"home.subtitle": "Choose a workspace or tool",
		"home.coding": "Coding",
		"home.sessions": "Sessions",
		"home.admin": "Admin",
		"home.providers": "Providers",
		"home.backup": "Backup",
		"home.notes": "Notes",
		"home.plugins": "Plugins",
		"home.me": "Your page",
	},
});

interface AppTile {
	id: string;
	title: string;
	subtitle: string;
	icon: string;
	action: () => void;
}

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.home.landing",
		slot: "home",
		title: "PiG Roam Home",
		order: 10,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";
			el.style.cssText = "width:100%;min-height:100%;display:flex;flex-direction:column;background:var(--bg);";

			const container = document.createElement("div");
			container.className = "pig-roam-home-container";
			container.style.cssText =
				"width:100%;max-width:760px;margin:48px auto;padding:0 24px 48px;display:flex;flex-direction:column;gap:28px;";

			// Clean header with 44x44 /logo.png, PiG Roam heading, concise subtitle
			const header = document.createElement("div");
			header.style.cssText = "display:flex;align-items:center;gap:14px;";

			const logo = document.createElement("img");
			logo.src = "/logo.png";
			logo.alt = "PiG Roam";
			logo.width = 44;
			logo.height = 44;
			logo.style.cssText = "image-rendering:pixelated;border-radius:10px;display:block;flex-shrink:0;";

			const headText = document.createElement("div");
			headText.style.cssText = "display:flex;flex-direction:column;gap:3px;min-width:0;";

			const h1 = document.createElement("h1");
			h1.textContent = "PiG Roam";
			h1.style.cssText = "margin:0;font-size:22px;font-weight:700;letter-spacing:-0.02em;color:var(--text);line-height:1.2;";
			const statusEl = document.createElement("p");
			statusEl.textContent = "PiG · Chord live · Durable SQLite";
			statusEl.style.cssText = "margin:0;font-size:13px;color:var(--text-muted);";

			headText.append(h1, statusEl);
			header.append(logo, headText);

			// FirstLogin card (upstream apps/p4/plugins/home/first-login.tsx) — shown when no models/providers configured
			const firstLoginCard = document.createElement("section");
			firstLoginCard.dataset.homeFirstLogin = "owner";
			firstLoginCard.style.cssText =
				"display:none;flex-direction:column;align-items:flex-start;gap:10px;padding:18px 20px;" +
				"border-radius:12px;background:var(--bg-elev);border:1px solid var(--border);";
			const flHeading = document.createElement("h2");
			flHeading.textContent = "Sign in to a model provider to start";
			flHeading.style.cssText = "margin:0;font-size:16px;font-weight:700;color:var(--text);";
			const flBody = document.createElement("p");
			flBody.textContent = "Your agents need a model to work with. Sign in once here and every app on this PiG Roam can use it.";
			flBody.style.cssText = "margin:0;font-size:13px;color:var(--text-muted);line-height:1.5;";
			const flBtn = document.createElement("button");
			flBtn.type = "button";
			flBtn.dataset.homeSignIn = "";
			flBtn.textContent = "Sign in";
			flBtn.style.cssText =
				"background:var(--accent);color:var(--on-accent);border:0;border-radius:8px;" +
				"padding:6px 14px;font-size:12.5px;font-weight:600;cursor:pointer;";
			flBtn.onclick = () => {
				window.dispatchEvent(new CustomEvent("pig-roam:open-admin", { detail: { tab: "providers" } }));
			};
			firstLoginCard.append(flHeading, flBody, flBtn);

			// Apps section (AppTiles 3-column responsive grid)
			const appsSection = document.createElement("section");
			appsSection.style.cssText = "display:flex;flex-direction:column;gap:12px;";

			const appsHeading = document.createElement("h2");
			appsHeading.textContent = "Apps";
			appsHeading.style.cssText =
				"margin:0;font-size:13px;font-weight:700;text-transform:uppercase;letter-spacing:0.06em;color:var(--text-muted);";

			const grid = document.createElement("div");
			grid.className = "pig-roam-app-tiles";
			grid.style.cssText =
				"display:grid;grid-template-columns:repeat(auto-fill,minmax(216px,1fr));gap:12px;";

			const openCodingWithInspector = (viewId: string, tab?: string) => {
				if (sh && typeof sh.setRoute === "function") {
					sh.setRoute("coding");
				}
				setTimeout(() => {
					window.dispatchEvent(new CustomEvent("pig-roam:open-inspector", { detail: { viewId, tab } }));
				}, 0);
			};

			const openAdminTab = (tab: string) => {
				window.dispatchEvent(new CustomEvent("pig-roam:open-admin", { detail: { tab } }));
			};

			const tiles: AppTile[] = [
				{
					id: "coding",
					title: "Coding",
					subtitle: "Code & sessions",
					icon: "⌘",
					action: () => {
						if (sh && typeof sh.setRoute === "function") sh.setRoute("coding");
					},
				},
				{
					id: "durable",
					title: "Durable Sessions",
					subtitle: "24/7 resumable & /fork",
					icon: "◈",
					action: () => {
						if (sh && typeof sh.createDurableConversation === "function") {
							void sh.createDurableConversation();
						} else if (sh && typeof sh.setRoute === "function") {
							sh.setRoute("coding");
						}
					},
				},
				{
					id: "notes",
					title: "Notes",
					subtitle: "Workspace scratchpad",
					icon: "✎",
					action: () => openCodingWithInspector("pig-roam.notes.scratchpad"),
				},
				{
					id: "plugins",
					title: "Plugins & Live Reload",
					subtitle: "Chord plugins · pig-roam apply",
					icon: "⚡",
					action: () => openAdminTab("plugins"),
				},
				{
					id: "files",
					title: "Workspace Files & Diff",
					subtitle: "Browse files & git diff",
					icon: "▤",
					action: () => openCodingWithInspector("pig-roam.coding.inspector", "files"),
				},
				{
					id: "settings",
					title: "Settings & Providers",
					subtitle: "Models, secrets, backends",
					icon: "⚙",
					action: () => openAdminTab("providers"),
				},
			];

			for (const tile of tiles) {
				const card = document.createElement("button");
				card.type = "button";
				card.className = "pig-roam-home-tile";
				card.style.cssText =
					"display:flex;flex-direction:column;align-items:flex-start;gap:8px;text-align:left;" +
					"padding:16px;border-radius:12px;cursor:pointer;" +
					"background:var(--bg-elev);border:1px solid var(--border);color:var(--text);";

				const iconEl = document.createElement("span");
				iconEl.textContent = tile.icon;
				iconEl.style.cssText =
					"display:inline-flex;align-items:center;justify-content:center;width:30px;height:30px;" +
					"border-radius:8px;background:var(--accent-soft);color:var(--accent);font-size:15px;font-weight:700;";

				const titleEl = document.createElement("div");
				titleEl.textContent = tile.title;
				titleEl.style.cssText = "font-size:14px;font-weight:600;color:var(--text);line-height:1.3;";

				const subEl = document.createElement("div");
				subEl.textContent = tile.subtitle;
				subEl.style.cssText = "font-size:12px;color:var(--text-muted);line-height:1.4;";

				card.append(iconEl, titleEl, subEl);
				card.onclick = tile.action;
				grid.append(card);
			}

			appsSection.append(appsHeading, grid);

			// Recent sessions section with search, pinned-first ordering, and quick + New Durable
			const recentSection = document.createElement("section");
			recentSection.style.cssText = "display:flex;flex-direction:column;gap:10px;";

			const recentHeader = document.createElement("div");
			recentHeader.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;";

			const recentHeading = document.createElement("h2");
			recentHeading.textContent = "Recent sessions";
			recentHeading.style.cssText =
				"margin:0;font-size:13px;font-weight:700;text-transform:uppercase;letter-spacing:0.06em;color:var(--text-muted);";

			const newDurableBtn = document.createElement("button");
			newDurableBtn.type = "button";
			newDurableBtn.textContent = "+ New Durable";
			newDurableBtn.title = "Create a new Durable SQLite conversation";
			newDurableBtn.style.cssText =
				"background:var(--accent-soft);color:var(--accent);border:1px solid var(--accent);" +
				"border-radius:7px;padding:4px 10px;font-size:12px;font-weight:600;cursor:pointer;";
			newDurableBtn.onclick = async () => {
				newDurableBtn.disabled = true;
				const prev = newDurableBtn.textContent || "+ New Durable";
				newDurableBtn.textContent = "Creating...";
				try {
					if (sh && typeof sh.createDurableConversation === "function") {
						await sh.createDurableConversation();
					} else {
						await fetch("/api/durable/conversations", {
							method: "POST",
							headers: { "Content-Type": "application/json" },
							body: JSON.stringify({}),
						});
						if (sh && typeof sh.setRoute === "function") sh.setRoute("coding");
					}
				} finally {
					newDurableBtn.disabled = false;
					newDurableBtn.textContent = prev;
				}
			};

			recentHeader.append(recentHeading, newDurableBtn);

			const recentSearch = document.createElement("input");
			recentSearch.type = "search";
			recentSearch.placeholder = "Filter recent sessions...";
			recentSearch.style.cssText =
				"width:100%;background:var(--bg-elev);color:var(--text);border:1px solid var(--border);" +
				"border-radius:8px;padding:7px 11px;font-size:12.5px;outline:none;box-sizing:border-box;";

			const recentList = document.createElement("div");
			recentList.style.cssText = "display:grid;grid-template-columns:repeat(auto-fill,minmax(320px,1fr));gap:8px;";

			recentSection.append(recentHeader, recentSearch, recentList);

			container.append(header, firstLoginCard, appsSection, recentSection);
			el.append(container);
			let disposed = false;
			let lastState: any = null;

			const isSessionPinned = (id: string): boolean => {
				const exts = sh && typeof sh.getSessionSidebarExts === "function" ? sh.getSessionSidebarExts() : [];
				for (const ext of exts) {
					if (typeof ext.isPinned === "function" && ext.isPinned(id)) return true;
				}
				return false;
			};
			const formatSessionLabel = (s: any): string => {
				const raw = String(s.title || "").trim();
				const isUUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
				if (raw && !isUUID.test(raw)) return raw;
				const shortId = String(s.id || raw || "session").slice(0, 8);
				return s.project ? (s.project + " · " + shortId) : ("Session " + shortId);
			};

			const renderRecent = (st: any) => {
				if (disposed) return;
				lastState = st;
				recentList.innerHTML = "";
				const q = recentSearch.value.trim().toLowerCase();
				const items: Array<{ id: string; label: string; meta: string; searchText: string; pinned: boolean; onClick: () => void }> = [];
				const models = Array.isArray(st?.models) ? st.models : [];
				firstLoginCard.style.display = models.length === 0 ? "flex" : "none";
				const dur = Array.isArray(st?.durableConversations) ? st.durableConversations : [];
				for (const c of dur) {
					const cid = String(c.id || "");
					const label = (c.title && String(c.title).trim()) || ("Durable " + cid.slice(0, 8));
					const meta = "Durable · " + (c.entryCount || 0) + " entries";
					items.push({
						id: cid,
						label,
						meta,
						searchText: (label + " " + meta + " " + cid).toLowerCase(),
						pinned: isSessionPinned(cid),
						onClick: () => {
							if (sh && typeof sh.selectDurableConversation === "function") {
								void sh.selectDurableConversation(c);
							}
						},
					});
				}
				const sess = Array.isArray(st?.sessions) ? st.sessions : [];
				for (const s of sess) {
					const sid = String(s.id || "");
					const label = formatSessionLabel(s);
					const meta = (s.harness || "pig") + (s.project ? " · " + s.project : "");
					items.push({
						id: sid,
						label,
						meta,
						searchText: (label + " " + meta + " " + sid + " " + String(s.cwd || "")).toLowerCase(),
						pinned: isSessionPinned(sid),
						onClick: () => {
							if (sh && typeof sh.selectSession === "function") {
								void sh.selectSession(s);
							}
						},
					});
				}
				items.sort((a, b) => (b.pinned ? 1 : 0) - (a.pinned ? 1 : 0));
				const filtered = q ? items.filter((item) => item.searchText.includes(q)) : items;
				recentSection.style.display = "flex";
				if (filtered.length === 0) {
					const empty = document.createElement("div");
					empty.textContent = q ? "No matching sessions." : "No recent sessions yet.";
					empty.style.cssText = "padding:8px 4px;font-size:12.5px;color:var(--text-muted);";
					recentList.append(empty);
					return;
				}
				for (const item of filtered.slice(0, 8)) {
					const row = document.createElement("button");
					row.type = "button";
					row.className = "pig-roam-recent-row";
					row.style.cssText =
						"display:flex;align-items:center;justify-content:space-between;gap:10px;text-align:left;" +
						"padding:10px 12px;border-radius:10px;cursor:pointer;" +
						"background:var(--bg-elev);border:1px solid " + (item.pinned ? "var(--accent-soft)" : "transparent") + ";color:var(--text);min-width:0;";
					const leftWrap = document.createElement("span");
					leftWrap.style.cssText = "display:flex;align-items:center;gap:6px;min-width:0;flex:1;";
					if (item.pinned) {
						const star = document.createElement("span");
						star.textContent = "★";
						star.title = "Pinned session";
						star.style.cssText = "color:var(--accent);font-size:12px;flex-shrink:0;";
						leftWrap.append(star);
					}
					const titleSpan = document.createElement("span");
					titleSpan.textContent = item.label;
					titleSpan.style.cssText =
						"font-size:13px;font-weight:500;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;flex:1;";
					leftWrap.append(titleSpan);
					const metaSpan = document.createElement("span");
					metaSpan.textContent = item.meta;
					metaSpan.style.cssText = "font-size:11.5px;color:var(--text-muted);flex-shrink:0;";
					row.append(leftWrap, metaSpan);
					row.onclick = item.onClick;
					recentList.append(row);
				}
			};

			recentSearch.oninput = () => {
				renderRecent(lastState || (sh && typeof sh.getState === "function" ? sh.getState() : null));
			};
			const syncRuntime = (rt: any) => {
				if (disposed || !rt) return;
				const chordTxt = rt.chordActive ? "Chord live" : "Chord offline";
				const durTxt = rt.durableActive ? "Durable SQLite" : "Durable offline";
				const pluginCount = Array.isArray(rt.plugins) ? rt.plugins.length : 20;
				statusEl.textContent = "PiG · " + chordTxt + " · " + durTxt + " · " + pluginCount + " plugins";
			};

			if (sh && typeof sh.getState === "function") {
				const st = sh.getState();
				syncRuntime(st.runtime);
				renderRecent(st);
			}
			const unsub = sh && typeof sh.subscribe === "function"
				? sh.subscribe((st: any) => {
					syncRuntime(st.runtime);
					renderRecent(st);
				})
				: undefined;

			const loadRuntime = async () => {
				try {
					const rt = sh && typeof sh.apiFetch === "function"
						? await sh.apiFetch("/api/runtime")
						: await fetch("/api/runtime").then((r) => r.json());
					syncRuntime(rt);
				} catch {}
			};
			void loadRuntime();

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
// 4. @pig-roam/sessions (upstream apps/p4/plugins/sessions)
// ---------------------------------------------------------------------------

const p4SessionsServerTS = `import { constant, defineFacet, local, num, str } from "@pig-roam/app/v1";

export const SessionsIndex = local("pig-roam.sessions.index", {
	version: 1,
	params: {},
	members: {
		source: str(),
		harnesses: str(),
		status: str(),
		count: num(),
	},
});

export default defineFacet((host) => {
	host.serve(SessionsIndex, () => ({
		source: constant("unified-readonly"),
		harnesses: constant("pig,codex,dsh,codewhale,opencode"),
		status: constant("ready"),
		count: constant(0),
	}));
});
`

const p4SessionsWebTS = `import {
	apiFetch,
	createActionError,
	createNotAvailable,
	createRenameField,
	createSessionMark,
	defineFacet,
	getShell,
	openCodingSettingsScreen,
	openSheetFrame,
	registerMoveOption,
	registerPluginTitle,
	registerThingKindTitle,
	registerThingMakeStep,
	registerThingSettingsPart,
	registerTranslations,
	registerView,
	registerWorkspaceKindTitle,
	renderDefaultsMake,
	renderDefaultsSettings,
} from "@pig-roam/app/v1/web";

registerPluginTitle("p4.sessions", "Sessions");
registerThingKindTitle("p4.sessions.agent", "Agent");
registerThingKindTitle("p4.sessions.defaults", "Session defaults");
registerWorkspaceKindTitle("p4.sessions.session", "Session");
registerThingSettingsPart("p4.sessions.defaults", renderDefaultsSettings);
registerThingMakeStep("p4.sessions.defaults", renderDefaultsMake);
registerTranslations({
	namespace: "p4.sessions",
	locale: "en",
	messages: {
		"sessions.plugin": "Sessions",
		"sessions.agentTitle": "Agent",
		"sessions.defaultsTitle": "Session defaults",
		"sessions.defaultsNote": "What new sessions here start with.",
		"sessions.sessionTitle": "Session",
		"sessions.fixedLine": "Part of this session: it can't be removed or moved.",
		"sessions.tickRead": "Read",
		"sessions.tickSend": "Send",
		"sessions.tickStop": "Stop",
		"sessions.tickConfigure": "Configure",
		"sessions.tickArchive": "Archive subagents",
		"sessions.tickEdit": "Edit",
		"sessions.noModel": "No model",
		"sessions.folderRow": "Folder",
		"sessions.whereItWorks": "Where it works",
		"sessions.thisDevice": "This device",
		"sessions.shared": "Shared with people here",
		"sessions.notFullPath": "The folder must be a full path.",
		"sessions.markFailed": "Failed",
		"sessions.markUnread": "Unread",
		"sessions.markWorking": "Working",
		"sessions.save": "Save",
		"sessions.followFolder": "Work in the new place's folder",
	},
});

registerMoveOption({
	plugin: "p4.sessions",
	kinds: ["p4.sessions.session"],
	async offer(args) {
		try {
			const qs = new URLSearchParams({ workspace: args.workspace, to: args.to });
			const res = await apiFetch<any>("/api/things/workspaces/follow-folder?" + qs.toString());
			const off = res?.offer;
			if (!off || !off.offered) return undefined;
			return {
				key: off.key || "followFolder",
				label: off.label || "Work in the new place's folder",
				byDefault: true,
				async run() {
					await apiFetch("/api/things/workspaces/follow-folder", {
						method: "POST",
						body: JSON.stringify({ workspace: args.workspace, to: args.to }),
					});
				},
			};
		} catch {
			return undefined;
		}
	},
});

interface SessionItem {
	id: string;
	harness: string;
	title: string;
	cwd: string;
	project: string;
	filePath: string;
	updatedAt: string;
	resumable: boolean;
}

interface SessionGroup {
	cwd: string;
	project: string;
	sessions: SessionItem[];
}

interface DurableConvItem {
	id: string;
	parentId?: string;
	forkEntryId?: string;
	entryCount: number;
	createdAt?: string;
	updatedAt?: string;
	title?: string;
	active?: boolean;
	pinned?: boolean;
	archived?: boolean;
}
const HARNESS_BADGES: Record<string, { label: string; color: string }> = {
	pig: { label: "PiG", color: "#25c99b" },
	codex: { label: "Codex", color: "#10b981" },
	dsh: { label: "DSH", color: "#6366f1" },
	codewhale: { label: "CodeWhale", color: "#0ea5e9" },
	opencode: { label: "OpenCode", color: "#f59e0b" },
};
let persistedSessionFilter = "";
export default defineFacet(() => {
	return registerView({
		id: "pig-roam.sessions.rail",
		slot: "sidebar",
		title: "Sessions",
		order: 10,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const header = document.createElement("div");
			header.style.cssText =
				"display:flex;align-items:center;justify-content:space-between;gap:8px;" +
				"padding:10px 12px;border-bottom:1px solid var(--border);";

			const heading = document.createElement("span");
			heading.textContent = "Sessions";
			heading.style.cssText = "font-size:12px;font-weight:700;text-transform:uppercase;letter-spacing:0.05em;color:var(--text-dim);";

			const newBtn = document.createElement("button");
			newBtn.type = "button";
			newBtn.textContent = "+ New";
			newBtn.style.cssText =
				"background:var(--accent);color:var(--on-accent);border:0;border-radius:7px;" +
				"padding:4px 10px;font-size:12px;font-weight:600;cursor:pointer;";
			newBtn.onclick = () => {
				if (sh && typeof sh.setState === "function") {
					sh.setState({
						activeDurableId: null,
						activeSessionId: null,
						activeSessionPath: null,
						activeSessionTitle: null,
						messages: [],
						activeRoute: "coding",
					});
				}
				window.dispatchEvent(new CustomEvent("pig-roam:session-clear"));
			};
			const headActions = document.createElement("div");
			headActions.className = "pg-coding-btn-row";
			const defaultsBtn = document.createElement("button");
			defaultsBtn.type = "button";
			defaultsBtn.className = "pg-btn-secondary";
			defaultsBtn.dataset.sessionsDefaultsTrigger = "";
			defaultsBtn.textContent = "Defaults";
			defaultsBtn.title = "Session defaults & level settings";
			defaultsBtn.onclick = () => {
				openCodingSettingsScreen("", defaultsBtn);
			};
			headActions.append(defaultsBtn, newBtn);
			header.append(heading, headActions);

			const searchWrap = document.createElement("div");
			searchWrap.style.cssText =
				"display:flex;align-items:center;gap:6px;padding:8px 10px;border-bottom:1px solid var(--border);";
			const search = document.createElement("input");
			search.type = "search";
			search.placeholder = "Filter sessions...";
			search.value = persistedSessionFilter;
			search.setAttribute("aria-label", "Filter sessions");
			search.style.cssText =
				"flex:1;min-width:0;background:var(--bg);color:var(--text);border:1px solid var(--border);" +
				"border-radius:8px;padding:6px 9px;font-size:12.5px;outline:none;";
			searchWrap.append(search);
			const list = document.createElement("div");
			list.style.cssText = "flex:1;overflow-y:auto;padding:8px;";

			el.append(header, searchWrap, list);

			let groups: SessionGroup[] = [];
			let durableConvs: DurableConvItem[] = (sh && typeof sh.getState === "function" && Array.isArray(sh.getState().durableConversations))
				? sh.getState().durableConversations
				: [];
			let activeID = (sh && typeof sh.getState === "function" && sh.getState().activeSessionId) || "";
			let activeDurableID = (sh && typeof sh.getState === "function" && sh.getState().activeDurableId) || "";
			let shellStreaming = Boolean(sh && typeof sh.getState === "function" && sh.getState().streaming);
			const liveRunStates = new Map<string, { working?: boolean; status?: string; error?: string }>();
			const getSessionMarkInput = (sid: string, fallbackActive = false) => {
				const act = activeSessions.find((x) => x.id === sid);
				const live = liveRunStates.get(sid);
				const isCurrent = Boolean(sid && ((activeDurableID && activeDurableID === sid) || (!activeDurableID && activeID === sid)));
				const working = Boolean((live && live.working) || (act && act.status === "working") || (shellStreaming && isCurrent));
				const failed = Boolean((live && live.status === "error") || (act && act.status === "failed"));
				const error = live?.error || "";
				const unread = Boolean(act && act.status === "unread");
				return {
					working,
					failed,
					error,
					unread,
					active: fallbackActive || Boolean(act && act.status === "active"),
					status: live?.status || act?.status,
				};
			};
			const collapsedGroups = new Set<string>();
			interface CodingProjectItem {
				id: string;
				name: string;
				folder: string;
				model?: string;
				machine?: string;
				parent?: string;
			}
			let codingProjects: CodingProjectItem[] = [];
			const loadCodingProjects = async () => {
				try {
					const res = sh && typeof sh.apiFetch === "function"
						? await sh.apiFetch("/api/coding/projects")
						: await fetch("/api/coding/projects").then((r) => r.json());
					if (disposed || !res) return;
					codingProjects = Array.isArray(res.projects) ? res.projects : [];
					renderList();
				} catch {}
			};
			interface ActiveSessionItem {
				id: string;
				title: string;
				status: string;
				touchedAt: number;
				answeredAt?: number;
			}
			let activeSessions: ActiveSessionItem[] = [];
			let activeMoreAfter = false;
			const loadActiveSessions = async (offset = 0, append = false) => {
				try {
					const url = "/api/coding/active-sessions?limit=20&offset=" + offset;
					const res = sh && typeof sh.apiFetch === "function"
						? await sh.apiFetch(url)
						: await fetch(url).then((r) => r.json());
					if (disposed || !res) return;
					const rows: ActiveSessionItem[] = Array.isArray(res.rows) ? res.rows : [];
					activeSessions = append ? [...activeSessions, ...rows] : rows;
					activeMoreAfter = Boolean(res.moreAfter);
					renderList();
				} catch {}
			};
			const markConversationRead = async (convId: string, answeredAt: number) => {
				if (!convId || !answeredAt || answeredAt <= 0) return;
				try {
					const body = JSON.stringify({ conversationId: convId, answeredAt });
					if (sh && typeof sh.apiFetch === "function") {
						await sh.apiFetch("/api/coding/read-at", { method: "POST", body });
					} else {
						await fetch("/api/coding/read-at", { method: "POST", headers: { "Content-Type": "application/json" }, body });
					}
					activeSessions = activeSessions.filter((a) => a.id !== convId);
					renderList();
				} catch {}
			};
			// Upstream apps/p4/plugins/coding/new-project.tsx:19-69 & project-make.tsx:28-112.
			const openNewProjectSheet = (triggerEl: HTMLElement | null) => {
				const wrap = document.createElement("div");
				wrap.dataset.codingNewProjectSheet = "";
				const form = document.createElement("form");
				form.className = "pg-form-stack";
				form.dataset.codingProjectMake = "";

				const nameField = document.createElement("div");
				nameField.className = "pg-form-field";
				const nameLbl = document.createElement("label");
				nameLbl.className = "pg-form-label";
				nameLbl.textContent = "Name";
				const nameInput = document.createElement("input");
				nameInput.type = "text";
				nameInput.className = "pg-form-input";
				nameInput.dataset.codingProjectName = "";
				nameInput.setAttribute("aria-label", "Name");
				const nameDesc = document.createElement("span");
				nameDesc.className = "pg-form-desc";
				nameDesc.textContent = "A name is needed.";
				nameField.append(nameLbl, nameInput, nameDesc);

				const folderField = document.createElement("div");
				folderField.className = "pg-form-field";
				const folderLbl = document.createElement("label");
				folderLbl.className = "pg-form-label";
				folderLbl.textContent = "Folder";
				const folderInput = document.createElement("input");
				folderInput.type = "text";
				folderInput.className = "pg-form-input";
				folderInput.dataset.codingFolder = "";
				const isAbsFolderPath = (p: string): boolean => {
					const s = (p || "").trim();
					if (!s) return false;
					if (s.startsWith("/")) return !s.startsWith("//");
					return /^[A-Za-z]:[\\/]/.test(s);
				};
				const curCwd = (sh && typeof sh.getState === "function" && sh.getState()?.cwd) || "";
				const looksWindows = typeof curCwd === "string" && /^[A-Za-z]:[\\/]/.test(curCwd);
				folderInput.placeholder = looksWindows ? "C:\\Users\\you\\project" : "/home/you/project";
				folderInput.setAttribute("aria-label", "Folder");
				if (typeof curCwd === "string" && isAbsFolderPath(curCwd)) {
					folderInput.value = curCwd;
				}
				const folderDesc = document.createElement("span");
				folderDesc.className = "pg-form-desc";
				folderDesc.textContent = looksWindows ? "A full path is required." : "A full path, starting with /.";
				folderField.append(folderLbl, folderInput, folderDesc);

				const submitBtn = document.createElement("button");
				submitBtn.type = "submit";
				submitBtn.className = "pg-btn-primary";
				submitBtn.textContent = "Make";
				const errBox = createActionError();
				let pending = false;
				const syncReady = () => {
					const named = nameInput.value.trim() !== "";
					const full = isAbsFolderPath(folderInput.value);
					nameDesc.hidden = named;
					folderDesc.hidden = full;
					submitBtn.disabled = !named || !full || pending;
				};
				nameInput.oninput = syncReady;
				folderInput.oninput = syncReady;
				syncReady();

				form.append(nameField, folderField, submitBtn, errBox.el);
				wrap.append(form);
				const sheet = openSheetFrame({
					title: "New project",
					children: wrap,
					triggerEl,
					onClose: () => {},
				});
				form.onsubmit = async (ev: SubmitEvent) => {
					ev.preventDefault();
					if (submitBtn.disabled) return;
					pending = true;
					errBox.clear();
					syncReady();
					try {
						const payload = { name: nameInput.value.trim(), folder: folderInput.value.trim() };
						const res = sh && typeof sh.apiFetch === "function"
							? await sh.apiFetch("/api/coding/projects", { method: "POST", body: JSON.stringify(payload) })
							: await fetch("/api/coding/projects", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload) }).then(async (r) => {
								const j = await r.json().catch(() => ({}));
								if (!r.ok) throw new Error(j.error || ("HTTP " + r.status));
								return j;
							});
						if (res && res.project) {
							codingProjects = [...codingProjects, res.project];
							renderList();
							sheet.close();
							if (sh && typeof sh.selectWorkspace === "function" && res.project.folder) {
								void sh.selectWorkspace(res.project.folder);
							}
						}
					} catch (err: any) {
						errBox.set(err?.message ? String(err.message) : String(err));
					} finally {
						pending = false;
						syncReady();
					}
				};
			};

			// Upstream apps/p4/plugins/coding/project-screen.tsx:20-55.
			const openProjectSheet = async (proj: CodingProjectItem, triggerEl: HTMLElement | null) => {
				const wrap = document.createElement("div");
				wrap.className = "pg-project-screen";
				wrap.dataset.codingProject = proj.id;
				try {
					const res = sh && typeof sh.apiFetch === "function"
						? await sh.apiFetch("/api/coding/projects/" + encodeURIComponent(proj.id))
						: await fetch("/api/coding/projects/" + encodeURIComponent(proj.id)).then(async (r) => {
							if (!r.ok) throw Object.assign(new Error("Not available"), { status: r.status });
							return r.json();
						});
					const live: CodingProjectItem = (res && res.project) || proj;
					const folderEl = document.createElement("p");
					folderEl.className = "pg-project-folder";
					folderEl.dataset.codingProjectFolder = "";
					folderEl.textContent = live.folder ? ("Folder: " + live.folder) : "No folder of its own";

					const rename = createRenameField({
						name: live.name,
						onRename: async (nextName: string) => {
							const patched = sh && typeof sh.apiFetch === "function"
								? await sh.apiFetch("/api/coding/projects/" + encodeURIComponent(live.id), { method: "PATCH", body: JSON.stringify({ name: nextName }) })
								: await fetch("/api/coding/projects/" + encodeURIComponent(live.id), { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: nextName }) }).then(async (r) => {
									const j = await r.json().catch(() => ({}));
									if (!r.ok) throw new Error(j.error || ("HTTP " + r.status));
									return j;
								});
							if (patched && patched.project) {
								codingProjects = codingProjects.map((p) => p.id === live.id ? patched.project : p);
								renderList();
							}
						},
					});

					const actions = document.createElement("div");
					actions.className = "pg-project-actions";
					const newSessBtn = document.createElement("button");
					newSessBtn.type = "button";
					newSessBtn.className = "pg-btn-primary";
					newSessBtn.dataset.codingNewSession = "";
					newSessBtn.textContent = "New session";
					const settingsBtn = document.createElement("button");
					settingsBtn.type = "button";
					settingsBtn.className = "pg-btn-secondary";
					settingsBtn.dataset.codingProjectSettings = live.id;
					settingsBtn.textContent = "Settings";
					settingsBtn.onclick = () => openCodingSettingsScreen(live.id, settingsBtn, () => { void loadCodingProjects(); });
					const archiveBtn = document.createElement("button");
					archiveBtn.type = "button";
					archiveBtn.className = "pg-btn-danger";
					archiveBtn.textContent = "Archive";
					const errBox = createActionError();
					actions.append(newSessBtn, settingsBtn, archiveBtn);
					wrap.append(folderEl, rename.el, actions, errBox.el);
					const sheet = openSheetFrame({ title: live.name, children: wrap, triggerEl, onClose: () => {} });
					newSessBtn.onclick = async () => {
						newSessBtn.disabled = true;
						errBox.clear();
						try {
							if (sh && typeof sh.createDurableConversation === "function") {
								await sh.createDurableConversation({ title: live.name + " session", cwd: live.folder });
							}
							sheet.close();
						} catch (err: any) {
							errBox.set(err?.message ? String(err.message) : String(err));
							newSessBtn.disabled = false;
						}
					};
					archiveBtn.onclick = async () => {
						archiveBtn.disabled = true;
						errBox.clear();
						try {
							if (sh && typeof sh.apiFetch === "function") {
								await sh.apiFetch("/api/coding/projects/" + encodeURIComponent(live.id), { method: "DELETE" });
							} else {
								const r = await fetch("/api/coding/projects/" + encodeURIComponent(live.id), { method: "DELETE" });
								if (!r.ok) throw new Error("HTTP " + r.status);
							}
							codingProjects = codingProjects.filter((p) => p.id !== live.id);
							renderList();
							sheet.close();
						} catch (err: any) {
							errBox.set(err?.message ? String(err.message) : String(err));
							archiveBtn.disabled = false;
						}
					};
				} catch {
					wrap.dataset.codingEmpty = "not-available";
					wrap.append(createNotAvailable());
					openSheetFrame({ title: "Not available", children: wrap, triggerEl, onClose: () => {} });
				}
			};
			let disposed = false;
			const sidebarExts = () => (sh && typeof sh.getSessionSidebarExts === "function" ? sh.getSessionSidebarExts() : []);
			const isPinnedByExt = (sessionId: string): boolean => {
				for (const ext of sidebarExts()) {
					if (typeof ext.isPinned === "function" && ext.isPinned(sessionId)) return true;
				}
				return false;
			};
			const searchExtHandles: Array<{ updateCount?: (shown: number, total: number, query: string) => void; dispose?: () => void }> = [];
			const mountSearchExts = () => {
				for (const h of searchExtHandles.splice(0)) {
					try { if (typeof h.dispose === "function") h.dispose(); } catch {}
				}
				for (const ext of sidebarExts()) {
					if (typeof ext.decorateSearch === "function") {
						try {
							const handle = ext.decorateSearch(searchWrap, search, () => renderList());
							if (handle) searchExtHandles.push(handle);
						} catch {}
					}
				}
			};
			const formatSessionTitle = (s: SessionItem): string => {
				const raw = (s.title || "").trim();
				const isUUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
				if (raw && !isUUID.test(raw)) return raw;
				const shortId = (s.id || raw || "session").slice(0, 8);
				return s.project ? (s.project + " · " + shortId) : ("Session " + shortId);
			};

			const formatDurableTitle = (c: DurableConvItem): string => {
				const raw = (c.title || "").trim();
				if (raw) return raw;
				return "Durable " + (c.id || "").slice(0, 8);
			};

			const openDurable = async (c: DurableConvItem) => {
				activeDurableID = c.id;
				activeID = c.id;
				renderList();
				window.dispatchEvent(new CustomEvent("pig-roam:close-drawer"));
				if (sh && typeof sh.selectDurableConversation === "function") {
					await sh.selectDurableConversation(c);
					const ts = typeof c.updatedAt === "number" ? c.updatedAt : Date.parse(String(c.updatedAt || ""));
					if (Number.isFinite(ts) && ts > 0) void markConversationRead(c.id, ts);
					return;
				}
				const title = formatDurableTitle(c);
				if (sh && typeof sh.setState === "function") {
					sh.setState({
						activeDurableId: c.id,
						activeSessionId: c.id,
						activeSessionPath: null,
						activeSessionTitle: title,
						activeRoute: "coding",
					});
				}
				try {
					const res = sh && typeof sh.apiFetch === "function"
						? await sh.apiFetch("/api/durable/conversations/" + encodeURIComponent(c.id) + "/entries")
						: await fetch("/api/durable/conversations/" + encodeURIComponent(c.id) + "/entries").then((r) => r.json());
					const entries = Array.isArray(res?.entries) ? res.entries : [];
					window.dispatchEvent(new CustomEvent("pig-roam:session-loaded", {
						detail: {
							session: { id: c.id, harness: "pig", title, durable: true },
							durableConversationId: c.id,
							messages: entries.map((e: any) => ({ ...e, entryId: e.id })),
						},
					}));
				} catch {}
			};

			const createDurable = async (btn: HTMLButtonElement) => {
				btn.disabled = true;
				const prevLabel = btn.textContent || "+ Durable";
				btn.textContent = "Creating...";
				try {
					if (sh && typeof sh.createDurableConversation === "function") {
						await sh.createDurableConversation();
						const st = sh.getState();
						if (Array.isArray(st?.durableConversations)) {
							durableConvs = st.durableConversations;
						}
					} else {
						const res = await fetch("/api/durable/conversations", {
							method: "POST",
							headers: { "Content-Type": "application/json" },
							body: JSON.stringify({}),
						}).then((r) => r.json());
						await loadDurable();
						const conv = res?.conversation || (res?.id ? res : null);
						if (conv && conv.id) {
							await openDurable(conv);
						}
					}
				} finally {
					btn.disabled = false;
					btn.textContent = prevLabel;
				}
			};

			const renderList = () => {
				if (disposed) return;
				const q = search.value.trim().toLowerCase();
				list.innerHTML = "";
				let shown = 0;
				let totalSessions = durableConvs.length;
				for (const g of groups) {
					totalSessions += Array.isArray(g.sessions) ? g.sessions.length : 0;
				}
				// Durable Conversations section at top of sidebar
				const durSection = document.createElement("div");
				durSection.style.cssText =
					"margin-bottom:12px;padding-bottom:10px;border-bottom:1px solid var(--border);";

				const durHeader = document.createElement("div");
				durHeader.style.cssText =
					"display:flex;align-items:center;justify-content:space-between;gap:6px;padding:2px 6px 6px;";

				const durTitle = document.createElement("span");
				durTitle.textContent = "Durable";
				durTitle.style.cssText =
					"font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:0.05em;color:var(--accent);";

				const newDurBtn = document.createElement("button");
				newDurBtn.type = "button";
				newDurBtn.textContent = "+ Durable";
				newDurBtn.title = "Create a new Durable SQLite conversation";
				newDurBtn.style.cssText =
					"background:var(--accent-soft);color:var(--accent);border:1px solid var(--accent);" +
					"border-radius:6px;padding:2px 7px;font-size:11px;font-weight:600;cursor:pointer;";
				newDurBtn.onclick = () => {
					void createDurable(newDurBtn);
				};

				durHeader.append(durTitle, newDurBtn);
				durSection.append(durHeader);
				// Active sessions section (upstream apps/p4/plugins/coding/rail-active.tsx:24-77).
				if (activeSessions.length > 0 && !q) {
					const actSection = document.createElement("div");
					actSection.dataset.codingActive = "";
					actSection.style.cssText = "margin-bottom:10px;padding-bottom:8px;border-bottom:1px solid var(--border);";
					const actLabel = document.createElement("div");
					actLabel.textContent = "Active";
					actLabel.style.cssText = "font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:0.05em;color:var(--text-dim);padding:2px 6px 6px;";
					actSection.append(actLabel);
					for (const a of activeSessions) {
						const aBtn = document.createElement("button");
						aBtn.type = "button";
						aBtn.dataset.codingActiveOpen = "";
						aBtn.dataset.codingActiveRow = a.id;
						const isSel = activeDurableID === a.id;
						if (isSel) aBtn.setAttribute("aria-current", "page");
						aBtn.style.cssText =
							"width:100%;display:flex;align-items:center;gap:6px;text-align:left;padding:5px 8px;margin-bottom:2px;" +
							"border:0;border-radius:7px;cursor:pointer;background:" + (isSel ? "var(--accent-soft)" : "transparent") + ";" +
							"color:var(--text);font-size:12.5px;" + (a.status === "unread" ? "font-weight:700;" : "font-weight:500;");
						const mark = createSessionMark(getSessionMarkInput(a.id, true));
						const label = document.createElement("span");
						label.textContent = a.title || ("Durable " + a.id.slice(0, 8));
						label.style.cssText = "overflow:hidden;text-overflow:ellipsis;white-space:nowrap;flex:1;";
						aBtn.append(mark.el, label);
						aBtn.onclick = () => {
							const found = durableConvs.find((d) => d.id === a.id) || { id: a.id, title: a.title, entryCount: 1, updatedAt: String(a.touchedAt) };
							void openDurable(found);
							if (a.answeredAt) void markConversationRead(a.id, a.answeredAt);
						};
						actSection.append(aBtn);
					}
					if (activeMoreAfter) {
						const moreBtn = document.createElement("button");
						moreBtn.type = "button";
						moreBtn.textContent = "More";
						moreBtn.style.cssText = "border:0;background:transparent;color:var(--accent);font-size:12px;font-weight:600;cursor:pointer;padding:4px 8px;";
						moreBtn.onclick = () => { void loadActiveSessions(activeSessions.length, true); };
						actSection.append(moreBtn);
					}
					list.append(actSection);
				}
				// Projects section (upstream apps/p4/plugins/coding/rail-level.tsx, new-project.tsx, project-screen.tsx).
				const projSection = document.createElement("div");
				projSection.style.cssText = "margin-bottom:10px;padding-bottom:8px;border-bottom:1px solid var(--border);";
				const projHeader = document.createElement("div");
				projHeader.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:6px;padding:2px 6px 6px;";
				const projTitle = document.createElement("span");
				projTitle.textContent = "Projects";
				projTitle.style.cssText = "font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:0.05em;color:var(--text-dim);";
				const newProjBtn = document.createElement("button");
				newProjBtn.type = "button";
				newProjBtn.dataset.codingNewProject = "";
				newProjBtn.textContent = "+ Project";
				newProjBtn.title = "New project";
				newProjBtn.style.cssText =
					"background:transparent;color:var(--text-muted);border:1px solid var(--border);" +
					"border-radius:6px;padding:2px 7px;font-size:11px;font-weight:600;cursor:pointer;";
				newProjBtn.onclick = () => openNewProjectSheet(newProjBtn);
				projHeader.append(projTitle, newProjBtn);
				projSection.append(projHeader);
				const matchingProjects = codingProjects.filter((p) => !q || p.name.toLowerCase().includes(q) || p.folder.toLowerCase().includes(q));
				for (const p of matchingProjects) {
					const prow = document.createElement("a");
					prow.href = "?route=coding&project=" + encodeURIComponent(p.id);
					prow.dataset.codingRow = p.id;
					prow.style.cssText =
						"display:flex;align-items:center;justify-content:space-between;gap:6px;padding:5px 8px;" +
						"margin-bottom:2px;border-radius:7px;color:var(--text);text-decoration:none;font-size:12.5px;";
					const pname = document.createElement("span");
					pname.textContent = p.name;
					pname.style.cssText = "overflow:hidden;text-overflow:ellipsis;white-space:nowrap;flex:1;";
					prow.append(pname);
					// Upstream apps/p4/plugins/coding/rail-row.tsx:26-34: plain click navigates in-app, modifier click opens new tab.
					prow.onclick = (ev: MouseEvent) => {
						if (ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey || ev.button !== 0) return;
						ev.preventDefault();
						void openProjectSheet(p, prow);
					};
					projSection.append(prow);
				}
				if (matchingProjects.length > 0 || !q) {
					list.append(projSection);
				}

				const matchingDur = durableConvs.filter((c) => {
					if (!q) return true;
					return (
						(c.title || "").toLowerCase().includes(q) ||
						(c.id || "").toLowerCase().includes(q) ||
						"durable".includes(q) ||
						(c.parentId ? "fork".includes(q) : false)
					);
				});

				if (matchingDur.length === 0) {
					const emptyDur = document.createElement("div");
					emptyDur.textContent = q ? "No matching durable conversations." : "No durable conversations yet.";
					emptyDur.style.cssText = "padding:4px 8px;font-size:11.5px;color:var(--text-dim);";
					durSection.append(emptyDur);
				} else {
					const byId = new Map<string, DurableConvItem>();
					const childrenByParent = new Map<string, DurableConvItem[]>();
					for (const c of matchingDur) {
						byId.set(c.id, c);
					}
					for (const c of matchingDur) {
						if (c.parentId && byId.has(c.parentId)) {
							const kids = childrenByParent.get(c.parentId);
							if (kids) {
								kids.push(c);
							} else {
								childrenByParent.set(c.parentId, [c]);
							}
						}
					}
					const orderedDur: Array<{ conv: DurableConvItem; depth: number }> = [];
					const visited = new Set<string>();
					const visitDur = (item: DurableConvItem, depth: number) => {
						if (visited.has(item.id)) return;
						visited.add(item.id);
						orderedDur.push({ conv: item, depth });
						const kids = childrenByParent.get(item.id);
						if (kids) {
							for (const child of kids) {
								visitDur(child, depth + 1);
							}
						}
					};
					for (const c of matchingDur) {
						if (!c.parentId || !byId.has(c.parentId)) {
							visitDur(c, 0);
						}
					}
					for (const c of matchingDur) {
						if (!visited.has(c.id)) {
							visitDur(c, 0);
						}
					}

					const sortedDur = [...orderedDur].sort((a, b) => {
						const ap = a.conv.pinned ? 1 : 0;
						const bp = b.conv.pinned ? 1 : 0;
						return bp - ap;
					});
					for (const { conv: c, depth } of sortedDur) {
						shown++;
						const rowWrap = document.createElement("div");
						rowWrap.className = "pg-rail-row-wrap";
						rowWrap.dataset.codingSessionRow = c.id;
						if (c.pinned) rowWrap.dataset.pinned = "true";
						const isActive = activeDurableID !== "" && activeDurableID === c.id;
						const indentPx = Math.min(depth, 4) * 14;
						rowWrap.style.cssText =
							"width:" + (indentPx > 0 ? ("calc(100% - " + indentPx + "px)") : "100%") + ";" +
							(indentPx > 0 ? ("margin-left:" + indentPx + "px;") : "") +
							"display:flex;align-items:center;justify-content:space-between;gap:4px;" +
							"padding:5px 6px;margin-bottom:3px;border-radius:8px;" +
							"border:1px solid " + (isActive ? "var(--accent)" : "transparent") + ";" +
							"background:" + (isActive ? "var(--accent-soft)" : "transparent") + ";color:var(--text);";

						const row = document.createElement("button");
						row.type = "button";
						row.style.cssText =
							"flex:1;min-width:0;display:flex;align-items:center;gap:5px;text-align:left;" +
							"padding:2px;border:0;background:transparent;color:inherit;cursor:pointer;overflow:hidden;";

						const mark = createSessionMark(getSessionMarkInput(c.id, Boolean(c.active || isActive)));
						row.append(mark.el);

						if (c.pinned) {
							const pinMark = document.createElement("span");
							pinMark.textContent = "★";
							pinMark.title = "Pinned";
							pinMark.style.cssText = "font-size:11px;color:var(--accent);flex-shrink:0;";
							row.append(pinMark);
						}
						if (c.parentId) {
							const forkTag = document.createElement("span");
							forkTag.textContent = depth > 0 ? "↳" : "↳ fork";
							forkTag.title = "Forked from " + c.parentId;
							forkTag.style.cssText =
								"font-size:" + (depth > 0 ? "12px" : "10px") + ";font-weight:700;" +
								"color:" + (isActive ? "var(--accent)" : "var(--text-dim)") + ";flex-shrink:0;";
							row.append(forkTag);
						}

						const labelText = formatDurableTitle(c);
						const titleSpan = document.createElement("span");
						titleSpan.textContent = labelText;
						titleSpan.title = labelText + " (" + c.id + ")";
						titleSpan.style.cssText =
							"font-size:13px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;flex:1;" +
							(isActive ? "font-weight:600;color:var(--accent);" : "");
						row.append(titleSpan);
						row.onclick = () => {
							void openDurable(c);
						};

						const actions = document.createElement("div");
						actions.className = "pg-rail-row-actions";

						const pinBtn = document.createElement("button");
						pinBtn.type = "button";
						pinBtn.className = "pg-rail-icon-btn" + (c.pinned ? " pinned" : "");
						pinBtn.textContent = c.pinned ? "★" : "☆";
						pinBtn.title = c.pinned ? "Unpin conversation" : "Pin conversation";
						pinBtn.setAttribute("aria-label", c.pinned ? "Unpin conversation" : "Pin conversation");
						pinBtn.onclick = async (ev: MouseEvent) => {
							ev.stopPropagation();
							const nextPinned = !c.pinned;
							try {
								await (sh && typeof sh.apiFetch === "function"
									? sh.apiFetch("/api/durable/conversations/" + encodeURIComponent(c.id) + "/pin", {
										method: "POST",
										body: JSON.stringify({ pinned: nextPinned }),
									})
									: fetch("/api/durable/conversations/" + encodeURIComponent(c.id) + "/pin", {
										method: "POST",
										headers: { "Content-Type": "application/json" },
										body: JSON.stringify({ pinned: nextPinned }),
									}).then((r) => { if (!r.ok) throw new Error("HTTP " + r.status); }));
								c.pinned = nextPinned;
								if (sh && typeof sh.getState === "function" && typeof sh.setState === "function") {
									const st = sh.getState() || {};
									const nextList = Array.isArray(st.durableConversations)
										? st.durableConversations.map((x: any) => x && x.id === c.id ? { ...x, pinned: nextPinned } : x)
										: st.durableConversations;
									sh.setState({ durableConversations: nextList });
								}
								renderList();
							} catch {}
						};

						const renBtn = document.createElement("button");
						renBtn.type = "button";
						renBtn.className = "pg-rail-icon-btn";
						renBtn.textContent = "✎";
						renBtn.title = "Rename conversation";
						renBtn.setAttribute("aria-label", "Rename conversation");
						renBtn.onclick = (ev: MouseEvent) => {
							ev.stopPropagation();
							const inp = document.createElement("input");
							inp.type = "text";
							inp.value = labelText;
							inp.setAttribute("aria-label", "Conversation title");
							inp.style.cssText =
								"flex:1;min-width:0;background:var(--bg);color:var(--text);border:1px solid var(--accent);" +
								"border-radius:5px;padding:2px 6px;font-size:12.5px;outline:none;";
							const commit = async () => {
								const nextTitle = inp.value.trim();
								if (!nextTitle || nextTitle === labelText) {
									renderList();
									return;
								}
								try {
									await (sh && typeof sh.apiFetch === "function"
										? sh.apiFetch("/api/durable/conversations/" + encodeURIComponent(c.id), {
											method: "PATCH",
											body: JSON.stringify({ title: nextTitle }),
										})
										: fetch("/api/durable/conversations/" + encodeURIComponent(c.id), {
											method: "PATCH",
											headers: { "Content-Type": "application/json" },
											body: JSON.stringify({ title: nextTitle }),
										}).then((r) => { if (!r.ok) throw new Error("HTTP " + r.status); }));
									c.title = nextTitle;
									if (sh && typeof sh.getState === "function" && typeof sh.setState === "function") {
										const st = sh.getState() || {};
										const nextList = Array.isArray(st.durableConversations)
											? st.durableConversations.map((x: any) => x && x.id === c.id ? { ...x, title: nextTitle } : x)
											: st.durableConversations;
										const patch: any = { durableConversations: nextList };
										if (st.activeDurableId === c.id) patch.activeSessionTitle = nextTitle;
										sh.setState(patch);
									}
								} catch {}
								renderList();
							};
							inp.onkeydown = (ke: KeyboardEvent) => {
								if (ke.key === "Enter") { ke.preventDefault(); void commit(); }
								else if (ke.key === "Escape") { ke.preventDefault(); renderList(); }
							};
							inp.onblur = () => { void commit(); };
							row.replaceWith(inp);
							inp.focus();
							inp.select();
						};

						let delArmed = false;
						const delBtn = document.createElement("button");
						delBtn.type = "button";
						delBtn.className = "pg-rail-icon-btn danger";
						delBtn.textContent = "×";
						delBtn.title = "Delete conversation";
						delBtn.setAttribute("aria-label", "Delete conversation");
						delBtn.onclick = async (ev: MouseEvent) => {
							ev.stopPropagation();
							if (!delArmed) {
								delArmed = true;
								delBtn.textContent = "Del?";
								delBtn.title = "Click again to confirm delete";
								window.setTimeout(() => {
									if (delArmed) {
										delArmed = false;
										delBtn.textContent = "×";
										delBtn.title = "Delete conversation";
									}
								}, 3000);
								return;
							}
							try {
								await (sh && typeof sh.apiFetch === "function"
									? sh.apiFetch("/api/durable/conversations/" + encodeURIComponent(c.id), { method: "DELETE" })
									: fetch("/api/durable/conversations/" + encodeURIComponent(c.id), { method: "DELETE" }).then((r) => { if (!r.ok) throw new Error("HTTP " + r.status); }));
								durableConvs = durableConvs.filter((x) => x.id !== c.id);
								if (sh && typeof sh.getState === "function" && typeof sh.setState === "function") {
									const st = sh.getState() || {};
									const patch: any = { durableConversations: durableConvs };
									if (st.activeDurableId === c.id) {
										patch.activeDurableId = null;
										patch.activeSessionId = null;
										patch.activeSessionTitle = null;
										patch.messages = [];
										window.dispatchEvent(new CustomEvent("pig-roam:session-clear"));
									}
									sh.setState(patch);
								}
								renderList();
							} catch {}
						};

						actions.append(pinBtn, renBtn, delBtn);
						rowWrap.append(row, actions);
						durSection.append(rowWrap);
					}
				}
				list.append(durSection);
				const renderSessionRow = (s: SessionItem) => {
					shown++;
					const isActive = activeDurableID === "" && activeID !== "" && activeID === s.id;
					const row = document.createElement("div");
					row.role = "button";
					row.tabIndex = 0;
					row.style.cssText =
						"width:100%;display:flex;align-items:center;justify-content:space-between;gap:6px;" +
						"text-align:left;padding:7px 8px;margin-bottom:3px;border-radius:8px;cursor:pointer;" +
						"border:1px solid " + (isActive ? "var(--accent)" : "transparent") + ";" +
						"background:" + (isActive ? "var(--accent-soft)" : "transparent") + ";color:var(--text);";
					const labelText = formatSessionTitle(s);
					const titleSpan = document.createElement("span");
					titleSpan.textContent = labelText;
					titleSpan.title = s.title || s.id;
					titleSpan.style.cssText =
						"font-size:12.5px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;flex:1;" +
						(isActive ? "font-weight:600;color:var(--accent);" : "");

					const badgeMeta = HARNESS_BADGES[(s.harness || "pig").toLowerCase()] || {
						label: s.harness || "pig",
						color: "var(--accent)",
					};
					const badge = document.createElement("span");
					badge.textContent = badgeMeta.label;
					badge.style.cssText =
						"font-size:10px;font-weight:700;padding:1px 6px;border-radius:999px;flex-shrink:0;" +
						"border:1px solid " + badgeMeta.color + ";color:" + badgeMeta.color + ";";

					const mark = createSessionMark(getSessionMarkInput(s.id, isActive));
					for (const ext of sidebarExts()) {
						if (typeof ext.decorateRow === "function") {
							try { ext.decorateRow(row, { id: s.id, kind: "session" }, () => renderList()); } catch {}
						}
					}
					row.append(mark.el, titleSpan, badge);
					const selectRow = () => {
						activeID = s.id;
						renderList();
						if (sh && typeof sh.selectSession === "function") {
							void sh.selectSession({
								id: s.id,
								harness: s.harness,
								cwd: s.cwd,
								path: s.filePath,
								filePath: s.filePath,
								title: labelText,
								project: s.project,
								updatedAt: s.updatedAt,
							});
						} else if (sh && typeof sh.setState === "function") {
							sh.setState({
								activeSessionId: s.id,
								activeSessionPath: s.filePath || null,
								activeSessionTitle: labelText,
								cwd: s.cwd || undefined,
								activeRoute: "coding",
							});
						}
						window.dispatchEvent(new CustomEvent("pig-roam:session-select", { detail: s }));
					};
					row.onclick = selectRow;
					row.onkeydown = (ev: KeyboardEvent) => {
						if (ev.key === "Enter" || ev.key === " ") {
							ev.preventDefault();
							selectRow();
						}
					};
					return row;
				};

				const matchesQuery = (s: SessionItem) => {
					if (!q) return true;
					return (
						(s.title || "").toLowerCase().includes(q) ||
						(s.id || "").toLowerCase().includes(q) ||
						(s.project || "").toLowerCase().includes(q) ||
						(s.harness || "").toLowerCase().includes(q) ||
						(s.cwd || "").toLowerCase().includes(q)
					);
				};

				const pinnedList: SessionItem[] = [];
				const seenPinned = new Set<string>();
				for (const g of groups) {
					for (const s of g.sessions || []) {
						if (isPinnedByExt(s.id) && !seenPinned.has(s.id) && matchesQuery(s)) {
							seenPinned.add(s.id);
							pinnedList.push(s);
						}
					}
				}
				if (pinnedList.length > 0) {
					const pinnedEl = document.createElement("div");
					pinnedEl.style.cssText = "margin-bottom:12px;padding-bottom:8px;border-bottom:1px solid var(--border);";
					const pinnedTitle = document.createElement("div");
					pinnedTitle.textContent = "★ Pinned";
					pinnedTitle.style.cssText =
						"font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:0.05em;" +
						"color:var(--accent);padding:2px 6px 5px;";
					pinnedEl.append(pinnedTitle);
					for (const s of pinnedList) {
						pinnedEl.append(renderSessionRow(s));
					}
					list.append(pinnedEl);
				}

				const sortedGroups = [...groups].sort((a, b) =>
					(a.project || a.cwd || "").localeCompare(b.project || b.cwd || "", undefined, { sensitivity: "base" })
				);
				for (const g of sortedGroups) {
					const matching = (g.sessions || [])
						.filter((s) => !isPinnedByExt(s.id) && matchesQuery(s))
						.sort((a, b) => Date.parse(b.updatedAt || "0") - Date.parse(a.updatedAt || "0"));
					if (matching.length === 0) continue;
					const groupKey = g.cwd || g.project || "(workspace)";
					const isCollapsed = collapsedGroups.has(groupKey);
					const groupEl = document.createElement("div");
					groupEl.dataset.codingLevel = groupKey;
					groupEl.style.cssText = "margin-bottom:12px;";
					const levelRow = document.createElement("div");
					levelRow.className = "pg-rail-level-row";
					levelRow.dataset.codingLevelRow = groupKey;
					const foldBtn = document.createElement("button");
					foldBtn.type = "button";
					foldBtn.className = "pg-rail-fold-btn";
					foldBtn.dataset.codingFold = groupKey;
					foldBtn.setAttribute("aria-expanded", isCollapsed ? "false" : "true");
					foldBtn.setAttribute("aria-label", (isCollapsed ? "Expand " : "Collapse ") + (g.project || g.cwd || "workspace"));
					foldBtn.textContent = isCollapsed ? "▸" : "▾";
					foldBtn.onclick = () => {
						if (collapsedGroups.has(groupKey)) collapsedGroups.delete(groupKey);
						else collapsedGroups.add(groupKey);
						renderList();
					};
					const groupTitle = document.createElement("span");
					groupTitle.textContent = g.project || g.cwd || "(workspace)";
					groupTitle.title = g.cwd || "";
					groupTitle.style.cssText =
						"flex:1;min-width:0;font-size:11px;font-weight:700;color:var(--text-dim);" +
						"overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
					const plusBtn = document.createElement("button");
					plusBtn.type = "button";
					plusBtn.className = "pg-rail-plus-btn";
					plusBtn.dataset.codingPlus = groupKey;
					plusBtn.title = "New session in " + (g.project || g.cwd || "workspace");
					plusBtn.setAttribute("aria-label", "New session in " + (g.project || g.cwd || "workspace"));
					plusBtn.textContent = "+";
					plusBtn.onclick = (ev: MouseEvent) => {
						ev.stopPropagation();
						const form = document.createElement("form");
						form.dataset.codingNewSessionSheet = groupKey;
						form.style.cssText = "display:flex;flex-direction:column;gap:12px;";
						const nameLabel = document.createElement("label");
						nameLabel.className = "pg-things-rename-label";
						nameLabel.textContent = "Name";
						const nameInp = document.createElement("input");
						nameInp.type = "text";
						nameInp.className = "pg-things-rename-input";
						nameInp.dataset.codingSessionName = "";
						nameInp.value = "New session";
						const submitBtn = document.createElement("button");
						submitBtn.type = "submit";
						submitBtn.dataset.codingMakeSession = "";
						submitBtn.textContent = "Make";
						submitBtn.style.cssText =
							"align-self:flex-start;background:var(--accent);color:var(--on-accent);border:0;" +
							"border-radius:7px;padding:6px 14px;font-size:12.5px;font-weight:600;cursor:pointer;";
						const sheetErr = document.createElement("p");
						sheetErr.setAttribute("role", "alert");
						sheetErr.className = "pg-things-error";
						sheetErr.hidden = true;
						let sheetOpen = true;
						let making = false;
						const syncReady = () => {
							submitBtn.disabled = making || !nameInp.value.trim();
						};
						nameInp.oninput = syncReady;
						form.append(nameLabel, nameInp, submitBtn, sheetErr);
						const sheet = openSheetFrame({
							title: "New session",
							children: form,
							triggerEl: plusBtn,
							onClose: () => { sheetOpen = false; },
						});
						form.onsubmit = async (fev: Event) => {
							fev.preventDefault();
							const title = nameInp.value.trim();
							if (!title || making) return;
							making = true;
							sheetErr.textContent = "";
							sheetErr.hidden = true;
							syncReady();
							try {
								if (sh && typeof sh.createDurableConversation === "function") {
									const conv = await sh.createDurableConversation({ title, cwd: g.cwd || undefined });
									const st = sh.getState();
									if (Array.isArray(st?.durableConversations)) durableConvs = st.durableConversations;
									if (sheetOpen) {
										sheet.close();
										sheetOpen = false;
									}
									if (conv && conv.id) renderList();
								}
							} catch (err: any) {
								sheetErr.textContent = err?.message ? String(err.message) : String(err);
								sheetErr.hidden = false;
							} finally {
								making = false;
								syncReady();
							}
						};
					};
					levelRow.append(foldBtn, groupTitle, plusBtn);
					groupEl.append(levelRow);

					if (!isCollapsed) {
						for (const s of matching) {
							groupEl.append(renderSessionRow(s));
						}
					}
					list.append(groupEl);
				}
				for (const h of searchExtHandles) {
					try { if (typeof h.updateCount === "function") h.updateCount(shown, totalSessions, q); } catch {}
				}
				if (shown === 0) {
					const empty = document.createElement("div");
					empty.textContent = q ? "No matching sessions." : "No sessions discovered yet.";
					empty.style.cssText = "padding:16px 8px;text-align:center;font-size:12px;color:var(--text-dim);";
					list.append(empty);
				}
			};

			search.oninput = () => {
				persistedSessionFilter = search.value;
				renderList();
			};
			mountSearchExts();
			const onSidebarKeydown = (ev: KeyboardEvent) => {
				if (ev.key === "Escape" && search.value) {
					ev.preventDefault();
					ev.stopPropagation();
					search.value = "";
					persistedSessionFilter = "";
					renderList();
					return;
				}
				for (const ext of sidebarExts()) {
					if (typeof ext.onSidebarKeydown === "function") {
						try {
							if (ext.onSidebarKeydown(ev, search, () => { persistedSessionFilter = search.value; renderList(); })) return;
						} catch {}
					}
				}
			};
			el.addEventListener("keydown", onSidebarKeydown);
			const onSidebarRegistry = (ev: Event) => {
				const detail = (ev as CustomEvent).detail || {};
				if (!detail.kind || detail.kind === "sessionSidebar") {
					mountSearchExts();
					renderList();
				}
			};
			window.addEventListener("pig-roam:registry-changed", onSidebarRegistry);

			const loadDurable = async () => {
				try {
					const res = sh && typeof sh.apiFetch === "function"
						? await sh.apiFetch("/api/durable/conversations")
						: await fetch("/api/durable/conversations").then((r) => r.json());
					if (disposed || !res) return;
					durableConvs = Array.isArray(res.conversations) ? res.conversations : [];
					if (sh && typeof sh.setState === "function") {
						sh.setState({ durableConversations: durableConvs });
					}
					renderList();
				} catch {}
			};

			const loadSessions = async () => {
				try {
					const [sessRes, durRes] = await Promise.all([
						(sh && typeof sh.apiFetch === "function"
							? sh.apiFetch("/api/sessions")
							: fetch("/api/sessions").then((r) => r.json())).catch(() => null),
						(sh && typeof sh.apiFetch === "function"
							? sh.apiFetch("/api/durable/conversations")
							: fetch("/api/durable/conversations").then((r) => r.json())).catch(() => null),
					]);
					if (disposed) return;
					if (sessRes && Array.isArray(sessRes.groups)) {
						groups = sessRes.groups;
					}
					if (durRes && Array.isArray(durRes.conversations)) {
						durableConvs = durRes.conversations;
					}
					renderList();
				} catch {
					if (!disposed) {
						list.textContent = "Unable to load sessions.";
					}
				}
			};
			void loadCodingProjects();
			void loadActiveSessions();
			void loadSessions();
			const unsub = sh && typeof sh.subscribe === "function"
				? sh.subscribe((st: any) => {
					const nextId = st?.activeSessionId || "";
					const nextDurId = st?.activeDurableId || "";
					const nextDurList = Array.isArray(st?.durableConversations) ? st.durableConversations : null;
					const nextStreaming = Boolean(st?.streaming);
					let changed = false;
					if (nextId !== activeID) {
						activeID = nextId;
						changed = true;
					}
					if (nextDurId !== activeDurableID) {
						activeDurableID = nextDurId;
						changed = true;
					}
					if (nextStreaming !== shellStreaming) {
						shellStreaming = nextStreaming;
						changed = true;
					}
					if (nextDurList && nextDurList !== durableConvs) {
						durableConvs = nextDurList;
						changed = true;
					}
					if (changed) {
						renderList();
					}
				})
				: undefined;
			const onSessionRunState = (ev: Event) => {
				const detail = (ev as CustomEvent).detail || {};
				const sid = typeof detail.sessionId === "string" ? detail.sessionId : "";
				if (!sid) return;
				liveRunStates.set(sid, {
					working: Boolean(detail.working),
					status: typeof detail.status === "string" ? detail.status : undefined,
					error: typeof detail.error === "string" ? detail.error : undefined,
				});
				renderList();
				if (!detail.working) {
					void loadActiveSessions();
				}
			};
			window.addEventListener("pig-roam:session-run-state", onSessionRunState);
			const onDurableUpdated = () => {
				void loadDurable();
				void loadActiveSessions();
			};
			window.addEventListener("pig-roam:durable-updated", onDurableUpdated);
			const onWorkspaceChanged = () => {
				void loadSessions();
			};
			window.addEventListener("pig-roam:workspace-changed", onWorkspaceChanged);

			return () => {
				disposed = true;
				for (const h of searchExtHandles.splice(0)) {
					try { if (typeof h.dispose === "function") h.dispose(); } catch {}
				}
				if (typeof unsub === "function") unsub();
				window.removeEventListener("pig-roam:session-run-state", onSessionRunState);
				window.removeEventListener("pig-roam:durable-updated", onDurableUpdated);
				window.removeEventListener("pig-roam:workspace-changed", onWorkspaceChanged);
				window.removeEventListener("pig-roam:registry-changed", onSidebarRegistry);
				el.removeEventListener("keydown", onSidebarKeydown);
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 5. @pig-roam/coding (upstream apps/p4/plugins/coding)
// ---------------------------------------------------------------------------

const p4CodingServerTS = `import { constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const CodingWorkspace = local("pig-roam.coding.workspace", {
	version: 1,
	params: {},
	members: {
		mode: str(),
		tabs: str(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(CodingWorkspace, () => ({
		mode: constant("coding"),
		tabs: constant("files,diff,plugins,backends"),
		status: constant("ready"),
	}));
});
`

const p4CodingWebTS = `import {
	createFilePreview,
	defineFacet,
	getShell,
	openCodingSettingsScreen,
	PANE_OPENS,
	registerPluginTitle,
	registerTranslations,
	registerView,
	registerWorkspaceKindTitle,
} from "@pig-roam/app/v1/web";

registerPluginTitle("p4.coding", "Coding");
registerWorkspaceKindTitle("p4.coding.coding", "Coding");
registerWorkspaceKindTitle("p4.coding.project", "Project");
registerTranslations({
	namespace: "p4.coding",
	locale: "en",
	messages: {
		"coding.plugin": "Coding",
		"coding.codingTitle": "Coding",
		"coding.projectTitle": "Project",
		"coding.settings": "Settings",
		"coding.allSettings": "All settings",
		"coding.appliesHere": "Applies here",
		"coding.here": "Here",
		"coding.modelProviders": "Model providers",
		"coding.fromAbove": "From above",
		"coding.overrideHere": "Override here",
		"coding.useInherited": "Use inherited",
		"coding.notAvailable": "Not available",
		"coding.noCoding": "No Coding workspace here.",
		"coding.nothingFromAbove": "Nothing comes down from above.",
		"coding.nothingHere": "Nothing else here.",
		"coding.noProviders": "No model provider reaches here.",
		"coding.addProvider": "Add a model provider",
		"coding.add": "Add",
	},
});

type TabID = string;

export default defineFacet(() => {
	return registerView({
		id: "pig-roam.coding.inspector",
		slot: "inspector",
		title: "Workspace Inspector",
		order: 10,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const tabBar = document.createElement("div");
			tabBar.style.cssText =
				"display:flex;gap:4px;padding:8px 10px;border-bottom:1px solid var(--border);flex-shrink:0;flex-wrap:wrap;";

			const body = document.createElement("div");
			body.style.cssText = "flex:1;overflow-y:auto;padding:10px;font-size:12.5px;";

			const settingsTabBtn = document.createElement("button");
			settingsTabBtn.type = "button";
			settingsTabBtn.className = "pg-btn-secondary";
			settingsTabBtn.dataset.codingSettingsBtn = "";
			settingsTabBtn.textContent = "⚙ Settings";
			settingsTabBtn.title = "Open Coding level settings";
			settingsTabBtn.onclick = () => openCodingSettingsScreen("", settingsTabBtn);
			tabBar.append(settingsTabBtn);
			el.append(tabBar, body);

			const coreTabs: Array<{ id: TabID; label: string }> = [
				{ id: "files", label: "Files" },
				{ id: "plugins", label: "Plugins" },
				{ id: "backends", label: "Backends" },
			];
			const getAllTabs = (): Array<{ id: TabID; label: string; pluginTab?: any }> => {
				const extra = sh && typeof sh.getCodingInspectorTabs === "function" ? sh.getCodingInspectorTabs() : [];
				return [
					coreTabs[0],
					...extra.map((t) => ({ id: t.id, label: t.label, pluginTab: t })),
					coreTabs[1],
					coreTabs[2],
				];
			};

			const initialTab = (globalThis as any).__piggyCodingTab as TabID | undefined;
			const initTabs = getAllTabs();
			let activeTab: TabID = (initialTab && initTabs.some((t) => t.id === initialTab))
				? initialTab
				: "files";
			let disposed = false;
			let activePluginCleanup: (() => void) | null = null;

			const buttons = new Map<TabID, HTMLButtonElement>();
			const syncTabs = () => {
				for (const [id, btn] of buttons.entries()) {
					const on = id === activeTab;
					btn.style.background = on ? "var(--accent-soft)" : "var(--bg-panel)";
					btn.style.color = on ? "var(--accent)" : "var(--text-muted)";
					btn.style.borderColor = on ? "var(--accent)" : "var(--border)";
				}
			};
			const rebuildTabBar = () => {
				tabBar.innerHTML = "";
				buttons.clear();
				const allTabs = getAllTabs();
				if (!allTabs.some((t) => t.id === activeTab)) {
					activeTab = "files";
				}
				for (const t of allTabs) {
					const btn = document.createElement("button");
					btn.type = "button";
					btn.setAttribute(PANE_OPENS, t.id);
					btn.textContent = t.label;
					btn.style.cssText =
						"flex:1;padding:5px 6px;border-radius:7px;font-size:11.5px;font-weight:600;cursor:pointer;" +
						"border:1px solid var(--border);background:var(--bg-panel);color:var(--text-muted);white-space:nowrap;";
					btn.onclick = () => {
						activeTab = t.id;
						syncTabs();
						void renderTab();
					};
					buttons.set(t.id, btn);
					tabBar.append(btn);
				}
				syncTabs();
			};

			const fetchJSON = async (path: string, opts?: RequestInit) => {
				if (sh && typeof sh.apiFetch === "function") return sh.apiFetch(path, opts);
				const res = await fetch(path, opts);
				const data = await res.json().catch(() => null);
				if (!res.ok) {
					throw new Error((data && data.error) ? String(data.error) : ("HTTP " + res.status));
				}
				return data;
			};

			const postJSON = async (path: string, payload: Record<string, any>) => {
				return fetchJSON(path, {
					method: "POST",
					headers: { "Content-Type": "application/json" },
					body: JSON.stringify(payload),
				});
			};

			const currentCWD = (): string => {
				const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
				return st && st.cwd ? String(st.cwd) : "";
			};

			const renderFiles = async () => {
				const cwd = currentCWD();
				const q = cwd ? "?cwd=" + encodeURIComponent(cwd) : "";
				const data = await fetchJSON("/api/workspace/files" + q);
				if (disposed) return;
				body.innerHTML = "";

				const searchInput = document.createElement("input");
				searchInput.type = "search";
				searchInput.placeholder = "Filter filenames...";
				searchInput.style.cssText =
					"width:100%;background:var(--bg);color:var(--text);border:1px solid var(--border);" +
					"border-radius:7px;padding:6px 9px;font-size:12px;outline:none;margin-bottom:8px;box-sizing:border-box;";

				const list = document.createElement("div");
				list.style.cssText = "display:flex;flex-direction:column;gap:2px;margin-bottom:10px;";

				const previewWrap = document.createElement("div");
				let activePreviewDispose: (() => void) | null = null;

				const openFilePreview = (filePath: string) => {
					if (activePreviewDispose) {
						try { activePreviewDispose(); } catch {}
						activePreviewDispose = null;
					}
					previewWrap.innerHTML = "";
					const handle = createFilePreview({
						path: filePath,
						cwd: cwd || undefined,
						place: "pane",
						onOpen: (p) => { openFilePreview(p); },
					});
					activePreviewDispose = handle.dispose;
					previewWrap.append(handle.el);
				};

				const files: any[] = Array.isArray(data?.files) ? data.files : [];

				const renderFileList = (filterText: string) => {
					list.innerHTML = "";
					const needle = filterText.trim().toLowerCase();
					const matching = needle
						? files.filter((f: any) => String(f?.path || "").toLowerCase().includes(needle))
						: files;
					if (matching.length === 0) {
						const empty = document.createElement("div");
						empty.textContent = needle ? "No matching filenames." : "No files found.";
						empty.style.cssText = "padding:4px 6px;font-size:11.5px;color:var(--text-muted);";
						list.append(empty);
						return;
					}
					for (const f of matching.slice(0, 120)) {
						const row = document.createElement("button");
						row.type = "button";
						row.textContent = (f.isDir ? "▸ " : "  ") + f.path;
						row.style.cssText =
							"text-align:left;background:transparent;border:0;color:var(--text);padding:3px 6px;" +
							"border-radius:6px;cursor:pointer;font-family:var(--mono);font-size:11.5px;" +
							"overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
						if (!f.isDir) {
							row.onclick = () => {
								openFilePreview(String(f.path));
							};
						}
						list.append(row);
					}
				};

				searchInput.oninput = () => {
					renderFileList(searchInput.value);
				};

				renderFileList("");
				body.append(searchInput, list, previewWrap);
			};

			let lastRolloutSteps: string[] = [];

			const renderPlugins = async () => {
				const [rt, pl] = await Promise.all([fetchJSON("/api/runtime"), fetchJSON("/api/plugins")]);
				if (disposed) return;
				body.innerHTML = "";

				const summary = document.createElement("div");
				summary.style.cssText =
					"display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;" +
					"padding:8px 10px;margin-bottom:10px;background:var(--bg-panel);" +
					"border:1px solid var(--border);border-radius:8px;";
				const metaWrap = document.createElement("div");
				metaWrap.style.cssText = "display:flex;flex-direction:column;gap:4px;min-width:0;";
				const meta = document.createElement("div");
				meta.textContent =
					(rt?.chordActive ? "Chord active" : "Chord inactive") +
					" · " +
					(rt?.durableActive ? "Durable active" : "Durable inactive");
				metaWrap.append(meta);

				const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
				const workersInfo = rt?.workers || st?.runtime?.workers;
				if (workersInfo?.enabled) {
					const wBadge = document.createElement("span");
					const kinds = Array.isArray(workersInfo.kinds) && workersInfo.kinds.length > 0
						? workersInfo.kinds.join(", ")
						: "session";
					wBadge.textContent = "Workers: " + kinds;
					wBadge.style.cssText =
						"display:inline-flex;align-self:flex-start;font-size:10.5px;font-weight:700;" +
						"padding:1px 7px;border-radius:999px;background:var(--accent-soft);color:var(--accent);" +
						"border:1px solid var(--accent);";
					metaWrap.append(wBadge);
				}

				const rolloutSteps = lastRolloutSteps.length > 0
					? lastRolloutSteps
					: (Array.isArray(st?.lastApplySteps) ? st.lastApplySteps : []);
				const rolloutEl = document.createElement("div");
				rolloutEl.style.cssText = "font-size:11px;font-family:var(--mono);color:var(--text-muted);";
				if (rolloutSteps.length > 0) {
					rolloutEl.textContent = "Rollout: " + rolloutSteps.join(" → ");
					metaWrap.append(rolloutEl);
				}

				const applyBtn = document.createElement("button");
				applyBtn.type = "button";
				applyBtn.textContent = "Apply Changes";
				applyBtn.style.cssText =
					"background:var(--accent);color:var(--on-accent);border:0;border-radius:7px;" +
					"padding:5px 10px;font-size:11.5px;font-weight:600;cursor:pointer;";
				applyBtn.onclick = async () => {
					applyBtn.disabled = true;
					applyBtn.textContent = "Applying...";
					rolloutEl.textContent = "Rollout: server → session → web";
					if (!rolloutEl.parentElement) metaWrap.append(rolloutEl);
					try {
						let res: any = null;
						if (sh && typeof sh.applyPlugins === "function") {
							res = await sh.applyPlugins();
						} else {
							res = await fetch("/api/plugins/apply", { method: "POST" }).then((r) => r.json());
						}
						if (Array.isArray(res?.steps) && res.steps.length > 0) {
							lastRolloutSteps = res.steps.map(String);
						} else {
							lastRolloutSteps = ["server", "session", "web"];
						}
						await renderPlugins();
					} finally {
						applyBtn.disabled = false;
					}
				};
				summary.append(metaWrap, applyBtn);
				body.append(summary);
				const availableSkins = sh && typeof sh.listSkins === "function" ? sh.listSkins() : [];
				const activeSkin = sh && typeof sh.getActiveSkin === "function" ? sh.getActiveSkin() : null;
				if (availableSkins.length > 0 || activeSkin) {
					const skinBox = document.createElement("div");
					skinBox.style.cssText =
						"display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;" +
						"padding:8px 10px;margin-bottom:10px;background:var(--bg-panel);" +
						"border:1px solid var(--border);border-radius:8px;";
					const skinLbl = document.createElement("label");
					skinLbl.textContent = "Active Skin";
					skinLbl.style.cssText = "font-size:12px;font-weight:600;color:var(--text);";
					const skinSel = document.createElement("select");
					skinSel.setAttribute("data-pig-roam-skin-picker", "1");
					skinSel.style.cssText =
						"background:var(--bg);color:var(--text);border:1px solid var(--border);" +
						"border-radius:7px;padding:4px 8px;font-size:12px;cursor:pointer;";
					const defOpt = document.createElement("option");
					defOpt.value = "";
					defOpt.textContent = "Default (PiG Roam)";
					if (!activeSkin) defOpt.selected = true;
					skinSel.append(defOpt);
					for (const sk of availableSkins) {
						const opt = document.createElement("option");
						opt.value = sk.id;
						opt.textContent = sk.label + (sk.harnessId ? " (" + sk.harnessId + ")" : "");
						if (activeSkin && activeSkin.id === sk.id) opt.selected = true;
						skinSel.append(opt);
					}
					skinSel.onchange = () => {
						if (sh && typeof sh.setActiveSkin === "function") {
							sh.setActiveSkin(skinSel.value || null);
						}
					};
					skinBox.append(skinLbl, skinSel);
					body.append(skinBox);
				}
				const plugins = Array.isArray(pl?.plugins) ? pl.plugins : [];
				for (const p of plugins) {
					const card = document.createElement("div");
					card.style.cssText =
						"display:flex;align-items:center;justify-content:space-between;gap:8px;" +
						"padding:7px 9px;margin-bottom:6px;background:var(--bg-panel);" +
						"border:1px solid var(--border);border-radius:8px;";
					const nameEl = document.createElement("div");
					nameEl.textContent = p.name + " (" + p.source + ")";
					nameEl.style.fontFamily = "var(--mono)";
					const badge = document.createElement("span");
					badge.textContent = p.dirty ? "dirty" : (p.status || "clean");
					badge.style.cssText =
						"font-size:10.5px;font-weight:700;padding:1px 7px;border-radius:999px;" +
						"background:" + (p.dirty ? "rgba(240,198,116,0.2)" : "var(--accent-soft)") + ";" +
						"color:" + (p.dirty ? "var(--warn, #f0c674)" : "var(--accent)") + ";";
					card.append(nameEl, badge);
					body.append(card);
				}
			};

			const renderBackends = async () => {
				const data = await fetchJSON("/api/fleet");
				if (disposed) return;
				body.innerHTML = "";
				const harnesses = Array.isArray(data?.harnesses) ? data.harnesses : [];
				if (harnesses.length === 0) {
					body.textContent = "No pig-* binaries detected in ~/.local/bin.";
					return;
				}
				for (const h of harnesses) {
					const card = document.createElement("div");
					card.style.cssText =
						"padding:8px 10px;margin-bottom:6px;background:var(--bg-panel);" +
						"border:1px solid var(--border);border-radius:8px;";
					const head = document.createElement("div");
					head.textContent = (h.name || h.id) + " (" + h.id + ")";
					head.style.cssText = "font-weight:600;color:var(--text);margin-bottom:2px;";
					const desc = document.createElement("div");
					desc.textContent = h.description || h.binaryPath || "";
					desc.style.cssText = "font-size:11.5px;color:var(--text-muted);";
					card.append(head, desc);
					body.append(card);
				}
			};

			const renderTab = async () => {
				if (activePluginCleanup) {
					const fn = activePluginCleanup;
					activePluginCleanup = null;
					try { fn(); } catch {}
				}
				body.textContent = "Loading...";
				try {
					if (activeTab === "files") {
						await renderFiles();
					} else if (activeTab === "plugins") {
						await renderPlugins();
					} else if (activeTab === "backends") {
						await renderBackends();
					} else {
						const match = getAllTabs().find((t) => t.id === activeTab && t.pluginTab);
						if (match && match.pluginTab && typeof match.pluginTab.render === "function") {
							body.innerHTML = "";
							const cleanup = match.pluginTab.render(body, { shell: sh, cwd: currentCWD() });
							if (typeof cleanup === "function") activePluginCleanup = cleanup;
						} else {
							await renderFiles();
						}
					}
				} catch (err) {
					if (!disposed) body.textContent = "Error: " + String(err);
				}
			};

			const onCodingTab = (ev: Event) => {
				const detail = (ev as CustomEvent).detail || {};
				if (detail.tab && getAllTabs().some((t) => t.id === detail.tab)) {
					activeTab = String(detail.tab);
					syncTabs();
					void renderTab();
				}
			};
			const onTabsRegistry = (ev: Event) => {
				const detail = (ev as CustomEvent).detail || {};
				if (!detail.kind || detail.kind === "codingInspectorTabs") {
					rebuildTabBar();
				}
			};
			window.addEventListener("pig-roam:coding-tab", onCodingTab);
			window.addEventListener("pig-roam:registry-changed", onTabsRegistry);
			const onWorkspaceChanged = () => {
				void renderTab();
			};
			window.addEventListener("pig-roam:workspace-changed", onWorkspaceChanged);

			rebuildTabBar();
			void renderTab();

			return () => {
				disposed = true;
				if (activePluginCleanup) {
					const fn = activePluginCleanup;
					activePluginCleanup = null;
					try { fn(); } catch {}
				}
				window.removeEventListener("pig-roam:coding-tab", onCodingTab);
				window.removeEventListener("pig-roam:registry-changed", onTabsRegistry);
				window.removeEventListener("pig-roam:workspace-changed", onWorkspaceChanged);
				el.innerHTML = "";
			};
		},
	});
});
`

// ---------------------------------------------------------------------------
// 6. @pig-roam/harness (upstream apps/p4/plugins/harness)
// ---------------------------------------------------------------------------

const p4HarnessServerTS = `import { constant, defineFacet, local, str, bool } from "@pig-roam/app/v1";

export const HarnessRegistry = local("pig-roam.harness.registry", {
	version: 1,
	params: {},
	members: {
		defaultHarness: str(),
		boundary: str(),
		pluggable: bool(),
	},
});

export default defineFacet((host) => {
	host.serve(HarnessRegistry, () => ({
		defaultHarness: constant("pig"),
		boundary: constant("local-pig-cli"),
		pluggable: constant(true),
	}));
});
`

// ---------------------------------------------------------------------------
// 7. @pig-roam/runner (upstream apps/p4/plugins/runner)
// ---------------------------------------------------------------------------

const p4RunnerServerTS = `import { constant, defineFacet, local, num, str } from "@pig-roam/app/v1";

export const RunnerStatus = local("pig-roam.runner.status", {
	version: 1,
	params: {},
	members: {
		runState: str(),
		activeRuns: num(),
		mode: str(),
	},
});

export default defineFacet((host) => {
	host.serve(RunnerStatus, () => ({
		runState: constant("idle"),
		activeRuns: constant(0),
		mode: constant("local-sse"),
	}));
});
`

// ---------------------------------------------------------------------------
// 8. @pig-roam/transcript (upstream apps/p4/plugins/transcript)
// ---------------------------------------------------------------------------

const p4TranscriptWebTS = `import { buildComposerMentionSuggestions, classifyPreviewFile, ConversationTranscriptModel, createActionError, createFileLink, createFilePreview, createRenameField, createSearchableModelPicker, createTranscriptImageGrid, defineFacet, getShell, KeptHeights, markConversationRead, openSheetFrame, rewriteProviderAuthError, registerView, RowCache, RowEstimator, senderOf, ShownTracker, SOMEONE_SENDER, TRANSCRIPT_MESSAGES, VirtualLayout } from "@pig-roam/app/v1/web";

interface ToolDiagnosticItem {
	severity?: string;
	code?: string;
	message: string;
}

interface ToolImageItem {
	url?: string;
	ref?: string;
	mimeType: string;
	filename?: string;
	width?: number | null;
	height?: number | null;
}

interface NestedCallItem {
	id?: number | string;
	toolCall?: string;
	name: string;
	args?: string;
	status?: string;
	durationMs?: number;
	error?: string;
	output?: string;
}

interface ToolCallItem {
	id: string;
	name: string;
	args: string;
	result: string;
	status: "running" | "pending" | "parked" | "ok" | "err" | "interrupted" | "cancelled";
	durationMs?: number;
	details?: Record<string, any>;
	diagnostics?: ToolDiagnosticItem[];
	images?: ToolImageItem[];
	calls?: NestedCallItem[];
}

interface TurnItem {
	id: string;
	entryId?: string;
	kind?: string; // message (default), compaction, custom
	markerKind?: "compacted" | "stopped";
	role: "user" | "assistant" | "system";
	harness: string;
	text: string;
	thinking: string;
	tools: ToolCallItem[];
	error: string;
	stopped?: boolean;
	timestamp?: string;
	author?: { kind: "person"; id: string; name?: string } | { kind: "agent"; session: string; name?: string } | { kind: "subagent"; conversation: string; name: string; outcome: "answered" | "failed" };
	images?: Array<{ url?: string; ref?: string; mimeType: string; width?: number | null; height?: number | null }>;
	gap?: { minEntryId?: number; maxEntryId?: number };
	raw?: any;
}
const transcriptState: {
	turns: TurnItem[];
	activeRunId: string;
	runFailure: string;
	queued: Array<{ id: string; text: string; mode: "steer" | "followUp" }>;
	streaming: boolean;
	loadState: "ready" | "loading" | "denied" | "missing";
	listeners: Set<() => void>;
} = {
	turns: [],
	activeRunId: "",
	streaming: false,
	runFailure: "",
	queued: [],
	loadState: "ready",
	listeners: new Set(),
};

let notifyRaf: number | null = null;
function notifyTranscript(): void {
	if (notifyRaf !== null) return;
	const flush = () => {
		notifyRaf = null;
		for (const fn of transcriptState.listeners) {
			try { fn(); } catch {}
		}
	};
	if (typeof window !== "undefined" && typeof window.requestAnimationFrame === "function") {
		notifyRaf = window.requestAnimationFrame(flush);
	} else {
		flush();
	}
}

function escapeHTML(raw: string): string {
	return raw
		.replace(/&/g, "&amp;")
		.replace(/</g, "&lt;")
		.replace(/>/g, "&gt;")
		.replace(/"/g, "&quot;");
}

// apps/p4/plugins/transcript/quote-text.ts (1b51f64c7). Offsets are UTF-16.
type MessagePart =
	| { readonly kind: "text"; readonly text: string; readonly at: number }
	| { readonly kind: "quote"; readonly text: string; readonly lines: readonly QuotedLine[] };

type QuotedLine = { readonly text: string; readonly at: number };

const FENCE = /^ {0,3}(\x60{3,}|~{3,})/;

function quoteMessageParts(text: string): MessagePart[] {
	const parts: MessagePart[] = [];
	let lines: QuotedLine[] = [];
	let start = 0;
	let next = 0;
	let quoting: boolean | undefined;
	let fence: string | undefined;
	const close = () => {
		const whole = lines.map((line) => line.text).join("\n");
		const joined = whole.trim();
		if (quoting === true && joined) parts.push({ kind: "quote", text: joined, lines });

		else if (quoting === false && joined)
			parts.push({ kind: "text", text: joined, at: start + whole.length - whole.trimStart().length });
		lines = [];
		start = next;
	};
	for (const line of text.split("\n")) {
		const marker = FENCE.exec(line)?.[1];
		if (fence === undefined && marker !== undefined) fence = marker;
		else if (fence !== undefined && marker !== undefined && quoteFenceCloses(marker, fence, line)) fence = undefined;
		const quoted = fence === undefined && marker === undefined && /^ {0,3}>/.test(line);

		if (quoted !== quoting && (line.trim() !== "" || quoting)) {
			close();
			quoting = quoted;
		}
		const words = quoted ? line.replace(/^ {0,3}> ?/, "") : line;
		lines.push({ text: words, at: next + line.length - words.length });
		next += line.length + 1;
	}
	close();
	return parts;
}

function quoteFenceCloses(marker: string, opener: string, line: string): boolean {
	return marker[0] === opener[0] && marker.length >= opener.length && line.trim() === marker;
}

function quotePlainText(markdown: string): string {
	const joined = markdown
		.split("\n")
		.filter((line) => !FENCE.test(line))
		.map((line) =>
			line
				.replace(/^\s{0,3}#{1,6}\s+/, "")
				.replace(/^\s*(?:[-*+]|\d+[.)])\s+(?:\[[ xX]\]\s+)?/, "")
				.replace(/^\s*(?:>\s?)+/, ""),
		)
		.join(" ");

	const linked = withLinkLabels(joined);
	const spans = new CodeSpans(linked);
	let plain = "";
	let at = 0;
	for (let i = 0; i < linked.length; ) {
		if (linked[i] !== "\x60") {
			i += 1;
			continue;
		}
		const span = spans.at(i);
		if (span === undefined) {
			i += runAt(linked, i);
			continue;
		}
		plain += unemphasized(linked.slice(at, i)) + linked.slice(i + span.ticks, span.end - span.ticks);
		i = span.end;
		at = i;
	}
	return (plain + unemphasized(linked.slice(at))).replace(/\s+/g, " ").trim();
}

function withLinkLabels(text: string): string {
	const spans = new CodeSpans(text);
	const lastParen = text.lastIndexOf(")");
		let failedUntil = -1;
	let out = "";
	let at = 0;
	for (let i = 0; i < text.length; ) {
		const char = text[i];
		if (char === "\x60") {
			i = spans.at(i)?.end ?? i + runAt(text, i);
			continue;
		}
		const open = char === "[" ? i : char === "!" && text[i + 1] === "[" ? i + 1 : -1;
		if (open < 0 || open < failedUntil) {
			i += 1;
			continue;
		}
		const link = linkAt(text, open, spans, lastParen);
		if (link.kind === "none") {
			failedUntil = link.until;
			i += 1;
			continue;
		}
		out += text.slice(at, i) + text.slice(open + 1, link.labelEnd);
		i = link.end;
		at = i;
	}
	return out + text.slice(at);
}

type LinkScan =
	| { readonly kind: "link"; readonly labelEnd: number; readonly end: number }
	| { readonly kind: "none"; readonly until: number };

function linkAt(text: string, open: number, spans: CodeSpans, lastParen: number): LinkScan {
	for (let i = open + 1; i < text.length; ) {
		const char = text[i];
		if (char === "\x60") {
			const span = spans.at(i);
			if (span === undefined) return { kind: "none", until: i };
			i = span.end;
		} else if (char === "]") {
			if (text[i + 1] !== "(" || lastParen < i + 2) return { kind: "none", until: i };
			return { kind: "link", labelEnd: i, end: text.indexOf(")", i + 2) + 1 };
		} else i += 1;
	}
	return { kind: "none", until: text.length };
}

// Index adjacent runs of equal length so each span lookup is constant time.
class CodeSpans {
	readonly #ends = new Map<number, { ticks: number; end: number }>();
	constructor(text: string) {
		const last = new Map<number, number>();
		for (let i = text.indexOf("\x60"); i >= 0; ) {
			const ticks = runAt(text, i);
			const start = last.get(ticks);
			if (start !== undefined) this.#ends.set(start, { ticks, end: i + ticks });
			last.set(ticks, i);
			i = text.indexOf("\x60", i + ticks);
		}
	}
	at(start: number) { return this.#ends.get(start); }
}

function runAt(text: string, start: number): number {
	let end = start;
	while (text[end] === "\x60") end += 1;
	return end - start;
}

function unemphasized(text: string): string {

	return withoutEmphasis(text.replace(/(\*\*|__|~~)(.+?)\1/g, "$2"));
}

const LINE_END = /[\n\r\u2028\u2029]/;

function withoutEmphasis(text: string): string {

	const closer = new Int32Array(text.length + 1).fill(-1);
	for (let k = text.length - 1; k >= 0; k -= 1) {
		if (closesAt(text, k)) closer[k] = k;
		else if (!LINE_END.test(text[k]!)) closer[k] = closer[k + 1]!;
	}
	let out = "";
	let at = 0;
	for (let i = 0; i < text.length; ) {
		const marker = i === 0 && isMarker(text[0]) ? 0 : !/[\w*]/.test(text[i]!) && isMarker(text[i + 1]) ? i + 1 : -1;
		const first = text[marker + 1];
		const end = marker < 0 || first === undefined || /\s/.test(first) ? -1 : (closer[marker + 2] ?? -1);
		if (end < 0) {
			i += 1;
			continue;
		}
		out += text.slice(at, marker) + text.slice(marker + 1, end);
		i = end + 1;
		at = i;
	}
	return out + text.slice(at);
}

function closesAt(text: string, k: number): boolean {
	const after = text[k + 1];
	return isMarker(text[k]) && k > 0 && !/\s/.test(text[k - 1]!) && (after === undefined || !/[\w*]/.test(after));
}

function isMarker(char: string | undefined): boolean {
	return char === "*" || char === "_";
}

function renderBasicMarkdown(text: string): string {
	const normalized = text.replace(/\r\n/g, "\n");
	const codeBlocks: string[] = [];
	const inlineCodes: string[] = [];

	const withCodeBlocks = escapeHTML(normalized).replace(
		/` + "```" + `([a-zA-Z0-9_-]*)[ \t]*\n?([\s\S]*?)` + "```" + `/g,
		(_m, lang, code) => {
			const idx = codeBlocks.length;
			const trimmedCode = String(code).replace(/\n$/, "");
			const cls = lang ? ' class="language-' + lang + '"' : "";
			const copyBtnHTML = '<button type="button" class="pg-code-copy" title="Copy code block">Copy</button>';
			codeBlocks.push('<pre class="pg-code">' + copyBtnHTML + '<code' + cls + ">" + trimmedCode + "</code></pre>");
			return "\n@@CB" + idx + "@@\n";
		},
	);

	const withInlineCodes = withCodeBlocks.replace(/` + "`([^`\\n]+)`" + `/g, (_m, code) => {
		const idx = inlineCodes.length;
		inlineCodes.push("<code>" + code + "</code>");
		return "@@IC" + idx + "@@";
	});

	const formatInline = (s: string): string =>
		s
			.replace(/\[([^\]]+)\]\(((?:https?:\/\/|mailto:)[^\s)]+)\)/g, '<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>')
			.replace(/~~([^~]+)~~/g, "<del>$1</del>")
			.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
			.replace(/(^|[^*])\*([^*\n]+)\*(?!\*)/g, "$1<em>$2</em>")
			.replace(/(^|[^_])_([^_\n]+)_(?!_)/g, "$1<em>$2</em>");
	const lines = withInlineCodes.split("\n");
	const out: string[] = [];
	let i = 0;
	while (i < lines.length) {
		const line = lines[i];
		const cbMatch = line.match(/^@@CB(\d+)@@$/);
		if (cbMatch) {
			out.push(line);
			i++;
			continue;
		}
		if (/^(?:---+|\*\*\*+|___+)\s*$/.test(line.trim())) {
			out.push("<hr>");
			i++;
			continue;
		}
		const h3 = line.match(/^###\s+(.+)$/);
		if (h3) {
			out.push("<h4>" + formatInline(h3[1]) + "</h4>");
			i++;
			continue;
		}
		const h2 = line.match(/^##\s+(.+)$/);
		if (h2) {
			out.push("<h3>" + formatInline(h2[1]) + "</h3>");
			i++;
			continue;
		}
		const h1 = line.match(/^#\s+(.+)$/);
		if (h1) {
			out.push("<h2>" + formatInline(h1[1]) + "</h2>");
			i++;
			continue;
		}
		// GFM pipe tables (upstream stand-ins/markdown.tsx tableOf)
		if (
			line.includes("|") &&
			i + 1 < lines.length &&
			/^\s*\|?(?:\s*:?-{3,}:?\s*\|)+\s*:?-{3,}:?\s*\|?\s*$/.test(lines[i + 1])
		) {
			const splitRow = (r: string) =>
				r.trim().replace(/^\|/, "").replace(/\|$/, "").split("|").map((c) => c.trim());
			const headers = splitRow(line);
			const aligns = splitRow(lines[i + 1]).map((sep) => {
				const l = sep.startsWith(":");
				const r = sep.endsWith(":");
				return l && r ? "center" : r ? "right" : l ? "left" : "";
			});
			i += 2;
			const rows: string[][] = [];
			while (i < lines.length && lines[i].includes("|") && lines[i].trim() !== "") {
				rows.push(splitRow(lines[i]));
				i++;
			}
			const ths = headers
				.map((h, idx) => "<th" + (aligns[idx] ? ' data-align="' + aligns[idx] + '"' : "") + ">" + formatInline(h) + "</th>")
				.join("");
			const trs = rows
				.map(
					(r) =>
						"<tr>" +
						r
							.map((c, idx) => "<td" + (aligns[idx] ? ' data-align="' + aligns[idx] + '"' : "") + ">" + formatInline(c) + "</td>")
							.join("") +
						"</tr>",
				)
				.join("");
			out.push("<table><thead><tr>" + ths + "</tr></thead><tbody>" + trs + "</tbody></table>");
			continue;
		}
		if (/^&gt;\s?/.test(line)) {
			const qLines: string[] = [];
			while (i < lines.length && /^&gt;\s?/.test(lines[i])) {
				qLines.push(formatInline(lines[i].replace(/^&gt;\s?/, "")));
				i++;
			}
			out.push("<blockquote>" + qLines.join("<br>") + "</blockquote>");
			continue;
		}
		if (/^[-*]\s+/.test(line)) {
			const items: string[] = [];
			while (i < lines.length && /^[-*]\s+/.test(lines[i])) {
				items.push("<li>" + formatInline(lines[i].replace(/^[-*]\s+/, "")) + "</li>");
				i++;
			}
			out.push("<ul>" + items.join("") + "</ul>");
			continue;
		}
		if (/^\d+\.\s+/.test(line)) {
			const items: string[] = [];
			while (i < lines.length && /^\d+\.\s+/.test(lines[i])) {
				items.push("<li>" + formatInline(lines[i].replace(/^\d+\.\s+/, "")) + "</li>");
				i++;
			}
			out.push("<ol>" + items.join("") + "</ol>");
			continue;
		}
		const paraLines: string[] = [];
		while (
			i < lines.length &&
			!/^@@CB(\d+)@@$/.test(lines[i]) &&
			!/^#{1,3}\s+/.test(lines[i]) &&
			!/^(?:---+|\*\*\*+|___+)\s*$/.test(lines[i].trim()) &&
			!(lines[i].includes("|") && i + 1 < lines.length && /^\s*\|?(?:\s*:?-{3,}:?\s*\|)+\s*:?-{3,}:?\s*\|?\s*$/.test(lines[i + 1])) &&
			!/^&gt;\s?/.test(lines[i]) &&
			!/^[-*]\s+/.test(lines[i]) &&
			!/^\d+\.\s+/.test(lines[i])
		) {
			paraLines.push(formatInline(lines[i]));
			i++;
		}
		const joined = paraLines.join("<br>").replace(/^(<br>)+|(<br>)+$/g, "");
		if (joined) out.push("<p>" + joined + "</p>");
	}

	return out
		.join("\n")
		.replace(/@@IC(\d+)@@/g, (_m, idx) => inlineCodes[Number(idx)] || "")
		.replace(/@@CB(\d+)@@/g, (_m, idx) => codeBlocks[Number(idx)] || "");
}

async function forkFromEntry(conversationId: string, entryId: string): Promise<void> {
	const sh = getShell();
	if (!conversationId || !entryId) return;
	if (sh && typeof sh.forkDurableConversation === "function") {
		await sh.forkDurableConversation(conversationId, entryId);
		return;
	}
	const res = await fetch("/api/durable/conversations/" + encodeURIComponent(conversationId) + "/fork", {
		method: "POST",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify({ entryId }),
	}).then((r) => r.json());
	const conv = res?.conversation || (res?.id ? res : null);
	if (conv && conv.id && sh && typeof sh.selectDurableConversation === "function") {
		await sh.selectDurableConversation(conv);
	}
}

async function sendPromptSSE(prompt: string): Promise<void> {
	const trimmed = prompt.trim();
	const sh = getShell();
	const st = sh && typeof sh.getState === "function" ? sh.getState() : ({} as any);
	if (!trimmed || transcriptState.streaming || (st && st.canSend === false)) return;
	const durableConversationId = (st && st.activeDurableId) ? String(st.activeDurableId) : "";
	const trackSessionId = durableConversationId || ((st && st.activeSessionId) ? String(st.activeSessionId) : "");

	if (sh && typeof sh.getComposerExts === "function") {
		for (const ext of sh.getComposerExts()) {
			if (typeof ext.onBeforeSubmit === "function") {
				try {
					if (ext.onBeforeSubmit(trimmed, { shell: sh })) return;
				} catch {}
			}
		}
	}
	const harness = (st && st.activeHarness) ? String(st.activeHarness) : "pig";
	const cwd = (st && st.cwd) ? String(st.cwd) : "";
	const sessionPath = (st && st.activeSessionPath) ? String(st.activeSessionPath) : "";
	const model = (st && st.activeModel) ? String(st.activeModel) : "";
	const thinking = (st && typeof st.thinkingLevel === "string" && st.thinkingLevel) ? st.thinkingLevel : "";
	if (sh && typeof sh.setRoute === "function" && st && st.activeRoute !== "coding") {
		sh.setRoute("coding");
	}

	transcriptState.turns.push({
		id: "u-" + Date.now(),
		role: "user",
		harness,
		text: trimmed,
		thinking: "",
		tools: [],
		error: "",
		timestamp: new Date().toISOString(),
	});

	const assistantTurn: TurnItem = {
		id: "a-" + Date.now(),
		role: "assistant",
		harness,
		text: "",
		thinking: "",
		tools: [],
		error: "",
		timestamp: new Date().toISOString(),
	};
	transcriptState.turns.push(assistantTurn);
	transcriptState.loadState = "ready";
	transcriptState.streaming = true;
	transcriptState.activeRunId = "";
	if (sh && typeof sh.setState === "function") {
		sh.setState({ streaming: true, activeRunId: null, activeRoute: "coding" });
	}
	if (trackSessionId) {
		window.dispatchEvent(new CustomEvent("pig-roam:session-run-state", { detail: { sessionId: trackSessionId, working: true, status: "active" } }));
	}
	notifyTranscript();
	try {
		const resp = await fetch("/api/chat/stream", {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({ harness, prompt: trimmed, cwd, sessionPath, model, thinkingLevel: thinking, durableConversationId }),
		});
		const runHeader = resp.headers.get("X-Pig-Roam-Run-ID");
		if (runHeader) {
			transcriptState.activeRunId = runHeader;
			if (sh && typeof sh.setState === "function") {
				sh.setState({ activeRunId: runHeader });
			}
		}
		if (!resp.ok || !resp.body) {
			let errMsg = "Stream request failed (" + resp.status + ")";
			try {
				const rawErr = await resp.text();
				if (rawErr) {
					try {
						const parsed = JSON.parse(rawErr);
						if (parsed && typeof parsed.error === "string" && parsed.error.trim()) {
							errMsg = parsed.error.trim();
						} else if (parsed && typeof parsed.message === "string" && parsed.message.trim()) {
							errMsg = parsed.message.trim();
						} else {
							errMsg = rawErr.slice(0, 300);
						}
					} catch {
						errMsg = rawErr.slice(0, 300);
					}
				}
			} catch {}
			assistantTurn.error = errMsg;
			return;
		}

		const reader = resp.body.getReader();
		const decoder = new TextDecoder();
		let buf = "";

		while (true) {
			const { value, done } = await reader.read();
			if (done) break;
			buf += decoder.decode(value, { stream: true });
			let idx = buf.indexOf("\n\n");
			while (idx !== -1) {
				const frame = buf.slice(0, idx);
				buf = buf.slice(idx + 2);
				idx = buf.indexOf("\n\n");

				let dataLine = "";
				for (const line of frame.split("\n")) {
					if (line.startsWith("data:")) {
						dataLine += line.slice(5).trim();
					}
				}
				if (!dataLine) continue;
				try {
					const ev = JSON.parse(dataLine);
					if (ev.runId) transcriptState.activeRunId = String(ev.runId);
					if (ev.type === "text_delta" && ev.text) {
						assistantTurn.text += String(ev.text);
					} else if (ev.type === "thinking_delta" && ev.text) {
						assistantTurn.thinking += String(ev.text);
					} else if (ev.type === "tool_start") {
						assistantTurn.tools.push({
							id: String(ev.toolId || ("tool-" + assistantTurn.tools.length)),
							name: String(ev.toolName || "tool"),
							args: String(ev.args || ""),
							result: "",
							status: "running",
						});
					} else if (ev.type === "tool_end") {
						const match = assistantTurn.tools.find((t) => t.id === ev.toolId) ||
							assistantTurn.tools[assistantTurn.tools.length - 1];
						if (match) {
							match.result = String(ev.result || "");
							match.status = ev.isError ? "err" : "ok";
						}
					} else if (ev.type === "compaction") {
						transcriptState.turns.push({
							id: "cmp-" + Date.now(),
							kind: "compaction",
							markerKind: "compacted",
							role: "system",
							harness,
							text: String(ev.text || "Context compacted"),
							thinking: "",
							tools: [],
							error: "",
							timestamp: new Date().toISOString(),
						});
					} else if (ev.type === "done" && ev.error === "cancelled") {
						assistantTurn.stopped = true;
					} else if (ev.type === "error" && ev.error) {
						const rawErr = String(ev.error);
						const rw = rewriteProviderAuthError(harness || "provider", rawErr);
						assistantTurn.error = rw.category !== "unknown" ? (rw.message + " " + rw.action) : rawErr;
					} else if (ev.type === "run_failed" && (ev.error || ev.detail)) {
						const rawErr = String(ev.detail || ev.error);
						const rw = rewriteProviderAuthError(harness || "provider", rawErr);
						transcriptState.runFailure = rw.category !== "unknown" ? (rw.message + " " + rw.action) : rawErr;
					}
					notifyTranscript();
				} catch {}
			}
		}
	} catch (err) {
		assistantTurn.error = String(err);
	} finally {
		transcriptState.streaming = false;
		transcriptState.activeRunId = "";
		transcriptState.queued = [];
		if (sh && typeof sh.setState === "function") {
			sh.setState({ streaming: false, activeRunId: null });
		}
		if (trackSessionId) {
			const errTxt = assistantTurn.error || transcriptState.runFailure || "";
			window.dispatchEvent(new CustomEvent("pig-roam:session-run-state", {
				detail: {
					sessionId: trackSessionId,
					working: false,
					status: errTxt ? "error" : "idle",
					error: errTxt,
				},
			}));
		}
		notifyTranscript();
		if (!assistantTurn.error && durableConversationId && sh && typeof sh.selectDurableConversation === "function") {
			void sh.selectDurableConversation(durableConversationId);
		}
	}
}

async function stopActiveRun(): Promise<void> {
	const runId = transcriptState.activeRunId;
	try {
		await fetch("/api/chat/stop", {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({ runId }),
		});
	} catch {}
}

function parseToolArgs(raw: string): Record<string, any> | null {
	if (!raw) return null;
	const trimmed = raw.trim();
	if (!trimmed.startsWith("{")) return null;
	try {
		const parsed = JSON.parse(trimmed);
		return parsed && typeof parsed === "object" ? parsed : null;
	} catch {
		return null;
	}
}

function createStatusPill(status: string): HTMLElement {
	const pill = document.createElement("span");
	pill.textContent = status;
	const bg = status === "err"
		? "rgba(244,148,140,0.18)"
		: (status === "running" ? "rgba(240,198,116,0.18)" : "var(--accent-soft, rgba(37,201,155,0.16))");
	const fg = status === "err"
		? "var(--err, #f4948c)"
		: (status === "running" ? "var(--warn, #f0c674)" : "var(--accent, #25c99b)");
	pill.style.cssText =
		"font-family:var(--pg-font-mono, monospace);font-size:10.5px;font-weight:700;" +
		"padding:1px 7px;border-radius:999px;flex-shrink:0;text-transform:lowercase;" +
		"background:" + bg + ";color:" + fg + ";";
	return pill;
}

function copyTextToClipboard(text: string, onDone: () => void): void {
	if (!text) return;
	if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
		navigator.clipboard.writeText(text).then(onDone).catch(() => {});
		return;
	}
	try {
		const tmp = document.createElement("textarea");
		tmp.value = text;
		document.body.appendChild(tmp);
		tmp.select();
		document.execCommand("copy");
		tmp.remove();
		onDone();
	} catch {}
}

function createToolCopyButton(getText: () => string, title: string): HTMLButtonElement {
	const btn = document.createElement("button");
	btn.type = "button";
	btn.textContent = "Copy";
	btn.title = title;
	btn.style.cssText =
		"background:transparent;color:var(--text-muted);border:1px solid var(--border);" +
		"border-radius:5px;padding:1px 6px;font-size:10.5px;font-weight:600;cursor:pointer;flex-shrink:0;";
	btn.onclick = (ev: MouseEvent) => {
		ev.preventDefault();
		ev.stopPropagation();
		copyTextToClipboard(getText(), () => {
			btn.textContent = "Copied";
			window.setTimeout(() => { btn.textContent = "Copy"; }, 1400);
		});
	};
	return btn;
}

function formatCallWords(tc: ToolCallItem): string {
	const argsObj = parseToolArgs(tc.args);
	if (argsObj) {
		for (const val of Object.values(argsObj)) {
			if (typeof val === "string" && val.length > 0 && val.length <= 120) {
				return tc.name + " " + val;
			}
		}
	}
	return tc.name;
}

function callFailedStatus(status: string): boolean {
	return status === "err" || status === "error" || status === "interrupted";
}

function callStatusWord(status: string): string {
	switch (status) {
		case "running":
		case "pending":
			return "Running";
		case "parked":
			return "Waiting";
		case "err":
		case "error":
			return "Failed";
		case "interrupted":
			return "Interrupted";
		case "cancelled":
			return "Cancelled";
		default:
			return "";
	}
}

function formatStepDuration(ms?: number): string {
	if (typeof ms !== "number" || !Number.isFinite(ms) || ms < 0) return "";
	if (ms < 1000) return Math.round(ms) + "ms";
	return (ms / 1000).toFixed(ms < 10_000 ? 1 : 0) + "s";
}

function stripHarnessDiagnostics(raw: string): string {
	if (!raw) return "";
	return raw.replace(/<harness>[\s\S]*?<\/harness>/gi, "").trimEnd();
}

function shownCallOutput(tc: ToolCallItem): string {
	const own = stripHarnessDiagnostics(tc.result || "");
	if (own !== "" || !callFailedStatus(tc.status)) return own;
	const diags = Array.isArray(tc.diagnostics) ? tc.diagnostics : [];
	return diags.filter((d) => d.severity === "error").map((d) => d.message).join("\n");
}

function fileBasename(p: string | undefined): string {
	if (!p) return "";
	const parts = p.split("/").filter(Boolean);
	return parts.length > 0 ? parts[parts.length - 1] : p;
}

function firstNonEmptyLine(text: string): string | undefined {
	for (const line of text.split("\n")) {
		const t = line.trim();
		if (t !== "") return t;
	}
	return undefined;
}

function lastNonEmptyLine(text: string): string | undefined {
	const lines = text.split("\n");
	for (let i = lines.length - 1; i >= 0; i--) {
		const t = lines[i].trim();
		if (t !== "") return t;
	}
	return undefined;
}

const SEARCH_CMD_RE = /^\s*(rg|grep|egrep|fgrep|find|fd|ag|ack)(\s|$)/;
const EXIT_CODE_RE = /Command exited with code (\d+)/;
const KEPT_EXIT_RE = /^Command exited with code (\d+)$/;
const TIMED_OUT_RE = /^Command timed out\b/m;
const ABORTED_RE = /^Command aborted\b/m;
const MODEL_HINT_RE = /\s*Use offset=\d+ to continue\.$/;
const FULL_OUTPUT_PREFIX_RE = /^Full output:\s*/;
const SCRIPT_HEADER_RE = /^Script (?:completed|failed)\nWall time [\d.]+ seconds\nOutput:(?:\n\n?|$)/;

function bashFailureWord(tc: ToolCallItem): string | undefined {
	if (!callFailedStatus(tc.status)) return undefined;
	if (tc.status === "interrupted") return "Interrupted";
	const diags = Array.isArray(tc.diagnostics) ? tc.diagnostics : [];
	const exitDiag = diags.find((d) => d.code === "exit_code")?.message ?? "";
	const kept = diags.length === 0 && tc.result ? stripHarnessDiagnostics(tc.result) : "";
	const code = EXIT_CODE_RE.exec(exitDiag)?.[1] ?? KEPT_EXIT_RE.exec(kept)?.[1];
	if (code !== undefined) return "exit " + code;
	const errs = diags.filter((d) => d.severity === "error" && d.code !== "exit_code").map((d) => d.message).join("\n") || kept;
	if (TIMED_OUT_RE.test(errs)) return "timed out";
	if (ABORTED_RE.test(errs)) return "aborted";
	return "Failed";
}

function fileFailureText(tc: ToolCallItem, filePath?: string): string | undefined {
	if (!callFailedStatus(tc.status)) return undefined;
	const diags = Array.isArray(tc.diagnostics) ? tc.diagnostics : [];
	const lastErr = [...diags].reverse().find((d) => d.severity === "error")?.message?.trim();
	const target = lastErr || stripHarnessDiagnostics(tc.result || "");
	if (filePath && target) {
		if (/^ENOENT:|\bError code: not_found\.$/.test(target)) return "No such file: " + filePath;
		if (/^E(ACCES|PERM):|\bError code: permission_denied\.$/.test(target)) return "No permission: " + filePath;
		if (/^EISDIR:|\bError code: is_directory\.$/.test(target)) return "A folder, not a file: " + filePath;
	}
	return firstNonEmptyLine(stripHarnessDiagnostics(tc.result || "")) ?? (lastErr ? firstNonEmptyLine(lastErr) : undefined);
}

function codingCardWords(tc: ToolCallItem): { title: string; description?: string; failureWord?: string } {
	const lower = tc.name.toLowerCase();
	const argsObj = parseToolArgs(tc.args);
	const running = tc.status === "running" || tc.status === "pending";
	const failed = callFailedStatus(tc.status);
	const out = shownCallOutput(tc);

	if (lower === "bash" || lower === "shell" || lower === "sh" || lower === "exec" || lower === "run_command") {
		const cmd = typeof argsObj?.command === "string" ? argsObj.command : "";
		const shownCmd = running ? (firstNonEmptyLine(cmd) ?? "") : cmd;
		const isSearch = SEARCH_CMD_RE.test(cmd);
		const verb = running ? (isSearch ? "Searching" : "Running") : (isSearch ? "Searched" : "Ran");
		const title = shownCmd ? verb + " " + shownCmd : verb;
		const diags = Array.isArray(tc.diagnostics) ? tc.diagnostics : [];
		const cmdErrs = failed ? diags.filter((d) => d.severity === "error" && d.code !== "exit_code").map((d) => d.message).join("\n") : "";
		const desc = failed ? (firstNonEmptyLine(cmdErrs) ?? firstNonEmptyLine(out)) : lastNonEmptyLine(out);
		return { title, description: desc, failureWord: bashFailureWord(tc) };
	}

	const filePath = typeof argsObj?.path === "string" && argsObj.path !== "" ? argsObj.path : undefined;
	const base = fileBasename(filePath);
	if (lower === "read" || lower === "read_file") {
		const verb = running ? "Reading" : "Read";
		const title = base ? verb + " " + base : verb;
		const offset = typeof argsObj?.offset === "number" ? argsObj.offset : undefined;
		const limit = typeof argsObj?.limit === "number" ? argsObj.limit : undefined;
		const linesDesc = limit !== undefined
			? "Lines " + (offset ?? 1) + "–" + ((offset ?? 1) + limit - 1)
			: (offset !== undefined ? "From line " + offset : undefined);
		const desc = fileFailureText(tc, filePath) ?? linesDesc ?? filePath;
		return { title, description: desc, failureWord: tc.status === "interrupted" ? "Interrupted" : (failed ? "Failed" : undefined) };
	}
	if (lower === "write" || lower === "write_file") {
		const verb = running ? "Writing" : "Wrote";
		return {
			title: base ? verb + " " + base : verb,
			description: fileFailureText(tc, filePath) ?? filePath,
			failureWord: tc.status === "interrupted" ? "Interrupted" : (failed ? "Failed" : undefined),
		};
	}
	if (lower === "edit" || lower === "edit_file") {
		const verb = running ? "Editing" : "Edited";
		return {
			title: base ? verb + " " + base : verb,
			description: fileFailureText(tc, filePath) ?? filePath,
			failureWord: tc.status === "interrupted" ? "Interrupted" : (failed ? "Failed" : undefined),
		};
	}
	return {
		title: formatCallWords(tc),
		description: failed ? firstNonEmptyLine(out) : undefined,
		failureWord: callStatusWord(tc.status) || undefined,
	};
}

function editChangesText(tc: ToolCallItem): { code: string; language?: string } | null {
	const detailsDiff = tc.status === "ok" && tc.details && typeof tc.details.diff === "string" && tc.details.diff !== ""
		? tc.details.diff
		: undefined;
	if (detailsDiff !== undefined) return { code: detailsDiff, language: "diff" };
	const argsObj = parseToolArgs(tc.args);
	if (argsObj) {
		const given = typeof argsObj.edits === "string"
			? (() => { try { return JSON.parse(argsObj.edits); } catch { return undefined; } })()
			: argsObj.edits;
		const listed: any[] = Array.isArray(given) ? given : (given === undefined ? [] : [given]);
		const pairs = [...listed, { oldText: argsObj.oldText, newText: argsObj.newText }].filter(
			(e) => e && typeof e === "object" && typeof e.oldText === "string" && typeof e.newText === "string"
		);
		if (pairs.length > 0) {
			const hunks = pairs.map((e) => {
				const rem = String(e.oldText).split("\n").map((l) => "-" + l);
				const add = String(e.newText).split("\n").map((l) => "+" + l);
				return ["@@", ...rem, ...add].join("\n");
			});
			return { code: hunks.join("\n"), language: "diff" };
		}
		if (Object.keys(argsObj).length > 0) {
			return { code: JSON.stringify(argsObj, null, 2), language: "json" };
		}
	}
	if (tc.args) return { code: tc.args };
	return null;
}

function createCodeBlockSection(opts: {
	label: string;
	code: string;
	keep: "start" | "end";
	language?: string;
	error?: boolean;
	prompt?: string;
	copy?: string;
}): HTMLElement {
	const SHOWN = opts.keep === "end" ? 10 : 12;
	const DRAWN = 4096;
	const rawLines = opts.code === "" ? [] : (opts.code.endsWith("\n") ? opts.code.slice(0, -1) : opts.code).split("\n");
	let open = false;

	const sec = document.createElement("section");
	sec.className = "pg-tools-code-section";
	sec.dataset.toolsCode = opts.keep;
	if (opts.error) sec.dataset.toolsCodeError = "";

	const head = document.createElement("span");
	head.className = "pg-tools-code-head";
	const lbl = document.createElement("span");
	lbl.className = "pg-tools-code-label";
	lbl.textContent = opts.label;
	const copyBtn = createToolCopyButton(() => opts.copy ?? opts.code, "Copy " + opts.label);
	head.append(lbl, copyBtn);

	const box = document.createElement("div");
	box.className = "pg-tools-code-box";
	if (opts.prompt !== undefined) {
		const pEl = document.createElement("span");
		pEl.className = "pg-tools-code-prompt";
		pEl.dataset.toolsCodePrompt = "";
		const sign = document.createElement("span");
		sign.className = "pg-tools-code-prompt-sign";
		sign.setAttribute("aria-hidden", "true");
		sign.textContent = "$ ";
		pEl.append(sign, document.createTextNode(opts.prompt));
		box.append(pEl);
	}

	const linesEl = document.createElement("pre");
	linesEl.className = "pg-tools-code-lines";
	linesEl.dataset.toolsCodeLines = "";

	const previewSlice = () => {
		if (open) return { lines: rawLines, cut: false };
		const taken = opts.keep === "start" ? rawLines.slice(0, SHOWN) : rawLines.slice(-SHOWN);
		let left = DRAWN;
		const kept: string[] = [];
		let cut = taken.length < rawLines.length;
		const order = opts.keep === "start" ? taken : [...taken].reverse();
		for (const line of order) {
			if (left <= 0) { cut = true; break; }
			const part = line.length <= left ? line : (opts.keep === "start" ? line.slice(0, left) : line.slice(-left));
			if (part.length < line.length) cut = true;
			kept.push(part);
			left -= part.length;
		}
		return { lines: opts.keep === "start" ? kept : kept.reverse(), cut };
	};

	const renderBody = (cut: boolean) => {
		const cur = previewSlice();
		linesEl.dataset.toolsCodeState = open ? "open" : (cut ? "cut" : "whole");
		linesEl.innerHTML = "";
		if (opts.language === "diff") {
			for (const line of cur.lines) {
				const row = document.createElement("div");
				let cls = "pg-diff-line";
				if (line.startsWith("+") && !line.startsWith("+++")) cls += " add";
				else if (line.startsWith("-") && !line.startsWith("---")) cls += " del";
				else if (line.startsWith("@@")) cls += " hunk";
				row.className = cls;
				row.textContent = line || " ";
				linesEl.append(row);
			}
		} else {
			linesEl.textContent = cur.lines.join("\n");
		}
	};

	const initial = previewSlice();
	renderBody(initial.cut);
	box.append(linesEl);
	sec.append(head, box);

	if (initial.cut) {
		const toggleBtn = document.createElement("button");
		toggleBtn.type = "button";
		toggleBtn.className = "pg-tools-code-toggle";
		const syncToggle = () => {
			toggleBtn.setAttribute("aria-expanded", open ? "true" : "false");
			if (open) {
				toggleBtn.textContent = opts.keep === "end"
					? ("Show the last " + SHOWN + " lines")
					: ("Show the first " + SHOWN + " lines");
			} else {
				toggleBtn.textContent = rawLines.length === 1 ? "Show all" : ("Show all " + rawLines.length + " lines");
			}
		};
		syncToggle();
		toggleBtn.onclick = () => {
			open = !open;
			renderBody(initial.cut);
			syncToggle();
		};
		sec.append(toggleBtn);
	}
	return sec;
}

function appendStepNotes(detail: HTMLElement, diagnostics?: ToolDiagnosticItem[]): void {
	if (!Array.isArray(diagnostics)) return;
	for (const d of diagnostics) {
		if (d.severity === "warn" || (d.severity === "info" && d.code === "truncated")) {
			const note = document.createElement("p");
			note.className = "pg-step-note";
			note.dataset.stepNote = "";
			note.textContent = d.message.replace(MODEL_HINT_RE, "");
			detail.append(note);
		}
	}
}

function appendStepEnd(head: HTMLElement, failureWord: string | undefined, status: string, durationMs?: number): void {
	const durText = formatStepDuration(durationMs);
	const isFailed = callFailedStatus(status);
	const word = isFailed ? (failureWord || callStatusWord(status)) : (status === "cancelled" || status === "running" || status === "pending" || status === "parked" ? callStatusWord(status) : undefined);
	if (!word && !durText) return;
	const statusEl = document.createElement("span");
	statusEl.className = "pg-call-status";
	if (word) {
		const wSpan = document.createElement("span");
		if (isFailed) {
			wSpan.className = "pg-step-failure";
			wSpan.dataset.stepFailure = "";
		} else {
			wSpan.className = "pg-step-ended";
			wSpan.dataset.stepEnded = "";
		}
		wSpan.textContent = word;
		statusEl.append(wSpan);
	}
	if (durText) {
		const tSpan = document.createElement("span");
		tSpan.className = "pg-step-time";
		tSpan.dataset.stepTime = "";
		tSpan.textContent = (word ? " · " : "") + durText;
		statusEl.append(tSpan);
	}
	head.append(statusEl);
}

function safeLoopbackForwardURL(raw: unknown): string | null {
	if (typeof raw !== "string") return null;
	const s = raw.trim();
	if (!s) return null;
	try {
		const u = new URL(s);
		if (u.protocol !== "http:" && u.protocol !== "https:") return null;
		const host = u.hostname.toLowerCase();
		if (host !== "127.0.0.1" && host !== "::1" && host !== "[::1]" && host !== "localhost") return null;
		return u.toString();
	} catch {
		return null;
	}
}

function portsToolAction(lower: string): "open" | "list" | "close" | null {
	if (lower === "pi__ports__forwards__open" || lower === "forward_port" || lower === "ports_open") return "open";
	if (lower === "pi__ports__forwards__list" || lower === "list_port_forwards" || lower === "ports_list") return "list";
	if (lower === "pi__ports__forwards__close" || lower === "close_port_forward" || lower === "ports_close") return "close";
	return null;
}

function portsCardWords(tc: ToolCallItem, action: "open" | "list" | "close") {
	const argsObj = parseToolArgs(tc.args);
	const running = tc.status === "running" || tc.status === "pending";
	const failed = callFailedStatus(tc.status);
	const portNum = typeof argsObj?.port === "number" ? argsObj.port : (typeof argsObj?.localPort === "number" ? argsObj.localPort : undefined);
	const portObj = portNum !== undefined ? ("port " + portNum) : "port";
	let title = "";
	if (action === "open") title = (running ? "Forwarding " : "Forwarded ") + portObj;
	else if (action === "list") title = running ? "Listing port forwards" : "Listed port forwards";
	else title = (running ? "Closing " : "Closed ") + portObj;
	return {
		title,
		description: failed ? firstNonEmptyLine(shownCallOutput(tc)) : undefined,
		failureWord: callStatusWord(tc.status) || undefined,
	};
}

function renderPortsCardBody(tc: ToolCallItem, action: "open" | "list" | "close"): HTMLElement {
	const argsObj = parseToolArgs(tc.args);
	const portNum = typeof argsObj?.port === "number" ? argsObj.port : (typeof argsObj?.localPort === "number" ? argsObj.localPort : undefined);
	const nameArg = typeof argsObj?.name === "string" ? argsObj.name.trim() : "";
	const wrap = document.createElement("div");
	wrap.className = "pg-ports-card";
	wrap.dataset.portsCard = action === "list" ? "list" : String(portNum ?? "port");

	if (action === "close") {
		const line = document.createElement("div");
		line.className = "pg-ports-line";
		line.dataset.portsCardClosed = "";
		const lbl = document.createElement("span");
		lbl.className = "pg-ports-name";
		lbl.textContent = (nameArg ? (nameArg + " · ") : "") + (portNum !== undefined ? ("Port " + portNum) : "Port");
		const tag = document.createElement("span");
		tag.className = "pg-ports-none";
		tag.textContent = "Closed";
		line.append(lbl, tag);
		wrap.append(line);
		return wrap;
	}

	let parsedOut: any = null;
	try {
		if (tc.result && tc.result.trim().startsWith("{")) parsedOut = JSON.parse(tc.result);
	} catch {}
	const rows: any[] = Array.isArray(parsedOut?.forwards)
		? parsedOut.forwards
		: (parsedOut?.forward ? [parsedOut.forward] : []);

	if (rows.length === 0 && portNum !== undefined) {
		rows.push({
			id: typeof argsObj?.id === "string" ? argsObj.id : ("port-" + portNum),
			name: nameArg,
			localPort: portNum,
			url: "http://127.0.0.1:" + portNum,
		});
	}

	for (const fw of rows) {
		const p = fw?.localPort ?? fw?.port ?? portNum;
		const line = document.createElement("div");
		line.className = "pg-ports-line";
		line.dataset.portsCardForward = String(fw?.id || p || "forward");
		const lbl = document.createElement("span");
		lbl.className = "pg-ports-name";
		lbl.textContent = (fw?.name ? (String(fw.name) + " · ") : "") + "Port " + String(p ?? "");
		line.append(lbl);
		const safeURL = safeLoopbackForwardURL(fw?.url);
		if (safeURL) {
			const openLink = document.createElement("a");
			openLink.href = safeURL;
			openLink.target = "_blank";
			openLink.rel = "noopener noreferrer";
			openLink.dataset.portsCardOpen = "";
			openLink.textContent = "Open";
			const copyBtn = createToolCopyButton(() => safeURL, "Copy link");
			line.append(openLink, copyBtn);
		} else {
			const noAddr = document.createElement("span");
			noAddr.className = "pg-ports-none";
			noAddr.textContent = "No address";
			line.append(noAddr);
		}
		wrap.append(line);
	}
	if (rows.length === 0) {
		const empty = document.createElement("span");
		empty.className = "pg-ports-none";
		empty.textContent = "No ports forwarded.";
		wrap.append(empty);
	}
	return wrap;
}

function renderUpstreamCallCard(tc: ToolCallItem, place: "run" | "script" = "run"): HTMLElement {
	const lower = tc.name.toLowerCase();
	const isBuiltinCoding = ["bash", "shell", "sh", "exec", "run_command", "read", "read_file", "write", "write_file", "edit", "edit_file"].includes(lower);
	const portsAct = portsToolAction(lower);
	const statusAttr = tc.status === "err" ? "error" : (tc.status === "ok" ? "done" : tc.status);
	const card = document.createElement("div");
	card.className = "pg-call-card";
	card.dataset.transcriptCall = tc.name;
	card.dataset.status = statusAttr;

	const meta = isBuiltinCoding
		? codingCardWords(tc)
		: portsAct !== null
			? portsCardWords(tc, portsAct)
			: {
				title: formatCallWords(tc),
				description: callFailedStatus(tc.status) ? firstNonEmptyLine(shownCallOutput(tc)) : undefined,
				failureWord: callStatusWord(tc.status) || undefined,
			};

	const head = document.createElement("p");
	head.className = "pg-call-head";
	const words = document.createElement("span");
	words.className = "pg-call-words";
	words.textContent = meta.title;
	words.title = meta.title;
	head.append(words);
	appendStepEnd(head, meta.failureWord, tc.status, tc.durationMs);
	card.append(head);

	const detail = document.createElement("div");
	detail.className = "pg-call-detail";
	if (meta.description) {
		const desc = document.createElement("p");
		desc.className = "pg-call-caption";
		desc.textContent = meta.description;
		detail.append(desc);
	}

	const argsObj = parseToolArgs(tc.args);
	const failed = callFailedStatus(tc.status);
	const outText = shownCallOutput(tc);
	const images = Array.isArray(tc.images) ? tc.images : [];
	const filePath = typeof argsObj?.path === "string" && argsObj.path !== "" ? argsObj.path : undefined;
	const activeCwd = (() => {
		try { return getShell().getState()?.cwd || undefined; } catch { return undefined; }
	})();
	if (filePath && (lower === "read" || lower === "read_file" || lower === "write" || lower === "write_file" || lower === "edit" || lower === "edit_file")) {
		detail.append(createFileLink({ path: filePath, cwd: activeCwd, showDownload: true }));
	}
	let renderedOwnPart = false;
	let hasShownOutput = outText !== "" || images.length > 0;

	if (portsAct !== null) {
		renderedOwnPart = true;
		detail.append(renderPortsCardBody(tc, portsAct));
		if (failed && outText) {
			detail.append(createCodeBlockSection({ label: "Error", code: outText, keep: "start", error: true }));
		}
	} else if (lower === "bash" || lower === "shell" || lower === "sh" || lower === "exec" || lower === "run_command") {
		renderedOwnPart = true;
		const cmd = typeof argsObj?.command === "string" ? argsObj.command : "";
		detail.append(createCodeBlockSection({
			label: "Terminal",
			code: outText,
			keep: "end",
			prompt: cmd,
			error: failed,
			copy: outText === "" ? "$ " + cmd : "$ " + cmd + "\n" + outText,
		}));
		const diags = Array.isArray(tc.diagnostics) ? tc.diagnostics : [];
		const cmdErrors = failed ? diags.filter((d) => d.severity === "error" && d.code !== "exit_code").map((d) => d.message).join("\n") : "";
		if (cmdErrors) {
			const ce = document.createElement("p");
			ce.className = "pg-tools-command-error";
			ce.dataset.toolsCommandError = "";
			ce.textContent = cmdErrors;
			detail.append(ce);
		}
		const spilled = diags.find((d) => d.code === "full_output")?.message?.replace(FULL_OUTPUT_PREFIX_RE, "");
		if (spilled) {
			const sp = document.createElement("p");
			sp.className = "pg-tools-command-spilled";
			sp.dataset.toolsCommandSpilled = "";
			sp.textContent = "The whole output is in " + spilled;
			detail.append(sp);
		}
	} else if (lower === "write" || lower === "write_file") {
		renderedOwnPart = true;
		const content = typeof argsObj?.content === "string" ? argsObj.content : undefined;
		if (content !== undefined) {
			detail.append(createCodeBlockSection({ label: "Content", code: content, keep: "start" }));
		}
		if (failed && outText) {
			detail.append(createCodeBlockSection({ label: "Error", code: outText, keep: "start", error: true }));
		}
	} else if (lower === "edit" || lower === "edit_file") {
		renderedOwnPart = true;
		const changes = editChangesText(tc);
		if (changes) {
			detail.append(createCodeBlockSection({ label: "Changes", code: changes.code, language: changes.language, keep: "start" }));
		}
		if (failed && outText) {
			detail.append(createCodeBlockSection({ label: "Error", code: outText, keep: "start", error: true }));
		}
	} else if (lower === "read" || lower === "read_file") {
		// ERNDL-1678: picture read's panel is the picture alone (never "No output.")
		if (images.length > 0) {
			const grid = createTranscriptImageGrid(images);
			if (grid.el) detail.append(grid.el);
		} else if (filePath && !failed) {
			const pKind = classifyPreviewFile(filePath).kind;
			if (pKind === "image" || pKind === "audio" || pKind === "video") {
				const fp = createFilePreview({ path: filePath, cwd: activeCwd, place: "inline" });
				detail.append(fp.el);
				hasShownOutput = true;
			}
		}
		if (outText && (images.length === 0 || failed)) {
			detail.append(createCodeBlockSection({ label: failed ? "Error" : "Output", code: outText, keep: "start", error: failed }));
		}
	} else {
		const argsText = argsObj ? JSON.stringify(argsObj, null, 2) : (tc.args || "");
		if (argsText) {
			detail.append(createCodeBlockSection({ label: "Arguments", code: argsText, keep: "start", language: argsObj ? "json" : undefined }));
		}
		if (images.length > 0) {
			const grid = createTranscriptImageGrid(images);
			if (grid.el) detail.append(grid.el);
		}
		if (outText && (images.length === 0 || failed)) {
			detail.append(createCodeBlockSection({ label: failed ? "Error" : "Output", code: outText, keep: "start", error: failed }));
		}
	}

	// ERNDL-1678 stepLines single status/note table:
	if (tc.status === "parked") {
		const st = document.createElement("p");
		st.className = "pg-step-note";
		st.textContent = "Waiting";
		detail.append(st);
	} else if ((tc.status === "running" || tc.status === "pending") && !renderedOwnPart && !hasShownOutput) {
		const st = document.createElement("p");
		st.className = "pg-step-note";
		st.textContent = "Running…";
		detail.append(st);
	} else if (!renderedOwnPart && !hasShownOutput && tc.status !== "running" && tc.status !== "pending") {
		const note = document.createElement("p");
		note.className = "pg-step-note";
		note.textContent = place === "script" ? "its output isn't kept" : "No output.";
		detail.append(note);
	}

	appendStepNotes(detail, tc.diagnostics);
	card.append(detail);
	return card;
}

function renderBashToolCard(tc: ToolCallItem): HTMLElement {
	return renderUpstreamCallCard(tc);
}

function renderFileToolCard(tc: ToolCallItem): HTMLElement {
	return renderUpstreamCallCard(tc);
}

function renderSearchToolCard(tc: ToolCallItem): HTMLElement {
	return renderUpstreamCallCard(tc);
}

function renderCodemodeToolCard(tc: ToolCallItem): HTMLElement {
	const card = document.createElement("div");
	card.className = "pg-call-card";
	card.dataset.transcriptCall = tc.name;
	card.dataset.status = tc.status === "err" ? "error" : (tc.status === "running" || tc.status === "pending" ? "running" : "done");

	const parsed = parseToolArgs(tc.args);
	const code = parsed && typeof parsed.code === "string" ? parsed.code : "";
	const firstComment = code
		? code.split("\n").map((l) => l.trim()).find((l) => l !== "")?.match(/^\/\/\s*(.+)$/)?.[1]
		: undefined;
	const rawOut = stripHarnessDiagnostics(tc.result || "");
	const scriptErrIdx = rawOut.lastIndexOf("\nScript error:\n");
	const scriptErrLine = scriptErrIdx !== -1 ? firstNonEmptyLine(rawOut.slice(scriptErrIdx + "\nScript error:\n".length)) : undefined;

	const head = document.createElement("p");
	head.className = "pg-call-head";
	const words = document.createElement("span");
	words.className = "pg-call-words";
	words.textContent = (tc.status === "running" || tc.status === "pending") ? "Running a script" : "Ran a script";
	head.append(words);
	appendStepEnd(head, tc.status === "err" ? "Failed" : undefined, tc.status, tc.durationMs);
	card.append(head);

	const detail = document.createElement("div");
	detail.className = "pg-call-detail";
	detail.dataset.transcriptScript = "";
	const descText = (tc.status === "err" ? scriptErrLine : undefined) ?? firstComment;
	if (descText) {
		const desc = document.createElement("p");
		desc.className = "pg-call-caption";
		desc.textContent = descText;
		detail.append(desc);
	}
	if (code) {
		detail.append(createCodeBlockSection({ label: "Script", code, keep: "start", language: "javascript" }));
	}

	// ERNDL-1678: code mode nested calls each on one expandable line
	const nestedCalls: NestedCallItem[] = Array.isArray(tc.calls)
		? tc.calls
		: (Array.isArray(tc.details?.calls) ? tc.details!.calls : []);
	if (nestedCalls.length > 0) {
		const failedCount = nestedCalls.filter((n) => n.status === "error" || n.status === "err").length;
		const callsLabel = document.createElement("p");
		callsLabel.className = "pg-call-caption";
		callsLabel.dataset.transcriptScriptCalls = "";
		callsLabel.textContent = (nestedCalls.length === 1 ? "1 call" : nestedCalls.length + " calls") +
			(failedCount > 0 ? ", " + failedCount + " failed" : "");
		detail.append(callsLabel);

		const list = document.createElement("div");
		list.className = "pg-nested-list";
		for (const nc of nestedCalls) {
			const nestedItem: ToolCallItem = {
				id: String(nc.toolCall || nc.id || ""),
				name: String(nc.name || "tool"),
				args: String(nc.args || ""),
				result: String(nc.error ?? nc.output ?? ""),
				status: nc.status === "ok" || nc.status === "done"
					? "ok"
					: (nc.status === "error" || nc.status === "err" ? "err" : (nc.status === "cancelled" ? "cancelled" : (nc.status === "parked" ? "parked" : "running"))),
				durationMs: nc.durationMs,
			};
			const det = document.createElement("details");
			det.className = "pg-nested-step";
			det.dataset.transcriptNested = nestedItem.name;
			const sum = document.createElement("summary");
			sum.className = "pg-nested-summary";
			const nMeta = codingCardWords(nestedItem);
			const nTitle = document.createElement("span");
			nTitle.textContent = nMeta.title;
			sum.append(nTitle);
			appendStepEnd(sum, nMeta.failureWord, nestedItem.status, nestedItem.durationMs);
			det.append(sum, renderUpstreamCallCard(nestedItem, "script"));
			list.append(det);
		}
		detail.append(list);
	}

	const cleanedScriptOut = rawOut.replace(SCRIPT_HEADER_RE, "").trimEnd();
	if (cleanedScriptOut) {
		detail.append(createCodeBlockSection({ label: "Output", code: cleanedScriptOut, keep: "start", error: callFailedStatus(tc.status) }));
	}
	if (Array.isArray(tc.images) && tc.images.length > 0) {
		const grid = createTranscriptImageGrid(tc.images);
		if (grid.el) detail.append(grid.el);
	}
	card.append(detail);
	return card;
}

function renderSenderLine(sender: { kind: "person" | "agent" | "subagent"; name?: string; intent?: "answered" | "failed" }): HTMLElement {
	const el = document.createElement("div");
	el.className = "pg-sender-line";
	el.dataset.transcriptSender = sender.kind;
	if (sender.kind === "person") {
		el.textContent = sender.name || "Someone";
		return el;
	}
	const icon = document.createElement("span");
	icon.setAttribute("aria-hidden", "true");
	icon.textContent = "🤖";
	const lbl = document.createElement("span");
	if (sender.kind === "subagent") {
		lbl.textContent = sender.intent === "failed" ? ((sender.name || "Subagent") + " (failed)") : (sender.name || "Subagent");
	} else {
		lbl.textContent = sender.name || "Agent";
	}
	el.append(icon, lbl);
	return el;
}

function renderFallbackToolCard(tc: ToolCallItem): HTMLElement {
	return renderUpstreamCallCard(tc);
}

function mountToolCard(tc: ToolCallItem, sh: any): HTMLElement {
	const spec = sh && typeof sh.getToolCard === "function"
		? (sh.getToolCard(tc.name) || sh.getToolCard(tc.name.toLowerCase()))
		: null;
	if (spec && typeof spec.render === "function") {
		const host = document.createElement("div");
		host.className = "pg-tool-card-host";
		try {
			spec.render(host, tc);
			if (host.childNodes.length > 0) {
				return host;
			}
		} catch {}
	} else if (typeof spec === "function") {
		const host = document.createElement("div");
		host.className = "pg-tool-card-host";
		try {
			const ret = spec.length >= 2 ? spec(host, tc) : spec(tc);
			if (ret instanceof HTMLElement) return ret;
			if (host.childNodes.length > 0) return host;
		} catch {}
	}
	return renderFallbackToolCard(tc);
}

export default defineFacet(() => {
	const shRoot: any = getShell();
	const cardDisposers: Array<() => void> = [];
	if (shRoot && typeof shRoot.registerToolCard === "function") {
		const reg = (id: string, names: string[], order: number, fn: (tc: ToolCallItem) => HTMLElement) => {
			const set = new Set(names.map((n) => n.toLowerCase()));
			const d = shRoot.registerToolCard({
				id,
				order,
				match: (toolName: string) => set.has(String(toolName || "").toLowerCase()),
				render(el: HTMLElement, tool: ToolCallItem) {
					el.innerHTML = "";
					el.append(fn(tool));
				},
			});
			if (typeof d === "function") cardDisposers.push(d);
		};
		reg("pig-roam.toolcard.bash", ["bash", "shell", "sh", "exec", "run_command"], 80, renderBashToolCard);
		reg("pig-roam.toolcard.file", ["read", "write", "edit", "read_file", "write_file", "edit_file"], 80, renderFileToolCard);
		reg("pig-roam.toolcard.search", ["grep", "glob", "search", "find"], 80, renderSearchToolCard);
		reg("pig-roam.toolcard.codemode", ["codemode", "eval", "script"], 80, renderCodemodeToolCard);
	}

	const disposeTimeline = registerView({
		id: "pig-roam.transcript.timeline",
		slot: "transcript",
		title: "Transcript",
		order: 10,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";
			el.style.cssText = "flex:1;min-height:0;display:flex;flex-direction:column;overflow:hidden;position:relative;";

			// Minimal SessionHeader (upstream session-header.tsx)
			const sessionHeader = document.createElement("div");
			sessionHeader.className = "pig-roam-session-header";
			sessionHeader.dataset.codingSessionHeader = "";
			sessionHeader.style.cssText =
				"display:flex;align-items:center;justify-content:space-between;gap:10px;" +
				"padding:16px 20px 8px;border-bottom:0;background:var(--bg);flex-shrink:0;";

			const shLeft = document.createElement("div");
			shLeft.style.cssText = "display:flex;align-items:center;gap:8px;min-width:0;flex:1;";

			const mobileRailBtn = document.createElement("button");
			mobileRailBtn.type = "button";
			mobileRailBtn.className = "pg-mobile-rail-btn";
			mobileRailBtn.textContent = "☰";
			mobileRailBtn.title = "Open sessions drawer";
			mobileRailBtn.setAttribute("aria-label", "Open sessions drawer");
			mobileRailBtn.onclick = () => {
				window.dispatchEvent(new CustomEvent("pig-roam:toggle-sidebar"));
			};

			const statusDot = document.createElement("span");
			statusDot.style.cssText =
				"width:8px;height:8px;border-radius:999px;background:var(--accent);flex-shrink:0;";

			const shTitle = document.createElement("h2");
			shTitle.textContent = "New session";
			shTitle.style.cssText =
				"margin:0;font-size:18px;line-height:24px;font-weight:600;color:var(--text);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";

			const shPill = document.createElement("span");
			shPill.dataset.pigRoamPill = "";
			shPill.style.cssText =
				"display:none;font-size:10.5px;font-weight:700;padding:1px 7px;border-radius:999px;flex-shrink:0;" +
				"border:1px solid var(--accent);color:var(--accent);background:var(--accent-soft);";

			let activeParentId = "";
			const shParentBtn = document.createElement("button");
			shParentBtn.type = "button";
			shParentBtn.textContent = "↑ Parent";
			shParentBtn.title = "Jump to parent conversation";
			shParentBtn.style.cssText =
				"display:none;align-items:center;font-size:10.5px;font-weight:700;padding:1px 8px;border-radius:999px;flex-shrink:0;" +
				"border:1px solid var(--border);background:var(--bg-elev);color:var(--text);cursor:pointer;";
			shParentBtn.onclick = () => {
				if (activeParentId && sh && typeof sh.selectDurableConversation === "function") {
					void sh.selectDurableConversation(activeParentId);
				}
			};

			shLeft.append(mobileRailBtn, statusDot, shTitle, shPill, shParentBtn);
			const shRight = document.createElement("div");
			shRight.style.cssText = "display:flex;align-items:center;gap:6px;flex-shrink:0;position:relative;";

			let transcriptSearchQuery = "";
			let settingsOpen = false;
			let deleteConfirmArmed = false;

			const headerExtRightSlot = document.createElement("div");
			headerExtRightSlot.className = "pig-roam-transcript-header-ext";
			headerExtRightSlot.style.cssText = "display:inline-flex;align-items:center;gap:6px;";
			const shSettingsBtn = document.createElement("button");
			shSettingsBtn.type = "button";
			shSettingsBtn.innerHTML = '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>';
			shSettingsBtn.title = "Session settings";
			shSettingsBtn.setAttribute("aria-label", "Session settings");
			shSettingsBtn.style.cssText =
				"display:none;align-items:center;justify-content:center;width:28px;height:28px;" +
				"background:transparent;color:var(--text-muted);border:1px solid var(--border);" +
				"border-radius:7px;padding:0;cursor:pointer;";

			const settingsExtSlot = document.createElement("div");
			settingsExtSlot.className = "pig-roam-session-settings-ext";
			settingsExtSlot.style.cssText = "display:flex;flex-direction:column;gap:6px;";
			let activeSettingsSheet: { close: () => void } | null = null;
			const shInspectorBtn = document.createElement("button");
			shInspectorBtn.type = "button";
			shInspectorBtn.dataset.pigRoamInspectorToggle = "";
			shInspectorBtn.textContent = "Workspace";
			shInspectorBtn.title = "Toggle workspace inspector";
			shInspectorBtn.style.cssText =
				"background:transparent;color:var(--text-muted);border:1px solid var(--border);" +
				"border-radius:7px;padding:3px 9px;font-size:11.5px;font-weight:600;cursor:pointer;";
			shInspectorBtn.onclick = () => {
				window.dispatchEvent(new CustomEvent("pig-roam:toggle-inspector"));
			};
			shRight.append(headerExtRightSlot, shSettingsBtn, shInspectorBtn);

			sessionHeader.append(shLeft, shRight);

			const headerExtBannerSlot = document.createElement("div");
			headerExtBannerSlot.className = "pig-roam-transcript-banner-ext";
			headerExtBannerSlot.style.cssText = "display:flex;flex-direction:column;flex-shrink:0;";
			const timeline = document.createElement("div");
			timeline.className = "pg-transcript-timeline";
			timeline.dataset.transcriptScroller = "";
			timeline.setAttribute("role", "log");
			timeline.setAttribute("aria-label", "Conversation transcript");
			timeline.style.cssText =
				"flex:1;min-height:0;overflow-y:auto;padding:8px 20px;display:flex;flex-direction:column;gap:16px;";
			const jumpLatestBtn = document.createElement("button");
			jumpLatestBtn.type = "button";
			jumpLatestBtn.className = "pg-jump-latest";
			jumpLatestBtn.textContent = "↓ Jump to latest";
			jumpLatestBtn.title = "Scroll to latest message";
			jumpLatestBtn.style.cssText =
				"display:none;align-items:center;gap:5px;position:absolute;right:20px;bottom:16px;z-index:10;" +
				"padding:6px 12px;border-radius:999px;cursor:pointer;font-size:12px;font-weight:600;" +
				"background:var(--bg-elev);color:var(--accent);border:1px solid var(--accent);" +
				"box-shadow:0 4px 14px rgba(0,0,0,0.35);";
			jumpLatestBtn.onclick = () => {
				timeline.scrollTo({ top: timeline.scrollHeight, behavior: "smooth" });
			};

			el.append(sessionHeader, headerExtBannerSlot, timeline, jumpLatestBtn);

			const closeSettings = () => {
				settingsOpen = false;
				deleteConfirmArmed = false;
				if (activeSettingsSheet) {
					const s = activeSettingsSheet;
					activeSettingsSheet = null;
					s.close();
				}
			};

			const getActiveDurableId = (): string => {
				const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
				return st && st.activeDurableId ? String(st.activeDurableId) : "";
			};

			shSettingsBtn.onclick = (ev: MouseEvent) => {
				ev.stopPropagation();
				const durId = getActiveDurableId();
				if (!durId) return;
				if (settingsOpen) {
					closeSettings();
					return;
				}
				settingsOpen = true;
				deleteConfirmArmed = false;
				const currentTitle = shTitle.textContent || "";
				const sheetBody = document.createElement("div");
				sheetBody.style.cssText = "display:flex;flex-direction:column;gap:14px;";
				const renameField = createRenameField({
					name: currentTitle,
					onRename: async (nextTitle: string) => {
						const resp = await fetch("/api/durable/conversations/" + encodeURIComponent(durId), {
							method: "PATCH",
							headers: { "Content-Type": "application/json" },
							body: JSON.stringify({ title: nextTitle }),
						});
						if (!resp.ok) {
							const errData = await resp.json().catch(() => ({}));
							throw new Error(errData?.error || ("HTTP " + resp.status));
						}
						const data = await resp.json().catch(() => ({}));
						const updatedConv = data?.conversation;
						const finalTitle = (updatedConv && updatedConv.title) ? String(updatedConv.title) : nextTitle;
						if (sh && typeof sh.getState === "function" && typeof sh.setState === "function") {
							const st = sh.getState() || {};
							const list = Array.isArray(st.durableConversations)
								? st.durableConversations.map((c: any) =>
									c && c.id === durId ? { ...c, ...(updatedConv || {}), title: finalTitle } : c
								)
								: st.durableConversations;
							sh.setState({ activeSessionTitle: finalTitle, durableConversations: list });
						}
						shTitle.textContent = finalTitle;
						window.dispatchEvent(new CustomEvent("pig-roam:durable-updated", { detail: { id: durId } }));
					},
					onCancel: () => closeSettings(),
				});
				const deleteBtn = document.createElement("button");
				deleteBtn.type = "button";
				deleteBtn.textContent = "Delete / Archive conversation";
				deleteBtn.style.cssText =
					"width:100%;background:rgba(244,148,140,0.12);color:var(--err, #f4948c);" +
					"border:1px solid var(--err, #f4948c);border-radius:6px;padding:7px 10px;" +
					"font-size:12.5px;font-weight:600;cursor:pointer;";
				const deleteErr = createActionError();
				deleteBtn.onclick = async () => {
					if (!deleteConfirmArmed) {
						deleteConfirmArmed = true;
						deleteBtn.textContent = "Click again to confirm delete";
						return;
					}
					deleteBtn.disabled = true;
					deleteBtn.textContent = "Deleting...";
					deleteErr.clear();
					try {
						const resp = await fetch("/api/durable/conversations/" + encodeURIComponent(durId), {
							method: "DELETE",
						});
						if (!resp.ok) {
							const errData = await resp.json().catch(() => ({}));
							throw new Error(errData?.error || ("HTTP " + resp.status));
						}
						closeSettings();
						if (sh && typeof sh.getState === "function" && typeof sh.setState === "function") {
							const st = sh.getState() || {};
							const list = Array.isArray(st.durableConversations)
								? st.durableConversations.filter((c: any) => c && c.id !== durId)
								: [];
							sh.setState({
								activeDurableId: null,
								activeSessionId: null,
								activeSessionPath: null,
								activeSessionTitle: null,
								messages: [],
								durableConversations: list,
							});
						}
						transcriptState.turns = [];
						notifyTranscript();
						window.dispatchEvent(new CustomEvent("pig-roam:session-clear"));
						window.dispatchEvent(new CustomEvent("pig-roam:durable-updated", { detail: { id: durId, deleted: true } }));
					} catch (err: any) {
						deleteErr.set(err?.message ? String(err.message) : String(err));
					} finally {
						deleteBtn.disabled = false;
						deleteBtn.textContent = "Delete / Archive conversation";
						deleteConfirmArmed = false;
					}
				};
				sheetBody.append(renameField.el, settingsExtSlot, deleteBtn, deleteErr.el);
				activeSettingsSheet = openSheetFrame({
					title: "Settings of " + (currentTitle || "session"),
					children: sheetBody,
					triggerEl: shSettingsBtn,
					onClose: () => {
						settingsOpen = false;
						deleteConfirmArmed = false;
						activeSettingsSheet = null;
					},
				});
			};

			const onDocClick = () => {
				if (settingsOpen) closeSettings();
			};

			const headerExtHandles: Array<{
				setActive?: (hasActive: boolean) => void;
				updateMatchCount?: (count: number, query: string) => void;
				dispose?: () => void;
			}> = [];
			const settingsExtCleanups: Array<() => void> = [];
			const mountTranscriptHeaderExts = () => {
				for (const h of headerExtHandles.splice(0)) {
					try { if (typeof h.dispose === "function") h.dispose(); } catch {}
				}
				for (const fn of settingsExtCleanups.splice(0)) {
					try { fn(); } catch {}
				}
				headerExtRightSlot.innerHTML = "";
				headerExtBannerSlot.innerHTML = "";
				settingsExtSlot.innerHTML = "";
				const exts = sh && typeof sh.getTranscriptHeaderExts === "function" ? sh.getTranscriptHeaderExts() : [];
				for (const ext of exts) {
					if (typeof ext.mountHeader === "function") {
						try {
							const handle = ext.mountHeader(headerExtRightSlot, headerExtBannerSlot, {
								shell: sh,
								onFilterChange: (q: string) => {
									transcriptSearchQuery = String(q || "").trim();
									renderedCount = 0;
									renderTurns();
								},
							});
							if (handle) headerExtHandles.push(handle);
						} catch {}
					}
					if (typeof ext.mountSettings === "function") {
						try {
							const cleanup = ext.mountSettings(settingsExtSlot, {
								shell: sh,
								getDurableId: getActiveDurableId,
								showMessage: (msg: string) => {
									settingsMsg.textContent = msg;
									settingsMsg.style.display = "block";
								},
							});
							if (typeof cleanup === "function") settingsExtCleanups.push(cleanup);
						} catch {}
					}
				}
			};
			mountTranscriptHeaderExts();
			const formatShortTime = (raw?: string | number): { label: string; iso: string } | null => {
				if (raw === undefined || raw === null || raw === "") return null;
				try {
					const num = typeof raw === "number" ? raw : (/^\d{10,13}$/.test(String(raw).trim()) ? Number(raw) : NaN);
					const d = Number.isFinite(num) ? new Date(num < 1e12 ? num * 1000 : num) : new Date(raw);
					if (isNaN(d.getTime())) return null;
					const now = new Date();
					const dayStart = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
					const days = Math.round((dayStart(now) - dayStart(d)) / 86400000);
					const hm = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
					let label = hm;
					if (days === 1) label = "Yesterday " + hm;
					else if (days > 1 && days < 7) label = d.toLocaleDateString([], { weekday: "short" }) + " " + hm;
					else if (days >= 7) {
						const opts: Intl.DateTimeFormatOptions = d.getFullYear() === now.getFullYear()
							? { day: "numeric", month: "short" }
							: { day: "numeric", month: "short", year: "numeric" };
						label = d.toLocaleDateString([], opts) + " " + hm;
					}
					return { label, iso: d.toISOString() };
				} catch {
					return null;
				}
			};

			const syncHeader = () => {
				const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
				const isStreaming = Boolean(transcriptState.streaming || (st && st.streaming));
				statusDot.style.animation = isStreaming ? "pg-pulse 1.1s ease-in-out infinite" : "none";
				statusDot.title = isStreaming ? "Streaming response" : "Ready";

				const hasActive = Boolean(st?.activeDurableId || st?.activeSessionId || transcriptState.turns.length > 0);
				sessionHeader.style.display = hasActive ? "flex" : "none";
				for (const h of headerExtHandles) {
					try { if (typeof h.setActive === "function") h.setActive(hasActive); } catch {}
				}
				if (!hasActive) {
					closeSettings();
					return;
				}
				if (st?.activeDurableId) {
					const conv = Array.isArray(st.durableConversations)
						? st.durableConversations.find((c: any) => c.id === st.activeDurableId)
						: null;
					const durTitle = (st.activeSessionTitle && String(st.activeSessionTitle)) ||
						("Durable " + String(st.activeDurableId).slice(0, 8));
					shTitle.textContent = durTitle;
					shSettingsBtn.setAttribute("aria-label", "Settings of " + durTitle);
					shPill.textContent = conv?.parentId ? "Durable · ↳ fork" : "Durable";
					shPill.style.display = "inline-flex";
					shSettingsBtn.style.display = "inline-flex";
					if (conv?.parentId) {
						activeParentId = String(conv.parentId);
						shParentBtn.title = "Jump to parent conversation (" + activeParentId + ")";
						shParentBtn.style.display = "inline-flex";
					} else {
						activeParentId = "";
						shParentBtn.style.display = "none";
					}
				} else if (st?.activeSessionId) {
					shTitle.textContent = (st.activeSessionTitle && String(st.activeSessionTitle)) || String(st.activeSessionId);
					shPill.style.display = "none";
					shSettingsBtn.style.display = "none";
					closeSettings();
					activeParentId = "";
					shParentBtn.style.display = "none";
				} else {
					shTitle.textContent = "New session";
					shPill.style.display = "none";
					shSettingsBtn.style.display = "none";
					closeSettings();
					activeParentId = "";
					shParentBtn.style.display = "none";
				}
			};

			let visibleLimit = 60;
			let renderedCount = 0;
			let renderedLastId = "";
			let renderedLastWrap: HTMLElement | null = null;
			let renderedCol: HTMLElement | null = null;
			const transcriptModels = new Map<string, ConversationTranscriptModel>();
			const modelOf = (convKey: string): ConversationTranscriptModel => {
				const k = convKey || "__default__";
				let m = transcriptModels.get(k);
				if (!m) {
					m = new ConversationTranscriptModel();
					transcriptModels.set(k, m);
				}
				return m;
			};
			let activeModelKey = "__default__";
			let activeModelUnsub: (() => void) | null = null;
			const bindModel = (convKey: string): ConversationTranscriptModel => {
				const k = convKey || "__default__";
				const m = modelOf(k);
				if (activeModelKey !== k || !activeModelUnsub) {
					if (activeModelUnsub) activeModelUnsub();
					activeModelKey = k;
					activeModelUnsub = m.subscribe(() => {
						const st = m.state();
						if (st === "missing") {
							transcriptState.loadState = "missing";
							transcriptState.turns = [];
						} else if (st === "ready") {
							transcriptState.loadState = "ready";
							transcriptState.turns = m.items()
								.map((it) => it.kind === "entry" ? (it.entry as TurnItem) : (it.kind === "gap" ? ({ id: "gap-" + (it.minEntryId ?? 0), role: "system", harness: "pig", text: "", thinking: "", tools: [], error: "", gap: { minEntryId: it.minEntryId, maxEntryId: it.maxEntryId } } as TurnItem) : null))
								.filter((t): t is TurnItem => t !== null);
						}
						renderTurns();
					});
				}
				return m;
			};
			const rowCache = new RowCache<HTMLElement>();
			const keptHeights = new KeptHeights();
			const rowEstimator = new RowEstimator();
			const shownUnwatchers: Array<() => void> = [];
			const imageDisposers: Array<() => void> = [];
			let activeShownSession = "";
			const shownTracker = new ShownTracker((answeredAt) => {
				if (activeShownSession) void markConversationRead(activeShownSession, answeredAt);
			});
			shownTracker.root(timeline);

			const isNearBottom = (): boolean => {
				return timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight < 80;
			};

			const syncJumpLatest = () => {
				if (transcriptState.turns.length === 0) {
					jumpLatestBtn.style.display = "none";
					return;
				}
				const distanceFromBottom = timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight;
				jumpLatestBtn.style.display = distanceFromBottom > 160 ? "inline-flex" : "none";
			};

			const fillAssistantBody = (wrap: HTMLElement, turn: TurnItem, shNow: any, isLastTurn: boolean, activeDurId = "") => {
				wrap.innerHTML = "";
				if (turn.tools.length > 0) {
					const runningCount = turn.tools.filter((tc) => tc.status === "running").length;
					const failedCount = turn.tools.filter((tc) => tc.status === "err").length;
					const ticker = document.createElement("details");
					ticker.className = "pg-activity-ticker";
					ticker.dataset.transcriptActivity = "";
					ticker.style.marginBottom = "12px";
					if (runningCount > 0) {
						ticker.open = true;
						ticker.dataset.running = "";
					}
					const sum = document.createElement("summary");
					const stepsIcon = document.createElement("span");
					stepsIcon.className = "pg-ticker-icon";
					stepsIcon.setAttribute("aria-hidden", "true");
					stepsIcon.innerHTML = '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="9 18 15 12 9 6"/></svg>';
					const wordsSpan = document.createElement("span");
					wordsSpan.className = "pg-ticker-words";
					const n = turn.tools.length;
					wordsSpan.textContent = runningCount > 0
						? ("Running " + (n === 1 ? "1 tool" : n + " tools"))
						: ("Used " + (n === 1 ? "1 tool" : n + " tools"));
					sum.append(stepsIcon, wordsSpan);
					if (failedCount > 0) {
						const failSpan = document.createElement("span");
						failSpan.className = "pg-ticker-failures";
						failSpan.textContent = failedCount + " failed";
						sum.append(failSpan);
					}
					const chev = document.createElement("span");
					chev.className = "pg-ticker-chevron";
					chev.setAttribute("aria-hidden", "true");
					chev.innerHTML = '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="6 9 12 15 18 9"/></svg>';
					sum.append(chev);

					const list = document.createElement("div");
					list.className = "pg-activity-ticker-list";
					for (const tc of turn.tools) {
						list.append(mountToolCard(tc, shNow));
					}
					ticker.append(sum, list);
					wrap.append(ticker);
				}
				if (turn.thinking) {
					const details = document.createElement("details");
					details.className = "pg-thought-details";
					details.dataset.transcriptThought = "";
					const summary = document.createElement("summary");
					summary.textContent = "Thought";
					const pre = document.createElement("pre");
					pre.textContent = turn.thinking;
					pre.style.cssText =
						"white-space:pre-wrap;margin:6px 0 2px;font-family:var(--pg-font-mono, monospace);font-size:12px;color:var(--text-muted);";
					details.append(summary, pre);
					wrap.append(details);
				}
				const prose = document.createElement("div");
				prose.className = "pg-prose";
				const isStreamingThis = Boolean(transcriptState.streaming && isLastTurn);
				prose.style.cssText =
					"color:var(--text);font-size:16px;line-height:24px;overflow-wrap:anywhere;";
				if (isStreamingThis) prose.classList.add("pg-streaming-cursor");
				prose.innerHTML = renderBasicMarkdown(turn.text || (isStreamingThis ? "" : ""));
				wrap.append(prose);

				if (turn.error) {
					const errBox = document.createElement("div");
					errBox.className = "pg-failed-notice";
					errBox.setAttribute("role", "alert");
					errBox.dataset.transcriptFailed = "";
					const errTitle = document.createElement("strong");
					errTitle.textContent = "The answer failed";
					const errDetail = document.createElement("span");
					errDetail.className = "pg-failed-notice-detail";
					errDetail.textContent = turn.error;
					errBox.append(errTitle, errDetail);
					wrap.append(errBox);
				}
				if (turn.stopped) {
					const stoppedMarker = document.createElement("div");
					stoppedMarker.className = "pg-marker-row";
					stoppedMarker.dataset.transcriptMarker = "stopped";
					stoppedMarker.dataset.rules = "false";
					stoppedMarker.textContent = "Stopped";
					wrap.append(stoppedMarker);
				}
				const isFinished = !transcriptState.streaming || !isLastTurn;
				if (isFinished && turn.text) {
					const footer = document.createElement("div");
					footer.style.cssText = "display:flex;align-items:center;gap:6px;margin-top:2px;";

					const keepFocus = (ev: Event) => ev.preventDefault();
					const copyBtn = document.createElement("button");
					copyBtn.type = "button";
					copyBtn.className = "pg-answer-icon-btn";
					copyBtn.setAttribute("aria-label", "Copy answer");
					copyBtn.title = "Copy markdown answer";
					copyBtn.innerHTML = '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>';
					copyBtn.onpointerdown = keepFocus;
					copyBtn.onmousedown = keepFocus;
					copyBtn.onclick = () => {
						copyTextToClipboard(turn.text, () => {
							copyBtn.title = "Copied";
							window.setTimeout(() => { copyBtn.title = "Copy markdown answer"; }, 1400);
						});
					};
					const quoteBtn = document.createElement("button");
					quoteBtn.type = "button";
					quoteBtn.className = "pg-answer-icon-btn";
					quoteBtn.dataset.transcriptQuote = "";
					quoteBtn.setAttribute("aria-label", "Quote");
					quoteBtn.title = "Quote this answer in composer";
					quoteBtn.innerHTML = '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="9 14 4 9 9 4"/><path d="M20 20v-7a4 4 0 0 0-4-4H4"/></svg>';
					quoteBtn.onpointerdown = keepFocus;
					quoteBtn.onmousedown = keepFocus;
					quoteBtn.onclick = () => {
						window.dispatchEvent(new CustomEvent("pig-roam:composer-quote", {
							detail: { key: turn.id, markdown: turn.text },
						}));
					};
					footer.append(copyBtn, quoteBtn);
					if (activeDurId && turn.entryId) {
						const forkBtn = document.createElement("button");
						forkBtn.type = "button";
						forkBtn.className = "pg-answer-icon-btn";
						forkBtn.dataset.transcriptFork = "";
						forkBtn.setAttribute("aria-label", "Fork conversation from this answer");
						forkBtn.title = "Fork durable conversation from this answer";
						forkBtn.innerHTML = '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="18" r="3"/><circle cx="6" cy="6" r="3"/><circle cx="18" cy="6" r="3"/><path d="M18 9v1a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2V9"/><path d="M12 12v3"/></svg>';
						forkBtn.onpointerdown = keepFocus;
						forkBtn.onmousedown = keepFocus;
						forkBtn.onclick = async () => {
							forkBtn.disabled = true;
							try {
								await forkFromEntry(activeDurId, turn.entryId!);
							} catch {
								forkBtn.disabled = false;
							}
						};
						footer.append(forkBtn);
					}
					const ft = formatShortTime(turn.timestamp);
					if (ft) {
						const timeEl = document.createElement("time");
						timeEl.dateTime = ft.iso;
						timeEl.textContent = ft.label;
						timeEl.style.cssText = "margin-left:auto;font-size:12px;color:var(--text-dim);";
						footer.append(timeEl);
					}
					wrap.append(footer);
				}
			};

			const buildTurnElement = (turn: TurnItem, shNow: any, activeDurId: string, isLastTurn: boolean): HTMLElement => {
				if (turn.gap) {
					const gapEl = document.createElement("div");
					gapEl.className = "pg-transcript-gap";
					gapEl.dataset.transcriptGap = "";
					gapEl.textContent = TRANSCRIPT_MESSAGES.gap;
					return gapEl;
				}
				if (turn.kind === "compaction" || turn.markerKind === "compacted") {
					const mk = document.createElement("div");
					mk.className = "pg-marker-row";
					mk.dataset.transcriptMarker = "compacted";
					mk.dataset.rules = "true";
					mk.textContent = turn.text || "Context compacted";
					return mk;
				}
				if (turn.kind && turn.kind !== "message") {
					const customRender = shNow && typeof shNow.getEntryRenderer === "function" ? shNow.getEntryRenderer(turn.kind) : null;
					if (typeof customRender === "function") {
						const host = document.createElement("div");
						host.dataset.transcriptEntry = turn.kind;
						host.dataset.transcriptEntryKind = turn.kind;
						try { customRender(host, turn.raw ?? turn); return host; } catch {}
					}
					if (turn.text) {
						const fallback = document.createElement("article");
						fallback.dataset.transcriptEntry = turn.kind;
						fallback.style.cssText = "align-self:flex-start;max-width:78%;display:flex;flex-direction:column;gap:4px;";
						const resolved = turn.author ? senderOf(turn.author, { reader: undefined, nameOf: () => undefined }) : SOMEONE_SENDER;
						fallback.append(renderSenderLine(resolved.kind === "reader" ? { kind: "person" } : resolved));
						const body = document.createElement("p");
						body.style.cssText = "margin:0;white-space:pre-wrap;font-size:15px;color:var(--text);";
						body.textContent = turn.text;
						fallback.append(body);
						return fallback;
					}
					const emptyHost = document.createElement("div");
					emptyHost.hidden = true;
					return emptyHost;
				}
				const isUser = turn.role === "user";
				const wrap = document.createElement("article");
				wrap.tabIndex = 0;
				wrap.dataset.turnId = turn.id;
				wrap.style.cssText = isUser
					? "align-self:flex-end;max-width:78%;display:flex;flex-direction:column;align-items:flex-end;gap:4px;"
					: "align-self:flex-start;width:100%;max-width:744px;display:flex;flex-direction:column;gap:4px;";

				const timeInfo = formatShortTime(turn.timestamp);
				if (isUser) {
					const bubble = document.createElement("div");
					bubble.style.cssText =
						"padding:8px 14px;border-radius:14px 14px 4px 14px;" +
						"background:var(--bg-hover);border:1px solid var(--border);" +
						"color:var(--text);font-size:16px;line-height:24px;word-break:break-word;display:flex;flex-direction:column;gap:2px;";
					for (const part of quoteMessageParts(turn.text)) {
						if (part.kind === "quote") {
							const quote = document.createElement("blockquote");
							quote.className = "pg-user-quote";
							quote.dataset.messageQuote = "";
							quote.textContent = quotePlainText(part.text);
							bubble.append(quote);
						} else {
							const body = document.createElement("p");
							body.style.cssText = "margin:0;white-space:pre-wrap;";
							body.textContent = part.text;
							bubble.append(body);
						}
					}
					if (Array.isArray(turn.images) && turn.images.length > 0) {
						const grid = createTranscriptImageGrid(turn.images);
						if (grid.el) {
							bubble.append(grid.el);
							imageDisposers.push(grid.dispose);
						}
					}
					if (timeInfo) {
						const timeEl = document.createElement("time");
						timeEl.dateTime = timeInfo.iso;
						timeEl.textContent = timeInfo.label;
						timeEl.style.cssText = "align-self:flex-end;font-size:12px;line-height:16px;color:var(--text-dim);";
						bubble.append(timeEl);
					}
					wrap.append(bubble);
				} else {
					fillAssistantBody(wrap, turn, shNow, isLastTurn, activeDurId);
				}
				return wrap;
			};

			const highlightMatchesInElement = (root: HTMLElement, needleLower: string): number => {
				if (!needleLower) return 0;
				const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
				const textNodes: Text[] = [];
				let node = walker.nextNode();
				while (node) {
					const parent = node.parentElement;
					if (parent && parent.tagName !== "BUTTON" && parent.tagName !== "MARK") {
						if ((node.nodeValue || "").toLowerCase().includes(needleLower)) {
							textNodes.push(node as Text);
						}
					}
					node = walker.nextNode();
				}
				let count = 0;
				const qLen = needleLower.length;
				for (const tn of textNodes) {
					const raw = tn.nodeValue || "";
					const lower = raw.toLowerCase();
					let pos = 0;
					let idx = lower.indexOf(needleLower, pos);
					if (idx === -1) continue;
					const frag = document.createDocumentFragment();
					while (idx !== -1) {
						if (idx > pos) {
							frag.append(document.createTextNode(raw.slice(pos, idx)));
						}
						const mark = document.createElement("mark");
						mark.textContent = raw.slice(idx, idx + qLen);
						mark.style.cssText =
							"background:var(--accent-soft);color:var(--accent);border-radius:3px;padding:0 2px;font-weight:600;";
						frag.append(mark);
						count++;
						pos = idx + qLen;
						idx = lower.indexOf(needleLower, pos);
					}
					if (pos < raw.length) {
						frag.append(document.createTextNode(raw.slice(pos)));
					}
					tn.parentNode?.replaceChild(frag, tn);
				}
				return count;
			};

			const turnMatchesQuery = (t: TurnItem, qLower: string): boolean => {
				if (!qLower) return true;
				if ((t.text || "").toLowerCase().includes(qLower)) return true;
				if ((t.thinking || "").toLowerCase().includes(qLower)) return true;
				if ((t.error || "").toLowerCase().includes(qLower)) return true;
				for (const tc of t.tools || []) {
					if (
						(tc.name || "").toLowerCase().includes(qLower) ||
						(tc.args || "").toLowerCase().includes(qLower) ||
						(tc.result || "").toLowerCase().includes(qLower)
					) {
						return true;
					}
				}
				return false;
			};

			const renderTurns = (preserveScroll?: boolean) => {
				syncHeader();
				const turns = transcriptState.turns;
				const shNow = getShell();
				const qLower = transcriptSearchQuery.toLowerCase();
				const stickToBottom = !preserveScroll && !qLower && (renderedCount === 0 || isNearBottom());

				// Fast incremental streaming patch: update only the last assistant turn in place
				if (
					!preserveScroll &&
					!qLower &&
					turns.length > 0 &&
					turns.length === renderedCount &&
					renderedLastWrap &&
					renderedCol &&
					renderedCol.isConnected &&
					turns[turns.length - 1].id === renderedLastId &&
					turns[turns.length - 1].role === "assistant"
				) {
					const activeDurIdFast = (shNow && typeof shNow.getState === "function" && shNow.getState().activeDurableId) || "";
					fillAssistantBody(renderedLastWrap, turns[turns.length - 1], shNow, true, activeDurIdFast);
					if (stickToBottom) {
						timeline.scrollTop = timeline.scrollHeight;
					}
					syncJumpLatest();
					return;
				}
				const prevScrollHeight = preserveScroll ? timeline.scrollHeight : 0;
				const prevScrollTop = preserveScroll ? timeline.scrollTop : 0;

				timeline.innerHTML = "";
				for (const fn of shownUnwatchers.splice(0)) fn();
				for (const fn of imageDisposers.splice(0)) fn();
				renderedCol = null;
				renderedLastWrap = null;
				renderedCount = turns.length;
				renderedLastId = turns.length > 0 ? turns[turns.length - 1].id : "";

				if (transcriptState.loadState === "loading") {
					const sk = document.createElement("div");
					sk.className = "pg-state-box";
					sk.dataset.transcriptLoading = "";
					for (let s = 0; s < 3; s++) {
						const bar = document.createElement("div");
						bar.className = "pg-skeleton-row";
						bar.style.width = s === 0 ? "55%" : (s === 1 ? "85%" : "68%");
						if (s === 0) bar.style.alignSelf = "flex-end";
						sk.append(bar);
					}
					timeline.append(sk);
					syncJumpLatest();
					return;
				}
				if (transcriptState.loadState === "denied") {
					const den = document.createElement("p");
					den.className = "pg-transcript-denied";
					den.dataset.transcriptDenied = "";
					den.textContent = "You can't read this conversation.";
					timeline.append(den);
					syncJumpLatest();
					return;
				}
				if (transcriptState.loadState === "missing") {
					const miss = document.createElement("p");
					miss.className = "pg-transcript-denied";
					miss.dataset.transcriptMissing = "";
					miss.textContent = "This conversation isn't here.";
					timeline.append(miss);
					syncJumpLatest();
					return;
				}
				if (turns.length === 0) {
					// Upstream apps/p4 clean Start screen (apps/p4/plugins/coding/start.tsx)
					const empty = document.createElement("div");
					empty.dataset.codingStart = "";
					empty.dataset.codingEmpty = "pick";
					empty.style.cssText =
						"margin:auto;max-width:440px;width:100%;text-align:center;display:flex;flex-direction:column;align-items:center;gap:14px;padding:24px 12px;";
					const logo = document.createElement("img");
					logo.src = "/logo.png";
					logo.alt = "PiG Roam";
					logo.width = 40;
					logo.height = 40;
					logo.style.cssText = "image-rendering:pixelated;border-radius:9px;opacity:0.95;";

					const heading = document.createElement("h2");
					heading.textContent = "Pick a session or start a new one";
					heading.style.cssText = "margin:0;font-size:16px;font-weight:600;color:var(--text);letter-spacing:-0.01em;";

					const sub = document.createElement("p");
					sub.textContent = "Select a conversation from the left rail, or type below to start coding.";
					sub.style.cssText = "margin:0;font-size:13px;color:var(--text-muted);line-height:1.5;";

					const actions = document.createElement("div");
					actions.style.cssText = "display:flex;align-items:center;gap:8px;margin-top:4px;flex-wrap:wrap;justify-content:center;";

					const newSessionBtn = document.createElement("button");
					newSessionBtn.type = "button";
					newSessionBtn.textContent = "+ New Session";
					newSessionBtn.style.cssText =
						"background:var(--accent);color:var(--on-accent);border:0;border-radius:8px;" +
						"padding:7px 14px;font-size:12.5px;font-weight:600;cursor:pointer;";
					newSessionBtn.onclick = () => {
						const ta = document.querySelector<HTMLTextAreaElement>("textarea");
						if (ta) ta.focus();
					};

					const newDurableBtn = document.createElement("button");
					newDurableBtn.type = "button";
					newDurableBtn.textContent = "+ Durable";
					newDurableBtn.style.cssText =
						"background:var(--bg-elev);color:var(--accent);border:1px solid var(--accent);" +
						"border-radius:8px;padding:7px 14px;font-size:12.5px;font-weight:600;cursor:pointer;";
					newDurableBtn.onclick = () => {
						if (sh && typeof sh.createDurableConversation === "function") {
							void sh.createDurableConversation();
						}
					};
					actions.append(newSessionBtn, newDurableBtn);
					const modelsNow = shNow && typeof shNow.getState === "function" && Array.isArray(shNow.getState().models) ? shNow.getState().models : [];
					if (modelsNow.length === 0) {
						const fl = document.createElement("div");
						fl.dataset.codingEmpty = "first-login";
						fl.style.cssText =
							"margin-top:8px;padding:12px 16px;border-radius:10px;border:1px solid var(--border);" +
							"background:var(--bg-elev);font-size:12.5px;color:var(--text-muted);display:flex;flex-direction:column;gap:8px;align-items:center;";
						const flText = document.createElement("span");
						flText.textContent = "Sign in to a model provider to start.";
						const flBtn = document.createElement("button");
						flBtn.type = "button";
						flBtn.textContent = "Sign in";
						flBtn.style.cssText =
							"background:var(--accent);color:var(--on-accent);border:0;border-radius:7px;padding:4px 12px;font-size:12px;font-weight:600;cursor:pointer;";
						flBtn.onclick = () => window.dispatchEvent(new CustomEvent("pig-roam:open-admin", { detail: { tab: "providers" } }));
						fl.append(flText, flBtn);
						empty.append(logo, heading, sub, actions, fl);
					} else {
						empty.append(logo, heading, sub, actions);
					}
					timeline.append(empty);
					syncJumpLatest();
					return;
				}

				const col = document.createElement("div");
				col.style.cssText = "max-width:744px;width:100%;margin:0 auto;display:flex;flex-direction:column;gap:16px;";
				renderedCol = col;

				const activeDurId = (shNow && typeof shNow.getState === "function" && shNow.getState().activeDurableId) || "";
				activeShownSession = activeDurId;
				const heightsMap = activeDurId ? keptHeights.of(activeDurId) : new Map<string, number>();
				if (timeline.clientWidth > 0) rowEstimator.resize(Math.min(744, timeline.clientWidth));
				if (qLower) {
					let totalMatches = 0;
					let matchedTurns = 0;
					for (let idx = 0; idx < turns.length; idx++) {
						const turn = turns[idx];
						if (!turnMatchesQuery(turn, qLower)) continue;
						matchedTurns++;
						const isLastTurn = idx === turns.length - 1;
						const wrap = buildTurnElement(turn, shNow, activeDurId, isLastTurn);
						totalMatches += highlightMatchesInElement(wrap, qLower);
						col.append(wrap);
					}
					if (matchedTurns === 0) {
						const noMatch = document.createElement("div");
						noMatch.textContent = 'No turns match "' + transcriptSearchQuery + '".';
						noMatch.style.cssText = "padding:24px 12px;text-align:center;font-size:13px;color:var(--text-muted);";
						col.append(noMatch);
					}
					const displayCount = totalMatches > 0 ? totalMatches : matchedTurns;
					for (const h of headerExtHandles) {
						try { if (typeof h.updateMatchCount === "function") h.updateMatchCount(displayCount, transcriptSearchQuery); } catch {}
					}
					timeline.append(col);
				} else {
					for (const h of headerExtHandles) {
						try { if (typeof h.updateMatchCount === "function") h.updateMatchCount(0, ""); } catch {}
					}
					const hiddenCount = Math.max(0, turns.length - visibleLimit);
					const edgeRow = document.createElement("div");
					edgeRow.dataset.transcriptEdge = hiddenCount > 0 ? "more" : "start";
					edgeRow.style.cssText =
						"display:flex;align-items:center;justify-content:center;min-height:28px;" +
						"font-size:12px;color:var(--text-dim);";
					if (hiddenCount > 0) {
						const showEarlierBtn = document.createElement("button");
						showEarlierBtn.type = "button";
						showEarlierBtn.textContent = "Earlier messages (" + hiddenCount + " hidden)";
						showEarlierBtn.style.cssText =
							"background:var(--bg-elev);color:var(--text-muted);" +
							"border:1px solid var(--border);border-radius:999px;padding:4px 12px;" +
							"font-size:12px;font-weight:600;cursor:pointer;";
						showEarlierBtn.onclick = () => {
							visibleLimit += 60;
							renderTurns(true);
						};
						edgeRow.append(showEarlierBtn);
					} else {
						edgeRow.textContent = "Start of conversation";
					}
					col.append(edgeRow);

					const startIdx = Math.max(0, turns.length - visibleLimit);
					const sliceTurns = turns.slice(startIdx);
					const layout = new VirtualLayout(
						sliceTurns.map((t) => t.id),
						(k, i) => heightsMap.get(k) ?? rowEstimator.estimate({
							kind: sliceTurns[i].role === "user" ? "user" : "answer",
							chars: (sliceTurns[i].text || "").length,
							images: (sliceTurns[i].images || []).map((im) => ({ width: im.width ?? null, height: im.height ?? null })),
						})
					);
					void layout.total;
					for (let idx = startIdx; idx < turns.length; idx++) {
						const turn = turns[idx];
						const isLastTurn = idx === turns.length - 1;
						const wrap = rowCache.row(
							turn.id,
							[turn, activeDurId, isLastTurn, transcriptState.streaming && isLastTurn],
							() => buildTurnElement(turn, shNow, activeDurId, isLastTurn)
						);
						if (isLastTurn) {
							renderedLastWrap = wrap;
						}
						if (turn.role === "assistant" && turn.timestamp && !(transcriptState.streaming && isLastTurn)) {
							const tsMs = Date.parse(turn.timestamp);
							if (Number.isFinite(tsMs) && tsMs > 0) {
								shownUnwatchers.push(shownTracker.watch(wrap, tsMs));
							}
						}
						col.append(wrap);
					}
					rowCache.sweep();
					for (const qItem of transcriptState.queued) {
						const qEl = document.createElement("article");
						qEl.className = "pg-queued-row";
						qEl.dataset.transcriptQueued = qItem.mode;
						qEl.style.cssText = "align-self:flex-end;max-width:78%;display:flex;flex-direction:column;align-items:flex-end;gap:2px;";
						const bubble = document.createElement("div");
						bubble.style.cssText =
							"padding:8px 14px;border-radius:14px 14px 4px 14px;background:var(--bg-hover);border:1px solid var(--border);color:var(--text);font-size:15px;white-space:pre-wrap;";
						bubble.textContent = qItem.text;
						const foot = document.createElement("span");
						foot.className = "pg-queued-footer";
						foot.textContent = qItem.mode === "steer" ? "Queued (steer)" : "Queued (follow-up)";
						qEl.append(bubble, foot);
						col.append(qEl);
					}
					if (transcriptState.runFailure && !transcriptState.streaming) {
						const rfBox = document.createElement("div");
						rfBox.className = "pg-failed-notice";
						rfBox.setAttribute("role", "alert");
						rfBox.dataset.transcriptRunFailed = "";
						const rfTitle = document.createElement("strong");
						rfTitle.textContent = "The run ended without an answer";
						const rfDetail = document.createElement("span");
						rfDetail.className = "pg-failed-notice-detail";
						rfDetail.textContent = transcriptState.runFailure;
						rfBox.append(rfTitle, rfDetail);
						col.append(rfBox);
					}
					timeline.append(col);
				}

				if (preserveScroll) {
					const delta = timeline.scrollHeight - prevScrollHeight;
					timeline.scrollTop = prevScrollTop + Math.max(0, delta);
				} else if (stickToBottom) {
					timeline.scrollTop = timeline.scrollHeight;
				}
				syncJumpLatest();
			};

			const mapMessagesToTurns = (msgs: any[], harness: string): TurnItem[] => {
				return msgs
					.filter((m: any) => m && (m.role === "user" || m.role === "assistant" || m.kind === "compaction"))
					.map((m: any, idx: number) => ({
						id: String(m.id || ("hist-" + idx)),
						entryId: m.entryId ? String(m.entryId) : undefined,
						kind: m.kind ? String(m.kind) : undefined,
						markerKind: m.kind === "compaction" ? "compacted" : undefined,
						role: m.kind === "compaction" ? "system" : (m.role === "user" ? "user" : "assistant"),
						harness: String(m.harness || harness || "pig"),
						text: String(m.text ?? m.content ?? ""),
						thinking: m.thinking ? String(m.thinking) : "",
						timestamp: m.timestamp ? String(m.timestamp) : "",
						tools: Array.isArray(m.tools || m.toolCalls)
							? (m.tools || m.toolCalls).map((t: any, ti: number) => ({
								id: String(t.id || ("tool-" + idx + "-" + ti)),
								name: String(t.name || "tool"),
								args: String(t.args ?? t.input ?? ""),
								result: String(t.result ?? t.output ?? ""),
								status: t.status === "error" || t.status === "err"
									? "err"
									: (t.status === "interrupted" ? "interrupted" : (t.status === "cancelled" ? "cancelled" : (t.status === "parked" ? "parked" : (t.status === "pending" || t.status === "running" ? "running" : "ok")))),
								durationMs: typeof t.durationMs === "number" ? t.durationMs : undefined,
								details: t.details || t.metadata || undefined,
								diagnostics: Array.isArray(t.diagnostics) ? t.diagnostics : undefined,
								images: Array.isArray(t.images) ? t.images : undefined,
								calls: Array.isArray(t.calls) ? t.calls : undefined,
							}))
							: [],
						error: m.error ? String(m.error) : "",
						stopped: Boolean(m.stopped),
						raw: m,
					}));
			};

			if (sh && typeof sh.getState === "function") {
				const st = sh.getState();
				const initKey = String(st.activeDurableId || st.activeSessionId || "__default__");
				const m = bindModel(initKey);
				if (transcriptState.turns.length === 0 && Array.isArray(st.messages) && st.messages.length > 0) {
					m.merge(mapMessagesToTurns(st.messages, st.activeHarness || "pig"));
				}
			}

			const onSendPrompt = (ev: Event) => {
				const detail = (ev as CustomEvent).detail;
				if (detail && detail.prompt) {
					void sendPromptSSE(String(detail.prompt));
				}
			};
			const onClear = () => {
				visibleLimit = 60;
				renderedCount = 0;
				transcriptState.loadState = "ready";
				transcriptState.turns = [];
				notifyTranscript();
			};
			const onSessionLoading = () => {
				visibleLimit = 60;
				renderedCount = 0;
				transcriptState.loadState = "loading";
				transcriptState.turns = [];
				notifyTranscript();
			};
			const onSessionLoaded = (ev: Event) => {
				const detail = (ev as CustomEvent).detail || {};
				const msgs = Array.isArray(detail.messages) ? detail.messages : [];
				const h = (detail.session && detail.session.harness) ? String(detail.session.harness) : "pig";
				const nextLoad = detail.loadState === "denied" || detail.loadState === "missing" ? detail.loadState : "ready";
				const convKey = String(detail.conversationId || detail.session?.id || "__default__");
				visibleLimit = 60;
				renderedCount = 0;
				transcriptModels.delete(convKey);
				const m = bindModel(convKey);
				if (nextLoad === "denied") {
					transcriptState.loadState = "denied";
					transcriptState.turns = [];
					notifyTranscript();
				} else if (nextLoad === "missing") {
					m.merge(null);
				} else {
					m.merge(mapMessagesToTurns(msgs, h));
				}
			};

			const onTimelineClick = (ev: MouseEvent) => {
				const target = ev.target as HTMLElement | null;
				const copyBtn = target && typeof target.closest === "function"
					? target.closest<HTMLButtonElement>("button.pg-code-copy")
					: null;
				if (!copyBtn) return;
				ev.preventDefault();
				ev.stopPropagation();
				const pre = copyBtn.closest("pre.pg-code");
				const codeEl = pre ? pre.querySelector("code") : null;
				const codeText = codeEl ? (codeEl.textContent || "") : "";
				copyTextToClipboard(codeText, () => {
					copyBtn.textContent = "Copied";
					window.setTimeout(() => { copyBtn.textContent = "Copy"; }, 1400);
				});
			};

			const unsubShell = sh && typeof sh.subscribe === "function" ? sh.subscribe(() => syncHeader()) : undefined;
			const onTimelineScroll = () => {
				syncJumpLatest();
				if (!transcriptSearchQuery.trim() && timeline.scrollTop < 120 && transcriptState.turns.length > visibleLimit) {
					visibleLimit += 60;
					renderTurns(true);
				}
			};
			const onTimelineKeyDown = (ev: KeyboardEvent) => {
				if (ev.key !== "ArrowUp" && ev.key !== "ArrowDown") return;
				const articles = Array.from(timeline.querySelectorAll<HTMLElement>("article[data-turn-id]"));
				const idx = articles.indexOf(document.activeElement as HTMLElement);
				if (idx === -1) return;
				const next = ev.key === "ArrowDown" ? articles[idx + 1] : articles[idx - 1];
				if (next) {
					ev.preventDefault();
					next.focus();
					next.scrollIntoView({ block: "nearest" });
				}
			};
			transcriptState.listeners.add(renderTurns);
			timeline.addEventListener("scroll", onTimelineScroll, { passive: true });
			timeline.addEventListener("click", onTimelineClick);
			timeline.addEventListener("keydown", onTimelineKeyDown);
			const onTranscriptHeaderRegistry = (ev: Event) => {
				const detail = (ev as CustomEvent).detail || {};
				if (!detail.kind || detail.kind === "transcriptHeader") {
					mountTranscriptHeaderExts();
					syncHeader();
				}
			};
			const onForkLatest = () => {
				const durId = getActiveDurableId();
				if (!durId) return;
				const latestEntry = [...transcriptState.turns].reverse().find((t) => Boolean(t.entryId));
				if (!latestEntry || !latestEntry.entryId) return;
				void forkFromEntry(durId, latestEntry.entryId);
			};
			document.addEventListener("click", onDocClick);
			window.addEventListener("pig-roam:send-prompt", onSendPrompt);
			window.addEventListener("pig-roam:session-clear", onClear);
			window.addEventListener("pig-roam:session-loading", onSessionLoading);
			window.addEventListener("pig-roam:session-loaded", onSessionLoaded);
			window.addEventListener("pig-roam:registry-changed", onTranscriptHeaderRegistry);
			window.addEventListener("pig-roam:fork-latest", onForkLatest);
			renderTurns();

			return () => {
				if (activeModelUnsub) { activeModelUnsub(); activeModelUnsub = null; }
				for (const fn of shownUnwatchers.splice(0)) fn();
				for (const fn of imageDisposers.splice(0)) fn();
				shownTracker.close();
				for (const h of headerExtHandles.splice(0)) {
					try { if (typeof h.dispose === "function") h.dispose(); } catch {}
				}
				for (const fn of settingsExtCleanups.splice(0)) {
					try { fn(); } catch {}
				}
				if (typeof unsubShell === "function") unsubShell();
				transcriptState.listeners.delete(renderTurns);
				timeline.removeEventListener("scroll", onTimelineScroll);
				timeline.removeEventListener("click", onTimelineClick);
				timeline.removeEventListener("keydown", onTimelineKeyDown);
				document.removeEventListener("click", onDocClick);
				window.removeEventListener("pig-roam:send-prompt", onSendPrompt);
				window.removeEventListener("pig-roam:session-clear", onClear);
				window.removeEventListener("pig-roam:session-loading", onSessionLoading);
				window.removeEventListener("pig-roam:session-loaded", onSessionLoaded);
				window.removeEventListener("pig-roam:registry-changed", onTranscriptHeaderRegistry);
				window.removeEventListener("pig-roam:fork-latest", onForkLatest);
				el.innerHTML = "";
			};
		},
	});

	const disposeComposer = registerView({
		id: "pig-roam.transcript.composer",
		slot: "composer",
		title: "Composer",
		order: 10,
		render(el: HTMLElement) {
			const sh = getShell();
			el.innerHTML = "";

			const wrap = document.createElement("div");
			wrap.className = "pg-composer-outer";
			wrap.dataset.composer = "";
			wrap.style.cssText = "background:var(--bg);padding:8px 20px 14px;";

			const inner = document.createElement("div");
			inner.style.cssText = "max-width:744px;margin:0 auto;display:flex;flex-direction:column;gap:8px;";

			const noticeHost = document.createElement("div");
			noticeHost.dataset.composerNotice = "";
			noticeHost.style.display = "none";

			const chipsRow = document.createElement("div");
			chipsRow.className = "pg-composer-chips";
			chipsRow.style.display = "none";

			interface ComposerChipItem {
				kind: "paste" | "quote" | "mention";
				id: string;
				label: string;
				text: string;
				party?: "person" | "agent";
			}
			const chips: ComposerChipItem[] = [];
			const promptHistory: string[] = [];
			let historyIdx = -1;
			let historyScratch = "";

			const showComposerNotice = (msg: string) => {
				noticeHost.innerHTML = "";
				if (!msg) {
					noticeHost.style.display = "none";
					return;
				}
				const boxN = document.createElement("div");
				boxN.className = "pg-composer-notice";
				boxN.setAttribute("role", "alert");
				const spanN = document.createElement("span");
				spanN.textContent = msg;
				const closeN = document.createElement("button");
				closeN.type = "button";
				closeN.textContent = "×";
				closeN.setAttribute("aria-label", "Dismiss notice");
				closeN.className = "pg-composer-chip-x";
				closeN.onclick = () => {
					noticeHost.style.display = "none";
					noticeHost.innerHTML = "";
				};
				boxN.append(spanN, closeN);
				noticeHost.append(boxN);
				noticeHost.style.display = "block";
			};

			const renderChips = () => {
				chipsRow.innerHTML = "";
				if (chips.length === 0) {
					chipsRow.style.display = "none";
					return;
				}
				chipsRow.style.display = "flex";
				for (let i = 0; i < chips.length; i++) {
					const ch = chips[i];
					const pill = document.createElement("span");
					pill.className = "pg-composer-chip";
					pill.dataset.composerChip = ch.kind;
					pill.title = ch.kind === "mention"
						? (ch.party === "person" ? TRANSCRIPT_MESSAGES.mentionedPerson(ch.label.replace(/^@/, "")) : TRANSCRIPT_MESSAGES.mentionedAgent(ch.label.replace(/^@/, "")))
						: ch.text.slice(0, 300);
					const lbl = document.createElement("span");
					lbl.className = "pg-composer-chip-label";
					lbl.textContent = ch.label;
					const rm = document.createElement("button");
					rm.type = "button";
					rm.className = "pg-composer-chip-x";
					rm.textContent = "×";
					rm.setAttribute("aria-label", "Remove " + ch.label);
					rm.onclick = () => {
						chips.splice(i, 1);
						renderChips();
						syncControls();
					};
					pill.append(lbl, rm);
					chipsRow.append(pill);
				}
			};

			const composeSubmitText = (): string => {
				const parts: string[] = [];
				for (const ch of chips) {
					if (ch.kind === "quote") {
						parts.push(ch.text.trim().split("\n").map((l) => "> " + l).join("\n"));
					} else {
						parts.push(ch.text);
					}
				}
				const typed = textarea.value.trim();
				if (typed) parts.push(typed);
				return parts.join("\n\n").trim();
			};

			// Floating rounded SessionComposer box + autocomplete wrapper
			const boxWrap = document.createElement("div");
			boxWrap.style.cssText = "position:relative;";

			const acPopup = document.createElement("div");
			acPopup.className = "pg-composer-ac";
			acPopup.style.cssText =
				"display:none;position:absolute;left:0;right:0;bottom:calc(100% + 6px);z-index:60;" +
				"background:var(--bg-elev);border:1px solid var(--border-strong, var(--border));" +
				"border-radius:12px;box-shadow:0 10px 28px rgba(0,0,0,0.32);max-height:240px;" +
				"overflow-y:auto;padding:4px;";

			const box = document.createElement("div");
			box.className = "pg-composer-box";
			box.style.cssText =
				"display:flex;align-items:flex-end;gap:8px;min-height:82px;" +
				"background:var(--bg-elev);border:1px solid var(--border);border-radius:14px;padding:12px 14px;";
			const textarea = document.createElement("textarea");
			textarea.rows = 1;
			textarea.placeholder = "Message the agent…";
			textarea.setAttribute("aria-label", "Message");
			textarea.style.cssText =
				"flex:1;align-self:flex-start;border:0;background:transparent;color:var(--text);font-family:var(--pg-font-sans, sans-serif);" +
				"font-size:16px;line-height:24px;height:28px;padding:2px 4px;margin:0;box-sizing:border-box;max-height:180px;resize:none;outline:none;overflow-y:auto;";

			const getDraftKey = (st?: any): string => {
				const s = st || (sh && typeof sh.getState === "function" ? sh.getState() : null);
				return "pig-roam.draft:" + ((s && (s.activeDurableId || s.activeSessionId)) || "new");
			};
			let currentDraftKey = getDraftKey();
			let draftTimer: number | null = null;

			const resizeTextarea = () => {
				textarea.style.height = "28px";
				textarea.style.height = Math.min(180, Math.max(28, textarea.scrollHeight)) + "px";
			};

			const saveDraftNow = (key: string, val: string) => {
				try {
					if (val) {
						localStorage.setItem(key, val);
					} else {
						localStorage.removeItem(key);
					}
				} catch {}
			};

			const loadDraft = (key: string) => {
				currentDraftKey = key;
				let saved = "";
				try {
					saved = localStorage.getItem(key) || "";
				} catch {}
				textarea.value = saved;
				resizeTextarea();
			};

			loadDraft(currentDraftKey);
			// Extensible composer suggestion & command popup (upstream @pi agent mention in core;
			// plugins register slash commands, @file autocomplete, prompt history via registerComposerExt)
			interface AcItem {
				kind: string;
				label: string;
				detail: string;
				instant?: boolean;
				run?: () => void;
				insertText?: string;
				replaceStart?: number;
				replaceEnd?: number;
			}

			let acOpen = false;
			let acHeader = "";
			let acItems: AcItem[] = [];
			let acIndex = 0;
			let acAtStart = -1;
			let acAtEnd = -1;

			const closeAc = () => {
				acOpen = false;
				acHeader = "";
				acItems = [];
				acIndex = 0;
				acAtStart = -1;
				acAtEnd = -1;
				acPopup.style.display = "none";
				acPopup.innerHTML = "";
			};

			const acceptAcItem = (item: AcItem) => {
				if (!item) return;
				if (item.instant && typeof item.run === "function") {
					if (draftTimer !== null) {
						window.clearTimeout(draftTimer);
						draftTimer = null;
					}
					saveDraftNow(currentDraftKey, "");
					textarea.value = "";
					textarea.style.height = "28px";
					closeAc();
					item.run();
					return;
				}
				const start = typeof item.replaceStart === "number" ? item.replaceStart : (acAtStart >= 0 ? acAtStart : 0);
				const end = typeof item.replaceEnd === "number" ? item.replaceEnd : (acAtEnd >= 0 ? acAtEnd : textarea.value.length);
				if (item.kind === "mention") {
					const before = textarea.value.slice(0, start);
					const after = textarea.value.slice(end);
					textarea.value = (before + after).replace(/^\s+/, "");
					const party: "person" | "agent" = item.detail === "person" ? "person" : "agent";
					const label = item.label.startsWith("@") ? item.label : "@" + item.label;
					chips.push({ kind: "mention", id: "mention:" + label + ":" + Date.now(), label, text: label, party });
					renderChips();
					syncControls();
					resizeTextarea();
					saveDraftNow(currentDraftKey, textarea.value);
					closeAc();
					textarea.focus();
					return;
				}
				const insertion = item.insertText !== undefined ? item.insertText : item.label;
				const before = textarea.value.slice(0, start);
				const after = textarea.value.slice(end);
				textarea.value = before + insertion + after;
				const nextPos = before.length + insertion.length;
				textarea.selectionStart = nextPos;
				textarea.selectionEnd = nextPos;
				resizeTextarea();
				saveDraftNow(currentDraftKey, textarea.value);
				closeAc();
				textarea.focus();
			};

			const renderAcPopup = () => {
				if (!acOpen || acItems.length === 0) {
					acPopup.style.display = "none";
					acPopup.innerHTML = "";
					return;
				}
				acPopup.innerHTML = "";
				acPopup.style.display = "block";
				const head = document.createElement("div");
				head.style.cssText =
					"display:flex;align-items:center;justify-content:space-between;padding:4px 8px 5px;" +
					"font-size:10.5px;color:var(--text-dim);border-bottom:1px solid var(--border);margin-bottom:3px;";
				const headLeft = document.createElement("span");
				headLeft.textContent = acHeader || "Suggestions";
				headLeft.style.fontWeight = "600";
				const headRight = document.createElement("span");
				headRight.textContent = "↑↓ · Tab/Enter · Esc";
				head.append(headLeft, headRight);
				acPopup.append(head);

				acItems.forEach((item, idx) => {
					const row = document.createElement("button");
					row.type = "button";
					const active = idx === acIndex;
					row.style.cssText =
						"width:100%;display:flex;align-items:center;justify-content:space-between;gap:10px;" +
						"text-align:left;border:0;border-radius:8px;padding:6px 8px;cursor:pointer;" +
						"background:" + (active ? "var(--accent-soft)" : "transparent") + ";" +
						"color:" + (active ? "var(--accent)" : "var(--text)") + ";";
					const leftSpan = document.createElement("span");
					leftSpan.textContent = item.label;
					leftSpan.style.cssText =
						"font-family:var(--mono, monospace);font-size:12px;font-weight:600;" +
						"overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
					const rightSpan = document.createElement("span");
					rightSpan.textContent = item.detail;
					rightSpan.style.cssText =
						"font-size:11px;color:var(--text-muted);flex-shrink:0;white-space:nowrap;";
					row.append(leftSpan, rightSpan);
					row.onmouseenter = () => {
						if (acIndex !== idx) {
							acIndex = idx;
							renderAcPopup();
						}
					};
					row.onmousedown = (ev) => {
						ev.preventDefault();
						acceptAcItem(item);
					};
					acPopup.append(row);
					if (active) {
						try { row.scrollIntoView({ block: "nearest" }); } catch {}
					}
				});
			};

			const updateAc = () => {
				const val = textarea.value;
				const cursor = typeof textarea.selectionStart === "number" ? textarea.selectionStart : val.length;

				// 1. Registered composer extensions (e.g. slash commands, @file autocomplete)
				const exts = sh && typeof sh.getComposerExts === "function" ? sh.getComposerExts() : [];
				for (const ext of exts) {
					if (typeof ext.getSuggestions === "function") {
						try {
							const res = ext.getSuggestions(val, cursor, { shell: sh, refresh: updateAc });
							if (res && Array.isArray(res.items) && res.items.length > 0) {
								acOpen = true;
								acHeader = res.header || "Suggestions";
								acItems = res.items;
								if (acIndex >= acItems.length) acIndex = 0;
								acAtStart = 0;
								acAtEnd = val.length;
								renderAcPopup();
								return;
							}
						} catch {}
					}
				}

				// 2. @ mentions backed by /api/workspace/prompt-sources + workspaceFiles + @pi agent
				const before = val.slice(0, cursor);
				const atMatch = /(?:^|\s)@([^\s@]*)$/.exec(before);
				if (atMatch) {
					const query = atMatch[1] || "";
					const start = cursor - query.length - 1;
					const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
					const items = buildComposerMentionSuggestions(query, {
						workspaceFiles: Array.isArray(st?.workspaceFiles) ? st.workspaceFiles : [],
						promptSources: st?.promptSources,
						skills: Array.isArray(st?.skills) ? st.skills : [],
						start,
						end: cursor,
					});
					if (items.length > 0) {
						acOpen = true;
						acHeader = "Mentions & prompt sources";
						acItems = items;
						if (acIndex >= acItems.length) acIndex = 0;
						acAtStart = start;
						acAtEnd = cursor;
						renderAcPopup();
						return;
					}
				}

				closeAc();
			};

			textarea.oninput = () => {
				resizeTextarea();
				updateAc();
				if (draftTimer !== null) window.clearTimeout(draftTimer);
				const keySnap = currentDraftKey;
				const valSnap = textarea.value;
				draftTimer = window.setTimeout(() => {
					draftTimer = null;
					saveDraftNow(keySnap, valSnap);
				}, 180);
			};
			const sendBtn = document.createElement("button");
			sendBtn.type = "button";
			sendBtn.setAttribute("aria-label", "Send");
			sendBtn.title = "Send message";
			sendBtn.innerHTML = '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><line x1="12" y1="19" x2="12" y2="5"/><polyline points="5 12 12 5 19 12"/></svg>';
			sendBtn.style.cssText =
				"display:inline-flex;align-items:center;justify-content:center;width:30px;height:30px;" +
				"background:var(--accent);color:var(--on-accent);border:0;border-radius:8px;" +
				"cursor:pointer;flex-shrink:0;padding:0;";
			const stopBtn = document.createElement("button");
			stopBtn.type = "button";
			stopBtn.textContent = "Stop";
			stopBtn.style.cssText =
				"display:none;background:var(--err, #f4948c);color:#ffffff;border:0;border-radius:9px;" +
				"padding:6px 12px;font-size:12.5px;font-weight:600;cursor:pointer;flex-shrink:0;";

			// Subtle footer row: Model + Backend pickers (upstream rule: composer is the one place for model/backend)
			const toolbar = document.createElement("div");
			toolbar.className = "pg-composer-toolbar";
			toolbar.style.cssText =
				"display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap;padding:0 4px;";
			const pickers = document.createElement("div");
			pickers.style.cssText = "display:flex;align-items:center;gap:12px;flex-wrap:wrap;min-width:0;";

			const modelWrap = document.createElement("div");
			modelWrap.style.cssText = "display:flex;align-items:center;gap:6px;min-width:0;";

			const modelLabel = document.createElement("span");
			modelLabel.textContent = "Model:";
			modelLabel.style.cssText = "font-size:11.5px;color:var(--text-muted);font-weight:600;flex-shrink:0;";

			const modelPicker = createSearchableModelPicker({
				fuzzy: true,
				onSelect(val: string) {
					if (sh && typeof sh.setModel === "function") {
						sh.setModel(val);
					} else {
						try { localStorage.setItem("pig-roam.model", val); } catch {}
						if (sh && typeof sh.setState === "function") {
							sh.setState({ activeModel: val });
						}
					}
				},
				onReturnFocus() {
					const isCoarse = typeof window.matchMedia === "function" && window.matchMedia("(pointer: coarse)").matches;
					if (!isCoarse) textarea.focus();
				},
			});

			const removeChangeModel = sh.registerPaletteAction({
				id: "change-model", label: "Change model…", category: "Session",
				run: () => modelPicker.open(),
			});

			const harnessWrap = document.createElement("div");
			harnessWrap.style.cssText = "display:flex;align-items:center;gap:6px;min-width:0;";

			const harnessLabel = document.createElement("span");
			harnessLabel.textContent = "Backend:";
			harnessLabel.style.cssText = "font-size:11.5px;color:var(--text-muted);font-weight:600;flex-shrink:0;";

			const harnessSelect = document.createElement("select");
			harnessSelect.title = "Select backend harness";
			harnessSelect.style.cssText =
				"background:var(--bg-elev);color:var(--text);border:1px solid var(--border);" +
				"border-radius:7px;padding:3px 8px;font-size:12px;cursor:pointer;max-width:200px;outline:none;";
			const thinkingWrap = document.createElement("div");
			thinkingWrap.style.cssText = "display:flex;align-items:center;gap:6px;min-width:0;";

			const thinkingLabel = document.createElement("span");
			thinkingLabel.textContent = "Thinking:";
			thinkingLabel.style.cssText = "font-size:11.5px;color:var(--text-muted);font-weight:600;flex-shrink:0;";

			const thinkingSelect = document.createElement("select");
			thinkingSelect.title = "Select thinking level";
			thinkingSelect.style.cssText =
				"background:var(--bg-elev);color:var(--text);border:1px solid var(--border);" +
				"border-radius:7px;padding:3px 8px;font-size:12px;cursor:pointer;max-width:130px;outline:none;";

			const syncThinking = (st: any) => {
				const levels: string[] = Array.isArray(st?.thinkingLevels) ? st.thinkingLevels : [];
				const modelsList = Array.isArray(st?.models) ? st.models : [];
				const activeModel = typeof st?.activeModel === "string" ? st.activeModel : "";
				const matched = activeModel ? modelsList.find((m: any) => m && (m.id === activeModel || m.model === activeModel)) : null;
				const hideForNonReasoning = Boolean(matched && matched.thinking === false);
				if (levels.length === 0 || hideForNonReasoning) {
					thinkingWrap.style.display = "none";
					thinkingSelect.innerHTML = "";
					return;
				}
				thinkingWrap.style.display = "flex";
				thinkingSelect.innerHTML = "";
				for (const lvl of levels) {
					const opt = document.createElement("option");
					opt.value = lvl;
					opt.textContent = lvl;
					thinkingSelect.append(opt);
				}
				const active = typeof st?.thinkingLevel === "string" && levels.includes(st.thinkingLevel)
					? st.thinkingLevel
					: levels[0];
				thinkingSelect.value = active;
			};

			thinkingSelect.onchange = () => {
				const val = thinkingSelect.value;
				if (sh && typeof sh.setThinkingLevel === "function") {
					void sh.setThinkingLevel(val).catch(() => {});
				}
			};
			const syncModels = (st: any) => {
				const list = Array.isArray(st?.models) ? st.models : [];
				const active = typeof st?.activeModel === "string" ? st.activeModel : "";
				modelPicker.sync(list, active);
			};

			const syncHarnesses = (st: any) => {
				const list = Array.isArray(st?.harnesses) ? st.harnesses : [];
				const active = (st && st.activeHarness) ? String(st.activeHarness) : "pig";
				harnessSelect.innerHTML = "";
				let hasPig = false;
				for (const h of list) {
					if (!h || !h.id) continue;
					const opt = document.createElement("option");
					opt.value = String(h.id);
					opt.textContent = h.name ? (h.id + " (" + h.name + ")") : String(h.id);
					if (h.id === "pig") hasPig = true;
					harnessSelect.append(opt);
				}
				if (!hasPig) {
					const opt = document.createElement("option");
					opt.value = "pig";
					opt.textContent = "pig";
					harnessSelect.prepend(opt);
				}
				harnessSelect.value = Array.from(harnessSelect.options).some((o) => o.value === active)
					? active
					: "pig";
			};

			harnessSelect.onchange = () => {
				const val = harnessSelect.value || "pig";
				if (sh && typeof sh.setHarness === "function") {
					sh.setHarness(val);
				} else if (sh && typeof sh.setState === "function") {
					sh.setState({ activeHarness: val });
				}
				window.dispatchEvent(new CustomEvent("pig-roam:harness-change", { detail: { harness: val } }));
			};

			modelWrap.append(modelLabel, modelPicker.el);
			harnessWrap.append(harnessLabel, harnessSelect);
			thinkingWrap.append(thinkingLabel, thinkingSelect);
			pickers.append(modelWrap, harnessWrap, thinkingWrap);
			toolbar.append(pickers);

			const submit = () => {
				const stGate = sh && typeof sh.getState === "function" ? sh.getState() : null;
				if (stGate && stGate.canSend === false) return;
				const val = composeSubmitText();
				if (!val) return;
				if (transcriptState.streaming) {
					const runId = transcriptState.activeRunId;
					if (!runId) return;
					showComposerNotice("");
					const qId = "q-" + Date.now();
					transcriptState.queued.push({ id: qId, text: val, mode: "steer" });
					notifyTranscript();
					textarea.value = "";
					textarea.style.height = "28px";
					syncControls();
					void fetch("/api/chat/steer", {
						method: "POST",
						headers: { "Content-Type": "application/json" },
						body: JSON.stringify({ runId, text: val, mode: "steer" }),
					}).then(async (resp) => {
						if (!resp.ok) {
							transcriptState.queued = transcriptState.queued.filter((x) => x.id !== qId);
							notifyTranscript();
							const errData = await resp.json().catch(() => ({}));
							showComposerNotice(errData?.error || ("HTTP " + resp.status));
						}
					}).catch((err: any) => {
						transcriptState.queued = transcriptState.queued.filter((x) => x.id !== qId);
						notifyTranscript();
						showComposerNotice(err?.message ? String(err.message) : String(err));
					});
					return;
				}
				transcriptState.runFailure = "";
				showComposerNotice("");
				if (promptHistory.length === 0 || promptHistory[promptHistory.length - 1] !== val) {
					promptHistory.push(val);
					if (promptHistory.length > 50) promptHistory.shift();
				}
				historyIdx = -1;
				historyScratch = "";
				if (sh && typeof sh.getComposerExts === "function") {
					for (const ext of sh.getComposerExts()) {
						if (typeof ext.onSubmitted === "function") {
							try { ext.onSubmitted(val); } catch {}
						}
					}
				}
				closeAc();
				if (draftTimer !== null) {
					window.clearTimeout(draftTimer);
					draftTimer = null;
				}
				const prevTyped = textarea.value;
				const prevChips = chips.slice();
				chips.length = 0;
				renderChips();
				saveDraftNow(currentDraftKey, "");
				textarea.value = "";
				textarea.style.height = "28px";
				syncControls();
				void sendPromptSSE(val).then(() => {
					const last = transcriptState.turns[transcriptState.turns.length - 1];
					if (last && last.role === "assistant" && last.error && !last.text) {
						showComposerNotice(last.error);
						if (!textarea.value && prevTyped) {
							textarea.value = prevTyped;
							resizeTextarea();
						}
						if (chips.length === 0 && prevChips.length > 0) {
							chips.push(...prevChips);
							renderChips();
						}
						syncControls();
					}
				});
			};

			textarea.addEventListener("paste", (ev: ClipboardEvent) => {
				const text = ev.clipboardData ? ev.clipboardData.getData("text/plain") : "";
				if (!text) return;
				const lines = text.split("\n").length;
				if (lines > 10) {
					ev.preventDefault();
					chips.push({
						kind: "paste",
						id: "paste-" + Date.now() + "-" + Math.random().toString(36).slice(2, 6),
						label: "Pasted | " + lines + " lines",
						text,
					});
					renderChips();
					syncControls();
				}
			});

			const onComposerQuote = (ev: Event) => {
				const detail = (ev as CustomEvent).detail || {};
				const md = String(detail.markdown || "").trim();
				if (!md) return;
				const key = String(detail.key || md.slice(0, 32));
				const lines = md.split("\n").length;
				if (md.length > 200 || lines > 3) {
					const id = "quote:" + key;
					if (!chips.some((c) => c.id === id)) {
						const plain = quotePlainText(md).slice(0, 120);
						chips.push({ kind: "quote", id, label: "Quoted response: " + plain, text: md });
						renderChips();
						syncControls();
					}
				} else {
					const quoted = md.split("\n").map((l) => "> " + l).join("\n") + "\n\n";
					textarea.value = textarea.value ? (textarea.value.replace(/\s+$/, "") + "\n\n" + quoted) : quoted;
					resizeTextarea();
					saveDraftNow(currentDraftKey, textarea.value);
					syncControls();
				}
				textarea.focus();
				textarea.selectionStart = textarea.selectionEnd = textarea.value.length;
			};
			window.addEventListener("pig-roam:composer-quote", onComposerQuote);

			sendBtn.onclick = submit;
			stopBtn.onclick = () => {
				void stopActiveRun();
			};
			textarea.onkeydown = (e: KeyboardEvent) => {
				if (e.isComposing) return;
				if (acOpen && acItems.length > 0) {
					if (e.key === "ArrowDown") {
						e.preventDefault();
						acIndex = (acIndex + 1) % acItems.length;
						renderAcPopup();
						return;
					}
					if (e.key === "ArrowUp") {
						e.preventDefault();
						acIndex = (acIndex - 1 + acItems.length) % acItems.length;
						renderAcPopup();
						return;
					}
					if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey)) {
						e.preventDefault();
						acceptAcItem(acItems[acIndex]);
						return;
					}
					if (e.key === "Escape") {
						e.preventDefault();
						closeAc();
						return;
					}
				}
				if (sh && typeof sh.getComposerExts === "function") {
					for (const ext of sh.getComposerExts()) {
						if (typeof ext.onKeyDown === "function") {
							try {
								if (ext.onKeyDown(e, textarea, resizeTextarea)) return;
							} catch {}
						}
					}
				}
				// Prompt history recall on ArrowUp / ArrowDown at caret boundaries
				if (e.key === "ArrowUp" && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey && promptHistory.length > 0 && textarea.selectionStart === 0 && textarea.selectionEnd === 0) {
					e.preventDefault();
					if (historyIdx === -1) {
						historyScratch = textarea.value;
						historyIdx = promptHistory.length - 1;
					} else if (historyIdx > 0) {
						historyIdx--;
					}
					textarea.value = promptHistory[historyIdx] || "";
					resizeTextarea();
					syncControls();
					return;
				}
				if (e.key === "ArrowDown" && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey && historyIdx !== -1 && textarea.selectionStart === textarea.value.length) {
					e.preventDefault();
					if (historyIdx < promptHistory.length - 1) {
						historyIdx++;
						textarea.value = promptHistory[historyIdx] || "";
					} else {
						historyIdx = -1;
						textarea.value = historyScratch;
					}
					resizeTextarea();
					syncControls();
					return;
				}
				const isCoarsePointer = typeof window.matchMedia === "function" && window.matchMedia("(pointer: coarse)").matches;
				if (e.key === "Enter" && !e.shiftKey && (!isCoarsePointer || e.metaKey || e.ctrlKey)) {
					e.preventDefault();
					submit();
				} else if (e.key === "Escape" && textarea.value === "" && chips.length === 0 && transcriptState.streaming) {
					e.preventDefault();
					void stopActiveRun();
				}
			};

			const approvalDock = document.createElement("div");
			approvalDock.className = "pg-approval-dock";
			approvalDock.dataset.approvalDock = "";
			approvalDock.style.display = "none";
			const syncApprovals = (st: any) => {
				const list = Array.isArray(st?.pendingApprovals) ? st.pendingApprovals : [];
				approvalDock.innerHTML = "";
				if (list.length === 0) {
					approvalDock.style.display = "none";
					return;
				}
				approvalDock.style.display = "flex";
				window.requestAnimationFrame(() => {
					const log = document.querySelector<HTMLElement>('[role="log"][aria-label="Conversation transcript"]');
					if (log) log.scrollTop = log.scrollHeight;
				});
				for (const req of list) {
					const card = document.createElement("div");
					card.className = "pg-approval-card";
					const titleEl = document.createElement("div");
					titleEl.textContent = req.title || (req.toolName ? "Approve tool: " + req.toolName : "Approval requested");
					titleEl.style.cssText = "font-size:13px;font-weight:600;color:var(--text);";
					card.append(titleEl);
					if (req.description || req.command) {
						const desc = document.createElement("div");
						desc.textContent = req.description || req.command;
						desc.style.cssText = "font-size:12px;color:var(--text-muted);font-family:var(--mono);white-space:pre-wrap;";
						card.append(desc);
					}
					const actions = document.createElement("div");
					actions.className = "pg-approval-actions";
					if (req.kind === "clarify" && Array.isArray(req.choices) && req.choices.length > 0) {
						for (const ch of req.choices) {
							const b = document.createElement("button");
							b.type = "button";
							b.className = "pg-approval-btn";
							b.textContent = String(ch.label || ch.value || ch);
							b.onclick = () => { if (sh?.respondClarify) void sh.respondClarify(req.id, ch.value ?? ch); };
							actions.append(b);
						}
					} else {
						const mk = (label: string, choice: "once" | "session" | "deny", cls: string) => {
							const b = document.createElement("button");
							b.type = "button";
							b.className = "pg-approval-btn " + cls;
							b.textContent = label;
							b.onclick = () => { if (sh?.respondApproval) void sh.respondApproval(req.id, choice); };
							return b;
						};
						actions.append(
							mk("Approve once", "once", "pg-approval-btn-primary"),
							mk("Approve for session", "session", ""),
							mk("Deny", "deny", "pg-approval-btn-danger"),
						);
					}
					card.append(actions);
					approvalDock.append(card);
				}
			};

			const syncSendPermissionGate = (st: any) => {
				const allowed = !(st && st.canSend === false);
				wrap.hidden = !allowed;
				textarea.disabled = !allowed;
				if (!allowed) {
					el.dataset.sendPermissionGate = "denied";
					wrap.dataset.sendPermissionGate = "denied";
					sendBtn.disabled = true;
					closeAc();
				} else {
					delete el.dataset.sendPermissionGate;
					delete wrap.dataset.sendPermissionGate;
				}
			};

			const syncControls = () => {
				const st = sh && typeof sh.getState === "function" ? sh.getState() : null;
				syncSendPermissionGate(st);
				if (st && st.canSend === false) return;
				const isStreaming = Boolean(transcriptState.streaming || (st && st.streaming));
				const empty = textarea.value.trim() === "" && chips.length === 0;
				const showStop = isStreaming && empty;
				stopBtn.style.display = showStop ? "inline-block" : "none";
				sendBtn.style.display = showStop ? "none" : "inline-block";
				sendBtn.disabled = isStreaming && empty;
				sendBtn.style.opacity = isStreaming && !empty ? "0.85" : "1";
			};
			textarea.addEventListener("input", syncControls);

			if (sh && typeof sh.getState === "function") {
				const st = sh.getState();
				syncModels(st);
				syncHarnesses(st);
				syncThinking(st);
				syncApprovals(st);
				syncSendPermissionGate(st);
			}
			const unsub = sh && typeof sh.subscribe === "function"
				? sh.subscribe((st: any) => {
					syncModels(st);
					syncHarnesses(st);
					syncThinking(st);
					syncApprovals(st);
					syncSendPermissionGate(st);
					syncControls();
					const nextKey = getDraftKey(st);
					if (nextKey !== currentDraftKey) {
						if (draftTimer !== null) {
							window.clearTimeout(draftTimer);
							draftTimer = null;
						}
						saveDraftNow(currentDraftKey, textarea.value);
						loadDraft(nextKey);
					}
				})
				: undefined;

			transcriptState.listeners.add(syncControls);
			syncControls();

			box.append(textarea, stopBtn, sendBtn);
			boxWrap.append(acPopup, box);
			inner.append(noticeHost, chipsRow, boxWrap, toolbar);
			wrap.append(approvalDock, inner);
			el.append(wrap);
			return () => {
				closeAc();
				removeChangeModel();
				modelPicker.dispose();
				window.removeEventListener("pig-roam:composer-quote", onComposerQuote);
				if (draftTimer !== null) {
					window.clearTimeout(draftTimer);
					draftTimer = null;
				}
				saveDraftNow(currentDraftKey, textarea.value);
				if (typeof unsub === "function") unsub();
				transcriptState.listeners.delete(syncControls);
				el.innerHTML = "";
			};
		},
	});

	return () => {
		for (const d of cardDisposers) {
			try { d(); } catch {}
		}
		disposeTimeline();
		disposeComposer();
	};
});
`
