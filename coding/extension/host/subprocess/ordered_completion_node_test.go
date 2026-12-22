//go:build !pig_strip_node_extensions

package subprocess

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// Withhold real call results at the logical socket. The response must already be on the wire while the member still owns every pending result. A write whose answer changes the runtime itself cannot use that boundary.
func TestCellOrderedCompletionRuntime(t *testing.T) {
	nodeCellRequireNode(t)
	path, err := filepath.Abs("runtime-node/runtime.mjs")
	if err != nil {
		t.Fatal(err)
	}
	const script = `
import assert from 'node:assert/strict';
import {EventEmitter} from 'node:events';
import {pathToFileURL} from 'node:url';
const {Runtime} = await import(pathToFileURL(process.argv[1]));
const frames = [], logs = [], runs = [];
process.stderr.write = message => { logs.push(String(message)); return true; };
const tick = () => new Promise(resolve => setImmediate(resolve));
let rollback = false, dialog;
function make(cellID) {
  const runtime = new Runtime('/ext/' + cellID + '.mjs');
  runtime.tools.set('schedule', {
    async execute(_id, _args, _signal, _update, ctx) {
      ctx.ui.notify('inline');
      process.nextTick(() => ctx.ui.notify('tick'));
      return {content:[]};
    }
  });
  runtime.on('input', (e,ctx) => {
    if (cellID === 1 && e.text !== 'single') return;
    ctx.ui.notify(e.text);
    if (e.text === 'mixed') dialog = ctx.ui.input('ask');
    else if (e.text === 'rollback') runtime.fireAndForget('appendEntry', {}, {onRejected: () => { rollback = true; }});
    else {
      ctx.ui.setWidget('key',['value']);
      ctx.ui.setStatus('status','active');
      if (e.text === 'tail') setImmediate(() => ctx.ui.notify('timer'));
    }
    return {action:'handled'};
  });
  const socket = new EventEmitter();
  socket.cellID = cellID;
  socket.cellGroup = 'g';
  socket.write = bytes => {
    for (let pos = 0; pos < bytes.length;) {
      const end = pos + 4 + bytes.readUInt32BE(pos);
      assert.equal(bytes.readUInt32BE(pos+4),cellID);
      frames.push({cellID,...JSON.parse(bytes.toString('utf8',pos+8,end))});
      pos = end;
    }
    return true;
  };
  runtime.conn = runtime.attachConnection(socket);
  runs.push(runtime.run());
  socket.emit('envelope',{type:'ready',ready:{mode:'rpc',cwd:'/work',state:{hasUI:true}}});
  return runtime;
}
const lead = make(1), tail = make(2);
await tick();
function run(text) {
  frames.length = 0;
  const request = {method:'event',event:'input',handler_id:1,args:{type:'input',text,source:'interactive'}};
  if (text !== 'single') request.segment = [[2,1]];
  return lead.startRequest({type:'request',id:text,request});
}
function answer(frame, error) {
  const conn = frame.cellID === 1 ? lead.conn : tail.conn;
  conn.socket.emit('envelope',{type:'call_result',id:frame.id,call_result:error ? {error:{message:error}} : {result:{}}});
}
const calls = () => frames.filter(f => f.call);
const reply = id => frames.find(f => f.type === 'response' && f.id === id);
for (const name of ['single','tail','cancel']) {
  const task = run(name);
  await tick();
  const owner = name === 'single' ? lead : tail;
  const parent = name === 'single' ? name : 's1:'+name+':1';
  const effects = calls().filter(f => f.call.parent_request_id === parent);
  assert.deepEqual(effects.map(f => f.call.method),['ui.notify','ui.setWidget','ui.setStatus']);
  assert.ok(reply(name), 'handler waited for the return trip');
  assert.ok(owner.activeRequests.has(parent));
  if (name === 'cancel') lead.conn.socket.emit('envelope',{type:'cancel',cancel:{request_id:name}});
  else {
    answer(effects[0]);
    answer(effects[1], 'refused');
    answer(effects[2]);
    if (name === 'tail') {
      await tick();
      const timer = calls().find(f => f.call.args.message === 'timer');
      assert.equal(timer.call.timer,true);
      assert.equal(timer.call.parent_request_id,undefined);
      answer(timer);
    }
  }
  await task;
  assert.equal(owner.activeRequests.has(parent), false);
  assert.equal(owner.conn.pending.size, 0);
}
assert.deepEqual(logs, Array(2).fill('pig: host call ui.setWidget failed: refused\n'));
const mixed = run('mixed');
await tick();
const [notice, question] = calls();
assert.equal(question.call.method,'ui.input');
answer(notice);
await tick();
assert.ok(reply('mixed'), 'a dropped dialog held the reply');
assert.equal(tail.conn.pending.has(question.id),true);
answer(question);
await Promise.all([mixed,dialog]);
const dependent = run('rollback');
await tick();
answer(calls()[0]);
await tick();
assert.equal(reply('rollback'),undefined);
answer(calls()[1],'rejected');
await dependent;
assert.equal(rollback,true);
assert.ok(reply('rollback'));
assert.equal(logs.at(-1),'pig: host call appendEntry failed: rejected\n');
// A tool's completion gives the host permission to release its ticks.
frames.length = 0;
const tool = lead.startRequest({type:'request', id:'tool', request:{method:'tool_call',tool:'schedule',tool_call_id:'t1'}});
await tick();
assert.deepEqual(calls().map(f => f.call.args.message), ['inline','tick']);
assert.equal(reply('tool'), undefined);
answer(calls()[0]);
await tool;
assert.ok(reply('tool'));
answer(calls()[1]);
for (const runtime of [lead,tail]) runtime.conn.socket.emit('close');
await Promise.all(runs);
`
	cmd := exec.CommandContext(t.Context(), "node", "--input-type=module", "-e", script, path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cell ordered effects: %v\n%s", err, out)
	}
}
