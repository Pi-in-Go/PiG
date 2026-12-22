package base

import (
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// SessionAccess is the base remote contract `p4.session-access` (apps/p4/src/api/v1/session-access.ts:16).
// Params: { session: SessionId, callerKey: CallerKey }
// HostAddress: Server()
// State: { answer: null | { agentThing: string, ticks: string[] } }
var SessionAccess = mustSessionAccessContract()

func mustSessionAccessContract() *contracts.Contract {
	answerSchema := contracts.Union([]contracts.Schema{
		contracts.Nul(),
		contracts.Obj(
			contracts.Prop("agentThing", contracts.Str()),
			contracts.Prop("ticks", contracts.Arr(contracts.Str())),
		),
	})
	c, err := contracts.Remote("p4.session-access", contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("session", contracts.Str()),
			contracts.Prop("callerKey", contracts.Str()),
		},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return ServerAddress(), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("answer", answerSchema),
		},
	})
	if err != nil {
		panic(fmt.Sprintf("pig-roam base: define SessionAccess contract: %v", err))
	}
	return c
}

// SessionAccessAnswer is the decoded form of SessionAccess.state.answer.
type SessionAccessAnswer struct {
	AgentThing string   `json:"agentThing"`
	Ticks      []string `json:"ticks"`
}

// EncodeSessionAccessAnswer encodes a *SessionAccessAnswer as a delta.JsonValue
// (nil -> JSON null).
func EncodeSessionAccessAnswer(a *SessionAccessAnswer) delta.JsonValue {
	if a == nil {
		return nil
	}
	ticks := make([]any, len(a.Ticks))
	for i, t := range a.Ticks {
		ticks[i] = t
	}
	return delta.JsonObjectOf(
		"agentThing", a.AgentThing,
		"ticks", ticks,
	)
}

// DecodeSessionAccessAnswer decodes SessionAccess.state.answer from a delta.JsonValue.
// Returns nil when the answer is JSON null or malformed.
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
		AgentThing: agentThing,
		Ticks:      ticks,
	}
}

// AdmitRoute is the session worker route's live admission (apps/p4/src/server.ts:656).
//   - server principal: allowed unconditionally.
//   - worker principal: denied ("a worker reaches no other session's worker").
//   - person principal: derives live from SessionAccess(session, callerKey).answer;
//     null -> denied ("no access to this session"), non-null -> allowed.
func AdmitRoute(principal data.Principal, address contracts.Address, self host.AdmitSelf) (any, error) {
	parsed, ok := ParsePrincipal(principal)
	if !ok {
		return state.NewConstant(host.Deny("invalid principal")), nil
	}
	switch parsed.Kind {
	case "server":
		return state.NewConstant(host.Allow(nil)), nil
	case "worker":
		return state.NewConstant(host.Deny("a worker reaches no other session's worker")), nil
	case "person":
		sess, _ := address.Params.Value("session").(string)
		if sess == "" {
			// Compat fallback if address uses legacy "id" param.
			sess, _ = address.Params.Value("id").(string)
		}
		agentRef := self.Get(SessionAccess, delta.JsonObjectOf(
			"session", sess,
			"callerKey", string(CallerKeyOf(principal)),
		))
		answerSource := agentRef.Member("answer")
		return self.Derive([]any{answerSource}, func(values []any) (delta.JsonValue, error) {
			if len(values) == 0 || values[0] == nil {
				return host.Deny("no access to this session"), nil
			}
			return host.Allow(nil), nil
		}), nil
	default:
		return state.NewConstant(host.Deny("no access to this session")), nil
	}
}

// AdmitBySessionAccess builds a Chord remote-object Admit function for session
// worker objects (apps/p4/src/api/v1/admit-by-session-access.ts:26).
//
// declaredTicks lists the contract's tick names (when empty, Contract.CurrentVersion.TickNames
// is used). Server and the session's own worker receive all declared ticks (expanding to their
// granted members via Chord); other workers are denied; persons receive the intersection of
// SessionAccess.answer.ticks with the declared ticks, live.
func AdmitBySessionAccess(typ *contracts.Contract, declaredTicks ...string) (host.Admit, error) {
	grants := slices.Clone(declaredTicks)
	if len(grants) == 0 && typ != nil {
		v, err := contracts.CurrentVersion(typ)
		if err != nil {
			return nil, err
		}
		grants = slices.Clone(v.TickNames)
	}
	allGranted := make([]any, len(grants))
	for i, g := range grants {
		allGranted[i] = g
	}
	allowAll := host.Allow(delta.JsonObjectOf("granted", allGranted))

	return func(_ *delta.JsonObject, principal data.Principal, self host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
		regVal := self.Registry(EraseRegistry(WorkerRuntimeRegistry))
		rtVal := regVal.Value()
		rt, ok := rtVal.(*WorkerRuntime)
		if !ok || rt == nil {
			return nil, fmt.Errorf("pig-roam: WorkerRuntime registry not available")
		}
		session := rt.Session

		parsed, ok := ParsePrincipal(principal)
		if !ok {
			return host.Expose(state.NewConstant(host.Deny("invalid principal"))), nil
		}
		switch parsed.Kind {
		case "server":
			return host.Expose(state.NewConstant(allowAll)), nil
		case "worker":
			if parsed.Session == session {
				return host.Expose(state.NewConstant(allowAll)), nil
			}
			return host.Expose(state.NewConstant(host.Deny("a worker reaches no other session's objects"))), nil
		case "person":
			ref := self.Get(SessionAccess, delta.JsonObjectOf(
				"session", string(session),
				"callerKey", string(CallerKeyOf(principal)),
			))
			ansSrc := ref.Member("answer")
			return self.Derive([]any{ansSrc}, func(values []any) (delta.JsonValue, error) {
				if len(values) == 0 || values[0] == nil {
					return host.Deny("no access to this session"), nil
				}
				ans := DecodeSessionAccessAnswer(values[0])
				if ans == nil {
					return host.Deny("no access to this session"), nil
				}
				matched := make([]any, 0, len(grants))
				for _, g := range grants {
					if slices.Contains(ans.Ticks, g) {
						matched = append(matched, g)
					}
				}
				return host.Allow(delta.JsonObjectOf("granted", matched)), nil
			}), nil
		default:
			return host.Expose(state.NewConstant(host.Deny("no access to this session"))), nil
		}
	}, nil
}
