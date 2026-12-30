// SPDX-License-Identifier: MIT
// Explicit-state check of the shipped subagents panel against a small server: every order of clicks, request handling
// and answers up to the stated depth is explored; nothing is claimed beyond it.
import { expect, test } from "bun:test";
import { explore, installDOM } from "../transcript/test_support.mjs";
import { createSubagentsPanel } from "./subagents-bar.ts";

const must = (ok, invariant) => {
	if (!ok) throw new Error(`broken invariant: ${invariant}`);
};

test("the panel converges on the server's runs whatever the order of answers", async () => {
	installDOM();
	const create = () => {
		const server = { status: "running", archived: false };
		const requests = [];
		const world = { server, requests, refreshes: 0, changes: 0, disposed: false, listed: false };
		// A request is handled at one moment and answered at a later one.
		const apiFetch = (path) => path === "/api/workers"
			? Promise.resolve({ activeWorkers: 0 })
			: new Promise((resolve, reject) => requests.push({ kind: path === "/api/runs" ? "runs" : path.endsWith("/archive") ? "archive" : "stop", at: world.changes, turn: world.refreshes, resolve, reject }));
		world.panel = createSubagentsPanel({ shell: { apiFetch, getState: () => ({}) } });
		return world;
	};
	const button = (w, name) => w.panel.element.querySelector(`[data-subagents-${name}]`);
	const handle = (w, request) => {
		if (request.kind === "runs") request.answer = { runs: [{ id: "r", title: "r", conversationId: "c", status: w.server.status }] };
		else if (request.kind === "archive") { w.server.archived = !w.server.archived; request.answer = { ok: true }; }
		else {
			const live = w.server.status === "running";
			if (live) w.server.status = "stopped";
			else w.missed = true;
			request.answer = { ok: true, stopped: live ? 1 : 0 };
		}
	};
	const result = await explore({
		create, depth: 9,
		events: (w) => {
			const { panel, requests } = w;
			if (w.disposed) return requests.flatMap((r, i) => [r.answer ? `answer ${i}` : `handle ${i}`]);
			return [
				...(w.refreshes < 2 ? ["refresh"] : []),
				...["stop", "archive-row", "restore"].filter((name) => button(w, name)),
				...(panel.element.querySelector('[data-subagents-archived-fold][aria-expanded="false"]') && w.listed ? ["unfold"] : []),
				...requests.flatMap((r, i) => [r.answer ? `answer ${i}` : `handle ${i}`, `fail ${i}`]),
				...(w.server.status === "running" && w.listed ? ["finish"] : []),
				"dispose",
			];
		},
		apply: (w, event) => {
			const [name, at] = event.split(" ");
			const request = w.requests[Number(at)];
			w.before = w.panel.element.textContent;
			w.quiet = w.disposed;
			if (name === "refresh") { w.refreshes++; void w.panel.refresh(); }
			else if (name === "unfold") button(w, "archived-fold").click();
			else if (name === "finish") w.server.status = "done";
			else if (name === "dispose") { w.disposed = true; w.panel.dispose(); }
			else if (name === "handle") handle(w, request);
			else if (name === "answer" || name === "fail") {
				w.requests.splice(Number(at), 1);
				if (name === "fail") { w.failed = true; request.reject(new Error("offline")); }
				else {
					if (request.kind === "runs") w.listed ||= request.turn === w.refreshes;
					else if (request.answer.stopped !== 0) w.changes++;
					if (request.kind === "stop" && request.answer.stopped) w.stopSeen = true;
					request.resolve(request.answer);
				}
			} else button(w, name).click();
		},
		key: (w) => JSON.stringify([w.server, w.requests.map((r) => [r.kind, r.answer, r.at === w.changes, r.turn === w.refreshes]), w.refreshes, w.panel.element.textContent, w.disposed, w.listed, w.stopSeen, w.failed, w.missed]),
		check: (w) => {
			const { panel, requests } = w;
			if (w.quiet) return must(panel.element.textContent === w.before, "a closed panel does not change");
			for (const kind of ["stop", "archive"]) must(requests.filter((r) => r.kind === kind).length <= 1, `one ${kind} is under way`);
			if (w.stopSeen) must(!panel.element.querySelector('[data-subagents-state="busy"]'), "a stopped run is never shown running again");
			if (!w.failed && !w.missed) must(panel.element.querySelector("[role=alert]").textContent === "", "no error without a failure");
			if (requests.length || w.failed || !w.listed) return;
			const row = panel.element.querySelector("[data-subagents-rows]")?.querySelector("[data-subagents-row]");
			must(Boolean(row) === !w.server.archived, "the archive mark is the server's once every answer is in");
		},
		destroy: (w) => w.panel.dispose(),
	});
	console.log(`subagents panel: ${result.states} states, ${result.transitions} transitions, exhaustive up to 9 events`);
	expect(result.states).toBeGreaterThan(300);
}, 60_000);
