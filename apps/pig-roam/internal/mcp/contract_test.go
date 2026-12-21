package mcp

import (
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

func TestSameTransportAndStatusProblem(t *testing.T) {
	t.Run("two transports are the same only field by field", func(t *testing.T) {
		srvFolder := base.FolderPath("/srv")
		stdio := McpTransport{Kind: "stdio", Command: "uvx", Args: []string{"a"}}
		if !SameTransport(stdio, McpTransport{Kind: "stdio", Command: "uvx", Args: []string{"a"}}) {
			t.Fatal("expected identical stdio transports to match")
		}
		if SameTransport(stdio, McpTransport{Kind: "stdio", Command: "uvx", Args: []string{"a", "b"}}) {
			t.Fatal("expected different args to differ")
		}
		if SameTransport(stdio, McpTransport{Kind: "stdio", Command: "uvx", Args: []string{"a"}, Folder: &srvFolder}) {
			t.Fatal("expected folder vs nil folder to differ")
		}
		if SameTransport(stdio, McpTransport{Kind: "http", URL: "https://acme.dev"}) {
			t.Fatal("expected stdio vs http to differ")
		}
		if SameTransport(McpTransport{Kind: "http", URL: "https://a.dev"}, McpTransport{Kind: "http", URL: "https://b.dev"}) {
			t.Fatal("expected different http URLs to differ")
		}
	})

	t.Run("status problem is nil while connected and at first connect", func(t *testing.T) {
		prob := &Problem{Message: Message("closed"), Details: ""}
		if StatusProblem(McpStatus{Kind: "connected"}) != nil {
			t.Fatal("connected should have nil problem")
		}
		if StatusProblem(McpStatus{Kind: "connecting", Problem: nil}) != nil {
			t.Fatal("first connect should have nil problem")
		}
		if got := StatusProblem(McpStatus{Kind: "failed", Problem: prob}); got != prob {
			t.Fatalf("got %v, want %v", got, prob)
		}
		if !FirstConnect(McpStatus{Kind: "connecting", Problem: nil}) {
			t.Fatal("expected FirstConnect true")
		}
		if FirstConnect(McpStatus{Kind: "connecting", Problem: prob}) {
			t.Fatal("expected FirstConnect false when problem is set")
		}
	})
}

func TestMessagesCatalogCompleteness(t *testing.T) {
	keys := []string{
		"plugin", "kindTitle", "tickRead", "tickUse", "tickEdit",
		"connectsThrough", "http", "stdio", "url", "urlPlaceholder",
		"command", "commandPlaceholder", "folder", "folderPlaceholder",
		"stdioLine", "missingUrl", "missingCommand", "badFolder",
		"save", "reconnect", "tools", "noTools", "connecting",
		"connected", "signIn", "failed", "retrying", "details", "copied",
		"unreachable", "notMcp", "serverError", "noProgram", "exited",
		"closed", "timedOut", "connectFailed", "signInNeeded",
		"signInAgainNeeded", "signInBrowser", "signInLoopback",
		"signInStartFailed", "signInAction", "signInAgainAction",
		"signOut", "addressChanged", "stdioNeedsDevice", "notConnected",
		"sourceFixed", "sourceGoneLabel", "sourceGoneProblem",
		"filesTitle", "filesTickRead", "filesTickEdit", "filesNote",
		"machineFile", "projectFile", "filesHidden", "noMachine",
		"filesReading", "filesStopped", "filesNone", "filesOther",
		"notLoaded", "filesNoMachine",
	}
	for _, k := range keys {
		got, err := Messages.T(k)
		if err != nil || got == "" {
			t.Fatalf("Messages.T(%q) = (%q, %v)", k, got, err)
		}
	}
	if got := FormatMessage(Message("connectedTools", 1)); got != "Connected · 1 tool" {
		t.Fatalf("connectedTools(1) = %q", got)
	}
	if got := FormatMessage(Message("connectedTools", 3)); got != "Connected · 3 tools" {
		t.Fatalf("connectedTools(3) = %q", got)
	}
	if got := FormatMessage(Message("httpStatus", 502)); got != "The server answered HTTP 502. Check the address." {
		t.Fatalf("httpStatus(502) = %q", got)
	}
	if got := FormatMessage(Message("signedInThrough", "Radius")); got != "Signed in through Radius" {
		t.Fatalf("signedInThrough = %q", got)
	}
	if got := FormatMessage(Message("fileOff", "/a/mcp.json")); got == "" || got == "fileOff" {
		t.Fatalf("fileOff = %q", got)
	}
	if got := FormatMessage(Message("projectFileOff", "/a/.pi/mcp.json")); got == "" || got == "projectFileOff" {
		t.Fatalf("projectFileOff = %q", got)
	}
}

func TestMcpKindsDefinitionAndEvolution(t *testing.T) {
	if McpServerKind.Name != "pi.mcp.server" {
		t.Fatalf("McpServerKind.Name = %q", McpServerKind.Name)
	}
	if McpServerKind.Contract.Version != 4 {
		t.Fatalf("McpServerKind version = %d, want 4", McpServerKind.Contract.Version)
	}
	if len(McpServerKind.Info.Versions) != 4 {
		t.Fatalf("McpServerKind versions count = %d, want 4", len(McpServerKind.Info.Versions))
	}
	if McpFilesKind.Name != "pi.mcp.files" {
		t.Fatalf("McpFilesKind.Name = %q", McpFilesKind.Name)
	}
	if McpFilesKind.Info.Stacking != things.StackingNearest {
		t.Fatalf("McpFilesKind stacking = %q, want nearest", McpFilesKind.Info.Stacking)
	}
	if McpFilesKind.Info.One == nil || McpFilesKind.Info.One.Name != "mcp.json" {
		t.Fatalf("McpFilesKind.One = %+v", McpFilesKind.Info.One)
	}
	if string(MCPFlow) != "pi.mcp.server" {
		t.Fatalf("MCPFlow = %q", MCPFlow)
	}
	if OAuthStartPath != "/x/pi.mcp/oauth/start" || OAuthCallbackPath != "/x/pi.mcp/oauth/callback" {
		t.Fatalf("routes = %q, %q", OAuthStartPath, OAuthCallbackPath)
	}
}
