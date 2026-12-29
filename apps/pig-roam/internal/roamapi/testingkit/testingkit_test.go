package testingkit_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi/testingkit"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
)

func TestIdentitiesOwnerPersonAndSignIns(t *testing.T) {
	ctx := context.Background()
	ts, err := testingkit.NewTestServer(testingkit.TestServerOptions{}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ts.Close(ctx) }()
	ts.World.RegisterWorkspaceKind(testingkit.Place)

	owner, err := testingkit.Owner(ts.Things, ctx)
	if err != nil || owner.Person == "" || owner.Kind != "person" {
		t.Fatalf("Owner = (%+v, %v)", owner, err)
	}
	ownerInfo, err := ts.Things.Person(owner.Person, ctx)
	if err != nil || ownerInfo == nil || !ownerInfo.Owner {
		t.Fatalf("ownerInfo = (%+v, %v)", ownerInfo, err)
	}

	team, err := ts.Things.MakeWorkspace(testingkit.Place.Name, ts.Things.Pi, "Team", map[string]any{}, testingkit.BY, ctx)
	if err != nil {
		t.Fatal(err)
	}
	other, err := ts.Things.MakeWorkspace(testingkit.Place.Name, ts.Things.Pi, "Other", map[string]any{}, testingkit.BY, ctx)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := ts.Things.MakeWorkspace(testingkit.Place.Name, ts.Things.Pi, "Elsewhere", map[string]any{}, testingkit.BY, ctx)
	if err != nil {
		t.Fatal(err)
	}

	leo, err := testingkit.Person(ts.Things, testingkit.PersonOptions{
		Name: "Leo",
		In:   []roamapi.WorkspaceID{team, other},
	}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	leoInfo, err := ts.Things.Person(leo.Person, ctx)
	if err != nil || leoInfo == nil || leoInfo.Owner || leoInfo.Name != "Leo" {
		t.Fatalf("leoInfo = (%+v, %v)", leoInfo, err)
	}

	// Leo has access to team & other, not elsewhere
	if !ts.World.OnPath(string(team), things.PersonCaller(string(leo.Person))) {
		t.Fatalf("Leo should be onPath in team")
	}
	if !ts.World.OnPath(string(other), things.PersonCaller(string(leo.Person))) {
		t.Fatalf("Leo should be onPath in other")
	}
	if ts.World.OnPath(string(elsewhere), things.PersonCaller(string(leo.Person))) {
		t.Fatalf("Leo should NOT be onPath in elsewhere")
	}

	// Non-existent workspace rejects
	if _, err := testingkit.Person(ts.Things, testingkit.PersonOptions{
		Name: "Bad",
		In:   []roamapi.WorkspaceID{"no-such-workspace"},
	}, ctx); err == nil {
		t.Fatalf("expected error for missing workspace")
	}

	// Bearer token auth + revocation on Close
	tok, err := ts.Token(leo.ToPrincipal())
	if err != nil {
		t.Fatal(err)
	}
	p, ok := ts.SignIns.Lookup(tok)
	if !ok || p.Person != base.PersonId(leo.Person) || p.SignIn == "" {
		t.Fatalf("Token lookup failed: (%+v, %v)", p, ok)
	}
	// Fake HTTP request header check
	req := &mockHTTPReq{headers: http.Header{"Authorization": []string{"Bearer " + tok}}}
	if _, err := chordhttp.Authenticator(func(_ context.Context, r chordhttp.HttpRequest) (data.Principal, error) {
		p2, ok := ts.SignIns.Lookup(strings.TrimPrefix(r.Headers().Get("Authorization"), "Bearer "))
		if !ok {
			return nil, nil
		}
		return roamapi.PersonPrincipal(roamapi.PersonID(p2.Person), p2.Name, roamapi.SignInID(p2.SignIn)), nil
	})(ctx, req); err != nil {
		t.Fatal(err)
	}

	if err := ts.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.Token(leo.ToPrincipal()); err == nil || !strings.Contains(err.Error(), "the server stopped") {
		t.Fatalf("expected stopped error on Token after Stop, got %v", err)
	}
}

type mockHTTPReq struct {
	chordhttp.HttpRequest
	headers http.Header
}

func (m *mockHTTPReq) Headers() http.Header { return m.headers }

func TestTestPluginAndDirectories(t *testing.T) {
	ctx := context.Background()
	dirContract, err := roamapi.MustPlugin("dir").Local("dir", contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{contracts.Mem("dir", contracts.Str())},
	})
	if err != nil {
		t.Fatal(err)
	}

	srvFacet := roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return fh.Serve(dirContract, host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			rt := self.Registry(base.EraseRegistry(roamapi.ServerRuntimeRegistry)).Value().(*roamapi.ServerRuntime)
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"dir": host.Expose(state.NewConstant(rt.DataDir)),
				},
			}, nil
		}), host.ServeOptions{})
	})
	wrkFacet := roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return fh.Serve(dirContract, host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			rt := self.Registry(base.EraseRegistry(roamapi.WorkerRuntimeRegistry)).Value().(*roamapi.WorkerRuntime)
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"dir": host.Expose(state.NewConstant(rt.Dir)),
				},
			}, nil
		}), host.ServeOptions{})
	})

	for _, tc := range []testingkit.TestedFacet{
		{Kind: testingkit.TestedServer, Name: "dir", Facet: srvFacet},
		{Kind: testingkit.TestedWorker, Name: "dir", Facet: wrkFacet, Session: testingkit.IDs.Session("s")},
	} {
		one, err := testingkit.TestPlugin(tc, ctx)
		if err != nil {
			t.Fatal(err)
		}
		other, err := testingkit.TestPlugin(tc, ctx)
		if err != nil {
			t.Fatal(err)
		}
		r1, err := one.Host.Get(ctx, dirContract, delta.JsonObjectOf(), host.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		r2, err := other.Host.Get(ctx, dirContract, delta.JsonObjectOf(), host.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		d1, _ := r1.Member("dir").Value()
		d2, _ := r2.Member("dir").Value()
		dir1, _ := d1.(string)
		dir2, _ := d2.(string)
		if dir1 == "" || dir1 == dir2 {
			t.Fatalf("expected distinct isolated directories, got %q and %q", dir1, dir2)
		}
		marker := filepath.Join(dir1, "marker")
		if err := os.WriteFile(marker, []byte("one"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir2, "marker")); !os.IsNotExist(err) {
			t.Fatalf("second test saw first test's marker")
		}
		r1.Release()
		r2.Release()
		if err := one.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := other.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir1); !os.IsNotExist(err) {
			t.Fatalf("expected dir1 removed on Close")
		}
		if _, err := os.Stat(dir2); !os.IsNotExist(err) {
			t.Fatalf("expected dir2 removed on Close")
		}
	}
}

func TestTestServerRestartAndClient(t *testing.T) {
	ctx := context.Background()
	ts, err := testingkit.NewTestServer(testingkit.TestServerOptions{}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	dataDir := ts.DataDir

	ts.World.RegisterWorkspaceKind(testingkit.Place)
	leo, err := testingkit.Person(ts.Things, testingkit.PersonOptions{
		Name: "Leo",
		In:   []roamapi.WorkspaceID{ts.Things.Pi},
	}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	client, err := ts.Client(leo.ToPrincipal(), ctx)
	if err != nil {
		t.Fatal(err)
	}
	if client == nil {
		t.Fatal("nil client")
	}

	next, err := ts.Restart(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Closing original handle must NOT delete dataDir handed to next.
	if err := ts.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "store.sqlite")); err != nil {
		t.Fatalf("expected store.sqlite preserved across Restart: %v", err)
	}
	if next.DataDir != dataDir {
		t.Fatalf("next.DataDir = %q, want %q", next.DataDir, dataDir)
	}
	if err := next.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatalf("expected dataDir removed after next.Close")
	}
}

func TestKindServerAndThingsHost(t *testing.T) {
	ctx := context.Background()
	plug := roamapi.MustPlugin("acme.notes")
	readLabel := contracts.MessageData{Namespace: "acme.notes", Key: "read", Params: []any{}}
	writeLabel := contracts.MessageData{Namespace: "acme.notes", Key: "write", Params: []any{}}
	noteKind, err := plug.Thing("note", things.ThingDeclaration{
		Version: 1,
		Makers:  things.MakersPeople,
		Ticks: map[string]things.TickDeclaration{
			"read":  {For: things.TickForAll, Label: &readLabel},
			"write": {For: things.TickForPeople, Gives: []string{"read"}, Label: &writeLabel},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ks, err := testingkit.NewKindServer(testingkit.KindPlugin{
		Name:   "acme.notes",
		Server: roamapi.DefineFacet(func(host.FacetHost, host.FacetSelf) error { return nil }),
	}, noteKind, ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ks.Close(ctx) }()

	// ThingsStore singleton check
	s1, err := testingkit.NewThingsStore(ks.Host, ks.World.World)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := testingkit.NewThingsStore(ks.Host, ks.World.World)
	if err != nil {
		t.Fatal(err)
	}
	if s1 != s2 {
		t.Fatalf("NewThingsStore should return singleton per host")
	}

	ann, err := ks.Person("Ann")
	if err != nil {
		t.Fatal(err)
	}
	ws, err := ks.Workspace("sess-1", ctx)
	if err != nil {
		t.Fatal(err)
	}
	th, err := ks.ThingIn(ws, "My Note", nil, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := ks.Role(ws, roamapi.ThingAsOrWorkspace(th), things.PersonParty(string(ann.Person)), "write", false, ctx); err != nil {
		t.Fatal(err)
	}

	// StoredRows / StoredRuns inspect SQLite cleanly
	rows, err := testingkit.StoredRows(ks.World.Path, "things")
	if err != nil || len(rows) == 0 {
		t.Fatalf("StoredRows(things) = (%d rows, %v)", len(rows), err)
	}
	if _, err := testingkit.StoredRuns(ks.World.Path, "pi.things.retire"); err != nil {
		t.Fatalf("StoredRuns failed: %v", err)
	}

	// Reload on KindServer
	if err := ks.Reload(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestTestHarness(t *testing.T) {
	ctx := context.Background()
	ts, err := testingkit.NewTestServer(testingkit.TestServerOptions{}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ts.Close(ctx) }()
	ts.World.RegisterWorkspaceKind(testingkit.Place)

	th, err := testingkit.NewTestHarness(ts, testingkit.TestHarnessOptions{}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = th.Close(ctx) }()

	if th.Session == "" || th.Workspace == "" || th.Host == nil {
		t.Fatalf("unexpected harness state: %+v", th)
	}
	th.Respond(ai.FauxStaticStep(ai.FauxResponse{
		Content: []ai.FauxContentBlock{ai.FauxText("hello world")},
	}))

	secVal := "Use codemode cleanly."
	var nilPtr *string
	th.RecordRequest([]ai.RoleMessage{
		&ai.SystemMessage{
			Sections: ai.OrderedSections{
				{Name: "codemode", Value: &secVal},
				{Name: "removed", Value: &secVal},
				{Name: "removed", Value: nilPtr},
			},
		},
		ai.ToolResultMessage{
			ToolName: "codemode",
			IsError:  false,
			Content:  []ai.ToolResultMessageContent{ai.TextContent{Text: "42"}},
		},
	})
	sections := th.Sections()
	if sections["codemode"] != secVal {
		t.Fatalf("codemode section = %q", sections["codemode"])
	}
	if _, exists := sections["removed"]; exists {
		t.Fatalf("removed section should be deleted")
	}
	results := th.Results()
	if len(results) != 1 || results[0].Tool != "codemode" || results[0].Text != "42" || results[0].IsError {
		t.Fatalf("unexpected tool results: %+v", results)
	}

	if err := th.Restart(ctx); err != nil {
		t.Fatal(err)
	}
	if err := th.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := th.Restart(ctx); err == nil {
		t.Fatalf("expected Restart after Close to fail")
	}
}

var _ = registries.RegistryTable[any]{}
