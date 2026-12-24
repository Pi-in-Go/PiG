package runtime

import (
	"fmt"
	"os"
	"path/filepath"
)

var extrasPlugins = []CoreP4PluginSpec{
	{
		ID:          "git-workbench",
		PackageName: "@pig-roam/git-workbench",
		Description: "PiG Roam interactive Git diff, stage/unstage/commit/discard, and commit log inspector tab",
		ServerTS:    extraGitWorkbenchServerTS,
		WebTS:       extraGitWorkbenchWebTS,
	},
	{
		ID:          "workspaces",
		PackageName: "@pig-roam/workspaces",
		Description: "PiG Roam TopBar workspace folder pill, recent folder popover, and palette action",
		ServerTS:    extraWorkspacesServerTS,
		WebTS:       extraWorkspacesWebTS,
	},
	{
		ID:          "export-md",
		PackageName: "@pig-roam/export-md",
		Description: "PiG Roam Durable conversation Markdown/JSON export buttons and palette action",
		ServerTS:    extraExportMDServerTS,
		WebTS:       extraExportMDWebTS,
	},
	{
		ID:          "command-palette",
		PackageName: "@pig-roam/command-palette",
		Description: "PiG Roam Cmd+K / ? command palette modal and quick navigation actions",
		ServerTS:    extraCommandPaletteServerTS,
		WebTS:       extraCommandPaletteWebTS,
	},
	{
		ID:          "keyboard-shortcuts",
		PackageName: "@pig-roam/keyboard-shortcuts",
		Description: "PiG Roam Cmd+/ Keyboard Shortcuts cheat-sheet modal",
		ServerTS:    extraKeyboardShortcutsServerTS,
		WebTS:       extraKeyboardShortcutsWebTS,
	},
	{
		ID:          "workspace-search",
		PackageName: "@pig-roam/workspace-search",
		Description: "PiG Roam full-text workspace content search tab in the Coding inspector",
		ServerTS:    extraWorkspaceSearchServerTS,
		WebTS:       extraWorkspaceSearchWebTS,
	},
	{
		ID:          "session-pins",
		PackageName: "@pig-roam/session-pins",
		Description: "PiG Roam session star pinning, filter match count badge, and / filter shortcut",
		ServerTS:    extraSessionPinsServerTS,
		WebTS:       extraSessionPinsWebTS,
	},
	{
		ID:          "composer-extras",
		PackageName: "@pig-roam/composer-extras",
		Description: "PiG Roam composer / slash commands, @file autocomplete, and up/down prompt history",
		ServerTS:    extraComposerExtrasServerTS,
		WebTS:       extraComposerExtrasWebTS,
	},
	{
		ID:          "transcript-search",
		PackageName: "@pig-roam/transcript-search",
		Description: "PiG Roam in-transcript search toggle and live match highlight bar",
		ServerTS:    extraTranscriptSearchServerTS,
		WebTS:       extraTranscriptSearchWebTS,
	},
}

// ExtrasPlugins returns the additive PiG Roam UX Chord plugin specifications in stable order.
func ExtrasPlugins() []CoreP4PluginSpec {
	out := make([]CoreP4PluginSpec, len(extrasPlugins))
	copy(out, extrasPlugins)
	return out
}

// ExtrasPluginNames returns the canonical package names of the additive plugins in stable order.
func ExtrasPluginNames() []string {
	names := make([]string, len(extrasPlugins))
	for i, spec := range extrasPlugins {
		names[i] = spec.PackageName
	}
	return names
}

// SeedExtrasPlugins writes the additive PiG Roam Chord plugins under root/<id>/.
// Built-in plugin source files are updated in place via writeFileIfChanged while
// preserving any extra files in the directory.
func SeedExtrasPlugins(root string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("create builtin plugins root %s: %w", root, err)
	}
	for _, spec := range extrasPlugins {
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
// 1. @pig-roam/git-workbench
// ---------------------------------------------------------------------------

const extraGitWorkbenchServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const GitWorkbench = local("pig-roam.git-workbench.status", {
	version: 1,
	params: {},
	members: {
		apiPrefix: str(),
		stageSupported: bool(),
		commitSupported: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(GitWorkbench, () => ({
		apiPrefix: constant("/api/workspace/git"),
		stageSupported: constant(true),
		commitSupported: constant(true),
		status: constant("ready"),
	}));
});
`

const extraGitWorkbenchWebTS = `import { defineFacet, getShell } from "@pig-roam/app/v1/web";
import type { PiGRoamShell } from "@pig-roam/app/v1/web";

function mountGitDiffTab(body: HTMLElement, sh: PiGRoamShell, cwd: string): () => void {
	let disposed = false;
	const fetchJSON = async (path: string, opts?: RequestInit) => {
		if (sh && typeof sh.apiFetch === "function") return sh.apiFetch(path, opts);
		const res = await fetch(path, opts);
		const data = await res.json().catch(() => null);
		if (!res.ok) throw new Error((data && data.error) ? String(data.error) : ("HTTP " + res.status));
		return data;
	};
	const postJSON = async (path: string, payload: Record<string, any>) =>
		fetchJSON(path, {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify(payload),
		});

	body.textContent = "Loading...";
	void (async () => {
		const baseQ = cwd ? "?cwd=" + encodeURIComponent(cwd) : "";
		const [statusInit, initialDiff] = await Promise.all([
			fetchJSON("/api/workspace/status" + baseQ).catch(() => null),
			fetchJSON("/api/workspace/diff" + baseQ).catch(() => null),
		]);
		if (disposed) return;
		body.innerHTML = "";

		let statusData: any = statusInit;
		let statusFiles: Array<{ path: string; status: string; staged?: boolean }> = Array.isArray(statusData?.files)
			? statusData.files
			: [];
		let selectedFile = "";
		let discardConfirmPath = "";
		let discardTimer: number | null = null;
		let busy = false;
		let commitsExpanded = false;
		let commitsLoaded = false;
		let recentCommits: Array<{ hash: string; subject: string; author: string; date: string }> = [];

		const formatRelativeDate = (raw: string): string => {
			const s = String(raw || "").trim();
			if (!s) return "";
			const ms = Date.parse(s);
			if (!Number.isFinite(ms)) return s;
			const sec = Math.max(0, Math.floor((Date.now() - ms) / 1000));
			if (sec < 60) return "just now";
			const min = Math.floor(sec / 60);
			if (min < 60) return min + "m ago";
			const hr = Math.floor(min / 60);
			if (hr < 24) return hr + "h ago";
			const day = Math.floor(hr / 24);
			if (day < 30) return day + "d ago";
			const mo = Math.floor(day / 30);
			if (mo < 12) return mo + "mo ago";
			return Math.floor(mo / 12) + "y ago";
		};

		const statusHeader = document.createElement("div");
		statusHeader.className = "pig-roam-git-workbench";
		statusHeader.style.cssText =
			"display:flex;flex-direction:column;gap:8px;margin-bottom:10px;padding:8px 10px;" +
			"background:var(--bg-panel);border:1px solid var(--border);border-radius:8px;";

		const branchRow = document.createElement("div");
		branchRow.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;";
		const branchLeft = document.createElement("div");
		branchLeft.style.cssText = "display:flex;align-items:center;gap:6px;flex-wrap:wrap;";
		const branchBadge = document.createElement("span");
		branchBadge.style.cssText =
			"display:inline-flex;align-items:center;font-family:var(--mono);font-size:11px;font-weight:700;" +
			"padding:2px 8px;border-radius:999px;background:var(--accent-soft);color:var(--accent);border:1px solid var(--accent);";
		const stateLabel = document.createElement("span");
		stateLabel.style.cssText = "font-size:11px;color:var(--text-muted);font-weight:600;";
		branchLeft.append(branchBadge, stateLabel);

		const bulkActions = document.createElement("div");
		bulkActions.style.cssText = "display:flex;align-items:center;gap:4px;";
		const makeMiniBtn = (label: string, titleText: string): HTMLButtonElement => {
			const btn = document.createElement("button");
			btn.type = "button";
			btn.textContent = label;
			btn.title = titleText;
			btn.style.cssText =
				"font-size:10.5px;font-weight:600;padding:2px 7px;border-radius:6px;cursor:pointer;" +
				"border:1px solid var(--border);background:var(--bg);color:var(--text);";
			return btn;
		};
		const stageAllBtn = makeMiniBtn("Stage All", "Stage all changes");
		const unstageAllBtn = makeMiniBtn("Unstage All", "Unstage all staged changes");
		bulkActions.append(stageAllBtn, unstageAllBtn);
		branchRow.append(branchLeft, bulkActions);

		const filesWrap = document.createElement("div");
		filesWrap.style.cssText = "display:flex;flex-direction:column;gap:4px;";

		const commitForm = document.createElement("form");
		commitForm.style.cssText = "display:flex;align-items:center;gap:6px;padding-top:4px;border-top:1px solid var(--border);";
		const commitInput = document.createElement("input");
		commitInput.type = "text";
		commitInput.placeholder = "Commit message...";
		commitInput.setAttribute("aria-label", "Commit message");
		commitInput.style.cssText =
			"flex:1;min-width:0;background:var(--bg);color:var(--text);border:1px solid var(--border);" +
			"border-radius:6px;padding:4px 8px;font-size:11.5px;outline:none;";
		const commitBtn = document.createElement("button");
		commitBtn.type = "submit";
		commitBtn.textContent = "Commit";
		commitBtn.style.cssText =
			"background:var(--accent);color:var(--on-accent);border:0;border-radius:6px;" +
			"padding:4px 10px;font-size:11.5px;font-weight:600;cursor:pointer;flex-shrink:0;";
		commitForm.append(commitInput, commitBtn);

		const feedbackEl = document.createElement("div");
		feedbackEl.style.cssText = "display:none;font-size:11px;font-family:var(--mono);padding:2px 4px;border-radius:4px;";
		let feedbackTimer: number | null = null;
		const showFeedback = (msg: string, isError: boolean) => {
			if (feedbackTimer !== null) {
				window.clearTimeout(feedbackTimer);
				feedbackTimer = null;
			}
			feedbackEl.textContent = msg;
			feedbackEl.style.display = "block";
			feedbackEl.style.color = isError ? "var(--diff-del-fg, #f4a19a)" : "var(--diff-add-fg, #7fe0bf)";
			feedbackEl.style.background = isError ? "var(--diff-del-bg, #3a2220)" : "var(--diff-add-bg, #12342a)";
			feedbackTimer = window.setTimeout(() => {
				feedbackTimer = null;
				if (!disposed) feedbackEl.style.display = "none";
			}, isError ? 5000 : 3500);
		};

		statusHeader.append(branchRow, filesWrap, commitForm, feedbackEl);

		const diffContainer = document.createElement("div");
		const commitsWrap = document.createElement("div");
		commitsWrap.style.cssText =
			"margin-top:10px;background:var(--bg-panel);border:1px solid var(--border);border-radius:8px;overflow:hidden;";
		const commitsToggle = document.createElement("button");
		commitsToggle.type = "button";
		commitsToggle.style.cssText =
			"width:100%;display:flex;align-items:center;justify-content:space-between;gap:8px;" +
			"padding:7px 10px;background:transparent;border:0;color:var(--text);cursor:pointer;" +
			"font-size:11.5px;font-weight:600;text-align:left;";
		const commitsListEl = document.createElement("div");
		commitsListEl.style.cssText = "display:none;flex-direction:column;gap:4px;padding:0 10px 8px;border-top:1px solid var(--border);";
		commitsWrap.append(commitsToggle, commitsListEl);

		const paintDiffText = (diffText: string) => {
			diffContainer.innerHTML = "";
			if (!diffText.trim()) {
				const empty = document.createElement("div");
				empty.textContent = selectedFile ? ("No diff for " + selectedFile + ".") : "Working tree clean.";
				empty.style.cssText = "color:var(--text-muted);font-size:12px;padding:4px 2px;";
				diffContainer.append(empty);
				return;
			}
			const pre = document.createElement("div");
			pre.style.cssText =
				"font-family:var(--mono);font-size:11.5px;background:var(--bg);border:1px solid var(--border);" +
				"border-radius:8px;padding:8px;overflow-x:auto;";
			for (const line of diffText.split("\n")) {
				const row = document.createElement("div");
				row.textContent = line || " ";
				row.style.whiteSpace = "pre";
				if (line.startsWith("+") && !line.startsWith("+++")) {
					row.style.color = "var(--diff-add-fg, #7fe0bf)";
					row.style.background = "var(--diff-add-bg, #12342a)";
				} else if (line.startsWith("-") && !line.startsWith("---")) {
					row.style.color = "var(--diff-del-fg, #f4a19a)";
					row.style.background = "var(--diff-del-bg, #3a2220)";
				} else if (line.startsWith("@@")) {
					row.style.color = "var(--diff-hunk-fg, #8fbaff)";
				}
				pre.append(row);
			}
			diffContainer.append(pre);
		};

		const loadFilteredDiff = async (filePath: string) => {
			selectedFile = filePath;
			renderStatusUI();
			diffContainer.textContent = "Loading diff...";
			const params: string[] = [];
			if (cwd) params.push("cwd=" + encodeURIComponent(cwd));
			if (filePath) params.push("file=" + encodeURIComponent(filePath));
			const dq = params.length > 0 ? ("?" + params.join("&")) : "";
			try {
				const d = await fetchJSON("/api/workspace/diff" + dq);
				if (disposed) return;
				paintDiffText(String(d?.diff || ""));
			} catch (err) {
				if (!disposed) diffContainer.textContent = "Error: " + String(err);
			}
		};

		const renderCommitsUI = () => {
			const arrow = commitsExpanded ? "▾" : "▸";
			const suffix = commitsLoaded ? (" (" + recentCommits.length + ")") : "";
			commitsToggle.textContent = arrow + " Recent Commits" + suffix;
			commitsListEl.style.display = commitsExpanded ? "flex" : "none";
			if (!commitsExpanded) return;
			commitsListEl.innerHTML = "";
			if (!commitsLoaded) {
				const loading = document.createElement("div");
				loading.textContent = "Loading commits...";
				loading.style.cssText = "font-size:11px;color:var(--text-muted);padding-top:6px;";
				commitsListEl.append(loading);
				return;
			}
			if (recentCommits.length === 0) {
				const none = document.createElement("div");
				none.textContent = "No commits found.";
				none.style.cssText = "font-size:11px;color:var(--text-muted);padding-top:6px;";
				commitsListEl.append(none);
				return;
			}
			for (const c of recentCommits) {
				const row = document.createElement("div");
				row.style.cssText =
					"display:flex;align-items:baseline;justify-content:space-between;gap:8px;padding-top:6px;" +
					"font-size:11.5px;border-bottom:1px solid var(--border);padding-bottom:4px;";
				const left = document.createElement("div");
				left.style.cssText = "display:flex;align-items:baseline;gap:6px;min-width:0;flex:1;overflow:hidden;";
				const hashEl = document.createElement("span");
				hashEl.textContent = String(c.hash || "").slice(0, 8);
				hashEl.style.cssText = "font-family:var(--mono);font-size:10.5px;font-weight:700;color:var(--accent);flex-shrink:0;";
				const subjEl = document.createElement("span");
				subjEl.textContent = String(c.subject || "");
				subjEl.title = String(c.subject || "");
				subjEl.style.cssText = "overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--text);";
				left.append(hashEl, subjEl);
				const meta = document.createElement("span");
				const rel = formatRelativeDate(c.date);
				meta.textContent = (c.author ? (c.author + (rel ? " · " : "")) : "") + rel;
				meta.title = c.date || "";
				meta.style.cssText = "font-size:10.5px;color:var(--text-muted);white-space:nowrap;flex-shrink:0;";
				row.append(left, meta);
				commitsListEl.append(row);
			}
		};

		const loadRecentCommits = async () => {
			const params = ["limit=10"];
			if (cwd) params.push("cwd=" + encodeURIComponent(cwd));
			try {
				const res = await fetchJSON("/api/workspace/git/log?" + params.join("&"));
				if (disposed) return;
				recentCommits = Array.isArray(res?.commits) ? res.commits : [];
				commitsLoaded = true;
				renderCommitsUI();
			} catch {
				if (disposed) return;
				recentCommits = [];
				commitsLoaded = true;
				renderCommitsUI();
			}
		};

		commitsToggle.onclick = () => {
			commitsExpanded = !commitsExpanded;
			renderCommitsUI();
			if (commitsExpanded && !commitsLoaded) {
				void loadRecentCommits();
			}
		};

		const applyStatus = (nextStatus: any) => {
			if (nextStatus && typeof nextStatus === "object") {
				statusData = nextStatus;
				statusFiles = Array.isArray(nextStatus.files) ? nextStatus.files : [];
				if (selectedFile && !statusFiles.some((f) => f.path === selectedFile)) {
					selectedFile = "";
				}
			}
		};

		const runGitAction = async (
			endpoint: string,
			payload: Record<string, any>,
			onSuccess?: (res: any) => void
		) => {
			if (busy) return;
			busy = true;
			renderStatusUI();
			try {
				const bodyPayload = cwd ? { ...payload, cwd } : payload;
				const res = await postJSON(endpoint, bodyPayload);
				if (disposed) return;
				if (res?.status) {
					applyStatus(res.status);
				} else {
					const refreshed = await fetchJSON("/api/workspace/status" + baseQ).catch(() => null);
					if (!disposed && refreshed) applyStatus(refreshed);
				}
				if (onSuccess) onSuccess(res);
				await loadFilteredDiff(selectedFile);
			} catch (err) {
				if (!disposed) showFeedback("Git error: " + String(err), true);
			} finally {
				busy = false;
				if (!disposed) renderStatusUI();
			}
		};

		stageAllBtn.onclick = () => { void runGitAction("/api/workspace/git/stage", { path: "" }); };
		unstageAllBtn.onclick = () => { void runGitAction("/api/workspace/git/unstage", { path: "" }); };
		commitForm.onsubmit = (ev: Event) => {
			ev.preventDefault();
			const msg = commitInput.value.trim();
			if (!msg || busy) return;
			void runGitAction("/api/workspace/git/commit", { message: msg, stageAll: false }, (res) => {
				commitInput.value = "";
				const hash = String(res?.hash || "").slice(0, 8);
				showFeedback(hash ? ("Committed " + hash) : "Committed", false);
				if (commitsLoaded || commitsExpanded) void loadRecentCommits();
			});
		};

		const statusColor = (code: string): string => {
			const c = code.trim().toUpperCase();
			if (c.includes("A") || c === "?") return "var(--diff-add-fg, #7fe0bf)";
			if (c.includes("D")) return "var(--diff-del-fg, #f4a19a)";
			return "var(--warn, #f0c674)";
		};

		const renderStatusUI = () => {
			const branchName = String(statusData?.branch || "HEAD");
			branchBadge.textContent = "⎇ " + branchName;
			const stagedCount = statusFiles.filter((f) => Boolean(f.staged)).length;
			stateLabel.textContent = statusFiles.length > 0
				? (statusFiles.length + " changed" + (stagedCount > 0 ? (" · " + stagedCount + " staged") : ""))
				: (statusData?.dirty ? "Dirty" : "Clean");
			stageAllBtn.disabled = busy || statusFiles.length === 0;
			unstageAllBtn.disabled = busy || stagedCount === 0;
			commitBtn.disabled = busy || !commitInput.value.trim();

			filesWrap.innerHTML = "";
			if (statusFiles.length === 0) return;
			const allBtn = document.createElement("button");
			allBtn.type = "button";
			const allActive = selectedFile === "";
			allBtn.textContent = "All changes (" + statusFiles.length + ")";
			allBtn.style.cssText =
				"align-self:flex-start;font-family:var(--mono);font-size:11px;padding:2px 8px;border-radius:999px;cursor:pointer;" +
				"border:1px solid " + (allActive ? "var(--accent)" : "var(--border)") + ";" +
				"background:" + (allActive ? "var(--accent-soft)" : "var(--bg)") + ";" +
				"color:" + (allActive ? "var(--accent)" : "var(--text)") + ";";
			allBtn.onclick = () => { void loadFilteredDiff(""); };
			filesWrap.append(allBtn);

			for (const f of statusFiles) {
				const active = selectedFile === f.path;
				const row = document.createElement("div");
				row.style.cssText =
					"display:flex;align-items:center;justify-content:space-between;gap:6px;padding:3px 6px;" +
					"border-radius:6px;border:1px solid " + (active ? "var(--accent)" : "var(--border)") + ";" +
					"background:" + (active ? "var(--accent-soft)" : "var(--bg)") + ";";
				const fileBtn = document.createElement("button");
				fileBtn.type = "button";
				fileBtn.title = (f.staged ? "Staged · " : "") + f.path;
				fileBtn.style.cssText =
					"flex:1;min-width:0;display:flex;align-items:center;gap:6px;background:transparent;border:0;" +
					"padding:0;cursor:pointer;text-align:left;color:" + (active ? "var(--accent)" : "var(--text)") + ";" +
					"font-family:var(--mono);font-size:11px;overflow:hidden;";
				const codeStr = String(f.status || "M").trim() || "M";
				const codeBadge = document.createElement("span");
				codeBadge.textContent = codeStr;
				codeBadge.style.cssText = "font-weight:700;flex-shrink:0;width:14px;text-align:center;color:" + statusColor(codeStr) + ";";
				const pathSpan = document.createElement("span");
				pathSpan.textContent = f.path;
				pathSpan.style.cssText = "overflow:hidden;text-overflow:ellipsis;white-space:nowrap;flex:1;";
				fileBtn.append(codeBadge, pathSpan);
				if (f.staged) {
					const stagedBadge = document.createElement("span");
					stagedBadge.textContent = "staged";
					stagedBadge.style.cssText =
						"font-size:9.5px;font-weight:700;padding:0 5px;border-radius:999px;flex-shrink:0;" +
						"background:var(--accent-soft);color:var(--accent);border:1px solid var(--accent);";
					fileBtn.append(stagedBadge);
				}
				fileBtn.onclick = () => { void loadFilteredDiff(selectedFile === f.path ? "" : f.path); };

				const actions = document.createElement("div");
				actions.style.cssText = "display:flex;align-items:center;gap:4px;flex-shrink:0;";
				const stageBtn = document.createElement("button");
				stageBtn.type = "button";
				stageBtn.disabled = busy;
				stageBtn.textContent = f.staged ? "-" : "+";
				stageBtn.title = f.staged ? ("Unstage " + f.path) : ("Stage " + f.path);
				stageBtn.style.cssText =
					"font-family:var(--mono);font-size:11px;font-weight:700;min-width:20px;height:20px;" +
					"padding:0 5px;border-radius:5px;cursor:pointer;border:1px solid var(--border);" +
					"background:var(--bg-panel);color:var(--text);";
				stageBtn.onclick = (ev: MouseEvent) => {
					ev.stopPropagation();
					void runGitAction(f.staged ? "/api/workspace/git/unstage" : "/api/workspace/git/stage", { path: f.path });
				};

				const isConfirming = discardConfirmPath === f.path;
				const discardBtn = document.createElement("button");
				discardBtn.type = "button";
				discardBtn.disabled = busy;
				discardBtn.textContent = isConfirming ? "Discard?" : "✕";
				discardBtn.title = isConfirming ? ("Click again to discard " + f.path) : ("Discard changes to " + f.path);
				discardBtn.style.cssText =
					"font-family:var(--mono);font-size:10.5px;font-weight:700;min-width:20px;height:20px;" +
					"padding:0 5px;border-radius:5px;cursor:pointer;" +
					"border:1px solid " + (isConfirming ? "var(--diff-del-fg, #f4a19a)" : "var(--border)") + ";" +
					"background:" + (isConfirming ? "var(--diff-del-bg, #3a2220)" : "var(--bg-panel)") + ";" +
					"color:" + (isConfirming ? "var(--diff-del-fg, #f4a19a)" : "var(--text-muted)") + ";";
				discardBtn.onclick = (ev: MouseEvent) => {
					ev.stopPropagation();
					if (discardConfirmPath !== f.path) {
						discardConfirmPath = f.path;
						if (discardTimer !== null) window.clearTimeout(discardTimer);
						discardTimer = window.setTimeout(() => {
							discardTimer = null;
							if (discardConfirmPath === f.path) {
								discardConfirmPath = "";
								if (!disposed) renderStatusUI();
							}
						}, 4000);
						renderStatusUI();
						return;
					}
					discardConfirmPath = "";
					if (discardTimer !== null) {
						window.clearTimeout(discardTimer);
						discardTimer = null;
					}
					void runGitAction("/api/workspace/git/discard", { path: f.path });
				};

				actions.append(stageBtn, discardBtn);
				row.append(fileBtn, actions);
				filesWrap.append(row);
			}
		};

		commitInput.oninput = () => {
			commitBtn.disabled = busy || !commitInput.value.trim();
		};

		renderStatusUI();
		renderCommitsUI();
		body.append(statusHeader, diffContainer, commitsWrap);
		paintDiffText(String(initialDiff?.diff || ""));
	})();

	return () => {
		disposed = true;
	};
}

export default defineFacet(() => {
	const shell = getShell();
	const unregTab = shell.registerCodingInspectorTab({
		id: "diff",
		label: "Git Diff",
		order: 20,
		render: (el, ctx) => mountGitDiffTab(el, ctx.shell, ctx.cwd),
	});
	const unregAction = shell.registerPaletteAction({
		id: "open-git-diff",
		label: "Open Git Diff & Commit",
		category: "Workspace",
		shortcut: "Cmd+G",
		keywords: "git commit stage diff status workbench",
		run: () => {
			window.dispatchEvent(
				new CustomEvent("pig-roam:navigate", {
					detail: { route: "coding", tab: "diff" },
				})
			);
		},
	});
	const unregShortcut = shell.registerShortcutHelp(
		"Workspace",
		"Cmd+G",
		"Open Git Diff & Commit"
	);
	return () => {
		unregTab();
		unregAction();
		unregShortcut();
	};
});
`

// ---------------------------------------------------------------------------
// 2. @pig-roam/workspaces
// ---------------------------------------------------------------------------

const extraWorkspacesServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const WorkspacesStatus = local("pig-roam.workspaces.status", {
	version: 1,
	params: {},
	members: {
		apiPrefix: str(),
		recentEnabled: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(WorkspacesStatus, () => ({
		apiPrefix: constant("/api/workspace"),
		recentEnabled: constant(true),
		status: constant("ready"),
	}));
});
`

const extraWorkspacesWebTS = `import { defineFacet, getShell } from "@pig-roam/app/v1/web";

async function switchWorkspacePath(targetPath: string): Promise<void> {
	const trimmed = String(targetPath || "").trim();
	if (!trimmed) return;
	const shell = getShell();
	try {
		const res = await shell.apiFetch<any>("/api/workspace/select", {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({ path: trimmed }),
		});
		const nextCwd = typeof res?.cwd === "string" && res.cwd ? res.cwd : trimmed;
		window.dispatchEvent(
			new CustomEvent("pig-roam:workspace-changed", {
				detail: {
					cwd: nextCwd,
					recent: Array.isArray(res?.recent) ? res.recent : undefined,
				},
			})
		);
	} catch (err) {
		console.error("[pig-roam] workspace select failed:", err);
	}
}

async function openSwitchWorkspacePrompt(): Promise<void> {
	const shell = getShell();
	let recentList: Array<{ path?: string; name?: string }> = [];
	try {
		const res = await shell.apiFetch<any>("/api/workspace/recent");
		if (Array.isArray(res?.recent)) recentList = res.recent;
	} catch (_) {}
	const recentHint =
		recentList.length > 0
			? "\n\nRecent workspaces:\n" +
			  recentList
					.slice(0, 8)
					.map((r, i) => String(i + 1) + ". " + (r.path || r.name || ""))
					.join("\n") +
			  "\n\nEnter a folder path or recent number:"
			: "\n\nEnter a workspace folder path:";
	const raw = window.prompt("Switch Workspace" + recentHint, shell.getState().cwd || "");
	if (raw === null) return;
	const trimmed = raw.trim();
	if (!trimmed) return;
	const idx = Number(trimmed);
	if (
		Number.isInteger(idx) &&
		idx >= 1 &&
		idx <= recentList.length &&
		recentList[idx - 1]?.path
	) {
		await switchWorkspacePath(String(recentList[idx - 1].path));
		return;
	}
	await switchWorkspacePath(trimmed);
}

function mountWorkspaceTopBarChip(host: HTMLElement): () => void {
	const sh = getShell();
	let disposed = false;
	const basenameOf = (p: string): string => {
		const clean = (p || "").replace(/[\\/]+$/, "");
		if (!clean) return "Workspace";
		const parts = clean.split(/[\\/]/);
		return parts[parts.length - 1] || clean;
	};

	const wsBtn = document.createElement("button");
	wsBtn.type = "button";
	wsBtn.className = "pig-roam-workspace-chip";
	wsBtn.title = "Switch workspace";
	wsBtn.style.cssText =
		"display:inline-flex;align-items:center;gap:5px;max-width:190px;flex-shrink:0;" +
		"background:var(--bg);color:var(--text);border:1px solid var(--border);" +
		"border-radius:999px;padding:3px 9px;font-size:11.5px;font-weight:600;" +
		"cursor:pointer;line-height:1.3;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
	const wsIcon = document.createElement("span");
	wsIcon.textContent = "📁";
	wsIcon.style.flexShrink = "0";
	const wsLabel = document.createElement("span");
	wsLabel.textContent = "Workspace";
	wsLabel.style.cssText = "overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
	wsBtn.append(wsIcon, wsLabel);
	host.append(wsBtn);

	let currentWorkspaceCwd = sh.getState().cwd || "";
	const syncWorkspaceChip = (cwdVal: string) => {
		const next = (cwdVal || "").trim();
		if (next) currentWorkspaceCwd = next;
		wsLabel.textContent = currentWorkspaceCwd ? basenameOf(currentWorkspaceCwd) : "Workspace";
		wsBtn.title = currentWorkspaceCwd ? ("Workspace: " + currentWorkspaceCwd) : "Switch workspace";
	};
	syncWorkspaceChip(currentWorkspaceCwd);

	let wsPopover: HTMLDivElement | null = null;
	const closeWsPopover = () => {
		if (wsPopover) {
			wsPopover.remove();
			wsPopover = null;
		}
		document.removeEventListener("mousedown", onOutsideWsClick, true);
		document.removeEventListener("keydown", onWsKeyDown, true);
	};
	const onOutsideWsClick = (ev: MouseEvent) => {
		const target = ev.target as Node | null;
		if (!target) return;
		if (wsPopover && wsPopover.contains(target)) return;
		if (wsBtn.contains(target)) return;
		closeWsPopover();
	};
	const onWsKeyDown = (ev: KeyboardEvent) => {
		if (ev.key === "Escape") {
			ev.preventDefault();
			closeWsPopover();
		}
	};

	const openWsPopover = async () => {
		if (wsPopover) {
			closeWsPopover();
			return;
		}
		const rect = wsBtn.getBoundingClientRect();
		const pop = document.createElement("div");
		pop.className = "pig-roam-workspace-popover";
		pop.style.cssText =
			"position:fixed;z-index:1200;top:" + Math.round(rect.bottom + 6) + "px;" +
			"left:" + Math.max(8, Math.min(Math.round(rect.left), window.innerWidth - 348)) + "px;" +
			"width:340px;max-width:calc(100vw - 16px);background:var(--bg-elev);color:var(--text);" +
			"border:1px solid var(--border-strong, var(--border));border-radius:12px;" +
			"box-shadow:0 12px 32px rgba(0,0,0,0.34);padding:10px;display:flex;flex-direction:column;gap:8px;";
		const popHeader = document.createElement("div");
		popHeader.style.cssText = "display:flex;align-items:center;justify-content:space-between;gap:8px;";
		const popTitle = document.createElement("span");
		popTitle.textContent = "Workspace";
		popTitle.style.cssText = "font-size:11.5px;font-weight:700;text-transform:uppercase;letter-spacing:0.05em;color:var(--text-muted);";
		popHeader.append(popTitle);

		const inputRow = document.createElement("div");
		inputRow.style.cssText = "display:flex;align-items:center;gap:6px;";
		const pathInput = document.createElement("input");
		pathInput.type = "text";
		pathInput.placeholder = "/path/to/workspace";
		pathInput.value = currentWorkspaceCwd;
		pathInput.style.cssText =
			"flex:1;min-width:0;background:var(--bg);color:var(--text);border:1px solid var(--border);" +
			"border-radius:7px;padding:5px 8px;font-family:var(--mono, monospace);font-size:11.5px;outline:none;";
		const goBtn = document.createElement("button");
		goBtn.type = "button";
		goBtn.textContent = "Switch";
		goBtn.style.cssText =
			"background:var(--accent);color:var(--on-accent);border:0;border-radius:7px;" +
			"padding:5px 10px;font-size:11.5px;font-weight:600;cursor:pointer;flex-shrink:0;";
		inputRow.append(pathInput, goBtn);

		const errBox = document.createElement("div");
		errBox.style.cssText = "display:none;font-size:11.5px;color:var(--err, #f4948c);padding:2px 2px;";
		const recentWrap = document.createElement("div");
		recentWrap.style.cssText = "display:flex;flex-direction:column;gap:3px;max-height:220px;overflow-y:auto;";
		recentWrap.textContent = "Loading recent workspaces...";

		pop.append(popHeader, inputRow, errBox, recentWrap);
		document.body.append(pop);
		wsPopover = pop;
		document.addEventListener("mousedown", onOutsideWsClick, true);
		document.addEventListener("keydown", onWsKeyDown, true);

		const selectWorkspace = async (targetPath: string) => {
			const trimmedPath = (targetPath || "").trim();
			if (!trimmedPath) return;
			errBox.style.display = "none";
			goBtn.disabled = true;
			try {
				const data = await sh.apiFetch<any>("/api/workspace/select", {
					method: "POST",
					body: JSON.stringify({ path: trimmedPath }),
				});
				const nextCwd = String(data.cwd || trimmedPath);
				syncWorkspaceChip(nextCwd);
				sh.setState({ cwd: nextCwd, workspaceFiles: [] });
				window.dispatchEvent(new CustomEvent("pig-roam:workspace-changed", {
					detail: { cwd: nextCwd, recent: Array.isArray(data.recent) ? data.recent : [] },
				}));
				closeWsPopover();
			} catch (err) {
				errBox.textContent = String(err);
				errBox.style.display = "block";
			} finally {
				goBtn.disabled = false;
			}
		};

		const renderRecentList = (activeCwd: string, items: Array<{ path: string; name?: string }>) => {
			recentWrap.innerHTML = "";
			if (!items || items.length === 0) {
				recentWrap.textContent = "No recent workspaces yet.";
				return;
			}
			for (const item of items) {
				if (!item || !item.path) continue;
				const isCurrent = item.path === activeCwd;
				const row = document.createElement("div");
				row.style.cssText =
					"display:flex;align-items:center;gap:6px;border-radius:8px;padding:5px 7px;" +
					"background:" + (isCurrent ? "var(--accent-soft)" : "transparent") + ";";
				const pickBtn = document.createElement("button");
				pickBtn.type = "button";
				pickBtn.title = item.path;
				pickBtn.style.cssText =
					"flex:1;min-width:0;text-align:left;background:transparent;border:0;padding:0;" +
					"cursor:pointer;display:flex;flex-direction:column;gap:1px;";
				const nameLine = document.createElement("span");
				nameLine.textContent = (isCurrent ? "● " : "") + (item.name || basenameOf(item.path));
				nameLine.style.cssText = "font-size:12px;font-weight:600;color:" + (isCurrent ? "var(--accent)" : "var(--text)") + ";";
				const pathLine = document.createElement("span");
				pathLine.textContent = item.path;
				pathLine.style.cssText = "font-size:10.5px;font-family:var(--mono, monospace);color:var(--text-dim);";
				pickBtn.append(nameLine, pathLine);
				pickBtn.onclick = () => { void selectWorkspace(item.path); };
				row.append(pickBtn);
				if (!isCurrent) {
					const rmBtn = document.createElement("button");
					rmBtn.type = "button";
					rmBtn.textContent = "×";
					rmBtn.title = "Remove from recent";
					rmBtn.style.cssText = "background:transparent;border:0;color:var(--text-dim);cursor:pointer;font-size:14px;";
					rmBtn.onclick = async (ev) => {
						ev.stopPropagation();
						try {
							const d = await sh.apiFetch<any>("/api/workspace/recent?path=" + encodeURIComponent(item.path), { method: "DELETE" });
							renderRecentList(String(d?.cwd || activeCwd), Array.isArray(d?.recent) ? d.recent : []);
						} catch {}
					};
					row.append(rmBtn);
				}
				recentWrap.append(row);
			}
		};

		goBtn.onclick = () => { void selectWorkspace(pathInput.value); };
		pathInput.onkeydown = (ev: KeyboardEvent) => {
			if (ev.key === "Enter") {
				ev.preventDefault();
				void selectWorkspace(pathInput.value);
			}
		};
		try {
			const data = await sh.apiFetch<any>("/api/workspace/recent");
			if (!wsPopover || disposed) return;
			const activeCwd = String(data?.cwd || currentWorkspaceCwd || "");
			if (activeCwd) {
				syncWorkspaceChip(activeCwd);
				if (!pathInput.value) pathInput.value = activeCwd;
			}
			renderRecentList(activeCwd, Array.isArray(data?.recent) ? data.recent : []);
		} catch {
			if (wsPopover && !disposed) recentWrap.textContent = "Unable to load recent workspaces.";
		}
	};

	wsBtn.onclick = () => { void openWsPopover(); };
	const unsub = sh.subscribe((st) => {
		if (st && typeof st.cwd === "string" && st.cwd) syncWorkspaceChip(st.cwd);
	});
	const onWsChanged = (ev: Event) => {
		const detail = (ev as CustomEvent).detail || {};
		if (detail && typeof detail.cwd === "string" && detail.cwd) syncWorkspaceChip(detail.cwd);
	};
	window.addEventListener("pig-roam:workspace-changed", onWsChanged);
	if (!currentWorkspaceCwd) {
		void sh.apiFetch<any>("/api/workspace/recent").then((data) => {
			if (!disposed && data && typeof data.cwd === "string" && data.cwd) syncWorkspaceChip(data.cwd);
		}).catch(() => {});
	}
	return () => {
		disposed = true;
		closeWsPopover();
		window.removeEventListener("pig-roam:workspace-changed", onWsChanged);
		unsub();
	};
}

export default defineFacet(() => {
	const shell = getShell();
	const unregToolbar = shell.registerChromeToolbarItem({
		id: "workspace-switcher",
		order: 10,
		render: (el) => mountWorkspaceTopBarChip(el),
	});
	const unregAction = shell.registerPaletteAction({
		id: "switch-workspace",
		label: "Switch Workspace...",
		category: "Workspace",
		shortcut: "Cmd+O",
		keywords: "folder directory cwd project recent open",
		run: () => {
			void openSwitchWorkspacePrompt();
		},
	});
	const unregShortcut = shell.registerShortcutHelp(
		"Workspace",
		"Cmd+O",
		"Switch Workspace"
	);
	return () => {
		unregToolbar();
		unregAction();
		unregShortcut();
	};
});
`

// ---------------------------------------------------------------------------
// 3. @pig-roam/export-md
// ---------------------------------------------------------------------------

const extraExportMDServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const ExportMDStatus = local("pig-roam.export-md.status", {
	version: 1,
	params: {},
	members: {
		format: str(),
		durableSupported: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(ExportMDStatus, () => ({
		format: constant("md"),
		durableSupported: constant(true),
		status: constant("ready"),
	}));
});
`

const extraExportMDWebTS = `import { defineFacet, getShell } from "@pig-roam/app/v1/web";

function exportCurrentDurableMarkdown(): void {
	const shell = getShell();
	const convId = shell.getState().activeDurableId;
	if (!convId) {
		shell.setState({ lastApplyMessage: "No active durable conversation to export." });
		return;
	}
	const url =
		"/api/durable/conversations/" +
		encodeURIComponent(convId) +
		"/export?format=md";
	const a = document.createElement("a");
	a.href = url;
	a.download = "conversation-" + convId + ".md";
	a.style.display = "none";
	document.body.appendChild(a);
	a.click();
	a.remove();
}

export default defineFacet(() => {
	const shell = getShell();
	const unregAction = shell.registerPaletteAction({
		id: "export-durable-md",
		label: "Export Current Durable (.md)",
		category: "Session",
		keywords: "markdown download conversation save durable export",
		run: () => {
			exportCurrentDurableMarkdown();
		},
	});
	const unregHeader = shell.registerTranscriptHeaderExt({
		id: "durable-export",
		order: 30,
		mountSettings: (container, ctx) => {
			const exportRow = document.createElement("div");
			exportRow.className = "pig-roam-export-buttons";
			exportRow.style.cssText = "display:flex;gap:6px;";

			const triggerExport = async (format: "md" | "json") => {
				const durId = ctx.getDurableId();
				if (!durId) return;
				try {
					const text = await sh.exportSession(durId, format === "json" ? "json" : "markdown");
					const blob = new Blob([text], { type: format === "json" ? "application/json" : "text/markdown" });
					const dlUrl = URL.createObjectURL(blob);
					const a = document.createElement("a");
					a.href = dlUrl;
					a.download = "conversation-" + durId.slice(0, 8) + "." + format;
					document.body.appendChild(a);
					a.click();
					a.remove();
					window.setTimeout(() => URL.revokeObjectURL(dlUrl), 1000);
				} catch (err) {
					ctx.showMessage(String(err));
				}
			};

			const mdBtn = document.createElement("button");
			mdBtn.type = "button";
			mdBtn.textContent = "Export .md";
			mdBtn.style.cssText =
				"flex:1;background:var(--bg);color:var(--text);border:1px solid var(--border);" +
				"border-radius:6px;padding:5px 8px;font-size:11.5px;font-weight:600;cursor:pointer;";
			mdBtn.onclick = () => { void triggerExport("md"); };

			const jsonBtn = document.createElement("button");
			jsonBtn.type = "button";
			jsonBtn.textContent = "Export .json";
			jsonBtn.style.cssText =
				"flex:1;background:var(--bg);color:var(--text);border:1px solid var(--border);" +
				"border-radius:6px;padding:5px 8px;font-size:11.5px;font-weight:600;cursor:pointer;";
			jsonBtn.onclick = () => { void triggerExport("json"); };

			exportRow.append(mdBtn, jsonBtn);
			container.append(exportRow);
			return () => { exportRow.remove(); };
		},
	});
	return () => {
		unregHeader();
		unregAction();
	};
});
`

// ---------------------------------------------------------------------------
// 4. @pig-roam/command-palette
// ---------------------------------------------------------------------------

const extraCommandPaletteServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const CommandPaletteStatus = local("pig-roam.command-palette.status", {
	version: 1,
	params: {},
	members: {
		shortcut: str(),
		enabled: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(CommandPaletteStatus, () => ({
		shortcut: constant("Cmd+K"),
		enabled: constant(true),
		status: constant("ready"),
	}));
});
`

const extraCommandPaletteWebTS = `import { defineFacet, getShell } from "@pig-roam/app/v1/web";
import type { PaletteActionSpec } from "@pig-roam/app/v1/web";

function closeCmdKOverlay(): void {
	const existing = document.getElementById("pig-roam-cmdk-overlay");
	if (existing) existing.remove();
}

function getBuiltinActions(): PaletteActionSpec[] {
	const shell = getShell();
	const openAdminTarget = (tabId: string) => {
		window.dispatchEvent(new CustomEvent("pig-roam:open-admin", { detail: { tab: tabId } }));
	};
	const adminItems: PaletteActionSpec[] = [
		{ id: "admin-secrets", label: "Secrets", category: "Admin", keywords: "keys api env", run: () => openAdminTarget("secrets") },
		{ id: "admin-providers", label: "Providers", category: "Admin", keywords: "models llm openai anthropic", run: () => openAdminTarget("providers") },
		{ id: "admin-backup", label: "Backup", category: "Admin", keywords: "export restore archive", run: () => openAdminTarget("backup") },
		{ id: "admin-plugins", label: "Plugins & Reload", category: "Admin", keywords: "hot reload chord extensions", run: () => openAdminTarget("plugins") },
		{ id: "admin-signin", label: "Sign-In", category: "Admin", keywords: "auth oauth login", run: () => openAdminTarget("signin") },
		{ id: "admin-control", label: "Control", category: "Admin", keywords: "daemon runtime control", run: () => openAdminTarget("control") },
		{ id: "admin-runtime", label: "Runtime Admin", category: "Admin", keywords: "status diagnostics runtime", run: () => openAdminTarget("admin") },
		{ id: "admin-notes", label: "Notes", category: "Admin", keywords: "scratchpad memo", run: () => openAdminTarget("notes") },
	];
	return [
		{ id: "route-home", label: "Switch to Home", category: "Navigate", shortcut: "Cmd+1", keywords: "dashboard landing", run: () => shell.setRoute("home") },
		{ id: "route-coding", label: "Switch to Coding", category: "Navigate", shortcut: "Cmd+2", keywords: "chat session workspace", run: () => shell.setRoute("coding") },
		{ id: "route-admin", label: "Switch to Admin", category: "Navigate", shortcut: "Cmd+3", keywords: "settings plugins", run: () => shell.setRoute("admin") },
		...adminItems,
		{
			id: "new-session",
			label: "New Session",
			category: "Session",
			keywords: "clear fresh chat",
			run: () => {
				shell.setState({
					activeDurableId: null,
					activeSessionId: null,
					activeSessionPath: null,
					activeSessionTitle: null,
					messages: [],
					activeRoute: "coding",
				});
				window.dispatchEvent(new CustomEvent("pig-roam:session-clear"));
			},
		},
		{
			id: "new-durable",
			label: "New Durable Session",
			category: "Session",
			keywords: "sqlite conversation durable",
			run: () => { void shell.createDurableConversation(); },
		},
		...shell.getPaletteActions(),
		{
			id: "toggle-inspector",
			label: "Toggle Inspector",
			category: "View",
			keywords: "right panel sidebar workspace",
			run: () => { window.dispatchEvent(new CustomEvent("pig-roam:toggle-inspector")); },
		},
		{
			id: "toggle-theme",
			label: "Toggle Light/Dark Theme",
			category: "View",
			keywords: "appearance color dark light mode",
			run: () => { shell.toggleTheme(); },
		},
		...(() => {
			const skinActions: PaletteActionSpec[] = [];
			const skins = typeof shell.listSkins === "function" ? shell.listSkins() : [];
			const active = typeof shell.getActiveSkin === "function" ? shell.getActiveSkin() : null;
			if (skins.length > 0 || active) {
				skinActions.push({
					id: "skin-default",
					label: active ? "Skin: Reset to Default PiG Roam UI" : "Skin: Default PiG Roam UI (Active)",
					category: "Skin",
					keywords: "skin theme default reset clear ui",
					run: () => { shell.setActiveSkin(null); },
				});
				for (const sk of skins) {
					const isCurrent = active && active.id === sk.id;
					skinActions.push({
						id: "skin-" + sk.id,
						label: "Skin: " + sk.label + (isCurrent ? " (Active)" : ""),
						category: "Skin",
						keywords: "skin theme " + sk.id + " " + sk.label + " " + (sk.harnessId || ""),
						run: () => { shell.setActiveSkin(sk.id); },
					});
				}
			}
			return skinActions;
		})(),
		{
			id: "apply-plugins",
			label: "Apply Plugins",
			category: "Runtime",
			keywords: "reload rebuild hot-reload",
			run: () => { void shell.applyPlugins(); },
		},
	];
}

function openCmdKOverlay(): void {
	closeCmdKOverlay();
	const overlay = document.createElement("div");
	overlay.id = "pig-roam-cmdk-overlay";
	overlay.className = "pig-roam-cmdk-overlay";
	overlay.setAttribute("role", "dialog");
	overlay.setAttribute("aria-modal", "true");
	overlay.setAttribute("aria-label", "Command Palette");
	overlay.style.cssText =
		"position:fixed;inset:0;z-index:9999;display:flex;align-items:flex-start;justify-content:center;" +
		"padding:min(14vh, 110px) 16px 24px;background:rgba(0,0,0,0.52);backdrop-filter:blur(4px);";

	const modal = document.createElement("div");
	modal.style.cssText =
		"width:min(560px, 100%);max-height:min(70vh, 520px);display:flex;flex-direction:column;" +
		"background:var(--bg-elev);color:var(--text);border:1px solid var(--border);border-radius:14px;" +
		"box-shadow:0 24px 64px rgba(0,0,0,0.45);overflow:hidden;";

	const header = document.createElement("div");
	header.style.cssText =
		"display:flex;align-items:center;gap:10px;padding:12px 14px;border-bottom:1px solid var(--border);background:var(--bg);";

	const input = document.createElement("input");
	input.type = "text";
	input.placeholder = "Type a command or jump to a view...";
	input.autocomplete = "off";
	input.spellcheck = false;
	input.style.cssText =
		"flex:1;min-width:0;background:transparent;color:var(--text);border:0;outline:none;font-size:14px;";

	const escHint = document.createElement("kbd");
	escHint.textContent = "ESC";
	escHint.style.cssText =
		"font-size:10px;font-weight:700;padding:2px 6px;border-radius:5px;border:1px solid var(--border);" +
		"color:var(--text-muted);background:var(--bg-elev);flex-shrink:0;";
	header.append(input, escHint);

	const list = document.createElement("div");
	list.style.cssText = "flex:1;min-height:0;overflow-y:auto;padding:8px;display:flex;flex-direction:column;gap:2px;";

	const footer = document.createElement("div");
	footer.style.cssText =
		"display:flex;align-items:center;justify-content:space-between;gap:8px;padding:8px 14px;" +
		"border-top:1px solid var(--border);background:var(--bg);font-size:11px;color:var(--text-muted);";
	footer.textContent = "↑/↓ Navigate · Enter Execute · Cmd+K or ? Toggle · Esc Close";

	modal.append(header, list, footer);
	overlay.appendChild(modal);

	const allActions = getBuiltinActions();
	let filtered: PaletteActionSpec[] = allActions;
	let selectedIdx = 0;

	const executeAction = (action: PaletteActionSpec | undefined) => {
		if (!action) return;
		closeCmdKOverlay();
		action.run();
	};

	const renderItems = () => {
		const q = input.value.trim().toLowerCase();
		filtered = allActions.filter((a) => {
			if (!q) return true;
			const hay = (a.label + " " + a.category + " " + (a.keywords || "") + " " + (a.shortcut || "")).toLowerCase();
			return hay.includes(q);
		});
		if (selectedIdx >= filtered.length) selectedIdx = Math.max(0, filtered.length - 1);
		list.innerHTML = "";
		if (filtered.length === 0) {
			const empty = document.createElement("div");
			empty.textContent = "No matching commands.";
			empty.style.cssText = "padding:18px 12px;text-align:center;font-size:12.5px;color:var(--text-muted);";
			list.appendChild(empty);
			return;
		}
		filtered.forEach((act, idx) => {
			const row = document.createElement("button");
			row.type = "button";
			const active = idx === selectedIdx;
			row.style.cssText =
				"width:100%;display:flex;align-items:center;justify-content:space-between;gap:10px;text-align:left;" +
				"padding:8px 10px;border-radius:8px;cursor:pointer;font-size:13px;" +
				"border:1px solid " + (active ? "var(--accent)" : "transparent") + ";" +
				"background:" + (active ? "var(--accent-soft)" : "transparent") + ";" +
				"color:" + (active ? "var(--accent)" : "var(--text)") + ";";

			const left = document.createElement("span");
			left.style.cssText = "display:flex;align-items:center;gap:8px;min-width:0;flex:1;";
			const cat = document.createElement("span");
			cat.textContent = act.category;
			cat.style.cssText =
				"font-size:10px;font-weight:700;text-transform:uppercase;letter-spacing:0.04em;" +
				"padding:2px 6px;border-radius:5px;border:1px solid var(--border);color:var(--text-muted);flex-shrink:0;";
			const lbl = document.createElement("span");
			lbl.textContent = act.label;
			lbl.style.cssText = "font-weight:" + (active ? "600" : "500") + ";overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
			left.append(cat, lbl);
			row.appendChild(left);

			if (act.shortcut) {
				const kbd = document.createElement("kbd");
				kbd.textContent = act.shortcut;
				kbd.style.cssText =
					"font-size:10.5px;font-weight:600;padding:2px 6px;border-radius:5px;" +
					"border:1px solid var(--border);color:var(--text-muted);background:var(--bg);flex-shrink:0;";
				row.appendChild(kbd);
			}
			row.onmouseenter = () => {
				if (selectedIdx !== idx) {
					selectedIdx = idx;
					renderItems();
				}
			};
			row.onclick = () => executeAction(act);
			list.appendChild(row);
			if (active) {
				row.scrollIntoView({ block: "nearest" });
			}
		});
	};

	input.oninput = () => {
		selectedIdx = 0;
		renderItems();
	};
	input.onkeydown = (ev: KeyboardEvent) => {
		if (ev.key === "Escape") {
			ev.preventDefault();
			closeCmdKOverlay();
		} else if (ev.key === "ArrowDown") {
			ev.preventDefault();
			if (filtered.length > 0) {
				selectedIdx = (selectedIdx + 1) % filtered.length;
				renderItems();
			}
		} else if (ev.key === "ArrowUp") {
			ev.preventDefault();
			if (filtered.length > 0) {
				selectedIdx = (selectedIdx - 1 + filtered.length) % filtered.length;
				renderItems();
			}
		} else if (ev.key === "Enter") {
			ev.preventDefault();
			executeAction(filtered[selectedIdx]);
		}
	};
	overlay.onclick = (ev: MouseEvent) => {
		if (ev.target === overlay) closeCmdKOverlay();
	};

	document.body.appendChild(overlay);
	renderItems();
	input.focus();
}

function toggleCmdKOverlay(): void {
	if (document.getElementById("pig-roam-cmdk-overlay")) {
		closeCmdKOverlay();
	} else {
		openCmdKOverlay();
	}
}

export default defineFacet(() => {
	const shell = getShell();
	const unregShortcut = shell.registerShortcutHelp("Navigation", "Cmd+K", "Command Palette");
	const onKeyDown = (ev: KeyboardEvent) => {
		const mod = ev.metaKey || ev.ctrlKey;
		const key = ev.key.toLowerCase();
		if (mod && key === "k") {
			ev.preventDefault();
			const shortcutsOverlay = document.getElementById("pig-roam-shortcuts-overlay");
			if (shortcutsOverlay) shortcutsOverlay.remove();
			toggleCmdKOverlay();
			return;
		}
		if (ev.key === "?" && !mod && !ev.altKey) {
			const activeEl = document.activeElement as HTMLElement | null;
			const tag = activeEl?.tagName?.toUpperCase() || "";
			const isEditable = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || !!activeEl?.isContentEditable;
			if (!isEditable) {
				ev.preventDefault();
				toggleCmdKOverlay();
			}
		}
	};
	const onOpenPalette = () => {
		// The frame opens its own menu. It can't stop this listener: one on the window runs in the order it was added.
		if (document.querySelector(".roam-frame")) return;
		openCmdKOverlay();
	};
	window.addEventListener("keydown", onKeyDown);
	window.addEventListener("pig-roam:open-palette", onOpenPalette);
	return () => {
		window.removeEventListener("keydown", onKeyDown);
		window.removeEventListener("pig-roam:open-palette", onOpenPalette);
		closeCmdKOverlay();
		unregShortcut();
	};
});
`

// ---------------------------------------------------------------------------
// 5. @pig-roam/keyboard-shortcuts
// ---------------------------------------------------------------------------

const extraKeyboardShortcutsServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const KeyboardShortcutsStatus = local("pig-roam.keyboard-shortcuts.status", {
	version: 1,
	params: {},
	members: {
		shortcut: str(),
		enabled: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(KeyboardShortcutsStatus, () => ({
		shortcut: constant("Cmd+/"),
		enabled: constant(true),
		status: constant("ready"),
	}));
});
`

const extraKeyboardShortcutsWebTS = `import { defineFacet, getShell } from "@pig-roam/app/v1/web";

let shortcutsEscCleanup: (() => void) | null = null;

function closeShortcutsModal(): void {
	if (shortcutsEscCleanup) {
		const fn = shortcutsEscCleanup;
		shortcutsEscCleanup = null;
		fn();
	}
	const existing = document.getElementById("pig-roam-shortcuts-overlay");
	if (existing) existing.remove();
}

function openShortcutsModal(): void {
	const cmdk = document.getElementById("pig-roam-cmdk-overlay");
	if (cmdk) cmdk.remove();
	closeShortcutsModal();
	const shell = getShell();
	const overlay = document.createElement("div");
	overlay.id = "pig-roam-shortcuts-overlay";
	overlay.className = "pig-roam-shortcuts-overlay";
	overlay.setAttribute("role", "dialog");
	overlay.setAttribute("aria-modal", "true");
	overlay.setAttribute("aria-label", "Keyboard Shortcuts");
	overlay.style.cssText =
		"position:fixed;inset:0;z-index:9999;display:flex;align-items:flex-start;justify-content:center;" +
		"padding:min(12vh, 96px) 16px 24px;background:rgba(0,0,0,0.52);backdrop-filter:blur(4px);";

	const modal = document.createElement("div");
	modal.style.cssText =
		"width:min(540px, 100%);max-height:min(76vh, 580px);display:flex;flex-direction:column;" +
		"background:var(--bg-elev);color:var(--text);border:1px solid var(--border);border-radius:14px;" +
		"box-shadow:0 24px 64px rgba(0,0,0,0.45);overflow:hidden;";

	const header = document.createElement("div");
	header.style.cssText =
		"display:flex;align-items:center;justify-content:space-between;gap:10px;padding:12px 16px;" +
		"border-bottom:1px solid var(--border);background:var(--bg);";
	const title = document.createElement("div");
	title.textContent = "Keyboard Shortcuts";
	title.style.cssText = "font-size:14px;font-weight:700;color:var(--text);";
	const closeBtn = document.createElement("button");
	closeBtn.type = "button";
	closeBtn.setAttribute("aria-label", "Close keyboard shortcuts");
	closeBtn.textContent = "×";
	closeBtn.style.cssText =
		"width:26px;height:26px;display:inline-flex;align-items:center;justify-content:center;border-radius:6px;" +
		"border:1px solid var(--border);background:var(--bg-elev);color:var(--text-muted);font-size:16px;line-height:1;cursor:pointer;";
	header.append(title, closeBtn);

	const body = document.createElement("div");
	body.style.cssText =
		"flex:1;min-height:0;overflow-y:auto;padding:14px 16px;display:flex;flex-direction:column;gap:16px;";

	const groups: Array<{ title: string; items: Array<{ keys: string[]; label: string; sep?: string }> }> = [
		{
			title: "Navigation",
			items: [
				{ keys: ["Cmd+1"], label: "Home" },
				{ keys: ["Cmd+2"], label: "Coding" },
				{ keys: ["Cmd+3"], label: "Admin" },
				{ keys: ["Cmd+/"], label: "Keyboard Shortcuts" },
			],
		},
		{
			title: "Workspace",
			items: [
				{ keys: ["/"], label: "Slash Commands in Composer" },
				{ keys: ["@"], label: "Mention Workspace File" },
			],
		},
		{
			title: "Composer",
			items: [
				{ keys: ["Enter", "Shift+Enter"], sep: " / ", label: "Send / Newline" },
				{ keys: ["↑", "↓"], sep: " / ", label: "Prompt History Recall" },
				{ keys: ["Esc"], label: "Dismiss Autocomplete / Modal" },
			],
		},
	];
	for (const extra of shell.getShortcutHelps()) {
		const targetGroup = extra.group || "Plugins";
		let grp = groups.find((g) => g.title.toLowerCase() === targetGroup.toLowerCase());
		if (!grp) {
			grp = { title: targetGroup, items: [] };
			groups.push(grp);
		}
		if (!grp.items.some((it) => it.keys.join("+") === extra.keys && it.label === extra.description)) {
			grp.items.push({ keys: [extra.keys], label: extra.description });
		}
	}

	groups.forEach((group) => {
		const section = document.createElement("div");
		section.style.cssText = "display:flex;flex-direction:column;gap:6px;";

		const heading = document.createElement("div");
		heading.textContent = group.title;
		heading.style.cssText =
			"font-size:10.5px;font-weight:700;text-transform:uppercase;letter-spacing:0.06em;color:var(--text-muted);padding-bottom:2px;";
		section.appendChild(heading);

		group.items.forEach((item) => {
			const row = document.createElement("div");
			row.style.cssText =
				"display:flex;align-items:center;justify-content:space-between;gap:12px;padding:6px 8px;" +
				"border-radius:8px;background:var(--bg);border:1px solid var(--border);font-size:12.5px;";
			const labelEl = document.createElement("span");
			labelEl.textContent = item.label;
			labelEl.style.cssText = "color:var(--text);font-weight:500;";

			const keysWrap = document.createElement("span");
			keysWrap.style.cssText = "display:inline-flex;align-items:center;gap:4px;flex-shrink:0;";
			item.keys.forEach((k, idx) => {
				if (idx > 0 && item.sep) {
					const sep = document.createElement("span");
					sep.textContent = item.sep.trim();
					sep.style.cssText = "font-size:11px;color:var(--text-muted);";
					keysWrap.appendChild(sep);
				}
				const kbd = document.createElement("kbd");
				kbd.textContent = k;
				kbd.style.cssText =
					"font-size:10.5px;font-weight:600;padding:2px 6px;border-radius:5px;" +
					"border:1px solid var(--border);color:var(--text-muted);background:var(--bg-elev);font-family:var(--font-mono, monospace);";
				keysWrap.appendChild(kbd);
			});
			row.append(labelEl, keysWrap);
			section.appendChild(row);
		});

		body.appendChild(section);
	});

	const footer = document.createElement("div");
	footer.style.cssText =
		"display:flex;align-items:center;justify-content:space-between;gap:8px;padding:8px 16px;" +
		"border-top:1px solid var(--border);background:var(--bg);font-size:11px;color:var(--text-muted);";
	footer.textContent = "Cmd+/ Toggle · Esc Close";

	modal.append(header, body, footer);
	overlay.appendChild(modal);

	const onEsc = (ev: KeyboardEvent) => {
		if (ev.key === "Escape") {
			ev.preventDefault();
			ev.stopPropagation();
			closeShortcutsModal();
		}
	};
	shortcutsEscCleanup = () => {
		window.removeEventListener("keydown", onEsc, true);
	};
	closeBtn.onclick = () => closeShortcutsModal();
	overlay.onclick = (ev: MouseEvent) => {
		if (ev.target === overlay) closeShortcutsModal();
	};
	window.addEventListener("keydown", onEsc, true);

	document.body.appendChild(overlay);
	closeBtn.focus();
}

function toggleShortcutsModal(): void {
	if (document.getElementById("pig-roam-shortcuts-overlay")) {
		closeShortcutsModal();
	} else {
		openShortcutsModal();
	}
}

export default defineFacet(() => {
	const shell = getShell();
	const unregAction = shell.registerPaletteAction({
		id: "keyboard-shortcuts",
		label: "Keyboard Shortcuts",
		category: "Help",
		shortcut: "Cmd+/",
		keywords: "hotkeys keybindings help cheat sheet",
		run: () => {
			openShortcutsModal();
		},
	});
	const onOpenShortcuts = () => {
		// As for the menu: the frame opens its own list.
		if (document.querySelector(".roam-frame")) return;
		openShortcutsModal();
	};
	const onKeyDown = (ev: KeyboardEvent) => {
		const mod = ev.metaKey || ev.ctrlKey;
		if (mod && !ev.altKey && (ev.key === "/" || ev.code === "Slash")) {
			const activeEl = document.activeElement as HTMLElement | null;
			const tag = activeEl?.tagName?.toUpperCase() || "";
			const isEditable = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || !!activeEl?.isContentEditable;
			if (ev.metaKey || !isEditable) {
				ev.preventDefault();
				toggleShortcutsModal();
			}
		}
	};
	window.addEventListener("pig-roam:open-shortcuts", onOpenShortcuts);
	window.addEventListener("keydown", onKeyDown);
	return () => {
		window.removeEventListener("pig-roam:open-shortcuts", onOpenShortcuts);
		window.removeEventListener("keydown", onKeyDown);
		closeShortcutsModal();
		unregAction();
	};
});
`

// ---------------------------------------------------------------------------
// 6. @pig-roam/workspace-search
// ---------------------------------------------------------------------------

const extraWorkspaceSearchServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const WorkspaceSearchStatus = local("pig-roam.workspace-search.status", {
	version: 1,
	params: {},
	members: {
		apiPath: str(),
		enabled: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(WorkspaceSearchStatus, () => ({
		apiPath: constant("/api/workspace/search"),
		enabled: constant(true),
		status: constant("ready"),
	}));
});
`

const extraWorkspaceSearchWebTS = `import { defineFacet, getShell } from "@pig-roam/app/v1/web";

export default defineFacet(() => {
	const shell = getShell();
	const unregTab = shell.registerCodingInspectorTab({
		id: "search",
		label: "Search",
		order: 15,
		render: (body, ctx) => {
			let disposed = false;
			const wrap = document.createElement("div");
			wrap.className = "pig-roam-workspace-search-tab";
			wrap.style.cssText = "display:flex;flex-direction:column;gap:8px;";

			const searchInput = document.createElement("input");
			searchInput.type = "search";
			searchInput.placeholder = "Search workspace file contents...";
			searchInput.style.cssText =
				"width:100%;background:var(--bg);color:var(--text);border:1px solid var(--border);" +
				"border-radius:7px;padding:6px 9px;font-size:12px;outline:none;box-sizing:border-box;";

			const matchesWrap = document.createElement("div");
			matchesWrap.style.cssText = "display:flex;flex-direction:column;gap:4px;";
			const previewHeader = document.createElement("div");
			previewHeader.style.cssText =
				"display:none;font-family:var(--mono);font-size:11px;font-weight:600;color:var(--accent);";
			const preview = document.createElement("pre");
			preview.style.cssText =
				"display:none;background:var(--bg);border:1px solid var(--border);border-radius:8px;" +
				"padding:8px;overflow:auto;max-height:320px;font-family:var(--mono);font-size:11.5px;margin:0;";

			let timer: number | null = null;
			let seq = 0;
			const runSearch = async (q: string) => {
				const mySeq = ++seq;
				const trimmed = q.trim();
				matchesWrap.innerHTML = "";
				if (trimmed.length < 2) return;
				matchesWrap.textContent = "Searching content...";
				try {
					const sq = "?q=" + encodeURIComponent(trimmed) + (ctx.cwd ? "&cwd=" + encodeURIComponent(ctx.cwd) : "");
					const res = await ctx.shell.apiFetch<any>("/api/workspace/search" + sq);
					if (disposed || mySeq !== seq) return;
					matchesWrap.innerHTML = "";
					const matches: Array<{ path: string; line: number; text: string }> = Array.isArray(res?.matches) ? res.matches : [];
					if (matches.length === 0) {
						matchesWrap.textContent = "No content matches.";
						return;
					}
					for (const m of matches.slice(0, 40)) {
						const btn = document.createElement("button");
						btn.type = "button";
						btn.style.cssText =
							"display:flex;flex-direction:column;gap:2px;text-align:left;padding:5px 7px;" +
							"border-radius:6px;border:1px solid var(--border);background:var(--bg-panel);" +
							"color:var(--text);cursor:pointer;font-family:var(--mono);font-size:11px;";
						const loc = document.createElement("span");
						loc.textContent = String(m.path || "") + ":" + String(m.line || 0);
						loc.style.cssText = "color:var(--accent);font-weight:600;";
						const snip = document.createElement("span");
						snip.textContent = String(m.text || "").trim();
						snip.style.cssText = "color:var(--text-muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
						btn.append(loc, snip);
						btn.onclick = async () => {
							const fq = "?path=" + encodeURIComponent(String(m.path || "")) + (ctx.cwd ? "&cwd=" + encodeURIComponent(ctx.cwd) : "");
							const fp = await ctx.shell.apiFetch<any>("/api/workspace/file" + fq);
							if (disposed) return;
							previewHeader.style.display = "block";
							previewHeader.textContent = String(m.path || "") + ":" + String(m.line || 0);
							preview.style.display = "block";
							preview.textContent = fp?.binary ? "[binary file]" : String(fp?.content || "");
						};
						matchesWrap.append(btn);
					}
				} catch {
					if (!disposed && mySeq === seq) matchesWrap.textContent = "Search failed.";
				}
			};

			searchInput.oninput = () => {
				if (timer !== null) window.clearTimeout(timer);
				timer = window.setTimeout(() => {
					timer = null;
					void runSearch(searchInput.value);
				}, 200);
			};

			wrap.append(searchInput, matchesWrap, previewHeader, preview);
			body.append(wrap);
			return () => {
				disposed = true;
				if (timer !== null) window.clearTimeout(timer);
			};
		},
	});
	return () => {
		unregTab();
	};
});
`

// ---------------------------------------------------------------------------
// 7. @pig-roam/session-pins
// ---------------------------------------------------------------------------

const extraSessionPinsServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const SessionPinsStatus = local("pig-roam.session-pins.status", {
	version: 1,
	params: {},
	members: {
		enabled: bool(),
		storageKey: str(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(SessionPinsStatus, () => ({
		enabled: constant(true),
		storageKey: constant("pig-roam.pinnedSessions"),
		status: constant("ready"),
	}));
});
`

const extraSessionPinsWebTS = `import { defineFacet, getShell } from "@pig-roam/app/v1/web";

const PINNED_SESSIONS_KEY = "pig-roam.pinnedSessions";

function loadPinned(): Set<string> {
	try {
		const raw = localStorage.getItem(PINNED_SESSIONS_KEY);
		if (raw) {
			const parsed = JSON.parse(raw);
			if (Array.isArray(parsed)) {
				return new Set(parsed.filter((v: any) => typeof v === "string" && v));
			}
		}
	} catch {}
	return new Set();
}

function savePinned(pinned: Set<string>): void {
	try {
		localStorage.setItem(PINNED_SESSIONS_KEY, JSON.stringify(Array.from(pinned)));
	} catch {}
}

export default defineFacet(() => {
	const shell = getShell();
	const pinned = loadPinned();

	const unregExt = shell.registerSessionSidebarExt({
		id: "session-pins",
		order: 10,
		isPinned: (id) => pinned.has(id),
		decorateRow: (rowEl, session, onChange) => {
			const isPinned = pinned.has(session.id);
			const pinBtn = document.createElement("button");
			pinBtn.type = "button";
			pinBtn.className = "pig-roam-session-pin-btn";
			pinBtn.textContent = isPinned ? "★" : "☆";
			pinBtn.title = isPinned ? "Unpin session" : "Pin session to top";
			pinBtn.setAttribute("aria-label", isPinned ? "Unpin session" : "Pin session");
			pinBtn.setAttribute("aria-pressed", isPinned ? "true" : "false");
			pinBtn.style.cssText =
				"background:transparent;border:0;padding:0 2px;cursor:pointer;font-size:12px;line-height:1;flex-shrink:0;" +
				"color:" + (isPinned ? "var(--accent)" : "var(--text-dim)") + ";opacity:" + (isPinned ? "1" : "0.55") + ";";
			pinBtn.onclick = (ev: MouseEvent) => {
				ev.stopPropagation();
				if (pinned.has(session.id)) pinned.delete(session.id);
				else pinned.add(session.id);
				savePinned(pinned);
				onChange();
			};
			rowEl.prepend(pinBtn);
		},
		decorateSearch: (searchWrap) => {
			const badge = document.createElement("span");
			badge.className = "pig-roam-session-count-badge";
			badge.textContent = "0";
			badge.title = "Matching sessions";
			badge.style.cssText =
				"font-family:var(--mono);font-size:10.5px;font-weight:700;padding:2px 6px;border-radius:999px;" +
				"background:var(--bg);color:var(--text-dim);border:1px solid var(--border);flex-shrink:0;";
			searchWrap.append(badge);
			return {
				updateCount: (shown, total, query) => {
					badge.textContent = query ? (shown + "/" + total) : String(total);
					badge.style.color = query ? "var(--accent)" : "var(--text-dim)";
					badge.style.borderColor = query ? "var(--accent)" : "var(--border)";
				},
				dispose: () => { badge.remove(); },
			};
		},
		onSidebarKeydown: (ev, searchInput) => {
			if (ev.key === "/" && !ev.ctrlKey && !ev.metaKey && !ev.altKey) {
				const target = ev.target as HTMLElement | null;
				const tag = target ? target.tagName : "";
				if (tag !== "INPUT" && tag !== "TEXTAREA" && !(target && target.isContentEditable)) {
					ev.preventDefault();
					searchInput.focus();
					searchInput.select();
					return true;
				}
			}
			return false;
		},
	});

	const unregShortcut = shell.registerShortcutHelp("Sessions", "/", "Focus Session Filter");
	return () => {
		unregExt();
		unregShortcut();
	};
});
`

// ---------------------------------------------------------------------------
// 8. @pig-roam/composer-extras
// ---------------------------------------------------------------------------

const extraComposerExtrasServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const ComposerExtrasStatus = local("pig-roam.composer-extras.status", {
	version: 1,
	params: {},
	members: {
		slashCommands: bool(),
		fileMentions: bool(),
		promptHistory: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(ComposerExtrasStatus, () => ({
		slashCommands: constant(true),
		fileMentions: constant(true),
		promptHistory: constant(true),
		status: constant("ready"),
	}));
});
`

const extraComposerExtrasWebTS = `import { defineFacet, getShell } from "@pig-roam/app/v1/web";
import type { ComposerSuggestionItem } from "@pig-roam/app/v1/web";

const PROMPT_HISTORY_KEY = "pig-roam.promptHistory";
const PROMPT_HISTORY_MAX = 50;

function loadPromptHistory(): string[] {
	try {
		const raw = localStorage.getItem(PROMPT_HISTORY_KEY);
		if (!raw) return [];
		const parsed = JSON.parse(raw);
		if (Array.isArray(parsed)) {
			return parsed.filter((x) => typeof x === "string" && x.trim().length > 0).slice(-PROMPT_HISTORY_MAX);
		}
	} catch {}
	return [];
}

function savePromptHistory(list: string[]): void {
	try {
		localStorage.setItem(PROMPT_HISTORY_KEY, JSON.stringify(list.slice(-PROMPT_HISTORY_MAX)));
	} catch {}
}

export default defineFacet(() => {
	const shell = getShell();
	let promptHistory = loadPromptHistory();
	let historyIdx = -1;
	let historyDraft = "";
	let cachedFilesCwd = "";
	let cachedFiles: string[] = [];
	let fetchingFiles = false;

	const onWorkspaceChanged = () => {
		cachedFiles = [];
		cachedFilesCwd = "";
	};
	window.addEventListener("pig-roam:workspace-changed", onWorkspaceChanged);

	const normalizeFilePaths = (rawList: any[]): string[] => {
		const out: string[] = [];
		for (const entry of rawList) {
			if (typeof entry === "string" && entry) out.push(entry);
			else if (entry && typeof entry.path === "string" && entry.path && !entry.isDir) out.push(entry.path);
		}
		return out;
	};

	const slashCommands: ComposerSuggestionItem[] = [
		{
			kind: "slash",
			label: "/new",
			detail: "Start a new session",
			instant: true,
			run: () => {
				shell.setState({
					activeDurableId: null,
					activeSessionId: null,
					activeSessionPath: null,
					activeSessionTitle: null,
					messages: [],
					activeRoute: "coding",
				});
				window.dispatchEvent(new CustomEvent("pig-roam:session-clear"));
			},
		},
		{ kind: "slash", label: "/durable", detail: "Create a new durable session", instant: true, run: () => { void shell.createDurableConversation(); } },
		{ kind: "slash", label: "/fork", detail: "Fork the current durable session", instant: false, insertText: "/fork" },
		{ kind: "slash", label: "/clear", detail: "Clear conversation context", instant: false, insertText: "/clear" },
		{ kind: "slash", label: "/home", detail: "Navigate to Home", instant: true, run: () => shell.setRoute("home") },
		{ kind: "slash", label: "/admin", detail: "Open Admin & Plugins", instant: true, run: () => { window.dispatchEvent(new CustomEvent("pig-roam:open-admin", { detail: { tab: "plugins" } })); } },
		{ kind: "slash", label: "/secrets", detail: "Open Secrets manager", instant: true, run: () => { window.dispatchEvent(new CustomEvent("pig-roam:open-admin", { detail: { tab: "secrets" } })); } },
		{ kind: "slash", label: "/providers", detail: "Open Providers & Models", instant: true, run: () => { window.dispatchEvent(new CustomEvent("pig-roam:open-admin", { detail: { tab: "providers" } })); } },
		{ kind: "slash", label: "/notes", detail: "Open Workspace Notes scratchpad", instant: true, run: () => { window.dispatchEvent(new CustomEvent("pig-roam:open-inspector", { detail: { viewId: "pig-roam.notes.scratchpad" } })); } },
		{ kind: "slash", label: "/theme", detail: "Toggle dark / light theme", instant: true, run: () => shell.toggleTheme() },
		{ kind: "slash", label: "/inspector", detail: "Toggle right workspace inspector", instant: true, run: () => { window.dispatchEvent(new CustomEvent("pig-roam:toggle-inspector")); } },
		{ kind: "slash", label: "/apply", detail: "Hot-reload Chord plugins", instant: true, run: () => { void shell.applyPlugins(); } },
	];

	const unregExt = shell.registerComposerExt({
		id: "composer-extras",
		order: 10,
		getSuggestions: (val, cursor, ctx) => {
			if (val.startsWith("/") && !/\s/.test(val)) {
				const needle = val.toLowerCase();
				const matched = slashCommands.filter((c) => c.label.toLowerCase().startsWith(needle));
				if (matched.length > 0) {
					return { header: "Slash commands", items: matched };
				}
				return null;
			}
			const before = val.slice(0, cursor);
			const atMatch = /(?:^|\s)@([^\s@]*)$/.exec(before);
			if (atMatch) {
				const prefix = (atMatch[1] || "").toLowerCase();
				const st = ctx.shell.getState();
				const cwd = st.cwd || "";
				if (Array.isArray(st.workspaceFiles) && st.workspaceFiles.length > 0) {
					const normalized = normalizeFilePaths(st.workspaceFiles);
					if (normalized.length > 0) {
						cachedFilesCwd = cwd;
						cachedFiles = normalized;
					}
				} else if (cachedFilesCwd !== cwd && !fetchingFiles) {
					fetchingFiles = true;
					const q = cwd ? "?cwd=" + encodeURIComponent(cwd) : "";
					void ctx.shell.apiFetch<any>("/api/workspace/files" + q).then((data) => {
						fetchingFiles = false;
						const files = Array.isArray(data?.files) ? normalizeFilePaths(data.files) : [];
						cachedFilesCwd = cwd;
						cachedFiles = files;
						ctx.refresh();
					}).catch(() => { fetchingFiles = false; });
				}
				const starts: string[] = [];
				const contains: string[] = [];
				for (const p of cachedFiles) {
					const lower = p.toLowerCase();
					if (!prefix || lower.startsWith(prefix)) starts.push(p);
					else if (lower.includes(prefix)) contains.push(p);
				}
				const combined = starts.concat(contains).slice(0, 14);
				if (combined.length > 0) {
					const start = cursor - (atMatch[1] || "").length - 1;
					return {
						header: "Workspace files",
						items: combined.map((p) => ({
							kind: "file",
							label: "@" + p,
							detail: "file",
							insertText: "@" + p + " ",
							replaceStart: start,
							replaceEnd: cursor,
						})),
					};
				}
			}
			return null;
		},
		onBeforeSubmit: (text) => {
			if (text === "/fork") {
				window.dispatchEvent(new CustomEvent("pig-roam:fork-latest"));
				return true;
			}
			return false;
		},
		onSubmitted: (text) => {
			const trimmed = text.trim();
			if (!trimmed) return;
			if (promptHistory.length === 0 || promptHistory[promptHistory.length - 1] !== trimmed) {
				promptHistory.push(trimmed);
				if (promptHistory.length > PROMPT_HISTORY_MAX) {
					promptHistory = promptHistory.slice(-PROMPT_HISTORY_MAX);
				}
				savePromptHistory(promptHistory);
			}
			historyIdx = -1;
			historyDraft = "";
		},
		onKeyDown: (e, textarea, resize) => {
			if (e.key === "ArrowUp" && !e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey) {
				const pos = typeof textarea.selectionStart === "number" ? textarea.selectionStart : 0;
				const onFirstLine = textarea.value === "" || !textarea.value.slice(0, pos).includes("\n");
				const recalling = historyIdx !== -1 && textarea.value === promptHistory[historyIdx];
				if ((onFirstLine || recalling) && promptHistory.length > 0) {
					e.preventDefault();
					if (historyIdx === -1) {
						historyDraft = textarea.value;
						historyIdx = promptHistory.length - 1;
					} else if (historyIdx > 0) {
						historyIdx--;
					}
					textarea.value = promptHistory[historyIdx];
					resize();
					const nextPos = textarea.value.includes("\n") ? 0 : textarea.value.length;
					textarea.selectionStart = nextPos;
					textarea.selectionEnd = nextPos;
					return true;
				}
			}
			if (e.key === "ArrowDown" && !e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey && historyIdx !== -1) {
				const endPos = typeof textarea.selectionEnd === "number" ? textarea.selectionEnd : textarea.value.length;
				const onLastLine = !textarea.value.slice(endPos).includes("\n");
				const recalling = textarea.value === promptHistory[historyIdx];
				if (onLastLine || recalling) {
					e.preventDefault();
					if (historyIdx < promptHistory.length - 1) {
						historyIdx++;
						textarea.value = promptHistory[historyIdx];
					} else {
						historyIdx = -1;
						textarea.value = historyDraft;
						historyDraft = "";
					}
					resize();
					textarea.selectionStart = textarea.value.length;
					textarea.selectionEnd = textarea.value.length;
					return true;
				}
			}
			return false;
		},
	});

	const unregSlashHelp = shell.registerShortcutHelp("Composer", "/", "Slash Commands");
	const unregFileHelp = shell.registerShortcutHelp("Composer", "@", "Mention Workspace File");
	const unregHistHelp = shell.registerShortcutHelp("Composer", "↑ / ↓", "Prompt History Recall");

	return () => {
		window.removeEventListener("pig-roam:workspace-changed", onWorkspaceChanged);
		unregExt();
		unregSlashHelp();
		unregFileHelp();
		unregHistHelp();
	};
});
`

// ---------------------------------------------------------------------------
// 9. @pig-roam/transcript-search
// ---------------------------------------------------------------------------

const extraTranscriptSearchServerTS = `import { bool, constant, defineFacet, local, str } from "@pig-roam/app/v1";

export const TranscriptSearchStatus = local("pig-roam.transcript-search.status", {
	version: 1,
	params: {},
	members: {
		enabled: bool(),
		status: str(),
	},
});

export default defineFacet((host) => {
	host.serve(TranscriptSearchStatus, () => ({
		enabled: constant(true),
		status: constant("ready"),
	}));
});
`

const extraTranscriptSearchWebTS = `import { defineFacet, getShell } from "@pig-roam/app/v1/web";

export default defineFacet(() => {
	const shell = getShell();
	const unregHeader = shell.registerTranscriptHeaderExt({
		id: "transcript-search",
		order: 10,
		mountHeader: (rightContainer, bannerContainer, ctx) => {
			let searchOpen = false;
			let currentQuery = "";

			const toggleBtn = document.createElement("button");
			toggleBtn.type = "button";
			toggleBtn.className = "pig-roam-transcript-search-toggle";
			toggleBtn.textContent = "🔍";
			toggleBtn.title = "Search transcript";
			toggleBtn.setAttribute("aria-label", "Search transcript");
			toggleBtn.style.cssText =
				"background:transparent;color:var(--text-muted);border:1px solid var(--border);" +
				"border-radius:7px;padding:3px 8px;font-size:11.5px;font-weight:600;cursor:pointer;";

			const searchBar = document.createElement("div");
			searchBar.className = "pig-roam-transcript-search";
			searchBar.style.cssText =
				"display:none;align-items:center;gap:8px;padding:7px 20px;" +
				"border-bottom:1px solid var(--border);background:var(--bg-elev);flex-shrink:0;";

			const searchInput = document.createElement("input");
			searchInput.type = "search";
			searchInput.placeholder = "Search turns in this transcript...";
			searchInput.style.cssText =
				"flex:1;min-width:0;background:var(--bg);color:var(--text);border:1px solid var(--border);" +
				"border-radius:7px;padding:5px 10px;font-size:12.5px;outline:none;";

			const searchCount = document.createElement("span");
			searchCount.textContent = "";
			searchCount.style.cssText = "font-size:11.5px;color:var(--text-muted);font-weight:600;flex-shrink:0;";

			const closeBtn = document.createElement("button");
			closeBtn.type = "button";
			closeBtn.textContent = "✕";
			closeBtn.title = "Close search";
			closeBtn.style.cssText =
				"background:transparent;color:var(--text-muted);border:1px solid var(--border);" +
				"border-radius:6px;padding:2px 7px;font-size:11px;cursor:pointer;flex-shrink:0;";

			searchBar.append(searchInput, searchCount, closeBtn);
			rightContainer.append(toggleBtn);
			bannerContainer.append(searchBar);

			const setOpen = (force?: boolean) => {
				searchOpen = typeof force === "boolean" ? force : !searchOpen;
				searchBar.style.display = searchOpen ? "flex" : "none";
				toggleBtn.style.background = searchOpen ? "var(--accent-soft)" : "transparent";
				toggleBtn.style.color = searchOpen ? "var(--accent)" : "var(--text-muted)";
				toggleBtn.style.borderColor = searchOpen ? "var(--accent)" : "var(--border)";
				if (searchOpen) {
					searchInput.focus();
					searchInput.select();
				} else if (currentQuery) {
					currentQuery = "";
					searchInput.value = "";
					searchCount.textContent = "";
					ctx.onFilterChange("");
				}
			};

			toggleBtn.onclick = () => setOpen();
			closeBtn.onclick = () => setOpen(false);
			searchInput.oninput = () => {
				currentQuery = searchInput.value.trim();
				ctx.onFilterChange(currentQuery);
			};
			searchInput.onkeydown = (ev: KeyboardEvent) => {
				if (ev.key === "Escape") {
					ev.preventDefault();
					setOpen(false);
				}
			};

			return {
				setActive: (hasActive) => {
					searchBar.style.display = hasActive && searchOpen ? "flex" : "none";
				},
				updateMatchCount: (count, query) => {
					searchCount.textContent = query ? (count + (count === 1 ? " match" : " matches")) : "";
				},
				dispose: () => {
					toggleBtn.remove();
					searchBar.remove();
				},
			};
		},
	});
	return () => {
		unregHeader();
	};
});
`
