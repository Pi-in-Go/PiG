import { beforeEach, describe, expect, mock, test } from "bun:test";
mock.module("@pig-roam/app/v1/web", () => ({
	defineFacet: (setup) => ({ setup }),
}));
import { createAnswerMarkdown } from "./answer-markdown.ts";
import { createAttachDropZone } from "./attach-drop.ts";
import { createAttacherRegistry } from "./attachers.ts";
import { createComposerButtons } from "./composer-buttons.ts";
import { createDetailPicker } from "./detail-picker.ts";
import { contextSemanticClass, createConversationFigures, sumUsageLedger } from "./figures.ts";
import { createMarkerSheet } from "./marker-sheet.ts";
import { renderMarkerRow } from "./rows/marker-row.ts";
import { renderNestedRow } from "./rows/nested-row.ts";
import { renderResultsRow } from "./rows/results-row.ts";
import { renderRow } from "./rows/row-view.ts";
import { renderStepRow } from "./rows/step-row.ts";
import { renderThoughtRow } from "./rows/thought-row.ts";
import { renderScriptDetail } from "./script-detail.ts";
import { createSendMenu } from "./send-menu.ts";
import { createSessionComposer } from "./session-composer.ts";
import { createSessionView, chatMessagesToRows, formatSessionRoute, parseSessionRoute } from "./session-view.ts";
import { createTimelineRoot } from "./stand-ins/timeline.ts";
import { createStepsView } from "./steps-view.ts";
import { ATTACH_MAX, formatCostFigure, safeUrl } from "./types.ts";
import { installDOM } from "./test_support.mjs";
import { createUploadNotices } from "./upload-notices.ts";
import { createRevealsTracker, mountWrittenIn } from "./written-in.ts";

beforeEach(() => {
	installDOM();
});

describe("answer-markdown & answer-chips", () => {
	test("renders markdown blocks, safe links, code copy, and interactive mention chips", () => {
		const opened = [];
		const copied = [];
		let pathSub = null;
		let resolvedPath = undefined;
		const mentions = {
			where: "session-1",
			labels: new Map([
				["alice", { id: "u1", label: "alice", type: "person", subject: "person:alice" }],
			]),
			paths: {
				follow(p, changed) {
					pathSub = changed;
					return () => {
						pathSub = null;
					};
				},
				found() {
					return resolvedPath;
				},
			},
			onOpenMention(target) {
				opened.push(target);
			},
		};

		const md = createAnswerMarkdown({
			text: "# Heading\n\nHi @alice check src/app.ts and [bad](javascript:alert(1))\n\n```ts\nconst x = 1;\n```",
			writing: true,
			mentions,
			onCopy: (t) => copied.push(t),
		});

		const chip = md.el.querySelector("[data-mention-subject]");
		expect(chip).not.toBeNull();
		expect(chip.textContent).toBe("@alice");
		chip.click();
		expect(opened.length).toBe(1);
		expect(opened[0].subject).toBe("person:alice");

		// Unsafe javascript: URL must not render as an anchor
		expect(md.el.querySelector("a")).toBeNull();

		// Code copy button copies exact code
		const copyBtn = md.el.querySelector("[data-copy-code]");
		expect(copyBtn).not.toBeNull();
		copyBtn.click();
		expect(copied).toEqual(["const x = 1;"]);
		expect(copyBtn.getAttribute("aria-label")).toBe("Copied");

		// Path chip upgrades live when resolved
		resolvedPath = { id: "f1", label: "app.ts", type: "file", subject: "file:src/app.ts" };
		pathSub?.();
		const upgraded = md.el.querySelector('[data-mention-subject="file:src/app.ts"]');
		expect(upgraded).not.toBeNull();

		// Streaming last block attribute
		expect(md.el.dataset.writing).toBe("true");
		expect(md.el.querySelector("[data-streaming-block]")).not.toBeNull();
		md.update("Done.", false);
		expect(md.el.dataset.writing).toBe("false");
		md.dispose();
	});
});

describe("transcript rows", () => {
	test("thought row expands/collapses and reports shown timestamp", () => {
		const shown = [];
		const el = renderThoughtRow({
			entry: { id: "e1", role: "assistant", text: "", thinking: "Checking files first" },
			open: false,
			answeredAt: 1234,
			onShown: (ts) => shown.push(ts),
		});
		expect(shown).toEqual([1234]);
		const trigger = el.querySelector("[data-transcript-thought-row]");
		const panel = el.querySelector(".pg-tr-thought-panel");
		expect(trigger.getAttribute("aria-expanded")).toBe("false");
		expect(panel.hidden).toBe(true);
		trigger.click();
		expect(trigger.getAttribute("aria-expanded")).toBe("true");
		expect(panel.hidden).toBe(false);
		expect(panel.textContent).toBe("Checking files first");
	});

	test("step row displays its failure and opens beside the chat, or under itself where nothing can", () => {
		const opened = [];
		const call = {
			toolCall: "tc-1", name: "bash", kind: "call", args: { command: "go test ./..." }, error: "exit status 1", status: "error",
		};
		const ctx = { session: "s1", conversation: "c1", detail: 2, busy: false };
		const el = renderStepRow(call, { ...ctx, onOpenSteps: (spot) => opened.push(spot) });
		const btn = el.querySelector("[data-transcript-step-row]");
		expect(btn.dataset.status).toBe("error");
		expect(btn.textContent).toContain("Failed");
		btn.click();
		expect(opened[0]).toMatchObject({ conversation: "c1", run: "tc-1", step: "tc-1" });
		expect(opened[0].steps[0].call.error).toBe("exit status 1");
		expect(el.querySelector("[data-step-detail]")).toBeNull();
		const alone = renderStepRow(call, ctx);
		alone.querySelector("[data-transcript-step-row]").click();
		expect(alone.querySelector("[data-transcript-step-row]").getAttribute("aria-expanded")).toBe("true");
		expect(alone.querySelector("[data-step-detail]").textContent).toContain("exit status 1");
	});

	test("marker, nested, results, and generic row-view render expected states", () => {
		const markerActive = renderMarkerRow("compacted", true);
		expect(markerActive.textContent).toContain("Compacting context");
		expect(markerActive.dataset.active).toBe("true");

		const markerStopped = renderMarkerRow("stopped", false);
		expect(markerStopped.dataset.placement).toBe("start");
		expect(markerStopped.textContent).toContain("Stopped");

		const markerCompaction = renderMarkerRow("compaction", true);
		expect(markerCompaction.dataset.transcriptMarker).toBe("compaction");
		expect(markerCompaction.getAttribute("role")).toBe("status");
		expect(markerCompaction.textContent).toContain("Compacting context");

		const markerCompactionDone = renderMarkerRow("compaction", false);
		expect(markerCompactionDone.textContent).toContain("Context compacted");

		const markerHandoff = renderMarkerRow("handoff", false);
		expect(markerHandoff.dataset.placement).toBe("center");
		expect(markerHandoff.textContent).toContain("Context handed off");

		const markerBranch = renderMarkerRow("branch", false, { detail: "from msg-4" });
		expect(markerBranch.dataset.placement).toBe("center");
		expect(markerBranch.textContent).toContain("Branched conversation");
		expect(markerBranch.querySelector("[data-marker-detail]").textContent).toBe("from msg-4");

		const markerRetry = renderMarkerRow("retry", true, { attempt: 2, maxAttempts: 3, detail: "429" });
		expect(markerRetry.dataset.placement).toBe("start");
		expect(markerRetry.dataset.semantic).toBe("warning");
		expect(markerRetry.getAttribute("role")).toBe("status");
		expect(markerRetry.textContent).toContain("Retrying (attempt 2/3)");
		expect(markerRetry.querySelector("[data-marker-detail]").textContent).toBe("429");

		const markerError = renderMarkerRow("error", false, { detail: "timeout" });
		expect(markerError.dataset.placement).toBe("start");
		expect(markerError.dataset.semantic).toBe("negative");
		expect(markerError.getAttribute("role")).toBe("alert");
		expect(markerError.textContent).toContain("Error");
		expect(markerError.querySelector("[data-marker-detail]").textContent).toBe("timeout");

		const markerCustom = renderMarkerRow("custom", false, { label: "Checkpoint saved", detail: "v2" });
		expect(markerCustom.dataset.placement).toBe("center");
		expect(markerCustom.textContent).toContain("Checkpoint saved");
		expect(markerCustom.querySelector("[data-marker-detail]").textContent).toBe("v2");

		const markerViaRow = renderRow(
			{ kind: "marker", key: "mk-retry", marks: "retry", active: true, attempt: 1, maxAttempts: 4, detail: "rate limit" },
			{ session: "s1", conversation: "c1", detail: 2, busy: true },
		);
		expect(markerViaRow.dataset.transcriptMarker).toBe("retry");
		expect(markerViaRow.textContent).toContain("Retrying (attempt 1/4)");

		const nested = renderNestedRow(
			{
				toolCall: "sc-1",
				name: "codemode",
				kind: "call",
				calls: [{ toolCall: "n1", name: "read", args: { path: "README.md" }, status: "done" }],
			},
			"n1",
		);
		expect(nested.dataset.transcriptShown).toBe("read");
		expect(nested.textContent).toContain("README.md");

		const results = renderResultsRow({
			calls: [{ toolCall: "r1", name: "write", kind: "call", output: "Wrote 42 bytes", status: "done" }],
			inline: true,
		});
		expect(results.dataset.placed).toBe("inline");
		expect(results.textContent).toContain("Wrote 42 bytes");

		const failedRow = renderRow(
			{ kind: "failed", key: "f1", entry: { id: "e9", role: "assistant", text: "", error: "boom" } },
			{ session: "s1", conversation: "c1", detail: 2, busy: false },
		);
		expect(failedRow.getAttribute("role")).toBe("alert");
		expect(failedRow.textContent).toContain("boom");
	});

	test("script-detail summarizes nested calls and failures", () => {
		const el = renderScriptDetail({
			call: {
				toolCall: "sc-9",
				name: "codemode",
				status: "error",
				output: "partial result",
				calls: [
					{ toolCall: "n1", name: "read", args: { path: "a.ts" }, status: "done" },
					{ toolCall: "n2", name: "bash", args: { command: "false" }, status: "error" },
				],
			},
		});
		expect(el.querySelector("[data-transcript-script-calls]").textContent).toBe("2 calls, 1 failed");
		expect(el.querySelectorAll("[data-transcript-nested]").length).toBe(2);
	});
});

describe("timeline & steps-view", () => {
	test("timeline keeps expanded steps and keyboard focus when a live call settles", () => {
		const spot = { conversation: "conv", run: "run", step: "tool id" };
		const steps = [
			{ kind: "note", id: "first", text: "Preparing" },
			{ kind: "call", id: "tool id", call: { name: "read", toolCall: "tool id", status: "running" } },
		];
		const view = createStepsView({ spot, steps });
		const second = createStepsView({ spot, steps });
		const triggers = view.el.querySelectorAll(".pg-tr-tl-trigger");
		expect(triggers[1].getAttribute("aria-controls")).not.toBe(
			second.el.querySelectorAll(".pg-tr-tl-trigger")[1].getAttribute("aria-controls"),
		);
		triggers[0].click();
		const end = new Event("keydown", { cancelable: true });
		end.key = "End";
		triggers[0].dispatchEvent(end);
		expect(document.activeElement).toBe(triggers[1]);
		view.setRun(spot, [steps[0], { ...steps[1], call: { ...steps[1].call, status: "done", output: "Complete" } }]);
		const updated = view.el.querySelectorAll(".pg-tr-tl-trigger");
		expect(document.activeElement).toBe(updated[1]);
		expect(updated[0].getAttribute("aria-expanded")).toBe("true");
		expect(view.el.querySelectorAll(".pg-tr-tl-panel")[1].textContent).toContain("Complete");
		view.setRun({ ...spot, conversation: "other" }, steps);
		expect(view.el.querySelector(".pg-tr-tl-trigger").getAttribute("aria-expanded")).toBe("false");
	});

	test("steps-view renders empty state and switches to multi-open accordion timeline", () => {
		const sv = createStepsView();
		expect(sv.el.textContent).toContain("Press a run");

		sv.setRun(
			{ conversation: "c1", run: "r1", step: "s2" },
			[
				{ kind: "thought", id: "s1", text: "Plan step" },
				{
					kind: "call",
					id: "s2",
					call: { toolCall: "s2", name: "bash", args: { command: "ls" }, output: "ok", status: "done" },
				},
			],
		);
		const items = sv.el.querySelectorAll("[data-timeline-item]");
		expect(items.length).toBe(2);
		const triggers = sv.el.querySelectorAll(".pg-tr-tl-trigger");
		expect(triggers[0].getAttribute("aria-expanded")).toBe("false");
		expect(triggers[1].getAttribute("aria-expanded")).toBe("true");
		triggers[0].click();
		expect(triggers[0].getAttribute("aria-expanded")).toBe("true");
		expect(triggers[1].getAttribute("aria-expanded")).toBe("true");

		const tl = createTimelineRoot();
		const item = tl.addItem({
			id: "t1",
			status: "running",
			icon: document.createTextNode("*"),
			title: document.createTextNode("Running"),
			panelContent: document.createTextNode("details"),
		});
		expect(item.isOpen()).toBe(false);
		item.trigger.click();
		expect(item.isOpen()).toBe(true);
		expect(tl.getOpenIds()).toEqual(["t1"]);
	});
});

describe("detail-picker & figures", () => {
	test("detail-picker switches level and rolls back on rejected save", async () => {
		let shouldFail = false;
		const seen = [];
		const picker = createDetailPicker({
			value: 2,
			async onChange(next) {
				if (shouldFail) throw new Error("network down");
				seen.push(next);
			},
		});
		const trigger = picker.el.querySelector("[data-preference-choice]");
		trigger.click();
		const opt4 = picker.el.querySelector('[data-preference-option="4"]');
		opt4.click();
		await Promise.resolve();
		await Promise.resolve();
		expect(picker.getValue()).toBe(4);
		expect(seen).toEqual([4]);

		shouldFail = true;
		trigger.click();
		const opt1 = picker.el.querySelector('[data-preference-option="1"]');
		opt1.click();
		await Promise.resolve();
		await Promise.resolve();
		expect(picker.getValue()).toBe(4);
		expect(picker.el.querySelector(".pg-tr-error-line").textContent).toContain("network down");
	});

	test("figures computes context/cache/cost and toggles detail popovers", () => {
		const spent = sumUsageLedger({
			models: {
				primary: {
					input: 2000,
					output: 500,
					cacheRead: 8000,
					cacheWrite: 0,
					cost: { input: 0.1, output: 0.2, cacheRead: 0.05, cacheWrite: 0, total: 0.35 },
				},
			},
			tools: {},
		});
		const figs = createConversationFigures({
			context: 10000,
			contextWindow: 128000,
			last: spent,
			spent,
		});
		expect(figs.el.textContent).toContain("10K/128K");
		expect(figs.el.textContent).toContain("CH 80%");
		expect(figs.el.textContent).toContain("$0.35");

		const ctxBtn = figs.el.querySelector('[data-figure="context"]');
		const ctxPop = figs.el.querySelector('[data-figure-detail="context"]');
		expect(ctxPop.hidden).toBe(true);
		ctxBtn.click();
		expect(ctxPop.hidden).toBe(false);
		expect(ctxPop.querySelector("[data-figure-headline]").textContent).toBe("8% used");
		ctxBtn.click();
		expect(ctxPop.hidden).toBe(true);
	});
});

describe("composer, send-menu, attachments, upload-notices, attach-drop", () => {
	test("send-menu switches between steer and followUp modes", () => {
		const sent = [];
		const menu = createSendMenu({
			disabled: false,
			onSendAs: (m) => sent.push(m),
		});
		menu.el.querySelector("[data-composer-send-menu-toggle]").click();
		const queueItem = menu.el.querySelector('[data-composer-send-as="followUp"]');
		queueItem.click();
		expect(menu.getMode()).toBe("followUp");
		expect(sent).toEqual(["followUp"]);
		menu.sendBtn.click();
		expect(sent).toEqual(["followUp", "followUp"]);
	});

	test("attach-drop toggles scrim on file drag and hands files on drop", () => {
		const dropped = [];
		const zone = createAttachDropZone({
			content: document.createElement("div"),
			getAttach: () => (files) => dropped.push(...files),
		});
		const scrim = zone.el.querySelector("[data-attach-drop-scrim]");
		const dragEv = new Event("dragover", { cancelable: true });
		dragEv.dataTransfer = { types: ["Files"], dropEffect: "none" };
		zone.el.dispatchEvent(dragEv);
		expect(dragEv.defaultPrevented).toBe(true);
		expect(scrim.dataset.shown).toBe("true");

		const fakeFile = { name: "note.txt", size: 12, type: "text/plain" };
		const dropEv = new Event("drop", { cancelable: true });
		dropEv.dataTransfer = { types: ["Files"], files: [fakeFile] };
		zone.el.dispatchEvent(dropEv);
		expect(scrim.dataset.shown).toBeUndefined();
		expect(dropped).toEqual([fakeFile]);
	});

	test("upload-notices handles retry and dismiss callbacks", () => {
		let retried = 0;
		let dismissedFailed = 0;
		let dismissedLeft = 0;
		const notices = createUploadNotices({
			initial: {
				leftOut: ["huge.zip"],
				failed: [{ name: "crash.log", why: "connection lost" }],
			},
			onRetry: () => retried++,
			onDismissFailed: () => dismissedFailed++,
			onDismissLeftOut: () => dismissedLeft++,
		});
		expect(notices.el.textContent).toContain("huge.zip");
		expect(notices.el.textContent).toContain("crash.log didn't upload");
		notices.el.querySelector("[data-upload-retry]").click();
		notices.el.querySelector("[data-upload-dismiss-failed]").click();
		notices.el.querySelector("[data-upload-dismiss-left-out]").click();
		expect(retried).toBe(1);
		expect(dismissedFailed).toBe(1);
		expect(dismissedLeft).toBe(1);
	});

	test("attachers registry returns first registered active handler", () => {
		const reg = createAttacherRegistry();
		const h1 = { attach: () => {} };
		const h2 = { attach: () => {} };
		const off1 = reg.register("a", h1);
		reg.register("b", h2);
		expect(reg.current()).toBe(h1);
		off1();
		expect(reg.current()).toBe(h2);
	});

	test("composer-buttons collapses extra buttons into More menu on narrow viewports", () => {
		const makeBtn = (part) => ({
			part,
			slot: "controls",
			label: part,
			render(el) {
				const b = document.createElement("button");
				b.textContent = part;
				el.appendChild(b);
			},
		});
		const bar = createComposerButtons({
			slot: "controls",
			narrow: true,
			where: "s1",
			buttons: [makeBtn("one"), makeBtn("two"), makeBtn("three")],
			insert: () => {},
			focus: () => {},
		});
		expect(bar.querySelectorAll("[data-composer-part]").length).toBe(2);
		const moreBtn = bar.querySelector("[data-composer-more]");
		const popup = bar.querySelector("[data-composer-more-popup]");
		expect(moreBtn).not.toBeNull();
		expect(popup.hidden).toBe(true);
		moreBtn.click();
		expect(popup.hidden).toBe(false);
		expect(popup.textContent).toContain("three");
	});

	test("a rejected send returns the complete draft to its conversation without clobbering newer input", async () => {
		let emit;
		let rejectSend;
		let state = { activeSessionId: "one", canSend: true };
		const comp = createSessionComposer({
			shell: {
				getState: () => state,
				subscribe: (fn) => { emit = (patch) => fn(state = { ...state, ...patch }); return () => {}; },
				sendPrompt: () => new Promise((_, reject) => { rejectSend = reject; }),
			},
			onUpload: async (file) => ({ ...file, id: "upload", status: "ready" }),
		});
		const send = comp.el.querySelector("[data-composer-send]");
		comp.textarea.value = "first";
		comp.setQuote({ text: "quoted" });
		await comp.attachFiles([{ name: "one.txt", size: 1 }]);
		send.click();
		comp.textarea.value = "newer";
		emit({ activeSessionId: "two" });
		expect(comp.getValue()).toBe("");
		expect(comp.getAttachments()).toEqual([]);
		comp.textarea.value = "second";
		rejectSend(new Error("offline"));
		await Promise.resolve();
		expect(comp.getValue()).toBe("second");
		expect(comp.el.querySelector("[data-composer-quote]").hidden).toBe(true);
		emit({ activeSessionId: "one", canSend: false });
		expect(comp.getValue()).toBe("first\nnewer");
		expect(comp.getAttachments()[0].id).toBe("upload");
		expect(comp.el.querySelector("[data-composer-quote]").textContent).toContain("quoted");
		expect(send.disabled).toBe(true);
		emit({ canSend: true, loadingSession: true });
		expect(send.disabled).toBe(true);
		emit({ loadingSession: false });
		expect(send.disabled).toBe(false);
		comp.dispose();
	});

	test("retry replaces failed chips; a pending upload, startup, or text-only steer cannot discard files", async () => {
		let fail = true;
		let finish;
		const state = { streaming: true, activeRunId: null };
		const sent = [];
		const comp = createSessionComposer({
			shell: {
				getState: () => state,
				sendPrompt: async (text, opts) => sent.push({ text, opts }),
				steerRun: async () => sent.push("steered"),
			},
			onUpload: (file) => {
				if (fail) throw new Error("offline");
				return new Promise((resolve) => { finish = () => resolve({ ...file, id: "file1", status: "ready" }); });
			},
		});
		const send = comp.el.querySelector("[data-composer-send]");
		comp.textarea.value = "review";
		comp.textarea.dispatchEvent(new Event("input"));
		send.click();
		expect(comp.getValue()).toBe("review");
		await comp.attachFiles([{ name: "task.txt", size: 9 }]);
		expect(send.disabled).toBe(true);
		fail = false;
		comp.el.querySelector("[data-upload-retry]").click();
		expect(comp.getAttachments().map((a) => a.status)).toEqual(["uploading"]);
		const enter = new Event("keydown", { cancelable: true });
		enter.key = "Enter";
		comp.textarea.dispatchEvent(enter);
		finish();
		await Promise.resolve();
		expect(comp.getAttachments().map((a) => a.status)).toEqual(["ready"]);
		state.activeRunId = "run";
		send.click();
		expect(sent).toEqual([]);
		expect(comp.getValue()).toBe("review");
		state.streaming = false;
		send.click();
		expect(sent[0].opts.attachments[0].id).toBe("file1");
		expect(comp.getValue()).toBe("");
		comp.dispose();
	});

	test("session-composer flags oversized files, handles quote, and submits", async () => {
		const sent = [];
		const comp = createSessionComposer({
			onSend: (p) => sent.push(p),
		});
		comp.setQuote({ messageId: "m1", text: "prior answer" });
		expect(comp.el.querySelector("[data-composer-quote]").hidden).toBe(false);

		await comp.attachFiles([{ name: "big.bin", size: ATTACH_MAX + 1, type: "application/octet-stream" }]);
		expect(comp.el.querySelector("[data-upload-left-out]").textContent).toContain("big.bin");

		comp.textarea.value = "hello world";
		comp.textarea.dispatchEvent(new Event("input"));
		comp.el.querySelector("[data-composer-send]").click();
		await Promise.resolve();
		expect(sent.length).toBe(1);
		expect(sent[0].text).toBe("hello world");
		expect(sent[0].quote.text).toBe("prior answer");
		expect(comp.getValue()).toBe("");
	});
});

describe("session-view & written-in", () => {
	test("detail changes project durable notes, thoughts and call results without hiding the final answer", () => {
		const messages = [
			{ id: "plan", role: "assistant", thinking: "Investigate", content: "Checking now" },
			{ id: "result", role: "assistant", content: "Final answer", toolCalls: [
				{ id: "tool", name: "read", args: "input.txt", result: "permission denied", status: "err" },
			] },
		];
		const opened = [];
		const view = createSessionView({
			session: "s", conversation: "s", detail: 1, shell: { getState: () => ({ messages }) },
			onOpenSteps: (spot) => opened.push(spot),
		});
		expect(view.listEl.textContent).not.toContain("Checking now");
		expect(view.listEl.textContent).toContain("Final answer");
		view.listEl.querySelector("[data-transcript-activity]").click();
		expect(opened[0].steps.map((step) => step.kind)).toEqual(["thought", "note", "call"]);
		expect(opened[0].steps[2].call).toMatchObject({ args: "input.txt", error: "permission denied" });
		view.setDetail(2);
		expect(view.listEl.textContent).toContain("Checking now");
		expect(view.listEl.querySelector("[data-transcript-thought-row]")).toBeNull();
		view.setDetail(3);
		expect(view.listEl.querySelector("[data-transcript-thought-row]").getAttribute("aria-expanded")).toBe("false");
		view.setDetail(4);
		expect(view.listEl.querySelector("[data-transcript-thought-row]").getAttribute("aria-expanded")).toBe("true");
		expect(view.listEl.querySelector("[data-transcript-activity]")).toBeNull();
		view.listEl.querySelector("[data-transcript-step-row]").click();
		expect(opened[1]).toMatchObject({ run: "tool", step: "tool" });
		view.dispose();
	});

	test("the message field comes and goes with the reader's right to send", () => {
		let state = { activeSessionId: "one", canSend: false, isOwner: false, messages: [], queued: [{ id: "q", text: "waits", prompt: "waits" }] };
		let emit;
		const view = createSessionView({
			session: "one", conversation: "one",
			shell: { getState: () => state, subscribe: (fn) => { emit = (patch) => fn(state = { ...state, ...patch }); return () => {}; }, takeQueued: async () => [], sendPrompt: async () => {}, setActiveModel() {} },
		});
		emit({ streaming: true, activeRunId: "r" });
		const cancel = () => view.listEl.querySelector("[data-transcript-queued]").querySelector("[data-transcript-action=\"cancel\"]");
		expect(view.composer.el.hidden).toBe(true);
		expect(cancel().disabled).toBe(true);
		emit({ canSend: true });
		expect(view.composer.el.hidden).toBe(false);
		expect(cancel().disabled).toBe(false);
		expect(view.composer.el.querySelector("[data-composer-model-picker]").disabled).toBe(true); // the chat's owner picks it
		emit({ canSend: false });
		expect(view.composer.el.hidden).toBe(true);
		view.dispose();
	});

	test("read marks wait at scrollback and never advance from the previous session's loading snapshot", async () => {
		let state = { activeSessionId: "one", messages: [
			{ id: "a", role: "assistant", content: "old", timestamp: "1760000000000" },
			{ id: "b", role: "assistant", content: "new", timestamp: "1760000000001" },
		] };
		const seen = [];
		const listeners = new Set();
		const emit = (patch) => {
			state = { ...state, ...patch };
			for (const fn of listeners) fn(state);
		};
		let finish;
		const view = createSessionView({
			session: "one", conversation: "one",
			shell: { getState: () => state, subscribe: (fn) => { listeners.add(fn); return () => listeners.delete(fn); } },
			onShown: (ts) => seen.push([state.activeSessionId, ts]),
			queued: [{ id: "q", mode: "steer", text: "old draft" }],
			onEditQueued: () => new Promise((resolve) => { finish = resolve; }),
		});
		expect(seen).toEqual([["one", 1760000000001]]);
		Object.assign(view.listEl, { scrollHeight: 500, clientHeight: 100, scrollTop: 0 });
		view.listEl.dispatchEvent(new Event("scroll"));
		emit({ messages: [...state.messages, { id: "c", role: "assistant", content: "latest", timestamp: "1760000000002" }] });
		expect(seen.length).toBe(1);
		view.scrollToEnd();
		expect(seen[1]).toEqual(["one", 1760000000002]);
		view.listEl.querySelector('[data-transcript-action="edit"]').click();
		await view.openMarker({ kind: "compaction", text: "old summary" });
		emit({ activeSessionId: "two", loadingSession: true });
		expect(view.markerSheet.isOpen()).toBe(false);
		expect(view.listEl.textContent).not.toContain("latest");
		expect(view.getQueued()).toEqual([]);
		finish();
		await Promise.resolve();
		expect(view.composer.getValue()).toBe("");
		emit({ loadingSession: false, messages: [{ id: "d", role: "assistant", content: "other", timestamp: "1750000000000" }] });
		expect(seen.slice(2)).toEqual([["two", 1750000000000]]);
		view.dispose();
	});

	test("session-view parses routes, renders empty/populated rows, quotes into composer, and marks read", () => {
		expect(parseSessionRoute(["~c", "sub-1", "extra"])).toEqual({ conversation: "sub-1", inner: ["extra"] });
		expect(formatSessionRoute("sub-1")).toEqual(["~c", "sub-1"]);

		const marked = [];
		const sv = createSessionView({
			session: "sess-1",
			conversation: "conv-1",
			rows: [],
			onShown: (ts) => marked.push(ts),
		});
		expect(sv.el.querySelector("[data-transcript-empty]")).not.toBeNull();

		sv.setRows([
			{ kind: "user", key: "u1", entry: { id: "u1", role: "user", text: "hi" } },
			{ kind: "answer", key: "a1", entry: { id: "a1", role: "assistant", text: "hello", answeredAt: 999 }, final: true, alone: false },
		]);
		expect(marked).toEqual([999]);
		sv.el.querySelector("[data-answer-quote]").click();
		expect(sv.composer.el.querySelector("[data-composer-quote]").textContent).toContain("hello");
	});

	test("written-in tracks active streaming reveals, steps chunks, skips, and cleans up on dispose", () => {
		const reveals = createRevealsTracker();
		const queue = [];
		let cancelled = 0;
		const schedule = (cb) => {
			queue.push(cb);
			return () => {
				cancelled++;
				const idx = queue.indexOf(cb);
				if (idx >= 0) queue.splice(idx, 1);
			};
		};
		let completedCount = 0;
		const w = mountWrittenIn({
			id: "msg-1",
			text: "Hello World",
			chunkSize: 4,
			complete: false,
			reveals,
			schedule,
			onComplete: () => { completedCount++; },
		});
		expect(reveals.isWriting("msg-1")).toBe(true);
		expect(w.el.dataset.revealing).toBe("true");
		expect(w.el.getAttribute("style")).toBeNull();
		expect(w.getShownText()).toBe("");

		// Step 1: 4 chars
		queue.shift()();
		expect(w.getShownText()).toBe("Hell");
		expect(reveals.isWriting("msg-1")).toBe(true);

		// Stream grows while revealing
		w.update("Hello World!", false);
		queue.shift()();
		expect(w.getShownText()).toBe("Hello Wo");

		// User click skips immediately to full text
		w.el.click();
		expect(w.getShownText()).toBe("Hello World!");
		expect(reveals.isWriting("msg-1")).toBe(false);
		expect(w.el.dataset.revealing).toBe("false");
		expect(completedCount).toBe(1);
		expect(cancelled).toBeGreaterThanOrEqual(1);

		// Stream-end update completes immediately
		const w2 = mountWrittenIn({
			id: "msg-2",
			content: document.createTextNode("streaming"),
			complete: false,
			reveals,
			schedule,
		});
		expect(reveals.isWriting("msg-2")).toBe(true);
		w2.update("streaming done", true);
		expect(w2.getShownText()).toBe("streaming done");
		expect(reveals.isWriting("msg-2")).toBe(false);

		// Dispose cancels pending timer and clears active state
		let lateComplete = 0;
		const w3 = mountWrittenIn({
			id: "msg-3",
			text: "abcdefgh",
			chunkSize: 2,
			complete: false,
			reveals,
			schedule,
			onComplete: () => { lateComplete++; },
		});
		expect(reveals.isWriting("msg-3")).toBe(true);
		const pendingCount = queue.length;
		expect(pendingCount).toBe(1);
		w3.dispose();
		expect(reveals.isWriting("msg-3")).toBe(false);
		expect(queue.length).toBe(0);
		expect(lateComplete).toBe(0);
	});

	test("session-view and session-composer sync live ShellState, steer/followUp/stop, and clean up uploads", async () => {
		const listeners = new Set();
		const calls = { sent: [], steered: [], stopped: [] };
		let state = {
			activeSessionId: "sess-a",
			activeDurableId: null,
			activeRunId: null,
			activeModel: "model-1",
			cwd: "/work",
			streaming: false,
			canSend: true,
			compactionState: "idle",
			contextUsage: { used: 4000, window: 100000 },
			sessionTokens: { input: 2000, output: 500, cacheRead: 1000, cacheWrite: 0 },
			messages: [
				{ id: "m1", role: "user", content: "hello", timestamp: "2026-01-01T00:00:00Z" },
				{ id: "m2", role: "assistant", content: "hi there", timestamp: "2026-01-01T00:00:01Z" },
			],
		};
		const emit = (patch) => {
			state = { ...state, ...patch };
			for (const fn of [...listeners]) fn(state);
		};
		const pendingResolvers = [];
		const shell = {
			getState: () => state,
			subscribe: (fn) => {
				listeners.add(fn);
				return () => listeners.delete(fn);
			},
			async sendPrompt(text, opts) { calls.sent.push({ text, opts }); },
			async steerRun(runId, text, mode) { calls.steered.push({ runId, text, mode }); },
			async stopRun(runId) { calls.stopped.push(runId); },
			uploadAttachment(file) {
				return new Promise((resolve) => {
					pendingResolvers.push({ file, resolve });
				});
			},
		};

		const [fromAgent] = chatMessagesToRows([
			{ id: "m0", role: "user", content: "Is main green?", sender: { session: "7", name: "Builder" } },
		]);
		expect(fromAgent.entry.senderName).toBe("Builder");
		const fromAgentRow = renderRow(fromAgent);
		expect(fromAgentRow.getAttribute("aria-label")).toBe("Builder");
		expect(fromAgentRow.textContent).toContain("Is main green?");
		const rowsPreview = chatMessagesToRows(
			[
				{ id: "c1", kind: "compaction", role: "system", content: "saved tokens" },
				{ id: "r1", kind: "retry", role: "system", content: "429", retry: { attempt: 2, message: "rate limited" } },
				{ id: "e1", kind: "error", role: "system", content: "boom" },
			],
			{ compactionState: "running", streaming: true },
		);
		expect(rowsPreview.map((r) => r.kind)).toEqual(["marker", "marker", "marker", "marker", "working"]);

		const sv = createSessionView({
			session: "sess-a",
			conversation: "sess-a",
			shell,
		});
		expect(sv.el.querySelectorAll("[data-transcript-user-row]").length).toBe(1);
		expect(sv.el.querySelectorAll("[data-transcript-answer-row]").length).toBe(1);
		expect(sv.composer.el.querySelector("[data-composer-stop]").hidden).toBe(true);

		// Go live streaming with activeRunId
		emit({
			streaming: true,
			activeRunId: "run-99",
			activeModel: "model-2",
			compactionState: "running",
			messages: [
				...state.messages,
				{ id: "m3", role: "assistant", content: "working…", streaming: true },
			],
		});
		expect(sv.getActiveRunId()).toBe("run-99");
		expect(sv.composer.el.querySelector("[data-composer-stop]").hidden).toBe(false);
		expect(sv.composer.el.querySelector("[data-composer-model-picker]").textContent).toBe("model-2");
		expect(sv.el.querySelector("[data-transcript-streaming]")).not.toBeNull();
		expect(sv.el.querySelector('[data-transcript-marker="compaction"]')).not.toBeNull();

		// Stop button hits activeRunId
		sv.composer.el.querySelector("[data-composer-stop]").click();
		expect(calls.stopped).toEqual(["run-99"]);

		// Steer while streaming
		sv.composer.textarea.value = "focus on tests";
		sv.composer.textarea.dispatchEvent(new Event("input"));
		sv.composer.el.querySelector("[data-composer-send]").click();
		await Promise.resolve();
		expect(calls.steered).toEqual([{ runId: "run-99", text: "focus on tests", mode: "steer" }]);

		// Follow-up (queue) while streaming via send-menu
		sv.composer.textarea.value = "then summarize";
		sv.composer.textarea.dispatchEvent(new Event("input"));
		sv.composer.el.querySelector("[data-composer-send-menu-toggle]").click();
		sv.composer.el.querySelector('[data-composer-send-as="followUp"]').click();
		await Promise.resolve();
		expect(calls.steered).toEqual([
			{ runId: "run-99", text: "focus on tests", mode: "steer" },
			{ runId: "run-99", text: "then summarize", mode: "queue" },
		]);

		// In-flight upload removed before completion must not reappear
		const uploadPromise = sv.composer.attachFiles([{ name: "temp.txt", size: 12, type: "text/plain" }]);
		expect(sv.composer.getAttachments().length).toBe(1);
		sv.composer.el.querySelector(".pg-tr-file-chip").querySelector("button").click();
		expect(sv.composer.getAttachments().length).toBe(0);
		pendingResolvers.shift().resolve({ id: "u1", name: "temp.txt", size: 12, mime: "text/plain", path: "/tmp/temp.txt" });
		await uploadPromise;
		expect(sv.composer.getAttachments().length).toBe(0);

		// Session switch clears stale attachments & updates activeSessionId
		const upload2 = sv.composer.attachFiles([{ name: "old.txt", size: 8, type: "text/plain" }]);
		emit({
			activeSessionId: "sess-b",
			activeRunId: null,
			streaming: false,
			compactionState: "idle",
			messages: [{ id: "mb1", role: "user", content: "new session" }],
		});
		pendingResolvers.shift().resolve({ id: "u2", name: "old.txt", size: 8, mime: "text/plain", path: "/tmp/old.txt" });
		await upload2;
		expect(sv.getActiveSessionId()).toBe("sess-b");
		expect(sv.composer.getAttachments().length).toBe(0);
		expect(sv.el.querySelector("[data-transcript-user-row]").textContent).toContain("new session");

		// Idle send calls sendPrompt
		sv.composer.textarea.value = "fresh prompt";
		sv.composer.textarea.dispatchEvent(new Event("input"));
		sv.composer.el.querySelector("[data-composer-send]").click();
		await Promise.resolve();
		expect(calls.sent.length).toBe(1);
		expect(calls.sent[0].text).toBe("fresh prompt");
		expect(calls.sent[0].opts.model).toBe("model-2");

		// Dispose unsubscribes both view and composer
		const beforeDispose = listeners.size;
		expect(beforeDispose).toBe(2);
		sv.dispose();
		expect(listeners.size).toBe(0);
	});

	test("safeUrl and script-detail block protocol-relative, backslash, control chars, and javascript URLs", () => {
		expect(safeUrl("//evil.com/x")).toBeNull();
		expect(safeUrl("/\\evil.com/x")).toBeNull();
		expect(safeUrl("https://ok.com\npath")).toBeNull();
		expect(safeUrl("java\tscript:alert(1)")).toBeNull();
		expect(safeUrl("javascript:alert(1)")).toBeNull();
		expect(safeUrl("data:text/html,<script>alert(1)</script>")).toBeNull();
		expect(safeUrl("mailto:test@example.com")).toBeNull();
		expect(safeUrl("https://example.com/docs")).toBe("https://example.com/docs");
		expect(safeUrl("/plugins/@pig-roam/gui-transcript/assets/ok.png")).toBe("/plugins/@pig-roam/gui-transcript/assets/ok.png");
		const detail = renderScriptDetail({
			call: {
				toolCall: "tc-xss",
				name: "code",
				args: "{}",
				status: "done",
				images: [
					{ src: "//evil.com/tracker.png", alt: "bad-proto-rel" },
					{ src: "/\\evil.com/tracker.png", alt: "bad-backslash" },
					{ src: "javascript:alert(1)", alt: "bad-js" },
					{ src: "/assets/safe.png", alt: "ok" },
				],
			},
		});
		const imgs = detail.querySelectorAll("img");
		expect(imgs.length).toBe(1);
		expect(imgs[0].getAttribute("src")).toBe("/assets/safe.png");
	});
});

describe("post-v1.10.0 UX upgrades", () => {
	test("figures applies semantic context meter CSS classes without inline styles", () => {
		expect(contextSemanticClass(undefined)).toBe("pg-tr-ctx-neutral");
		expect(contextSemanticClass(0.799)).toBe("pg-tr-ctx-neutral");
		expect(contextSemanticClass(0.8)).toBe("pg-tr-ctx-warning");
		expect(contextSemanticClass(0.949)).toBe("pg-tr-ctx-warning");
		expect(contextSemanticClass(0.95)).toBe("pg-tr-ctx-negative");

		const figs = createConversationFigures({ context: 50000, contextWindow: 100000 });
		let meter = figs.el.querySelector("meter");
		expect(meter.classList.contains("pg-tr-ctx-neutral")).toBe(true);
		expect(meter.getAttribute("style")).toBeNull();

		figs.update({ context: 82000, contextWindow: 100000 });
		meter = figs.el.querySelector("meter");
		expect(meter.classList.contains("pg-tr-ctx-warning")).toBe(true);
		expect(meter.dataset.semantic).toBe("warning");
		expect(meter.getAttribute("style")).toBeNull();

		figs.update({ context: 96000, contextWindow: 100000 });
		meter = figs.el.querySelector("meter");
		expect(meter.classList.contains("pg-tr-ctx-negative")).toBe(true);
		expect(meter.dataset.semantic).toBe("negative");
		expect(meter.getAttribute("style")).toBeNull();
	});

	test("formatCostFigure shows cents precision below $100 and switches cleanly above", () => {
		expect(formatCostFigure(0)).toBe("$0.00");
		expect(formatCostFigure(0.009)).toBe("<$0.01");
		expect(formatCostFigure(0.01)).toBe("$0.01");
		expect(formatCostFigure(0.031)).toBe("$0.03");
		expect(formatCostFigure(12.34)).toBe("$12.34");
		expect(formatCostFigure(12.4)).toBe("$12.40");
		expect(formatCostFigure(99.994)).toBe("$99.99");
		expect(formatCostFigure(99.995)).toBe("$100");
		expect(formatCostFigure(100.4)).toBe("$100");
		expect(formatCostFigure(999.5)).toBe("$1,000");
		expect(formatCostFigure(1000)).toBe("$1K");
		expect(formatCostFigure(1234)).toBe("$1.2K");
	});

	test("figures folds window size and cache hit detail into Context popover on narrow viewports", () => {
		const usage = {
			input: 1000,
			output: 400,
			cacheRead: 9000,
			cacheWrite: 0,
			cost: { input: 0.2, output: 0.3, cacheRead: 0.04, cacheWrite: 0, total: 12.34 },
		};
		const figs = createConversationFigures({
			context: 10000,
			contextWindow: 128000,
			last: usage,
			spent: usage,
			narrow: true,
		});
		expect(figs.el.querySelector("[data-ctx-size]").hidden).toBe(true);
		expect(figs.el.querySelector('[data-figure-wrap="cache"]').hidden).toBe(true);
		expect(figs.el.textContent).toContain("$12.34");

		const ctxBtn = figs.el.querySelector('[data-figure="context"]');
		const ctxPop = figs.el.querySelector('[data-figure-detail="context"]');
		ctxBtn.click();
		const folded = ctxPop.querySelector("[data-folded-cache]");
		expect(folded).not.toBeNull();
		expect(folded.textContent).toContain("Cache hit rate, last request");
		expect(folded.textContent).toContain("90%");
		expect(folded.querySelector("h3").className).toBe("pg-tr-figure-heading");

		// Wide mode does not duplicate cache detail in context popover
		figs.update({ context: 10000, contextWindow: 128000, last: usage, spent: usage, narrow: false });
		expect(figs.el.querySelector("[data-ctx-size]").hidden).toBe(false);
		expect(figs.el.querySelector('[data-figure-wrap="cache"]').hidden).toBe(false);
		figs.el.querySelector('[data-figure="context"]').click();
		expect(figs.el.querySelector('[data-figure-detail="context"]').querySelector("[data-folded-cache]")).toBeNull();
	});

	test("queued message renders inline Edit & Cancel directly under bubble, handles restore, gone, and 401/403", async () => {
		const calls = { edit: [], cancel: [] };
		let cancelMode = "ok";
		const sv = createSessionView({
			session: "sess-q",
			conversation: "conv-q",
			rows: [
				{ kind: "user", key: "u1", entry: { id: "u1", role: "user", text: "first" } },
			],
			queued: [
				{ id: "q1", text: "check edge cases", mode: "steer" },
				{ id: "q2", text: "then update docs", mode: "followUp" },
			],
			onEditQueued: async (item) => {
				calls.edit.push(item);
			},
			onCancelQueued: async (item) => {
				calls.cancel.push(item);
				if (cancelMode === "gone") return "gone";
				if (cancelMode === "401") {
					const err = new Error("Unauthorized");
					err.status = 401;
					throw err;
				}
			},
		});

		const qRows = sv.el.querySelectorAll("[data-transcript-queued]");
		expect(qRows.length).toBe(2);
		const firstRow = qRows[0];
		expect(firstRow.querySelector(".pg-tr-queued-bubble")).not.toBeNull();
		expect(firstRow.querySelector("[data-transcript-note]").textContent).toBe("Queued (steer)");
		const actions = firstRow.querySelector("[data-transcript-actions]");
		expect(actions).not.toBeNull();
		expect(actions.querySelector('[data-transcript-action="edit"]').getAttribute("aria-label")).toBe("Edit");
		expect(actions.querySelector('[data-transcript-action="cancel"]').getAttribute("aria-label")).toBe("Cancel");

		// Edit puts text back in composer before any existing draft
		sv.composer.textarea.value = "existing draft";
		actions.querySelector('[data-transcript-action="edit"]').click();
		await Promise.resolve();
		await Promise.resolve();
		expect(calls.edit.map((q) => q.id)).toEqual(["q1"]);
		expect(sv.getQueued().map((q) => q.id)).toEqual(["q2"]);
		expect(sv.composer.getValue()).toBe("check edge cases\nexisting draft");

		// Gone response shows warning notice and removes stale queued item
		cancelMode = "gone";
		sv.el.querySelector('[data-transcript-action="cancel"]').click();
		await Promise.resolve();
		await Promise.resolve();
		expect(sv.getQueued().length).toBe(0);
		expect(sv.composer.el.querySelector('[role="alert"]').textContent).toContain("no longer queued");

		// 401 fails closed: clears queued list, disables composer, shows role="alert"
		sv.setQueued([{ id: "q3", text: "sensitive follow-up", mode: "followUp" }]);
		cancelMode = "401";
		sv.el.querySelector('[data-transcript-action="cancel"]').click();
		await Promise.resolve();
		await Promise.resolve();
		expect(sv.getQueued().length).toBe(0);
		expect(sv.composer.textarea.disabled).toBe(true);
		expect(sv.el.querySelector('[role="alert"]').textContent).toContain("can't read");
		sv.dispose();
	});

	test("marker-sheet renders compaction/handoff notes via strict DOM, handles Escape, retry, and fail-closed 403", async () => {
		let mode = "ok";
		let deniedCalls = 0;
		const sheet = createMarkerSheet({
			loadText: async (target) => {
				if (mode === "fail") throw new Error("temporary failure");
				if (mode === "403") {
					const err = new Error("Forbidden");
					err.status = 403;
					throw err;
				}
				return `### Summary for ${target.entryId}\n\nCheck [safe](https://example.com) and [bad](javascript:alert(1))`;
			},
			onAuthDenied: () => {
				deniedCalls++;
			},
		});

		const trigger = document.createElement("button");
		let focusedTrigger = false;
		trigger.focus = () => {
			focusedTrigger = true;
		};

		await sheet.open({ kind: "compaction", entryId: 42 }, trigger);
		expect(sheet.isOpen()).toBe(true);
		expect(sheet.el.querySelector("[data-marker-sheet-title]").textContent).toBe("Compaction summary");
		expect(sheet.el.querySelector("[data-marker-sheet-badge]").textContent).toBe("Summary #42");
		const links = sheet.el.querySelectorAll("a");
		expect(links.length).toBe(1);
		expect(links[0].getAttribute("href")).toBe("https://example.com");

		// Escape closes and restores focus
		const esc = new Event("keydown", { cancelable: true, bubbles: true });
		esc.key = "Escape";
		sheet.el.dispatchEvent(esc);
		expect(sheet.isOpen()).toBe(false);
		expect(focusedTrigger).toBe(true);

		// Temporary failure offers Retry
		mode = "fail";
		await sheet.open({ kind: "handoff", entryId: 7 });
		expect(sheet.el.querySelector("[data-marker-sheet-title]").textContent).toBe("Handoff note");
		expect(sheet.el.querySelector("[data-marker-sheet-badge]").textContent).toBe("Handoff #7");
		expect(sheet.el.querySelector('[role="alert"]').textContent).toContain("temporary failure");
		expect(sheet.el.querySelector("[data-marker-sheet-retry]")).not.toBeNull();

		// Retry succeeds
		mode = "ok";
		sheet.el.querySelector("[data-marker-sheet-retry]").click();
		await Promise.resolve();
		await Promise.resolve();
		expect(sheet.el.textContent).toContain("Summary for 7");

		// 403 fails closed: clears content, shows alert, hides Retry
		mode = "403";
		await sheet.open({ kind: "compaction", entryId: 9 });
		expect(deniedCalls).toBe(1);
		expect(sheet.el.querySelector('[role="alert"]').textContent).toContain("can't read");
		expect(sheet.el.querySelector("[data-marker-sheet-retry]")).toBeNull();
		expect(sheet.el.querySelector("[data-answer-markdown]")).toBeNull();

		// Interactive settled marker row opens sheet through session-view
		const sv = createSessionView({
			session: "sess-m",
			conversation: "conv-m",
			rows: [
				{
					kind: "marker",
					key: "cmp-1",
					marks: "compacted",
					active: false,
					entryId: 12,
					summary: "Saved 80% of context tokens.",
				},
			],
		});
		const openBtn = sv.el.querySelector('[data-marker-open="compaction"]');
		expect(openBtn).not.toBeNull();
		openBtn.click();
		await Promise.resolve();
		expect(sv.markerSheet.isOpen()).toBe(true);
		expect(sv.markerSheet.el.textContent).toContain("Saved 80% of context tokens.");
		sv.dispose();
		sheet.dispose();
	});

	test("AnswerFoot, ComposerFooterView, and plain-DOM scroll-anchored fade wrappers render cleanly", () => {
		const sv = createSessionView({
			session: "sess-f",
			conversation: "conv-f",
			rows: [
				{
					kind: "answer",
					key: "a1",
					entry: { id: "a1", role: "assistant", text: "Done.", answeredAt: Date.UTC(2026, 0, 1, 12, 5) },
					final: true,
					alone: false,
				},
			],
		});
		expect(sv.el.querySelector(".pg-tr-list-wrap")).not.toBeNull();
		expect(sv.el.querySelector(".pg-tr-fade-top")).not.toBeNull();
		const fadeBottom = sv.el.querySelector(".pg-tr-fade-bottom");
		expect(fadeBottom).not.toBeNull();
		expect(fadeBottom.classList.contains("pg-tr-share-fade")).toBe(true);
		expect(sv.el.querySelector("[data-transcript-to-end]")).not.toBeNull();

		const foot = sv.el.querySelector("[data-transcript-answer-foot]");
		expect(foot).not.toBeNull();
		expect(foot.querySelector(".pg-tr-answer-actions")).not.toBeNull();
		expect(foot.querySelector("[data-answer-time]")).not.toBeNull();

		const compFooter = sv.composer.el.querySelector("[data-composer-footer]");
		expect(compFooter).not.toBeNull();
		expect(compFooter.querySelector(".pg-tr-composer-pickers")).not.toBeNull();
		expect(compFooter.querySelector(".pg-tr-composer-details")).not.toBeNull();
		sv.dispose();
	});

	test("Wave 19C Sentence/slot, request-entries Approved & own-answer, call-words placement, and upload-notices", async () => {
		const { slot, sentenceParts, renderSentence } = await import("./sentence.ts");
		const { createSettlementEntry, settledWords } = await import("./request-entries.ts");
		const { createCallWords, placedObject } = await import("./call-words.ts");
		const { formatUploadFailure, saysGone } = await import("./upload-notices.ts");
		const { msg } = await import("./types.ts");

		// Sentence / slot
		const parts = sentenceParts(`Read ${slot(0)} in ${slot(1)} (${slot(0)})`);
		expect(parts.length).toBe(7);
		const chip = document.createElement("span");
		chip.className = "chip";
		chip.textContent = "A";
		const frag = renderSentence(`${slot(1)} -> ${slot(0)} -> ${slot(0)}`, [chip, "START"]);
		const wrap = document.createElement("div");
		wrap.appendChild(frag);
		expect(wrap.textContent).toBe("START -> A -> A");
		expect(wrap.querySelectorAll(".chip").length).toBe(2);

		// request-entries settlement & Approved
		expect(settledWords({ kind: "resolved", answer: { kind: "choice", label: true } })).toBe("Yes");
		expect(settledWords({ kind: "resolved", answer: { kind: "choice" } })).toBe("Allow");
		expect(settledWords({ kind: "declined" })).toBe("Declined");
		const approved = createSettlementEntry({
			type: "ask-role",
			description: "Admin access",
			settled: { kind: "resolved", by: { person: "p1", name: "Ada" } },
			isOwnAnswer: true,
		});
		expect(approved.dataset.requestGranted).toBe("true");
		expect(approved.dataset.requestOwnAnswer).toBe("true");
		expect(approved.textContent).toContain("Approved");
		expect(approved.textContent).toContain("Ada (You)");
		expect(approved.textContent).toContain("Admin access");

		const expired = createSettlementEntry({
			type: "question",
			description: "Which branch?",
			settled: { kind: "expired" },
		});
		expect(expired.textContent).toContain("Expired");
		expect(expired.textContent).toContain("Which branch?");

		// call-words object placement in reader's language order
		const split = placedObject("app.ts を読み込む", "app.ts", ["app.ts"]);
		expect(split).toEqual({ before: "", after: " を読み込む" });
		const cw = createCallWords(
			{
				tool: "read",
				describe: () => ({ label: { kind: "file", verb: "app.ts を読み込む", verbParams: ["app.ts"], object: "app.ts" } }),
			},
			{ toolCall: "c1", name: "read", kind: "call", status: "done" },
		);
		expect(cw.textContent).toBe("app.ts を読み込む");
		expect(cw.querySelector("bdi").textContent).toBe("app.ts");

		// upload-notices structured failures + saysGone + summary place
		expect(formatUploadFailure("a.txt", "offline")).toBe("a.txt didn't upload: offline.");
		expect(formatUploadFailure("a.txt", { kind: "gone", name: "a.txt" })).toBe("a.txt can't be retried here anymore.");
		expect(saysGone({ kind: "gone", name: "a.txt" })).toBe(true);
		expect(saysGone("offline")).toBe(false);
		expect(msg.used("fetch", 2, "first")).toBe("Used fetch 2 times");
		expect(msg.used("fetch", 2, "later")).toBe("used fetch 2 times");
		expect(msg.joined(["A", "B", "C"])).toBe("A, B, and C");
	});

	test("built-in composer model picker fetches /api/models, calls setModel, and handles 401/unavailable", async () => {
		// 1. Disabled when no model source or callback exists
		const bareComp = createSessionComposer({ where: "s1" });
		const bareBtn = bareComp.el.querySelector("[data-composer-model-picker]");
		expect(bareBtn.disabled).toBe(true);
		bareComp.dispose();

		// 2. Built-in picker fetches /api/models and selects model via shell.setModel
		const chosen = [];
		let failAuth = false;
		const comp = createSessionComposer({
			where: "s1",
			shell: {
				getState: () => ({ activeModel: "gpt-a", cwd: "/repo" }),
				setModel: (id) => chosen.push(id),
				apiFetch: async (path) => {
					if (failAuth) {
						const err = new Error("Unauthorized");
						err.status = 401;
						throw err;
					}
					if (path === "/api/models") {
						return {
							models: [
								{ id: "gpt-a", name: "GPT A" },
								{ id: "claude-b", name: "Claude B" },
							],
						};
					}
					return {};
				},
			},
		});
		document.body.appendChild(comp.el);
		const modelBtn = comp.el.querySelector("[data-composer-model-picker]");
		expect(modelBtn.disabled).toBe(false);
		modelBtn.click();
		await new Promise((r) => setTimeout(r, 15));
		const opt = comp.el.querySelector('[data-composer-model-option="claude-b"]');
		expect(opt).not.toBeNull();
		opt.click();
		expect(chosen).toEqual(["claude-b"]);
		expect(modelBtn.textContent).toBe("Claude B");

		// 3. 401 fails closed on composer
		failAuth = true;
		modelBtn.click();
		await new Promise((r) => setTimeout(r, 15));
		expect(comp.textarea.disabled).toBe(true);
		comp.dispose();
	});

	test("transcript web facet wires activity->stepsView, read-at, and marker entry loading", async () => {
		const facetMod = await import("./web.ts");
		const facet = facetMod.default;
		const views = new Map();
		const requests = [];
		const subscribers = new Set();
		let state = {
			activeDurableId: "conv-42",
			activeModel: "m1",
			messages: [
				{
					id: "msg-1",
					role: "assistant",
					content: "Done.",
					timestamp: "1760000000001",
					toolCalls: [{ id: "tc-1", name: "bash", input: "ls", status: "running" }],
				},
				{
					id: "msg-2",
					entryId: "e1",
					kind: "compaction",
					role: "system",
					content: "",
				},
			],
		};
		const emit = (patch) => {
			state = { ...state, ...patch };
			for (const fn of subscribers) fn(state);
		};
		const shell = {
			pluginAssetUrl: (pkg, asset) => `/plugins/${pkg}/assets/${asset}`,
			getState: () => state,
			subscribe: (fn) => { subscribers.add(fn); return () => subscribers.delete(fn); },
			apiFetch: async (path, opts) => {
				requests.push({ path, opts });
				if (path === "/api/durable/conversations/conv-42/entries") {
					return { entries: [
						{ id: "e0", kind: "message", text: "Not a summary" },
						{ id: "e1", kind: "compaction", text: "Compacted summary text" },
						{ id: "e2", kind: "compaction", text: "Different summary" },
					] };
				}
				return { ok: true };
			},
		};
		const host = {
			shell,
			registerView: (spec) => {
				views.set(spec.id, spec);
				return () => {};
			},
			registerToolCard: () => () => {},
			registerTranscriptHeaderExt: () => () => {},
			registerComposerExt: () => () => {},
			registerPaletteAction: () => () => {},
			registerShortcutHelp: () => () => {},
		};
		const disposeFacet = facet.setup(host);

		const sessEl = document.createElement("div");
		const stepsEl = document.createElement("div");
		const dSess = views.get("gui-transcript-session").render(sessEl, { shell, state: shell.getState() });
		expect(JSON.parse(requests.find((r) => r.path === "/api/coding/read-at").opts.body))
			.toEqual({ conversationId: "conv-42", answeredAt: 1760000000001 });
		// With only the session inspector mounted, steps open in place and track live results.
		sessEl.querySelector("textarea").value = "unfinished";
		sessEl.querySelector("[data-transcript-activity]").click();
		expect(sessEl.querySelector("[data-timeline-item]").dataset.status).toBe("running");
		emit({ messages: [
			{ ...state.messages[0], toolCalls: [{ id: "tc-1", name: "bash", input: "ls", output: "listing", status: "done" }] },
			state.messages[1],
		] });
		expect(sessEl.querySelector("[data-timeline-item]").textContent).toContain("listing");
		sessEl.querySelector("[data-transcript-steps-back]").click();
		expect(sessEl.querySelector("textarea").value).toBe("unfinished");
		const dSteps = views.get("gui-transcript-steps").render(stepsEl, { shell, state: shell.getState() });

		// Clicking activity row populates StepsView with real steps
		const actBtn = sessEl.querySelector("[data-transcript-activity]");
		expect(actBtn).not.toBeNull();
		actBtn.click();
		expect(stepsEl.querySelector("[data-transcript-steps]").textContent).toContain("Ran a commandlisting");
		expect(actBtn.getAttribute("aria-expanded")).toBe("true");

		// Clicking compaction marker fetches entries and renders summary in MarkerSheet
		const markerBtn = sessEl.querySelector('[data-marker-open="compaction"]');
		expect(markerBtn).not.toBeNull();
		markerBtn.click();
		await new Promise((r) => setTimeout(r, 15));
		expect(requests.some((r) => r.path === "/api/durable/conversations/conv-42/entries")).toBe(true);
		expect(sessEl.querySelector("[data-transcript-context-sheet]").textContent).toContain("Compacted summary text");
		emit({ activeDurableId: "conv-43", loadingSession: true });
		expect(stepsEl.querySelector("[data-timeline-item]")).toBeNull();
		expect(sessEl.querySelector("[data-transcript-context-sheet]").textContent).not.toContain("Compacted summary text");
		expect(requests.filter((r) => r.path === "/api/coding/read-at")).toHaveLength(1);

		dSess?.();
		dSteps?.();
		disposeFacet?.();
	});
});
