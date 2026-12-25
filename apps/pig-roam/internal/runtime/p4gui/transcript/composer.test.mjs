// SPDX-License-Identifier: MIT
import { beforeEach, describe, expect, mock, test } from "bun:test";
mock.module("@pig-roam/app/v1/web", () => ({ defineFacet: (setup) => ({ setup }) }));
import { createMarkerSheet } from "./marker-sheet.ts";
import { createSendMenu } from "./send-menu.ts";
import { createSessionComposer } from "./session-composer.ts";
import { createSessionView } from "./session-view.ts";
import { fakeShell, installDOM, longTranscript, pending, settle } from "./test_support.mjs";

beforeEach(() => {
	installDOM();
});

const type = (composer, text) => {
	composer.textarea.value = text;
	composer.textarea.dispatchEvent(new Event("input"));
};
const press = (el, key, more = {}) => el.dispatchEvent(new Event("keydown", { key, cancelable: true, ...more }));
const send = (composer) => composer.el.querySelector("[data-composer-send]").click();
const file = (name) => ({ name, size: 3, type: "text/plain" });
const landed = (name) => ({ id: `id-${name}`, name, size: 3, path: `/up/${name}`, mime: "text/plain", status: "ready" });

describe("composer drafts and runs", () => {
	test("Quote puts the keyboard in the reply and sends the complete reference once", () => {
		const prompt = pending();
		const content = "a long answer\n".repeat(30);
		const shell = fakeShell({ activeSessionId: "s", messages: [{ id: "a", role: "assistant", content }] }, { sendPrompt: prompt.fn });
		const view = createSessionView({ session: "s", conversation: "s", shell });
		const button = view.listEl.querySelector("[data-answer-quote]");
		button.focus();
		button.click();
		expect(document.activeElement === view.composer.textarea).toBe(true);
		type(view.composer, "reply");
		send(view.composer);
		expect(prompt.calls[0].args[0]).toBe("reply");
		expect(prompt.calls[0].args[1].quote).toEqual({ messageId: "a", text: content });
		view.dispose();
	});

	test("reopened quotes and uploads show their words and original filenames, not stored paths", () => {
		const content = [
			"> # **Check** `__init__`", "> See [notes](https://example.com)", "",
			"[Attachment: A (1).txt (/data/attachments/att-0123456789abcdef-A__1_.txt)]",
			"[Attachment: b.txt (C:\\data\\attachments\\att-fedcba9876543210-b.txt)]", "",
			"my answer", "```sh", "> output", "```", "[Attachment: literal (/tmp/other)]",
		].join("\n");
		const shell = fakeShell({ activeSessionId: "s", messages: [{ id: "u", role: "user", content }] });
		const view = createSessionView({ session: "s", conversation: "s", shell });
		const said = view.listEl.querySelector(".pg-tr-user-text");
		expect(said.querySelectorAll("blockquote").map((el) => el.textContent)).toEqual(["Check __init__ See notes"]);
		expect(said.textContent).toContain("A (1).txt");
		expect(said.textContent).toContain("b.txt");
		expect(said.textContent).not.toContain("att-");
		expect(said.textContent).toContain("my answer\n```sh\n> output\n```\n[Attachment: literal (/tmp/other)]");
		view.dispose();
	});

	test("words the page takes for itself are not sent, also while the agent works", async () => {
		const prompt = pending();
		const steer = pending();
		const take = (event) => event.detail === "/pigsayhi" && event.preventDefault();
		addEventListener("pig-roam:typed", take);
		for (const streaming of [false, true]) {
			const shell = fakeShell({ activeSessionId: "s", streaming, activeRunId: streaming ? "r" : undefined }, { sendPrompt: prompt.fn, steerRun: steer.fn });
			const composer = createSessionComposer({ shell });
			type(composer, "/pigsayhi");
			send(composer);
			expect(composer.getValue()).toBe("");
			composer.dispose();
		}
		removeEventListener("pig-roam:typed", take);
		expect([prompt.calls.length, steer.calls.length]).toEqual([0, 0]);
	});

	test("sends refused out of order return in the order they were written", async () => {
		const steer = pending();
		const shell = fakeShell({ activeSessionId: "s", streaming: true, activeRunId: "r" }, { steerRun: steer.fn });
		const composer = createSessionComposer({ shell });
		type(composer, "first");
		send(composer);
		type(composer, "second");
		send(composer);
		type(composer, "typing now");
		steer.calls[0].reject(new Error("offline"));
		await settle();
		steer.calls[1].reject(new Error("offline"));
		await settle();
		expect(composer.getValue()).toBe("first\nsecond\ntyping now");
		composer.dispose();
	});

	test("a message for this conversation never steers a run that belongs to another one", async () => {
		const steer = pending();
		const prompt = pending();
		const shell = fakeShell({ activeSessionId: "a", streaming: true, activeRunId: "run-a" }, { steerRun: steer.fn, sendPrompt: prompt.fn });
		const composer = createSessionComposer({ shell });
		shell.emit({ activeSessionId: "b" });
		type(composer, "for b");
		send(composer);
		await settle();
		expect(steer.calls).toEqual([]);
		expect(prompt.calls).toEqual([]);
		expect(composer.getValue()).toBe("for b");
		expect(composer.el.textContent).toContain("Another conversation is still running");
		shell.emit({ streaming: false, activeRunId: null });
		send(composer);
		expect(prompt.calls[0].args[0]).toBe("for b");
		composer.dispose();
	});

	test("one stop is under way at a time, and its failure is not shown in another conversation", async () => {
		const stop = pending();
		const shell = fakeShell({ activeSessionId: "a", streaming: true, activeRunId: "r", canSend: true }, { stopRun: stop.fn });
		const composer = createSessionComposer({ shell });
		const button = composer.el.querySelector("[data-composer-stop]");
		button.click();
		shell.emit({ canSend: false });
		shell.emit({ canSend: true });
		button.click();
		expect(stop.calls.length).toBe(1);
		shell.emit({ activeSessionId: "b" });
		stop.calls[0].reject(new Error("stop failed in a"));
		await settle();
		expect(composer.el.textContent).not.toContain("stop failed in a");
		composer.dispose();
	});

	test("a refusal in one conversation does not leave the composer dead in the next", async () => {
		const shell = fakeShell({ activeSessionId: "a", messages: [] }, {
			sendPrompt: async () => { throw Object.assign(new Error("forbidden"), { status: 403 }); },
		});
		const view = createSessionView({ session: "a", conversation: "a", shell });
		type(view.composer, "secret");
		send(view.composer);
		await settle();
		expect(view.composer.textarea.disabled).toBe(true);
		shell.emit({ activeSessionId: "b" });
		expect(view.composer.textarea.disabled).toBe(false);
		view.dispose();
	});

	test("closing the view keeps its draft, and a send refused afterwards comes back to it", async () => {
		const facet = (await import("./web.ts")).default;
		const views = new Map();
		const none = () => () => {};
		const prompt = pending();
		const shell = fakeShell({ activeSessionId: "s", messages: [] }, { sendPrompt: prompt.fn, pluginAssetUrl: () => "" });
		facet.setup({
			shell, registerView: (spec) => { views.set(spec.id, spec); return () => {}; }, registerToolCard: none, registerTranscriptHeaderExt: none,
			registerComposerExt: none, registerPaletteAction: none, registerShortcutHelp: none,
		});
		const host = document.createElement("div");
		const open = () => views.get("gui-transcript-session").render(host, { shell, state: shell.getState() });
		const field = () => host.querySelector("textarea");
		let close = open();
		field().value = "sent";
		press(field(), "Enter");
		expect(prompt.calls.length).toBe(1);
		field().value = "half written";
		close();
		prompt.calls[0].reject(new Error("offline"));
		await settle();
		close = open();
		expect(field().value).toBe("sent\nhalf written");
		close();
	});
});

describe("composer opened during a run", () => {
	test("a composer opened in another conversation while a run is live does not steer that run", async () => {
		const facet = (await import("./web.ts")).default;
		const views = new Map();
		const none = () => () => {};
		const steer = pending();
		const shell = fakeShell({ activeSessionId: "a", messages: [], streaming: false }, { steerRun: steer.fn, pluginAssetUrl: () => "" });
		const dispose = facet.setup({
			shell, registerView: (spec) => { views.set(spec.id, spec); return () => {}; }, registerToolCard: none, registerTranscriptHeaderExt: none,
			registerComposerExt: none, registerPaletteAction: none, registerShortcutHelp: none,
		});
		shell.emit({ streaming: true, activeRunId: "run-a" });
		shell.emit({ activeSessionId: "b" });
		const host = document.createElement("div");
		const close = views.get("gui-transcript-session").render(host, { shell, state: shell.getState() });
		host.querySelector("textarea").value = "for b";
		press(host.querySelector("textarea"), "Enter");
		await settle();
		expect(steer.calls).toEqual([]);
		expect(host.querySelector("textarea").value).toBe("for b");
		expect(host.querySelector("[data-composer-stop]").hidden).toBe(true);
		close();
		dispose();
		expect(shell.listeners.size).toBe(0);
	});
});

describe("composer uploads", () => {
	test("removing a file cancels its upload and lets the next one start", async () => {
		const upload = pending();
		const composer = createSessionComposer({ shell: fakeShell({ activeSessionId: "s" }, { uploadAttachment: upload.fn }) });
		const all = composer.attachFiles([file("stuck"), file("next")]);
		composer.el.querySelector(".pg-tr-file-chip").querySelector("button").click();
		await settle();
		expect(upload.calls[0].args[1].signal.aborted).toBe(true);
		expect(upload.calls.map(({ args }) => args[0].name)).toEqual(["stuck", "next"]);
		upload.calls[1].resolve(landed("next"));
		await all;
		expect(composer.getAttachments().map(({ name, status }) => [name, status])).toEqual([["next", "ready"]]);
		composer.dispose();
	});

	test("leaving a conversation cancels its uploads and offers them again on return; closing cancels them too", async () => {
		const upload = pending();
		const shell = fakeShell({ activeSessionId: "a" }, { uploadAttachment: upload.fn });
		const composer = createSessionComposer({ shell });
		void composer.attachFiles([file("plan")]);
		shell.emit({ activeSessionId: "b" });
		expect(upload.calls[0].args[1].signal.aborted).toBe(true);
		expect(composer.getAttachments()).toEqual([]);
		shell.emit({ activeSessionId: "a" });
		expect(composer.getAttachments().map(({ name, status }) => [name, status])).toEqual([["plan", "failed"]]);
		composer.el.querySelector("[data-upload-retry]").click();
		expect(upload.calls.length).toBe(2);
		composer.dispose();
		expect(upload.calls[1].args[1].signal.aborted).toBe(true);
	});
});

describe("menus and sheets answer the keyboard", () => {
	test("Escape closes the send menu and the model menu from the button that opened them", () => {
		const menu = createSendMenu({ onSendAs: () => {} });
		const toggle = menu.el.querySelector("[data-composer-send-menu-toggle]");
		toggle.click();
		press(toggle, "Escape");
		expect(menu.el.querySelector("[data-composer-send-menu]").hidden).toBe(true);
		const composer = createSessionComposer({ shell: fakeShell({ activeSessionId: "s", models: [{ id: "m" }] }) });
		const picker = composer.el.querySelector("[data-composer-model-picker]");
		picker.click();
		press(picker, "Escape");
		expect(composer.el.querySelector("[data-composer-model-menu]").hidden).toBe(true);
		composer.dispose();
	});

	test("a summary that is still loading already has the focus, so Escape closes it", async () => {
		const sheet = createMarkerSheet({ loadText: () => new Promise(() => {}) });
		void sheet.open({ kind: "compaction" });
		await settle();
		expect(sheet.el.contains(document.activeElement)).toBe(true);
		press(document.activeElement, "Escape");
		expect(sheet.isOpen()).toBe(false);
	});

	test("the detail level is the person's on every page, and what is stored shows again where a choice can't be saved", async () => {
		const facet = (await import("./web.ts")).default;
		const views = new Map();
		const none = () => () => {};
		const listeners = new Set();
		const saved = [];
		let refuse = false;
		const shell = fakeShell({ preferences: { detail: 3 } }, {
			pluginAssetUrl: () => "", apiFetch: async () => ({}), subscribe: (fn) => { listeners.add(fn); return () => listeners.delete(fn); },
			updatePreferences: async (patch) => { saved.push(patch); if (refuse) throw new Error("offline"); },
		});
		facet.setup({
			shell, registerView: (spec) => { views.set(spec.id, spec); return () => {}; }, registerToolCard: none, registerTranscriptHeaderExt: none,
			registerComposerExt: none, registerPaletteAction: none, registerShortcutHelp: none,
		});
		const host = document.createElement("div");
		views.get("gui-transcript-detail-picker").render(host);
		const shown = () => host.querySelector("[data-preference-choice]").textContent;
		const pick = async (level) => {
			host.querySelector("[data-preference-choice]").click();
			[...host.querySelectorAll("[role=option]")].concat([...document.querySelectorAll("[role=option]")]).find((o) => o.textContent.startsWith(String(level))).click();
			await new Promise((r) => setTimeout(r));
		};
		expect(shown()).toContain("With thinking");
		await pick(4);
		expect([shown(), saved]).toEqual(["Every step ▾", [{ detail: 4 }]]);
		// Chosen on another page.
		shell.getState().preferences = { detail: 1 };
		for (const fn of listeners) fn();
		expect(shown()).toContain("Answers only");
		refuse = true;
		await pick(2);
		expect(shown()).toContain("Answers only");
	});

	test("Alt+D cycles the detail level on a Mac, where the key types another character; steps give the scroll back", async () => {
		const facet = (await import("./web.ts")).default;
		const views = new Map();
		const none = () => () => {};
		let keys;
		const shell = fakeShell({ activeSessionId: "s", messages: longTranscript(4) }, { pluginAssetUrl: () => "", apiFetch: async () => ({}) });
		facet.setup({
			shell, registerView: (spec) => { views.set(spec.id, spec); return () => {}; }, registerToolCard: none, registerTranscriptHeaderExt: none,
			registerComposerExt: (ext) => { keys = ext; return () => {}; }, registerPaletteAction: none, registerShortcutHelp: none,
		});
		const host = document.createElement("div");
		const close = views.get("gui-transcript-session").render(host, { shell, state: shell.getState() });
		const list = host.querySelector("[data-transcript-list]");
		Object.assign(list, { scrollHeight: 1000, clientHeight: 100, scrollTop: 250 });
		list.dispatchEvent(new Event("scroll"));
		host.querySelector("[data-transcript-activity]").click();
		list.scrollTop = 0; // What a browser does to a list taken out of the page.
		host.querySelector("[data-transcript-steps-back]").click();
		expect(list.scrollTop).toBe(250);
		expect(keys.onKeyDown(new Event("keydown", { altKey: true, key: "∂", code: "KeyD" }))).toBe(true);
		expect(host.querySelector("[data-transcript-thought-row]")).not.toBeNull();
		close();
	});
});

const over = () => Object.assign(new Error('active run "r" not found'), { status: 404 });

describe("messages sent while the agent works", () => {
	const working = { activeSessionId: "s", streaming: true, activeRunId: "r", messages: [] };

	test("one that finds its run just ended goes out as an ordinary message, once, when the page sees the end", async () => {
		const prompt = pending();
		const steer = pending();
		const shell = fakeShell(working, { sendPrompt: prompt.fn, steerRun: steer.fn });
		const composer = createSessionComposer({ shell });
		type(composer, "and this");
		send(composer);
		steer.calls[0].reject(over());
		await settle();
		// The page still shows the run: nothing goes out yet, and nothing is said to be wrong.
		expect([prompt.calls.length, composer.getValue(), composer.el.querySelector('[role="alert"]').hidden]).toEqual([0, "", true]);
		shell.emit({ streaming: false, activeRunId: null });
		shell.emit({ messages: [] });
		await settle();
		expect(prompt.calls.map((call) => call.args[0])).toEqual(["and this"]);
		expect([steer.calls.length, composer.getValue(), shell.listeners.size]).toEqual([1, "", 1]);
		composer.dispose();
	});

	test("one that finds another run in its place waits behind that one", async () => {
		const prompt = pending();
		const steer = pending();
		const shell = fakeShell(working, { sendPrompt: prompt.fn, steerRun: steer.fn });
		const composer = createSessionComposer({ shell });
		type(composer, "and this");
		send(composer);
		steer.calls[0].reject(over());
		await settle();
		shell.emit({ activeRunId: "r2" });
		await settle();
		expect(steer.calls.map((call) => call.args.slice(0, 2))).toEqual([["r", "and this"], ["r2", "and this"]]);
		expect(prompt.calls).toHaveLength(0);
		composer.dispose();
	});

	test("other errors, and a reader who leaves meanwhile, keep the text in its own conversation", async () => {
		const prompt = pending();
		const steer = pending();
		const shell = fakeShell(working, { sendPrompt: prompt.fn, steerRun: steer.fn });
		const composer = createSessionComposer({ shell });
		type(composer, "broken");
		send(composer);
		steer.calls[0].reject(Object.assign(new Error("server trouble"), { status: 500 }));
		await settle();
		expect([composer.getValue(), composer.el.querySelector('[role="alert"]').textContent]).toEqual(["broken", "server trouble"]);
		send(composer);
		steer.calls[1].reject(over());
		await settle();
		shell.emit({ activeSessionId: "other", streaming: false, activeRunId: null });
		await settle();
		expect([composer.getValue(), prompt.calls.length]).toEqual(["", 0]);
		shell.emit({ activeSessionId: "s" });
		expect(composer.getValue()).toBe("broken");
		composer.dispose();
	});

	test("they show below the run as they will be sent, and Edit and Cancel put them back in the field", async () => {
		const take = pending();
		const waiting = [
			{ id: "1", text: "first", prompt: "> quoted\n\nfirst", quote: { text: "quoted" }, attachments: [{ id: "f", name: "a.txt", path: "/a.txt", size: 3 }] },
			{ id: "2", text: "second", prompt: "second" },
		];
		const shell = fakeShell({ ...working, queued: waiting }, { takeQueued: take.fn, sendPrompt: () => {}, steerRun: () => {} });
		const view = createSessionView({ session: "s", conversation: "s", shell });
		const rows = () => view.listEl.querySelectorAll("[data-transcript-queued]");
		expect(rows().map((row) => [row.querySelector("blockquote")?.textContent, row.querySelector("[data-transcript-note]")?.textContent])).toEqual([
			["quoted", undefined], [undefined, "Queued (follow-up)"],
		]);
		type(view.composer, "draft");
		rows()[0].querySelector('[data-transcript-action="edit"]').click();
		expect(take.calls[0].args).toEqual(["1"]);
		shell.emit({ queued: waiting.slice(1) });
		take.calls[0].resolve([waiting[0]]);
		await settle();
		expect([view.composer.getValue(), view.composer.getAttachments().map((file) => file.id)]).toEqual(["first\ndraft", ["f"]]);
		expect(view.composer.el.querySelector("[data-composer-quote]").textContent).toContain("quoted");
		// The other one was sent before it could be taken.
		rows()[0].querySelector('[data-transcript-action="cancel"]').click();
		take.calls[1].resolve([]);
		await settle();
		expect([rows().length, view.composer.getValue()]).toEqual([0, "first\ndraft"]);
		expect(view.composer.el.querySelector('[role="alert"]').textContent).toContain("no longer queued");
		view.dispose();
	});

	test("what a stopped run left waiting comes back to the field in order, asked for once", async () => {
		const take = pending();
		const shell = fakeShell({ ...working, streaming: false, activeRunId: null }, { takeQueued: take.fn });
		const composer = createSessionComposer({ shell });
		type(composer, "draft");
		shell.emit({ returned: 2 });
		shell.emit({ messages: [] });
		expect(take.calls.map((call) => call.args)).toEqual([[]]);
		take.calls[0].resolve([{ id: "1", text: "first" }, { id: "2", text: "second" }]);
		await settle();
		expect([composer.getValue(), composer.el.querySelector('[role="alert"]').hidden]).toEqual(["first\nsecond\ndraft", true]);
		composer.dispose();
	});
});

test("what is written and not sent goes with the page when it loads again", async () => {
	const { createComposerDrafts } = await import("./composer-drafts.ts");
	const before = createComposerDrafts();
	const shell = fakeShell({ activeSessionId: "a", streaming: false, activeRunId: null, messages: [] }, { sendPrompt: () => {} });
	const composer = createSessionComposer({ shell, drafts: before });
	composer.el.querySelector("textarea").value = "half a thought";
	before.keep("b", { text: "other", files: [{ id: "1", name: "p.png", size: 1, status: "ready", path: "/p.png" }, { id: "2", name: "q.png", size: 1, status: "failed" }], failed: [], returned: [] });
	const after = createComposerDrafts();
	after.restore(before.pack());
	const again = createSessionComposer({ shell, drafts: after });
	expect(again.el.querySelector("textarea").value).toBe("half a thought");
	const other = after.take("b");
	expect([other.text, other.files.map((file) => file.name)]).toEqual(["other", ["p.png"]]);
	after.restore("not a draft");
	expect(after.take("a")).toBe(undefined);
});

test("thinking-level picker passes selected thinkingLevel to sendPrompt", async () => {
	const sent = [];
	const shell = fakeShell(
		{
			activeSessionId: "s1",
			streaming: false,
			activeRunId: null,
			messages: [],
			activeModel: "anthropic/claude-sonnet-4",
			models: [{ id: "anthropic/claude-sonnet-4", name: "Claude Sonnet 4", reasoning: true }],
		},
		{
			sendPrompt: async (prompt, opts) => {
				sent.push({ prompt, opts });
			},
		},
	);
	const composer = createSessionComposer({ shell });
	// Thinking level lives inside the model picker, not as a separate footer control.
	expect(composer.el.querySelector("[data-composer-thinking-picker]")).toBeNull();
	const modelPicker = composer.el.querySelector("[data-composer-model-picker]");
	expect(modelPicker).toBeTruthy();
	modelPicker.click();
	const menu = composer.el.querySelector("[data-composer-model-menu]");
	const high = menu.querySelector('[data-thinking-level="high"]');
	expect(high).toBeTruthy();
	high.click();
	expect(modelPicker.querySelector('[data-composer-thinking-badge="high"]')?.textContent).toContain("High");

	composer.textarea.value = "check reasoning";
	composer.textarea.dispatchEvent(new Event("input"));
	composer.textarea.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
	await Promise.resolve();
	expect(sent.length).toBe(1);
	expect(sent[0].opts.thinkingLevel).toBe("high");
	composer.dispose();
});

test("pasting a clipboard image attaches it through onUpload", async () => {
	const uploaded = [];
	const composer = createSessionComposer({
		onUpload: async (file) => {
			uploaded.push(file);
			return { id: "img-1", name: file.name, size: file.size, mime: file.type, path: `/tmp/${file.name}`, status: "ready" };
		},
	});
	const png = new File([new Uint8Array([137, 80, 78, 71])], "", { type: "image/png" });
	const pasteEv = new Event("paste", { cancelable: true });
	Object.defineProperty(pasteEv, "clipboardData", {
		value: {
			items: [{ kind: "file", type: "image/png", getAsFile: () => png }],
			files: [png],
			getData: () => "",
		},
	});
	composer.textarea.dispatchEvent(pasteEv);
	await new Promise((r) => setTimeout(r, 10));
	expect(pasteEv.defaultPrevented).toBe(true);
	expect(uploaded.length).toBe(1);
	expect(uploaded[0].type).toBe("image/png");
	expect(uploaded[0].name).toMatch(/^pasted-image-\d+\.png$/);
	expect(composer.getAttachments().length).toBe(1);
	composer.dispose();
});

test("pasting plain text without images leaves native text paste untouched", async () => {
	const uploaded = [];
	const composer = createSessionComposer({
		onUpload: async (file) => {
			uploaded.push(file);
			return { id: "img-2", name: file.name, size: file.size, mime: file.type, path: `/tmp/${file.name}`, status: "ready" };
		},
	});
	const pasteEv = new Event("paste", { cancelable: true });
	Object.defineProperty(pasteEv, "clipboardData", {
		value: {
			items: [{ kind: "string", type: "text/plain", getAsFile: () => null }],
			files: [],
			getData: (t) => (t === "text/plain" ? "hello clipboard" : ""),
		},
	});
	composer.textarea.dispatchEvent(pasteEv);
	await new Promise((r) => setTimeout(r, 10));
	expect(pasteEv.defaultPrevented).toBe(false);
	expect(uploaded.length).toBe(0);
	composer.dispose();
});

test("thinking-level picker hides for non-reasoning models and omits thinkingLevel on send", async () => {
	const sent = [];
	let listener = null;
	let state = {
		activeModel: "openai/gpt-4o-mini",
		models: [
			{ id: "openai/gpt-4o-mini", name: "GPT-4o mini", thinking: false },
			{ id: "anthropic/claude-sonnet-4", name: "Claude Sonnet 4", reasoning: true },
		],
	};
	const composer = createSessionComposer({
		shell: {
			getState: () => state,
			subscribe: (fn) => {
				listener = fn;
				return () => { listener = null; };
			},
			sendPrompt: async (prompt, opts) => {
				sent.push({ prompt, opts });
			},
		},
	});
	const modelPicker = composer.el.querySelector("[data-composer-model-picker]");
	const menu = composer.el.querySelector("[data-composer-model-menu]");
	expect(composer.el.querySelector("[data-composer-thinking-picker]")).toBeNull();
	modelPicker.click();
	expect(menu.querySelector("[data-composer-thinking-section]")).toBeNull();
	modelPicker.click();

	// Switch to a reasoning model: thinking section appears inside model picker and sends selected level.
	state = { ...state, activeModel: "anthropic/claude-sonnet-4" };
	listener?.(state);
	modelPicker.click();
	expect(menu.querySelector("[data-composer-thinking-section]")).toBeTruthy();
	const high = menu.querySelector('[data-thinking-level="high"]');
	high.click();

	composer.textarea.value = "reason deeply";
	composer.textarea.dispatchEvent(new Event("input"));
	composer.textarea.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
	await Promise.resolve();
	expect(sent.at(-1)?.opts?.thinkingLevel).toBe("high");

	// Switch back to non-reasoning model: thinking section disappears and stale thinkingLevel is not sent.
	state = { ...state, activeModel: "openai/gpt-4o-mini" };
	listener?.(state);
	modelPicker.click();
	expect(menu.querySelector("[data-composer-thinking-section]")).toBeNull();
	modelPicker.click();
	composer.textarea.value = "quick reply";
	composer.textarea.dispatchEvent(new Event("input"));
	composer.textarea.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
	await Promise.resolve();
	expect(sent.at(-1)?.opts?.thinkingLevel).toBeUndefined();
	composer.dispose();
});
