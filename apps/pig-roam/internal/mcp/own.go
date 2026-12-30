package mcp

import (
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
)

// StatusProblem returns the problem carried by status, or nil when connected
// or on the first connect before any failure.
// Upstream: apps/p4/plugins/mcp/own.ts:10.
func StatusProblem(status McpStatus) *Problem {
	if status.Kind == "connected" {
		return nil
	}
	return status.Problem
}

// FirstConnect reports whether status is the initial connecting state before any failure.
// Upstream: apps/p4/plugins/mcp/own.ts:18.
func FirstConnect(status McpStatus) bool {
	return status.Kind == "connecting" && status.Problem == nil
}

// SameTransport reports whether a and b reach a server the same way, field by field.
// Upstream: apps/p4/plugins/mcp/own.ts:23.
func SameTransport(a, b McpTransport) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case "http":
		return a.URL == b.URL
	case "stdio":
		if a.Command != b.Command {
			return false
		}
		if (a.Folder == nil) != (b.Folder == nil) {
			return false
		}
		if a.Folder != nil && *a.Folder != *b.Folder {
			return false
		}
		return slices.Equal(a.Args, b.Args)
	default:
		return false
	}
}

// MCPFlow is the MCP server sign-in flow name (`pi.mcp.server`).
// Upstream: apps/p4/plugins/mcp/own.ts:39.
var MCPFlow = roamauth.FlowOf(McpServerKind.Name)

// Sign-in routes on Pi's own HTTPS origin.
// Upstream: apps/p4/plugins/mcp/own.ts:42-43.
var (
	OAuthStartPath    = PluginRoute("oauth/start")
	OAuthCallbackPath = PluginRoute("oauth/callback")
)

// Sign-in methods for an HTTP MCP server.
// Upstream: apps/p4/plugins/mcp/own.ts:46-47.
const (
	MethodOAuth         = "oauth"
	MethodOAuthLoopback = "oauth-loopback"
)
