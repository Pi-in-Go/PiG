//go:build !pig_strip_node_extensions

package subprocess

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/testbudget"
)

// The peer accepts exactly one connection and keeps it open through process exit unless the test breaks it. A second admission cannot reconnect, and a parked transport cannot hold the process open.
func nodeProviderCell(t *testing.T, script string) (net.Conn, func()) {
	t.Helper()
	nodeCellRequireNode(t)
	listener, path, err := ListenExtension(filepath.Join(shortSockDir(t), "s"), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	module := filepath.Join(findModuleRoot(t), "coding", "extension", "host", "subprocess", "runtime-node", "provider-socket.mjs")
	const start = `import assert from "node:assert/strict";
import {once} from "node:events";
import {pathToFileURL} from "node:url";
const url = pathToFileURL(process.argv[1]);
const {ProviderSocket, frameBytes, shareDecodedFrames} = await import(url);
const {runWithRuntime, currentRuntime} = await import(new URL("./state.mjs", url));
const address = (id, group = id) => "pig-cell:" + id + ":" + group + ":" + process.argv[2];
function send(socket, ...types) {
  socket.write(frameBytes(socket, types.map(type => ({type}))));
}
`
	cmd := exec.CommandContext(testbudget.Context(t), "node", "--expose-gc", "--input-type=module", "-e", start+script, module, path)
	var out bytes.Buffer
	cmd.Stderr, cmd.Stdout = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		_ = listener.Close()
		exited <- err
	}()
	conn, err := listener.Accept()
	join := func() {
		if t.Failed() {
			_ = cmd.Process.Kill()
		}
		if err := <-exited; err != nil {
			t.Errorf("provider cell: %v\n%s", err, out.Bytes())
		}
		if conn != nil {
			_ = conn.Close()
		}
	}
	if err != nil {
		defer join()
		t.Fatal(err)
	}
	_ = listener.Close()
	return conn, join
}

func providerCellFrame(route uint32, body string) []byte {
	wire := binary.BigEndian.AppendUint32(nil, uint32(len(body)+4))
	wire = binary.BigEndian.AppendUint32(wire, route)
	return append(wire, body...)
}

func expectProviderCellFrame(t *testing.T, conn net.Conn, route uint32, body string) {
	t.Helper()
	want := providerCellFrame(route, body)
	got := make([]byte, len(want))
	n, err := io.ReadFull(conn, got)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("read %d bytes %q, %v; want %d bytes %q", n, got[:min(n, 128)], err, len(want), want[:min(len(want), 128)])
	}
}

func TestNodeProviderCellStreamLifecycle(t *testing.T) {
	conn, join := nodeProviderCell(t, `
async function retire() {
  const owner = {};
  const socket = await runWithRuntime(owner, () => ProviderSocket.connect(address(1)));
  send(socket, "first-é", "second");
  const closed = once(socket, "close");
  socket.destroy();
  await closed;
  return new WeakRef(owner);
}
const retired = await retire();
for (let i=0; i<3; i++) {
  await new Promise(done => setImmediate(done));
  global.gc();
}
assert.equal(retired.deref(), undefined, "parked worker retained its first runtime");
const a = new ProviderSocket(address(2));
a.waitUntil(() => a.highWaterMark !== undefined);
const owner = {};
const b = await runWithRuntime(owner, () => ProviderSocket.connect(address(3, 2)));
const other = await ProviderSocket.connect(address(4));
const loading = await ProviderSocket.connect(address(5, 2));
a.registered = b.registered = other.registered = true;
assert.deepEqual([b.cellID, b.cellGroup], [3, 2]);
shareDecodedFrames(env => env.notify?.method === "model_registry_update");
const received = [];
a.on("envelope", env => received.push(env));
b.on("envelope", env => {
  assert.equal(currentRuntime(), owner);
  received.push(env);
  send(b, "handled");
});
for (const socket of [other, loading]) socket.on("envelope", () => assert.fail("broadcast crossed registration boundary"));
send(a, "start");
a.waitUntil(() => a.closed);
assert.equal(received.length, 2);
assert.equal(received[0], received[1], "group received separately decoded snapshots");
assert.equal(received[0].notify.args.length, 70000);
assert.throws(() => send(a, "retired"), /connection closed/);
for (const socket of [b, other, loading]) {
  const closed = once(socket, "close");
  socket.destroy();
  await closed;
}
`)
	defer join()
	expectProviderCellFrame(t, conn, 1, `{"type":"first-é"}`)
	expectProviderCellFrame(t, conn, 1, `{"type":"second"}`)
	expectProviderCellFrame(t, conn, 0xc0000001, "")
	expectProviderCellFrame(t, conn, 2, `{"type":"start"}`)
	if _, err := conn.Write(providerCellFrame(0x80000003, `{"type":"ping","ping":{"nonce":"held"}}`)); err != nil {
		t.Fatal(err)
	}
	expectProviderCellFrame(t, conn, 3, `{"type":"pong","pong":{"nonce":"held"}}`)
	if _, err := conn.Write(providerCellFrame(0x40000002, `{"type":"notify","notify":{"method":"model_registry_update","args":"`+strings.Repeat("m", 70000)+`"}}`)); err != nil {
		t.Fatal(err)
	}
	expectProviderCellFrame(t, conn, 3, `{"type":"handled"}`)
	if _, err := conn.Write(providerCellFrame(0xc0000002, "")); err != nil {
		t.Fatal(err)
	}
	for _, route := range []uint32{0xc0000003, 0xc0000004, 0xc0000005} {
		expectProviderCellFrame(t, conn, route, "")
	}
}

// A provider waits for drain only if write returned false. A reply below the high-water mark must not stall the next event, and a congested member must resume without another host request.
func TestNodeProviderCellWriteCredit(t *testing.T) {
	conn, join := nodeProviderCell(t, `
const writer = await ProviderSocket.connect(address(1));
const sibling = await ProviderSocket.connect(address(2));
const frame = (socket, type) => frameBytes(socket, [{type}]);
let redundant = 0;
writer.on("drain", () => redundant++);
assert.equal(writer.write(frame(writer, "small")), true, "small reply blocked the provider");
const [reply] = await once(writer, "envelope");
assert.equal(reply.type, "next");
assert.equal(redundant, 0, "uncongested write generated a drain");
for (const socket of [writer, sibling]) {
  const drained = once(socket, "drain");
  const large = frame(socket, "x".repeat(256 * 1024));
  assert.ok(large.length >= socket.highWaterMark);
  assert.equal(socket.write(large), false, "large reply did not apply backpressure");
  await drained;
  assert.equal(socket.writableNeedDrain, false);
  assert.equal(socket.write(frame(socket, "resumed")), true);
}
for (const socket of [writer, sibling]) {
  const closed = once(socket, "close");
  socket.destroy();
  await closed;
}
`)
	defer join()
	expectProviderCellFrame(t, conn, 1, `{"type":"small"}`)
	if _, err := conn.Write(providerCellFrame(1, `{"type":"next"}`)); err != nil {
		t.Fatal(err)
	}
	large := `{"type":"` + strings.Repeat("x", 256*1024) + `"}`
	for _, id := range []uint32{1, 2} {
		expectProviderCellFrame(t, conn, id, large)
		expectProviderCellFrame(t, conn, id, `{"type":"resumed"}`)
	}
	for _, id := range []uint32{1, 2} {
		expectProviderCellFrame(t, conn, 0xc0000000|id, "")
	}
}

// Bad JSON has a known stream and boundary. A broken route does not, and must release every synchronous waiter on the primary.
func TestNodeProviderCellMalformedDuringSyncWait(t *testing.T) {
	conn, join := nodeProviderCell(t, `
const bad = new ProviderSocket(address(1));
bad.waitUntil(() => bad.highWaterMark !== undefined);
const live = await ProviderSocket.connect(address(2, 1));
const sibling = await ProviderSocket.connect(address(3, 1));
const errors = [];
for (const socket of [bad, live, sibling]) socket.on("error", e => errors.push([socket.cellID, e.message]));
bad.on("envelope", () => assert.fail("frame delivered after malformed JSON"));
const replies = [];
live.on("envelope", env => replies.push(env.type));
send(bad, "start");
live.waitUntil(() => bad.closed && replies.length > 0);
assert.deepEqual(replies, ["reply"]);
assert.equal(errors.length, 1);
assert.equal(errors[0][0], 1);
send(live, "next");
assert.throws(() => live.waitUntil(() => false), /connection closed/);
assert.equal(sibling.closed, true);
assert.deepEqual(errors.slice(1), [[2, "missing cell route"], [3, "missing cell route"]]);
assert.deepEqual(replies, ["reply"]);
`)
	defer join()
	expectProviderCellFrame(t, conn, 1, `{"type":"start"}`)
	wire := providerCellFrame(1, `}`)
	wire = append(wire, providerCellFrame(1, `{"type":"late"}`)...)
	wire = append(wire, providerCellFrame(2, `{"type":"reply"}`)...)
	if _, err := conn.Write(wire); err != nil {
		t.Fatal(err)
	}
	expectProviderCellFrame(t, conn, 0xc0000001, "")
	expectProviderCellFrame(t, conn, 2, `{"type":"next"}`)
	if _, err := conn.Write(append([]byte{0, 0, 0, 1, 0}, providerCellFrame(2, `{"type":"late"}`)...)); err != nil {
		t.Fatal(err)
	}
}
