// Port of apps/p4/plugins/transcript/web.tsx
// Registers @pig-roam/gui-transcript views, tool card, composer & header extensions, and styles.css.

import { defineFacet } from "@pig-roam/app/v1/web";
import { createComposerDrafts } from "./composer-drafts.ts";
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

	let detail: DetailLevel = 2;
	let currentSpot: StepsSpot | undefined;
	let currentSteps: readonly StepItem[] = [];
	let selectedDetail: DetailLevel = detail;
	let closeInlineSteps: (() => void) | undefined;
	const drafts = createComposerDrafts();
	const ownsRun = createRunOwner();
	const pickers = new Set<DetailPickerHandle>();
	const stepsViews = new Set<StepsViewHandle>();
	const sessionViews = new Set<SessionViewHandle>();

	const setDetail = (next: DetailLevel) => {
		detail = next;
		for (const picker of pickers) picker.setValue(next);
		for (const v of sessionViews) v.setDetail(next);
	};

	const disposers: Array<() => void> = [];
	// A view may open while a run is live, so whose run it is has to be followed from here.
	const followRun = () => void ownsRun(shell.getState?.());
	followRun();
	const unfollow = shell.subscribe?.(followRun);
	if (unfollow) disposers.push(unfollow);

	// Inspector tabs are mutually exclusive in the default shell. Keep the selected
	// run live even while the dedicated Steps tab is serving it without a Session tab.
	let lastMessages: readonly TranscriptChatMessage[] | undefined;
	const refreshSteps = (state: TranscriptShellStateLike) => {
		if (!currentSpot) return;
		const session = state.activeSessionId ?? state.activeDurableId ?? "default";
		if (state.loadingSession || session !== currentSpot.conversation) {
			closeInlineSteps?.();
			currentSpot = undefined;
			currentSteps = [];
			lastMessages = undefined;
		} else {
			if (state.messages === lastMessages || !stepsViews.size) return;
			lastMessages = state.messages;
			const rows = chatMessagesToRows(state.messages ?? [], { detail: selectedDetail });
			const run = currentSpot.run;
			const row = rows.find((r) => r.kind === "activity" ? r.key === run :
				r.kind === "step" && r.call.toolCall === run);
			if (row?.kind === "activity") currentSteps = row.steps;
			else if (row?.kind === "step") {
				currentSteps = [{ kind: "call", id: run, call: { ...row.call, status: row.call.status ?? "done" } }];
			} else {
				closeInlineSteps?.();
				currentSpot = undefined;
				currentSteps = [];
			}
		}
		for (const sv of stepsViews) sv.setRun(currentSpot, currentSteps);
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
					if (!conversationId || state.loadingSession) return;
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
						if (button.dataset.transcriptActivity === currentSpot?.run) button.focus();
					}
					if (pendingMark && pendingMark.conversationId === shell.getState().activeDurableId) {
						markRead(pendingMark.answeredAt);
					}
					pendingMark = undefined;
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
						selectedDetail = detail;
						lastMessages = shell.getState().messages;
						currentSteps = spot.steps ?? [];
						for (const sv of stepsViews) sv.setRun(spot, currentSteps);
						if (stepsViews.size || detail === 4) return;
						inline = createStepsView({ spot, steps: currentSteps });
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
			id: "gui-transcript-steps",
			slot: "inspector",
			title: msg.stepsTitle,
			order: 25,
			render(el) {
				const sv = createStepsView({ spot: currentSpot, steps: currentSteps });
				stepsViews.add(sv);
				refreshSteps(shell.getState());
				el.replaceChildren(sv.el);
				return () => {
					stepsViews.delete(sv);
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
		for (const fn of disposers) fn();
	};
});
