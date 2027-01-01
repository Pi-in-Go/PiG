// SPDX-License-Identifier: MIT

package sessions

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Each generation follows a known fence trace. Vary the payload and interleave a second session; a rejected update must change neither projection.
func TestReportReplayAcrossWorkers(t *testing.T) {
	ctx := t.Context()
	rig := newTestServerRig(t)
	pending, err := refQuery(rig.agentStore, "agents", "pending")
	if err != nil {
		t.Fatal(err)
	}
	type projection struct {
		worker                          string
		seq, busy, last, answered, wake int64
		active                          bool
	}
	var rows [2]projection
	sessions := [2]SessionID{"s1", "s2"}
	agents := [2]AgentThingID{"a1", "a2"}
	for i, session := range sessions {
		if _, err := rig.agentStore.Call("insert", delta.JsonObjectOf("agentThing", agents[i], "session", string(session), "model", nil, "location", delta.JsonObjectOf("kind", "nowhere")), ctx); err != nil {
			t.Fatal(err)
		}
	}
	for seed := range uint64(8) {
		rng := rand.New(rand.NewPCG(seed, 91))
		for _, i := range rng.Perm(len(rows)) {
			row := &rows[i]
			old, worker := row.worker, fmt.Sprintf("w%d-%d", i, seed)
			rig.setCurrentWorker(sessions[i], worker)
			send := func(writer, kind string, seq int64, want string, fields ...any) {
				t.Helper()
				report := delta.JsonObjectOf(fields...)
				report.Set("seq", seq)
				report.Set("kind", kind)
				answer, err := rig.agentStore.Call("report", delta.JsonObjectOf("session", string(sessions[i]), "incarnation", writer, "report", report), ctx)
				if err != nil {
					t.Fatalf("%s %s/%d: %v", writer, kind, seq, err)
				}
				out := answer.(*delta.JsonObject)
				if jsonStr(out, "kind") != want || want == "behind" && jsonInt64(out, "seq") != row.seq {
					t.Fatalf("%s %s/%d: got %v, want %s at %d", writer, kind, seq, out, want, row.seq)
				}
				var expected, got []string
				for j, state := range rows {
					actual := rig.agentRow(agents[j])
					if actual == nil || jsonStr(actual, "incarnation") != state.worker || jsonInt64(actual, "seq") != state.seq || jsonInt64(actual, "busy") != state.busy || jsonInt64(actual, "lastMessageAt") != state.last || jsonInt64(actual, "answeredAt") != state.answered || jsonInt64(actual, "wakeAt") != state.wake {
						t.Fatalf("%s %s/%d: %s row %v, want %+v", writer, kind, seq, agents[j], actual, state)
					}
					if state.busy > 0 || state.wake > 0 || state.active {
						expected = append(expected, string(sessions[j]))
					}
				}
				page, err := pending.Page(delta.NewJsonObject(0), int64(len(rows)+1), ctx, contracts.QueryPageOptions{})
				if err != nil {
					t.Fatal(err)
				}
				for _, item := range page.Items {
					got = append(got, jsonStr(item.(*delta.JsonObject), "session"))
				}
				if !slices.Equal(got, expected) {
					t.Fatalf("%s %s/%d: pending %v, want %v", writer, kind, seq, got, expected)
				}
			}
			whole := func(seq int64) {
				last, answered := rng.Int64N(100), rng.Int64N(100)
				*row = projection{worker: worker, seq: seq, last: max(row.last, last), answered: max(row.answered, answered), active: rng.IntN(2) != 0}
				send(worker, "whole", seq, "applied", "run", RunState{Kind: "idle"}.toJSON(), "conversations", []any{}, "busy", int64(0), "active", row.active, "lastMessageAt", last, "answeredAt", answered, "wakeAt", nil)
			}
			send(worker, "changes", 1, "sendWhole", "busy", int64(1))
			whole(1)
			if old != "" {
				send(old, "changes", 2, "stale", "lastMessageAt", int64(1000))
			}
			row.seq, row.wake = 2, rng.Int64N(100)+1
			send(worker, "changes", 2, "applied", "wakeAt", row.wake)
			send(worker, "changes", 2, "behind", "wakeAt", nil)
			send(worker, "changes", 1, "behind", "busy", int64(1))
			row.seq, row.active = 3, true
			send(worker, "changes", 3, "applied", "active", true)
			row.seq, row.wake = 4, 0
			send(worker, "changes", 4, "applied", "wakeAt", nil)
			send(worker, "changes", 6, "sendWhole", "active", false)
			whole(6)
			row.seq, row.busy = 7, rng.Int64N(3)
			send(worker, "changes", 7, "applied", "busy", row.busy)
		}
	}
}
