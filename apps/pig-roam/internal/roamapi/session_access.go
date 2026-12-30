package roamapi

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// SessionAccessContract is the base remote contract "pi.session-access" v1
// (apps/p4/src/api/v1/shared/session-access.ts).
var SessionAccessContract = mustSessionAccessContract()

func mustSessionAccessContract() *contracts.Contract {
	answerSchema := contracts.Union([]contracts.Schema{
		contracts.Nul(),
		contracts.Obj(
			contracts.Prop("agentThing", ThingIDSchema),
			contracts.Prop("ticks", contracts.Arr(contracts.Str())),
		),
	})
	c, err := contracts.Remote("pi.session-access", contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("session", SessionIDSchema),
			contracts.Prop("callerKey", CallerKeySchema),
		},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return ServerAddress(), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("answer", answerSchema),
		},
	})
	if err != nil {
		panic(fmt.Sprintf("roamapi: define SessionAccess contract: %v", err))
	}
	return c
}

// SessionAccessAnswer is the decoded form of SessionAccessContract's "answer" state member.
type SessionAccessAnswer struct {
	AgentThing ThingID  `json:"agentThing"`
	Ticks      []string `json:"ticks"`
}

// EncodeSessionAccessAnswer encodes a *SessionAccessAnswer as a delta.JsonValue (nil -> JSON null).
func EncodeSessionAccessAnswer(a *SessionAccessAnswer) delta.JsonValue {
	if a == nil {
		return nil
	}
	ticks := make([]any, len(a.Ticks))
	for i, t := range a.Ticks {
		ticks[i] = t
	}
	return delta.JsonObjectOf(
		"agentThing", string(a.AgentThing),
		"ticks", ticks,
	)
}

// DecodeSessionAccessAnswer decodes SessionAccess.state.answer from a delta.JsonValue.
// Returns nil when v is nil (JSON null) or malformed.
func DecodeSessionAccessAnswer(v delta.JsonValue) *SessionAccessAnswer {
	if v == nil {
		return nil
	}
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return nil
	}
	agentThing, ok := obj.Value("agentThing").(string)
	if !ok {
		return nil
	}
	rawTicks, _ := obj.Value("ticks").([]any)
	ticks := make([]string, 0, len(rawTicks))
	for _, item := range rawTicks {
		if s, ok := item.(string); ok {
			ticks = append(ticks, s)
		}
	}
	return &SessionAccessAnswer{
		AgentThing: ThingID(agentThing),
		Ticks:      ticks,
	}
}
