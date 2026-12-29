package roamapi_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/chord"
	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

func TestAdmitBySessionAccess(t *testing.T) {
	ctx := context.Background()
	testNames := roamapi.MustPlugin("test")

	admSchema := contracts.Obj()
	chatContract, err := testNames.Remote("chat", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return roamapi.SessionAddress("s1"), nil
		},
		Admission: &admSchema,
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("doLook", contracts.NewMethod(contracts.Nul(), contracts.Nul())),
			contracts.Meth("doSend", contracts.NewMethod(contracts.Nul(), contracts.Nul())),
			contracts.Meth("doStop", contracts.NewMethod(contracts.Nul(), contracts.Nul())),
		},
		Ticks: []contracts.TickEntry{
			contracts.Tick("read", contracts.TickDeclaration{Gives: []string{"doLook"}}),
			contracts.Tick("send", contracts.TickDeclaration{Gives: []string{"doSend", "read"}}),
			contracts.Tick("stop", contracts.TickDeclaration{Gives: []string{"doStop"}}),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	answersReg, err := testNames.Registry("answers", registries.DefineRegistryOptions{Version: 1})
	if err != nil {
		t.Fatal(err)
	}

	ann := roamapi.PersonPrincipal("ann", "Ann", "")
	annKey := string(roamapi.CallerKeyOf(ann))
	var answerWritable state.Writable[any]

	srvAddr := roamapi.ServerAddress()
	server, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		OnError:      func(he host.HostError) { t.Errorf("server error: %+v", he) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close(ctx) }()

	serverFacet := roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		if err := fh.Serve(answersReg, registries.RegistryProvider[any, any]{
			Compose: func(table registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
				if len(table) == 0 {
					return nil, nil
				}
				return table[0].Value, nil
			},
		}, host.ServeOptions{}); err != nil {
			return err
		}
		if err := roamapi.Contribute(fh, "test.answer", func(self host.StoreSelf) error {
			answerWritable = self.Writable(nil)
			self.Contribute(answersReg, answerWritable)
			return nil
		}); err != nil {
			return err
		}
		return fh.Serve(roamapi.SessionAccessContract, host.RemoteFactory(func(params *delta.JsonObject, _ data.Principal, self host.Self) (contracts.MembersImplementation, error) {
			caller, _ := params.Value("callerKey").(string)
			reg := self.Registry(answersReg)
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"answer": self.Derive([]any{reg}, func(vals []any) (delta.JsonValue, error) {
						if caller == annKey {
							return vals[0], nil
						}
						return nil, nil
					}),
				},
			}, nil
		}), host.ServeOptions{})
	})
	if srvRep, err := server.Load([]host.HostFacet{{Name: "test.agent", Facet: serverFacet}}, ctx); err != nil {
		t.Fatal(err)
	} else if len(srvRep.Failed) > 0 {
		t.Fatalf("server.Load failed: %+v", srvRep.Failed)
	}

	sessAddr := roamapi.SessionAddress("s1")
	worker, err := host.CreateHost(host.HostOptions{
		Address:      &sessAddr,
		Principal:    roamapi.WorkerPrincipal("s1"),
		PrincipalKey: base.PrincipalKeyFunc,
		OnError:      func(he host.HostError) { t.Errorf("worker error: %+v", he) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = worker.Close(ctx) }()

	up, down := link.MemoryLinkPair()
	if err := worker.Connect(up, host.LinkOptions{Principal: base.ServerPrincipalValue, Trusted: true}, ctx); err != nil {
		t.Fatal(err)
	}
	if err := server.Accept(down, host.LinkOptions{Principal: roamapi.WorkerPrincipal("s1"), Trusted: true}, ctx); err != nil {
		t.Fatal(err)
	}

	admit, err := roamapi.AdmitBySessionAccess(chatContract)
	if err != nil {
		t.Fatal(err)
	}
	rt := &roamapi.WorkerRuntime{Session: "s1"}
	workerCore := roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return fh.Serve(base.EraseRegistry(roamapi.WorkerRuntimeRegistry), registries.RegistryProvider[any, any]{
			Compose: func(_ registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
				return rt, nil
			},
		}, host.ServeOptions{})
	})
	chatFacet := roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return fh.Serve(chatContract, host.AdmittedFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
			noop := func(delta.JsonValue, context.Context) (delta.JsonValue, error) { return nil, nil }
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"doLook": noop,
					"doSend": noop,
					"doStop": noop,
				},
			}, nil
		}), host.ServeOptions{Admit: admit})
	})
	if wrkRep, err := worker.Load([]host.HostFacet{
		{Name: "pi.worker", Facet: workerCore},
		{Name: "test.chat", Facet: chatFacet},
	}, ctx); err != nil {
		t.Fatal(err)
	} else if len(wrkRep.Failed) > 0 {
		t.Fatalf("worker.Load failed: %+v", wrkRep.Failed)
	}

	shortTimeout := 100 * time.Millisecond
	// Denied while SessionAccess answer is null
	if _, err := worker.Root(func(c host.Ctx) (any, error) {
		return c.Get(chatContract, delta.JsonObjectOf(), host.GetOptions{ReadyTimeout: &shortTimeout})
	}, ctx, host.RootOptions{Principal: ann}); err == nil {
		t.Fatalf("expected Ann to be denied while answer is null")
	}

	// Grant read, send, configure -> receives doLook, doSend, read, send (live)
	answerWritable.Set(roamapi.EncodeSessionAccessAnswer(&roamapi.SessionAccessAnswer{
		AgentThing: "a1",
		Ticks:      []string{"read", "send", "configure"},
	}))

	_, err = worker.Root(func(c host.Ctx) (any, error) {
		chat, err := c.Get(chatContract, delta.JsonObjectOf(), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		granted, err := chat.Granted()
		if err != nil {
			return nil, err
		}
		for _, want := range []string{"doLook", "doSend", "read", "send"} {
			if !granted[want] {
				t.Fatalf("expected %q in granted %+v", want, granted)
			}
		}
		if granted["doStop"] || granted["stop"] || granted["configure"] {
			t.Fatalf("unexpected grant in %+v", granted)
		}
		answerWritable.Set(nil)
		soon, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		st, err := roamapi.Until(soon, chat.State(), func(s *host.RefState) bool {
			return s != nil && s.Kind == host.RefStateFailed && s.Cause.Kind == "denied"
		})
		if err != nil || st.Kind != host.RefStateFailed {
			t.Fatalf("expected live denial, got (%+v, %v)", st, err)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ann})
	if err != nil {
		t.Fatalf("Ann root failed: %v", err)
	}

	// Server and own worker get all declared ticks; another worker is denied
	for _, principal := range []data.Principal{roamapi.WorkerPrincipal("s1"), base.ServerPrincipalValue} {
		_, err := worker.Root(func(c host.Ctx) (any, error) {
			chat, err := c.Get(chatContract, delta.JsonObjectOf(), host.GetOptions{})
			if err != nil {
				return nil, err
			}
			granted, err := chat.Granted()
			if err != nil {
				return nil, err
			}
			for _, want := range []string{"doLook", "doSend", "doStop", "read", "send", "stop"} {
				if !granted[want] {
					t.Fatalf("expected %q for principal, got %+v", want, granted)
				}
			}
			return nil, nil
		}, ctx, host.RootOptions{Principal: principal})
		if err != nil {
			t.Fatalf("privileged principal failed: %v", err)
		}
	}

	if _, err := worker.Root(func(c host.Ctx) (any, error) {
		return c.Get(chatContract, delta.JsonObjectOf(), host.GetOptions{ReadyTimeout: &shortTimeout})
	}, ctx, host.RootOptions{Principal: roamapi.WorkerPrincipal("s2")}); err == nil {
		t.Fatalf("expected worker s2 to be denied")
	}
}

func TestChordScope(t *testing.T) {
	ctx := context.Background()
	testNames := roamapi.MustPlugin("test")
	probeContract, err := testNames.Local("probe", contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("who", contracts.NewMethod(contracts.Nul(), contracts.Str())),
			contracts.Mem("wait", contracts.NewMethod(contracts.Nul(), contracts.Str())),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := host.CreateHost(host.HostOptions{
		Principal: roamapi.WorkerPrincipal("s1"),
		OnError:   func(he host.HostError) { t.Errorf("host error: %+v", he) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close(ctx) }()

	facet := roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return fh.Serve(probeContract, host.LocalFactory(func(_ *delta.JsonObject, _ host.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"who": func(_ delta.JsonValue, callCtx context.Context) (delta.JsonValue, error) {
						b, _ := json.Marshal(map[string]any{"kind": "worker", "session": "s1"})
						return string(b), nil
					},
					"wait": func(_ delta.JsonValue, callCtx context.Context) (delta.JsonValue, error) {
						_, err := chordctx.Receive(callCtx, callCtx.Done())
						if err == nil {
							err = callCtx.Err()
						}
						return nil, err
					},
				},
			}, nil
		}), host.ServeOptions{})
	})
	if rep, err := h.Load([]host.HostFacet{{Name: "test", Facet: facet}}, ctx); err != nil {
		t.Fatal(err)
	} else if len(rep.Failed) > 0 {
		t.Fatalf("Load failed: %+v", rep.Failed)
	}

	scoped := roamapi.WithChordHost(h, ctx)
	var heldRef *host.Reference
	who, err := roamapi.Chord(scoped, func(c host.Ctx) (string, error) {
		ref, err := c.Get(probeContract, delta.JsonObjectOf(), host.GetOptions{})
		if err != nil {
			return "", err
		}
		heldRef = ref
		res, err := ref.Call("who", nil, c)
		if err != nil {
			return "", err
		}
		s, _ := res.(string)
		return s, nil
	})
	if err != nil || !json.Valid([]byte(who)) {
		t.Fatalf("Chord = (%q, %v)", who, err)
	}
	if heldRef.State().Value().Kind != host.RefStateEnded {
		t.Fatalf("expected heldRef ended after Chord returned, got %v", heldRef.State().Value().Kind)
	}

	// Abort during Chord call
	cancelCtx, cancel := context.WithCancel(scoped)
	time.AfterFunc(15*time.Millisecond, cancel)
	if _, err := roamapi.Chord(cancelCtx, func(c host.Ctx) (string, error) {
		ref, err := c.Get(probeContract, delta.JsonObjectOf(), host.GetOptions{})
		if err != nil {
			return "", err
		}
		_, err = ref.Call("wait", nil, c)
		return "", err
	}); err == nil {
		t.Fatalf("expected Chord to fail when canceled")
	}

	// Missing host
	if _, err := roamapi.Chord(ctx, func(host.Ctx) (string, error) { return "", nil }); err == nil {
		t.Fatalf("expected error for context without host")
	}

	// Hold: holds until cancel, child cancel does not release sibling
	parentCtx, parentCancel := context.WithCancel(scoped)
	defer parentCancel()
	oneCtx, oneCancel := context.WithCancel(parentCtx)
	twoCtx, twoCancel := context.WithCancel(parentCtx)
	first, err := roamapi.Hold(oneCtx, probeContract, delta.JsonObjectOf())
	if err != nil {
		t.Fatal(err)
	}
	second, err := roamapi.Hold(twoCtx, probeContract, delta.JsonObjectOf())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Call("who", nil, twoCtx); err != nil {
		t.Fatal(err)
	}
	oneCancel()
	deadline := time.Now().Add(time.Second)
	for first.State().Value().Kind != host.RefStateEnded && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if first.State().Value().Kind != host.RefStateEnded {
		t.Fatalf("first hold did not end on cancel")
	}
	if second.State().Value().Kind == host.RefStateEnded {
		t.Fatalf("sibling hold ended unexpectedly")
	}
	twoCancel()
	deadline = time.Now().Add(time.Second)
	for second.State().Value().Kind != host.RefStateEnded && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if second.State().Value().Kind != host.RefStateEnded {
		t.Fatalf("second hold did not end on cancel")
	}

	// Hold precondition errors
	noHostCtx, noHostCancel := context.WithCancel(ctx)
	defer noHostCancel()
	if _, err := roamapi.Hold(noHostCtx, probeContract, delta.JsonObjectOf()); err == nil {
		t.Fatalf("expected error without host")
	}
	if _, err := roamapi.Hold(scoped, probeContract, delta.JsonObjectOf()); err == nil {
		t.Fatalf("expected error without abort signal (Done == nil)")
	}
	alreadyCtx, alreadyCancel := context.WithCancel(scoped)
	alreadyCancel()
	if _, err := roamapi.Hold(alreadyCtx, probeContract, delta.JsonObjectOf()); err == nil {
		t.Fatalf("expected error for already aborted context")
	}
}
