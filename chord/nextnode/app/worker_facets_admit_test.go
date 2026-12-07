package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/MichaelKinsy/PiG/chord"
	"github.com/MichaelKinsy/PiG/chord/delta"
	"github.com/MichaelKinsy/PiG/chord/next/contracts"
	"github.com/MichaelKinsy/PiG/chord/next/data"
	"github.com/MichaelKinsy/PiG/chord/next/documents"
	"github.com/MichaelKinsy/PiG/chord/next/host"
	"github.com/MichaelKinsy/PiG/chord/next/link"
	chordhttp "github.com/MichaelKinsy/PiG/chord/nextnode/http"
)

// workerGreeting is a remote contract placed on a project worker, served by a Go core facet loaded via WorkerOptions.Facets.
var workerGreeting = mustRemote("test.worker-greeting", contracts.RemoteDeclaration{
	Version: 1,
	Params:  contracts.Params{contracts.Prop("id", contracts.Str())},
	HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
		return project.Address(delta.JsonObjectOf("id", params.Value("id"))), nil
	},
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("label", contracts.Str()),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("greet", contracts.NewMethod(contracts.Str(), contracts.Str())),
	},
})

// workerFacetsOptions is StartWorker with a Go core facet serving workerGreeting beside the kit's facets and plugins.
func workerFacetsOptions() WorkerOptions {
	options := workerOptions()
	options.Facets = []host.HostFacet{{
		Name: "@test/worker-go",
		Facet: host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
			return h.Serve(workerGreeting, func(params *delta.JsonObject, _ data.Principal, self host.Self) (contracts.MembersImplementation, error) {
				id, _ := params.Value("id").(string)
				info := self.Get(WorkerInfo, delta.NewJsonObject(0))
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{
						"label": self.Derive([]any{info.Member("address")}, func(values []any) (delta.JsonValue, error) {
							addr := values[0].(*delta.JsonObject)
							return fmt.Sprintf("go:%s:%v", id, addr.Value("key")), nil
						}),
					},
					Methods: map[string]contracts.MethodFunction{
						"greet": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
							who, _ := args.(string)
							return fmt.Sprintf("hello %s from %s", who, id), nil
						},
					},
				}, nil
			}, host.ServeOptions{})
		}),
	}}
	return options
}

// workerFacetsFailOptions is StartWorker with a Go core facet whose setup fails: the worker's start fails with it.
func workerFacetsFailOptions() WorkerOptions {
	options := workerOptions()
	options.Facets = []host.HostFacet{{
		Name: "@test/worker-broken",
		Facet: host.DefineFacet(func(host.FacetHost, host.FacetSelf) error {
			return errors.New("broken worker facet")
		}),
	}}
	return options
}

func TestWorkerOptionsFacetsLoadsGoFacetOnWorkerHostAndServesCallsFromServer(t *testing.T) {
	s := startTestApp(t, map[string]map[string]string{"notes": notesPlugin}, func(o *AppOptions) {
		w := testWorker(t, project, "")
		w.Env[appFixtureEnv] = "worker-facets"
		o.Workers = []AppWorkerKind{w}
	})
	// Call the Go core facet served on the worker's Go host directly from the server host.
	greeting, err := s.app.Host.Get(background, workerGreeting, delta.JsonObjectOf("id", "p1"), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer greeting.Release()
	if got := member(t, greeting, "label"); got != "go:p1:project|p1" {
		t.Fatalf("worker Go facet label = %v, want go:p1:project|p1", got)
	}
	if got, err := greeting.Call("greet", "world", background); err != nil || got != "hello world from p1" {
		t.Fatalf("worker Go facet greet = %v, %v, want hello world from p1", got, err)
	}
	// Plugin facets on the same worker's NodeHost are still reachable through delegation alongside the Go core facet.
	p1 := holdNotes(t, s, "p1")
	defer p1.Release()
	if got := member(t, p1, "start").(*delta.JsonObject).Value("project"); got != "project|p1" {
		t.Fatalf("notes start = %v, want project|p1", got)
	}
}

func TestWorkerOptionsFacetsFailingCoreFacetFailsWorkerStart(t *testing.T) {
	s := startTestApp(t, map[string]map[string]string{"notes": notesPlugin}, func(o *AppOptions) {
		w := testWorker(t, project, "")
		w.Env[appFixtureEnv] = "worker-facets-fail"
		o.Workers = []AppWorkerKind{w}
	})
	s.errors.expect()
	ref, err := s.app.Host.Hold(background, workerGreeting, delta.JsonObjectOf("id", "p1"), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer ref.Release()
	eventually(t, "failed worker start", func() bool {
		return ref.State().Value().Kind == host.RefStateFailed
	})
}

func connectTestClient(t *testing.T, server host.Host, principal data.Principal) host.Host {
	t.Helper()
	client, err := host.CreateHost(host.HostOptions{OnError: func(host.HostError) {}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close(background) })
	if _, err := client.Load(nil, background); err != nil {
		t.Fatal(err)
	}
	serverSide, clientSide := link.MemoryLinkPair()
	if err := server.Accept(serverSide, host.LinkOptions{Principal: principal}, background); err != nil {
		t.Fatal(err)
	}
	if err := client.Connect(clientSide, host.LinkOptions{Principal: testServer, Trusted: true}, background); err != nil {
		t.Fatal(err)
	}
	return client
}

func TestAppWorkerKindAdmitRefusesAndAdmitsRouteLiveAndRespectsAuthorize(t *testing.T) {
	gateDoc, err := documents.DefineState("test.admit-gate.doc", documents.StateOptions{
		Schema:  contracts.Obj(contracts.Prop("allowed", contracts.Bool())),
		Version: 1,
		Initial: func() *delta.JsonObject { return delta.JsonObjectOf("allowed", false) },
		Persist: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	gateContract := mustLocal("test.admit-gate", contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("allowed", contracts.Bool()),
			contracts.Mem("set", contracts.NewMethod(contracts.Bool())),
		},
	})
	gateFacet := host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		return h.Serve(gateContract, func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			doc := self.State(gateDoc).(*documents.Singleton)
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"allowed": self.Derive([]any{doc}, func(values []any) (delta.JsonValue, error) {
						return values[0].(*delta.JsonObject).Value("allowed"), nil
					}),
				},
				Methods: map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						v, _ := args.(bool)
						_, err := doc.Change(ctx, func(draft *delta.Object) (any, error) {
							return nil, draft.Set("allowed", v)
						})
						return nil, err
					},
				},
			}, nil
		}, host.ServeOptions{})
	})

	alice := delta.JsonObjectOf("kind", "user", "id", "alice")
	bob := delta.JsonObjectOf("kind", "user", "id", "bob")
	s := startTestApp(t, map[string]map[string]string{"notes": notesPlugin}, func(o *AppOptions) {
		o.Facets = []host.HostFacet{{Name: "@test/admit-gate", Facet: gateFacet}}
		w := testWorker(t, project, "")
		// Authorize runs first: bob is rejected by Authorize before Admit is asked.
		w.Authorize = func(principal data.Principal, _ contracts.Address) bool {
			return principal != nil && principal.Value("id") != "bob"
		}
		// Admit runs live after Authorize for principals that pass Authorize.
		w.Admit = func(_ data.Principal, _ contracts.Address, self host.AdmitSelf) (any, error) {
			gate := self.Get(gateContract, delta.NewJsonObject(0))
			return self.Derive([]any{gate.Member("allowed")}, func(values []any) (any, error) {
				if allowed, _ := values[0].(bool); allowed {
					return host.Allow(nil), nil
				}
				return host.Deny("gate closed"), nil
			}), nil
		}
		o.Workers = []AppWorkerKind{w}
	})

	gate, err := s.app.Host.Get(background, gateContract, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Release()

	bobClient := connectTestClient(t, s.app.Host, bob)
	bobRef, err := bobClient.Hold(background, notes, delta.JsonObjectOf("id", "p1"), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer bobRef.Release()
	eventually(t, "bob refused by Authorize", func() bool {
		st := bobRef.State().Value()
		return st.Kind == host.RefStateFailed && st.Cause.Error != nil && st.Cause.Error.Code == data.CodeForbidden
	})

	// Alice passes Authorize, so Admit gates her hold live. Gate starts closed: hold fails denied.
	aliceClient := connectTestClient(t, s.app.Host, alice)
	ref, err := aliceClient.Hold(background, notes, delta.JsonObjectOf("id", "p1"), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer ref.Release()
	eventually(t, "alice denied while gate closed", func() bool {
		st := ref.State().Value()
		return st.Kind == host.RefStateFailed && st.Cause.Kind == data.FailureDenied
	})
	if cause := ref.State().Value().Cause; cause.Error == nil || cause.Error.Message != "gate closed" {
		t.Fatalf("denied cause = %+v, want %q", cause, "gate closed")
	}

	// Open the gate while the hold is open: the route admits alice live and the hold becomes live.
	if _, err := gate.Call("set", true, background); err != nil {
		t.Fatal(err)
	}
	eventually(t, "alice admitted when gate opened", func() bool {
		return ref.State().Value().Kind == host.RefStateLive
	})
	if got := member(t, ref, "start").(*delta.JsonObject).Value("project"); got != "project|p1" {
		t.Fatalf("notes start = %v, want project|p1", got)
	}

	// Close the gate while the route is live: alice's hold is revoked live and fails denied again.
	if _, err := gate.Call("set", false, background); err != nil {
		t.Fatal(err)
	}
	eventually(t, "alice revoked when gate closed again", func() bool {
		st := ref.State().Value()
		return st.Kind == host.RefStateFailed && st.Cause.Kind == data.FailureDenied
	})
}

func TestAppOptionsPrincipalKeyReachesServerHost(t *testing.T) {
	// Two principals with different "nonce" fields map to the same PrincipalKey by "id", so a remote server object
	// keyed by principal identity is shared between them.
	counterDoc, err := documents.DefineState("test.pk-counter.doc", documents.StateOptions{
		Schema:  contracts.Obj(contracts.Prop("n", contracts.Int())),
		Version: 1,
		Initial: func() *delta.JsonObject { return delta.JsonObjectOf("n", float64(0)) },
		Persist: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	counter := mustRemote("test.pk-counter", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return Server.Address(nil), nil
		},
		State:   []contracts.RemoteStateEntry{contracts.StateEntry("n", contracts.Int())},
		Methods: []contracts.RemoteMethodEntry{contracts.Meth("inc", contracts.NewMethod(contracts.Nul(), contracts.Int()))},
	})
	counterFacet := host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		return h.Serve(counter, func(_ *delta.JsonObject, _ data.Principal, self host.Self) (contracts.MembersImplementation, error) {
			doc := self.State(counterDoc).(*documents.Singleton)
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"n": self.Derive([]any{doc}, func(values []any) (delta.JsonValue, error) {
						return values[0].(*delta.JsonObject).Value("n"), nil
					}),
				},
				Methods: map[string]contracts.MethodFunction{
					"inc": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return doc.Change(ctx, func(draft *delta.Object) (any, error) {
							next := draft.Get("n").(float64) + 1
							return next, draft.Set("n", next)
						})
					},
				},
			}, nil
		}, host.ServeOptions{})
	})

	pk := data.NewPrincipalKeyFunction(func(principal data.Principal) string {
		if id, ok := principal.Value("id").(string); ok {
			return "user:" + id
		}
		return data.CanonicalJson(principal, background)
	})
	s := startTestApp(t, nil, func(o *AppOptions) {
		o.PrincipalKey = pk
		o.Facets = []host.HostFacet{{Name: "@test/pk-counter", Facet: counterFacet}}
	})

	p1 := delta.JsonObjectOf("kind", "user", "id", "alice", "nonce", "1")
	p2 := delta.JsonObjectOf("kind", "user", "id", "alice", "nonce", "2")
	c1 := connectTestClient(t, s.app.Host, p1)
	r1, err := c1.Get(background, counter, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r1.Release()
	if _, err := r1.Call("inc", nil, background); err != nil {
		t.Fatal(err)
	}
	c2 := connectTestClient(t, s.app.Host, p2)
	r2, err := c2.Get(background, counter, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Release()
	if got := member(t, r2, "n"); got != float64(1) {
		t.Fatalf("counter n for same PrincipalKey = %v, want 1 (shared identity)", got)
	}
}

func TestAppOptionsLinksOpenedReachesHttpLinksAndRunsClosedCallback(t *testing.T) {
	var mu sync.Mutex
	var gotPath string
	var gotPrincipal data.Principal
	var closeFn func()
	opened := make(chan struct{}, 1)
	closed := make(chan struct{}, 1)

	s := startTestApp(t, nil, func(o *AppOptions) {
		o.LinksOpened = func(request chordhttp.HttpRequest, principal data.Principal, closeLink func()) (func(), error) {
			mu.Lock()
			gotPath = request.Path()
			gotPrincipal = principal
			closeFn = closeLink
			mu.Unlock()
			opened <- struct{}{}
			return func() { closed <- struct{}{} }, nil
		}
	})

	// Read the owner bearer token from the owner-token file to authenticate the /chord WebSocket link.
	tokenBytes, err := os.ReadFile(s.app.OwnerTokenFile)
	if err != nil {
		t.Fatal(err)
	}
	token := string(tokenBytes)
	headers := http.Header{
		"Authorization": {"Bearer " + token},
		"Origin":        {"http://127.0.0.1:" + strconv.Itoa(s.port)},
	}
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, _, err := dialer.Dial("ws://127.0.0.1:"+strconv.Itoa(s.port)+"/chord", headers) //nolint:bodyclose // gorilla/websocket reads and closes the handshake response body
	if err != nil {
		t.Fatalf("dial /chord: %v", err)
	}
	defer conn.Close()

	select {
	case <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("LinksOpened was not called")
	}
	mu.Lock()
	path := gotPath
	principal := gotPrincipal
	terminate := closeFn
	mu.Unlock()
	if path != "/chord" {
		t.Fatalf("LinksOpened path = %q, want /chord", path)
	}
	if principal == nil || principal.Value("kind") != "owner" {
		t.Fatalf("LinksOpened principal = %v, want owner", principal)
	}
	if terminate == nil {
		t.Fatal("LinksOpened closeLink is nil")
	}

	// Terminate the link via closeLink and verify the returned closed callback runs.
	terminate()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("LinksOpened closed callback did not run")
	}
}
