package roamharness

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
)

// KindTool is a code-mode tool on a kind; its Name is its verb (kebab-case), installed under
// the kind's agent form (apps/p4/plugins/harness/thing-tools.ts:16).
type KindTool = HarnessTool

// KindToolsDeclaration is what a kind or workspace kind gives the agent to act on it
// (apps/p4/plugins/harness/thing-tools.ts:19).
type KindToolsDeclaration struct {
	Description  string
	Instructions string
	Tools        func(objects SessionObjects) []KindTool
	Hooks        []durable.HookRegistration
}

// KindToolsEntry is a kind's or workspace kind's declaration in KindTools
// (apps/p4/plugins/harness/thing-tools.ts:31).
type KindToolsEntry struct {
	Kind base.KindName
	KindToolsDeclaration
}

// KindTools is the registry of acting kinds' and workspace kinds' tools by kind name
// (apps/p4/plugins/harness/thing-tools.ts:34).
var KindTools = mustHarnessRegistry[[]KindToolsEntry, map[string]registries.TableItem[KindToolsEntry]](PluginID("kind-tools"), 1)

// RegisterThingTools gives the agent tools on kind's things (apps/p4/plugins/harness/thing-tools.ts:40).
func RegisterThingTools(self host.FacetSelf, kind *things.ThingKind, decl KindToolsDeclaration) error {
	if kind == nil {
		return fmt.Errorf("roamharness: RegisterThingTools requires a non-nil ThingKind")
	}
	return registerKindToolsEntry(self, KindToolsEntry{
		Kind:                 base.KindName(kind.Name),
		KindToolsDeclaration: decl,
	})
}

// RegisterWorkspaceTools gives the agent tools on wsKind's workspaces (apps/p4/plugins/harness/thing-tools.ts:45).
func RegisterWorkspaceTools(self host.FacetSelf, wsKind *things.WorkspaceKindInfo, decl KindToolsDeclaration) error {
	if wsKind == nil {
		return fmt.Errorf("roamharness: RegisterWorkspaceTools requires a non-nil WorkspaceKindInfo")
	}
	return registerKindToolsEntry(self, KindToolsEntry{
		Kind:                 base.KindName(wsKind.Name),
		KindToolsDeclaration: decl,
	})
}

func registerKindToolsEntry(self host.FacetSelf, entry KindToolsEntry) error {
	if cs, ok := self.(*CollectedSelf); ok {
		cs.addKindTools(entry)
		return nil
	}
	return self.Contribute(base.EraseRegistry(KindTools), []KindToolsEntry{entry})
}
