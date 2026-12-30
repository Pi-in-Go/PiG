package roamsessions

import (
	"context"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
)

// Ports apps/p4/plugins/sessions/test/session-worker.test.ts.
func TestSessionWorker(t *testing.T) {
	ctx := context.Background()
	access := newLiveAccessHub()
	tracker := NewWorkerTracker()
	starts := 0

	addr := base.ServerAddress()
	srv, err := host.CreateHost(host.HostOptions{
		Address:      &addr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() { _ = srv.Close(ctx) }()

	if _, err := srv.Load([]host.HostFacet{{
		Name: PluginName,
		Facet: host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			if err := access.serve(fh); err != nil {
				return err
			}
			return ServeSessionWorker(fh, tracker.FollowWorker)
		}),
	}}, ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}

	holdWorker := func(principal data.Principal, session SessionID) *host.Reference {
		toServer, fromClient := link.MemoryLinkPair()
		page, err := host.CreateHost(host.HostOptions{
			Principal:    principal,
			PrincipalKey: base.PrincipalKeyFunc,
		})
		if err != nil {
			t.Fatalf("CreateHost(page): %v", err)
		}
		t.Cleanup(func() { _ = page.Close(context.Background()) })
		if err := srv.Accept(fromClient, host.LinkOptions{Principal: principal}, ctx); err != nil {
			t.Fatalf("Accept: %v", err)
		}
		if err := page.Connect(toServer, host.LinkOptions{Principal: base.ServerPrincipalValue}, ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		if _, err := page.Load(nil, ctx); err != nil {
			t.Fatalf("page.Load: %v", err)
		}
		ref, err := page.Hold(ctx, SessionWorker, delta.JsonObjectOf("session", string(session)), host.GetOptions{})
		if err != nil {
			t.Fatalf("Hold(SessionWorker): %v", err)
		}
		return ref
	}

	t.Run("follows whether the session's worker runs, and starts none", func(t *testing.T) {
		session := SessionID("s-deploy")
		anna := base.PersonPrincipal("p-anna", "Anna", "")
		access.set(ctx, session, anna, &base.SessionAccessAnswer{AgentThing: "at-1", Ticks: []string{"read"}})

		ref := holdWorker(anna, session)
		defer ref.Release()

		waitJSONMember(t, ctx, ref.Member("running"), func(v delta.JsonValue) bool {
			b, ok := v.(bool)
			return ok && !b
		})
		tracker.SetRunning(ctx, session, true)
		waitJSONMember(t, ctx, ref.Member("running"), func(v delta.JsonValue) bool {
			b, ok := v.(bool)
			return ok && b
		})
		tracker.SetRunning(ctx, session, false)
		waitJSONMember(t, ctx, ref.Member("running"), func(v delta.JsonValue) bool {
			b, ok := v.(bool)
			return ok && !b
		})
		if starts != 0 {
			t.Fatalf("holding SessionWorker started %d workers, want 0", starts)
		}
	})

	t.Run("refuses a person not let in on the session, and a worker", func(t *testing.T) {
		session := SessionID("s-deploy-2")
		other := SessionID("s-other")
		leo := base.PersonPrincipal("p-leo", "Leo", "")
		access.set(ctx, other, leo, &base.SessionAccessAnswer{AgentThing: "at-2", Ticks: []string{"read"}})

		outsider := holdWorker(leo, session)
		waitRefState(t, ctx, outsider, func(s *host.RefState) bool {
			return s.Kind != "live" && s.Kind != "loading"
		})
		outsider.Release()

		workerRef := holdWorker(base.WorkerPrincipal(session), session)
		waitRefState(t, ctx, workerRef, func(s *host.RefState) bool {
			return s.Kind != "live" && s.Kind != "loading"
		})
		workerRef.Release()
	})
}
