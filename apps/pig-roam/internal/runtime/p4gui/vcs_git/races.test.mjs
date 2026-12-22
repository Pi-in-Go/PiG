// SPDX-License-Identifier: MIT
// The git panes while answers arrive late, the workspace changes and controls are pressed twice; then every
// interleaving of refreshes, changes, file selections and workspace switches up to a bound, over the shipped panes.

import { beforeEach, describe, expect, test } from "bun:test";
import { createRequestLog, explore, instrumentDom, settle } from "../coding/test_support.mjs";
import { createMockShell, createTestDOM } from "../dom_test_helper.mjs";
import { createVcsGitApi } from "./api_client.ts";
import { renderChangesPane } from "./changes_pane.ts";
import { followWorkspace } from "./follow_workspace.ts";
import { renderWorktreesPane } from "./worktrees_pane.ts";

const file = (path, staged = false, status = "M") => ({ path, status, staged });
const patch = (path, line) =>
  `diff --git a/${path} b/${path}\n--- a/${path}\n+++ b/${path}\n@@ -1 +1 @@\n-old\n+${line}\n`;

function gitShell(cwd = "/w/a") {
  const log = createRequestLog();
  let state = { cwd };
  const subs = new Set();
  const shell = createMockShell({
    getState: () => state,
    setState(next) {
      state = { ...state, ...next };
      for (const fn of [...subs]) fn(state);
    },
    subscribe(fn) {
      subs.add(fn);
      return () => subs.delete(fn);
    },
    apiFetch(path, opts) {
      const url = new URL(path, "http://pig");
      return log.ask({
        route: url.pathname.replace("/api/workspace/", ""),
        method: opts?.method || "GET",
        body: opts?.body ? JSON.parse(opts.body) : null,
        cwd: opts?.body ? JSON.parse(opts.body).cwd : url.searchParams.get("cwd"),
        file: url.searchParams.get("file") || "",
      });
    },
  });
  const take = (route) => {
    const found = log.pending.find((p) => p.route === route);
    if (!found) throw new Error(`no ${route} request; pending: ${log.pending.map((p) => p.route).join(" ")}`);
    return found;
  };
  return { shell, log, take, subs };
}

describe("late answers in the git panes", () => {
  let host;
  let dom;
  beforeEach(() => {
    dom = instrumentDom(createTestDOM());
    host = document.createElement("div");
    document.body.appendChild(host);
  });

  const open = async (git, files, diff = "") => {
    const dispose = renderChangesPane(host, createVcsGitApi(git.shell));
    git.take("status").resolve({ cwd: "/w/a", branch: "main", dirty: true, files });
    await settle();
    git.take("diff").resolve({ diff });
    await settle();
    return dispose;
  };
  const viewer = () => host.querySelector("[data-gvg-diff-viewer]").textContent;

  test("the diff shown is of the file picked last", async () => {
    const git = gitShell();
    const dispose = await open(git, [file("a.ts"), file("b.ts")]);
    host.querySelector('[data-gvg-open-diff="a.ts"]').click();
    host.querySelector('[data-gvg-open-diff="b.ts"]').click();
    const [a, b] = git.log.pending;
    b.resolve({ diff: patch("b.ts", "in b") });
    await settle();
    a.resolve({ diff: patch("a.ts", "in a") });
    await settle();
    expect(viewer()).toContain("in b");
    expect(viewer()).not.toContain("in a");
    dispose();
  });

  test("another file's diff isn't shown under the picked one while it loads", async () => {
    const git = gitShell();
    const dispose = await open(git, [file("a.ts"), file("b.ts")], patch("a.ts", "in a"));
    host.querySelector('[data-gvg-open-diff="b.ts"]').click();
    host.querySelector('[data-gvg-discard="a.ts"]').click(); // any paint
    expect(host.querySelector("[data-gvg-diff-select]").value).toBe("b.ts");
    expect(viewer()).not.toContain("in a");
    dispose();
  });

  test("a refresh asked before a stage doesn't undo what the stage answered", async () => {
    const git = gitShell();
    const dispose = await open(git, [file("a.ts")]);
    host.querySelector("[data-gvg-refresh]").click();
    const stale = git.take("status");
    host.querySelector('[data-gvg-stage="a.ts"]').click();
    git.take("git/stage").resolve({ ok: true, status: { branch: "main", dirty: true, files: [file("a.ts", true)] } });
    await settle();
    stale.resolve({ branch: "main", dirty: true, files: [file("a.ts")] });
    await settle();
    expect(host.querySelector('[data-gvg-unstage="a.ts"]')).not.toBeNull();
    dispose();
  });

  test("a second press on a control kept from before sends nothing", async () => {
    const git = gitShell();
    const dispose = await open(git, [file("a.ts")]);
    host.querySelector('[data-gvg-discard="a.ts"]').click();
    const confirm = host.querySelector('[data-gvg-discard-confirm="a.ts"]');
    confirm.click();
    confirm.dispatchEvent(new Event("click"));
    expect(git.log.pending.filter((p) => p.route === "git/discard").length).toBe(1);
    dispose();
  });

  test("a stage that worked isn't called a failed Git operation when the diff after it fails", async () => {
    const git = gitShell();
    const dispose = await open(git, [file("a.ts")]);
    host.querySelector('[data-gvg-stage="a.ts"]').click();
    git.take("git/stage").resolve({ ok: true, status: { branch: "main", dirty: true, files: [file("a.ts", true)] } });
    await settle();
    git.take("diff").reject(new Error("diff timed out"));
    await settle();
    expect(host.textContent).toContain("Staged a.ts.");
    expect(viewer()).toContain("diff timed out");
    expect(host.querySelectorAll('[role="alert"]').length).toBe(1);
    dispose();
  });

  test("the commit message keeps its field and focus while a refresh answers", async () => {
    const git = gitShell();
    const dispose = await open(git, [file("a.ts")]);
    host.querySelector("[data-gvg-refresh]").click();
    const input = host.querySelector("[data-gvg-commit-input]");
    input.focus();
    input.value = "half a mess";
    input.dispatchEvent(new Event("input"));
    git.take("status").resolve({ branch: "main", dirty: true, files: [file("a.ts"), file("z.ts")] });
    await settle();
    git.take("diff").resolve({ diff: "" });
    await settle();
    expect(host.querySelector("[data-gvg-commit-input]") === input).toBe(true);
    expect(document.activeElement === input).toBe(true);
    expect(input.value).toBe("half a mess");
    expect(host.querySelector('[data-gvg-stage="z.ts"]')).not.toBeNull();
    dispose();
  });

  test("a refresh that changed nothing builds no file row and no diff line", async () => {
    const git = gitShell();
    const files = Array.from({ length: 300 }, (_, i) => file(`f${i}.ts`));
    const diff = patch("f0.ts", "x").repeat(200);
    const dispose = await open(git, files, diff);
    dom.reset();
    host.querySelector("[data-gvg-refresh]").click();
    git.take("status").resolve({ branch: "main", dirty: true, files: files.map((f) => ({ ...f })) });
    await settle();
    git.take("diff").resolve({ diff });
    await settle();
    console.log(`git changes refresh, 300 files, 200 patches, nothing changed: ${dom.created()} nodes created`);
    expect(dom.created()).toBeLessThan(120);
    dispose();
  });

  test("a file that left the changes is no longer the one whose diff is asked", async () => {
    const git = gitShell();
    const dispose = await open(git, [file("a.ts"), file("b.ts")]);
    host.querySelector('[data-gvg-open-diff="a.ts"]').click();
    git.take("diff").resolve({ diff: patch("a.ts", "in a") });
    await settle();
    host.querySelector("[data-gvg-refresh]").click();
    git.take("status").resolve({ branch: "main", dirty: true, files: [file("b.ts")] });
    await settle();
    expect(git.take("diff").file).toBe("");
    dispose();
  });

  test("a worktree list asked before one was created doesn't hide it", async () => {
    const git = gitShell();
    const dispose = renderWorktreesPane(host, createVcsGitApi(git.shell));
    git.take("status").resolve({ branch: "main", files: [] });
    await settle();
    const stale = git.take("worktrees");
    const input = host.querySelector("[data-gvg-wt-path]");
    input.value = "side";
    input.focus();
    input.dispatchEvent(new Event("input"));
    input.parentNode.dispatchEvent(new Event("submit", { cancelable: true }));
    git.log.pending.find((p) => p.method === "POST").resolve({ ok: true, path: "/w/side", worktrees: [{ path: "/w/a" }, { path: "/w/side" }] });
    await settle();
    stale.resolve({ worktrees: [{ path: "/w/a" }] });
    await settle();
    expect(host.querySelector('[data-gvg-wt-remove="/w/side"]')).not.toBeNull();
    dispose();
  });

  test("a workspace left and shown again takes no second change while its first runs", async () => {
    const git = gitShell("/w/a");
    const dispose = followWorkspace(host, git.shell, renderChangesPane);
    git.take("status").resolve({ branch: "main", dirty: true, files: [file("a.ts")] });
    await settle();
    host.querySelector('[data-gvg-stage="a.ts"]').click();
    git.shell.setState({ cwd: "/w/b" });
    git.shell.setState({ cwd: "/w/a" });
    expect(host.querySelector("[data-gvg-commit-input]").disabled).toBe(true);
    git.take("git/stage").resolve({ ok: true, status: { branch: "main", dirty: true, files: [file("a.ts", true)] } });
    await settle();
    git.log.pending.findLast((p) => p.route === "status").resolve({ branch: "main", dirty: true, files: [file("a.ts", true)] });
    await settle();
    expect(host.querySelector('[data-gvg-unstage="a.ts"]')).not.toBeNull();
    expect(host.querySelector("[data-gvg-commit-input]").disabled).toBe(false);
    dispose();
  });

  test("the pane follows the workspace, and a kept control of the old one changes nothing in the new", async () => {
    const git = gitShell("/w/a");
    const dispose = followWorkspace(host, git.shell, renderChangesPane);
    git.take("status").resolve({ branch: "main", dirty: true, files: [file("only-in-a.ts")] });
    await settle();
    git.take("diff").resolve({ diff: "" });
    await settle();
    const input = host.querySelector("[data-gvg-commit-input]");
    input.value = "message for a";
    input.dispatchEvent(new Event("input"));
    host.querySelector('[data-gvg-discard="only-in-a.ts"]').click();
    const confirm = host.querySelector('[data-gvg-discard-confirm="only-in-a.ts"]');
    git.shell.setState({ cwd: "/w/b" });
    expect(host.textContent).not.toContain("only-in-a.ts");
    confirm.click();
    expect(git.log.pending.filter((p) => p.method === "POST")).toEqual([]);
    expect(git.take("status").cwd).toBe("/w/b");
    expect(host.querySelector("[data-gvg-commit-input]").value).toBe("");
    git.shell.setState({ cwd: "/w/a" });
    expect(host.querySelector("[data-gvg-commit-input]").value).toBe("message for a");
    dispose();
    expect(git.subs.size).toBe(0);
  });
});

describe("git changes pane, every interleaving", () => {
  test.each([
    ["opening", 5],
    ["loaded", 6],
  ])("from a pane %s, it shows the selected workspace as last changed, and sends each change once to where it was asked", async (start, depth) => {
    // The server: per workspace, which of two files are staged or gone. It acts when a request is answered.
    const make = async () => {
      instrumentDom(createTestDOM());
      const host = document.createElement("div");
      document.body.appendChild(host);
      const git = gitShell("/w/a");
      const world = {
        host,
        git,
        repos: { "/w/a": { a: "changed", b: "changed" }, "/w/b": { a: "changed", b: "changed" } },
        sent: 0,
        asked: 0,
      };
      const ask = git.shell.apiFetch;
      git.shell.apiFetch = (path, opts) => {
        if (opts?.method === "POST") {
          world.sent += 1;
          const cwd = JSON.parse(opts.body).cwd;
          if (cwd !== world.cwd()) throw new Error(`a change for ${cwd} sent while ${world.cwd()} is shown`);
        }
        return ask(path, opts);
      };
      world.cwd = () => git.shell.getState().cwd;
      world.dispose = followWorkspace(host, git.shell, renderChangesPane);
      if (start === "loaded") {
        for (let i = 0; i < 2; i += 1) {
          stamp(world);
          await answer(world, 0, false);
          await settle();
        }
        stamp(world);
      }
      return world;
    };
    const filesOf = (cwd, repo) =>
      Object.entries(repo)
        .filter(([, s]) => s !== "gone")
        .map(([name, s]) => file(`${cwd}:${name}`, s === "staged"));
    const nameOf = (path) => path.split(":")[1];
    // What the server answers is fixed when it reads: a read answered late carries what was true when it was asked.
    const snapshot = (world, req) => {
      const repo = world.repos[req.cwd];
      return { branch: req.cwd, dirty: true, files: filesOf(req.cwd, repo) };
    };
    const stamp = (world) => {
      for (const req of world.git.log.pending) {
        if (req.seen) continue;
        req.seen = true;
        if (req.method === "GET") {
          req.answer =
            req.route === "status"
              ? snapshot(world, req)
              : { diff: patch(req.file || "all", `${req.cwd}|${req.file}|${JSON.stringify(world.repos[req.cwd])}`) };
        }
      }
    };
    const press = (world, selector) => {
      const control = world.host.querySelector(selector);
      if (!control || control.disabled) return;
      const before = world.sent;
      control.click();
      control.dispatchEvent(new Event("click")); // the press repeated on the same control
      if (world.sent > before) world.asked += 1;
    };
    const act = {
      refresh: (w) => press(w, "[data-gvg-refresh]"),
      stage: (w) => press(w, "[data-gvg-stage]"),
      unstage: (w) => press(w, "[data-gvg-unstage]"),
      discard: (w) => {
        const btn = w.host.querySelector("[data-gvg-discard]");
        if (!btn || btn.disabled) return;
        btn.click();
        press(w, "[data-gvg-discard-confirm]");
      },
      pick: (w) => {
        const select = w.host.querySelector("[data-gvg-diff-select]");
        const picks = w.host.querySelectorAll("[data-gvg-open-diff]").map((b) => b.getAttribute("data-gvg-open-diff"));
        if (!select || picks.length === 0) return;
        select.value = picks.find((p) => p !== select.value) || "";
        select.dispatchEvent(new Event("change"));
      },
      switch: (w) => w.git.shell.setState({ cwd: w.cwd() === "/w/a" ? "/w/b" : "/w/a" }),
    };
    const answer = async (world, i, fail) => {
      const req = world.git.log.pending[i];
      if (fail) {
        req.reject(new Error("refused"));
        return;
      }
      if (req.method === "GET") {
        req.resolve(req.answer);
        return;
      }
      const repo = world.repos[req.cwd];
      const name = nameOf(req.body.path);
      repo[name] = { "git/stage": "staged", "git/unstage": "changed", "git/discard": "gone" }[req.route];
      req.resolve({ ok: true, status: snapshot(world, req) });
    };

    const result = await explore({
      make,
      depth,
      actions(world) {
        const names = ["refresh", "stage", "discard", "pick", "switch"];
        if (world.host.querySelector("[data-gvg-unstage]")) names.push("unstage");
        world.git.log.pending.forEach((req, i) => {
          names.push(`answer ${i}`);
          if (req.method === "POST") names.push(`refuse ${i}`);
        });
        return names;
      },
      async apply(world, name) {
        stamp(world);
        if (act[name]) act[name](world);
        else {
          const [kind, i] = name.split(" ");
          await answer(world, Number(i), kind === "refuse");
        }
        await settle();
        stamp(world);
      },
      key: (world) =>
        JSON.stringify([
          world.cwd(),
          world.repos,
          world.host.textContent,
          world.host.querySelector("[data-gvg-diff-select]")?.value,
          world.host.querySelector("[data-gvg-refresh]")?.disabled,
          world.git.log.pending.map((p) => [p.route, p.cwd, p.file, p.body, p.answer]),
        ]),
      check(world) {
        const cwd = world.cwd();
        const other = cwd === "/w/a" ? "/w/b" : "/w/a";
        const text = world.host.textContent;
        // Nothing of the other workspace shows: no branch, no file, no diff.
        if (text.includes(other)) throw new Error(`${other} shows in ${cwd}`);
        if (world.sent !== world.asked) throw new Error(`${world.sent} changes sent for ${world.asked} presses`);
        const posts = world.git.log.pending.filter((p) => p.method === "POST" && p.cwd === cwd);
        if (posts.length > 1) throw new Error("two changes at once in one workspace");
        // The diff shown is of the file picked.
        const picked = world.host.querySelector("[data-gvg-diff-select]")?.value ?? "";
        const line = world.host.querySelector('[data-gvg-line-kind="add"]')?.textContent;
        if (line && !line.includes(`${cwd}|${picked}|`)) throw new Error(`diff ${line} under ${picked}`);
        // With nothing out, the rows are the repository's.
        if (world.git.log.pending.filter((p) => p.cwd === cwd).length === 0) {
          const shown = world.host
            .querySelectorAll("[data-gvg-file-path]")
            .map((n) => `${n.getAttribute("data-gvg-file-path")} ${n.getAttribute("data-gvg-file-group")}`)
            .sort();
          const want = filesOf(cwd, world.repos[cwd])
            .map((f) => `${f.path} ${f.staged ? "staged" : "unstaged"}`)
            .sort();
          if (shown.join() !== want.join()) throw new Error(`shows ${shown} for ${want}`);
          const repo = JSON.stringify(world.repos[cwd]);
          if (line && !line.includes(repo)) throw new Error(`stale diff ${line} for ${repo}`);
        }
      },
    });
    console.log(`git changes pane, ${start}: ${result.states} states, ${result.transitions} transitions, depth ${depth}`);
    expect(result.states).toBeGreaterThan(300);
  }, 60_000);
});
