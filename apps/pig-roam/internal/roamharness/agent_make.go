package roamharness

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// MakerNote is the sentence every make tool's description ends with
// (apps/p4/plugins/harness/agent-make.ts:40).
const MakerNote = "You are Admin of what you make."

// WorkspaceFrom describes where a tool's workspace argument comes from
// (apps/p4/plugins/harness/agent-make.ts:43).
var WorkspaceFrom = "`workspace` from " + AgentTool(WorkspaceKindName, "workspaces")

// MakeFields holds the name and input payload for MakeAsAgents / MakeWorkspaceAsAgents.
type MakeFields struct {
	Name  string
	Input any
}

var makeRefusals = map[string]bool{
	"mayNotMake":            true,
	"makePeopleOnly":        true,
	"makeAgentsNoUse":       true,
	"makeOneHere":           true,
	"leafHoldsNoWorkspaces": true,
	"makeNeedsViewer":       true,
	"makeNeedsParticipant":  true,
	"makeNeedsEditor":       true,
	"makeNeedsAdmin":        true,
}

var rungNames = map[string]string{
	"viewer":      "Viewer",
	"participant": "Participant",
	"editor":      "Editor",
	"admin":       "Admin",
}

// MakeAsAgents makes a thing of kind in the session (workspace == "") or in workspace,
// as the session's agents (apps/p4/plugins/harness/agent-make.ts:46).
func MakeAsAgents(
	ctx context.Context,
	here WorkspaceRef,
	workspace base.WorkspaceId,
	kindName base.KindName,
	fields MakeFields,
	call CallCtx,
) (base.ThingId, error) {
	place, err := placeOf(ctx, here, workspace, call)
	if err != nil {
		return "", err
	}
	if err := offered(ctx, place, kindName, call); err != nil {
		return "", err
	}
	id, err := place.MakeThing(ctx, kindName, fields.Name, fields.Input)
	if err != nil {
		return "", translatedMakeError(ctx, err, place, kindName, call)
	}
	return id, nil
}

// MakeWorkspaceAsAgents makes a workspace of kindName right below workspace,
// as the session's agents (apps/p4/plugins/harness/agent-make.ts:62).
func MakeWorkspaceAsAgents(
	ctx context.Context,
	here WorkspaceRef,
	workspace base.WorkspaceId,
	kindName base.KindName,
	fields MakeFields,
	call CallCtx,
) (base.WorkspaceId, error) {
	place, err := placeOf(ctx, here, workspace, call)
	if err != nil {
		return "", err
	}
	if err := offered(ctx, place, kindName, call); err != nil {
		return "", err
	}
	id, err := place.MakeWorkspace(ctx, kindName, fields.Name, fields.Input)
	if err != nil {
		return "", translatedMakeError(ctx, err, place, kindName, call)
	}
	return id, nil
}

// InEffectAt returns the thing of kind in effect at workspace (the session when empty),
// opened there for this call scope: the last row of its things list not hidden there, or
// (nil, nil) when none is in effect (apps/p4/plugins/harness/agent-make.ts:82).
func InEffectAt(
	ctx context.Context,
	here WorkspaceRef,
	workspace base.WorkspaceId,
	kind KindRef,
	call CallCtx,
) (ThingHandle, error) {
	place, err := placeOf(ctx, here, workspace, call)
	if err != nil {
		return nil, err
	}
	at := place.Info().Workspace
	rawList, err := UnlessNotGiven(call.Get(ctx, ContractThingsList, map[string]any{
		"workspace": string(at),
		"kind":      string(kind.Name),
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
	var nearest *ThingListRow
	for i := len(rows) - 1; i >= 0; i-- {
		if !rows[i].Hidden {
			nearest = &rows[i]
			break
		}
	}
	if nearest == nil {
		return nil, nil
	}
	rawThing, err := call.Get(ctx, kind.ContractName, map[string]any{
		"workspace": string(at),
		"thing":     string(nearest.Thing),
	})
	if err != nil {
		return nil, err
	}
	h, ok := rawThing.(ThingHandle)
	if !ok {
		return nil, fmt.Errorf("roamharness: unexpected ThingHandle %T", rawThing)
	}
	return h, nil
}

func placeOf(ctx context.Context, here WorkspaceRef, workspace base.WorkspaceId, call CallCtx) (WorkspaceRef, error) {
	if here != nil && (workspace == "" || workspace == here.Info().Workspace) {
		return here, nil
	}
	raw, err := UnlessNotGiven(call.Get(ctx, WorkspaceKindName, map[string]any{
		"workspace": string(workspace),
	}))
	if err != nil {
		return nil, err
	}
	held, _ := raw.(WorkspaceRef)
	if held == nil || !held.HasMakes() {
		return nil, NoPlace(workspace)
	}
	return held, nil
}

func offered(ctx context.Context, place WorkspaceRef, kindName base.KindName, call CallCtx) error {
	if !slices.Contains(place.Makes(), kindName) {
		return mayNotMake(ctx, place, kindName, call)
	}
	return nil
}

func translatedMakeError(ctx context.Context, err error, place WorkspaceRef, kindName base.KindName, call CallCtx) error {
	if isMakeRefusal(err) {
		return mayNotMake(ctx, place, kindName, call)
	}
	return err
}

func isMakeRefusal(err error) bool {
	ce, ok := data.IsChordErrorCode(err, data.CodeForbidden)
	if !ok {
		return false
	}
	ns, key, ok := messageFromDetails(ce.Details)
	if !ok {
		return false
	}
	return (ns == ThingsPluginName || ns == "pi.things") && makeRefusals[key]
}

func mayNotMake(ctx context.Context, place WorkspaceRef, kindName base.KindName, call CallCtx) error {
	rawKinds, err := call.Get(ctx, ContractKinds, map[string]any{})
	if err != nil {
		return err
	}
	kindsView, ok := rawKinds.(ThingKindsViewRef)
	if !ok {
		return fmt.Errorf("roamharness: unexpected ThingKindsView ref %T", rawKinds)
	}
	kinds := kindsView.Kinds()
	wsKinds := kindsView.WorkspaceKinds()

	kind, hasKind := kinds[kindName]
	wsKind, hasWsKind := wsKinds[kindName]

	var rule *MakeRule
	if hasKind {
		rule = kind.Make
	} else if hasWsKind {
		rule = wsKind.Make
	}

	info := place.Info()
	var why string
	if hasWsKind {
		placeWsKind, hasPlaceWsKind := wsKinds[info.Kind]
		if !hasPlaceWsKind {
			why = fmt.Sprintf("%s's kind %s is not installed: it holds no workspaces", info.Workspace, AgentKind(string(info.Kind)))
		} else if placeWsKind.Leaf {
			why = fmt.Sprintf("%s is a %s, which holds no workspaces", info.Workspace, KindWord(info.Kind))
		}
	}
	if why == "" {
		if rule == nil {
			why = "only its plugin makes it"
		} else if rule.For == "people" {
			why = "people only: ask a person"
		} else {
			rungName := rungNames[rule.AtLeastAgents]
			if rungName == "" {
				rungName = rule.AtLeastAgents
			}
			why = fmt.Sprintf("making it needs %s there (agents)", rungName)
		}
	}

	one := ""
	if hasKind && (kind.Override || kind.OnePerPlace) {
		one = fmt.Sprintf(
			"; if one lives there already, change that one (find it with %s; api(%q) lists its tools)",
			AgentTool(WorkspaceKindName, "things"),
			AgentKind(string(kindName)),
		)
	}

	return data.Forbidden(
		fmt.Sprintf("you may not make %s in %s: %s%s", AgentKind(string(kindName)), info.Workspace, why, one),
		delta.JsonObjectOf("message", thingsMessage("mayNotMake")),
	)
}

// KindWord returns a workspace kind as the agents' texts name it: its name's last dot segment
// (apps/p4/plugins/harness/agent-make.ts:210).
func KindWord(kind base.KindName) string {
	s := string(kind)
	if idx := strings.LastIndex(s, "."); idx >= 0 {
		return s[idx+1:]
	}
	return s
}

// NoPlace returns the uniform refusal for a workspace the agents have no role in
// (apps/p4/plugins/harness/agent-make.ts:220).
func NoPlace(workspace base.WorkspaceId) error {
	return data.Forbidden(
		fmt.Sprintf("%s is no place you have a role in (%s lists them)", workspace, AgentTool(WorkspaceKindName, "workspaces")),
		delta.JsonObjectOf("message", thingsMessage("notReachable")),
	)
}
