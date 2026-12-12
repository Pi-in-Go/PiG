package subprocess

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

func TestPendingNamespaceRoundTrip(t *testing.T) {
	host := newWireHost(t)
	owner := newWireExt(t)
	if _, err := loadWireExt(t, host, owner, &RegisterPayload{Name: "owner"}); err != nil {
		t.Fatal(err)
	}
	reader := newWireExt(t)
	if _, err := loadWireExt(t, host, reader, &RegisterPayload{Name: "reader"}); err != nil {
		t.Fatal(err)
	}

	// Register a pending namespace from owner.
	regRes := owner.call(CallRegisterPendingNamespace, PendingNamespaceRegisterArgs{
		Namespace: extension.ToolNamespace{
			Name:         "mcp__lab",
			Aliases:      []string{"lab"},
			Description:  "Lab server",
			Instructions: "Use carefully.",
		},
	}, "")
	if regRes.Error != nil {
		t.Fatalf("registerPendingNamespace error: %+v", regRes.Error)
	}
	var reg PendingNamespaceRegisterResult
	if err := json.Unmarshal(regRes.Result, &reg); err != nil {
		t.Fatal(err)
	}
	if reg.ID == "" {
		t.Fatal("expected non-empty settlement ID")
	}

	// Also register an in-process pending namespace directly on the runtime.
	inProcReady, inProcSettle := extension.NewPendingNamespaceReady()
	host.Runtime().RegisterPendingNamespace(extension.ToolNamespace{Name: "mcp__inproc"}, inProcReady)

	// Reader sees both pending namespaces via getPendingNamespaces.
	listRes := reader.call(CallGetPendingNamespaces, struct{}{}, "")
	if listRes.Error != nil {
		t.Fatalf("getPendingNamespaces error: %+v", listRes.Error)
	}
	var listed PendingNamespacesResult
	if err := json.Unmarshal(listRes.Result, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Namespaces) != 2 {
		t.Fatalf("pending namespaces = %+v, want 2", listed.Namespaces)
	}
	if listed.Namespaces[0].Namespace.Name != "mcp__lab" || listed.Namespaces[0].ID != reg.ID {
		t.Fatalf("first entry = %+v, want mcp__lab (%s)", listed.Namespaces[0], reg.ID)
	}
	if listed.Namespaces[1].Namespace.Name != "mcp__inproc" || listed.Namespaces[1].ID == "" {
		t.Fatalf("second entry = %+v, want mcp__inproc with non-empty ID", listed.Namespaces[1])
	}
	inProcID := listed.Namespaces[1].ID

	// Reader waits on owner's pending namespace; owner settles it successfully.
	waitDone := make(chan *CallResultPayload, 1)
	go func() {
		waitDone <- reader.call(CallWaitPendingNamespace, PendingNamespaceWaitArgs(reg), "")
	}()
	time.Sleep(20 * time.Millisecond)
	settleRes := owner.call(CallSettlePendingNamespace, PendingNamespaceSettleArgs{ID: reg.ID}, "")
	if settleRes.Error != nil {
		t.Fatalf("settlePendingNamespace error: %+v", settleRes.Error)
	}
	waitRes := <-waitDone
	if waitRes.Error != nil {
		t.Fatalf("waitPendingNamespace error: %+v", waitRes.Error)
	}
	var waitOut PendingNamespaceWaitResult
	if err := json.Unmarshal(waitRes.Result, &waitOut); err != nil {
		t.Fatal(err)
	}
	if waitOut.Error != "" {
		t.Fatalf("waitPendingNamespace result error = %q, want empty", waitOut.Error)
	}

	// Settle the in-process namespace with an error and verify wait returns it.
	inProcSettle(errors.New("server failed to start"))
	inProcWaitRes := reader.call(CallWaitPendingNamespace, PendingNamespaceWaitArgs{ID: inProcID}, "")
	if inProcWaitRes.Error != nil {
		t.Fatalf("in-proc waitPendingNamespace call error: %+v", inProcWaitRes.Error)
	}
	var inProcWaitOut PendingNamespaceWaitResult
	if err := json.Unmarshal(inProcWaitRes.Result, &inProcWaitOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(inProcWaitOut.Error, "server failed to start") {
		t.Fatalf("in-proc wait error = %q, want 'server failed to start'", inProcWaitOut.Error)
	}

	// After both settled, getPendingNamespaces returns empty.
	listRes = reader.call(CallGetPendingNamespaces, struct{}{}, "")
	if listRes.Error != nil {
		t.Fatal(listRes.Error)
	}
	if err := json.Unmarshal(listRes.Result, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Namespaces) != 0 {
		t.Fatalf("after settle, pending namespaces = %+v, want empty", listed.Namespaces)
	}
}

func TestPendingNamespaceSettlesOnOwnerDisconnect(t *testing.T) {
	host := newWireHost(t)
	owner := newWireExt(t)
	if _, err := loadWireExt(t, host, owner, &RegisterPayload{Name: "owner"}); err != nil {
		t.Fatal(err)
	}

	regRes := owner.call(CallRegisterPendingNamespace, PendingNamespaceRegisterArgs{
		Namespace: extension.ToolNamespace{Name: "mcp__ephemeral"},
	}, "")
	if regRes.Error != nil {
		t.Fatal(regRes.Error)
	}
	pending := host.Runtime().GetPendingNamespaces()
	if len(pending) != 1 || pending[0].Namespace.Name != "mcp__ephemeral" {
		t.Fatalf("runtime pending = %+v, want [mcp__ephemeral]", pending)
	}
	ready := pending[0].Ready

	// Release owner's extension API (as happens on disconnect/unload).
	host.mu.Lock()
	me := host.exts["owner"]
	host.mu.Unlock()
	host.releaseExtensionAPI(me, nil)

	select {
	case <-ready.Done():
		if ready.Err() == nil {
			t.Fatal("expected disconnect error on pending namespace ready")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pending namespace did not settle on owner disconnect")
	}
}
