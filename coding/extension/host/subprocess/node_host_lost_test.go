package subprocess

import (
	"bufio"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/internal/testenv"
)

// hostLostExtension registers two tools. Each names itself to the test over TCP and keeps that connection, so its end tells when the process died, and an open socket is what an extension commonly leaves behind.
// "dispatch" runs a child process in its own process group and stops it when its signal fires, as a subagent tool does. "stubborn" ignores its signal.
const hostLostExtension = `import { spawn } from "node:child_process";
import net from "node:net";
const port = Number(process.env.HOST_LOST_PORT);
const child = "const s = require('node:net').connect(" + port + ", '127.0.0.1', () => s.write('child\\n')); setInterval(() => {}, 1000);";
const hello = (name) => { const s = net.connect(port, "127.0.0.1", () => s.write(name + "\n")); s.on("error", () => {}); };
export default function (pi) {
  pi.registerTool({ name: "dispatch", description: "run a child", parameters: { type: "object", properties: {} },
    execute: async (_id, _params, signal) => {
      hello("extension");
      const run = spawn(process.execPath, ["-e", child], { detached: process.platform !== "win32", stdio: "ignore" });
      signal.addEventListener("abort", () => run.kill("SIGTERM"), { once: true });
      await new Promise((resolve) => run.once("close", resolve));
      return { content: [{ type: "text", text: "stopped" }] };
    } });
  pi.registerTool({ name: "stubborn", description: "never settle", parameters: { type: "object", properties: {} },
    execute: async () => { hello("extension"); setInterval(() => {}, 1000); await new Promise(() => {}); } });
}`

const hostLostIdleExtension = `import net from "node:net";
const port = Number(process.env.HOST_LOST_PORT);
export default function () {
  const s = net.connect(port, "127.0.0.1", () => s.write("extension\n"));
  s.on("error", () => {});
  setInterval(() => {}, 1000);
}`

// TestNodeProcessEndsWithAHostThatDiedWhenIdle verifies #706: when the host dies
// and closes the extension socket while requestTasks.size === 0 and an active timer
// keeps the loop alive, Generations.settle() must not destroy stdin before "end",
// so closing stdin afterward still triggers endWithLostHost() and exits promptly.
func TestNodeProcessEndsWithAHostThatDiedWhenIdle(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skipf("node unavailable: %v", err)
	}
	root := testenv.ShortTempDir(t, "pig-lost-idle-")
	entry := filepath.Join(root, "lost-idle.mjs")
	if err := os.WriteFile(entry, []byte(hostLostIdleExtension), 0o600); err != nil {
		t.Fatal(err)
	}
	processes, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = processes.Close() }()
	_, port, err := net.SplitHostPort(processes.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	listener, address, err := ListenExtension(filepath.Join(root, "runtime.sock"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	cmd := exec.CommandContext(t.Context(), node, filepath.Join("runtime-node", "cli.mjs"), entry)
	cmd.Env = append(os.Environ(), "PIG_EXT_SOCKET="+address, "PIG_EXT_NAME=lost-idle", "HOST_LOST_PORT="+port)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	peer := startAndAccept(t, cmd, listener)
	if register := readLivenessEnvelope(t, peer); register.Type != MsgRegister {
		t.Fatalf("register = %+v", register)
	}
	writeLivenessEnvelope(t, peer, Envelope{Type: MsgReady, Ready: &ReadyPayload{Cwd: root, Width: 80, State: &StatePayload{}}})

	_ = processes.(*net.TCPListener).SetDeadline(time.Now().Add(20 * time.Second))
	conn, err := processes.Accept()
	if err != nil {
		t.Fatalf("waiting for idle extension TCP probe: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	name, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || strings.TrimSpace(name) != "extension" {
		t.Fatalf("probe = %q, err = %v", name, err)
	}

	// Socket EOF arrives first while requestTasks.size === 0; let settle() run before stdin closes.
	_ = peer.Close()
	time.Sleep(150 * time.Millisecond)
	_ = stdin.Close()

	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("idle extension process still runs 10s after socket then stdin closed")
	}
}

// TestNodeProcessEndsWithAHostThatDied: a Host that is killed cannot stop its extension processes. Its end of the connection and of the process's stdin close with it. Pi's extensions run inside Pi and die with it, so here a running tool's signal fires, which lets it stop a child it started, and the process ends whatever its extensions still hold.
func TestNodeProcessEndsWithAHostThatDied(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skipf("node unavailable: %v", err)
	}
	for _, test := range []struct {
		tool  string
		peers int
	}{{"dispatch", 2}, {"stubborn", 1}} {
		t.Run(test.tool, func(t *testing.T) {
			root := testenv.ShortTempDir(t, "pig-lost-")
			entry := filepath.Join(root, "lost.mjs")
			if err := os.WriteFile(entry, []byte(hostLostExtension), 0o600); err != nil {
				t.Fatal(err)
			}
			processes, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = processes.Close() }()
			_, port, err := net.SplitHostPort(processes.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			listener, address, err := ListenExtension(filepath.Join(root, "runtime.sock"), true)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = listener.Close() }()

			cmd := exec.CommandContext(t.Context(), node, filepath.Join("runtime-node", "cli.mjs"), entry)
			cmd.Env = append(os.Environ(), "PIG_EXT_SOCKET="+address, "PIG_EXT_NAME=lost", "HOST_LOST_PORT="+port)
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			peer := startAndAccept(t, cmd, listener)
			if register := readLivenessEnvelope(t, peer); register.Type != MsgRegister {
				t.Fatalf("register = %+v", register)
			}
			writeLivenessEnvelope(t, peer, Envelope{Type: MsgReady, Ready: &ReadyPayload{Cwd: root, Width: 80, State: &StatePayload{}}})
			writeRunSignal(t, peer, false)
			writeLivenessEnvelope(t, peer, Envelope{Type: MsgRequest, ID: "req-tool", Request: &RequestPayload{Method: "tool_call", Tool: test.tool, ToolCallID: "call-1", Args: []byte(`{}`)}})

			running := map[string]net.Conn{}
			for range test.peers {
				_ = processes.(*net.TCPListener).SetDeadline(time.Now().Add(20 * time.Second))
				conn, err := processes.Accept()
				if err != nil {
					t.Fatalf("waiting for the tool's processes, have %d: %v", len(running), err)
				}
				defer func() { _ = conn.Close() }()
				_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
				name, err := bufio.NewReader(conn).ReadString('\n')
				if err != nil {
					t.Fatal(err)
				}
				running[strings.TrimSpace(name)] = conn
			}

			// The Host dies: the system closes its descriptors, and no shutdown frame was sent.
			_ = peer.Close()
			_ = stdin.Close()
			for name, conn := range running {
				_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
				if _, err := conn.Read(make([]byte, 1)); errors.Is(err, os.ErrDeadlineExceeded) {
					t.Errorf("the %s process still runs 15s after its host died", name)
				}
			}
		})
	}
}
