//go:build !pig_strip_node_extensions

package subprocess

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// Drive the real cell readers and decode the bytes written by each logical socket. A
// response alone can't distinguish one await from many, or prove which member's
// start reached the host before a blocking call.
func TestCellSegmentFast(t *testing.T) {
	nodeCellRequireNode(t)
	path, err := filepath.Abs("runtime-node/runtime.mjs")
	if err != nil {
		t.Fatal(err)
	}
	const script = `
import assert from 'node:assert/strict';
import {EventEmitter} from 'node:events';
import {pathToFileURL} from 'node:url';
const url = pathToFileURL(process.argv[1]);
const {Runtime, isHostCancellation, requestSignal} = await import(url);
const {currentRuntime} = await import(new URL('./state.mjs', url));
const frames = [], runs = [], order = [];
let onCall, held, cancelled, update;
function member(cellID, handlers) {
  const runtime = new Runtime('/ext/' + cellID + '.mjs');
  for (const handler of handlers) runtime.on('input', handler);
  runtime.on('message_update', (event, ctx) => update(runtime, event, ctx));
  const socket = new EventEmitter();
  socket.cellID = cellID;
  socket.cellGroup = 'cell';
  socket.write = bytes => {
    for (let at = 0; at < bytes.length;) {
      const end = at + 4 + bytes.readUInt32BE(at);
      assert.equal(bytes.readUInt32BE(at + 4), cellID);
      const frame = JSON.parse(bytes.toString('utf8', at + 8, end));
      frames.push({cellID, ...frame});
      if (frame.call) onCall(frame);
      at = end;
    }
    return true;
  };
  runtime.conn = runtime.attachConnection(socket);
  runs.push(runtime.run());
  socket.emit('envelope', {type:'ready', ready:{mode:'rpc', cwd:'/' + cellID, state:{thinkingLevel:'low'}}});
  return runtime;
}
const lead = member(17, [
  (e, ctx) => {
    held = ctx;
    ctx.private = true;
    order.push('lead');
    queueMicrotask(() => {
      order.push('first');
      // Hand the state to the receive loop just before the segment reaches this member.
      tail.conn.socket.emit('envelope', {type:'notify', notify:{method:'state_update', args:{thinkingLevel:'high'}}});
      queueMicrotask(() => order.push('second'));
    });
    return {action:'transform', text:e.text+'a'};
  },
  (e, ctx) => {
    order.push('last');
    assert.equal(ctx.private, undefined);
    assert.equal(held.thinkingLevel, 'low');
    assert.equal(currentRuntime(), lead);
    return {action:'transform', text:e.text+'c'};
  },
  e => ({action:'transform', text:e.text+'p'}),
]);
const tail = member(23, [
  (e, ctx) => {
    order.push('tail');
    assert.equal(currentRuntime(), tail);
    assert.equal(ctx.cwd, '/23');
    assert.equal(ctx.thinkingLevel, 'high');
    assert.equal(ctx.private, undefined);
    return {action:'transform', text:e.text+'b'};
  },
  () => ({action:'continue'}),
  async (e, ctx) => {
    await Promise.resolve();
    assert.equal(currentRuntime(), tail);
    assert.equal(ctx.isIdle(), true);
    tail.notify('report_error', {event:'input', error:'notice'});
    return {action:'transform', text:e.text+'d'};
  },
  () => { queueMicrotask(() => tail.notify('report_error', {event:'input', error:'notify only'})); },
  () => ({get then() {
    assert.equal(currentRuntime(), tail);
    order.push('then');
    return resolve => {
      assert.equal(currentRuntime(), tail);
      resolve({action:'transform',text:'awaited'});
    };
  }}),
  () => ({toJSON() { throw Error('observer failed'); }}),
  (e, ctx) => {
    try { ctx.isIdle(); } catch (error) { cancelled = isHostCancellation(error); throw error; }
  },
  async (e, ctx) => {
    try { await tail.call('ui.input', {title:e.text}); }
    finally { cancelled = ctx[requestSignal].aborted; }
  },
]);
await new Promise(resolve => setImmediate(resolve));
// A nested request switches the shim runtime without losing the blocked
// caller's parent. Each asynchronous continuation keeps its own owner.
await lead.requestContext.run({id:'outer'}, async () => {
  await tail.requestContext.run({id:'inner'}, async () => {
    await Promise.resolve();
    assert.equal(currentRuntime(), tail);
    assert.equal(lead.activeRequest().id, 'outer');
    assert.equal(tail.activeRequest().id, 'inner');
  });
  assert.equal(currentRuntime(), lead);
  assert.equal(lead.activeRequest().id, 'outer');
  assert.equal(tail.activeRequest(), undefined);
});
const dispatch = async (id, handler_id, segment) => {
  frames.length = 0;
  await lead.startRequest({type:'request', id, request:{method:'event',event:'input',args:{type:'input',text:'x',source:'interactive'},handler_id,segment}});
  const last = frames.at(-1);
  assert.equal(last.cellID,17);
  assert.equal(last.id,id);
  assert.equal(last.type,'response');
  return last.response;
};
const trace = () => frames.map(({cellID, type, request_state:s, call, notify, id}) => cellID+':' +
  (s ? [s.request_id, s.state, s.reason].filter(Boolean).join('/') : call ? call.parent_request_id+'/'+call.method : notify ? notify.method : type+'/'+id));
assert.deepEqual(await dispatch('r1',1,[[23,1],[17,2]]), {result:{taken:3,result:{action:'transform',text:'xabc'}}});
assert.deepEqual(order,['lead','first','tail','second','last']);
assert.deepEqual(trace(),['17:r1/completed','17:response/r1']);

// A promise, two effects, one start. The skipped synchronous tail still counts in the parent id.
onCall = frame => tail.conn.socket.waitUntil = done => {
  tail.conn.socket.emit('envelope',{type:'call_result',id:frame.id,call_result:{result:{idle:true}}});
  assert.ok(done());
};
assert.deepEqual(await dispatch('r2',3,[[23,2],[23,3],[17,2]]), {result:{taken:3,result:{action:'transform',text:'xpd'}}});
assert.deepEqual(trace(),['17:r2/started','23:s17:r2:2/started/segment','23:s17:r2:2/blocked/host_call','23:s17:r2:2/isIdle','23:s17:r2:2/progress','23:report_error','23:s17:r2:2/completed/segment','17:r2/completed','17:response/r2']);
assert.equal((await dispatch('r3',3,[[23,4],[17,2]])).result.taken,2);
assert.deepEqual(trace(),['17:r3/started','23:s17:r3:1/started/segment','23:report_error','23:s17:r3:1/completed/segment','17:r3/completed','17:response/r3']);
assert.deepEqual(await dispatch('r4',3,[[23,5],[17,2]]),{result:{taken:3,result:{action:'transform',text:'awaitedc'}}});
assert.deepEqual(order.slice(5),['then','last']);
assert.deepEqual(trace(),['17:r4/started','23:s17:r4:1/started/segment','23:s17:r4:1/completed/segment','17:r4/completed','17:response/r4']);
const failed = await dispatch('r5',3,[[23,6],[17,2]]);
assert.equal(failed.error.message,'observer failed');
assert.deepEqual(failed.result,{taken:2,prefix:{action:'transform',text:'xp'}});
assert.deepEqual(trace(),['17:r5/started','23:s17:r5:1/started/segment','23:s17:r5:1/completed/segment','17:r5/completed','17:response/r5']);

// The lead's cancel must reach the sibling even inside its synchronous socket pump,
// and must abort the signal and release an asynchronous call through the serve loop.
for (const [id, handler] of [['r6',7],['r7',8]]) {
  cancelled = false;
  const cancel = () => lead.conn.socket.emit('envelope',{type:'cancel',cancel:{request_id:id}});
  onCall = () => {
    if (handler === 7) tail.conn.socket.waitUntil = done => { cancel(); assert.ok(done()); };
    else queueMicrotask(cancel);
  };
  const response = await dispatch(id,3,[[23,handler],[17,2]]);
  assert.equal(cancelled,true);
  assert.equal(response.result.taken,2);
  assert.match(response.error.message,/cancelled with parent request/);
  assert.equal(frames.find(f => f.call).call.parent_request_id,'s17:'+id+':1');
  assert.equal(trace().at(-3),'23:s17:'+id+':1/completed/segment');
}
// Notification handlers can return nothing but still install accessors in
// microtasks. Their reads must see the right runtime, even on an equal value.
const message = {content:[{text:'original'}]};
const args = {type:'message_update', message, assistantMessageEvent:{partial:message}};
const idOf = runtime => runtime.handlers.get('message_update')[0].id;
const dispatchUpdate = async (id, observe) => {
  frames.length = 0;
  update = (runtime, e, ctx) => {
    assert.equal(e.message.content[0].text,'original');
    assert.equal(e.assistantMessageEvent.partial.content[0].text,'original');
    if (runtime === lead) {
      e.message.content[0].text = 'local';
      Object.freeze(e.assistantMessageEvent.partial);
      return;
    }
    return observe(e, ctx);
  };
  await lead.startRequest({type:'request', id, request:{method:'event',event:'message_update',args,
    handler_id:idOf(lead),segment:[[23,idOf(tail)],[17,idOf(lead)]]}});
  return frames.at(-1).response;
};
let reads = 0;
assert.deepEqual(await dispatchUpdate('r8', e => {
  const saved = e.message;
  queueMicrotask(() => Object.defineProperty(e,'message',{get() {
    assert.equal(currentRuntime(),tail);
    reads++;
    return saved;
  }}));
}),{result:{taken:3}});
assert.equal(reads,1);
assert.deepEqual(await dispatchUpdate('r9', e => {
  delete e.message;
  Object.setPrototypeOf(e,new Proxy({}, {getOwnPropertyDescriptor() { throw Error('read inherited member'); }}));
  e.note = {toJSON() {
    assert.equal(currentRuntime(),tail);
    return 'added';
  }};
}),{result:{taken:2,result:{_pigEventEdits:[{member:'message',deleted:true},{member:'note',value:'added'}]}}});
assert.deepEqual(await dispatchUpdate('r10', e => {
  e.message = structuredClone(e.message);
}),{result:{taken:2,result:{_pigEventEdits:[{member:'message',value:message}]}}});
const observed = await dispatchUpdate('r11', () => ({toJSON(key) {
  assert.equal(currentRuntime(),tail);
  assert.equal(key,'result');
  throw Error('notification observation failed');
}}));
assert.equal(observed.error.message,'notification observation failed');
assert.equal(observed.result.taken,2);
assert.equal(trace().at(-3),'23:s17:r11:1/completed/segment');

// A one-argument signature is not proof that the context is unreachable.
// Keep the second argument even when the source or .length is misleading.
const {originKind} = await import(new URL('./timer-origin.mjs',url));
const contexts = new Set();
function check(ctx) {
  assert.equal(ctx.cwd, '/31');
  assert.ok(Object.hasOwn(ctx,'mode'));
  assert.equal(originKind(), undefined);
  contexts.add(ctx);
}
const indirect = function(e) { check(arguments[1]); };
Object.defineProperty(indirect,'toString',{get(){throw Error('user toString');}});
const observers = [
  indirect,
  indirect.bind(null),
  (e, ctx = null) => check(ctx),
  (e, ...rest) => check(rest[0]),
  ({type}, {cwd, ...ctx}) => check({cwd, ...ctx}),
  new Proxy(e=>e, {apply(target,self,args) { check(args[1]); }}),
  async (e, ctx) => {
    await Promise.resolve();
    check(ctx);
    return {toJSON() { assert.equal(originKind(),undefined); return null; }};
  },
];
const timed = member(31, observers);
const ids = timed.handlers.get('input').map(entry=>entry.id);
await new Promise((resolve,reject) => setImmediate(() => {
  (async () => {
    assert.equal(originKind(),'timer');
    await timed.startRequest({type:'request', id:'r12', request:{method:'event',event:'input',args:{type:'input',text:'x'},
      handler_id:ids[0],segment:ids.slice(1).map(id=>[31,id])}});
    assert.equal(originKind(),'timer');
    assert.deepEqual(frames.at(-1).response,{result:{taken:ids.length}});
    assert.equal(contexts.size,ids.length);
  })().then(resolve,reject);
}));
for (const runtime of [lead,tail,timed]) runtime.conn.socket.emit('close');
await Promise.all(runs);
`
	cmd := exec.CommandContext(t.Context(), "node", "--input-type=module", "-e", script, path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fast cell segment: %v\n%s", err, out)
	}
}
