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
