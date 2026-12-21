// Port of apps/p4/plugins/transcript/steps-view.tsx
// Side-pane view displaying a run's thoughts, notes, and tool calls on the accessible Timeline accordion.

import {
	createCallIcon,
	createCallWords,
	createNoteIcon,
	createNoteWords,
	createThoughtIcon,
	createThoughtWords,
} from "./call-words.ts";
import { renderCallResultBlock, renderScriptDetail } from "./script-detail.ts";
import { createTimelineRoot, createTimelineSection, type TimelineStatus } from "./stand-ins/timeline.ts";
import {
	CODEMODE_TOOL,
	copyText,
	msg,
	shortArgument,
	type StepItem,
	type StepsSpot,
	type ToolCardSpec,
	truncate,
} from "./types.ts";

export interface StepsViewOptions {
	readonly spot?: StepsSpot;
	readonly steps?: readonly StepItem[];
	readonly toolCards?: ReadonlyMap<string, ToolCardSpec>;
	readonly onCopy?: (text: string) => void;
}

export interface StepsViewHandle {
	readonly el: HTMLElement;
	readonly setRun: (spot: StepsSpot | undefined, steps: readonly StepItem[]) => void;
}

export function createStepsView(opts: StepsViewOptions = {}): StepsViewHandle {
	const root = document.createElement("div");
	root.className = "pg-tr-steps-view";
	root.dataset.transcriptSteps = "";

	const render = (spot: StepsSpot | undefined, steps: readonly StepItem[]) => {
		if (!spot || steps.length === 0) {
			const empty = document.createElement("div");
			empty.className = "pg-tr-empty";
			empty.textContent = msg.stepsEmpty;
			root.replaceChildren(empty);
			return;
		}
		root.dataset.runId = spot.run;
		const timeline = createTimelineRoot();

		for (const step of steps) {
			const defaultOpen = spot.step ? step.id === spot.step : false;
			if (step.kind === "thought") {
				const firstLine = truncate(step.text.trim().split(/\r?\n/)[0] ?? "", 90);
				const body = document.createElement("pre");
				body.className = "pg-tr-code";
				body.textContent = step.text;
				timeline.addItem({
					id: step.id,
					status: step.streaming ? "running" : "done",
					icon: createThoughtIcon(),
					title: createThoughtWords(Boolean(step.streaming)),
					description: firstLine || undefined,
					defaultOpen,
					panelContent: body,
				});
			} else if (step.kind === "note") {
				const firstLine = truncate(step.text.trim().split(/\r?\n/)[0] ?? "", 90);
				const body = document.createElement("div");
				body.textContent = step.text;
				timeline.addItem({
					id: step.id,
					status: "done",
					icon: createNoteIcon(),
					title: createNoteWords(),
					description: firstLine || undefined,
					defaultOpen,
					panelContent: body,
				});
			} else {
				const call = step.call;
				const card = opts.toolCards?.get(call.name);
				const status: TimelineStatus =
					call.status === "error" || call.status === "interrupted"
						? "failed"
						: call.status === "running" || call.status === "pending"
							? "running"
							: "done";
				const described = card?.describe?.(call);
				const desc =
					described?.description ??
					(call.error ? truncate(call.error.split(/\r?\n/)[0] ?? call.error, 90) : shortArgument(call));

				const panelContent = document.createElement("div");
				const argsStr =
					typeof call.args === "string"
						? call.args
						: call.args !== undefined
							? JSON.stringify(call.args, null, 2)
							: "";
				if (argsStr) {
					panelContent.appendChild(
						createTimelineSection(
							call.name === CODEMODE_TOOL ? msg.script : msg.input,
							createCodeBlockWithCopy(argsStr, opts.onCopy),
						),
					);
				}

				const outContainer = document.createElement("div");
				if (call.name === CODEMODE_TOOL || (call.calls && call.calls.length > 0)) {
					outContainer.appendChild(
						renderScriptDetail({ call, toolCards: opts.toolCards, onCopy: opts.onCopy }),
					);
				} else if (card?.renderDetail) {
					card.renderDetail(outContainer, call);
				} else {
					outContainer.appendChild(renderCallResultBlock(call, opts.onCopy));
				}
				panelContent.appendChild(
					createTimelineSection(call.error ? msg.error : msg.output, outContainer),
				);

				timeline.addItem({
					id: step.id,
					status,
					icon: createCallIcon(card, call),
					title: createCallWords(card, call),
					description: desc,
					defaultOpen,
					panelContent,
				});
			}
		}

		root.replaceChildren(timeline.el);
	};

	render(opts.spot, opts.steps ?? []);

	return {
		el: root,
		setRun(spot, steps) {
			render(spot, steps);
		},
	};
}

function createCodeBlockWithCopy(code: string, onCopy?: (text: string) => void): HTMLElement {
	const wrap = document.createElement("div");
	wrap.className = "pg-tr-md-codeblock";
	const head = document.createElement("div");
	head.className = "pg-tr-md-codehead";
	const spacer = document.createElement("span");
	spacer.textContent = "json";
	const btn = document.createElement("button");
	btn.type = "button";
	btn.className = "pg-tr-btn";
	btn.textContent = msg.copy;
	btn.addEventListener("click", () => {
		copyText(code, onCopy);
		btn.textContent = msg.copied;
	});
	head.append(spacer, btn);
	const pre = document.createElement("pre");
	pre.className = "pg-tr-code";
	pre.textContent = code;
	wrap.append(head, pre);
	return wrap;
}
