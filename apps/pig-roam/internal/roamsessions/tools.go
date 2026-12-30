package roamsessions

import (
	"context"
	"fmt"
)

// The sessions plugin's tools for a session's agents:
//   - Session defaults (`pi__sessions__defaults`: make, read, edit)
//   - Session workspace (`pi__sessions__session`: make, read, edit — `session_tools.go`)
//
// Upstream: apps/p4/plugins/sessions/tools.ts.

// DefaultsToolsDescription is the toolset description for SessionDefaultsKind.
const DefaultsToolsDescription = "Session defaults: what a new session made at or below their place starts with."

// DefaultsFromNote is how defaults tool descriptions explain where a defaults id comes from.
var DefaultsFromNote = fmt.Sprintf("`defaults` from %s or a make's answer", AgentToolName(WorkspaceContractName, "things"))

// DefaultsFieldsPatch represents partial fields passed to `make` or `edit` on
// Session defaults. Explicit Has* flags distinguish omitted fields from `null`.
type DefaultsFieldsPatch struct {
	HasModel     bool         `json:"-"`
	Model        *ModelChoice `json:"model,omitempty"`
	HasLocation  bool         `json:"-"`
	Location     *Location    `json:"location,omitempty"`
	Shared       *bool        `json:"shared,omitempty"`
	HasOpensWith bool         `json:"-"`
	OpensWith    *ViewID      `json:"opensWith,omitempty"`
}

// MergeDefaults applies patch on top of base, replacing only the fields present
// in patch and keeping all omitted fields from base.
func MergeDefaults(base SessionDefaults, patch DefaultsFieldsPatch) SessionDefaults {
	out := base
	if patch.HasModel {
		out.Model = patch.Model
	}
	if patch.HasLocation {
		out.Location = patch.Location
	}
	if patch.Shared != nil {
		out.Shared = *patch.Shared
	}
	if patch.HasOpensWith {
		out.OpensWith = patch.OpensWith
	}
	return out
}

// MakeDefaultsArgs are the arguments to `pi__sessions__defaults__make`.
type MakeDefaultsArgs struct {
	Workspace *WorkspaceID
	Name      string // defaults to "Defaults" when empty
	DefaultsFieldsPatch
}

// MakeDefaultsResult is the structured result of `pi__sessions__defaults__make`.
type MakeDefaultsResult struct {
	Defaults SessionDefaultsID `json:"defaults"`
}

// ReadDefaultsArgs are the arguments to `pi__sessions__defaults__read`.
type ReadDefaultsArgs struct {
	Defaults SessionDefaultsID `json:"defaults"`
}

// EditDefaultsArgs are the arguments to `pi__sessions__defaults__edit`.
type EditDefaultsArgs struct {
	Defaults SessionDefaultsID `json:"defaults"`
	DefaultsFieldsPatch
}

// DefaultsThingHandle is a SessionDefaults thing opened for read or edit.
type DefaultsThingHandle interface {
	HasTick(tick string) bool
	Defaults() SessionDefaults
	SetFields(ctx context.Context, patch DefaultsFieldsPatch) (SessionDefaults, error)
}

// DefaultsToolBackend abstracts the workspace/thing calls used by
// `pi__sessions__defaults`'s `make`, `read`, and `edit` tools.
type DefaultsToolBackend interface {
	InEffectAt(ctx context.Context, workspace *WorkspaceID) (DefaultsThingHandle, error)
	MakeDefaults(ctx context.Context, workspace *WorkspaceID, name string, initial SessionDefaults) (SessionDefaultsID, error)
	OpenDefaultsWith(ctx context.Context, id SessionDefaultsID, tick string) (DefaultsThingHandle, error)
}

// DefaultsToolSet exposes the `make`, `read`, and `edit` tools of
// `pi__sessions__defaults`.
// Upstream: apps/p4/plugins/sessions/tools.ts (`makeDefaults`, `readDefaults`, `editDefaults`).
type DefaultsToolSet struct {
	Backend DefaultsToolBackend
}

// Make executes `pi__sessions__defaults__make`: reads the nearest defaults in
// effect at workspace (falling back to FirstDefaults if absent or lacking
// `read`), overlays the provided fields, and creates an Override here with
// default name "Defaults".
func (d *DefaultsToolSet) Make(ctx context.Context, args MakeDefaultsArgs) (MakeDefaultsResult, error) {
	if d == nil || d.Backend == nil {
		return MakeDefaultsResult{}, invalidArgs("sessions: nil defaults tool backend")
	}
	name := args.Name
	if name == "" {
		name = "Defaults"
	}
	if len(name) > 200 {
		return MakeDefaultsResult{}, invalidArgs("sessions: defaults name too long")
	}
	from := FirstDefaults
	nearest, err := d.Backend.InEffectAt(ctx, args.Workspace)
	if err != nil {
		return MakeDefaultsResult{}, err
	}
	if nearest != nil && nearest.HasTick("read") {
		from = nearest.Defaults()
	}
	merged := MergeDefaults(from, args.DefaultsFieldsPatch)
	id, err := d.Backend.MakeDefaults(ctx, args.Workspace, name, merged)
	if err != nil {
		return MakeDefaultsResult{}, err
	}
	return MakeDefaultsResult{Defaults: id}, nil
}

// Read executes `pi__sessions__defaults__read` (`replay: "safe"`).
func (d *DefaultsToolSet) Read(ctx context.Context, args ReadDefaultsArgs) (SessionDefaults, error) {
	if d == nil || d.Backend == nil {
		return SessionDefaults{}, invalidArgs("sessions: nil defaults tool backend")
	}
	if args.Defaults == "" {
		return SessionDefaults{}, invalidArgs("sessions: defaults id is required")
	}
	thing, err := d.Backend.OpenDefaultsWith(ctx, args.Defaults, "read")
	if err != nil {
		return SessionDefaults{}, err
	}
	return thing.Defaults(), nil
}

// Edit executes `pi__sessions__defaults__edit`: opens the defaults thing with
// `edit` and applies only the provided fields via `setFields` in one store commit.
func (d *DefaultsToolSet) Edit(ctx context.Context, args EditDefaultsArgs) (SessionDefaults, error) {
	if d == nil || d.Backend == nil {
		return SessionDefaults{}, invalidArgs("sessions: nil defaults tool backend")
	}
	if args.Defaults == "" {
		return SessionDefaults{}, invalidArgs("sessions: defaults id is required")
	}
	thing, err := d.Backend.OpenDefaultsWith(ctx, args.Defaults, "edit")
	if err != nil {
		return SessionDefaults{}, err
	}
	return thing.SetFields(ctx, args.DefaultsFieldsPatch)
}

// ToolDescriptor describes one tool contributed by the sessions plugin.
type ToolDescriptor struct {
	Kind        string
	Name        string
	FullName    string
	Description string
	ReplaySafe  bool
}

// SessionPluginTools describes all six tools registered by `tools.ts`:
// `pi__sessions__defaults__{make,read,edit}` and
// `pi__sessions__session__{make,read,edit}`.
// Upstream: apps/p4/plugins/sessions/tools.ts (`sessionTools`).
func SessionPluginTools() []ToolDescriptor {
	return []ToolDescriptor{
		{
			Kind:        SessionDefaultsKindName,
			Name:        "make",
			FullName:    AgentToolName(SessionDefaultsKindName, "make"),
			Description: "Makes session defaults in your session, or in a place, starting from those in effect there; the fields you give replace theirs.",
		},
		{
			Kind:        SessionDefaultsKindName,
			Name:        "read",
			FullName:    AgentToolName(SessionDefaultsKindName, "read"),
			Description: fmt.Sprintf("Reads session defaults' values (%s).", DefaultsFromNote),
			ReplaySafe:  true,
		},
		{
			Kind:        SessionDefaultsKindName,
			Name:        "edit",
			FullName:    AgentToolName(SessionDefaultsKindName, "edit"),
			Description: fmt.Sprintf("Changes session defaults you may edit (%s): the fields you give replace theirs, the others stay. Answers the values as set.", DefaultsFromNote),
		},
		{
			Kind:        SessionWorkspaceName,
			Name:        "make",
			FullName:    AgentToolName(SessionWorkspaceName, "make"),
			Description: "Makes a session in a workspace: a place with an agent of its own.",
		},
		{
			Kind:        SessionWorkspaceName,
			Name:        "read",
			FullName:    AgentToolName(SessionWorkspaceName, "read"),
			Description: "Reads your session's settings: name, model, location, shared, and opensWith.",
			ReplaySafe:  true,
		},
		{
			Kind:        SessionWorkspaceName,
			Name:        "edit",
			FullName:    AgentToolName(SessionWorkspaceName, "edit"),
			Description: "Changes your session's settings: the fields you give change, the others stay.",
		},
	}
}
