// Ports packages/durable/src/harness/run-ends.ts.
//
// Run ends: the commit that ends a run notes how it ended, and once that commit is published the Harness hands the end
// to the onRunEnd hooks of the extensions its conversation selected (spec §8.8). Nothing is stored for it: the call is
// made by the process that published the commit, or by none.

package harness

import (
	"context"
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/session"
)

// RunEndsHost is what the Harness reads and reports through, for the hooks and their RunEndApi.
type RunEndsHost struct {
	Documents      durable.DocumentReader
	Entry          func(ctx context.Context, conversationId durable.ConversationId, id durable.EntryId) (*durable.EntryRecord, error)
	Entries        func(ctx context.Context, conversationId durable.ConversationId, query durable.EntryQuery, limit int, cursor durable.Cursor) (durable.Page[durable.EntryRecord, durable.Cursor], error)
	Snapshot       func() durable.RegistrySnapshot
	Settings       func() durable.Settings
	Models         func() durable.Models
	Now            func() float64
	Report         func(ctx context.Context, err error, info durable.ReportInfo)
	FollowNotes    func(listener func(ctx context.Context, notes []any)) func()
	SubscribeClose func(listener func()) func()
}

// runEndNote is what the commit that ends a run notes: the end, and the conversation's stored extension selection then.
type runEndNote struct {
	conversationId durable.ConversationId
	end            RunEnd
	extensions     *ExtensionSelection
}

// noteRunEnd notes in the commit that ends a run how it ended, with the extensions its conversation selects as of that
// commit; the Harness calls their onRunEnd hooks once the commit is published (followRunEnds).
func noteRunEnd(tx durable.Tx, conversationId durable.ConversationId, end RunEnd) error {
	transaction, ok := tx.(*session.Transaction)
	if !ok {
		return nil
	}
	draft, err := docDraft(tx, AgentDoc, conversationId)
	if err != nil {
		return err
	}
	var selected *ExtensionSelection
	if rawExt := draft.Get("extensions"); rawExt != nil {
		copied, err := durable.CopyJson(rawExt)
		if err != nil {
			return err
		}
		ext, err := durable.FromJsonValue[ExtensionSelection](copied)
		if err != nil {
			return err
		}
		selected = &ext
	}
	return transaction.Note(runEndNote{
		conversationId: conversationId,
		end:            end,
		extensions:     selected,
	})
}

// conversationTail returns the newest entry visible from conversationId, the commit's own appends included
// (Transaction.Tail).
func conversationTail(tx durable.Tx, conversationId durable.ConversationId) (*durable.EntryId, error) {
	if transaction, ok := tx.(*session.Transaction); ok {
		return transaction.Tail(conversationId)
	}
	return nil, nil
}

var (
	reportRegistryHostError = durable.ReportInfo{Kind: durable.ReportHostError, Callback: durable.HostCallbackRegistry}
	reportSettingsHostError = durable.ReportInfo{Kind: durable.ReportHostError, Callback: durable.HostCallbackSettings}
)

// followRunEnds delivers run ends for the Harness behind host: for the ends a published commit noted, asynchronously
// after publication, call the onRunEnd hooks of the extensions each conversation selected, resolved against the
// registry and settings then, in extension order, each started at once and never awaited. They get ctx (detached from
// parent cancellation and cancelled when close begins).
func followRunEnds(ctx context.Context, host RunEndsHost) {
	hookCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	host.SubscribeClose(func() { cancel() })

	var mu sync.Mutex
	var queue [][]runEndNote
	draining := false

	drain := func() {
		for {
			mu.Lock()
			if len(queue) == 0 {
				draining = false
				mu.Unlock()
				return
			}
			batch := queue[0]
			queue = queue[1:]
			mu.Unlock()
			deliverRunEnds(hookCtx, host, batch)
		}
	}

	host.FollowNotes(func(_ context.Context, rawNotes []any) {
		var notes []runEndNote
		for _, raw := range rawNotes {
			if note, ok := raw.(runEndNote); ok {
				notes = append(notes, note)
			}
		}
		if len(notes) == 0 {
			return
		}
		mu.Lock()
		queue = append(queue, notes)
		start := !draining
		if start {
			draining = true
		}
		mu.Unlock()
		if start {
			go drain()
		}
	})
}

type runEndHookCall struct {
	note      runEndNote
	extension string
	observe   func(ctx context.Context, end RunEnd, api RunEndApi) error
	api       RunEndApi
}

func deliverRunEnds(ctx context.Context, host RunEndsHost, notes []runEndNote) {
	settings, err := callSafe(host.Settings)
	if err != nil {
		host.Report(ctx, err, reportSettingsHostError)
		return
	}
	// Every note's hooks are resolved before any is called: the registry is host code, so a panic ends the delivery as
	// one report, not halfway.
	calls, err := callSafe(func() []runEndHookCall {
		snapshot := host.Snapshot()
		var out []runEndHookCall
		for _, note := range notes {
			out = append(out, runEndHookCalls(host, note, snapshot, settings)...)
		}
		return out
	})
	if err != nil {
		host.Report(ctx, err, reportRegistryHostError)
		return
	}
	for _, call := range calls {
		call := call
		go func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					host.Report(ctx, panicToError(recovered), durable.ReportInfo{
						Kind:           durable.ReportExtensionError,
						Extension:      call.extension,
						ConversationId: &call.note.conversationId,
					})
				}
			}()
			if err := call.observe(ctx, call.note.end, call.api); err != nil {
				if ctx.Err() == nil {
					host.Report(ctx, err, durable.ReportInfo{
						Kind:           durable.ReportExtensionError,
						Extension:      call.extension,
						ConversationId: &call.note.conversationId,
					})
				}
			}
		}()
	}
}

func callSafe[T any](fn func() T) (result T, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = panicToError(recovered)
		}
	}()
	return fn(), nil
}

func panicToError(recovered any) error {
	if err, ok := recovered.(error); ok {
		return err
	}
	return fmt.Errorf("%v", recovered)
}

func runEndHookCalls(host RunEndsHost, note runEndNote, snapshot durable.RegistrySnapshot, settings durable.Settings) []runEndHookCall {
	hooks := AgentHooks(selectExtensions(note.extensions, snapshot, settings), GenerationTask.AnyDefinition().Name)
	var calls []runEndHookCall
	var api RunEndApi
	for _, h := range hooks {
		genHooks, ok := h.Handlers.(*GenerationHooks)
		if !ok || genHooks == nil || genHooks.OnRunEnd == nil {
			continue
		}
		if api == nil {
			api = &runEndApiImpl{host: host, conversationId: note.conversationId}
		}
		calls = append(calls, runEndHookCall{
			note:      note,
			extension: h.Extension,
			observe:   genHooks.OnRunEnd,
			api:       api,
		})
	}
	return calls
}

type runEndApiImpl struct {
	host           RunEndsHost
	conversationId durable.ConversationId
}

var _ RunEndApi = (*runEndApiImpl)(nil)

func (api *runEndApiImpl) ConversationId() durable.ConversationId { return api.conversationId }
func (api *runEndApiImpl) Models() durable.Models                 { return api.host.Models() }
func (api *runEndApiImpl) Now() float64                           { return api.host.Now() }

func (api *runEndApiImpl) SnapshotErased(ctx context.Context, token durable.AnyDocToken, args ...any) (durable.JsonObject, error) {
	return api.host.Documents.SnapshotErased(ctx, token, args...)
}

func (api *runEndApiImpl) SnapshotAsOfErased(ctx context.Context, token durable.AnyDocToken, at durable.EntryId, args ...any) (durable.JsonObject, error) {
	return api.host.Documents.SnapshotAsOfErased(ctx, token, at, args...)
}

func (api *runEndApiImpl) Entry(ctx context.Context, id durable.EntryId) (*durable.EntryRecord, error) {
	return api.host.Entry(ctx, api.conversationId, id)
}

func (api *runEndApiImpl) Entries(ctx context.Context, query durable.EntryQuery, limit int, cursor durable.Cursor) (durable.Page[durable.EntryRecord, durable.Cursor], error) {
	return api.host.Entries(ctx, api.conversationId, query, limit, cursor)
}
