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
import { createCodeSection } from "./code-section.ts";
import { growText, holdFocus, sameData } from "./live.ts";
import { cardOf } from "./own-cards.ts";
import { appendCallParts, createStepEnd, renderScriptDetail, timelineStatus } from "./script-detail.ts";
import {
	createTimelineRoot,
	type TimelineItemHandle,
	type TimelineItemOptions,
	type TimelineRootHandle,
} from "./stand-ins/timeline.ts";
import {
	CODEMODE_TOOL,
	msg,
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
			const body = document.createElement("pre");
			body.className = "pg-tr-step-text";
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
		const card = cardOf(opts.toolCards, call.name);
		const panelContent = document.createElement("div");
		panelContent.className = "pg-tr-step-parts";
		if (call.name === CODEMODE_TOOL || (call.calls && call.calls.length > 0)) {
			const script = typeof call.args === "string" ? call.args : call.args && JSON.stringify(call.args, null, 2);
			if (script) panelContent.appendChild(createCodeSection({ label: msg.script, code: script, of: { language: "javascript" }, onCopy: opts.onCopy }));
			panelContent.appendChild(renderScriptDetail({ call, toolCards: opts.toolCards, onCopy: opts.onCopy }));
		} else appendCallParts(panelContent, call, card, opts.onCopy);
		return {
			status: timelineStatus(call),
			icon: createCallIcon(card, call),
			title: createCallWords(card, call),
			description: card?.describe?.(call)?.description ?? (call.error ? firstLine(call.error) : undefined),
			end: createStepEnd(card, call),
			panelContent,
		};
	};

	// Until the reader opens or closes a step, the pressed one is open, else the newest call still running.
	let chosen = false;
	let atEnd = true;
	root.addEventListener("scroll", () => {
		atEnd = root.scrollHeight - root.scrollTop - root.clientHeight <= 8;
	});
	const follow = (spot: StepsSpot) => {
		const running = shown.findLast(({ step }) => step.kind === "call" && timelineStatus(step.call) === "running");
		if (!chosen && spot.step === undefined) for (const each of shown) each.item.setOpen(each === running);
		if (atEnd && root.scrollHeight > root.clientHeight) root.scrollTop = root.scrollHeight;
	};
	const goTo = (id: string) => {
		const at = shown.find(({ step }) => step.id === id);
		at?.item.setOpen(true);
		at?.item.el.scrollIntoView?.({ block: "start" });
		atEnd = false;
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
		const sameRun = selected?.conversation === spot.conversation && selected.run === spot.run;
		// A live run adds steps at its end or changes them in place; any other change draws the list again.
		const continues = sameRun && shown.length <= steps.length &&
			shown.every(({ step }, i) => step.id === steps[i]!.id && step.kind === steps[i]!.kind);
		const pressed = !sameRun || selected?.step !== spot.step ? spot.step : undefined;
		selected = spot;
		let expanded: Set<string> | undefined;
		let focused: string | undefined;
		if (!continues || !timeline) {
			if (sameRun && timeline) {
				expanded = new Set(timeline.getOpenIds());
				focused = shown.find(({ item }) => item.trigger === document.activeElement)?.step.id;
			}
			if (!sameRun) {
				chosen = false;
				atEnd = true;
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
				item.trigger.addEventListener("click", () => { chosen = true; });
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
		if (pressed !== undefined) goTo(pressed);
		follow(spot);
	};

	render(opts.spot, opts.steps ?? []);

	return {
		el: root,
		setRun(spot, steps) {
			render(spot, steps);
		},
	};
}
