package subprocess_test

import (
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"testing"
)

// Pi's base autocomplete provider is synchronous: the Promise jobs of a read
// type "/arm" open or update the slash-command menu before the next read, so
// Enter or alt+enter cannot accept an earlier prefix's list. The extension
// editor runs in another process, where its provider call crosses to the host;
// the editor must not acknowledge the key until that native slash-name query
// has settled and its menu is applied, or the next key (an Enter merged with
// its Escape by the pty) accepts the stale "/" list's first row, /settings,
// and opens the settings menu instead of running /arm.
func TestNodeEditorHoldsAKeyUntilItsSlashCommandMenuSettles(t *testing.T) {
	abs := func(rel string) string {
		path, err := filepath.Abs(rel)
		if err != nil {
			t.Fatal(err)
		}
		return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
	}
	script := fmt.Sprintf(`
import assert from "node:assert/strict";
const { Runtime } = await import(%q);
const pigAgent = await import(%q);
const piKeybindings = await import(%q);
const definitions = {};
for (const [id, definition] of Object.entries(piKeybindings.KEYBINDINGS)) {
  definitions[id] = { defaultKeys: [definition.defaultKeys].flat(), description: definition.description };
}
const runtime = new Runtime("/ext/editor.mjs");
runtime.ready = { width: 80, height: 24, cwd: process.cwd() };
const sent = [];
runtime.notify = (method, args) => sent.push({ method, args });
runtime.fireAndForget = () => {};
const commands = ["settings", "model", "arm"];
function suggestFor(lines, cursorLine, cursorCol) {
  const line = lines[cursorLine] ?? "";
  const before = line.slice(0, cursorCol).trimStart();
  if (!before.startsWith("/") || before.includes(" ")) return null;
  const q = before.slice(1).toLowerCase();
  const items = commands.filter((command) => {
    let at = 0;
    for (const ch of q) {
      at = command.indexOf(ch, at);
      if (at < 0) return false;
      at++;
    }
    return true;
  }).map((command) => ({ value: command, label: command, description: "" }));
  return items.length ? { items, prefix: before } : null;
}
const pending = [];
runtime.call = (method, args) => {
  assert.equal(method, "ui.autocomplete.invoke");
  assert.equal(args.operation, "getSuggestions");
  return new Promise((resolve) => {
    pending.push({ args, resolve: () => resolve(suggestFor(args.lines, args.cursorLine, args.cursorCol)) });
  });
};
runtime.callSync = (method, args) => {
  if (method === "ui.autocomplete.current") return { id: "base", triggerCharacters: [], hasFileTrigger: false };
  assert.equal(method, "ui.autocomplete.invoke");
  assert.equal(args.operation, "applyCompletion");
  const line = args.lines[args.cursorLine] ?? "";
  const before = line.slice(0, args.cursorCol);
  const lines = args.lines.slice();
  if (args.prefix.startsWith("/")) {
    const newLine = before.slice(0, before.length - args.prefix.length) + "/" + args.item.value + " ";
    lines[args.cursorLine] = newLine;
    return { lines, cursorLine: args.cursorLine, cursorCol: newLine.length };
  }
  lines[args.cursorLine] = before.slice(0, before.length - args.prefix.length) + args.item.value + line.slice(args.cursorCol);
  return { lines, cursorLine: args.cursorLine, cursorCol: before.length - args.prefix.length + args.item.value.length };
};
runtime.applyState({ thinkingLevel: "off", keybindings: { definitions, userBindings: { "app.message.followUp": ["alt+enter"] } } });
runtime.ui.setEditorComponent((tui, theme, keybindings) => new pigAgent.CustomEditor(tui, theme, keybindings));
const key = sent.find((m) => m.method === "ui.editor.install").args.key;
runtime.handleNotify({ method: "ui.editor.configure", args: { key, paddingX: 0, autocompleteMaxVisible: 5, focused: true, thinkingLevel: "off", shortcuts: [] } });
const inputDone = () => sent.filter((m) => m.method === "ui.editor.inputDone").length;
const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); await new Promise((resolve) => setTimeout(resolve, 0)); };
async function sendKey(data) {
  const before = inputDone();
  runtime.handleNotify({ method: "ui.editor.input", args: { key, data } });
  await settle();
  if (inputDone() === before) {
    assert.equal(pending.length, 1, "a slash-name key waits for its autocomplete query");
    pending.shift().resolve();
    await settle();
    assert.equal(inputDone(), before + 1, "inputDone follows the applied menu");
  }
}
await sendKey("/");
if (pending.length) { pending.shift().resolve(); await settle(); }
await sendKey("a");
await sendKey("r");
await sendKey("m");
await sendKey("\x1b\r");
await settle();
const submits = sent.filter((m) => m.method === "ui.editor.submit");
assert.ok(submits.length > 0, "enter submitted");
assert.equal(submits.at(-1).args.text.trim(), "/arm", "alt+enter runs the typed extension command, not the stale /settings row");
`, abs("runtime-node/runtime.mjs"), abs("runtime-node/shims/pi-coding-agent.mjs"), abs("runtime-node/shims/pi-dist/pi-coding-agent/core/keybindings.js"))
	if output, err := exec.CommandContext(t.Context(), "node", "--input-type=module", "--eval", script).CombinedOutput(); err != nil {
		t.Fatalf("editor autocomplete input hold: %v\n%s", err, output)
	}
}
