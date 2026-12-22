// Package mcp ports upstream apps/p4/plugins/mcp (pi.mcp): MCP server things
// (HTTP & stdio), OAuth sign-in flows and HTTP callback routes, sign-in sources,
// persistent server/files stores, file-configured stdio servers (`mcp.json`) per
// location, live status projection, and session worker code-mode tools.
package mcp

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// PluginName is the mcp plugin's declared name (`pi.mcp`).
// Upstream: apps/p4/plugins/mcp/plugin.ts:7.
const PluginName = "pi.mcp"

// PluginNamespace is the validated PluginNamespace for pi.mcp.
var PluginNamespace = mustPluginNamespace(PluginName)

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(fmt.Sprintf("mcp: plugin namespace %q: %v", name, err))
	}
	return ns
}

// PluginID builds a `pi.mcp.<short>` identifier.
// Upstream: apps/p4/plugins/mcp/plugin.ts:7.
func PluginID(short string) string {
	id, err := PluginNamespace.ID(short)
	if err != nil {
		panic(fmt.Sprintf("mcp: plugin id %q: %v", short, err))
	}
	return id
}

// PluginRoute builds a `/x/pi.mcp/<path>` HTTP route path.
// Upstream: apps/p4/plugins/mcp/plugin.ts (`mcpPlugin.route`).
func PluginRoute(routePath string) string {
	return "/x/" + PluginName + "/" + routePath
}

func optProp(name string, schema contracts.Schema) contracts.Property {
	return contracts.Prop(name, contracts.Opt(schema))
}

func forwardMember(self host.Self, ref *host.Reference, member string) chord.Watchable[delta.JsonValue] {
	return self.Derive([]any{ref.Member(member)}, func(vals []any) (delta.JsonValue, error) {
		if len(vals) == 0 {
			return nil, nil
		}
		return vals[0], nil
	})
}

// ClientInfo identifies Pi to MCP servers during `initialize`.
// Upstream: apps/p4/plugins/mcp/connection.ts:164, file-server.ts:261.
var ClientInfo = struct {
	Name    string
	Title   string
	Version string
}{
	Name:    "pi",
	Title:   "PiG Roam",
	Version: "1",
}

// Problem is a person-facing failure summary paired with sanitized diagnostic details.
// Upstream: @earendil-works/p4/v1 Problem.
type Problem struct {
	Message contracts.MessageData `json:"message"`
	Details string                `json:"details"`
}

// ProblemSchema is the Chord schema for Problem.
var ProblemSchema = contracts.Obj(
	contracts.Prop("message", contracts.MessageSchema),
	contracts.Prop("details", contracts.Str()),
)

func problemToJSON(p *Problem) delta.JsonValue {
	if p == nil {
		return nil
	}
	return delta.JsonObjectOf(
		"message", messageDataToJSON(p.Message),
		"details", p.Details,
	)
}

func messageDataToJSON(msg contracts.MessageData) *delta.JsonObject {
	params := make([]any, len(msg.Params))
	copy(params, msg.Params)
	return delta.JsonObjectOf(
		"namespace", msg.Namespace,
		"key", msg.Key,
		"params", params,
	)
}

func invalidArgsError(msg string, personMsg ...contracts.MessageData) *data.ChordError {
	details := delta.JsonObjectOf("kind", "args")
	if len(personMsg) > 0 {
		details.Set("message", messageDataToJSON(personMsg[0]))
	}
	return data.NewChordError(data.ChordErrorInit{
		Code:    data.CodeInvalid,
		Message: msg,
		Details: details,
	}, nil)
}

func forbiddenError(msg string, personMsg ...contracts.MessageData) *data.ChordError {
	var details *delta.JsonObject
	if len(personMsg) > 0 {
		details = delta.JsonObjectOf("message", messageDataToJSON(personMsg[0]))
	}
	return data.Forbidden(msg, details)
}
