package sessions

import (
	"context"
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// startPassConcurrency is the maximum number of session workers started simultaneously
// by the start pass (upstream AT_ONCE = 4, start-pass.ts:48).
const startPassConcurrency = 4

// SweepGone deletes worker directories kept by `runner` for sessions that have no
// row in `AgentStore`, reporting each deletion and each failure via `onReport`.
// One failure never blocks the remaining sessions; aborts promptly on ctx.Done().
//
// Upstream: apps/p4/plugins/sessions/sweep.ts:16-44.
func SweepGone(
	ctx context.Context,
	runner base.WorkerRunner,
	storeRef *host.Reference,
	onReport func(what string, detail any),
) {
	if runner == nil || storeRef == nil {
		return
	}
	report := func(what string, detail any) {
		if ctx.Err() == nil && onReport != nil {
			onReport(what, detail)
		}
	}
	stored, err := runner.Stored(ctx)
	if err != nil {
		report("sessions: the sweep of sessions gone could not list the workers' data", err)
		return
	}
	q, err := refQuery(storeRef, "agents", "ofSession")
	if err != nil {
		report("sessions: the sweep of sessions gone could not query agent store", err)
		return
	}
	for _, session := range stored {
		if ctx.Err() != nil {
			return
		}
		page, err := q.Page(delta.JsonObjectOf("session", string(session)), 1, ctx, contracts.QueryPageOptions{})
		if err != nil {
			report(fmt.Sprintf("sessions: the workers' data of session %s, gone, is still there", session), err)
			continue
		}
		if len(page.Items) > 0 {
			continue
		}
		if err := runner.Remove(session, ctx); err != nil {
			report(fmt.Sprintf("sessions: the workers' data of session %s, gone, is still there", session), err)
			continue
		}
		report("sessions: deleted the workers' data of a session gone", session)
	}
}

// StartSessionFunc starts a single session worker (in production: holds SessionStart on host until ready, then releases).
type StartSessionFunc func(ctx context.Context, session SessionID) error

// RunStartPass executes one start pass:
//  1. Runs SweepGone(ctx, runner, storeRef, onReport)
//  2. Walks AgentStore.agents.pending page by page (500 per page)
//  3. Filters out archived or removed sessions via World
//  4. Starts live pending sessions at concurrency <= 4 (startPassConcurrency)
//
// Upstream: apps/p4/plugins/sessions/start-pass.ts:52-119.
func RunStartPass(
	ctx context.Context,
	runner base.WorkerRunner,
	storeRef *host.Reference,
	world *things.World,
	startSession StartSessionFunc,
	onReport func(what string, detail any),
) error {
	if runner == nil || storeRef == nil {
		return nil
	}
	SweepGone(ctx, runner, storeRef, onReport)
	if ctx.Err() != nil {
		return ctx.Err()
	}

	q, err := refQuery(storeRef, "agents", "pending")
	if err != nil {
		return err
	}
	var after *string
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		page, err := q.Page(delta.NewJsonObject(0), 500, ctx, contracts.QueryPageOptions{After: after})
		if err != nil {
			return err
		}
		var live []SessionID
		for _, item := range page.Items {
			obj, ok := item.(*delta.JsonObject)
			if !ok || obj == nil {
				continue
			}
			sess := SessionID(jsonStr(obj, "session"))
			if world != nil {
				info, err := world.WorkspaceInfo(things.ServerCaller(), string(sess))
				if err != nil || info == nil || !info.Present {
					continue
				}
			}
			live = append(live, sess)
		}
		if len(live) > 0 && startSession != nil {
			startLiveBatch(ctx, live, startSession, onReport)
		}
		if page.Next == nil || *page.Next == "" {
			break
		}
		after = page.Next
	}
	return nil
}

func startLiveBatch(
	ctx context.Context,
	sessions []SessionID,
	startSession StartSessionFunc,
	onReport func(what string, detail any),
) {
	workers := startPassConcurrency
	if len(sessions) < workers {
		workers = len(sessions)
	}
	ch := make(chan SessionID, len(sessions))
	for _, s := range sessions {
		ch <- s
	}
	close(ch)

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for sess := range ch {
				if ctx.Err() != nil {
					return
				}
				if err := startSession(ctx, sess); err != nil {
					if ctx.Err() == nil && onReport != nil {
						onReport(fmt.Sprintf("sessions: %s: could not start its worker", sess), err)
					}
				}
			}
		}()
	}
	wg.Wait()
}
