package host

import (
	"context"
	"errors"
	"testing"

	"github.com/Pi-in-Go/PiG/chord"
	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/internal/nexttest"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// Ports the host-layer ERNDL-1797 cases of packages/chord/test/state/watchable.test.ts.

func TestWatchReentrancyDirectDeriveWatchFromAnotherDeriveCompute(t *testing.T) {
	t.Parallel()
	leafType := exLocal("app.leaf", contracts.Params{}, contracts.Mem("value", contracts.Int()), contracts.Mem("fail", contracts.NewMethod()))
	var watchErr error
	host, _ := loaded(t, func(h FacetHost, _ FacetSelf) error {
		return h.Serve(leafType, func(_ *delta.JsonObject, self Self) (contracts.MembersImplementation, error) {
			bad := self.Writable(false)
			value := self.Derive([]any{bad}, func(values []any) (delta.JsonValue, error) {
				if values[0].(bool) {
					return nil, errors.New("member failed")
				}
				return float64(7), nil
			})
			trigger := self.Writable(false)
			action := self.Derive([]any{trigger}, func(values []any) (delta.JsonValue, error) {
				if values[0].(bool) {
					_, watchErr = value.Watch(background)
				}
				return float64(1), nil
			})
			return exImpl(map[string]chord.Watchable[delta.JsonValue]{"value": value}, map[string]contracts.MethodFunction{
				"fail": func(delta.JsonValue, context.Context) (delta.JsonValue, error) {
					if err := bad.Set(true); err != nil {
						return nil, err
					}
					if err := trigger.Set(true); err != nil {
						return nil, err
					}
					_ = action.Value()
					return nil, nil
				},
			}), nil
		}, ServeOptions{})
	}, loadedOptions{})
	defer func() { must(t, host.Close(background)) }()

	leaf := mustGet(t, host, leafType, jsonObject())
	w, err := leaf.Member("value").Watch(background)
	must(t, err)
	_, err = w.Stop()
	must(t, err)
	exCall(t, leaf, "fail", nil)
	if ce, ok := data.IsChordErrorCode(watchErr, data.CodeInvalid); !ok || ce.Reason != data.ReasonReentrant {
		t.Fatalf("direct watch inside derive compute = %v, want invalid/reentrant", watchErr)
	}
}

func TestWatchSourceEndHostSourcesERNDL1797(t *testing.T) {
	t.Parallel()
	newLoopBatch := func() (*Loop, *chord.DeliveryScheduler, *state.Batch) {
		loop, scheduler := NewLoop(), chord.NewDeliveryScheduler()
		batch := state.NewBatch(func(state.BatchError) {}, nil).UseScheduler(scheduler).UseMicrotasks(loop.Queue).UseSection(loop.Run, loop.InSection)
		return loop, scheduler, batch
	}
	ended := data.NewChordError(data.ChordErrorInit{Code: data.CodeReleased, Message: "test ended"}, nil)

	t.Run("replica ends while watch waits and rejects later watch", func(t *testing.T) {
		loop, _, batch := newLoopBatch()
		source := newReplica(batch, memberSnapshot{kind: "failed", err: errors.New("bad")})
		subscribed := make(chan struct{})
		waitCtx := chordctx.WithValue(background, state.FirstFailure, func() { close(subscribed) })
		done := make(chan error, 1)
		go func() { _, err := source.Watch(waitCtx); done <- err }()
		<-subscribed
		loop.Run(func() { source.end(ended) })
		if err := <-done; !errors.Is(err, ended) || source.Followers() != 0 || source.Watched() {
			t.Fatalf("waiting Watch err=%v followers=%d watched=%v", err, source.Followers(), source.Watched())
		}
		if _, err := source.Watch(background); !errors.Is(err, ended) || source.Followers() != 0 || source.Watched() {
			t.Fatalf("later Watch err=%v followers=%d watched=%v", err, source.Followers(), source.Watched())
		}
	})

	t.Run("replica value then failure before resume opens at last good value", func(t *testing.T) {
		loop, scheduler, batch := newLoopBatch()
		source := newReplica(batch, memberSnapshot{kind: "failed", err: errors.New("bad")})
		subscribed := make(chan struct{})
		waitCtx := chordctx.WithValue(background, state.FirstFailure, func() { close(subscribed) })
		type result struct {
			watch chord.WatchHandle[delta.JsonValue]
			err   error
		}
		done := make(chan result, 1)
		go func() { w, err := source.Watch(waitCtx); done <- result{w, err} }()
		<-subscribed
		loop.Run(func() {
			must(t, batch.Commit(func() error { source.adopt(float64(3), []delta.Op{{"r", float64(3)}}, false); return nil }, background))
			must(t, batch.Commit(func() error { source.fail(errors.New("bad2")); return nil }, background))
		})
		res := <-done
		if res.err != nil || res.watch.Value() != float64(3) {
			t.Fatalf("Watch = (%v, %v), want value 3", res.watch, res.err)
		}
		calls := nexttest.ChangesOf(res.watch)
		scheduler.Wait()
		if got := calls.Items(); len(got) != 1 || got[0].Kind != chord.WatchCallFailed || got[0].Error.Error() != "bad2" {
			t.Fatalf("calls = %+v, want one failed(bad2)", got)
		}
		if _, err := res.watch.Stop(); err != nil || source.Followers() != 0 || source.Watched() {
			t.Fatalf("after Stop: err=%v followers=%d watched=%v", err, source.Followers(), source.Watched())
		}
	})

	t.Run("running rejects watch once ended; follow detached before attach rejects not_ready", func(t *testing.T) {
		loop, _, batch := newLoopBatch()
		r := newRunning(batch, "jobs")
		loop.Run(func() { r.end() })
		_, err := r.Watch(background)
		if _, ok := data.IsChordErrorCode(err, data.CodeReleased); !ok || r.Followers() != 0 {
			t.Fatalf("running Watch err=%v followers=%d, want released, 0", err, r.Followers())
		}
		f := newFollowSource(
			func(FollowObserver[any], context.Context) (*FollowAttachment[delta.JsonValue], error) {
				return nil, nil
			},
			followOwner{label: "test", ctx: background, ended: func(chord.WatchEnd) {}}, batch, loop,
		)
		if _, err := f.Watch(background); !state.NotReady(err) {
			t.Fatalf("early follow Watch err=%v, want not_ready", err)
		}
		loop.Run(func() { f.detach() })
		if _, err := f.Watch(background); !state.NotReady(err) || f.Followers() != 0 {
			t.Fatalf("detached follow Watch err=%v followers=%d, want not_ready, 0", err, f.Followers())
		}
	})
}
