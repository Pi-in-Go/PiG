package sessions

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// Shared wire schemas matching upstream apps/p4/plugins/sessions/contract.ts.
var (
	ConversationKeySchema   = contracts.Str(contracts.Max(20), contracts.Pattern(`^[1-9][0-9]*$`))
	SessionIDSchema         = contracts.Str(contracts.Min(1), contracts.Max(200))
	ThingIDSchema           = contracts.Str(contracts.Min(1), contracts.Max(200))
	WorkspaceIDSchema       = contracts.Str(contracts.Min(1), contracts.Max(200))
	AgentThingIDSchema      = contracts.Str()
	SessionDefaultsIDSchema = contracts.Str()
	EpochMsSchema           = contracts.Int(contracts.Min(0))
	ViewIDSchema            = contracts.Str(contracts.Min(1), contracts.Max(256), contracts.Pattern(base.ViewIDPattern))
	ViewOrNullSchema        = contracts.Union([]contracts.Schema{ViewIDSchema, contracts.Nul()})
	FolderPathSchema        = base.MachinePathSchema

	ThinkingLevelSchema = contracts.OneOf("off", "minimal", "low", "medium", "high", "xhigh", "max")
	ModelChoiceSchema   = contracts.Obj(
		contracts.Prop("provider", contracts.Str(contracts.Min(1), contracts.Max(200))),
		contracts.Prop("model", contracts.Str(contracts.Min(1), contracts.Max(200))),
		contracts.Prop("thinking", ThinkingLevelSchema),
	)
	ModelChoiceOrNullSchema = contracts.Union([]contracts.Schema{ModelChoiceSchema, contracts.Nul()})

	LocationSchema = contracts.Obj(
		contracts.Prop("machine", contracts.Str(contracts.Min(1), contracts.Max(200))),
		contracts.Prop("folder", FolderPathSchema),
	)
	LocationOrNullSchema = contracts.Union([]contracts.Schema{LocationSchema, contracts.Nul()})

	compactionPolicyProps = []contracts.Property{
		contracts.Prop("enabled", contracts.Opt(contracts.Bool())),
		contracts.Prop("reserveTokens", contracts.Opt(contracts.Int(contracts.Min(0)))),
		contracts.Prop("keepRecentTokens", contracts.Opt(contracts.Int(contracts.Min(0)))),
		contracts.Prop("backgroundTokens", contracts.Opt(contracts.Int(contracts.Min(0)))),
	}

	// CompactionSettingsSchema matches upstream CompactionSettings (contract.ts:73).
	CompactionSettingsSchema = contracts.Obj(
		contracts.Prop("enabled", contracts.Opt(contracts.Bool())),
		contracts.Prop("reserveTokens", contracts.Opt(contracts.Int(contracts.Min(0)))),
		contracts.Prop("keepRecentTokens", contracts.Opt(contracts.Int(contracts.Min(0)))),
		contracts.Prop("backgroundTokens", contracts.Opt(contracts.Int(contracts.Min(0)))),
		contracts.Prop("modelOverrides", contracts.Opt(contracts.Map(contracts.Obj(compactionPolicyProps...)))),
	)
	CompactionOrNullSchema = contracts.Union([]contracts.Schema{CompactionSettingsSchema, contracts.Nul()})

	// StepSchema matches upstream Step (contract.ts:82).
	StepSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("thinking"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("tools")), contracts.Prop("names", contracts.Arr(contracts.Str()))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("compacting"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("working"))),
	})

	// WorkSchema matches upstream Work (contract.ts:90).
	WorkSchema = contracts.Obj(
		contracts.Prop("startedAt", EpochMsSchema),
		contracts.Prop("rounds", contracts.Int(contracts.Min(0))),
		contracts.Prop("step", StepSchema),
	)

	// RunStateSchema matches upstream RunState (contract.ts:97).
	RunStateSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("busy")), contracts.Prop("work", contracts.Opt(WorkSchema))),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("failed")),
			contracts.Prop("reason", contracts.Str(contracts.Max(200))),
			contracts.Prop("detail", contracts.Opt(contracts.Str())),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("stopped")),
			contracts.Prop("reason", contracts.Opt(contracts.Str(contracts.Max(200)))),
		),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("idle"))),
	})

	// ConversationInfoSchema matches upstream ConversationInfo (contract.ts:111).
	ConversationInfoSchema = contracts.Obj(
		contracts.Prop("conversation", ConversationKeySchema),
		contracts.Prop("name", contracts.Str(contracts.Max(200))),
		contracts.Prop("model", ModelChoiceOrNullSchema),
		contracts.Prop("location", LocationOrNullSchema),
		contracts.Prop("run", RunStateSchema),
		contracts.Prop("lastActivityAt", EpochMsSchema),
	)

	// ConversationSettingSchema matches upstream ConversationSetting (contract.ts:127).
	ConversationSettingSchema = contracts.Obj(
		contracts.Prop("conversation", ConversationKeySchema),
		contracts.Prop("model", contracts.Opt(ModelChoiceOrNullSchema)),
		contracts.Prop("location", contracts.Opt(LocationOrNullSchema)),
		contracts.Prop("compaction", contracts.Opt(CompactionOrNullSchema)),
	)

	// StartLocationSchema matches upstream StartLocation (contract.ts:138).
	StartLocationSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("at")), contracts.Prop("location", LocationSchema)),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("ownFolder")), contracts.Prop("machine", contracts.Str(contracts.Max(200)))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("nowhere"))),
	})

	// SessionDefaultsSchema matches upstream SessionDefaults (contract.ts:260).
	SessionDefaultsSchema = contracts.Obj(
		contracts.Prop("model", ModelChoiceOrNullSchema),
		contracts.Prop("location", LocationOrNullSchema),
		contracts.Prop("shared", contracts.Bool()),
		contracts.Prop("opensWith", ViewOrNullSchema),
	)

	// WholeReportSchema includes runnable background work even when the foreground is idle (own.ts:38-48).
	WholeReportSchema = contracts.Obj(
		contracts.Prop("kind", contracts.Lit("whole")),
		contracts.Prop("seq", contracts.Int(contracts.Min(1))),
		contracts.Prop("run", RunStateSchema),
		contracts.Prop("busy", contracts.Int(contracts.Min(0))),
		contracts.Prop("conversations", contracts.Arr(ConversationInfoSchema)),
		contracts.Prop("lastMessageAt", EpochMsSchema),
		contracts.Prop("answeredAt", EpochMsSchema),
		contracts.Prop("wakeAt", contracts.Union([]contracts.Schema{EpochMsSchema, contracts.Nul()})),
		contracts.Prop("active", contracts.Bool()),
	)

	// ChangesReportSchema omits fields unchanged since the last applied report (own.ts:51-62).
	ChangesReportSchema = contracts.Obj(
		contracts.Prop("kind", contracts.Lit("changes")),
		contracts.Prop("seq", contracts.Int(contracts.Min(1))),
		contracts.Prop("run", contracts.Opt(RunStateSchema)),
		contracts.Prop("busy", contracts.Opt(contracts.Int(contracts.Min(0)))),
		contracts.Prop("conversations", contracts.Opt(contracts.Arr(ConversationInfoSchema))),
		contracts.Prop("ended", contracts.Opt(contracts.Arr(ConversationKeySchema))),
		contracts.Prop("lastMessageAt", contracts.Opt(EpochMsSchema)),
		contracts.Prop("answeredAt", contracts.Opt(EpochMsSchema)),
		contracts.Prop("wakeAt", contracts.Opt(contracts.Union([]contracts.Schema{EpochMsSchema, contracts.Nul()}))),
		contracts.Prop("active", contracts.Opt(contracts.Bool())),
	)

	// ReportSchema matches upstream Report (contract.ts:331).
	ReportSchema = contracts.Union([]contracts.Schema{WholeReportSchema, ChangesReportSchema})

	// ReportAnswerSchema matches upstream ReportAnswer (contract.ts:342).
	ReportAnswerSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("applied"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("sendWhole"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("behind")), contracts.Prop("seq", contracts.Int(contracts.Min(0)))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("stale"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("gone"))),
	})

	// FollowedSettingsSchema matches upstream FollowedSettings (contract.ts:354).
	FollowedSettingsSchema = contracts.Obj(
		contracts.Prop("model", ModelChoiceOrNullSchema),
		contracts.Prop("location", LocationOrNullSchema),
	)

	// GivenThingSchema matches upstream GivenThing (contract.ts:376).
	GivenThingSchema = contracts.Obj(
		contracts.Prop("thing", ThingIDSchema),
		contracts.Prop("kind", contracts.Str()),
		contracts.Prop("implements", contracts.Str()),
		contracts.Prop("depth", contracts.Int(contracts.Min(0))),
	)

	// ImageRefSchema matches upstream ImageRef (contract.ts:406).
	ImageRefSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("entry")),
			contracts.Prop("entry", contracts.Int(contracts.Min(1))),
			contracts.Prop("message", contracts.Int(contracts.Min(0))),
			contracts.Prop("part", contracts.Int(contracts.Min(0))),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("queued")),
			contracts.Prop("item", contracts.Int(contracts.Min(1))),
			contracts.Prop("part", contracts.Int(contracts.Min(0))),
		),
	})

	// EntriesPageSchema matches upstream EntriesPage (contract.ts:427).
	EntriesPageSchema = contracts.Obj(
		contracts.Prop("items", contracts.Arr(contracts.Unknown())),
		contracts.Prop("more", contracts.Bool()),
	)

	// EntriesQuerySchema matches upstream EntriesQuery (contract.ts:437).
	EntriesQuerySchema = contracts.Obj(
		contracts.Prop("minEntry", contracts.Opt(contracts.Int(contracts.Min(1)))),
		contracts.Prop("maxEntry", contracts.Opt(contracts.Int(contracts.Min(1)))),
		contracts.Prop("order", contracts.Opt(contracts.OneOf("ascending", "descending"))),
		contracts.Prop("limit", contracts.Int(contracts.Min(1), contracts.Max(100))),
	)

	// SendSchema matches upstream Send (contract.ts:448).
	SendSchema = contracts.Obj(
		contracts.Prop("text", contracts.Str(contracts.Min(1), contracts.Max(1_000_000))),
		contracts.Prop("requestId", contracts.Str(contracts.Min(1), contracts.Max(200))),
	)
)

func listOfSchema(item contracts.Schema) contracts.Schema {
	return contracts.Obj(
		contracts.Prop("rows", contracts.Arr(item)),
		contracts.Prop("moreAfter", contracts.Bool()),
	)
}

func modelChoiceToJSON(m *ModelChoice) delta.JsonValue {
	if m == nil {
		return nil
	}
	return delta.JsonObjectOf(
		"provider", string(m.Provider),
		"model", string(m.Model),
		"thinking", string(m.Thinking),
	)
}

// ParseModelChoice decodes a ModelChoiceOrNull from JSON.
func ParseModelChoice(v delta.JsonValue) *ModelChoice {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return nil
	}
	return &ModelChoice{
		Provider: ProviderID(jsonStr(obj, "provider")),
		Model:    ModelID(jsonStr(obj, "model")),
		Thinking: ThinkingLevel(jsonStr(obj, "thinking")),
	}
}

// LocationToJSON encodes a Location (or nil) to its Chord wire form.
func LocationToJSON(l *Location) delta.JsonValue { return locationToJSON(l) }

func locationToJSON(l *Location) delta.JsonValue {
	if l == nil {
		return nil
	}
	return delta.JsonObjectOf(
		"machine", string(l.Machine),
		"folder", string(l.Folder),
	)
}

// ParseLocation decodes a LocationOrNull from JSON.
func ParseLocation(v delta.JsonValue) *Location {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return nil
	}
	return &Location{
		Machine: MachineID(jsonStr(obj, "machine")),
		Folder:  FolderPath(jsonStr(obj, "folder")),
	}
}

// StartLocation describes where a new session starts: "at", "ownFolder", or "nowhere".
type StartLocation struct {
	Kind     string    `json:"kind"` // "at" | "ownFolder" | "nowhere"
	Location *Location `json:"location,omitempty"`
	Machine  MachineID `json:"machine,omitempty"`
}

func (s StartLocation) toJSON() *delta.JsonObject {
	switch s.Kind {
	case "at":
		return delta.JsonObjectOf("kind", "at", "location", locationToJSON(s.Location))
	case "ownFolder":
		return delta.JsonObjectOf("kind", "ownFolder", "machine", string(s.Machine))
	default:
		return delta.JsonObjectOf("kind", "nowhere")
	}
}

// ParseStartLocation decodes a StartLocation from JSON.
func ParseStartLocation(v delta.JsonValue) (StartLocation, error) {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return StartLocation{}, invalidArgs("sessions: invalid StartLocation")
	}
	kind := jsonStr(obj, "kind")
	switch kind {
	case "at":
		loc := ParseLocation(obj.Value("location"))
		if loc == nil {
			return StartLocation{}, invalidArgs("sessions: StartLocation.at requires location")
		}
		return StartLocation{Kind: "at", Location: loc}, nil
	case "ownFolder":
		return StartLocation{Kind: "ownFolder", Machine: MachineID(jsonStr(obj, "machine"))}, nil
	case "nowhere":
		return StartLocation{Kind: "nowhere"}, nil
	default:
		return StartLocation{}, invalidArgs(fmt.Sprintf("sessions: unknown StartLocation kind %q", kind))
	}
}

// Step describes what a busy conversation is doing right now.
type Step struct {
	Kind  string   `json:"kind"` // "thinking" | "tools" | "compacting" | "working"
	Names []string `json:"names,omitempty"`
}

// Work describes a busy conversation's active run.
type Work struct {
	StartedAt EpochMs `json:"startedAt"`
	Rounds    int     `json:"rounds"`
	Step      Step    `json:"step"`
}

// RunState is a conversation's reported run state.
type RunState struct {
	Kind   string `json:"kind"` // "busy" | "failed" | "stopped" | "idle"
	Work   *Work  `json:"work,omitempty"`
	Reason string `json:"reason,omitempty"`
	Detail string `json:"detail,omitempty"`
}

func (r RunState) toJSON() *delta.JsonObject {
	switch r.Kind {
	case "busy":
		obj := delta.JsonObjectOf("kind", "busy")
		if r.Work != nil {
			stepObj := delta.JsonObjectOf("kind", r.Work.Step.Kind)
			if r.Work.Step.Kind == "tools" {
				names := make([]any, len(r.Work.Step.Names))
				for i, n := range r.Work.Step.Names {
					names[i] = n
				}
				stepObj.Set("names", names)
			}
			obj.Set("work", delta.JsonObjectOf(
				"startedAt", int64(r.Work.StartedAt),
				"rounds", r.Work.Rounds,
				"step", stepObj,
			))
		}
		return obj
	case "failed":
		obj := delta.JsonObjectOf("kind", "failed", "reason", r.Reason)
		if r.Detail != "" {
			obj.Set("detail", r.Detail)
		}
		return obj
	case "stopped":
		obj := delta.JsonObjectOf("kind", "stopped")
		if r.Reason != "" {
			obj.Set("reason", r.Reason)
		}
		return obj
	default:
		return delta.JsonObjectOf("kind", "idle")
	}
}

// ParseRunState decodes a RunState from a JSON value.
func ParseRunState(v delta.JsonValue) RunState {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return RunState{Kind: "idle"}
	}
	kind := jsonStr(obj, "kind")
	switch kind {
	case "busy":
		rs := RunState{Kind: "busy"}
		if wObj, ok := obj.Value("work").(*delta.JsonObject); ok && wObj != nil {
			w := &Work{
				StartedAt: EpochMs(jsonInt64(wObj, "startedAt")),
				Rounds:    int(jsonInt64(wObj, "rounds")),
			}
			if sObj, ok := wObj.Value("step").(*delta.JsonObject); ok && sObj != nil {
				w.Step.Kind = jsonStr(sObj, "kind")
				if namesRaw, ok := sObj.Value("names").([]any); ok {
					w.Step.Names = make([]string, 0, len(namesRaw))
					for _, n := range namesRaw {
						if s, ok := n.(string); ok {
							w.Step.Names = append(w.Step.Names, s)
						}
					}
				}
			}
			rs.Work = w
		}
		return rs
	case "failed":
		return RunState{
			Kind:   "failed",
			Reason: jsonStr(obj, "reason"),
			Detail: jsonStr(obj, "detail"),
		}
	case "stopped":
		return RunState{
			Kind:   "stopped",
			Reason: jsonStr(obj, "reason"),
		}
	default:
		return RunState{Kind: "idle"}
	}
}

// ConversationInfo is one reported conversation of a session.
type ConversationInfo struct {
	Conversation   ConversationKey `json:"conversation"`
	Name           string          `json:"name"`
	Model          *ModelChoice    `json:"model"`
	Location       *Location       `json:"location"`
	Run            RunState        `json:"run"`
	LastActivityAt EpochMs         `json:"lastActivityAt"`
}

func (c ConversationInfo) toJSON() *delta.JsonObject {
	return delta.JsonObjectOf(
		"conversation", string(c.Conversation),
		"name", c.Name,
		"model", modelChoiceToJSON(c.Model),
		"location", locationToJSON(c.Location),
		"run", c.Run.toJSON(),
		"lastActivityAt", int64(c.LastActivityAt),
	)
}

// ParseConversationInfo decodes a ConversationInfo from JSON.
func ParseConversationInfo(v delta.JsonValue) ConversationInfo {
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return ConversationInfo{Run: RunState{Kind: "idle"}}
	}
	return ConversationInfo{
		Conversation:   ConversationKey(jsonStr(obj, "conversation")),
		Name:           jsonStr(obj, "name"),
		Model:          ParseModelChoice(obj.Value("model")),
		Location:       ParseLocation(obj.Value("location")),
		Run:            ParseRunState(obj.Value("run")),
		LastActivityAt: EpochMs(jsonInt64(obj, "lastActivityAt")),
	}
}

// ConversationSetting is one conversation's own choices on the wire.
// Each field uses a Has* flag to distinguish unset from explicitly set to null.
type ConversationSetting struct {
	Conversation  ConversationKey
	HasModel      bool
	Model         *ModelChoice
	HasLocation   bool
	Location      *Location
	HasCompaction bool
	Compaction    delta.JsonValue // *delta.JsonObject or nil when cleared
}

func (s ConversationSetting) toJSON() *delta.JsonObject {
	obj := delta.JsonObjectOf("conversation", string(s.Conversation))
	if s.HasModel {
		obj.Set("model", modelChoiceToJSON(s.Model))
	}
	if s.HasLocation {
		obj.Set("location", locationToJSON(s.Location))
	}
	if s.HasCompaction {
		obj.Set("compaction", s.Compaction)
	}
	return obj
}

// ParseConversationSetting decodes a ConversationSetting from JSON.
func ParseConversationSetting(v delta.JsonValue) ConversationSetting {
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return ConversationSetting{}
	}
	out := ConversationSetting{Conversation: ConversationKey(jsonStr(obj, "conversation"))}
	if mv, ok := obj.Get("model"); ok {
		out.HasModel = true
		out.Model = ParseModelChoice(mv)
	}
	if lv, ok := obj.Get("location"); ok {
		out.HasLocation = true
		out.Location = ParseLocation(lv)
	}
	if cv, ok := obj.Get("compaction"); ok {
		out.HasCompaction = true
		out.Compaction = cv
	}
	return out
}

// SessionDefaults holds the default values for new sessions in a workspace.
// Upstream: apps/p4/plugins/sessions/contract.ts:260-271.
type SessionDefaults struct {
	Model     *ModelChoice `json:"model"`
	Location  *Location    `json:"location"`
	Shared    bool         `json:"shared"`
	OpensWith *ViewID      `json:"opensWith"`
}

// FirstDefaults is the initial defaults value for Pi's singleton "Session defaults" thing.
var FirstDefaults = SessionDefaults{
	Model:     nil,
	Location:  nil,
	Shared:    true,
	OpensWith: nil,
}

func (d SessionDefaults) toJSON() *delta.JsonObject {
	var opensWith any
	if d.OpensWith != nil {
		opensWith = string(*d.OpensWith)
	}
	return delta.JsonObjectOf(
		"model", modelChoiceToJSON(d.Model),
		"location", locationToJSON(d.Location),
		"shared", d.Shared,
		"opensWith", opensWith,
	)
}

// ToJSON returns the SessionDefaults wire form (`{model, location, shared, opensWith}`)
// as DefaultsStore.set and the SessionDefaultsKind making hook read it.
func (d SessionDefaults) ToJSON() *delta.JsonObject { return d.toJSON() }

// ParseSessionDefaults decodes SessionDefaults from a JSON value.
func ParseSessionDefaults(v delta.JsonValue) SessionDefaults {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return FirstDefaults
	}
	var opensWith *ViewID
	if s, ok := jsonOptStr(obj, "opensWith"); ok {
		v := ViewID(s)
		opensWith = &v
	}
	return SessionDefaults{
		Model:     ParseModelChoice(obj.Value("model")),
		Location:  ParseLocation(obj.Value("location")),
		Shared:    jsonBool(obj, "shared"),
		OpensWith: opensWith,
	}
}

// SessionSummaryData is the runtime struct for SessionSummary (contract.ts:210).
type SessionSummaryData struct {
	Run        string  `json:"run"`              // "idle" | "busy" | "failed" | "stopped"
	Reason     string  `json:"reason,omitempty"` // max 200 chars, never detail
	Busy       int     `json:"busy"`
	AnsweredAt EpochMs `json:"answeredAt"`
}

func (s SessionSummaryData) toMap() map[string]any {
	m := map[string]any{
		"run":        s.Run,
		"busy":       s.Busy,
		"answeredAt": int64(s.AnsweredAt),
	}
	if s.Reason != "" {
		m["reason"] = s.Reason
	}
	return m
}

// GivenThing is one thing the session's agent party is given (contract.ts:376).
type GivenThing struct {
	Thing      ThingID `json:"thing"`
	Kind       string  `json:"kind"`
	Implements string  `json:"implements"`
	Depth      int     `json:"depth"`
}

func (g GivenThing) toJSON() *delta.JsonObject {
	return delta.JsonObjectOf(
		"thing", string(g.Thing),
		"kind", g.Kind,
		"implements", g.Implements,
		"depth", g.Depth,
	)
}

// ParseGivenThing decodes a GivenThing from JSON.
func ParseGivenThing(v delta.JsonValue) GivenThing {
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return GivenThing{}
	}
	return GivenThing{
		Thing:      ThingID(jsonStr(obj, "thing")),
		Kind:       jsonStr(obj, "kind"),
		Implements: jsonStr(obj, "implements"),
		Depth:      int(jsonInt64(obj, "depth")),
	}
}

// FollowedSettings is OwnAgent's settings state (contract.ts:354).
type FollowedSettings struct {
	Model    *ModelChoice `json:"model"`
	Location *Location    `json:"location"`
}

func (f *FollowedSettings) toJSON() delta.JsonValue {
	if f == nil {
		return nil
	}
	return delta.JsonObjectOf(
		"model", modelChoiceToJSON(f.Model),
		"location", locationToJSON(f.Location),
	)
}

// ThingKind, WorkspaceKind, Summary, Mark, Remote Contract, and Worker Registry declarations.

// AgentKind is the `p4.sessions.agent` ThingKind (upstream apps/p4/plugins/sessions/contract.ts:155).
var AgentKind = mustAgentKind()

func mustAgentKind() *things.ThingKind {
	readLbl := Msg("tickRead")
	sendLbl := Msg("tickSend")
	stopLbl := Msg("tickStop")
	cfgLbl := Msg("tickConfigure")
	input := contracts.Obj(
		contracts.Prop("model", ModelChoiceOrNullSchema),
		contracts.Prop("location", StartLocationSchema),
	)
	k, err := things.DefineThing(PluginID("agent"), things.ThingDeclaration{
		Version:    1,
		Makers:     things.MakersPlugin,
		Workspaces: things.WorkspacesOne,
		Input:      &input,
		State: map[string]contracts.Schema{
			"conversations": listOfSchema(ConversationInfoSchema),
			"model":         ModelChoiceOrNullSchema,
			"location":      LocationOrNullSchema,
			"settings":      listOfSchema(ConversationSettingSchema),
		},
		Methods: map[string]*contracts.Method{
			"setModel": contracts.NewMethod(contracts.Obj(
				contracts.Prop("conversation", contracts.Opt(ConversationKeySchema)),
				contracts.Prop("model", ModelChoiceOrNullSchema),
			)),
			"moveLocation": contracts.NewMethod(contracts.Obj(
				contracts.Prop("conversation", contracts.Opt(ConversationKeySchema)),
				contracts.Prop("location", LocationOrNullSchema),
			)),
			"setCompaction": contracts.NewMethod(contracts.Obj(
				contracts.Prop("conversation", ConversationKeySchema),
				contracts.Prop("compaction", CompactionOrNullSchema),
			)),
		},
		Ticks: map[string]things.TickDeclaration{
			"read":      {Label: &readLbl, For: things.TickForAll},
			"send":      {Label: &sendLbl, For: things.TickForPeople, Gives: []string{"read"}},
			"stop":      {Label: &stopLbl, For: things.TickForPeople, Gives: []string{"read"}},
			"configure": {Label: &cfgLbl, For: things.TickForAll, Gives: []string{"read", "setModel", "moveLocation", "setCompaction"}},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{"read", "send"},
			Agents:   []string{"configure"},
			Guests:   []string{"read"},
		},
	})
	if err != nil {
		panic(fmt.Sprintf("sessions: define AgentKind: %v", err))
	}
	return k
}

// SessionSummary is the summary schema for SessionWorkspace (contract.ts:210).
var SessionSummary = mustSessionSummary()

func mustSessionSummary() *things.DefinedSummary {
	s, err := things.DefineSummary(things.SummaryDeclaration{
		Version: 1,
		Schema: contracts.Obj(
			contracts.Prop("run", contracts.OneOf("idle", "busy", "failed", "stopped")),
			contracts.Prop("reason", contracts.Opt(contracts.Str(contracts.Max(200)))),
			contracts.Prop("busy", contracts.Int(contracts.Min(0))),
			contracts.Prop("answeredAt", EpochMsSchema),
		),
		Fields: []string{"run", "busy", "answeredAt"},
	})
	if err != nil {
		panic(fmt.Sprintf("sessions: define SessionSummary: %v", err))
	}
	return s
}

// ReadAtMarkName is the per-person read mark name (`p4.sessions.read-at`).
const ReadAtMarkName = PluginName + ".read-at"

// ReadAtMark is the MarkSpec for `p4.sessions.read-at` (contract.ts:231):
// EpochMs >= 0, fallback NO_TIME (0), rises = true (monotonic).
var ReadAtMark = &things.MarkSpec{
	Name:     ReadAtMarkName,
	Fallback: int64(NoTime),
	Rises:    true,
	Validate: func(v any) error {
		switch n := v.(type) {
		case int64:
			if n < 0 {
				return invalidArgs("sessions: read-at must be >= 0")
			}
			return nil
		case int:
			if n < 0 {
				return invalidArgs("sessions: read-at must be >= 0")
			}
			return nil
		case float64:
			if n < 0 || n != float64(int64(n)) {
				return invalidArgs("sessions: read-at must be a non-negative integer")
			}
			return nil
		default:
			return invalidArgs("sessions: read-at must be an integer EpochMs")
		}
	},
}

// SessionWorkspace is the `p4.sessions.session` WorkspaceKind (contract.ts:242).
var SessionWorkspace = mustSessionWorkspace()

func mustSessionWorkspace() *things.WorkspaceKindInfo {
	ws, err := things.DefineWorkspace(PluginID("session"), things.WorkspaceKindInfo{
		Leaf:   true,
		Agent:  true,
		Makers: things.MakersAnyone,
		Input: contracts.Obj(
			contracts.Prop("shared", contracts.Opt(contracts.Bool())),
			contracts.Prop("model", contracts.Opt(ModelChoiceOrNullSchema)),
			contracts.Prop("location", contracts.Opt(LocationOrNullSchema)),
			contracts.Prop("opensWith", contracts.Opt(ViewOrNullSchema)),
		),
		DefaultTicks: things.DefaultTicks{
			Agents: []string{things.MakeAny},
		},
		Summary: SessionSummary,
	})
	if err != nil {
		panic(fmt.Sprintf("sessions: define SessionWorkspace: %v", err))
	}
	return ws
}

// SessionDefaultsKind is the `p4.sessions.defaults` ThingKind (contract.ts:278).
var SessionDefaultsKind = mustSessionDefaultsKind()

func mustSessionDefaultsKind() *things.ThingKind {
	readLbl := Msg("tickRead")
	useLbl := Msg("tickUse")
	editLbl := Msg("tickEdit")
	input := contracts.Obj(contracts.Prop("defaults", SessionDefaultsSchema))
	k, err := things.DefineThing(PluginID("defaults"), things.ThingDeclaration{
		Version:  1,
		Makers:   things.MakersPeople,
		Stacking: things.StackingNearest,
		State: map[string]contracts.Schema{
			"defaults": SessionDefaultsSchema,
		},
		Methods: map[string]*contracts.Method{
			"set": contracts.NewMethod(contracts.Obj(contracts.Prop("defaults", SessionDefaultsSchema))),
		},
		Ticks: map[string]things.TickDeclaration{
			"read": {Label: &readLbl, For: things.TickForPeople, Gives: []string{"defaults"}},
			"use":  {Label: &useLbl, For: things.TickForAgents, Gives: []string{"defaults"}},
			"edit": {Label: &editLbl, For: things.TickForPeople, Gives: []string{"read", "set"}},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{"read"},
			Agents:   []string{"use"},
		},
		Input: &input,
		One: &things.OneThingDeclaration{
			Name:  "Session defaults",
			Input: delta.JsonObjectOf("defaults", FirstDefaults.toJSON()),
		},
	})
	if err != nil {
		panic(fmt.Sprintf("sessions: define SessionDefaultsKind: %v", err))
	}
	return k
}

// Remote contracts (contract.ts:366-476).

// OwnAgent is the remote contract `p4.sessions.own-agent` on the server (contract.ts:366).
var OwnAgent = mustRemoteContract(PluginID("own-agent"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("session", SessionIDSchema),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: func() *contracts.Schema { s := contracts.Obj(); return &s }(),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("settings", contracts.Union([]contracts.Schema{FollowedSettingsSchema, contracts.Nul()})),
		contracts.StateEntry("choices", contracts.ListOf(ConversationSettingSchema)),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("report", contracts.NewMethod(ReportSchema, ReportAnswerSchema)),
	},
})

// AgentThings is the remote contract `p4.sessions.agent-things` on the server (contract.ts:385).
var AgentThings = mustRemoteContract(PluginID("agent-things"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("session", SessionIDSchema),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: func() *contracts.Schema { s := contracts.Obj(); return &s }(),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("things", contracts.Arr(GivenThingSchema)),
	},
})

// SessionStart is the remote contract `p4.sessions.start` on a session worker (contract.ts:397).
var SessionStart = mustRemoteContract(PluginID("start"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("session", SessionIDSchema),
	},
	HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
		return base.SessionAddress(base.SessionId(jsonStr(params, "session"))), nil
	},
	Admission: func() *contracts.Schema { s := contracts.Obj(); return &s }(),
	State:     []contracts.RemoteStateEntry{},
})

// AgentConversation is the remote contract `p4.sessions.agent-conversation` on a session worker (contract.ts:459).
var AgentConversation = func() *contracts.Contract {
	msgPtr := func(key string) *contracts.MessageData {
		m := Msg(key)
		return &m
	}
	return mustRemoteContract(PluginID("agent-conversation"), contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("session", SessionIDSchema),
			contracts.Prop("conversation", ConversationKeySchema),
		},
		HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
			return base.SessionAddress(base.SessionId(jsonStr(params, "session"))), nil
		},
		Admission: func() *contracts.Schema { s := contracts.Obj(); return &s }(),
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("view", contracts.Unknown()),
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("entries", contracts.NewMethod(EntriesQuerySchema, EntriesPageSchema)),
			contracts.Meth("image", contracts.NewMethod(ImageRefSchema, contracts.Bytes())),
			contracts.Meth("submit", contracts.NewMethod(SendSchema)),
			contracts.Meth("abort", contracts.NewMethod()),
		},
		Ticks: []contracts.TickEntry{
			contracts.Tick("read", contracts.TickDeclaration{Label: msgPtr("tickRead"), Gives: []string{"view", "entries", "image"}}),
			contracts.Tick("send", contracts.TickDeclaration{Label: msgPtr("tickSend"), Gives: []string{"submit"}}),
			contracts.Tick("stop", contracts.TickDeclaration{Label: msgPtr("tickStop"), Gives: []string{"abort"}}),
		},
	})
}()

// Worker registry: Subagents (upstream apps/p4/plugins/sessions/contract.worker.ts:18).

// SubagentEntry describes one active subagent conversation.
type SubagentEntry struct {
	Name string
}

// SubagentsMap maps conversation keys to their subagent metadata.
type SubagentsMap map[ConversationKey]SubagentEntry

// NoSubagents is the empty SubagentsMap fallback when nothing contributes.
var NoSubagents SubagentsMap = SubagentsMap{}

// SubagentsRegistry is the worker registry `p4.sessions.subagents` v1
// (upstream apps/p4/plugins/sessions/contract.worker.ts:18).
var SubagentsRegistry = mustSubagentsRegistry()

func mustSubagentsRegistry() registries.Registry[SubagentsMap, SubagentsMap] {
	r, err := registries.DefineRegistry[SubagentsMap, SubagentsMap](
		PluginID("subagents"),
		registries.DefineRegistryOptions{Version: 1},
	)
	if err != nil {
		panic(fmt.Sprintf("sessions: define SubagentsRegistry: %v", err))
	}
	return r
}
