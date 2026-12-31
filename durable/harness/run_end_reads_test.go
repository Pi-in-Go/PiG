// SPDX-License-Identifier: MIT

package harness

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/storage"
)

// Hold the real hook open while the test goroutine reads through it. Never retain an API past the callback or call Fatal on the hook goroutine.
func observeRunEnds(t *testing.T, setup *chatState) func(Conversation, string, func(context.Context, RunEnd, RunEndApi)) {
	t.Helper()
	type observation struct {
		ctx  context.Context
		end  RunEnd
		api  RunEndApi
		done chan struct{}
	}
	started := make(chan observation)
	hook := func(ctx context.Context, end RunEnd, api RunEndApi) error {
		done := make(chan struct{})
		select {
		case started <- observation{ctx, end, api, done}:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	if err := setup.Registry.Install(&durable.Extension{Name: "reader", Hooks: []durable.HookRegistration{Hook(GenerationTask, &GenerationHooks{OnRunEnd: hook})}}); err != nil {
		t.Fatal(err)
	}
	return func(c Conversation, text string, check func(context.Context, RunEnd, RunEndApi)) {
		t.Helper()
		sub := submitInput(t, c, text)
		select {
		case seen := <-started:
			func() {
				defer close(seen.done)
				if seen.api.ConversationId() != c.Id() || seen.end.Answer == nil || seen.end.First == nil || seen.end.Last == nil {
					t.Fatalf("unexpected end in conversation %v: %+v", seen.api.ConversationId(), seen.end)
				}
				check(seen.ctx, seen.end, seen.api)
			}()
		case <-time.After(3 * time.Second):
			t.Fatal("no run-end callback")
		}
		if got := must(sub.Wait(testContext)); got.Status != durable.SubmissionDone {
			t.Fatalf("%s: %+v", text, got)
		}
	}
}

// Pi: packages/durable/src/harness/run-ends.ts:160-178, packages/durable/src/harness/types.ts:1297-1315. Entries are committed reads of this conversation, regardless of the ID in a caller's query.
func TestRunEndApiCommittedVisibilityAndPaging(t *testing.T) {
	setup := chatSetup(t)
	observe := observeRunEnds(t, setup)
	var steps []ai.FauxResponseStep
	for _, text := range []string{"ancestor", "sibling", "later", "branch", "final"} {
		steps = append(steps, ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxText(text)}})
	}
	setup.Faux.SetResponses(steps)
	h, root := openChat(t, storage.NewMemoryStorage(), setup)
	defer closeHarness(t, h)
	h.Resume()
	var committed []durable.EntryId
	run := func(c Conversation, text string, parent []durable.EntryId) []durable.EntryId {
		t.Helper()
		var visible []durable.EntryId
		observe(c, text, func(ctx context.Context, end RunEnd, api RunEndApi) {
			visible = append(slices.Clone(parent), *end.First, *end.Answer)
			committed = append(committed, *end.First, *end.Answer)
			for _, id := range committed {
				entry := must(api.Entry(ctx, id))
				if slices.Contains(visible, id) {
					if entry == nil || entry.Id != id {
						t.Fatalf("%s lost committed entry %d", text, id)
					}
				} else if entry != nil || must(RunEndEntry(ctx, api, durable.UserEntry, id)) != nil || must(RunEndEntry(ctx, api, durable.AssistantEntry, id)) != nil {
					t.Fatalf("%s exposed foreign entry %d", text, id)
				}
			}
			for _, order := range []*durable.ScanOrder{nil, new(durable.ScanAscending), new(durable.ScanDescending)} {
				for _, bounds := range [][2]int{{0, len(visible) - 1}, {1, len(visible) - 1}, {1, 1}, {1, 0}} {
					lo, hi := bounds[0], bounds[1]
					want := slices.Clone(visible[lo : hi+1])
					if order == nil || *order == durable.ScanDescending {
						slices.Reverse(want)
					}
					for _, limit := range []int{1, 2, 3} {
						query := durable.EntryQuery{ConversationId: root.Id(), Order: order, MinEntryId: &visible[lo], MaxEntryId: &visible[hi]}
						var cursor durable.Cursor
						for start := 0; ; start += limit {
							page := must(api.Entries(ctx, query, limit, cursor))
							stop := min(start+limit, len(want))
							if !slices.Equal(entryIdsOf(page.Items), want[start:stop]) || (page.Next == nil) != (stop == len(want)) {
								t.Fatalf("%s page %d of %v, limit %d: ids=%v cursor=%v", text, start, want, limit, entryIdsOf(page.Items), page.Next)
							}
							if page.Next == nil {
								break
							}
							cursor = *page.Next
							if start == 0 && order != nil {
								opposite := durable.ScanDescending
								if *order == opposite {
									opposite = durable.ScanAscending
								}
								query.Order = &opposite
								if _, err := api.Entries(ctx, query, limit, cursor); err == nil {
									t.Fatalf("%s accepted a cursor in the opposite order", text)
								}
								query.Order = nil
							}
						}
					}
				}
			}
		})
		return visible
	}
	initial := run(root, "first", nil)
	fork := must(root.Fork(testContext, initial[1], ConversationCreateOptions{Ownership: ownerless}))
	sibling := must(h.CreateConversation(testContext, ConversationCreateOptions{Ownership: ownerless, Agent: &AgentChange{Model: SetTo(durable.ModelRef{Provider: "faux", ModelId: "faux-1"})}}))
	run(sibling, "sibling", nil)
	later := run(root, "later", initial)
	run(fork, "branch", initial)
	run(root, "final", later)
}

// Pi: packages/durable/src/harness/run-ends.ts:160-170. A hook observes live models and clock, not the values captured at publication.
func TestRunEndApiModelsAndNowReadPerAccess(t *testing.T) {
	setup := chatSetup(t)
	observe := observeRunEnds(t, setup)
	var current atomic.Pointer[ai.Models]
	current.Store(setup.Models)
	var clock atomic.Int64
	clock.Store(1700000001000)
	h := must(OpenHarness(testContext, storage.NewMemoryStorage(), HarnessOptions{
		ModelsFunc: func() durable.Models { return current.Load() }, Registry: setup.Registry, Now: func() float64 { return float64(clock.Load()) }, OnReport: setup.Reports.add,
	}))
	defer closeHarness(t, h)
	root := must(h.Root(testContext, &RootOptions{Agent: &AgentChange{Model: SetTo(durable.ModelRef{Provider: "faux", ModelId: "faux-1"})}}))
	other := ai.CreateModels()
	other.SetProvider(setup.Faux.Provider())
	other.SetProvider(ai.NewFauxProvider(ai.FauxConfig{ProviderID: "alternate", Model: "next"}).Provider())
	setup.Faux.SetResponses([]ai.FauxResponseStep{ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxText("first")}}, ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxText("second")}}})
	h.Resume()
	check := func(api RunEndApi, alternate bool) {
		t.Helper()
		m := api.Models()
		if m == nil || m.GetModel("faux", "faux-1") == nil || (m.GetModel("alternate", "next") != nil) != alternate || api.Now() != float64(clock.Load()) {
			t.Fatalf("stale run-end models or time, alternate=%t now=%v", alternate, api.Now())
		}
	}
	observe(root, "one", func(_ context.Context, _ RunEnd, api RunEndApi) {
		check(api, false)
		current.Store(other)
		clock.Add(1500)
		check(api, true)
	})
	clock.Add(6500)
	observe(root, "two", func(_ context.Context, _ RunEnd, api RunEndApi) { check(api, true) })
}
