package sessions

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Facts holds a session row's published facts: touchedAt, attention, and SessionSummary.
// Upstream: apps/p4/plugins/sessions/facts.ts:33.
type Facts struct {
	TouchedAt EpochMs
	Attention things.Attention
	Summary   SessionSummaryData
}

// FactsSource is the subset of an agent row needed to derive Facts (facts.ts:46).
type FactsSource struct {
	CreatedAt     EpochMs
	LastMessageAt EpochMs
	Run           RunState
	Busy          int
	AnsweredAt    EpochMs
}

// FactsOf derives a session's row facts from its agent row:
//   - touchedAt = lastMessageAt if non-zero, else createdAt
//   - attention = failed if run.kind == "failed", else working if busy > 0, else none
//   - summary = { run: run.kind, reason? (failed/stopped only, never detail), busy, answeredAt }
//
// Upstream: apps/p4/plugins/sessions/facts.ts:59-68.
func FactsOf(row FactsSource) Facts {
	var reason string
	if row.Run.Kind == "failed" || row.Run.Kind == "stopped" {
		reason = row.Run.Reason
	}
	attention := things.AttentionNone
	if row.Run.Kind == "failed" {
		attention = things.AttentionFailed
	} else if row.Busy > 0 {
		attention = things.AttentionWorking
	}
	touchedAt := row.LastMessageAt
	if touchedAt == 0 {
		touchedAt = row.CreatedAt
	}
	return Facts{
		TouchedAt: touchedAt,
		Attention: attention,
		Summary: SessionSummaryData{
			Run:        row.Run.Kind,
			Reason:     reason,
			Busy:       row.Busy,
			AnsweredAt: row.AnsweredAt,
		},
	}
}

// SameFacts reports whether a and b have identical touchedAt, attention, and summary fields.
// Upstream: apps/p4/plugins/sessions/facts.ts:71-78.
func SameFacts(a, b Facts) bool {
	return a.TouchedAt == b.TouchedAt &&
		a.Attention == b.Attention &&
		a.Summary.Run == b.Summary.Run &&
		a.Summary.Reason == b.Summary.Reason &&
		a.Summary.Busy == b.Summary.Busy &&
		a.Summary.AnsweredAt == b.Summary.AnsweredAt
}

// FactsPublisher is the local contract `p4.sessions.facts-publisher` v1
// (upstream apps/p4/plugins/sessions/facts.ts:36).
var FactsPublisher = mustLocalContract(PluginID("facts-publisher"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("publish", contracts.NewMethod(contracts.Obj(
			contracts.Prop("session", SessionIDSchema),
		))),
	},
})

// sessionTurns serializes per-session publication turns so concurrent publish calls
// for the same session execute strictly one at a time in arrival order.
type sessionTurns struct {
	mu    sync.Mutex
	locks map[SessionID]*sync.Mutex
}

func newSessionTurns() *sessionTurns {
	return &sessionTurns{locks: make(map[SessionID]*sync.Mutex)}
}

func (st *sessionTurns) lock(session SessionID) func() {
	st.mu.Lock()
	m, ok := st.locks[session]
	if !ok {
		m = &sync.Mutex{}
		st.locks[session] = m
	}
	st.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// PublishSessionFacts reads session's agent row from storeRef and current World facts,
// writing World.SetFacts only when they differ. Returns true if World was updated.
//
// Upstream: apps/p4/plugins/sessions/facts.ts:109-127.
func PublishSessionFacts(ctx context.Context, storeRef *host.Reference, world *things.World, session SessionID) (bool, error) {
	if storeRef == nil || world == nil {
		return false, nil
	}
	q, err := refQuery(storeRef, "agents", "ofSession")
	if err != nil {
		return false, err
	}
	page, err := q.Page(delta.JsonObjectOf("session", string(session)), 1, ctx, contracts.QueryPageOptions{})
	if err != nil {
		return false, err
	}
	if len(page.Items) == 0 {
		return false, nil
	}
	rowObj, _ := page.Items[0].(*delta.JsonObject)
	if rowObj == nil {
		return false, nil
	}
	desired := FactsOf(factsSourceFromJSON(rowObj))

	wsInfo, err := world.WorkspaceInfo(things.ServerCaller(), string(session))
	if err != nil || wsInfo == nil || !wsInfo.Present {
		// Archived or gone: nothing to publish.
		return false, nil
	}
	if sameAsWorldInfo(desired, wsInfo) {
		return false, nil
	}
	if err := world.SetFacts(string(session), int64(desired.TouchedAt), desired.Attention, desired.Summary.toMap(), int64(SessionSummary.Version)); err != nil {
		return false, err
	}
	return true, nil
}

// HealFacts scans every agent row in AgentStore in key order, compares each live
// session's World facts against FactsOf(row), and calls publish(session) for any
// that differ. Returns the number of sessions published.
//
// Upstream: apps/p4/plugins/sessions/facts.ts:144-162.
func HealFacts(
	ctx context.Context,
	storeRef *host.Reference,
	world *things.World,
	publish func(ctx context.Context, session SessionID) error,
) (int, error) {
	if storeRef == nil || world == nil {
		return 0, nil
	}
	q, err := refQuery(storeRef, "agents", "all")
	if err != nil {
		return 0, err
	}
	asked := 0
	var after *string
	for {
		page, err := q.Page(delta.NewJsonObject(0), 500, ctx, contracts.QueryPageOptions{After: after})
		if err != nil {
			return asked, err
		}
		for _, item := range page.Items {
			rowObj, ok := item.(*delta.JsonObject)
			if !ok || rowObj == nil {
				continue
			}
			session := SessionID(jsonStr(rowObj, "session"))
			wsInfo, err := world.WorkspaceInfo(things.ServerCaller(), string(session))
			if err != nil || wsInfo == nil || !wsInfo.Present {
				continue
			}
			desired := FactsOf(factsSourceFromJSON(rowObj))
			if sameAsWorldInfo(desired, wsInfo) {
				continue
			}
			if err := publish(ctx, session); err != nil {
				return asked, err
			}
			asked++
		}
		if page.Next == nil || *page.Next == "" {
			break
		}
		after = page.Next
	}
	return asked, nil
}

// ServeFacts serves `FactsPublisher` (`p4.sessions.facts-publisher`) on h,
// serializing per-session publishes and running HealFacts on live startup.
//
// Upstream: apps/p4/plugins/sessions/facts.ts:84-102.
func ServeFacts(h host.FacetHost, world *things.World, onError func(msg string, err error)) error {
	return h.Serve(
		FactsPublisher,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			storeRef := self.Get(AgentStore, delta.NewJsonObject(0))
			turns := newSessionTurns()

			publish := func(ctx context.Context, session SessionID) error {
				unlock := turns.lock(session)
				defer unlock()
				if _, err := PublishSessionFacts(ctx, storeRef, world, session); err != nil {
					if ctx.Err() == nil && onError != nil {
						onError("sessions: "+string(session)+"'s facts were not published", err)
					}
				}
				return nil
			}

			self.OnLive(func(ctx host.Ctx) *host.Handled {
				_, _ = HealFacts(ctx, storeRef, world, publish)
				return nil
			})

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"publish": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						session := SessionID(jsonStr(args.(*delta.JsonObject), "session"))
						_ = publish(ctx, session)
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func factsSourceFromJSON(row *delta.JsonObject) FactsSource {
	return FactsSource{
		CreatedAt:     EpochMs(jsonInt64(row, "createdAt")),
		LastMessageAt: EpochMs(jsonInt64(row, "lastMessageAt")),
		Run:           ParseRunState(row.Value("run")),
		Busy:          int(jsonInt64(row, "busy")),
		AnsweredAt:    EpochMs(jsonInt64(row, "answeredAt")),
	}
}

func sameAsWorldInfo(desired Facts, wsInfo *things.WorkspaceInfo) bool {
	if wsInfo == nil || wsInfo.Summary == nil {
		return false
	}
	var current SessionSummaryData
	switch s := wsInfo.Summary.(type) {
	case map[string]any:
		raw, err := json.Marshal(s)
		if err != nil {
			return false
		}
		if err := json.Unmarshal(raw, &current); err != nil {
			return false
		}
	case SessionSummaryData:
		current = s
	default:
		raw, err := json.Marshal(s)
		if err != nil {
			return false
		}
		if err := json.Unmarshal(raw, &current); err != nil {
			return false
		}
	}
	return SameFacts(desired, Facts{
		TouchedAt: EpochMs(wsInfo.TouchedAt),
		Attention: wsInfo.Attention,
		Summary:   current,
	})
}

// MarkOf computes a session row's status mark in priority order:
// failed > unread (readAt < answeredAt) > working > idle.
// Upstream: apps/p4/plugins/sessions/status.ts:22-29.
func MarkOf(attention things.Attention, summary *SessionSummaryData, readAt *EpochMs) string {
	if attention == things.AttentionFailed {
		return "failed"
	}
	if readAt != nil && summary != nil && *readAt < summary.AnsweredAt {
		return "unread"
	}
	if attention == things.AttentionWorking {
		return "working"
	}
	return "idle"
}
