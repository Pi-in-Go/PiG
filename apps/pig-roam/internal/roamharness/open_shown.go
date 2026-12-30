package roamharness

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transcript"
)

// OpenToolName is the `open` tool's installed name (`p4__things__workspace__open`)
// (apps/p4/plugins/harness/open-shown.ts:16).
var OpenToolName = AgentTool(WorkspaceKindName, "open")

// OpenRecipient identifies the person an `open` call showed a thing to.
type OpenRecipient struct {
	Person base.PersonId `json:"person"`
	Name   string        `json:"name"`
}

// OpenDetails is an `open` call's details: the thing, the workspace it lives in,
// and the person it was shown to (apps/p4/plugins/harness/open-shown.ts:22).
type OpenDetails struct {
	Thing     base.ThingId     `json:"thing"`
	Workspace base.WorkspaceId `json:"workspace"`
	To        OpenRecipient    `json:"to"`
}

// OpenOptions configures SessionSide.Open.
type OpenOptions struct {
	Focus bool
}

// SessionSide opens a thing beside the transcript in the session area.
type SessionSide interface {
	Open(thing base.ThingId, opts OpenOptions)
}

// OpenForAsker opens the thing a call showed in the session area around the transcript
// of the person it was shown to, without taking focus (apps/p4/plugins/harness/open-shown.ts:33).
func OpenForAsker(call transcript.ArrivedCall, reader base.PersonId, side SessionSide) {
	if side == nil || reader == "" {
		return
	}
	details, hasDetails := DetailsOf(call.Details)
	var asker base.PersonId
	var thing base.ThingId
	if hasDetails {
		asker = details.To.Person
		thing = details.Thing
	}
	if asker == "" && call.Turn != nil && call.Turn.Kind == transcript.AuthorPerson {
		asker = base.PersonId(call.Turn.Person)
	}
	if thing == "" {
		thing, _ = ThingArgument(call.Args)
	}
	if thing == "" || asker == "" || reader != asker {
		return
	}
	side.Open(thing, OpenOptions{Focus: false})
}

// ThingArgument extracts the non-empty `thing` string argument from args
// (apps/p4/plugins/harness/open-shown.ts:45).
func ThingArgument(args map[string]any) (base.ThingId, bool) {
	if args == nil {
		return "", false
	}
	s, ok := args["thing"].(string)
	if !ok || s == "" {
		return "", false
	}
	return base.ThingId(s), true
}

// DetailsOf reads OpenDetails from a tool call's details value
// (apps/p4/plugins/harness/open-shown.ts:54).
func DetailsOf(details any) (OpenDetails, bool) {
	if details == nil {
		return OpenDetails{}, false
	}
	switch d := details.(type) {
	case OpenDetails:
		return d, true
	case *OpenDetails:
		if d == nil {
			return OpenDetails{}, false
		}
		return *d, true
	case map[string]any:
		thing, _ := d["thing"].(string)
		ws, _ := d["workspace"].(string)
		toMap, _ := d["to"].(map[string]any)
		var to OpenRecipient
		if toMap != nil {
			p, _ := toMap["person"].(string)
			n, _ := toMap["name"].(string)
			to = OpenRecipient{Person: base.PersonId(p), Name: n}
		}
		if thing == "" && ws == "" && to.Person == "" {
			return OpenDetails{}, false
		}
		return OpenDetails{
			Thing:     base.ThingId(thing),
			Workspace: base.WorkspaceId(ws),
			To:        to,
		}, true
	default:
		return OpenDetails{}, false
	}
}
