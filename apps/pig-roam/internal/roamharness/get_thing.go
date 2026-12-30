package roamharness

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

func thingsMessage(key string) contracts.MessageData {
	return contracts.MessageData{
		Namespace: things.MessageNamespace,
		Key:       key,
		Params:    []any{},
	}
}

// GetThing opens thing of kind for the current call scope as the session's agents:
// first through the session, else at its place (ThingPlace). Any failure other than
// the things layer's no-access denial (notGiven) is returned as it came with no further get
// (apps/p4/plugins/harness/get-thing.ts:39).
func GetThing(ctx context.Context, kind KindRef, thing base.ThingId, call CallCtx) (ThingHandle, error) {
	if call == nil {
		return nil, fmt.Errorf("getThing %s: a session worker's call scope only", kind.Name)
	}
	p := call.Principal()
	if p.Kind != "worker" {
		return nil, fmt.Errorf("getThing %s: a session worker's call scope only", kind.Name)
	}

	open := func(ws base.WorkspaceId) (any, error) {
		return call.Get(ctx, kind.ContractName, map[string]any{
			"workspace": string(ws),
			"thing":     string(thing),
		})
	}

	through, err := UnlessNotGiven(open(base.WorkspaceId(p.Session)))
	if err != nil {
		return nil, err
	}
	if through != nil {
		if h, ok := through.(ThingHandle); ok {
			return h, nil
		}
		return nil, fmt.Errorf("getThing %s: unexpected handle %T", kind.Name, through)
	}

	placeRaw, err := UnlessNotGiven(call.Get(ctx, ContractThingPlace, map[string]any{
		"thing": string(thing),
	}))
	if err != nil {
		return nil, err
	}
	if placeRaw != nil {
		placeRef, ok := placeRaw.(ThingPlaceRef)
		if !ok {
			return nil, fmt.Errorf("getThing %s: unexpected ThingPlace ref %T", kind.Name, placeRaw)
		}
		atRaw, err := UnlessNotGiven(open(placeRef.Workspace()))
		if err != nil {
			return nil, err
		}
		if atRaw != nil {
			if h, ok := atRaw.(ThingHandle); ok {
				return h, nil
			}
			return nil, fmt.Errorf("getThing %s: unexpected handle %T", kind.Name, atRaw)
		}
	}

	return nil, data.Forbidden(
		fmt.Sprintf(
			"%s is no %s you can reach: it is gone, of another kind, or you have no role where it is (%s lists what you can reach here and above; %s where you have a role).",
			thing,
			AgentKind(string(kind.Name)),
			AgentTool(WorkspaceKindName, "things"),
			AgentTool(WorkspaceKindName, "workspaces"),
		),
		delta.JsonObjectOf("message", thingsMessage("notReachable")),
	)
}

// GetThingWith opens thing of kind for this call scope and verifies that tick is granted,
// refusing with what the agents may do with it otherwise (apps/p4/plugins/harness/get-thing.ts:67).
func GetThingWith(ctx context.Context, kind KindRef, thing base.ThingId, tick string, call CallCtx) (ThingHandle, error) {
	ref, err := GetThing(ctx, kind, thing, call)
	if err != nil {
		return nil, err
	}
	granted := ref.Granted()
	if !granted[tick] {
		return nil, mayNotTick(string(thing), tick, granted)
	}
	return ref, nil
}

func mayNotTick(thing, tick string, granted map[string]bool) error {
	may := fmt.Sprintf("you may not %s %s", tick, thing)
	if granted["read"] {
		may = fmt.Sprintf("you may read %s but not %s it", thing, tick)
	}
	return data.Forbidden(may + " (ask a person for a role there)")
}

// UnlessNotGiven returns (val, nil) if err == nil, (zero, nil) if IsNotGiven(err),
// or (zero, err) for every other error (apps/p4/plugins/harness/get-thing.ts:87).
func UnlessNotGiven[T any](val T, err error) (T, error) {
	if err == nil {
		return val, nil
	}
	var zero T
	if IsNotGiven(err) {
		return zero, nil
	}
	return zero, err
}

// IsNotGiven reports whether err is the things layer's no-access denial:
// Chord forbidden with message key "notGiven" in the things namespace
// (apps/p4/plugins/harness/get-thing.ts:97).
func IsNotGiven(err error) bool {
	ce, ok := data.IsChordErrorCode(err, data.CodeForbidden)
	if !ok {
		return false
	}
	ns, key, ok := messageFromDetails(ce.Details)
	if !ok {
		return false
	}
	return (ns == ThingsPluginName || ns == "pi.things") && key == string(things.MsgNotGiven)
}

func messageFromDetails(details delta.JsonValue) (namespace, key string, ok bool) {
	if details == nil {
		return "", "", false
	}
	var msgRaw any
	switch d := details.(type) {
	case *delta.JsonObject:
		if d == nil {
			return "", "", false
		}
		msgRaw, _ = d.Get("message")
	case map[string]any:
		msgRaw = d["message"]
	default:
		return "", "", false
	}
	if msgRaw == nil {
		return "", "", false
	}
	switch m := msgRaw.(type) {
	case contracts.MessageData:
		return m.Namespace, m.Key, true
	case *contracts.MessageData:
		if m == nil {
			return "", "", false
		}
		return m.Namespace, m.Key, true
	case *delta.JsonObject:
		if m == nil {
			return "", "", false
		}
		ns, _ := m.Value("namespace").(string)
		k, _ := m.Value("key").(string)
		return ns, k, k != ""
	case map[string]any:
		ns, _ := m["namespace"].(string)
		k, _ := m["key"].(string)
		return ns, k, k != ""
	default:
		return "", "", false
	}
}
