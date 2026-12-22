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
import { growText, holdFocus, sameData } from "./live.ts";
import { renderCallResultBlock, renderScriptDetail } from "./script-detail.ts";
import {
	createTimelineRoot,
	createTimelineSection,
	type TimelineItemHandle,
	type TimelineItemOptions,
	type TimelineRootHandle,
	type TimelineStatus,
} from "./stand-ins/timeline.ts";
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
	let selected: StepsSpot | undefined;
	let timeline: TimelineRootHandle | undefined;
	let shown: Array<{ step: StepItem; item: TimelineItemHandle; text?: Text }> = [];

	const firstLine = (text: string) => truncate(text.trim().split(/\r?\n/)[0] ?? "", 90) || undefined;

	const describe = (step: StepItem, text: Text | undefined): Omit<TimelineItemOptions, "id" | "defaultOpen"> => {
		if (step.kind !== "call") {
			const body = document.createElement(step.kind === "thought" ? "pre" : "div");
			if (step.kind === "thought") body.className = "pg-tr-code";
			if (text) body.appendChild(text);
			const thinking = step.kind === "thought" && Boolean(step.streaming);
			return {
				status: thinking ? "running" : "done",
				icon: step.kind === "thought" ? createThoughtIcon() : createNoteIcon(),
				title: step.kind === "thought" ? createThoughtWords(thinking) : createNoteWords(),
				description: firstLine(step.text),
				panelContent: body,
			};
		}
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
		return {
			status,
			icon: createCallIcon(card, call),
			title: createCallWords(card, call),
			description: desc,
			panelContent,
		};
	};

	const render = (spot: StepsSpot | undefined, steps: readonly StepItem[]) => {
		if (!spot || steps.length === 0) {
			if (!timeline && root.childNodes.length > 0) return;
			selected = undefined;
			timeline = undefined;
			shown = [];
			delete root.dataset.runId;
			const empty = document.createElement("div");
			empty.className = "pg-tr-empty";
			empty.textContent = msg.stepsEmpty;
			root.replaceChildren(empty);
			return;
		}
		const sameRun = selected?.conversation === spot.conversation && selected.run === spot.run && selected.step === spot.step;
		// A live run adds steps at its end or changes them in place; any other change draws the list again.
		const continues = sameRun && shown.length <= steps.length &&
			shown.every(({ step }, i) => step.id === steps[i]!.id && step.kind === steps[i]!.kind);
		selected = spot;
		let expanded: Set<string> | undefined;
		let focused: string | undefined;
		if (!continues || !timeline) {
			if (sameRun && timeline) {
				expanded = new Set(timeline.getOpenIds());
				focused = shown.find(({ item }) => item.trigger === document.activeElement)?.step.id;
			}
			root.dataset.runId = spot.run;
			timeline = createTimelineRoot();
			shown = [];
			root.replaceChildren(timeline.el);
		}
		steps.forEach((step, i) => {
			const old = shown[i];
			if (!old) {
				const text = step.kind === "call" ? undefined : document.createTextNode(step.text);
				const defaultOpen = expanded ? expanded.has(step.id) : step.id === spot.step;
				const item = timeline!.addItem({ ...describe(step, text), id: step.id, defaultOpen });
				if (step.id === focused) item.trigger.focus();
				shown.push({ step, item, text });
				return;
			}
			const was = old.step;
			if (sameData(was, step)) return;
			old.step = step;
			if (step.kind === "call" || was.kind === "call") {
				const refocus = holdFocus(old.item.el);
				old.item.update(describe(step, undefined));
				refocus(old.item.el);
			} else {
				growText(old.text!, step.text);
				const running = (each: StepItem) => each.kind === "thought" && Boolean(each.streaming);
				if (running(was) === running(step) && firstLine(was.text) === firstLine(step.text)) return;
				old.item.update({ ...describe(step, undefined), panelContent: old.item.panel.childNodes[0]! });
			}
		});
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
