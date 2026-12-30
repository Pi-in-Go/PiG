package host

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord"
	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/internal/parking"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

func TestUUIDv7Exported(t *testing.T) {
	t.Parallel()
	a := UUIDv7()
	b := UUIDv7()
	if len(a) != 36 || len(b) != 36 {
		t.Fatalf("uuids = %q, %q", a, b)
	}
	if a >= b {
		t.Fatalf("expected %q < %q", a, b)
	}
}

func TestCreatorContextDropsSignalAndCutsCreatorValues(t *testing.T) {
	t.Parallel()
	key := chordctx.NewKey[string]("test.creator")
	parent, cancel := chordctx.WithCancel(chordctx.Background())
	parent = chordctx.WithValue(parent, key, "from-creator")
	cc := newCreatorContext(parent)
	cancel(context.Canceled)
	if cc.Err() != nil {
		t.Fatalf("creatorContext aborted with creator: %v", cc.Err())
	}
	if got, ok := chordctx.Value(cc, key); !ok || got != "from-creator" {
		t.Fatalf("before cut: got %q (%v), want from-creator", got, ok)
	}
	cc.cut()
	if got, ok := chordctx.Value(cc, key); ok {
		t.Fatalf("after cut: got %q, want absent", got)
	}
	if !strings.HasSuffix(cc.String(), ".Creator") {
		t.Fatalf("String() = %q", cc.String())
	}
}

func TestUsableRegistry(t *testing.T) {
	t.Parallel()
	ctx := chordctx.Background()
	reg, err := registries.DefineRegistry[any, any]("app.usable.items", registries.DefineRegistryOptions{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	addr := contracts.Address{Kind: "server", Params: delta.NewJsonObject(0)}
	h, err := CreateHost(HostOptions{
		Address:   &addr,
		Principal: delta.JsonObjectOf("kind", "server"),
		OnError:   func(HostError) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Before Load / publication: nil.
	if got := h.UsableRegistry(reg); got != nil {
		t.Fatalf("before load: got %v, want nil", got)
	}
	facet := DefineFacet(func(fh FacetHost, _ FacetSelf) error {
		return fh.Serve(reg, registries.RegistryProvider[any, any]{
			Compose: func(_ registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
				return 0, nil
			},
		}, ServeOptions{})
	})
	if _, err := h.Load([]HostFacet{{Name: "app", Facet: facet}}, ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}
	got := h.UsableRegistry(reg)
	if got == nil {
		t.Fatal("after load: got nil, want usable registry value")
	}
	if val, err := got.CurrentAny(); err != nil || val != 0 {
		t.Fatalf("value = %v, %v; want 0, nil", val, err)
	}
	if err := h.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if after := h.UsableRegistry(reg); after != nil {
		t.Fatalf("after close: got %v, want nil", after)
	}
}

func TestAdmittedOriginAndUpdatePrincipal(t *testing.T) {
	t.Parallel()
	ctx := chordctx.Background()
	serverKind, err := contracts.NewHostKind("server")
	if err != nil {
		t.Fatal(err)
	}
	addr := serverKind.Address(nil)
	echoContract := exRemote("app.echo.v112", contracts.Params{}, func(*delta.JsonObject) (contracts.Address, error) { return addr, nil },
		contracts.RemoteDeclaration{
			Methods: []contracts.RemoteMethodEntry{
				contracts.Meth("who", contracts.NewMethod(contracts.Schema{}, exUnknown())),
			},
		},
	)
	server, err := CreateHost(HostOptions{
		Address:   &addr,
		Principal: delta.JsonObjectOf("kind", "server"),
		PrincipalKey: data.NewPrincipalKeyFunction(func(p data.Principal) string {
			k, _ := p.Value("kind").(string)
			id, _ := p.Value("id").(string)
			return k + ":" + id
		}),
		OnError: func(HostError) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close(ctx) }()

	facet := DefineFacet(func(fh FacetHost, _ FacetSelf) error {
		return fh.Serve(echoContract, func(_ *delta.JsonObject, _ data.Principal, _ Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"who": func(_ delta.JsonValue, callCtx context.Context) (delta.JsonValue, error) {
						c := callCtx.(Ctx)
						name, _ := c.Principal().Value("name").(string)
						return delta.JsonObjectOf("name", name, "origin", c.AdmittedOrigin()), nil
					},
				},
			}, nil
		}, ServeOptions{})
	})
	if _, err := server.Load([]HostFacet{{Name: "app", Facet: facet}}, ctx); err != nil {
		t.Fatalf("server.Load: %v", err)
	}

	client, err := CreateHost(HostOptions{OnError: func(HostError) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close(ctx) }()
	if _, err := client.Load(nil, ctx); err != nil {
		t.Fatalf("client.Load: %v", err)
	}

	clientEnd, serverEnd := link.MemoryLinkPair()
	if err := server.Accept(serverEnd, LinkOptions{
		Principal:      delta.JsonObjectOf("kind", "person", "id", "u1", "name", "Ann"),
		AdmittedOrigin: "https://app.example",
	}, ctx); err != nil {
		t.Fatalf("server.Accept: %v", err)
	}
	if err := client.Connect(clientEnd, LinkOptions{Principal: delta.JsonObjectOf("kind", "server")}, ctx); err != nil {
		t.Fatalf("client.Connect: %v", err)
	}

	ref, err := client.Get(ctx, echoContract, delta.NewJsonObject(0), GetOptions{})
	if err != nil {
		t.Fatalf("client.Get: %v", err)
	}
	defer ref.Release()

	res, err := ref.Call("who", nil, ctx)
	if err != nil {
		t.Fatalf("who #1: %v", err)
	}
	obj := res.(*delta.JsonObject)
	if obj.Value("name") != "Ann" || obj.Value("origin") != "https://app.example" {
		t.Fatalf("who #1 = %v, want name=Ann origin=https://app.example", obj)
	}

	// Refuses changing kind or principal key without updating anything.
	if err := server.UpdatePrincipal(func(p data.Principal) data.Principal {
		return delta.JsonObjectOf("kind", "person", "id", "u2", "name", "Eve")
	}, ctx); err == nil {
		t.Fatal("UpdatePrincipal changing key succeeded, want invalid/args")
	}

	// Updates name for the same key.
	if err := server.UpdatePrincipal(func(p data.Principal) data.Principal {
		return delta.JsonObjectOf("kind", "person", "id", "u1", "name", "Lee")
	}, ctx); err != nil {
		t.Fatalf("UpdatePrincipal: %v", err)
	}

	res2, err := ref.Call("who", nil, ctx)
	if err != nil {
		t.Fatalf("who #2: %v", err)
	}
	obj2 := res2.(*delta.JsonObject)
	if obj2.Value("name") != "Lee" || obj2.Value("origin") != "https://app.example" {
		t.Fatalf("who #2 = %v, want name=Lee origin=https://app.example", obj2)
	}

	// Presence reflects updated principal.
	refsSrc := server.References(echoContract)
	val, err := refsSrc.Value()
	if err != nil {
		t.Fatalf("References.Value: %v", err)
	}
	entries := val.([]any)
	if len(entries) != 1 {
		t.Fatalf("presence len = %d, want 1", len(entries))
	}
	entryPrincipal := entries[0].(*delta.JsonObject).Value("principal").(*delta.JsonObject)
	if entryPrincipal.Value("name") != "Lee" {
		t.Fatalf("presence principal name = %v, want Lee", entryPrincipal.Value("name"))
	}
}

func TestCommittedCallSparedByReadmission(t *testing.T) {
	t.Parallel()
	ctx := chordctx.Background()
	serverKind, err := contracts.NewHostKind("server")
	if err != nil {
		t.Fatal(err)
	}
	addr := serverKind.Address(nil)
	admitSchema := exObj()
	counterContract := exRemote("app.admitted_commit", contracts.Params{}, func(*delta.JsonObject) (contracts.Address, error) { return addr, nil },
		contracts.RemoteDeclaration{
			Admission: &admitSchema,
			Methods: []contracts.RemoteMethodEntry{
				contracts.Meth("writeThenWait", contracts.NewMethod(contracts.Schema{}, exUnknown())),
				contracts.Meth("justWait", contracts.NewMethod(contracts.Schema{}, exUnknown())),
			},
		},
	)
	docDef := exDefineState("count", documents.DocumentOptions{
		Schema:  exObj(exProp("n", exInt())),
		Initial: func() *documents.JsonObject { return delta.JsonObjectOf("n", float64(0)) },
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := CreateHost(HostOptions{
		Address:   &addr,
		Principal: delta.JsonObjectOf("kind", "server"),
		OnError:   func(e HostError) { t.Logf("onError: %+v", e) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close(ctx) }()

	gate := state.NewWritableSource[delta.JsonValue](true, alwaysUsableWritable{}, h.(*chordHost).batch)
	committedCh := make(chan struct{})
	releaseCall := make(chan struct{})
	uncommittedEntered := make(chan struct{})

	facet := DefineFacet(func(fh FacetHost, _ FacetSelf) error {
		return fh.Serve(counterContract, func(_ *delta.JsonObject, _ data.Principal, _ AdmittedValue, self Self) (contracts.MembersImplementation, error) {
			doc := self.Document(docDef)
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"writeThenWait": func(_ delta.JsonValue, callCtx context.Context) (delta.JsonValue, error) {
						if _, err := self.Tx(func(tx documents.Tx) (any, error) {
							draft, err := tx.Draft(doc)
							if err != nil {
								return nil, err
							}
							if err := draft.Set("n", float64(1)); err != nil {
								return nil, err
							}
							return nil, nil
						}, callCtx); err != nil {
							return nil, err
						}
						parking.Park(callCtx)
						close(committedCh)
						select {
						case <-releaseCall:
							return "committed-ok", nil
						case <-callCtx.Done():
							return nil, context.Cause(callCtx)
						}
					},
					"justWait": func(_ delta.JsonValue, callCtx context.Context) (delta.JsonValue, error) {
						parking.Park(callCtx)
						close(uncommittedEntered)
						select {
						case <-releaseCall:
							return "uncommitted-ok", nil
						case <-callCtx.Done():
							return nil, context.Cause(callCtx)
						}
					},
				},
			}, nil
		}, ServeOptions{
			Admit: func(_ *delta.JsonObject, _ data.Principal, admitSelf AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				return admitSelf.Derive([]any{Expose(gate)}, func(values []any) (delta.JsonValue, error) {
					if values[0] == true {
						return Allow(delta.NewJsonObject(0)), nil
					}
					return Deny("access revoked"), nil
				}), nil
			},
		})
	})
	report, err := h.Load([]HostFacet{{Name: "app", Facet: facet}}, ctx)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(report.Failed) > 0 {
		t.Fatalf("Load failed: %+v", report.Failed)
	}

	ref, err := h.Get(ctx, counterContract, delta.NewJsonObject(0), GetOptions{})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer ref.Release()

	committedRes := make(chan any, 1)
	committedErr := make(chan error, 1)
	go func() {
		v, e := ref.Call("writeThenWait", nil, ctx)
		committedRes <- v
		committedErr <- e
	}()

	uncommittedErr := make(chan error, 1)
	go func() {
		_, e := ref.Call("justWait", nil, ctx)
		uncommittedErr <- e
	}()

	<-committedCh
	<-uncommittedEntered

	// Deny admission while both calls are running: uncommitted call must reject forbidden/revoked,
	// committed call must be spared and return "committed-ok" once released.
	h.(*chordHost).enter(func() {
		_ = h.(*chordHost).batch.Commit(func() error {
			return gate.Set(false)
		}, ctx)
	})

	select {
	case err := <-uncommittedErr:
		if _, ok := data.IsChordErrorCode(err, data.CodeForbidden); !ok {
			t.Fatalf("uncommitted call err = %v, want forbidden", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("uncommitted call did not reject on denial")
	}

	close(releaseCall)
	select {
	case err := <-committedErr:
		if err != nil {
			t.Fatalf("committed call err = %v, want nil", err)
		}
		if got := <-committedRes; got != "committed-ok" {
			t.Fatalf("committed call result = %v, want committed-ok", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("committed call did not finish")
	}
}

type alwaysUsableWritable struct{}

func (alwaysUsableWritable) AssertUsable() error      { return nil }
func (alwaysUsableWritable) Context() context.Context { return chordctx.Background() }

func TestPathUnusedNotifiesRoute(t *testing.T) {
	t.Parallel()
	var events []pathEventKind
	p := newPath(func(ev pathEvent) { events = append(events, ev.kind) }, nil, nil)
	p.unused()
	if len(events) != 1 || events[0] != pathReleased {
		t.Fatalf("events = %v, want [pathReleased]", events)
	}
}
