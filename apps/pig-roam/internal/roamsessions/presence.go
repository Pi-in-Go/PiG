package roamsessions

import (
	"context"
	"fmt"
	"slices"
	"unicode/utf16"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// Who has a session open now, served on the server:
//   - `SessionPresence { session }`: count and first `FirstHere` people by name
//   - `SessionHere { session }`: everyone by name, a page at a time (`HerePageSize`)
//
// Backed by Chord's host presence (`h.References(SessionPresence)`), grouped
// once per change in `Presences` with per-session slice identity preserved when
// unchanged, and projected as an ordered member (`HereRows`) for `SessionHere`.
// Upstream: apps/p4/plugins/sessions/presence.ts.

// HerePageSize is how many people SessionHere sends initially and per `more`.
// Upstream: apps/p4/plugins/sessions/presence.ts (`PAGE = 50`).
const HerePageSize = 50

// HereOrder defines SessionHere's row order: by name, then by person id, in
// UTF-16 code unit order (matching Chord's ordered member semantics).
// Upstream: apps/p4/plugins/sessions/presence.ts (`HereOrder`).
var HereOrder = mustHereOrder()

func mustHereOrder() *contracts.OrderedMember {
	m, err := contracts.Ordered(PresentPersonSchema, contracts.OrderedOptions{
		Key:   []string{"person"},
		Order: []string{"name", "person"},
	})
	if err != nil {
		panic(fmt.Sprintf("roamsessions: declare HereOrder: %v", err))
	}
	return m
}

// Presences is the host-wide local contract `pi.sessions.presences` v1 grouping
// SessionPresence holders by session.
// Upstream: apps/p4/plugins/sessions/presence.ts (`Presences`).
var Presences = mustLocalContract(PluginID("presences"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("bySession", contracts.Map(contracts.Arr(PresentPersonSchema))),
	},
})

// HereRows is the local contract `pi.sessions.here-rows` v1 exposing one
// session's present people as an ordered member for SessionHere's list.
// Upstream: apps/p4/plugins/sessions/presence.ts (`HereRows`).
var HereRows = mustLocalContract(PluginID("here-rows"), contracts.LocalDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("session", contracts.Str(contracts.Min(1), contracts.Max(200))),
	},
	Members: []contracts.LocalEntry{
		contracts.Mem("rows", HereOrder),
	},
})

// CompareUTF16 compares strings a and b by UTF-16 code unit order, matching
// JavaScript's `<` / `>` and Chord's ordered member comparison.
func CompareUTF16(a, b string) int {
	if a == b {
		return 0
	}
	// Fast path for pure ASCII prefix.
	i := 0
	for i < len(a) && i < len(b) && a[i] < 0x80 && b[i] < 0x80 {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
		i++
	}
	ua := utf16.Encode([]rune(a[i:]))
	ub := utf16.Encode([]rune(b[i:]))
	n := len(ua)
	if len(ub) < n {
		n = len(ub)
	}
	for j := 0; j < n; j++ {
		if ua[j] != ub[j] {
			if ua[j] < ub[j] {
				return -1
			}
			return 1
		}
	}
	if len(ua) < len(ub) {
		return -1
	}
	if len(ua) > len(ub) {
		return 1
	}
	return 0
}

// ComparePresentPerson compares two PresentPerson rows in HereOrder:
// by Name (UTF-16 code unit), then by Person ID (UTF-16 code unit).
func ComparePresentPerson(a, b PresentPerson) int {
	if cmp := CompareUTF16(a.Name, b.Name); cmp != 0 {
		return cmp
	}
	return CompareUTF16(string(a.Person), string(b.Person))
}

// BySession groups SessionPresence references by session: person principals
// only, each person once per session (keeping their first tab's name), sorted
// by HereOrder; preserves the slice from previous whenever a session's people
// (and names and order) are unchanged.
// Upstream: apps/p4/plugins/sessions/presence.ts (`bySession`).
func BySession(references []host.Presence, previous map[SessionID][]PresentPerson) map[SessionID][]PresentPerson {
	grouped := make(map[SessionID]map[PersonID]PresentPerson)
	for _, ref := range references {
		parsed, ok := base.ParsePrincipal(ref.Principal)
		if !ok || parsed.Kind != "person" {
			continue
		}
		session := presenceSession(ref.Params)
		if session == "" {
			continue
		}
		people := grouped[session]
		if people == nil {
			people = make(map[PersonID]PresentPerson)
			grouped[session] = people
		}
		if _, exists := people[parsed.Person]; !exists {
			people[parsed.Person] = PresentPerson{Person: parsed.Person, Name: parsed.Name}
		}
	}
	next := make(map[SessionID][]PresentPerson, len(grouped))
	for session, people := range grouped {
		row := make([]PresentPerson, 0, len(people))
		for _, p := range people {
			row = append(row, p)
		}
		slices.SortFunc(row, ComparePresentPerson)
		if previous != nil {
			if kept, ok := previous[session]; ok && samePeople(kept, row) {
				next[session] = kept
				continue
			}
		}
		next[session] = row
	}
	return next
}

func samePeople(a, b []PresentPerson) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Person != b[i].Person || a[i].Name != b[i].Name {
			return false
		}
	}
	return true
}

func presenceSession(params any) SessionID {
	switch p := params.(type) {
	case *delta.JsonObject:
		return SessionID(jsonStr(p, "session"))
	case map[string]any:
		s, _ := p["session"].(string)
		return SessionID(s)
	default:
		return ""
	}
}

func parsePresenceList(raw delta.JsonValue) []host.Presence {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]host.Presence, 0, len(arr))
	for _, item := range arr {
		obj, ok := item.(*delta.JsonObject)
		if !ok || obj == nil {
			continue
		}
		principalObj, _ := obj.Value("principal").(*delta.JsonObject)
		out = append(out, host.Presence{
			Params:      obj.Value("params"),
			Principal:   principalObj,
			Incarnation: jsonStr(obj, "incarnation"),
		})
	}
	return out
}

func bySessionToJSON(by map[SessionID][]PresentPerson) *delta.JsonObject {
	keys := make([]SessionID, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	obj := delta.NewJsonObject(len(keys))
	for _, k := range keys {
		people := by[k]
		arr := make([]any, len(people))
		for i, p := range people {
			arr[i] = p.toJSON()
		}
		obj.Set(string(k), arr)
	}
	return obj
}

func sessionRowsFromJSON(byObj *delta.JsonObject, session SessionID) []delta.JsonValue {
	if byObj == nil {
		return []delta.JsonValue{}
	}
	raw, ok := byObj.Value(string(session)).([]any)
	if !ok || len(raw) == 0 {
		return []delta.JsonValue{}
	}
	out := make([]delta.JsonValue, len(raw))
	copy(out, raw)
	return out
}

func sameJSONPeople(a, b []delta.JsonValue) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		pa := ParsePresentPerson(a[i])
		pb := ParsePresentPerson(b[i])
		if pa.Person != pb.Person || pa.Name != pb.Name {
			return false
		}
	}
	return true
}

func admitPresenceOrHere(params *delta.JsonObject, principal data.Principal, self host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
	session := SessionID(jsonStr(params, "session"))
	parsed, ok := base.ParsePrincipal(principal)
	if !ok {
		return host.Expose(state.NewConstant(host.Deny("sessions: no access to this session"))), nil
	}
	switch parsed.Kind {
	case "server":
		return host.Expose(state.NewConstant(host.Allow(delta.NewJsonObject(0)))), nil
	case "worker":
		return host.Expose(state.NewConstant(host.Deny("sessions: no access to this session"))), nil
	case "person":
		ref := self.Get(base.SessionAccess, delta.JsonObjectOf(
			"session", string(session),
			"callerKey", string(base.CallerKeyOf(principal)),
		))
		answer := ref.Member("answer")
		return self.Derive([]any{answer}, func(values []any) (delta.JsonValue, error) {
			if len(values) == 0 || values[0] == nil {
				return host.Deny("sessions: no access to this session"), nil
			}
			return host.Allow(delta.NewJsonObject(0)), nil
		}), nil
	default:
		return host.Expose(state.NewConstant(host.Deny("sessions: no access to this session"))), nil
	}
}

// ServePresence serves Presences, SessionPresence, HereRows, and SessionHere on h.
// Upstream: apps/p4/plugins/sessions/presence.ts (`servePresence`).
func ServePresence(h host.FacetHost) error {
	if err := h.Serve(
		Presences,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			last := make(map[SessionID][]PresentPerson)
			refs := h.References(SessionPresence)
			by := self.Derive([]any{refs}, func(values []any) (delta.JsonValue, error) {
				var raw delta.JsonValue
				if len(values) > 0 {
					raw = values[0]
				}
				last = BySession(parsePresenceList(raw), last)
				return bySessionToJSON(last), nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"bySession": by,
				},
			}, nil
		}),
		host.ServeOptions{},
	); err != nil {
		return err
	}

	if err := h.Serve(
		SessionPresence,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			session := SessionID(jsonStr(params, "session"))
			all := self.Get(Presences, delta.NewJsonObject(0)).Member("bySession")
			count := self.Derive([]any{all}, func(values []any) (delta.JsonValue, error) {
				var obj *delta.JsonObject
				if len(values) > 0 {
					obj, _ = values[0].(*delta.JsonObject)
				}
				return len(sessionRowsFromJSON(obj, session)), nil
			})
			first := self.Derive([]any{all}, func(values []any) (delta.JsonValue, error) {
				var obj *delta.JsonObject
				if len(values) > 0 {
					obj, _ = values[0].(*delta.JsonObject)
				}
				rows := sessionRowsFromJSON(obj, session)
				n := len(rows)
				if n > FirstHere {
					n = FirstHere
				}
				out := make([]any, n)
				for i := 0; i < n; i++ {
					out[i] = rows[i]
				}
				return out, nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"count": count,
					"first": first,
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitPresenceOrHere},
	); err != nil {
		return err
	}

	if err := h.Serve(
		HereRows,
		host.LocalFactory(func(params *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			session := SessionID(jsonStr(params, "session"))
			all := self.Get(Presences, delta.NewJsonObject(0)).Member("bySession")
			rows := self.Ordered(func(observer host.FollowObserver[any], ctx context.Context) (*host.FollowAttachment[[]delta.JsonValue], error) {
				watch, err := all.Watch(ctx)
				if err != nil {
					return nil, err
				}
				initialObj, _ := watch.Value().(*delta.JsonObject)
				shown := sessionRowsFromJSON(initialObj, session)
				if !chord.StartUnlessEnded(func() {
					watch.Start(func(wctx context.Context, call chord.WatchCall[delta.JsonValue]) error {
						if call.Kind == chord.WatchCallFailed {
							observer.Advance(chord.WatchCall[any]{Kind: chord.WatchCallFailed, Error: call.Error}, wctx)
							return nil
						}
						nextObj, _ := call.Value.(*delta.JsonObject)
						next := sessionRowsFromJSON(nextObj, session)
						if sameJSONPeople(shown, next) {
							return nil
						}
						shown = next
						arr := make([]any, len(next))
						copy(arr, next)
						observer.Advance(chord.WatchCall[any]{
							Kind:    chord.WatchCallValue,
							Value:   next,
							Ops:     []delta.Op{{"r", arr}},
							Retired: false,
						}, wctx)
						return nil
					})
				}) {
					_, _ = watch.Stop()
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					return nil, chord.ErrWatchStopped
				}
				return &host.FollowAttachment[[]delta.JsonValue]{
					Value: shown,
					// Detach runs inside the Chord host section; calling watch.Stop() synchronously blocks on
					// <-watch.closed if a concurrent ctx cancellation is waiting for that same host section to
					// unsubscribe (relevant when apps/pig-roam builds against released PiG v0.9.6 under GOWORK=off).
					Detach: func() { go func() { _, _ = watch.Stop() }() },
				}, nil
			})
			return contracts.MembersImplementation{
				Ordered: map[string]any{
					"rows": rows,
				},
			}, nil
		}),
		host.ServeOptions{},
	); err != nil {
		return err
	}

	return h.Serve(
		SessionHere,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			session := SessionID(jsonStr(params, "session"))
			rowsRef := self.Get(HereRows, delta.JsonObjectOf("session", string(session))).Ordered("rows")
			list := self.ListOrdered("here", rowsRef, host.ListOptions{First: HerePageSize})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"list": list.Value(),
				},
				Methods: map[string]contracts.MethodFunction{
					"more": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return nil, list.More(ctx)
					},
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitPresenceOrHere},
	)
}
