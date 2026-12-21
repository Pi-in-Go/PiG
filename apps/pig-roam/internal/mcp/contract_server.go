package mcp

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// McpSignInSource is a server-only sign-in source contributed by another plugin
// (e.g., Pi's Radius sign-in for Radius's MCP server) so an MCP server reaches
// its address with that sign-in's token without ever changing or exposing it.
// Upstream: apps/p4/plugins/mcp/contract.server.ts:24-32.
type McpSignInSource struct {
	Source    string
	Maker     base.PluginName
	Label     contracts.MessageData
	SignedOut contracts.MessageData
	URL       func() (string, bool)
	Token     func(ctx context.Context) (string, bool, error)
	Changes   WatchableAny
	Gone      func(ctx context.Context, server McpServerID) error
}

// WatchableAny is a minimal change-notifying value source for McpSignInSource.Changes.
type WatchableAny interface {
	Value() any
	Watch(ctx context.Context, onChange func(any)) (stop func(), err error)
}

// McpSignInSourcesRegistry is `pi.mcp.sign-in-sources` v1.
// The first contribution by plugin name keeps a source name; a duplicate is reported.
// Upstream: apps/p4/plugins/mcp/contract.server.ts:35-38.
var McpSignInSourcesRegistry = mustDefineSignInSourcesRegistry()

func mustDefineSignInSourcesRegistry() registries.Registry[[]McpSignInSource, map[string]McpSignInSource] {
	r, err := registries.DefineRegistry[[]McpSignInSource, map[string]McpSignInSource](
		PluginID("sign-in-sources"),
		registries.DefineRegistryOptions{Version: 1},
	)
	if err != nil {
		panic(fmt.Sprintf("mcp: define McpSignInSources: %v", err))
	}
	return r
}

// ComposeSignInSources composes McpSignInSources with first-wins per source name
// and reports duplicates to ctx.
// Upstream: apps/p4/plugins/mcp/server.ts:20-29.
func ComposeSignInSources(
	table registries.RegistryTable[[]McpSignInSource],
	ctx registries.ComposeContext,
) (map[string]McpSignInSource, error) {
	byName := make(map[string]McpSignInSource)
	owners := make(map[string]string)
	for _, entry := range table {
		for _, src := range entry.Value {
			if prev, exists := owners[src.Source]; exists {
				ctx.Report(registries.RegistryConflict{
					Message: fmt.Sprintf("sign-in source %q is already registered", src.Source),
					Plugins: []string{prev, entry.Plugin},
				})
				continue
			}
			owners[src.Source] = entry.Plugin
			byName[src.Source] = src
		}
	}
	return byName, nil
}

// ServeSignInSources serves McpSignInSourcesRegistry on h.
func ServeSignInSources(h host.FacetHost) error {
	return h.Serve(
		base.EraseRegistry(McpSignInSourcesRegistry),
		registries.RegistryProvider[[]McpSignInSource, map[string]McpSignInSource]{
			Compose: ComposeSignInSources,
		}.Erase(),
		host.ServeOptions{},
	)
}
