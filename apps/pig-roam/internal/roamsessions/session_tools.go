package roamsessions

import (
	"context"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
)

// The session's own tools for its agents (`pi__sessions__session`: make, read,
// edit): reading and editing the calling session's settings (`name`, `model`,
// `location`, `shared`, `opensWith`, plus `thinking` alone), with tick checks
// before the first write and main-vs-subagent scoping.
// Upstream: apps/p4/plugins/sessions/session-tools.ts.

// SessionToolsDescription is the toolset description for SessionWorkspace.
const SessionToolsDescription = "Sessions: places with an agent of their own; make one in a workspace, read and edit your own."

// ModelProviderV1Name is the upstream model provider interface name used in tool descriptions.
const ModelProviderV1Name = "pi.providers.model-provider"

// WorkspaceContractName is the upstream workspace contract name used in tool descriptions.
const WorkspaceContractName = "pi.things.workspace"

// AgentToolName formats a qualified agent tool name `<kind>__<tool>` where
// dots in kind are replaced with double underscores (upstream `agentTool`).
func AgentToolName(kind, tool string) string {
	return strings.ReplaceAll(kind, ".", "__") + "__" + tool
}

// OpensWithInfo represents a workspace's opensWith value (`{ kind: "view", view }` or nil).
type OpensWithInfo struct {
	Kind string `json:"kind"` // "view"
	View ViewID `json:"view"`
}

// WorkspaceInfo holds the session workspace's fields read by session tools.
type WorkspaceInfo struct {
	Workspace WorkspaceID
	Present   bool
	Name      string
	Private   bool
	OpensWith *OpensWithInfo
}

// ConversationChoiceRow is one conversation's own overrides on the agent thing.
type ConversationChoiceRow struct {
	Conversation ConversationKey
	Model        *ModelChoice
	Location     *Location
}

// SessionWorkspaceHandle is the session's own workspace object held by the worker.
type SessionWorkspaceHandle interface {
	Info() WorkspaceInfo
	HasTick(tick string) bool
	SetName(ctx context.Context, name string) error
	SetOpensWith(ctx context.Context, opensWith *OpensWithInfo) error
	SetPrivate(ctx context.Context, private bool) error
	MakeSession(ctx context.Context, args MakeSessionArgs) (SessionID, error)
}

// SessionAgentHandle is the session's own agent thing held by the worker.
type SessionAgentHandle interface {
	HasTick(tick string) bool
	Main() (ConversationKey, bool)
	Model() *ModelChoice
	Location() *Location
	SettingsRows(ctx context.Context) ([]ConversationChoiceRow, error)
	SetModel(ctx context.Context, conversation *ConversationKey, model *ModelChoice) error
	MoveLocation(ctx context.Context, conversation *ConversationKey, location *Location) error
}

// RunningAgentState is what the calling conversation's Durable agent runs on now.
type RunningAgentState struct {
	Provider      ProviderID
	ModelID       ModelID
	HasModel      bool
	ThinkingLevel ThinkingLevel
}

// ToolCallContext provides the calling conversation's identity, ownership,
// and running model state for session tool execution.
type ToolCallContext interface {
	ConversationID() durable.ConversationId
	IsTopLevel(ctx context.Context) (bool, error)
	RunningAgent(ctx context.Context) (RunningAgentState, error)
}

// MainConversationProvider returns the worker's known main conversation key.
type MainConversationProvider interface {
	MainConversation(ctx context.Context) (ConversationKey, bool, error)
}

// MainConversationFunc adapts a function to MainConversationProvider.
type MainConversationFunc func(ctx context.Context) (ConversationKey, bool, error)

// MainConversation implements MainConversationProvider.
func (f MainConversationFunc) MainConversation(ctx context.Context) (ConversationKey, bool, error) {
	return f(ctx)
}

// MakeSessionArgs are the arguments to `pi__sessions__session__make`.
type MakeSessionArgs struct {
	Workspace   WorkspaceID  `json:"workspace"`
	Name        string       `json:"name"`
	HasModel    bool         `json:"-"`
	Model       *ModelChoice `json:"model,omitempty"`
	HasLocation bool         `json:"-"`
	Location    *Location    `json:"location,omitempty"`
	Shared      *bool        `json:"shared,omitempty"`
}

// MakeSessionResult is the structured result of `pi__sessions__session__make`.
type MakeSessionResult struct {
	Session SessionID `json:"session"`
}

// SessionSettingsSnapshot is the result of `pi__sessions__session__read`.
type SessionSettingsSnapshot struct {
	Name      string       `json:"name"`
	Model     *ModelChoice `json:"model"`
	Location  *Location    `json:"location"`
	Shared    bool         `json:"shared"`
	OpensWith *ViewID      `json:"opensWith"`
}

// EditSessionArgs are the arguments to `pi__sessions__session__edit`.
// Explicit Has* flags distinguish omitted fields from explicit `null`.
type EditSessionArgs struct {
	Name         *string        `json:"name,omitempty"`
	HasModel     bool           `json:"-"`
	Model        *ModelChoice   `json:"model,omitempty"`
	HasLocation  bool           `json:"-"`
	Location     *PlaceInput    `json:"location,omitempty"`
	Shared       *bool          `json:"shared,omitempty"`
	HasOpensWith bool           `json:"-"`
	OpensWith    *ViewID        `json:"opensWith,omitempty"`
	Thinking     *ThinkingLevel `json:"thinking,omitempty"`
}

// EditSessionResult is the result of `pi__sessions__session__edit`.
type EditSessionResult struct {
	SessionSettingsSnapshot
	Note string `json:"note"`
}

// SessionToolSet exposes the `make`, `read`, and `edit` tools of
// `pi__sessions__session` against a session's workspace, agent thing, machine
// lookup, and worker settings.
// Upstream: apps/p4/plugins/sessions/session-tools.ts (`sessionToolsOf`).
type SessionToolSet struct {
	Here     SessionWorkspaceHandle
	Agent    SessionAgentHandle
	Machines MachinesLookup
	Settings MainConversationProvider
}

// Make executes `pi__sessions__session__make`.
func (s *SessionToolSet) Make(ctx context.Context, args MakeSessionArgs) (MakeSessionResult, error) {
	if s == nil || s.Here == nil {
		return MakeSessionResult{}, invalidArgs("sessions: nil session workspace handle")
	}
	if args.Workspace == "" {
		return MakeSessionResult{}, invalidArgs("sessions: workspace is required")
	}
	if len(args.Name) < 1 || len(args.Name) > 200 {
		return MakeSessionResult{}, invalidArgs("sessions: name must be 1..200 characters")
	}
	id, err := s.Here.MakeSession(ctx, args)
	if err != nil {
		return MakeSessionResult{}, err
	}
	return MakeSessionResult{Session: id}, nil
}

// Read executes `pi__sessions__session__read` (`replay: "safe"`).
func (s *SessionToolSet) Read(ctx context.Context, call ToolCallContext) (SessionSettingsSnapshot, error) {
	if s == nil || s.Here == nil || s.Agent == nil || call == nil {
		return SessionSettingsSnapshot{}, invalidArgs("sessions: nil session tool dependency")
	}
	main, err := resolveMain(ctx, s.Settings)
	if err != nil {
		return SessionSettingsSnapshot{}, err
	}
	conv := ConversationKey(harness.ConversationKeyOf(call.ConversationID()))
	return SettingsOf(ctx, s.Here, s.Agent, conv, main)
}

// Edit executes `pi__sessions__session__edit`.
func (s *SessionToolSet) Edit(ctx context.Context, call ToolCallContext, edit EditSessionArgs) (EditSessionResult, error) {
	if s == nil || s.Here == nil || s.Agent == nil || call == nil {
		return EditSessionResult{}, invalidArgs("sessions: nil session tool dependency")
	}
	if edit.Name == nil && !edit.HasModel && !edit.HasLocation && edit.Shared == nil && !edit.HasOpensWith && edit.Thinking == nil {
		return EditSessionResult{}, invalidArgs(
			"sessions: edit takes at least one of name, model, thinking, location, shared, opensWith",
		)
	}
	if edit.Name != nil && (len(*edit.Name) < 1 || len(*edit.Name) > 200) {
		return EditSessionResult{}, invalidArgs("sessions: name must be 1..200 characters")
	}
	conv := ConversationKey(harness.ConversationKeyOf(call.ConversationID()))
	// The session's own fields belong to top-level conversations only.
	if edit.Name != nil || edit.Shared != nil || edit.HasOpensWith {
		top, err := call.IsTopLevel(ctx)
		if err != nil {
			return EditSessionResult{}, err
		}
		if !top {
			return EditSessionResult{}, forbiddenErr(
				"sessions: a subagent changes only its own model and location; the session is your owner's",
			)
		}
	}

	// Resolve model + thinking combination: thinking alone keeps the calling conversation's running model.
	hasModel := edit.HasModel
	chosen := edit.Model
	if !hasModel && edit.Thinking != nil {
		rc, err := RunningChoice(ctx, call)
		if err != nil {
			return EditSessionResult{}, err
		}
		hasModel = true
		chosen = &rc
	}
	if edit.Thinking != nil && chosen != nil {
		copyChoice := *chosen
		copyChoice.Thinking = *edit.Thinking
		chosen = &copyChoice
	}

	main, err := resolveMain(ctx, s.Settings)
	if err != nil {
		return EditSessionResult{}, err
	}
	return ApplyEdit(ctx, s.Here, s.Agent, s.Machines, conv, main, resolvedEdit{
		Name:         edit.Name,
		HasModel:     hasModel,
		Model:        chosen,
		HasLocation:  edit.HasLocation,
		Location:     edit.Location,
		Shared:       edit.Shared,
		HasOpensWith: edit.HasOpensWith,
		OpensWith:    edit.OpensWith,
	})
}

func resolveMain(ctx context.Context, settings MainConversationProvider) (ConversationKey, error) {
	if settings == nil {
		return "", invalidArgs("sessions: this worker has no session's settings")
	}
	main, known, err := settings.MainConversation(ctx)
	if err != nil {
		return "", err
	}
	if !known || main == "" {
		return "", invalidArgs("sessions: this worker has no session's settings")
	}
	return main, nil
}

// SettingsOf computes session `here`'s settings as seen by `conversation`:
// its own model and location, else `main`'s, else the session's (`agent`'s).
// Upstream: apps/p4/plugins/sessions/session-tools.ts (`settingsOf`).
func SettingsOf(
	ctx context.Context,
	here SessionWorkspaceHandle,
	agent SessionAgentHandle,
	conversation ConversationKey,
	main ConversationKey,
) (SessionSettingsSnapshot, error) {
	rows, err := agent.SettingsRows(ctx)
	if err != nil {
		return SessionSettingsSnapshot{}, err
	}
	findRow := func(key ConversationKey) *ConversationChoiceRow {
		for i := range rows {
			if rows[i].Conversation == key {
				return &rows[i]
			}
		}
		return nil
	}
	convRow := findRow(conversation)
	mainRow := findRow(main)

	model := agent.Model()
	if mainRow != nil && mainRow.Model != nil {
		model = mainRow.Model
	}
	if convRow != nil && convRow.Model != nil {
		model = convRow.Model
	}

	location := agent.Location()
	if mainRow != nil && mainRow.Location != nil {
		location = mainRow.Location
	}
	if convRow != nil && convRow.Location != nil {
		location = convRow.Location
	}

	info := here.Info()
	shared := true
	if info.Present {
		shared = !info.Private
	}
	var opensWith *ViewID
	if info.OpensWith != nil && info.OpensWith.Kind == "view" {
		v := info.OpensWith.View
		opensWith = &v
	}

	return SessionSettingsSnapshot{
		Name:      info.Name,
		Model:     model,
		Location:  location,
		Shared:    shared,
		OpensWith: opensWith,
	}, nil
}

// RunningChoice returns the ModelChoice the calling conversation currently runs
// on, or refuses with invalid("args", ...) while it has no model yet.
// Upstream: apps/p4/plugins/sessions/session-tools.ts (`runningChoice`).
func RunningChoice(ctx context.Context, call ToolCallContext) (ModelChoice, error) {
	now, err := call.RunningAgent(ctx)
	if err != nil {
		return ModelChoice{}, err
	}
	if !now.HasModel {
		return ModelChoice{}, invalidArgs("sessions: this conversation has no model yet: give `model`")
	}
	return ModelChoice{
		Provider: now.Provider,
		Model:    now.ModelID,
		Thinking: now.ThinkingLevel,
	}, nil
}

type resolvedEdit struct {
	Name         *string
	HasModel     bool
	Model        *ModelChoice
	HasLocation  bool
	Location     *PlaceInput
	Shared       *bool
	HasOpensWith bool
	OpensWith    *ViewID
}

// ApplyEdit verifies every required tick before performing any write, resolves
// any requested location, writes fields in upstream order (model, location,
// name, opensWith, shared), and returns the resulting settings and note.
// Upstream: apps/p4/plugins/sessions/session-tools.ts (`applyEdit`).
func ApplyEdit(
	ctx context.Context,
	here SessionWorkspaceHandle,
	agent SessionAgentHandle,
	machines MachinesLookup,
	conversation ConversationKey,
	main ConversationKey,
	edit resolvedEdit,
) (EditSessionResult, error) {
	// Check every required tick before the first write: nothing is written when any tick is missing.
	needConfigure := edit.HasModel || edit.HasLocation
	if needConfigure && !agent.HasTick("configure") {
		return EditSessionResult{}, refuseTick("choose this session's model or location", "Configure")
	}
	needRename := edit.Name != nil || edit.HasOpensWith
	if needRename && !here.HasTick("rename") {
		return EditSessionResult{}, refuseTick("rename this session", "Rename")
	}
	if edit.Shared != nil && !here.HasTick("share") {
		return EditSessionResult{}, refuseTick("make this session shared or Private", "Share (Admin)")
	}

	before, err := SettingsOf(ctx, here, agent, conversation, main)
	if err != nil {
		return EditSessionResult{}, err
	}

	var hasTargetLoc bool
	var targetLoc *Location
	var targetMachineName string
	if edit.HasLocation {
		hasTargetLoc = true
		if edit.Location != nil {
			resolved, err := PlaceOf(ctx, machines, here.Info().Workspace, *edit.Location, before.Location)
			if err != nil {
				return EditSessionResult{}, err
			}
			loc := resolved.Location
			targetLoc = &loc
			targetMachineName = resolved.Name
		}
	}

	isMain := conversation == main
	// Writes checked most by the server come first: model, location.
	if edit.HasModel {
		if isMain {
			if err := agent.SetModel(ctx, nil, edit.Model); err != nil {
				return EditSessionResult{}, err
			}
		}
		conv := conversation
		if err := agent.SetModel(ctx, &conv, edit.Model); err != nil {
			return EditSessionResult{}, err
		}
	}
	if hasTargetLoc {
		if err := MoveWork(ctx, agentWithMain{agent: agent, main: main}, conversation, targetLoc); err != nil {
			return EditSessionResult{}, err
		}
	}
	if edit.Name != nil {
		if err := here.SetName(ctx, *edit.Name); err != nil {
			return EditSessionResult{}, err
		}
	}
	if edit.HasOpensWith {
		var ow *OpensWithInfo
		if edit.OpensWith != nil {
			ow = &OpensWithInfo{Kind: "view", View: *edit.OpensWith}
		}
		if err := here.SetOpensWith(ctx, ow); err != nil {
			return EditSessionResult{}, err
		}
	}
	if edit.Shared != nil {
		if err := here.SetPrivate(ctx, !*edit.Shared); err != nil {
			return EditSessionResult{}, err
		}
	}

	out := before
	if edit.Name != nil {
		out.Name = *edit.Name
	}
	if edit.HasModel {
		out.Model = edit.Model
	}
	if hasTargetLoc {
		out.Location = targetLoc
	}
	if edit.Shared != nil {
		out.Shared = *edit.Shared
	}
	if edit.HasOpensWith {
		out.OpensWith = edit.OpensWith
	}
	note := "Settings written; a model or location applies from your next run (after this answer)."
	if hasTargetLoc && targetLoc != nil {
		note = fmt.Sprintf("You'll work in %s on %s from your next run (after this answer).", targetLoc.Folder, targetMachineName)
	}
	return EditSessionResult{
		SessionSettingsSnapshot: out,
		Note:                    note,
	}, nil
}

type agentWithMain struct {
	agent SessionAgentHandle
	main  ConversationKey
}

func (a agentWithMain) Main() (ConversationKey, bool) {
	if m, ok := a.agent.Main(); ok {
		return m, true
	}
	if a.main != "" {
		return a.main, true
	}
	return "", false
}

func (a agentWithMain) MoveLocation(ctx context.Context, conversation *ConversationKey, location *Location) error {
	return a.agent.MoveLocation(ctx, conversation, location)
}

func refuseTick(what, tick string) error {
	return forbiddenErr(fmt.Sprintf("sessions: you may not %s (ask a person for %s)", what, tick))
}
