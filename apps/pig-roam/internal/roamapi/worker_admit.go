package roamapi

import (
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// AdmitBySessionAccess builds a Chord remote-object Admit function for session
// worker objects from the caller's answer on the session's agent thing
// (SessionAccessContract), live (apps/p4/src/api/v1/worker/admit-by-session-access.ts).
//
//   - server and the session's own worker: granted every declared tick.
//   - another session's worker: denied.
//   - person: granted exactly the intersection of SessionAccess.answer.ticks
//     with the contract's declared ticks, denied when answer is null.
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
		regVal := self.Registry(base.EraseRegistry(WorkerRuntimeRegistry))
		rt, ok := regVal.Value().(*WorkerRuntime)
		if !ok || rt == nil {
			return nil, fmt.Errorf("roamapi: WorkerRuntime registry not available")
		}
		session := rt.Session

		parsed, ok := base.ParsePrincipal(principal)
		if !ok {
			return host.Expose(state.NewConstant(host.Deny("invalid principal"))), nil
		}
		switch parsed.Kind {
		case "server":
			return host.Expose(state.NewConstant(allowAll)), nil
		case "worker":
			if SessionID(parsed.Session) == session {
				return host.Expose(state.NewConstant(allowAll)), nil
			}
			return host.Expose(state.NewConstant(host.Deny("a worker reaches no other session's objects"))), nil
		case "person":
			ref := self.Get(SessionAccessContract, delta.JsonObjectOf(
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
