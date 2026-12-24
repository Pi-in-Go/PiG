// SPDX-License-Identifier: MIT

package runtime

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/tools"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mcp"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/prompt"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/subagents"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// registerGlobalThings registers the kinds whose one thing each plugin seeds in Global, under the names upstream's
// kinds declare (`seed`). A place makes no second one: these settings are the whole server's, so only the plugin
// makes them.
func registerGlobalThings(w *things.World) error {
	declared := []*things.ThingKind{
		tools.CodingToolsKind,
		subagents.SubagentToolsKind,
		mcp.McpFilesKind,
		prompt.AgentsFilesKind,
		prompt.SkillsKind,
		prompt.TemplatesKind,
	}
	for _, kind := range declared {
		global := *kind
		global.Info.Makers = things.MakersPlugin
		w.RegisterKind(&global)
	}
	// Upstream public-address/contract.ts, ports/contract.ts and secrets/vault-settings.ts.
	view := things.Message(things.MsgTickPresent)
	for _, seed := range []struct {
		kind, name string
		audience   things.TickFor
	}{
		{"pi.public-address.address", "Public address", things.TickForAll},
		{"pi.ports.forwards", "Port forwards", things.TickForAll},
		{"pi.secrets.settings", "Vault", things.TickForPeople},
	} {
		kind, err := things.DefineThing(seed.kind, things.ThingDeclaration{
			Version: 1,
			Ticks:   map[string]things.TickDeclaration{"read": {Label: &view, For: seed.audience}},
			One:     &things.OneThingDeclaration{Name: seed.name, Input: map[string]any{}},
		})
		if err != nil {
			return fmt.Errorf("define %s: %w", seed.kind, err)
		}
		w.RegisterKind(kind)
	}
	return nil
}
