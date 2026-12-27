package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/mcp"
	"github.com/Pi-in-Go/PiG/mcp/mcptest"
)

func TestLoggingLevelsAndProtocolModes(t *testing.T) {
	levels := []mcp.LoggingLevel{
		mcp.LoggingLevelDebug,
		mcp.LoggingLevelInfo,
		mcp.LoggingLevelNotice,
		mcp.LoggingLevelWarning,
		mcp.LoggingLevelError,
		mcp.LoggingLevelCritical,
		mcp.LoggingLevelAlert,
		mcp.LoggingLevelEmergency,
	}
	want := []string{"debug", "info", "notice", "warning", "error", "critical", "alert", "emergency"}
	for i, lvl := range levels {
		if string(lvl) != want[i] {
			t.Fatalf("level[%d] = %q, want %q", i, lvl, want[i])
		}
	}
	if mcp.McpProtocolModeAuto != "auto" || mcp.McpProtocolModeStateless != mcp.StatelessProtocolVersion {
		t.Fatalf("protocol modes = %q, %q", mcp.McpProtocolModeAuto, mcp.McpProtocolModeStateless)
	}
}

func TestServerCapabilitiesExtensionsAndSubscriptionClosed(t *testing.T) {
	clientTr, serverTr := mcptest.NewInMemoryTransportPair()
	if err := serverTr.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = serverTr.Close() }()

	var listenReqID *mcp.JSONRPCID
	serverTr.OnMessage(func(msg mcp.JSONRPCMessage) {
		if !msg.IsRequest() {
			return
		}
		id := *msg.ID
		switch msg.Method {
		case "server/discover":
			res := mcp.DiscoverResult{
				SupportedVersions: []string{mcp.StatelessProtocolVersion},
				Capabilities: mcp.ServerCapabilities{
					Extensions: map[string]map[string]any{
						"io.example/upload": {"maxBytes": 1024},
					},
					Tools: &mcp.ListChangedCapability{},
				},
			}
			raw, _ := json.Marshal(res)
			_ = serverTr.Send(context.Background(), mcp.NewResult(id, raw))
		case "subscriptions/listen":
			listenReqID = &id
			ackParams, _ := json.Marshal(map[string]any{
				"notifications": map[string]any{"toolsListChanged": true},
				"_meta":         map[string]any{"io.modelcontextprotocol/subscriptionId": id},
			})
			ack := mcp.NewNotification("notifications/subscriptions/acknowledged", ackParams)
			_ = serverTr.Send(context.Background(), ack)
		}
	})

	client := mcp.NewClient(mcp.ClientOptions{
		Implementation: mcp.Implementation{Name: "test", Version: "1.0.0"},
		Protocol:       mcp.McpProtocolModeStateless,
		LogLevel:       mcp.LoggingLevelWarning,
	})
	if _, err := client.Connect(context.Background(), clientTr); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer func() { _ = client.Close() }()

	caps := client.ServerCapabilities()
	if caps == nil || caps.Extensions == nil {
		t.Fatalf("ServerCapabilities.Extensions missing: %+v", caps)
	}
	extCfg, ok := caps.Extensions["io.example/upload"]
	if !ok || extCfg["maxBytes"] != float64(1024) {
		t.Fatalf("unexpected extension capability: %+v", caps.Extensions)
	}

	wantTools := true
	sub, err := client.Listen(context.Background(), mcp.SubscriptionFilter{ToolsListChanged: &wantTools})
	if err != nil {
		t.Fatalf("Listen failed: %v", err)
	}
	if sub.Notifications.ToolsListChanged == nil || !*sub.Notifications.ToolsListChanged {
		t.Fatalf("expected ToolsListChanged=true, got %+v", sub.Notifications)
	}
	// Server ends the subscription cleanly; Closed() must resolve with nil.
	_ = serverTr.Send(context.Background(), mcp.NewResult(*listenReqID, json.RawMessage(`{}`)))
	select {
	case err := <-sub.Closed():
		if err != nil {
			t.Fatalf("sub.Closed() = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for sub.Closed()")
	}
}

func TestExtensionResultHandlerInvocationAndError(t *testing.T) {
	clientTr, serverTr := mcptest.NewInMemoryTransportPair()
	if err := serverTr.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = serverTr.Close() }()

	calls := 0
	serverTr.OnMessage(func(msg mcp.JSONRPCMessage) {
		if !msg.IsRequest() {
			return
		}
		id := *msg.ID
		switch msg.Method {
		case "server/discover":
			_ = serverTr.Send(context.Background(), mcp.NewResult(id, json.RawMessage(`{"supportedVersions":["2026-07-28"],"capabilities":{"tools":{}}}`)))
		case "tools/call":
			calls++
			if calls == 1 {
				_ = serverTr.Send(context.Background(), mcp.NewResult(id, json.RawMessage(`{"resultType":"upload_required","uploadId":"u1"}`)))
				return
			}
			_ = serverTr.Send(context.Background(), mcp.NewResult(id, json.RawMessage(`{"content":[{"type":"text","text":"done"}]}`)))
		}
	})

	client := mcp.NewClient(mcp.ClientOptions{
		Implementation: mcp.Implementation{Name: "test", Version: "1.0.0"},
		Protocol:       mcp.McpProtocolModeStateless,
	})
	if _, err := client.Connect(context.Background(), clientTr); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()

	var seenResultType string
	var handler mcp.ExtensionResultHandler = func(_ context.Context, raw json.RawMessage) (string, error) {
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			return "", err
		}
		seenResultType, _ = obj["resultType"].(string)
		return "state-after-upload", nil
	}
	res, err := client.CallTool(context.Background(), "upload", nil, mcp.RequestOptions{
		OnExtensionResult: handler,
	})
	if err != nil {
		t.Fatalf("CallTool with ExtensionResultHandler failed: %v", err)
	}
	if seenResultType != "upload_required" || calls != 2 || len(res.Content) != 1 {
		t.Fatalf("unexpected result: seen=%q calls=%d res=%+v", seenResultType, calls, res)
	}

	// Handler error fails the request without retrying.
	calls = 0
	boom := errors.New("upload rejected")
	var failing mcp.ExtensionResultHandler = func(_ context.Context, _ json.RawMessage) (string, error) {
		return "", boom
	}
	_, err = client.CallTool(context.Background(), "upload", nil, mcp.RequestOptions{
		OnExtensionResult: failing,
	})
	if !errors.Is(err, boom) || calls != 1 {
		t.Fatalf("expected boom with 1 call, got err=%v calls=%d", err, calls)
	}
}

func TestStreamableHTTPTransportSendAndHeaderSender(t *testing.T) {
	var gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("Mcp-Param-Tenant")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`))
	}))
	defer srv.Close()

	tr, err := mcp.NewStreamableHTTPTransport(mcp.StreamableHTTPTransportOptions{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	tr.SetProtocolVersion(mcp.StatelessProtocolVersion)
	if err := tr.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tr.Close() }()

	var iface mcp.Transport = tr
	hs, ok := iface.(mcp.HeaderSender)
	if !ok || !hs.SendsHeaders() {
		t.Fatalf("StreamableHTTPTransport must implement HeaderSender with SendsHeaders()=true")
	}

	gotMsg := make(chan mcp.JSONRPCMessage, 1)
	iface.OnMessage(func(m mcp.JSONRPCMessage) { gotMsg <- m })

	req := mcp.NewRequest(mcp.NumberID(1), "tools/call", json.RawMessage(`{"name":"ping"}`))
	if err := mcp.SendWithOptions(context.Background(), hs, req, mcp.McpTransportSendOptions{Headers: map[string]string{"Mcp-Param-Tenant": "acme"}}); err != nil {
		t.Fatalf("SendWithOptions failed: %v", err)
	}
	if gotHeader != "acme" {
		t.Fatalf("Mcp-Param-Tenant = %q, want acme", gotHeader)
	}
	select {
	case m := <-gotMsg:
		if !m.IsResponse() {
			t.Fatalf("expected response message, got %+v", m)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for response")
	}

	// Plain Transport.Send also works.
	if err := iface.Send(context.Background(), req); err != nil {
		t.Fatalf("Transport.Send failed: %v", err)
	}
}
