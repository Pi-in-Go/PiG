//go:build !pig_strip_node_extensions

package subprocess

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// Dispatch through the logical cell sockets: identity is observable only inside the process, but edits, throws and the completed prefix must also be correct on the wire.
func TestNodeMessagesReadOnly(t *testing.T) {
	nodeCellRequireNode(t)
	path, err := filepath.Abs("runtime-node/runtime.mjs")
	if err != nil {
		t.Fatal(err)
	}
	const script = `
import assert from 'node:assert/strict';
import {EventEmitter} from 'node:events';
import {mkdirSync, writeFileSync} from 'node:fs';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';
const [path, root] = process.argv.slice(-2);
const url = pathToFileURL(path);
const {Runtime} = await import(url);
const {Generations} = await import(new URL('./generations.mjs', url));
const {currentRuntime} = await import(new URL('./state.mjs', url));
const generations = new Generations();
const manifest = join(root, 'package.json');
writeFileSync(manifest, '{"pi":{"messages":"read-only"}}');
const source = join(root, 'src');
const nested = join(source, 'nested');
mkdirSync(nested, {recursive:true});
writeFileSync(join(nested, 'package.json'), '{}');
const declared = join(source, 'index.mjs'), plain = join(nested, 'index.mjs');
for (const entry of [declared,plain]) writeFileSync(entry, 'export default (pi, handler) => { pi.on("message_update", handler); pi.on("turn_start", handler); };');
const runs = [], sockets = [], responses = new Map();
let observe;
// Even the very same callback can belong to both readers and writers.
const receive = (event, ctx) => observe(event, ctx);
async function member(cellID, entry, capabilities, late = false) {
  const runtime = new Runtime(entry);
  const install = (await import(pathToFileURL(entry))).default;
  if (!late) install(runtime.api, receive);
  if (capabilities) runtime.api.registerCapabilities(capabilities);
  runtime.commitLoad(generations.messagePackages);
  if (late) install(runtime.api, receive);
  const socket = new EventEmitter();
  sockets.push(socket);
  socket.cellID = cellID;
  socket.cellGroup = 1;
  socket.write = bytes => {
    for (let pos = 0; pos < bytes.length;) {
      const end = pos + 4 + bytes.readUInt32BE(pos);
      const frame = JSON.parse(bytes.toString('utf8', pos + 8, end));
      if (frame.type === 'response') responses.set(frame.id, frame.response);
      pos = end;
    }
    return true;
  };
  runtime.conn = runtime.attachConnection(socket);
  runs.push(runtime.run());
  socket.emit('envelope', {type:'ready', ready:{mode:'rpc', cwd:'/'+cellID, state:{}}});
  await new Promise(resolve => setImmediate(resolve));
  return runtime;
}
let reads = 0;
const reader = await member(1, plain, {get messagesReadOnly() { reads++; return true; }});
const writer = await member(2, plain, Object.create({messagesReadOnly:true}));
const packaged = await member(3, declared);
await member(4, declared, {messagesReadOnly:false});
await member(5, declared, undefined, true);
assert.throws(() => reader.api.registerCapabilities({messagesReadOnly:false}), /during extension loading/);
let seq = 0;
async function dispatch(runtime, args, stream, tail, event = 'message_update') {
  const id = 'r' + ++seq, handler_id = event === 'message_update' ? 1 : 2;
  const segment = tail?.map(cell => [cell, handler_id]);
  await runtime.startRequest({type:'request', id, request:{method:'event', event, handler_id, args, stream, segment}});
  return responses.get(id);
}
const input = () => JSON.parse('{"type":"message_update","message":{"content":[{"text":"a"}]},"__proto__":{"z":1,"constructor":[2],"a":3},"assistantMessageEvent":{"delta":"a","partial":{"content":[{"text":"a"}]}}}');
const delta = {base:1,seq:2,ops:[
  {op:'append',path:['message','content',0,'text'],value:'b'},
  {op:'set',path:['__proto__','constructor',1],value:3},
  {op:'set',path:['assistantMessageEvent','partial','content',0],value:{text:'ab'}}
]};
function frozen(event) {
  assert.equal(Object.getPrototypeOf(event), Object.prototype);
  assert.deepEqual(Object.keys(event.__proto__), ['z','constructor','a']);
  for (const item of [event,event.message,event.message.content,event.message.content[0],event.assistantMessageEvent.partial.content[0],event.__proto__,event.__proto__.constructor]) assert.ok(Object.isFrozen(item));
  assert.throws(() => { event.message.content[0].text = 'oops'; }, TypeError);
  assert.throws(() => { delete event.__proto__; }, TypeError);
}
const order = [], snapshots = [];
let getterReads = 0;
observe = (event, ctx) => {
  order.push(ctx.cwd);
  assert.deepEqual(event, input());
  if (ctx.cwd === '/2' || ctx.cwd === '/4') {
    event.message.content[0].text = 'writer';
    event.__proto__.constructor.push(7);
    Object.defineProperty(event.message, 'content', {get() { throw Error('read a previous writer'); }});
    const saved = event.message;
    queueMicrotask(() => Object.defineProperty(event,'message',{get() {
      assert.equal(currentRuntime().ctx.cwd, ctx.cwd);
      getterReads++;
      return saved;
    }}));
    return;
  }
  frozen(event);
  snapshots.push(event);
  if (ctx.cwd === '/3') return {toJSON(key) {
    assert.equal(currentRuntime(), packaged);
    assert.equal(key, 'result');
    order.push('result');
    return 'observed';
  }};
};
assert.deepEqual(await dispatch(reader, input(), {seq:1}, [2,3,4,5,1]), {result:{taken:6}});
assert.deepEqual(order, ['/1','/2','/3','result','/4','/5','/1']);
assert.equal(getterReads, 2);
for (const snapshot of snapshots) assert.equal(snapshot, snapshots[0]);
assert.equal(reads, 1);
let next;
observe = event => { frozen(event); next = event; };
assert.deepEqual(await dispatch(reader, undefined, delta), {result:null});
assert.equal(next.message.content[0].text, 'ab');
assert.deepEqual(next.__proto__.constructor, [2,3]);
assert.deepEqual(snapshots[0], input());

// Only actual edits from the mutable subscriber are authoritative. Read an accessor once even if it yields a new value.
let changed = 0;
observe = (event, ctx) => {
  if (ctx.cwd === '/1') return {_pigEventEdits:[{member:'note',value:'spurious'}]};
  if (ctx.cwd === '/2') Object.defineProperty(event, '__proto__', {get() { return ++changed; }});
};
assert.deepEqual(await dispatch(reader, input()), {result:null});
assert.deepEqual(await dispatch(reader, input(), undefined, [2,3]), {result:{taken:2,result:{_pigEventEdits:[{member:'__proto__',value:1}]}}});
assert.equal(changed, 1);

// A mutable lead's edit ends the segment even after a reader, and does not poison its replica.
observe = (event, ctx) => {
  if (ctx.cwd === '/3') frozen(event);
  else {
    event.message.content.length = 0;
    if (ctx.cwd === '/4') event.note = 'edited';
  }
};
assert.deepEqual(await dispatch(writer, input(), {seq:1}, [3,4,1]), {result:{taken:3,result:{_pigEventEdits:[{member:'note',value:'edited'}]}}});
observe = (event, ctx) => {
  assert.equal(event.message.content[0].text, 'ab');
  if (ctx.cwd === '/1') frozen(event);
  else event.message.content.length = 0;
};
assert.deepEqual(await dispatch(writer, undefined, delta, [1,2]), {result:{taken:3}});

// A writer's lazy snapshot of a large event is still private. Retained readers never track newer deltas.
const large = input();
large.message.content.push(...Array.from({length:256}, (_,id) => ({id})));
let held;
observe = (event, ctx) => {
  if (ctx.cwd === '/2') event.message.content[200].id = -1;
  else {
    frozen(event);
    assert.equal(event.message.content[200].id, 199);
    assert.equal(event, held ??= event);
  }
};
assert.deepEqual(await dispatch(reader, large, {seq:3}, [2,3]), {result:{taken:3}});
observe = e => { e.message.content.pop(); };
const failed = await dispatch(reader, input(), undefined, [2]);
assert.ok(failed.error.message);
assert.deepEqual(failed.result, {taken:1});
observe = e => { e.note = 'normal'; };
assert.deepEqual(await dispatch(reader, {type:'turn_start'}, undefined, [3], 'turn_start'), {result:{taken:1,result:{_pigEventEdits:[{member:'note',value:'normal'}]}}});

// Reloading the same path with the declaration removed cannot change an older generation still serving requests.
writeFileSync(manifest, '{}');
generations.prepareCache({reload:'1', cwd:root});
const replaced = await member(6, declared);
observe = (event, ctx) => {
  if (ctx.cwd === '/6') event.message.content[0].text = 'new';
  else { frozen(event); assert.equal(event.message.content[0].text, 'a'); }
};
assert.deepEqual(await dispatch(replaced, input(), undefined, [3]), {result:{taken:2}});
for (const socket of sockets) socket.emit('close');
await Promise.all(runs);
`
	cmd := exec.CommandContext(t.Context(), "node", "--input-type=module", "-e", script, path, t.TempDir())
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("read-only message consumers: %v\n%s", err, output)
	}
}
