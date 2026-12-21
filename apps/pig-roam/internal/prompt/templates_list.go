package prompt

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Ported from apps/p4/plugins/prompt/templates-list.ts.

// TemplateSource is the switch a prompt template comes by ("user" or "project") (templates-list.ts:28-31).
type TemplateSource = Source

// Template is one discovered prompt template (templates-list.ts:37-46).
type Template struct {
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	ArgumentHint string         `json:"argumentHint,omitempty"`
	Path         string         `json:"path"`
	Source       TemplateSource `json:"source"`
}

func (t Template) EntryName() string   { return t.Name }
func (t Template) EntryPath() string   { return t.Path }
func (t Template) EntrySource() Source { return t.Source }

// FoundTemplatesResult is the "found" outcome of a templates look (templates-list.ts:62).
type FoundTemplatesResult struct {
	Kind      LookedKind `json:"kind"` // always LookedFound
	Templates []Template `json:"templates"`
}

// TemplatesFound is the live state of TemplatesList: reading, failed, or found (templates-list.ts:52-59).
type TemplatesFound struct {
	Kind      LookedKind `json:"kind"`
	Templates []Template `json:"templates,omitempty"`
}

// Chord schemas mirroring templates-list.ts.
var (
	TemplateSourceSchema = contracts.OneOf(string(SourceUser), string(SourceProject))

	TemplateSchema = contracts.Obj(
		contracts.Prop("name", contracts.Str()),
		contracts.Prop("description", contracts.Str()),
		contracts.Prop("argumentHint", contracts.Opt(contracts.Str())),
		contracts.Prop("path", contracts.Str()),
		contracts.Prop("source", TemplateSourceSchema),
	)

	TemplatesFoundSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("reading"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("failed"))),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("found")),
			contracts.Prop("templates", contracts.Arr(TemplateSchema)),
		),
	})
)

// TemplatesList is the remote Chord contract `pi.prompt.templates-list` v1 (templates-list.ts:68-75).
var TemplatesList = mustRemoteContract(PluginID("templates-list"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("workspace", contracts.Str()),
		contracts.Prop("machine", ListedMachineSchema),
		contracts.Prop("folder", ListedFolderSchema),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: ptrSchema(contracts.Obj(contracts.Prop("kind", contracts.Str()))),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("templates", TemplatesFoundSchema),
	},
})
