// Port of apps/p4/plugins/transcript/web.tsx
// Registers @pig-roam/gui-transcript views, tool card, composer & header extensions, and styles.css.

import { defineFacet } from "@pig-roam/app/v1/web";
import { createDetailPicker } from "./detail-picker.ts";
import { renderScriptDetail } from "./script-detail.ts";
import { createSessionComposer } from "./session-composer.ts";
import { createSessionView } from "./session-view.ts";
import { createStepsView } from "./steps-view.ts";
import { CODEMODE_TOOL, type DetailLevel, msg, type StepItem, type StepsSpot } from "./types.ts";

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
	let currentSteps: StepItem[] = [];
	const stepsViews = new Set<ReturnType<typeof createStepsView>>();
	const sessionViews = new Set<ReturnType<typeof createSessionView>>();

	const setDetail = (next: DetailLevel) => {
		detail = next;
		for (const v of sessionViews) v.setDetail(next);
	};

	const openSteps = (spot: StepsSpot) => {
		currentSpot = spot;
		for (const sv of stepsViews) sv.setRun(currentSpot, currentSteps);
	};

	const disposers: Array<() => void> = [];

	disposers.push(
		host.registerView({
			id: "gui-transcript-session",
			slot: "inspector",
			title: msg.sessionView,
			order: 74,
			render(el, { state }) {
				const sessionId = state.activeSessionId ?? state.activeDurableId ?? "default";
				const view = createSessionView({
					session: sessionId,
					conversation: sessionId,
					detail,
					busy: Boolean(state.streaming),
					canSend: state.canSend !== false,
					modelLabel: state.activeModel || msg.pickModel,
					shell,
					onOpenSteps: openSteps,
				});
				sessionViews.add(view);
				el.replaceChildren(view.el);
				return () => {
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
				el.replaceChildren(picker.el);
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
				rightContainer.appendChild(picker.el);
				return {
					dispose: () => picker.el.remove(),
				};
			},
		}),
	);

	disposers.push(
		host.registerComposerExt({
			id: "gui-transcript-quick-ext",
			order: 40,
			onKeyDown(ev) {
				if (ev.altKey && ev.key === "d") {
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
