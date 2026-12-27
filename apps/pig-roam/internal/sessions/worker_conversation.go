package sessions

import (
	"context"
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// ServeStart serves `SessionStart` (`p4.sessions.start`) on a session worker host.
// Only the server principal is admitted; answering it confirms the worker host is up.
//
// Upstream: apps/p4/plugins/sessions/start.ts:9-14.
func ServeStart(h host.FacetHost) error {
	return h.Serve(
		SessionStart,
		host.AdmittedFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{}, nil
		}),
		host.ServeOptions{
			Admit: func(_ *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				parsed, ok := base.ParsePrincipal(principal)
				if ok && parsed.Kind == "server" {
					return host.Expose(state.NewConstant(host.Allow(delta.NewJsonObject(0)))), nil
				}
				return host.Expose(state.NewConstant(host.Deny("sessions: the server only starts a worker"))), nil
			},
		},
	)
}

// FollowedConversation is the worker local contract `p4.sessions.followed-conversation` v1
// (upstream apps/p4/plugins/sessions/agent-conversation.ts:35).
var FollowedConversation = mustLocalContract(PluginID("followed-conversation"), contracts.LocalDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("conversation", ConversationKeySchema),
	},
	Members: []contracts.LocalEntry{
		contracts.Mem("raw", contracts.Unknown()),
		contracts.Mem("view", contracts.Unknown()),
	},
})

// AuthorOf extracts the person InputAuthor from the call's principal.
// Refuses non-person principals (server/worker must submit through SessionHarness).
//
// Upstream: apps/p4/plugins/sessions/agent-conversation.ts:116-120.
func AuthorOf(principal data.Principal) (InputAuthor, error) {
	parsed, ok := base.ParsePrincipal(principal)
	if !ok || parsed.Kind != "person" {
		kind := "unknown"
		if ok {
			kind = parsed.Kind
		}
		return InputAuthor{}, forbiddenErr(fmt.Sprintf("sessions: a %s sends through SessionHarness", kind))
	}
	return InputAuthor{
		Kind:   "person",
		Person: parsed.Person,
		Name:   parsed.Name,
	}, nil
}

// NamespacedRequestID namespaces a client's requestId per sender person so two
// people picking the same requestId both send while one person's retry is deduplicated.
// Upstream: apps/p4/plugins/sessions/agent-conversation.ts:94.
func NamespacedRequestID(person base.PersonId, requestID string) string {
	return fmt.Sprintf("sessions:%s:%s", person, requestID)
}

// EntriesQuery holds the parsed parameters for AgentConversation.entries.
type EntriesQuery struct {
	MinEntry *int64
	MaxEntry *int64
	Order    string // "ascending" | "descending" (default "descending")
	Limit    int
}

// ParseEntriesQuery decodes an EntriesQuery from JSON.
func ParseEntriesQuery(v delta.JsonValue) (EntriesQuery, error) {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return EntriesQuery{}, invalidArgs("sessions: expected EntriesQuery object")
	}
	q := EntriesQuery{
		Order: "descending",
		Limit: int(jsonInt64(obj, "limit")),
	}
	if q.Limit < 1 || q.Limit > 100 {
		return EntriesQuery{}, invalidArgs("sessions: limit must be 1..100")
	}
	if minV, ok := obj.Get("minEntry"); ok && minV != nil {
		n := anyToInt64(minV)
		q.MinEntry = &n
	}
	if maxV, ok := obj.Get("maxEntry"); ok && maxV != nil {
		n := anyToInt64(maxV)
		q.MaxEntry = &n
	}
	if ord, ok := jsonOptStr(obj, "order"); ok && ord != "" {
		if ord != "ascending" && ord != "descending" {
			return EntriesQuery{}, invalidArgs(fmt.Sprintf("sessions: invalid order %q", ord))
		}
		q.Order = ord
	}
	return q, nil
}

// EntriesOf queries a Durable conversation's entries page, mapping inline images to
// ImageReferences and returning items newest-last (reversing descending pages) + `more`.
//
// Upstream: apps/p4/plugins/sessions/agent-conversation.ts:123-137.
func EntriesOf(ctx context.Context, conv durableharness.Conversation, q EntriesQuery) (*delta.JsonObject, error) {
	order := q.Order
	if order == "" {
		order = "descending"
	}
	scanOrder := durable.ScanDescending
	if order == "ascending" {
		scanOrder = durable.ScanAscending
	}
	query := durable.EntryQuery{
		Order: &scanOrder,
	}
	if q.MinEntry != nil {
		id := durable.EntryId(*q.MinEntry)
		query.MinEntryId = &id
	}
	if q.MaxEntry != nil {
		id := durable.EntryId(*q.MaxEntry)
		query.MaxEntryId = &id
	}
	page, err := conv.Entries(ctx, query, q.Limit, nil)
	if err != nil {
		return nil, err
	}
	items := make([]any, len(page.Items))
	for i, rec := range page.Items {
		rawObj, err := entryRecordToJSON(rec)
		if err != nil {
			return nil, err
		}
		items[i] = ShownEntry(rawObj)
	}
	if order == "descending" {
		slices.Reverse(items)
	}
	return delta.JsonObjectOf(
		"items", items,
		"more", page.Next != nil,
	), nil
}

// ServeAgentConversation serves `FollowedConversation` (`p4.sessions.followed-conversation`)
// and `AgentConversation` (`p4.sessions.agent-conversation`) on a session worker host.
//
// Upstream: apps/p4/plugins/sessions/agent-conversation.ts:42-107.
func ServeAgentConversation(h host.FacetHost) error {
	if err := h.Serve(
		FollowedConversation,
		host.LocalFactory(func(params *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			convKey := ConversationKey(jsonStr(params, "conversation"))
			convID, err := ConversationIDOf(convKey)
			if err != nil {
				return contracts.MembersImplementation{}, invalidArgs(err.Error())
			}
			harnessReg := self.Registry(base.EraseRegistry(SessionHarnessRegistry))
			raw := self.FollowOver(harnessReg, func(val any, observer host.FollowObserver[any], ctx context.Context) (*host.FollowAttachment[delta.JsonValue], error) {
				open, _ := val.(OpenHarness)
				if open == nil {
					return &host.FollowAttachment[delta.JsonValue]{
						Value:  nil,
						Detach: func() {},
					}, nil
				}
				dur := open.Durable()
				if dur == nil {
					return &host.FollowAttachment[delta.JsonValue]{Value: nil, Detach: func() {}}, nil
				}
				found, err := dur.Conversation(ctx, convID)
				if err != nil {
					return nil, err
				}
				if found == nil {
					return &host.FollowAttachment[delta.JsonValue]{Value: nil, Detach: func() {}}, nil
				}
				handle, err := dur.ObserveConversation(ctx, convID, viewObserverFunc{
					advance: func(cbCtx context.Context, call chord.WatchCall[durableharness.ConversationView]) {
						if call.Kind == durable.WatchCallValue {
							if obj, err := conversationViewToJSON(call.Value); err == nil {
								observer.Advance(chord.WatchCall[any]{Kind: chord.WatchCallValue, Value: obj}, cbCtx)
							}
						}
					},
					end: func(end durable.WatchEnd) {
						observer.End(end)
					},
				}, nil)
				if err != nil {
					return nil, err
				}
				initial, err := conversationViewToJSON(handle.Value())
				if err != nil {
					handle.Detach()
					return nil, err
				}
				return &host.FollowAttachment[delta.JsonValue]{
					Value:  initial,
					Detach: handle.Detach,
				}, nil
			})

			mapper := NewViewMapper()
			view := self.Derive([]any{raw}, func(values []any) (delta.JsonValue, error) {
				if len(values) == 0 || values[0] == nil {
					return nil, nil
				}
				obj, ok := values[0].(*delta.JsonObject)
				if !ok || obj == nil {
					return values[0], nil
				}
				return mapper.Map(obj), nil
			})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"raw":  raw,
					"view": view,
				},
			}, nil
		}),
		host.ServeOptions{},
	); err != nil {
		return err
	}

	admit, err := base.AdmitBySessionAccess(AgentConversation, "read", "send", "stop")
	if err != nil {
		return err
	}

	return h.Serve(
		AgentConversation,
		host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			convKey := ConversationKey(jsonStr(params, "conversation"))
			convID, err := ConversationIDOf(convKey)
			if err != nil {
				return contracts.MembersImplementation{}, invalidArgs(err.Error())
			}
			harnessReg := self.Registry(base.EraseRegistry(SessionHarnessRegistry))
			followed := self.Get(FollowedConversation, delta.JsonObjectOf("conversation", string(convKey)))

			openConv := func(ctx context.Context) (OpenHarness, durableharness.Conversation, error) {
				val := harnessReg.Value()
				open, _ := val.(OpenHarness)
				if open == nil || open.Durable() == nil {
					return nil, nil, invalidArgs("sessions: harness not open")
				}
				found, err := open.Durable().Conversation(ctx, convID)
				if err != nil {
					return nil, nil, err
				}
				if found == nil {
					return nil, nil, invalidArgs(fmt.Sprintf("sessions: no conversation %s here", convKey))
				}
				return open, found, nil
			}
			viewWatch := self.Derive([]any{followed.Member("view")}, func(values []any) (delta.JsonValue, error) {
				if len(values) == 0 {
					return nil, nil
				}
				return values[0], nil
			})

			return contracts.MembersImplementation{
				StateBuild: map[string]contracts.StateBuilder{
					"view": func() chord.Watchable[delta.JsonValue] { return viewWatch },
				},
				Methods: map[string]contracts.MethodFunction{
					"entries": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						q, err := ParseEntriesQuery(args)
						if err != nil {
							return nil, err
						}
						_, conv, err := openConv(ctx)
						if err != nil {
							return nil, err
						}
						return EntriesOf(ctx, conv, q)
					},
					"image": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						ref, err := ParseImageRef(args)
						if err != nil {
							return nil, err
						}
						_, conv, err := openConv(ctx)
						if err != nil {
							return nil, err
						}
						if ref.Kind == "entry" {
							eid := durable.EntryId(ref.Entry)
							page, err := conv.Entries(ctx, durable.EntryQuery{
								MinEntryId: &eid,
								MaxEntryId: &eid,
							}, 1, nil)
							if err != nil {
								return nil, err
							}
							if len(page.Items) == 0 {
								return nil, invalidArgs("sessions: no image there")
							}
							entryObj, err := entryRecordToJSON(page.Items[0])
							if err != nil {
								return nil, err
							}
							return ImageBytes(EntryContent(entryObj, ref), ref.Part)
						}
						rawVal, err := followed.Member("raw").Value()
						if err != nil {
							return nil, err
						}
						rawObj, _ := rawVal.(*delta.JsonObject)
						return ImageBytes(QueuedContent(rawObj, ref.Item), ref.Part)
					},
					"submit": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						callPrincipal := principalFromContext(ctx)
						if callPrincipal == nil {
							callPrincipal = principal
						}
						author, err := AuthorOf(callPrincipal)
						if err != nil {
							return nil, err
						}
						obj := args.(*delta.JsonObject)
						text := jsonStr(obj, "text")
						reqID := jsonStr(obj, "requestId")
						open, _, err := openConv(ctx)
						if err != nil {
							return nil, err
						}
						ck := convKey
						_, err = open.Submit(ctx, &ck, SubmitInput{
							Text:      text,
							RequestId: NamespacedRequestID(author.Person, reqID),
							Author:    author,
						})
						return nil, err
					},
					"abort": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						_, conv, err := openConv(ctx)
						if err != nil {
							return nil, err
						}
						_, err = conv.Abort(ctx, nil)
						return nil, err
					},
				},
			}, nil
		}),
		host.ServeOptions{
			Admit: admit,
		},
	)
}

type viewObserverFunc struct {
	advance func(context.Context, chord.WatchCall[durableharness.ConversationView])
	end     func(durable.WatchEnd)
}

func (v viewObserverFunc) Advance(ctx context.Context, call chord.WatchCall[durableharness.ConversationView]) {
	if v.advance != nil {
		v.advance(ctx, call)
	}
}

func (v viewObserverFunc) End(end durable.WatchEnd) {
	if v.end != nil {
		v.end(end)
	}
}
