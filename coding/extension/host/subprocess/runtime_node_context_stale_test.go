package subprocess

import (
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"testing"
)

// Pi's ExtensionContext guards every member with runner.assertActive(): the getters (ui, mode, hasUI, cwd, sessionManager, modelRegistry, model, scopedModels, thinkingLevel, signal) and the methods (isIdle, isProjectTrusted, abort, hasPendingMessages, shutdown, getContextUsage, compact, getSystemPrompt) in runner.ts:868-960, the command context's methods in runner.ts:981-1016.
// A guarded member throws the runner's stale message synchronously, also when read through a per-request context, which forwards to the live one (runner.ts:982-988).
func TestNodeContextMembersThrowOnceTheRuntimeIsStale(t *testing.T) {
	path, err := filepath.Abs("runtime-node/runtime.mjs")
	if err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`
import assert from "node:assert/strict";
import { Runtime, addCommandContextMembers, requestSignal } from %q;
const runtime = new Runtime("/ext/stale.mjs");
const controller = new AbortController();
const request = runtime.createRequestContext(controller);
assert.equal(Object.getPrototypeOf(request), Object.getPrototypeOf(runtime.ctx));
assert.deepEqual(Object.keys(request), Object.keys(runtime.ctx));
assert.equal(request[requestSignal], controller.signal);
assert.deepEqual(Object.getOwnPropertyDescriptor(request, requestSignal), {
  value: controller.signal, enumerable: false, configurable: false, writable: false,
});
const { getSystemPrompt } = request;
assert.equal(getSystemPrompt(), runtime.ctx.getSystemPrompt());
delete request.isIdle;
const next = runtime.createRequestContext(new AbortController());
const mode = Object.getOwnPropertyDescriptor(request, "mode");
assert.equal(mode.enumerable, true);
assert.equal(mode.configurable, true);
assert.equal(mode.set, undefined);
assert.equal(mode.get(), runtime.ctx.mode);
runtime.contextValues.mode = "rpc";
assert.equal(mode.get.call({mode:"print"}), "rpc");
assert.equal(next.mode, "rpc");
Object.defineProperty(request, "mode", {value: "local"});
assert.equal(next.mode, runtime.ctx.mode);
assert.equal(request.mode, "local");
assert.equal(typeof next.isIdle, "function");
assert.notEqual(next[requestSignal], controller.signal);
const run = new AbortController();
runtime.runSignal = {controller: run};
assert.equal(next.signal, run.signal);
controller.abort();
assert.equal(request[requestSignal].aborted, true);
assert.equal(request.signal.aborted, false);
assert.equal(next[requestSignal].aborted, false);
runtime.runSignal = undefined;
assert.equal(request.signal, undefined);
const base = runtime.exposeContext();
base.extra = "one";
let reads = 0;
Object.defineProperty(base, "dynamic", {
  enumerable: true,
  get() { reads++; assert.equal(this, base); return this.extra; },
});
const exposed = runtime.createRequestContext(controller);
base.extra = "two";
assert.equal(exposed.extra, "two");
assert.equal(reads, 0);
assert.equal(Object.getOwnPropertyDescriptor(exposed, "dynamic").get.call({}), "two");
assert.equal(reads, 1);
base.extraMethod = () => "late";
assert.equal(exposed.extraMethod, undefined);
const withMethod = runtime.createRequestContext(controller);
assert.equal(withMethod.extraMethod(), "late");
base.extraMethod = () => "changed";
assert.equal(withMethod.extraMethod(), "late");
withMethod.extraMethod = () => "local";
assert.equal(runtime.createRequestContext(controller).extraMethod(), "changed");
Object.defineProperty(base, "__proto__", {value: "own", enumerable: true});
const extended = runtime.createRequestContext(controller);
assert.equal(Object.getPrototypeOf(extended), Object.getPrototypeOf(base));
assert.equal(extended.__proto__, "own");
// The session-replacing members exist on a command context only (D617).
addCommandContextMembers(runtime.ctx, runtime.ctx);
addCommandContextMembers(next, runtime.ctx);
const getters = ["ui", "mode", "hasUI", "cwd", "sessionManager", "modelRegistry", "model", "scopedModels", "thinkingLevel", "signal"];
const methods = ["isIdle", "isProjectTrusted", "abort", "hasPendingMessages", "shutdown", "getContextUsage", "compact", "getSystemPrompt",
  "getSystemPromptOptions", "waitForIdle", "newSession", "fork", "navigateTree", "switchSession", "reload"];
addCommandContextMembers(exposed, runtime.ctx);
const contexts = { base: runtime.ctx, request: next, exposed };

// An active runtime answers every member.
for (const [name, ctx] of Object.entries(contexts)) {
  for (const getter of getters) assert.doesNotThrow(() => ctx[getter], name + "." + getter);
}

const stale = "This extension ctx is stale after session replacement or reload.";
runtime.extensionRuntime.invalidate(stale);
const failures = [];
for (const [name, ctx] of Object.entries(contexts)) {
  for (const getter of getters) {
    try { ctx[getter]; failures.push(name + "." + getter + " did not throw"); } catch (error) { if (error.message !== stale) failures.push(name + "." + getter + " threw " + error.message); }
  }
  for (const method of methods) {
    try { const value = ctx[method](); if (value?.catch) value.catch(() => {}); failures.push(name + "." + method + "() did not throw synchronously"); } catch (error) { if (error.message !== stale) failures.push(name + "." + method + "() threw " + error.message); }
  }
}
assert.deepEqual(failures, []);
`, (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String())
	if output, err := exec.CommandContext(t.Context(), "node", "--input-type=module", "--eval", script).CombinedOutput(); err != nil {
		t.Fatalf("stale ctx members: %v\n%s", err, output)
	}
}
