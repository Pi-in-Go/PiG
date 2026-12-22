// SPDX-License-Identifier: MIT
import { beforeEach, describe, expect, mock, test } from "bun:test";
mock.module("@pig-roam/app/v1/web", () => ({ defineFacet: (setup) => ({ setup }) }));
import { fakeShell, installDOM, pending, settle } from "../transcript/test_support.mjs";
import { createControlPanel } from "./control-cards.ts";
import { createEnvironmentsPanel } from "./environments-panel.ts";
import { createHostBridgePanel } from "./host-bridge-panel.ts";
import { createSubagentsPanel } from "./subagents-bar.ts";

beforeEach(() => {
	installDOM();
});

const run = (id, status = "running") => ({ id, title: id, conversationId: `conv-${id}`, status });
/** A shell whose requests wait: `take(path)` answers the oldest one to `path`. */
const slowShell = (state = {}, methods = {}) => {
	const api = pending();
	const shell = fakeShell(state, { apiFetch: api.fn, ...methods });
	shell.setState = (patch) => shell.emit(patch);
	const waiting = (path) => api.calls.filter((call) => call.args[0].startsWith(path) && !call.done);
	const answer = async (path, value, at = 0) => {
		const call = waiting(path)[at];
		call.done = true;
		if (value instanceof Error) call.reject(value);
		else call.resolve(value);
		await settle();
	};
	return { shell, waiting, answer };
};
const states = (panel) => [...panel.element.querySelectorAll("[data-subagents-state]")].map((el) => el.dataset.subagentsState);

describe("subagents panel", () => {
	const loaded = async (runs) => {
		const world = slowShell();
		const panel = createSubagentsPanel({ shell: world.shell });
		const refresh = async (rows) => {
			void panel.refresh();
			await world.answer("/api/runs", { runs: rows });
			await world.answer("/api/workers", { activeWorkers: 0 });
		};
		await refresh(runs);
		return { ...world, panel, refresh, q: (selector) => panel.element.querySelector(selector) };
	};

	test("clicking Stop twice stops once and reports no error", async () => {
		const { waiting, answer, q, panel } = await loaded([run("a")]);
		q("[data-subagents-stop]").click();
		q("[data-subagents-stop]").click();
		expect(waiting("/api/chat/stop").length).toBe(1);
		await answer("/api/chat/stop", { ok: true, stopped: 1 });
		expect(states(panel)).toEqual(["stopped"]);
		expect(q("[role=alert]").textContent).toBe("");
	});

	test("a refresh that began before a stop does not bring the run back", async () => {
		const { waiting, answer, q, panel } = await loaded([run("a")]);
		void panel.refresh();
		q("[data-subagents-stop]").click();
		await answer("/api/chat/stop", { ok: true, stopped: 1 });
		await answer("/api/runs", { runs: [run("a")] });
		await answer("/api/workers", { activeWorkers: 1 });
		expect(states(panel)).toEqual(["stopped"]);
		// The list is asked for again, so it does not stay behind either.
		expect(waiting("/api/runs").length).toBe(1);
	});

	test("an archived agent stays archived after a refresh, which does not report it", async () => {
		const { answer, q, refresh } = await loaded([run("a", "done"), run("b", "done")]);
		q('[data-subagents-archive-row="a"]').click();
		await answer("/api/durable/conversations/conv-a/archive", { ok: true });
		await refresh([run("a", "done"), run("b", "done")]);
		expect(q('[data-subagents-row="a"]')).toBeNull();
		expect(q("[data-subagents-archived-fold]").textContent).toContain("(1)");
	});

	test("a refresh leaves the focus on the same agent and in the filter", async () => {
		const names = Array.from({ length: 10 }, (_, i) => run(`agent-${i}`, "done"));
		const { q, refresh } = await loaded(names);
		q('[data-subagents-focus="agent-3"]').focus();
		await refresh(names);
		expect(document.activeElement?.dataset.subagentsFocus).toBe("agent-3");
		const filter = q("[data-subagents-filter]");
		filter.focus();
		filter.value = "agent";
		filter.selectionStart = 2;
		await refresh(names);
		expect(document.activeElement).toBe(q("[data-subagents-filter]"));
	});
});

describe("other panels", () => {
	test("Restart is asked for once at a time", async () => {
		const { shell, waiting } = slowShell();
		const panel = createControlPanel(shell);
		panel.element.querySelector("[data-control-restart]").click();
		panel.element.querySelector("[data-control-restart]").click();
		expect(waiting("/api/runtime/stop").length).toBe(1);
	});

	test("the selected machine is named, and an older answer does not replace a newer one", async () => {
		const { shell, answer } = slowShell({ selectedMachineId: "h1" });
		const panel = createEnvironmentsPanel(shell);
		void panel.refresh();
		void panel.refresh();
		for (const path of ["/api/p4/environments", "/api/p4/ssh"]) for (const at of [1, 0]) await answer(path, { targets: [] }, at);
		await answer("/api/ssh/hosts", { hosts: [{ id: "h1", alias: "new-name" }] }, 1);
		await answer("/api/ssh/hosts", { hosts: [{ id: "h1", alias: "old-name" }] }, 0);
		expect(panel.element.querySelector("[data-environments-selected]").textContent).toContain("Selected: new-name");
	});

	test("a refresh keeps the route being typed, and a sign-in is revoked once", async () => {
		const { shell, waiting, answer } = slowShell();
		const panel = createHostBridgePanel(shell);
		const spec = { safeAreaProperties: [], routeKeyProbe: "/old", routeKeyValid: true };
		const input = () => panel.element.querySelector("[data-host-bridge-probe-input]");
		void panel.refresh("/old");
		input().focus();
		input().value = "/typed";
		input().dispatchEvent(new Event("input"));
		await answer("/api/p4/host-bridge", spec);
		await answer("/api/me/sign-ins", { rows: [{ id: "s1", label: "one" }] });
		expect(input().value).toBe("/typed");
		expect(document.activeElement).toBe(input());
		panel.element.querySelector("[data-signin-revoke]").click();
		panel.element.querySelector("[data-signin-revoke]").click();
		expect(waiting("/api/me/sign-ins/s1").length).toBe(1);
	});
});

describe("facet", () => {
	const mount = async (shell) => {
		const facet = (await import("./web.ts")).default;
		const parts = { views: new Map(), actions: new Map(), tabs: [] };
		facet.setup({
			shell,
			registerView: (spec) => { parts.views.set(spec.id, spec); return () => {}; },
			registerCodingInspectorTab: (spec) => { parts.tabs.push(spec); return () => {}; },
			registerPaletteAction: (spec) => { parts.actions.set(spec.id, spec); return () => {}; },
		});
		return parts;
	};

	test("opening an agent never names its conversation before the shell starts loading it", async () => {
		const seen = [];
		const { shell, answer } = slowShell({ activeSessionId: null }, {
			selectDurableConversation: async (id) => shell.emit({ activeDurableId: id, activeSessionId: id, loadingSession: true }),
		});
		shell.subscribe((state) => seen.push([state.activeDurableId, Boolean(state.loadingSession)]));
		const { views } = await mount(shell);
		const host = document.createElement("div");
		views.get("gui-subagents-ops.subagents").render(host);
		await answer("/api/runs", { runs: [run("a")] });
		await answer("/api/workers", { activeWorkers: 1 });
		host.querySelector("[data-subagents-focus]").click();
		await settle();
		expect(seen.filter(([id, loading]) => id === "conv-a" && !loading)).toEqual([]);
		expect(shell.getState().activeDurableId).toBe("conv-a");
	});

	test("a palette action switches the workspace that is already open", async () => {
		const { shell } = slowShell();
		const { tabs, actions } = await mount(shell);
		const host = document.createElement("div");
		tabs[0].render(host);
		actions.get("gui-subagents-ops.open-environments").run();
		expect(host.querySelector("[data-environments-panel]")).not.toBeNull();
	});
});
