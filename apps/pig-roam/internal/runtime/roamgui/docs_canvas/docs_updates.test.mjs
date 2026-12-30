// SPDX-License-Identifier: MIT
import { afterEach, beforeEach, expect, test } from "bun:test";
import { installDOM, pending, settle } from "../transcript/test_support.mjs";
import { openDocument, renderDocsViewer } from "./docs_viewer.ts";

beforeEach(() => {
	installDOM();
});

const mounted = [];
afterEach(() => mounted.splice(0).forEach((dispose) => dispose()));

const mount = () => {
	const index = pending();
	const read = pending();
	const root = document.createElement("div");
	const dispose = renderDocsViewer(root, {
		api: { indexFiles: index.fn, readWorkspaceFile: read.fn, listSkills: async () => ({ skills: [] }), listRecentWorkspaces: async () => ({ cwd: "", recent: [] }) },
	});
	mounted.push(dispose);
	const list = async (at, ...paths) => {
		index.calls[at].resolve({ files: paths.map((path) => ({ path, kind: "file" })) });
		await settle();
	};
	const land = async (at) => {
		const path = read.calls[at].args[0];
		read.calls[at].resolve({ path, size: 4, content: `text of ${path}` });
		await settle();
	};
	return { root, index, read, list, land, refresh: () => root.querySelector("[data-gdoc-action=refresh-docs]").click() };
};

test("Refresh while a document loads still shows the document", async () => {
	const { root, read, list, land, refresh } = mount();
	await list(0, "a.md");
	expect(read.calls.length).toBe(1);
	refresh();
	await land(0);
	expect(root.textContent).toContain("text of a.md");
	await list(1, "a.md", "b.md");
	expect(root.querySelector('[data-gdoc-doc="b.md"]')).not.toBeNull();
	expect(read.calls.length).toBe(1);
});

test("opening a document during a Refresh keeps the new list and the focus on the row", async () => {
	const { root, list, land, refresh } = mount();
	await list(0, "a.md", "b.md");
	await land(0);
	refresh();
	const row = root.querySelector('[data-gdoc-doc="b.md"]');
	row.focus();
	row.click();
	await list(1, "a.md", "b.md", "c.md");
	await land(1);
	expect(root.textContent).toContain("text of b.md");
	expect(root.querySelector('[data-gdoc-doc="c.md"]')).not.toBeNull();
	expect(document.activeElement?.dataset.gdocDoc).toBe("b.md");
});

test("a document asked for before the viewer is drawn, and one asked for while it stands, are the ones shown", async () => {
	openDocument("deep/b.md");
	const { root, read, list, land } = mount();
	await list(0, "a.md", "deep/b.md");
	await land(0);
	expect(read.calls.map((call) => call.args[0])).toEqual(["deep/b.md"]);
	expect(root.textContent).toContain("text of deep/b.md");
	openDocument("a.md");
	await land(1);
	expect(root.textContent).toContain("text of a.md");
});
