// SPDX-License-Identifier: MIT
import { beforeEach, describe, expect, test } from "bun:test";
import { installDOM, pending, settle } from "../transcript/test_support.mjs";
import { LocationPickerView } from "./location-picker.ts";
import { mountNotesSection, mountSessionsSection, mountToolsSection } from "./panel.ts";

beforeEach(() => {
	installDOM();
});

const slowShell = () => {
	const api = pending();
	const waiting = (method, path) => api.calls.filter((call) =>
		!call.done && (call.args[1]?.method ?? "GET") === method && call.args[0].startsWith(path));
	const answer = async (method, path, value, at = 0) => {
		const call = waiting(method, path)[at];
		call.done = true;
		if (value instanceof Error) call.reject(value);
		else call.resolve(value);
		await settle();
	};
	return { shell: { apiFetch: api.fn, getState: () => ({}) }, waiting, answer };
};
const page = (...texts) => ({ rows: texts.map((text) => ({ note: text, text })), moreAfter: true, next: "n", canWrite: true });

describe("notes", () => {
	const mount = async () => {
		const world = slowShell();
		const root = document.createElement("div");
		mountNotesSection(root, world.shell);
		await world.answer("GET", "/api/notes/notebooks", { notebooks: [{ thing: "A", name: "A" }, { thing: "B", name: "B" }], mayMake: true });
		const q = (selector) => root.querySelector(selector);
		const texts = () => [...root.querySelectorAll("[data-note-text]")].map((el) => el.textContent);
		const pick = (id) => {
			const select = q("[data-notes-notebook-select]");
			select.value = id;
			select.dispatchEvent(new Event("change"));
		};
		return { ...world, root, q, texts, pick };
	};
	const typeIn = (field, text) => {
		field.value = text;
		field.dispatchEvent(new Event("input"));
	};

	test("a slow notebook's notes never show under the one picked after it", async () => {
		const { answer, pick, texts } = await mount();
		pick("B");
		await answer("GET", "/api/notes?notebook=B", page("b1"));
		await answer("GET", "/api/notes?notebook=A", page("a1"));
		expect(texts()).toEqual(["b1"]);
	});

	test("clicking More twice adds the next page once", async () => {
		const { answer, waiting, q, texts } = await mount();
		await answer("GET", "/api/notes?", page("a1"));
		q("[data-notes-more]").click();
		q("[data-notes-more]").click();
		while (waiting("GET", "/api/notes?").length) await answer("GET", "/api/notes?", page("a2"));
		expect(texts()).toEqual(["a1", "a2"]);
	});

	test("a note that could not be added or saved is still there to send again", async () => {
		const { answer, q } = await mount();
		await answer("GET", "/api/notes?", page("a1"));
		typeIn(q("[data-notes-add-input]"), "my note");
		q("[data-notes-add-form]").dispatchEvent(new Event("submit", { cancelable: true }));
		await answer("POST", "/api/notes", new Error("offline"));
		expect(q("[data-notes-add-input]").value).toBe("my note");
		expect(q("[data-notes-add-btn]").disabled).toBe(false);
		q("[data-note-edit]").click();
		typeIn(q("[data-note-edit-input]"), "rewritten");
		q("[data-note-save]").click();
		await answer("PATCH", "/api/notes", new Error("offline"));
		expect(q("[data-note-edit-input]").value).toBe("rewritten");
	});

	test("a draft and an edit under way survive another action's reload, with the focus", async () => {
		const { answer, q } = await mount();
		await answer("GET", "/api/notes?", page("a1", "a2"));
		q('[data-note-remove="a2"]').click();
		q("[data-note-edit]").click();
		typeIn(q("[data-note-edit-input]"), "half an edit");
		typeIn(q("[data-notes-add-input]"), "half a note");
		q("[data-notes-add-input]").focus();
		await answer("DELETE", "/api/notes", {});
		await answer("GET", "/api/notes?", page("a1"));
		expect(q("[data-notes-add-input]").value).toBe("half a note");
		expect(q("[data-note-edit-input]").value).toBe("half an edit");
		expect(document.activeElement).toBe(q("[data-notes-add-input]"));
	});

	test("a notebook is created once", async () => {
		const world = slowShell();
		const root = document.createElement("div");
		mountNotesSection(root, world.shell);
		await world.answer("GET", "/api/notes/notebooks", { notebooks: [], mayMake: true });
		const form = root.querySelector("[data-notes-create-notebook]");
		form.querySelector("input").value = "Plans";
		form.querySelector("button").click();
		form.querySelector("button").click();
		expect(world.waiting("POST", "/api/notes/notebooks").length).toBe(1);
	});
});

describe("sessions and tools", () => {
	test("a tool switch keeps the focus while it is saved", async () => {
		const { shell, answer } = slowShell();
		const root = document.createElement("div");
		mountToolsSection(root, shell);
		await answer("GET", "/api/tools", {});
		const input = () => root.querySelector('[data-tools-switch-input="write"]');
		input().focus();
		input().dispatchEvent(new Event("change"));
		await answer("PUT", "/api/tools", { ticks: { read: true, write: false, edit: true, bash: true } });
		expect(document.activeElement).toBe(input());
	});

	test("a refused folder shows the error without an unhandled rejection, and picks apply in order", async () => {
		const { shell, answer, waiting } = slowShell();
		const root = document.createElement("div");
		mountSessionsSection(root, shell);
		await answer("GET", "/api/sessions/defaults", {});
		await answer("GET", "/api/workspace/recent", { cwd: "/w/here", recent: [{ path: "/w/one" }, { path: "/w/two" }] });
		for (const path of ["/api/providers/detected", "/api/models", "/api/providers"]) await answer("GET", path, {});
		const pick = (folder) => {
			const trigger = root.querySelector(".snt-loc-pill");
			trigger.click();
			const row = [...trigger.parentNode.querySelectorAll("button")].find((el) => el.textContent.includes(folder));
			row.click();
		};
		const unhandled = [];
		const note = (err) => unhandled.push(err);
		process.on("unhandledRejection", note);
		pick("one");
		await answer("POST", "/api/workspace/select", new Error("no such folder"));
		await new Promise((resolve) => setTimeout(resolve, 5));
		process.off("unhandledRejection", note);
		expect(unhandled).toEqual([]);
		expect(root.textContent).toContain("no such folder");
		pick("one");
		pick("two");
		expect(waiting("POST", "/api/workspace/select").length).toBe(1);
		await answer("POST", "/api/workspace/select", {});
		await answer("POST", "/api/workspace/select", {});
		expect(root.querySelector(".snt-loc-pill").textContent).toContain("two");
	});

	test("closing the location picker gives the focus back to its button", () => {
		const view = LocationPickerView({ look: "pill", value: null, machines: [], onChange: () => {} });
		const trigger = view.querySelector("[data-sessions-location]");
		trigger.click();
		view.querySelector("[data-sessions-location-close]").focus();
		view.dispatchEvent(new Event("keydown", { key: "Escape" }));
		expect(view.querySelector("[data-sessions-location-popup]")).toBeNull();
		expect(document.activeElement).toBe(trigger);
	});
});
