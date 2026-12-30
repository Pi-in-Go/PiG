package roamharness

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
)

// WorkspaceTools is the Workspace contract's agent-form namespace
// (apps/p4/plugins/harness/agent-tools.ts:80).
var WorkspaceTools = AgentKind(WorkspaceKindName)

// ThingRow is one row returned by `things` (apps/p4/plugins/harness/agent-tools.ts:89).
type ThingRow struct {
	Thing     base.ThingId `json:"thing"`
	Name      string       `json:"name"`
	Kind      string       `json:"kind"`
	ToolsIn   string       `json:"toolsIn,omitempty"`
	From      string       `json:"from"` // "here" | "above"
	Home      Place        `json:"home"`
	May       []string     `json:"may"`
	Hidden    bool         `json:"hidden,omitempty"`
	InEffect  *bool        `json:"inEffect,omitempty"`
	Overrides base.ThingId `json:"overrides,omitempty"`
}

// PlaceRow is one row returned by `workspaces` (apps/p4/plugins/harness/agent-tools.ts:154).
type PlaceRow struct {
	Workspace base.WorkspaceId `json:"workspace"`
	Name      string           `json:"name"`
	Kind      string           `json:"kind,omitempty"`
	Role      string           `json:"role,omitempty"`
	Inert     bool             `json:"inert,omitempty"`
	Path      []Place          `json:"path"`
}

var placeSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"workspace": map[string]any{"type": "string", "minLength": 1, "description": "The place's id."},
		"name":      map[string]any{"type": "string", "description": "The place's name."},
	},
	"required":             []string{"workspace", "name"},
	"additionalProperties": false,
}

var placePathSchema = map[string]any{
	"type":        "array",
	"items":       placeSchema,
	"description": "The places from PiG Roam down to it, itself last, each with its id and name.",
}

// ThingRowSchema is the described JSON Schema for ThingRow (apps/p4/plugins/harness/agent-tools.ts:89).
var ThingRowSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"thing": map[string]any{
			"type":        "string",
			"minLength":   1,
			"description": "The thing's id: what to pass when a tool takes one for it.",
		},
		"name": map[string]any{
			"type":        "string",
			"description": "The thing's name.",
		},
		"kind": map[string]any{
			"type":        "string",
			"description": "The thing's kind, as code-mode names write it (its name with `__` for each dot): what the `kind` filter takes.",
		},
		"toolsIn": map[string]any{
			"type": "string",
			"description": "The code-mode namespace of the tools you can call for this thing's kind, or for the interface it " +
				`implements (every kind implementing one interface shares the interface's): api("<namespace>") lists ` +
				"them, and their parameters say which take this thing's id. Absent: you can call no tool of its kind " +
				"or interface here.",
		},
		"from": map[string]any{
			"enum": []string{"here", "above"},
			"description": "`here`: it lives in the place you asked about. `above`: it lives in a place above that one and comes down " +
				"to it, so it applies there too.",
		},
		"home": map[string]any{
			"type":        "object",
			"properties":  placeSchema["properties"],
			"required":    placeSchema["required"],
			"description": "Where it lives: that place's id and name (on the path from PiG Roam to the place you asked about).",
		},
		"may": map[string]any{
			"type":  "array",
			"items": map[string]any{"type": "string"},
			"description": "What you may do with it as seen from the place you asked about: your ticks on it there (`read`, `write`, " +
				"`use`, `configure`, ...), with every tick one of them gives; for a hidden row, what showing it again would " +
				"give. A tool checks your access again when it opens the thing, which can differ from this list.",
		},
		"hidden": map[string]any{
			"const":       true,
			"description": "Hidden there: it applies to nobody there. You see it only because you may show it again.",
		},
		"inEffect": map[string]any{
			"type": "boolean",
			"description": "Only for a kind where only the nearest one applies: whether this one is the " +
				"one that applies there. Of such rows not hidden, the last is in effect; none is where every one is hidden.",
		},
		"overrides": map[string]any{
			"type":        "string",
			"minLength":   1,
			"description": "On the one in effect, when one of its kind comes before it: the id of the one it replaces there.",
		},
	},
	"required":             []string{"thing", "name", "kind", "from", "home", "may"},
	"additionalProperties": false,
}

// PlaceRowSchema is the described JSON Schema for PlaceRow (apps/p4/plugins/harness/agent-tools.ts:154).
var PlaceRowSchema = map[string]any{
	"anyOf": []any{
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"workspace": map[string]any{
					"type":        "string",
					"minLength":   1,
					"description": "The place's id: what `things` takes as `workspace` and make tools take as `workspace`.",
				},
				"name": map[string]any{"type": "string", "description": "The place's name."},
				"kind": map[string]any{
					"type": "string",
					"description": "Its workspace kind, as code-mode names write it (its name with `__` for each dot): what the `kind` filter " +
						"takes, for a kind installed now.",
				},
				"role": map[string]any{
					"enum":        []string{"viewer", "participant", "editor", "admin"},
					"description": "Your effective role at this workspace.",
				},
				"path": placePathSchema,
			},
			"required":             []string{"workspace", "name", "kind", "role", "path"},
			"additionalProperties": false,
		},
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"workspace": map[string]any{"type": "string", "minLength": 1, "description": "The place's id."},
				"name":      map[string]any{"type": "string", "description": "The place's name."},
				"inert": map[string]any{
					"const": true,
					"description": "An ancestor of a listed workspace where you have no role: named only; `things` refuses it and you can't " +
						"make there.",
				},
				"path": placePathSchema,
			},
			"required":             []string{"workspace", "name", "inert", "path"},
			"additionalProperties": false,
		},
	},
}

// ToolNamespaces describes the code-mode namespaces scripts can call tools in, and
// those belonging to specific things (e.g. MCP servers) (apps/p4/plugins/harness/agent-tools.ts:290).
type ToolNamespaces struct {
	Names  map[string]bool
	Things map[base.ThingId]string
}

// ToolNamespacesOf computes the code-mode namespaces whose tools agent's scripts can call
// (apps/p4/plugins/harness/agent-tools.ts:274).
func ToolNamespacesOf(agent durable.Agent, toolThings ...map[string]base.ThingId) ToolNamespaces {
	of := durablecodemode.NamespacesOf(agent.Extensions)
	var byTool map[string]base.ThingId
	if len(toolThings) > 0 {
		byTool = toolThings[0]
	}
	names := make(map[string]bool)
	thingsMap := make(map[base.ThingId]string)
	for _, tool := range agent.Callable {
		if tool == nil {
			continue
		}
		ns := of[tool.ToolSchema.Name]
		if ns == nil {
			continue
		}
		names[ns.Name] = true
		if byTool != nil {
			if thingID, ok := byTool[tool.ToolSchema.Name]; ok && thingID != "" {
				thingsMap[thingID] = ns.Name
			}
		}
	}
	return ToolNamespaces{Names: names, Things: thingsMap}
}

// ToolsIn returns the namespace among namespaces of the tools callable for row,
// or "" if none has callable tools (apps/p4/plugins/harness/agent-tools.ts:337).
func ToolsIn(row ThingListRow, namespaces ToolNamespaces) string {
	if thingNS, ok := namespaces.Things[row.Thing]; ok {
		return thingNS
	}
	own := AgentKind(string(row.Kind))
	if namespaces.Names[own] {
		return own
	}
	if row.Implements == "" {
		return ""
	}
	shared := AgentKind(string(row.Implements))
	if namespaces.Names[shared] {
		return shared
	}
	return ""
}

// RowFacts supplies override status, home naming, and tools namespace lookup for Marked
// (apps/p4/plugins/harness/agent-tools.ts:348).
type RowFacts struct {
	Overrides func(row ThingListRow) bool
	Home      func(workspace base.WorkspaceId) Place
	ToolsIn   func(row ThingListRow) string
}

// Marked formats things-list rows into ThingRows with override marks (inEffect / overrides)
// (apps/p4/plugins/harness/agent-tools.ts:362).
func Marked(rows []ThingListRow, at base.WorkspaceId, facts RowFacts) []ThingRow {
	inEffect := make(map[base.KindName]base.ThingId)
	before := make(map[base.ThingId]base.ThingId)
	for _, row := range rows {
		if facts.Overrides == nil || !facts.Overrides(row) || row.Hidden {
			continue
		}
		if last, ok := inEffect[row.Kind]; ok {
			before[row.Thing] = last
		}
		inEffect[row.Kind] = row.Thing
	}

	out := make([]ThingRow, len(rows))
	for i, row := range rows {
		isOverride := facts.Overrides != nil && facts.Overrides(row)
		var effectPtr *bool
		var overridden base.ThingId
		if isOverride {
			eff := inEffect[row.Kind] == row.Thing
			effectPtr = &eff
			if eff {
				overridden = before[row.Thing]
			}
		}
		var tools string
		if facts.ToolsIn != nil {
			tools = facts.ToolsIn(row)
		}
		from := "here"
		homeWS := at
		if row.From != nil && *row.From != "" {
			from = "above"
			homeWS = *row.From
		}
		may := row.Ticks
		if may == nil {
			may = []string{}
		}
		out[i] = ThingRow{
			Thing:     row.Thing,
			Name:      row.Name,
			Kind:      AgentKind(string(row.Kind)),
			ToolsIn:   tools,
			From:      from,
			Home:      facts.Home(homeWS),
			May:       may,
			Hidden:    row.Hidden,
			InEffect:  effectPtr,
			Overrides: overridden,
		}
	}
	return out
}

// WithInert converts RolePlaceRows into PlaceRows and inserts each inert ancestor
// at or below under once (apps/p4/plugins/harness/agent-tools.ts:418).
func WithInert(rows []RolePlaceRow, under base.WorkspaceId) []PlaceRow {
	answered := placedRows(rows)
	listed := make(map[base.WorkspaceId]bool, len(rows))
	for _, r := range rows {
		listed[r.Workspace] = true
	}
	for _, r := range rows {
		if r.Workspace == under {
			continue
		}
		for i := len(r.Path) - 2; i >= 0; i-- {
			step := r.Path[i]
			if listed[step.Workspace] {
				break
			}
			listed[step.Workspace] = true
			pathCopy := make([]Place, i+1)
			copy(pathCopy, r.Path[:i+1])
			answered = append(answered, PlaceRow{
				Workspace: step.Workspace,
				Name:      step.Name,
				Inert:     true,
				Path:      pathCopy,
			})
			if step.Workspace == under {
				break
			}
		}
	}
	return answered
}

func placedRows(rows []RolePlaceRow) []PlaceRow {
	out := make([]PlaceRow, len(rows))
	for i, r := range rows {
		out[i] = PlaceRow{
			Workspace: r.Workspace,
			Name:      r.Name,
			Kind:      AgentKind(string(r.Kind)),
			Role:      r.Role,
			Path:      r.Path,
		}
	}
	return out
}

// ByPath sorts rows by their path workspace IDs joined with "/"
// (apps/p4/plugins/harness/agent-tools.ts:447).
func ByPath(rows []PlaceRow) []PlaceRow {
	type keyedRow struct {
		key string
		row PlaceRow
	}
	keyed := make([]keyedRow, len(rows))
	for i, r := range rows {
		parts := make([]string, len(r.Path))
		for j, step := range r.Path {
			parts[j] = string(step.Workspace)
		}
		keyed[i] = keyedRow{key: strings.Join(parts, "/"), row: r}
	}
	sort.SliceStable(keyed, func(i, j int) bool {
		return keyed[i].key < keyed[j].key
	})
	out := make([]PlaceRow, len(keyed))
	for i, k := range keyed {
		out[i] = k.row
	}
	return out
}

// MakeableHere returns the sorted list of `<agent form>__make` tools the model may use
// in the session (offered directly or script-callable while code mode is offered)
// (apps/p4/plugins/harness/agent-tools.ts:483).
func MakeableHere(here WorkspaceRef, agent durable.Agent) []string {
	if here == nil || !here.HasMakes() {
		return nil
	}
	st := here.State().Value()
	if st == nil || st.Kind != host.RefStateLive {
		return nil
	}
	offered := make(map[string]bool, len(agent.Tools))
	for _, t := range agent.Tools {
		if t != nil {
			offered[t.ToolSchema.Name] = true
		}
	}
	var scripts map[string]bool
	if offered[durablecodemode.ToolName] {
		scripts = make(map[string]bool, len(agent.Callable))
		for _, t := range agent.Callable {
			if t != nil {
				scripts[t.ToolSchema.Name] = true
			}
		}
	}
	var out []string
	for _, kind := range here.Makes() {
		toolName := AgentTool(string(kind), "make")
		if offered[toolName] || (scripts != nil && scripts[toolName]) {
			out = append(out, toolName)
		}
	}
	slices.Sort(out)
	return out
}

// WhereText renders the `where` prompt section text for a session's Locate answer and
// makeable tools, returning ("", false) when located is not ready
// (apps/p4/plugins/harness/agent-tools.ts:498).
func WhereText(located LocateAnswer, makeable []string) (string, bool) {
	if located.Kind != "ready" || len(located.Path) == 0 {
		return "", false
	}
	session := located.Path[len(located.Path)-1]
	here := fmt.Sprintf("You are in %s %q (%s)", KindWord(session.Kind), session.Name, session.Workspace)
	var at string
	if len(located.Path) <= 2 {
		at = fmt.Sprintf("%s, in no workspace: right below the root, which people see as Global.", here)
	} else {
		parent := located.Path[len(located.Path)-2]
		at = fmt.Sprintf("%s, in %s %q (%s).", here, KindWord(parent.Kind), parent.Name, parent.Workspace)
	}
	if len(makeable) == 0 {
		return at, true
	}
	return fmt.Sprintf("%s You may make things here with %s.", at, strings.Join(makeable, ", ")), true
}

// ShownText extracts the previous text rendered for section key from Durable's shown map
// (`<key>\n...\n</key>`), or ("", false) if absent (apps/p4/plugins/harness/contract.worker.ts:97).
func ShownText(shown map[string]string, key string) (string, bool) {
	if shown == nil {
		return "", false
	}
	text, ok := shown[key]
	if !ok {
		return "", false
	}
	prefix := "<" + key + ">\n"
	suffix := "\n</" + key + ">"
	if !strings.HasPrefix(text, prefix) || !strings.HasSuffix(text, suffix) || len(text) < len(prefix)+len(suffix) {
		return "", false
	}
	return text[len(prefix) : len(text)-len(suffix)], true
}

// InstalledTool wraps a HarnessTool into a Durable ToolRegistration with direct/codemode
// visibility and optional Scope="main" enforcement.
func InstalledTool(tool HarnessTool) *durable.ToolRegistration {
	if tool.ToolRegistration == nil {
		return nil
	}
	cp := *tool.ToolRegistration
	if tool.Scope == "main" {
		origExec := cp.Execute
		toolName := cp.ToolSchema.Name
		cp.Execute = func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
			recVal, err := api.Commit(ctx, func(tx durable.Tx) (any, error) {
				return tx.Conversation(api.ConversationId())
			})
			if err != nil {
				return durable.ToolExecutionResult{}, err
			}
			if rec, ok := recVal.(*durable.ConversationRecord); ok && rec != nil && rec.Owner != nil {
				return durable.ToolExecutionResult{}, data.Forbidden(
					fmt.Sprintf("harness: %s is for the session's top-level conversations, not a subagent's", toolName),
				)
			}
			return origExec(ctx, args, api)
		}
	}
	if tool.Direct {
		cp.Deferred = false
		cp.Callers = nil
	} else {
		cp.Deferred = true
		cp.Callers = []durable.ToolCaller{durable.CallerTools}
	}
	return &cp
}

// ThingsTool builds the `things` tool behind code mode (apps/p4/plugins/harness/agent-tools.ts:220).
func ThingsTool(session base.WorkspaceId, scope ChordScope, toolThings ...map[string]base.ThingId) HarnessTool {
	var byTool map[string]base.ThingId
	if len(toolThings) > 0 {
		byTool = toolThings[0]
	}
	return DefineTool(HarnessTool{
		Direct: false,
		ToolRegistration: &durable.ToolRegistration{
			Replay: durable.ReplaySafe,
			ToolSchema: ai.ToolSchema{
				Name: AgentTool(WorkspaceKindName, "things"),
				Description: fmt.Sprintf("Things in your session, or in a place (%s), and those coming down to it from above, ", WorkspaceFrom) +
					"nearest last. Each row's fields say what they mean; `toolsIn` names the namespace of the tools you can " +
					"call for a thing's kind.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"workspace": map[string]any{
							"type":        "string",
							"minLength":   1,
							"description": "The place to list (a `workspaces` row's `workspace`); your session when left out.",
						},
						"kind": map[string]any{
							"type": "string",
							"description": "Only things of this kind (a row's `kind`), or of every kind implementing this interface (its name as " +
								"code-mode names write it).",
						},
					},
					"additionalProperties": false,
				},
			},
			StructuredOutputSchema: map[string]any{
				"type":  "array",
				"items": ThingRowSchema,
			},
			Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				if scope == nil {
					return durable.ToolExecutionResult{}, fmt.Errorf("roamharness: things tool scope unavailable")
				}
				argMap, _ := args.(map[string]any)
				wsStr, _ := argMap["workspace"].(string)
				kindFilter, _ := argMap["kind"].(string)
				at := base.WorkspaceId(wsStr)
				if at == "" {
					at = session
				}
				agent, err := api.Agent(ctx)
				if err != nil {
					return durable.ToolExecutionResult{}, err
				}
				namespaces := ToolNamespacesOf(agent, byTool)
				rowsVal, err := scope.Run(ctx, func(runCtx context.Context, call CallCtx) (any, error) {
					return thingsAt(runCtx, at, kindFilter, namespaces, call)
				})
				if err != nil {
					return durable.ToolExecutionResult{}, err
				}
				rows, _ := rowsVal.([]ThingRow)
				return Answered(rows), nil
			},
		},
	})
}

// WorkspacesTool builds the `workspaces` tool behind code mode (apps/p4/plugins/harness/agent-tools.ts:249).
func WorkspacesTool(scope ChordScope) HarnessTool {
	return DefineTool(HarnessTool{
		Direct: false,
		ToolRegistration: &durable.ToolRegistration{
			Replay: durable.ReplaySafe,
			ToolSchema: ai.ToolSchema{
				Name: AgentTool(WorkspaceKindName, "workspaces"),
				Description: "Workspaces where you have a role, each with your role and its path from PiG Roam, a parent before its " +
					"children; without `kind`, also their ancestors where you have none (`inert`). Each row's " +
					"fields say what they mean.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"under": map[string]any{
							"type":        "string",
							"minLength":   1,
							"description": "Only places at or below this one (a row's `workspace`); PiG Roam when left out.",
						},
						"kind": map[string]any{
							"type":        "string",
							"description": "Only places of this workspace kind (a row's `kind`), and no inert ones.",
						},
					},
					"additionalProperties": false,
				},
			},
			StructuredOutputSchema: map[string]any{
				"type":  "array",
				"items": PlaceRowSchema,
			},
			Execute: func(ctx context.Context, args any, _ durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				if scope == nil {
					return durable.ToolExecutionResult{}, fmt.Errorf("roamharness: workspaces tool scope unavailable")
				}
				argMap, _ := args.(map[string]any)
				underStr, _ := argMap["under"].(string)
				kindFilter, _ := argMap["kind"].(string)
				rowsVal, err := scope.Run(ctx, func(runCtx context.Context, call CallCtx) (any, error) {
					return placesBelow(runCtx, base.WorkspaceId(underStr), kindFilter, call)
				})
				if err != nil {
					return durable.ToolExecutionResult{}, err
				}
				rows, _ := rowsVal.([]PlaceRow)
				return Answered(rows), nil
			},
		},
	})
}

func thingsAt(
	ctx context.Context,
	at base.WorkspaceId,
	kind string,
	namespaces ToolNamespaces,
	call CallCtx,
) ([]ThingRow, error) {
	rawView, err := call.Get(ctx, ContractKinds, map[string]any{})
	if err != nil {
		return nil, err
	}
	view, ok := rawView.(ThingKindsViewRef)
	if !ok {
		return nil, fmt.Errorf("roamharness: unexpected ThingKindsView ref %T", rawView)
	}
	kinds := view.Kinds()
	ifaces := view.Interfaces()

	wanted := ""
	if kind != "" {
		k, err := kindNamed(kind, "kind", func(name base.KindName) bool {
			_, isKind := kinds[name]
			return isKind || ifaces[name]
		})
		if err != nil {
			return nil, err
		}
		wanted = string(k)
	}

	rawList, err := UnlessNotGiven(call.Get(ctx, ContractThingsList, map[string]any{
		"workspace": string(at),
		"kind":      wanted,
		"from":      "",
	}))
	if err != nil {
		return nil, err
	}
	if rawList == nil {
		return nil, NoPlace(at)
	}
	listRef, ok := rawList.(ThingsListRef)
	if !ok {
		return nil, fmt.Errorf("roamharness: unexpected ThingsList ref %T", rawList)
	}
	rows, err := listRef.ReadRows(ctx)
	if err != nil {
		return nil, err
	}

	rawLoc, err := call.Get(ctx, ContractLocate, map[string]any{
		"workspace": string(at),
	})
	if err != nil {
		return nil, err
	}
	locRef, ok := rawLoc.(LocateRef)
	if !ok {
		return nil, fmt.Errorf("roamharness: unexpected Locate ref %T", rawLoc)
	}
	loc := locRef.Located()
	if loc.Kind != "ready" {
		return nil, NoPlace(at)
	}
	names := make(map[base.WorkspaceId]string, len(loc.Path))
	for _, step := range loc.Path {
		names[step.Workspace] = step.Name
	}

	out := make([]ThingRow, 0, len(rows))
	var movedErr error
	marked := Marked(rows, at, RowFacts{
		Overrides: func(r ThingListRow) bool {
			return kinds[r.Kind].Override
		},
		Home: func(ws base.WorkspaceId) Place {
			name, ok := names[ws]
			if !ok && movedErr == nil {
				movedErr = data.Forbidden(
					fmt.Sprintf("a place on %s's path moved while it was read: try again", at),
					delta.JsonObjectOf("message", thingsMessage("catchingUp")),
				)
			}
			return Place{Workspace: ws, Name: name}
		},
		ToolsIn: func(r ThingListRow) string {
			return ToolsIn(r, namespaces)
		},
	})
	if movedErr != nil {
		return nil, movedErr
	}
	out = append(out, marked...)
	return out, nil
}

func placesBelow(
	ctx context.Context,
	under base.WorkspaceId,
	kind string,
	call CallCtx,
) ([]PlaceRow, error) {
	root := under
	if root == "" {
		root = PiWorkspace
	}
	kindsParam := ""
	if kind != "" {
		rawView, err := call.Get(ctx, ContractKinds, map[string]any{})
		if err != nil {
			return nil, err
		}
		view, ok := rawView.(ThingKindsViewRef)
		if !ok {
			return nil, fmt.Errorf("roamharness: unexpected ThingKindsView ref %T", rawView)
		}
		wsKinds := view.WorkspaceKinds()
		k, err := kindNamed(kind, "workspace kind", func(name base.KindName) bool {
			_, ok := wsKinds[name]
			return ok
		})
		if err != nil {
			return nil, err
		}
		kindsParam = string(k)
	}
	rawList, err := UnlessNotGiven(call.Get(ctx, ContractRolePlaces, map[string]any{
		"under": string(root),
		"kinds": kindsParam,
		"makes": "",
	}))
	if err != nil {
		return nil, err
	}
	if rawList == nil {
		return nil, NoPlace(root)
	}
	listRef, ok := rawList.(RolePlacesRef)
	if !ok {
		return nil, fmt.Errorf("roamharness: unexpected RolePlaces ref %T", rawList)
	}
	rows, err := listRef.ReadRows(ctx)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		return ByPath(WithInert(rows, root)), nil
	}
	return ByPath(placedRows(rows)), nil
}

func kindNamed(form, what string, known func(base.KindName) bool) (base.KindName, error) {
	name, ok := KindOfAgent(form)
	if !ok || !known(name) {
		return "", data.Invalid(data.ReasonArgs, fmt.Sprintf("%s is no %s here: use a row's `kind`, or leave `kind` out", form, what))
	}
	return name, nil
}

// AgentToolsOptions configures BuildAgentToolsExtension and ServeAgentTools.
type AgentToolsOptions struct {
	Session    base.WorkspaceId
	Scope      ChordScope
	Where      func() (LocateRef, WorkspaceRef, bool) // returns (locate, here, isLive)
	ToolThings map[string]base.ThingId
}

// BuildAgentToolsExtension constructs the `p4.harness.things` extension containing
// things, workspaces, open, rename, remove and the `where` prompt section
// (apps/p4/plugins/harness/agent-tools.ts:195).
func BuildAgentToolsExtension(opts AgentToolsOptions) *durable.Extension {
	harnessTools := []HarnessTool{
		ThingsTool(opts.Session, opts.Scope, opts.ToolThings),
		WorkspacesTool(opts.Scope),
		OpenTool(opts.Session, opts.Scope),
		RenameTool(opts.Session, opts.Scope),
		RemoveTool(opts.Session, opts.Scope),
	}
	regs := make([]*durable.ToolRegistration, len(harnessTools))
	for i, ht := range harnessTools {
		regs[i] = InstalledTool(ht)
	}
	return &durable.Extension{
		Name: PluginID("things"),
		Namespace: &durable.ToolNamespace{
			Name: WorkspaceTools,
			Description: "What you can reach: things here and from above, and the workspaces you have a role in; " +
				"showing a thing to the person you work for; renaming the session, a place or a thing; removing a " +
				"place or a thing.",
		},
		Tools: regs,
		Sections: []*durable.PromptSection{
			{
				Key: "where",
				Render: func(_ context.Context, input durable.PromptInput) (*string, error) {
					if opts.Where != nil {
						locRef, here, live := opts.Where()
						if live && locRef != nil {
							if txt, ok := WhereText(locRef.Located(), MakeableHere(here, input.Agent)); ok {
								return &txt, nil
							}
							return nil, nil
						}
					}
					if prev, ok := ShownText(input.Shown, "where"); ok {
						return &prev, nil
					}
					return nil, nil
				},
			},
		},
	}
}

// ServeAgentTools contributes the agent tools extension to HarnessPlugins
// (apps/p4/plugins/harness/agent-tools.ts:185).
func ServeAgentTools(_ host.FacetHost, self host.FacetSelf, opts AgentToolsOptions) error {
	ext := BuildAgentToolsExtension(opts)
	return self.Contribute(base.EraseRegistry(harness.HarnessPluginsRegistry), []harness.HarnessPluginExtension{
		{Extension: ext},
	})
}
