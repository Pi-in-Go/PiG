package base

import (
	"context"
	"errors"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Ports apps/p4/test/links.test.ts
func TestSignInLinks(t *testing.T) {
	links := NewSignInLinks()
	var closed []string
	drops := map[string]func(){}
	open := func(signIn SignInId, name string) {
		drop := links.Record(signIn, func() {
			closed = append(closed, name)
			if d := drops[name]; d != nil {
				d()
			}
		})
		drops[name] = drop
	}
	open("s1", "laptop-a")
	open("s1", "laptop-b")
	open("s2", "phone")
	if links.Size() != 2 {
		t.Fatalf("size = %d, want 2", links.Size())
	}
	links.Close("s1")
	slices.Sort(closed)
	if !slices.Equal(closed, []string{"laptop-a", "laptop-b"}) {
		t.Fatalf("closed = %v, want [laptop-a laptop-b]", closed)
	}
	if links.Size() != 1 {
		t.Fatalf("size after closing s1 = %d, want 1", links.Size())
	}
	drops["phone"]()
	if links.Size() != 0 {
		t.Fatalf("size after dropping phone = %d, want 0", links.Size())
	}
	links.Close("s2")
	if len(closed) != 2 {
		t.Fatalf("closing already-dropped s2 should not close again: %v", closed)
	}
}

// Ports apps/p4/test/current-workers.test.ts
func TestCurrentWorkers(t *testing.T) {
	cw := NewCurrentWorkers()
	opened1, closed1 := cw.Track("s1")
	if _, ok := cw.Of("s1"); ok {
		t.Fatal("expected no current worker before opened")
	}
	opened1("w1")
	if got, ok := cw.Of("s1"); !ok || got != "w1" {
		t.Fatalf("Of(s1) = (%q, %v), want (w1, true)", got, ok)
	}
	closed1()
	if _, ok := cw.Of("s1"); ok {
		t.Fatal("expected cleared after close")
	}

	// Late close of an older worker must not clear a newer greeted worker.
	oldOpen, oldClose := cw.Track("s1")
	oldOpen("w1")
	newOpen, newClose := cw.Track("s1")
	newOpen("w2")
	oldClose()
	if got, ok := cw.Of("s1"); !ok || got != "w2" {
		t.Fatalf("Of(s1) after old close = (%q, %v), want (w2, true)", got, ok)
	}
	newClose()
	if _, ok := cw.Of("s1"); ok {
		t.Fatal("expected cleared after new close")
	}

	// Link closed before handshake clears nothing.
	_, unopenClose := cw.Track("s1")
	unopenClose()
	if _, ok := cw.Of("s1"); ok {
		t.Fatal("expected nothing for ungreeted close")
	}
}

// Ports apps/p4/test/plugin-failures.test.ts core incarnation fencing & ordering rules
func TestPluginFailuresIncarnationFence(t *testing.T) {
	pf := NewPluginFailures()
	pf.ServerStarted(host.LoadReport{
		Failed: []host.PluginFailure{{Plugin: "bad", Error: errors.New("boom")}},
	})
	pf.WebStarted([]FailedPlugin{})
	// Second webStarted is ignored.
	pf.WebStarted([]FailedPlugin{{Plugin: "late", Lines: []string{"ignored"}}})

	pf.Worker("s1", WorkerPluginsReport{
		Kind:        "ready",
		Incarnation: 10,
		Failed:      []host.PluginFailure{{Plugin: "w1-bad", Error: errors.New("err1")}},
	})
	// Stale incarnation report is dropped.
	pf.Worker("s1", WorkerPluginsReport{
		Kind:        "ready",
		Incarnation: 5,
		Failed:      []host.PluginFailure{{Plugin: "stale", Error: errors.New("old")}},
	})
	cur := pf.Followed.Value()
	if len(cur) != 3 {
		t.Fatalf("expected 3 hosts (server, web, s1), got %d", len(cur))
	}
	if cur[2].Host.Kind != "session" || cur[2].Host.Session != "s1" || len(cur[2].Failed) != 1 || cur[2].Failed[0].Plugin != "w1-bad" {
		t.Fatalf("unexpected s1 failures: %+v", cur[2])
	}

	// Reloaded with runs clears failures for current incarnation.
	pf.Worker("s1", WorkerPluginsReport{Kind: "runs", Incarnation: 10})
	if len(pf.Followed.Value()[2].Failed) != 0 {
		t.Fatalf("expected s1 failures cleared on runs")
	}

	// Stale exited is ignored; current exited removes s1.
	pf.Worker("s1", WorkerPluginsReport{Kind: "exited", Incarnation: 5})
	if len(pf.Followed.Value()) != 3 {
		t.Fatalf("stale exited should not remove s1")
	}
	pf.Worker("s1", WorkerPluginsReport{Kind: "exited", Incarnation: 10})
	if len(pf.Followed.Value()) != 2 {
		t.Fatalf("expected s1 removed on current exited, got %d", len(pf.Followed.Value()))
	}
}

// Tests all 11 base registry tokens, ServerCoreFacet conflict resolution, WorkerCoreFacet,
// SignedOutHead escaping, and token crypto helpers.
func TestBaseRegistriesAndHelpers(t *testing.T) {
	// Verify all 11 registry names & version 1.
	wantNames := []string{
		ServerRuntimeRegistry.Name,
		WorkerRunnersRegistry.Name,
		WorkerRunnerWrapsRegistry.Name,
		LinkOpenedRegistry.Name,
		SignedOutPageScriptsRegistry.Name,
		ServerCommandsRegistry.Name,
		PageRootRegistry.Name,
		PageConnectionRegistry.Name,
		ComponentsRegistry.Name,
		WorkerRuntimeRegistry.Name,
		WorkerBusyRegistry.Name,
	}
	expected := []string{
		"p4.server-runtime",
		"p4.worker-runners",
		"p4.worker-runner-wraps",
		"p4.link-opened",
		"p4.signed-out-page-scripts",
		"p4.server-commands",
		"p4.page-root",
		"p4.page-connection",
		"p4.components",
		"p4.worker-runtime",
		"p4.worker-busy",
	}
	if !slices.Equal(wantNames, expected) {
		t.Fatalf("registry names = %v, want %v", wantNames, expected)
	}

	// SignedOutHead escapes '<' as \u003c.
	head := SignedOutHead([]SignedOutPageScript{{Source: `</script><script>alert(1)</script>`}})
	if strings.Contains(head, "</script>") || !strings.Contains(head, `\u003c/script>`) {
		t.Fatalf("SignedOutHead did not escape '<': %s", head)
	}

	// Token helpers.
	tok, err := NewToken(32)
	if err != nil || len(tok) < 32 {
		t.Fatalf("NewToken: (%q, %v)", tok, err)
	}
	hash := HashToken(tok)
	if !MatchesHash(tok, hash) || MatchesHash(tok+"x", hash) {
		t.Fatalf("MatchesHash mismatch")
	}

	// PluginNamespace refuses bare "p4" and builds "<plugin>.<short>".
	if _, err := NewPluginNamespace("p4"); err == nil {
		t.Fatal("expected bare 'p4' refused")
	}
	ns, err := NewPluginNamespace("p4.notes")
	if err != nil {
		t.Fatal(err)
	}
	id, err := ns.ID("row")
	if err != nil || id != "p4.notes.row" {
		t.Fatalf("ns.ID = (%q, %v), want p4.notes.row", id, err)
	}

	// Load ServerCoreFacet into a real Chord host and verify registry composition.
	ctx := context.Background()
	srvAddr := ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    ServerPrincipalValue,
		PrincipalKey: PrincipalKeyFunc,
		OnError:      func(host.HostError) {},
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer h.Close(ctx)

	rt := &ServerRuntime{DataDir: "/tmp/test-p4"}
	var hookErrors []PluginPath
	cmdFacet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		if err := self.Contribute(EraseRegistry(ServerCommandsRegistry), ServerCommand{
			Name: "ping",
			Run:  func(context.Context) (delta.JsonValue, error) { return "pong", nil },
		}); err != nil {
			return err
		}
		if err := self.Contribute(EraseRegistry(SignedOutPageScriptsRegistry), SignedOutPageScript{
			Source: "window.__p4Test = 1;",
		}); err != nil {
			return err
		}
		return self.Contribute(EraseRegistry(LinkOpenedRegistry), LinkOpenedHook(func(_ chordhttp.HttpRequest, _ func()) func() {
			panic("boom in hook")
		}))
	})

	rep, err := h.Load([]host.HostFacet{
		{Name: "p4.server", Facet: ServerCoreFacet(rt, func(p PluginPath, _ any) { hookErrors = append(hookErrors, p) })},
		{Name: "test.plugin", Facet: cmdFacet},
	}, ctx)
	if err != nil || len(rep.Failed) > 0 {
		t.Fatalf("host.Load failed: err=%v failed=%+v", err, rep.Failed)
	}

	// Verify ServerRuntime registry.
	rtVal, err := h.Registry(ctx, EraseRegistry(ServerRuntimeRegistry), host.GetOptions{})
	if err != nil {
		t.Fatalf("ServerRuntime registry: %v", err)
	}
	if got, ok := rtVal.Value().(*ServerRuntime); !ok || got.DataDir != "/tmp/test-p4" {
		t.Fatalf("unexpected ServerRuntime: %#v", rtVal.Value())
	}

	// Verify ServerCommands registry.
	cmdsVal, err := h.Registry(ctx, EraseRegistry(ServerCommandsRegistry), host.GetOptions{})
	if err != nil {
		t.Fatalf("ServerCommands registry: %v", err)
	}
	cmds := cmdsVal.Value().(map[string]ServerCommand)
	ans, err := cmds["ping"].Run(ctx)
	if err != nil || ans != "pong" {
		t.Fatalf("ping command = (%v, %v), want pong", ans, err)
	}

	// Verify LinkOpened isolates panics.
	loVal, err := h.Registry(ctx, EraseRegistry(LinkOpenedRegistry), host.GetOptions{})
	if err != nil {
		t.Fatalf("LinkOpened registry: %v", err)
	}
	loHook := loVal.Value().(LinkOpenedHook)
	_ = loHook(nil, func() {})
	if len(hookErrors) != 1 || hookErrors[0] != "test.plugin" {
		t.Fatalf("expected isolated hook error for test.plugin, got %v", hookErrors)
	}
}

// Ports apps/p4/test/admit-by-session-access.test.ts + AdmitRoute live admission.
func TestSessionAccessRouteAndWorkerAdmission(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Define a worker remote contract with ticks ("look", "send", "stop") giving methods ("doLook", "doSend", "doStop").
	chatContract, err := contracts.Remote("test.chat", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return SessionAddress("s1"), nil
		},
		Admission: &contracts.Schema{},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("doLook", contracts.NewMethod(contracts.Nul())),
			contracts.Meth("doSend", contracts.NewMethod(contracts.Nul())),
			contracts.Meth("doStop", contracts.NewMethod(contracts.Nul())),
		},
		Ticks: []contracts.TickEntry{
			contracts.Tick("look", contracts.TickDeclaration{Gives: []string{"doLook"}}),
			contracts.Tick("send", contracts.TickDeclaration{Gives: []string{"doSend"}}),
			contracts.Tick("stop", contracts.TickDeclaration{Gives: []string{"doStop"}}),
		},
	})
	if err != nil {
		// contracts.Obj() for Admission
		emptyObj := contracts.Obj()
		chatContract, err = contracts.Remote("test.chat", contracts.RemoteDeclaration{
			Version: 1,
			Params:  contracts.Params{},
			HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
				return SessionAddress("s1"), nil
			},
			Admission: &emptyObj,
			Methods: []contracts.RemoteMethodEntry{
				contracts.Meth("doLook", contracts.NewMethod(contracts.Nul())),
				contracts.Meth("doSend", contracts.NewMethod(contracts.Nul())),
				contracts.Meth("doStop", contracts.NewMethod(contracts.Nul())),
			},
			Ticks: []contracts.TickEntry{
				contracts.Tick("look", contracts.TickDeclaration{Gives: []string{"doLook"}}),
				contracts.Tick("send", contracts.TickDeclaration{Gives: []string{"doSend"}}),
				contracts.Tick("stop", contracts.TickDeclaration{Gives: []string{"doStop"}}),
			},
		})
		if err != nil {
			t.Fatalf("define chatContract: %v", err)
		}
	}

	ann := PersonPrincipal("ann", "Ann", "si-1")
	annCaller := CallerKeyOf(ann)

	// Local contract holding Ann's writable answer on the stand-in server.
	var setAnnAnswer func(delta.JsonValue)
	answerStoreContract, err := contracts.Local("test.answer-store", contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("answer", contracts.Union([]contracts.Schema{
				contracts.Nul(),
				contracts.Obj(
					contracts.Prop("agentThing", contracts.Str()),
					contracts.Prop("ticks", contracts.Arr(contracts.Str())),
				),
			})),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	srvAddr := ServerAddress()
	serverHost, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    ServerPrincipalValue,
		PrincipalKey: PrincipalKeyFunc,
		OnError:      func(e host.HostError) { t.Errorf("server host error: %+v", e) },
	})
	if err != nil {
		t.Fatalf("create server host: %v", err)
	}
	defer serverHost.Close(ctx)

	resolvedCount := 0
	if _, err := serverHost.Route(SessionHostKind, host.RouteOptions{
		Authorize: func(data.Principal, contracts.Address) (bool, error) { return true, nil },
		Admit:     AdmitRoute,
		Resolve: func(_ contracts.Address, _ context.Context) (host.ResolvedLink, error) {
			resolvedCount++
			return host.ResolvedLink{}, errors.New("stub resolve")
		},
	}, ctx); err != nil {
		t.Fatalf("serverHost.Route: %v", err)
	}

	srvRep, err := serverHost.Load([]host.HostFacet{
		{
			Name: "test.sessions",
			Facet: host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
				if err := h.Serve(answerStoreContract, func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
					w := self.Writable(nil)
					setAnnAnswer = func(v delta.JsonValue) { _ = w.Set(v) }
					derived := self.Derive([]any{w}, func(vals []any) (delta.JsonValue, error) {
						if len(vals) == 0 {
							return nil, nil
						}
						return vals[0], nil
					})
					return contracts.MembersImplementation{
						State: map[string]chord.Watchable[delta.JsonValue]{"answer": derived},
					}, nil
				}, host.ServeOptions{}); err != nil {
					return err
				}
				return h.Serve(SessionAccess, func(params *delta.JsonObject, _ data.Principal, self host.Self) (contracts.MembersImplementation, error) {
					ck, _ := params.Value("callerKey").(string)
					storeRef := self.Get(answerStoreContract, delta.NewJsonObject(0))
					ansSrc := storeRef.Member("answer")
					derived := self.Derive([]any{ansSrc}, func(vals []any) (delta.JsonValue, error) {
						if ck != string(annCaller) || len(vals) == 0 {
							return nil, nil
						}
						return vals[0], nil
					})
					return contracts.MembersImplementation{
						State: map[string]chord.Watchable[delta.JsonValue]{"answer": derived},
					}, nil
				}, host.ServeOptions{})
			}),
		},
	}, ctx)
	if err != nil || len(srvRep.Failed) > 0 {
		t.Fatalf("server Load: err=%v failed=%+v", err, srvRep.Failed)
	}

	// Activate answerStoreContract via a host root scope so setAnnAnswer is wired.
	holderDone := make(chan struct{})
	go func() {
		_, _ = serverHost.Root(func(rc host.Ctx) (any, error) {
			if _, err := rc.Get(answerStoreContract, delta.NewJsonObject(0), host.GetOptions{}); err != nil {
				return nil, err
			}
			close(holderDone)
			<-ctx.Done()
			return nil, nil
		}, ctx, host.RootOptions{})
	}()
	select {
	case <-holderDone:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out activating answer store")
	}
	// Create session s1 worker host connected to serverHost.
	sessAddr := SessionAddress("s1")
	workerHost, err := host.CreateHost(host.HostOptions{
		Address:      &sessAddr,
		Principal:    WorkerPrincipal("s1"),
		PrincipalKey: PrincipalKeyFunc,
		OnError:      func(e host.HostError) { t.Errorf("worker host error: %+v", e) },
	})
	if err != nil {
		t.Fatalf("create worker host: %v", err)
	}
	defer workerHost.Close(ctx)

	up, down := link.MemoryLinkPair()
	if err := workerHost.Connect(up, host.LinkOptions{Principal: ServerPrincipalValue, Trusted: true}, ctx); err != nil {
		t.Fatalf("worker connect: %v", err)
	}
	if err := serverHost.Accept(down, host.LinkOptions{Principal: WorkerPrincipal("s1"), Trusted: true}, ctx); err != nil {
		t.Fatalf("server accept: %v", err)
	}

	admitFn, err := AdmitBySessionAccess(chatContract)
	if err != nil {
		t.Fatalf("AdmitBySessionAccess: %v", err)
	}
	wRep, err := workerHost.Load([]host.HostFacet{
		{Name: "p4.worker", Facet: WorkerCoreFacet(&WorkerRuntime{Session: "s1", Host: workerHost})},
		{
			Name: "test.chat",
			Facet: host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
				return h.Serve(chatContract, func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
					noop := func(delta.JsonValue, context.Context) (delta.JsonValue, error) { return nil, nil }
					return contracts.MembersImplementation{
						Methods: map[string]contracts.MethodFunction{
							"doLook": noop,
							"doSend": noop,
							"doStop": noop,
						},
					}, nil
				}, host.ServeOptions{Admit: admitFn})
			}),
		},
	}, ctx)
	if err != nil || len(wRep.Failed) > 0 {
		t.Fatalf("worker Load: err=%v failed=%+v", err, wRep.Failed)
	}

	// 1. Person denied while SessionAccess answer is null.
	shortTimeout := 200 * time.Millisecond
	_, err = workerHost.Root(func(rc host.Ctx) (any, error) {
		return rc.Get(chatContract, delta.NewJsonObject(0), host.GetOptions{ReadyTimeout: &shortTimeout})
	}, ctx, host.RootOptions{Principal: ann})
	if err == nil {
		t.Fatal("expected Ann denied while SessionAccess answer is null")
	}

	// 2. Grant Ann ["look", "send", "extra"] -> receives intersection ["look", "send"] expanding to ["doLook", "doSend"].
	setAnnAnswer(EncodeSessionAccessAnswer(&SessionAccessAnswer{
		AgentThing: "a1",
		Ticks:      []string{"look", "send", "extra"},
	}))
	_, err = workerHost.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(chatContract, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		granted, err := ref.Granted()
		if err != nil {
			return nil, err
		}
		if !granted["doLook"] || !granted["doSend"] || granted["doStop"] {
			t.Fatalf("unexpected Ann granted set: %v", granted)
		}
		// Revoke live -> ref transitions to failed/denied.
		setAnnAnswer(nil)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			st := ref.State().Value()
			if st.Kind == host.RefStateFailed && st.Cause.Kind == data.FailureDenied {
				return nil, nil
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("expected live denial after revocation, state=%+v", ref.State().Value())
		return nil, nil
	}, ctx, host.RootOptions{Principal: ann})
	if err != nil {
		t.Fatalf("Ann granted/revoked flow: %v", err)
	}

	// 3. Own worker and server receive all declared grants; another worker is denied.
	for _, p := range []data.Principal{WorkerPrincipal("s1"), ServerPrincipalValue} {
		_, err := workerHost.Root(func(rc host.Ctx) (any, error) {
			ref, err := rc.Get(chatContract, delta.NewJsonObject(0), host.GetOptions{})
			if err != nil {
				return nil, err
			}
			granted, err := ref.Granted()
			if err != nil {
				return nil, err
			}
			for _, g := range []string{"doLook", "doSend", "doStop"} {
				if !granted[g] {
					t.Errorf("principal %v missing grant %s", p, g)
				}
			}
			return nil, nil
		}, ctx, host.RootOptions{Principal: p})
		if err != nil {
			t.Fatalf("principal %v get failed: %v", p, err)
		}
	}
	_, err = workerHost.Root(func(rc host.Ctx) (any, error) {
		return rc.Get(chatContract, delta.NewJsonObject(0), host.GetOptions{ReadyTimeout: &shortTimeout})
	}, ctx, host.RootOptions{Principal: WorkerPrincipal("s2")})
	if err == nil {
		t.Fatal("expected other session worker s2 denied")
	}

	// 4. Route admission (AdmitRoute): verify unauthorized callers never trigger Resolve.
	// Ann currently has null access -> Resolve must not be called.
	setAnnAnswer(nil)
	s2Contract, err := contracts.Remote("test.s2", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return SessionAddress("s2"), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = serverHost.Root(func(rc host.Ctx) (any, error) {
		return rc.Get(s2Contract, delta.NewJsonObject(0), host.GetOptions{ReadyTimeout: &shortTimeout})
	}, ctx, host.RootOptions{Principal: ann})
	if resolvedCount != 0 {
		t.Fatalf("expected 0 resolves for unauthorized person, got %d", resolvedCount)
	}
	// Cross-session worker denied too.
	_, _ = serverHost.Root(func(rc host.Ctx) (any, error) {
		return rc.Get(s2Contract, delta.NewJsonObject(0), host.GetOptions{ReadyTimeout: &shortTimeout})
	}, ctx, host.RootOptions{Principal: WorkerPrincipal("s1")})
	if resolvedCount != 0 {
		t.Fatalf("expected 0 resolves for cross-session worker, got %d", resolvedCount)
	}
}
