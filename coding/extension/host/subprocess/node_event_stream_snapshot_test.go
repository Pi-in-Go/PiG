package subprocess

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// A later frame can arrive while an earlier segment still has handlers to run.
func TestNodeEventStreamOverlappingSnapshots(t *testing.T) {
	path := filepath.Join(findModuleRoot(t), "coding", "extension", "host", "subprocess", "runtime-node", "event-stream.mjs")
	script := `import assert from "node:assert/strict";
import {pathToFileURL} from "node:url";
const {EventReplicas, segmentPayloadFactory} = await import(pathToFileURL(process.argv[1]));
const replicas = new EventReplicas();
let seq = 0;
function frame(args, ...ops) {
  const request = {event: "message_update", args, stream: {base: seq, seq: ++seq, ops}};
  replicas.apply(request);
  if (request.streamError) throw request.streamError;
  return request.args;
}
const set = (path, value) => ({op: "set", path, value});
const message = {content: [{text: "a"}], usage: {cost: {input: 1}}};
const original = {message, assistantMessageEvent: {delta: "a", partial: structuredClone(message)}};
const old = segmentPayloadFactory(frame(structuredClone(original)));
const updated = frame(undefined,
  {op: "append", path: ["message", "content", 0, "text"], value: "b"},
  set(["assistantMessageEvent", "delta"], "b"));
const members = {...updated};
const next = segmentPayloadFactory(updated, members);
const first = next();
assert.equal(first.message, members.message);
for (const [parent, key] of [[first, "message"], [first.message, "content"],
    [first.assistantMessageEvent, "partial"], [first.message.usage, "cost"]]) {
  assert.deepEqual(Object.getOwnPropertyDescriptor(parent, key),
    {value: parent[key], writable: true, enumerable: true, configurable: true});
}
first.message.content[0].text = "local";
Object.freeze(first.assistantMessageEvent.partial.usage.cost);
const replaced = frame(undefined, set(["message", "content", 0], {text: "c"}));
assert.equal(replaced.message.content[0].text, "c");
replaced.message.content[0].text = "local";
const grown = frame(undefined, set(["message", "content", 1], 42));
assert.deepEqual(grown.message.content, [{text: "c"}, 42]);
assert.deepEqual(frame(undefined, set(["message", "usage"], false)).message.usage, false);
const restored = frame(undefined, set(["message", "usage"], {cost: {input: 2}}));
restored.message.usage.cost.input = 99;
assert.equal(frame(undefined).message.usage.cost.input, 2);
const root = frame(undefined, set([], JSON.parse('{"__proto__":{"value":3}}')));
assert.equal(Object.getPrototypeOf(root), Object.prototype);
assert.equal(root.__proto__.value, 3);
assert.deepEqual(structuredClone(old()), original);
const last = next();
assert.equal(last.message, members.message);
assert.notEqual(last.message, first.message);
assert.equal(last.message.content[0].text, "ab");
assert.equal(last.assistantMessageEvent.delta, "b");
assert.deepEqual(structuredClone(last.assistantMessageEvent.partial), message);

// A record of leaves can be a singleton array element or an object member.
// Its values track the replica, but an old segment must not track either edits
// by a handler or a later frame that changes the record into a branch.
const json = '{"list":[{"__proto__":"data","id":1}],"__proto__":{"leaf":{"z":true,"a":2}}}';
const held = segmentPayloadFactory(frame(JSON.parse(json)));
const local = held();
Object.defineProperty(local.list[0], "id", { get() { throw Error("read retained element"); } });
local.__proto__.leaf.a = 3;
const changed = frame(undefined, set(["list", 0, "id"], 4), set(["__proto__", "leaf", "z"], false));
assert.equal(changed.list[0].id, 4);
assert.equal(changed.__proto__.leaf.z, false);
const branch = frame(undefined, set(["__proto__", "leaf", "a"], {nested: 5}));
branch.__proto__.leaf.a.nested = 6;
assert.equal(frame(undefined).__proto__.leaf.a.nested, 5);
const again = held();
assert.deepEqual(again, JSON.parse(json));
assert.deepEqual(Object.keys(again.__proto__.leaf), ["z", "a"]);
assert.deepEqual(Object.getOwnPropertyDescriptor(again.list[0], "__proto__"),
  {value: "data", writable: true, enumerable: true, configurable: true});
`
	cmd := exec.CommandContext(t.Context(), "node", "--input-type=module", "-e", script, path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("overlapping stream snapshots: %v\n%s", err, output)
	}
}
