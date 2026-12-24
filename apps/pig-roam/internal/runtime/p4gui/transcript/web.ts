// Port of apps/p4/plugins/transcript/web.tsx
// Registers @pig-roam/gui-transcript views, tool card, composer & header extensions, and styles.css.

import { defineFacet } from "@pig-roam/app/v1/web";
import { createComposerDrafts } from "./composer-drafts.ts";
import { useCodeColors } from "./code_colors.ts";
import { createDetailPicker, type DetailPickerHandle } from "./detail-picker.ts";
import { createRunOwner } from "./live.ts";
import { renderScriptDetail } from "./script-detail.ts";
import { createSessionComposer } from "./session-composer.ts";
import { chatMessagesToRows, createSessionView, type SessionViewHandle } from "./session-view.ts";
import { createStepsView, type StepsViewHandle } from "./steps-view.ts";
import {
	CODEMODE_TOOL,
	type DetailLevel,
	msg,
	type StepItem,
	type StepsSpot,
	type TranscriptChatMessage,
	type TranscriptShellStateLike,
} from "./types.ts";

const PKG_NAME = "@pig-roam/gui-transcript";
const DRAFTS_KEY = "pig-roam.drafts";

/** The tab's own store, where the browser gives one. */
function safeSession<T>(use: (store: Storage) => T): T | undefined {
	try {
		return use(window.sessionStorage);
	} catch {
		return undefined;
	}
}

function ensureStylesheet(shell: { pluginAssetUrl(pkg: string, asset: string): string }): void {
	const href = shell.pluginAssetUrl(PKG_NAME, "styles.css");
	if (!href || typeof document === "undefined" || !document.head) return;
	const existing = document.head.querySelectorAll("link");
	for (const el of existing) {
		if (el.getAttribute("rel") === "stylesheet" && el.getAttribute("href") === href) {
			return;
		}
	}
	const link = document.createElement("link");
	link.setAttribute("rel", "stylesheet");
	link.setAttribute("href", href);
	link.dataset.plugin = PKG_NAME;
	document.head.appendChild(link);
}

export default defineFacet((host) => {
	const { shell } = host;
	ensureStylesheet(shell);
	useCodeColors(shell);

	const storedDetail = () => {
		const { detail: level } = (shell.getState?.()?.preferences ?? {}) as { detail?: number };
		return level === 1 || level === 2 || level === 3 || level === 4 ? level : undefined;
	};
	let detail: DetailLevel = storedDetail() ?? 2;
	let seenDetail = storedDetail();
	let currentSpot: StepsSpot | undefined;
	let currentSteps: readonly StepItem[] = [];
	let closeInlineSteps: (() => void) | undefined;
	const drafts = createComposerDrafts();
	const kept = safeSession((store) => {
		const packed = store.getItem(DRAFTS_KEY);
		store.removeItem(DRAFTS_KEY);
		return packed;
	});
	if (kept) drafts.restore(kept);
	// A language chosen loads the page again: what was written and not sent goes with it.
	const keepDrafts = () => { safeSession((store) => store.setItem(DRAFTS_KEY, drafts.pack())); };
	globalThis.window?.addEventListener("pig-roam:reload", keepDrafts);
	const ownsRun = createRunOwner();
	const pickers = new Set<DetailPickerHandle>();
	const stepsViews = new Set<StepsViewHandle>();
	const sessionViews = new Set<SessionViewHandle>();

	const showDetail = (next: DetailLevel) => {
		detail = next;
		for (const picker of pickers) picker.setValue(next);
		for (const v of sessionViews) v.setDetail(next);
		if (currentSpot && stepsViews.size) {
			lastMessages = undefined;
			refreshSteps(shell.getState());
		}
	};

	/** The person's choice, for all of their pages; where it can't be stored, what is stored shows again. */
	const setDetail = (next: DetailLevel) => {
		showDetail(next);
		void Promise.resolve(shell.updatePreferences?.({ detail: next })).catch(() => showDetail(storedDetail() ?? 2));
	};
	const followDetail = () => {
		const stored = storedDetail();
		if (stored === seenDetail) return;
		seenDetail = stored;
		if (stored && stored !== detail) showDetail(stored);
	};

	const disposers: Array<() => void> = [];
	const unfollowDetail = shell.subscribe?.(followDetail);
	if (unfollowDetail) disposers.push(unfollowDetail);
	// A view may open while a run is live, so whose run it is has to be followed from here.
	const followRun = () => void ownsRun(shell.getState?.());
	followRun();
	const unfollow = shell.subscribe?.(followRun);
	if (unfollow) disposers.push(unfollow);

	const STEPS = "gui-transcript-steps";
	const markRun = () => {
		const run = stepsViews.size ? currentSpot?.run : undefined;
		for (const view of sessionViews) view.setShowingRun(run);
	};
	let lastMessages: readonly TranscriptChatMessage[] | undefined;
	const forgetSteps = () => {
		closeInlineSteps?.();
		currentSpot = undefined;
		currentSteps = [];
		lastMessages = undefined;
	};
	/** Finds the open run in the conversation as it is now: whole runs, whatever the chat's detail shows of them. */
	const findSteps = (state: TranscriptShellStateLike) => {
		if (!currentSpot) return;
		const { run } = currentSpot;
		const known = currentSteps.find((step) => step.kind === "call")?.id;
		lastMessages = state.messages;
		const rows = chatMessagesToRows(state.messages ?? [], { detail: detail === 1 ? 1 : 2 });
		// A saved run's thoughts are named anew; its calls keep their names.
		const row = rows.find((r) => r.kind === "activity" && r.steps.some((step) => step.id === run)) ??
			rows.find((r) => r.kind === "activity" && r.steps.some((step) => step.id === known));
		if (row?.kind !== "activity") return forgetSteps();
		currentSteps = row.steps;
		if (!row.steps.some((step) => step.id === run)) currentSpot = { ...currentSpot, run: row.steps[0]!.id };
	};
	const refreshSteps = (state: TranscriptShellStateLike) => {
		if (!currentSpot) return;
		const session = state.activeSessionId ?? state.activeDurableId ?? "default";
		if (state.loadingSession || session !== currentSpot.conversation) forgetSteps();
		else {
			if (state.messages === lastMessages || !stepsViews.size) return;
			findSteps(state);
		}
		for (const sv of stepsViews) sv.setRun(currentSpot, currentSteps);
		markRun();
	};
	disposers.push(shell.subscribe(refreshSteps));

	disposers.push(
		host.registerView({
			id: "gui-transcript-session",
			slot: "inspector",
			title: msg.sessionView,
			order: 74,
			render(el, { state }) {
				const sessionId = state.activeSessionId ?? state.activeDurableId ?? "default";
				let inline: StepsViewHandle | undefined;
				let pendingMark: { conversationId: string; answeredAt: number } | undefined;
				const markRead = (answeredAt: number) => {
					const state = shell.getState();
					const conversationId = state.activeDurableId;
					if (!conversationId || state.loadingSession || state.isOwner === false) return;
					if (inline) {
						pendingMark = { conversationId, answeredAt };
						return;
					}
					void shell.apiFetch("/api/coding/read-at", {
						method: "POST",
						body: JSON.stringify({ conversationId, answeredAt }),
					}).catch((err) => {
						console.warn?.("[gui-transcript] failed to update read-at marker:", err);
					});
				};
				const closeSteps = () => {
					if (!inline) return;
					stepsViews.delete(inline);
					inline = undefined;
					closeInlineSteps = undefined;
					el.replaceChildren(view.el);
					view.restoreScroll();
					for (const button of view.listEl.querySelectorAll<HTMLElement>("[data-transcript-activity]")) {
						if (button.getAttribute("aria-expanded") === "true") button.focus();
					}
					if (pendingMark && pendingMark.conversationId === shell.getState().activeDurableId) {
						markRead(pendingMark.answeredAt);
					}
					pendingMark = undefined;
					markRun();
				};
				const view = createSessionView({
					session: sessionId,
					conversation: sessionId,
					detail,
					busy: Boolean(state.streaming),
					canSend: state.canSend !== false,
					modelLabel: state.activeModel || msg.pickModel,
					shell,
					drafts,
					ownsRun,
					onOpenSteps: (spot) => {
						currentSpot = spot;
						currentSteps = spot.steps ?? [];
						findSteps(shell.getState());
						// The workspace shows the steps beside the chat; where nothing does, they take its place.
						if (!stepsViews.size && typeof window !== "undefined") {
							window.dispatchEvent?.(new CustomEvent("pig-roam:panel", { detail: { viewId: STEPS } }));
						}
						for (const sv of stepsViews) sv.setRun(currentSpot, currentSteps);
						markRun();
						if (stepsViews.size) return;
						inline = createStepsView({ spot: currentSpot, steps: currentSteps });
						stepsViews.add(inline);
						closeInlineSteps = closeSteps;
						const back = document.createElement("button");
						back.type = "button";
						back.className = "pg-tr-btn";
						back.dataset.transcriptStepsBack = "";
						back.textContent = msg.sessionView;
						back.addEventListener("click", closeSteps);
						const escape = (ev: KeyboardEvent) => {
							if (ev.key === "Escape") {
								ev.preventDefault();
								closeSteps();
							}
						};
						back.addEventListener("keydown", escape);
						inline.el.addEventListener("keydown", escape);
						el.replaceChildren(back, inline.el);
						back.focus();
					},
					onShown: markRead,
					loadMarkerText: async (target) => {
						const liveId = shell.getState().activeDurableId;
						if (!liveId || liveId === "default" || typeof shell.apiFetch !== "function") return undefined;
						const res = await shell.apiFetch<{ entries?: Array<{ id: string; kind: string; text: string }> }>(
							`/api/durable/conversations/${encodeURIComponent(liveId)}/entries`,
						);
						const entries = res?.entries ?? [];
						for (let i = entries.length - 1; i >= 0; i--) {
							const entry = entries[i]!;
							if (entry.kind !== target.kind) continue;
							if (target.entryId === undefined || String(target.entryId) === entry.id) return entry.text;
						}
						return undefined;
					},
				});
				sessionViews.add(view);
				markRun();
				el.replaceChildren(view.el);
				return () => {
					if (inline) {
						stepsViews.delete(inline);
						closeInlineSteps = undefined;
					}
					sessionViews.delete(view);
					view.dispose();
				};
			},
		}),
	);

	disposers.push(
		host.registerView({
			id: "gui-transcript-composer",
			slot: "inspector",
			title: msg.message,
			order: 75,
			render(el, { state }) {
				const comp = createSessionComposer({
					where: state.activeSessionId ?? state.activeDurableId ?? "session",
					streaming: Boolean(state.streaming),
					modelLabel: state.activeModel || msg.pickModel,
					shell,
					drafts,
					ownsRun,
				});
				el.replaceChildren(comp.el);
				return () => {
					comp.dispose();
				};
			},
		}),
	);

	disposers.push(
		host.registerView({
			id: STEPS,
			slot: "inspector",
			title: msg.stepsTitle,
			order: 25,
			render(el) {
				const sv = createStepsView();
				stepsViews.add(sv);
				el.replaceChildren(sv.el);
				refreshSteps(shell.getState());
				// On the page first: a view opens where its run is scrolled to.
				sv.setRun(currentSpot, currentSteps);
				markRun();
				return () => {
					stepsViews.delete(sv);
					markRun();
				};
			},
		}),
	);

	disposers.push(
		host.registerView({
			id: "gui-transcript-detail-picker",
			slot: "inspector",
			title: msg.detail,
			order: 76,
			render(el) {
				const picker = createDetailPicker({
					value: detail,
					onChange: (next) => setDetail(next),
				});
				pickers.add(picker);
				el.replaceChildren(picker.el);
				return () => { pickers.delete(picker); };
			},
		}),
	);

	disposers.push(
		host.registerToolCard({
			id: "gui-transcript-codemode",
			match: (name) => name === CODEMODE_TOOL,
			order: 20,
			render(el, tool) {
				const detailEl = renderScriptDetail({
					call: {
						toolCall: tool.id,
						name: tool.name,
						args: tool.args,
						output: tool.status === "ok" ? tool.result : undefined,
						error: tool.status === "err" ? tool.result : undefined,
						status: tool.status === "running" ? "running" : tool.status === "err" ? "error" : "done",
					},
				});
				el.replaceChildren(detailEl);
			},
		}),
	);

	disposers.push(
		host.registerTranscriptHeaderExt({
			id: "gui-transcript-detail-ext",
			order: 30,
			mountHeader(rightContainer) {
				const picker = createDetailPicker({
					value: detail,
					onChange: (next) => setDetail(next),
				});
				pickers.add(picker);
				rightContainer.appendChild(picker.el);
				return {
					dispose: () => {
						pickers.delete(picker);
						picker.el.remove();
					},
				};
			},
		}),
	);

	disposers.push(
		host.registerComposerExt({
			id: "gui-transcript-quick-ext",
			order: 40,
			onKeyDown(ev) {
				// On a Mac, Option+D types another character, so the key's place counts too.
				if (ev.altKey && (ev.key === "d" || ev.code === "KeyD")) {
					setDetail(((detail % 4) + 1) as DetailLevel);
					return true;
				}
				return false;
			},
		}),
	);

	disposers.push(
		host.registerPaletteAction({
			id: "gui-transcript-cycle-detail",
			label: "Cycle transcript detail level",
			category: "Transcript",
			shortcut: "Alt+D",
			keywords: "detail thinking steps answers",
			run: () => setDetail(((detail % 4) + 1) as DetailLevel),
		}),
	);

	disposers.push(
		host.registerShortcutHelp("Transcript", "Alt+D", "Cycle transcript detail level (1–4)"),
	);

	return () => {
		globalThis.window?.removeEventListener("pig-roam:reload", keepDrafts);
		for (const fn of disposers) fn();
	};
});
