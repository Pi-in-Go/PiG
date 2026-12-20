//go:build unix && !pig_strip_node_extensions

package subprocess

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A Node process that stops answering heartbeats is recovered like a crashed one, and its members serve again. The IO worker answers the heartbeat of every member (provider-socket.mjs), so a missed pong means the whole process stalled: a frozen process (SIGSTOP here; a machine that swaps under memory pressure in the field). Pi has no heartbeat: a stall only delays it. Disabling the member until /reload, as for a native packed member, left a provider extension's provider unregistered ("No API key found").
// red: before handleUnresponsiveExtension routed a Node member to recoverNodeProcess, waitRecovered failed with "member0: not registered" and the notice "member0 delay=0s disabled=true: extension_unresponsive: ...".
func TestNodeHeartbeatFailureRecoversTheProcess(t *testing.T) {
	skipWithoutNodeExtensions(t)
	nodeCellRequireNode(t)
	t.Parallel()
	root := t.TempDir()
	started := filepath.Join(root, "started")
	var configs []ExtConfig
	for i := range 2 {
		name := fmt.Sprintf("member%d", i)
		entry := filepath.Join(root, name+".mjs")
		source := fmt.Sprintf(`import {writeFileSync} from "node:fs";
export default function(pi) {
 pi.events.on("ping", data=>data.push(%q+"@"+process.pid));
 pi.registerTool({name:%q,label:"probe",description:"probe",parameters:{type:"object",properties:{}},execute:async(_id,args)=>{
  if(args.wait){writeFileSync(%q,"started");await new Promise(()=>{});}
  const heard=[];pi.events.emit("ping",heard);return {content:[{type:"text",text:JSON.stringify(heard)}]};
 }});
}`, name, name, started)
		if err := os.WriteFile(entry, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		configs = append(configs, ExtConfig{Name: name, Source: entry, Enabled: true, RuntimeKind: "subprocess", RuntimeLanguage: "node", EntrypointKind: "factory", SDKName: "pi-node"})
	}
	h := NewHost(t.TempDir())
	h.liveness = connOptions{HeartbeatInterval: 100 * time.Millisecond, HeartbeatTimeout: 500 * time.Millisecond}
	t.Cleanup(func() { h.Shutdown("test done") })
	recordCrashNotices(t, h)
	if _, errs := h.LoadAll(t.Context(), configs); len(errs) > 0 {
		t.Fatal(errs)
	}
	h.mu.Lock()
	member0 := h.exts["member0"]
	pid := pidOf(member0)
	h.mu.Unlock()
	if pid == 0 || pid != pidOf(h.exts["member1"]) {
		t.Fatalf("members do not share one Node process: %d %d", pid, pidOf(h.exts["member1"]))
	}
	// The pending tool call is the outstanding work that keeps the heartbeat running.
	result := make(chan error, 1)
	go func() {
		_, err := member0.ext.Tools["member0"].Definition.Execute(t.Context(), "stalled", json.RawMessage(`{"wait":true}`), nil)
		result <- err
	}()
	pollUntil(t, 5*time.Second, "tool call did not start", func() bool { _, err := os.Stat(started); return err == nil })
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGCONT) })
	select {
	case err := <-result:
		if _, ok := errors.AsType[*ExtensionUnresponsiveError](err); !ok {
			t.Fatalf("stalled call error = %T %v", err, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stalled call did not end on the missed heartbeat")
	}
	waitRecovered(t, h, []string{"member0", "member1"}, pid)
	if got := recoveryBus(t, h, "member0"); got != "member0,member1 | member0+member1" {
		t.Fatalf("recovered placement = %s", got)
	}
	log, _ := crashNoticeLogs.Load(h)
	notices := log.(*crashNotices)
	notices.mu.Lock()
	defer notices.mu.Unlock()
	for _, notice := range notices.notices {
		if strings.Contains(notice, "disabled=true") {
			t.Fatalf("heartbeat failure disabled a member: %s", notice)
		}
	}
}
