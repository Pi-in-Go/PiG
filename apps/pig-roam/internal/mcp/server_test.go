package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

type mcpFullTestEnv struct {
	t            *testing.T
	dir          string
	dataDir      string
	dbPath       string
	worldPath    string
	vaultID      secrets.ThingID
	world        *things.World
	store        store.Store
	host         host.Host
	runner       *things.JobRunner
	ownerID      string
	piWS         string
	thisDeviceID string
	extraFacets  []host.HostFacet
	mcpOpts      ServerFacetOptions
	errorsMu     sync.Mutex
	errors       []string
}

func newMcpFullTestEnv(t *testing.T, opts ServerFacetOptions, extraFacets ...host.HostFacet) *mcpFullTestEnv {
	t.Helper()
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	dbPath := filepath.Join(dir, "chord.sqlite")
	worldPath := filepath.Join(dir, "things.sqlite")
	vaultID := secrets.ThingID("vault-mcp-1")

	w, err := things.OpenWorld(worldPath)
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	if err := environments.RegisterServer(w); err != nil {
		_ = w.Close()
		t.Fatalf("environments.RegisterServer: %v", err)
	}
	deviceID, err := things.NewOneSeeding(w, nil).Thing(environments.ThisDevice.Name)
	if err != nil {
		_ = w.Close()
		t.Fatalf("OneSeeding(ThisDevice): %v", err)
	}
	giveUse := true
	if err := w.SetTick(things.ServerCaller(), things.TickInput{
		Workspace: w.Pi(),
		Thing:     deviceID,
		Party:     things.PersonParty(w.MachineOwner()),
		Tick:      "use",
		Gives:     &giveUse,
	}); err != nil {
		_ = w.Close()
		t.Fatalf("SetTick(ThisDevice use for owner): %v", err)
	}

	if err := secrets.ProvisionFileVaultKey(dataDir, vaultID); err != nil {
		_ = w.Close()
		t.Fatalf("ProvisionFileVaultKey: %v", err)
	}

	env := &mcpFullTestEnv{
		t:            t,
		dir:          dir,
		dataDir:      dataDir,
		dbPath:       dbPath,
		worldPath:    worldPath,
		vaultID:      vaultID,
		world:        w,
		ownerID:      w.MachineOwner(),
		piWS:         w.Pi(),
		thisDeviceID: deviceID,
		extraFacets:  extraFacets,
		mcpOpts:      opts,
	}
	env.startHost(t)
	t.Cleanup(func() {
		env.stopHost()
		_ = env.world.Close()
	})
	return env
}

func (e *mcpFullTestEnv) startHost(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(e.dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		Store:        cs,
		OnError: func(he host.HostError) {
			t.Logf("host error: %s %+v", he.Kind, he)
			e.errorsMu.Lock()
			e.errors = append(e.errors, fmt.Sprintf("%s: %+v", he.Kind, he))
			e.errorsMu.Unlock()
		},
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}

	rt := &base.ServerRuntime{
		Host:    h,
		DataDir: e.dataDir,
	}
	runner := things.NewJobRunner(e.world, nil)

	infraFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return secrets.ServeLocalSecretRecords(fh, secrets.LocalSecretRecordsOptions{})
	})
	secretsFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return secrets.ServeServerFacet(fh, secrets.ServerFacetOptions{
			DataDir:     func() string { return e.dataDir },
			FileVaultID: func() secrets.ThingID { return e.vaultID },
		})
	})
	authFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		return roamauth.ServeServerFacet(fh, self)
	})
	mcpOpts := e.mcpOpts
	mcpOpts.World = e.world
	mcpOpts.GetHost = func() host.Host { return h }
	mcpFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		return ServeServerFacet(fh, self, mcpOpts)
	})

	facets := []host.HostFacet{
		{Name: "p4.server", Facet: base.ServerCoreFacet(rt, nil)},
		{Name: "test.infra", Facet: infraFacet},
		{Name: secrets.PluginName, Facet: secretsFacet},
		{Name: roamauth.PluginName, Facet: authFacet},
		{Name: PluginName, Facet: mcpFacet},
	}
	facets = append(facets, e.extraFacets...)
	report, err := h.Load(facets, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}
	e.host = h
	e.store = cs
	e.runner = runner
}

func (e *mcpFullTestEnv) stopHost() {
	ctx := context.Background()
	if e.host != nil {
		_ = e.host.Close(ctx)
		e.host = nil
	}
	if e.store != nil {
		_ = e.store.Close(ctx)
		e.store = nil
	}
}

func (e *mcpFullTestEnv) reload(t *testing.T) {
	t.Helper()
	e.stopHost()
	e.startHost(t)
}

func (e *mcpFullTestEnv) ownerPrincipal() data.Principal {
	return base.PersonPrincipal(base.PersonId(e.ownerID), "Owner", "signin-owner")
}

func boolPtr(v bool) *bool { return &v }

func (e *mcpFullTestEnv) makeMCPServerAsOwner(t *testing.T, name string, transport map[string]any) string {
	t.Helper()
	input := map[string]any{
		"transport": transport,
		"byPerson":  e.ownerID,
	}
	id, err := e.world.MakeThing(things.PersonCaller(e.ownerID), e.piWS, McpServerKind.Name, name, input, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing(%q): %v", name, err)
	}
	return id
}

func (e *mcpFullTestEnv) mcpRefParams(thingID string) *delta.JsonObject {
	return delta.JsonObjectOf("workspace", e.piWS, "thing", thingID)
}

func readMemberStatusKind(ref *host.Reference) string {
	v, err := ref.Member("status").Value()
	if err != nil {
		return ""
	}
	obj, _ := v.(*delta.JsonObject)
	return jsonStringValue(obj, "kind")
}

func readMemberStatusDebug(ref *host.Reference) string {
	v, err := ref.Member("status").Value()
	return fmt.Sprintf("val=%s err=%v", mustMarshalJSON(v), err)
}

func waitUntilErr(timeout time.Duration, cond func() bool, msg string) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	return fmt.Errorf("timed out after %v: %s", timeout, msg)
}

func readToolNames(ref *host.Reference) []string {
	v, err := ref.Member("tools").Value()
	if err != nil {
		return nil
	}
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	names := make([]string, 0, len(arr))
	for _, item := range arr {
		if obj, _ := item.(*delta.JsonObject); obj != nil {
			names = append(names, jsonStringValue(obj, "name"))
		}
	}
	return names
}

// The Chord call returns a delta object; the worker exposes decoded JSON.
func whereCWD(result any) string {
	switch obj := result.(type) {
	case *delta.JsonObject:
		content, _ := obj.Value("structuredContent").(*delta.JsonObject)
		return jsonStr(content, "cwd")
	case map[string]any:
		content, _ := obj["structuredContent"].(map[string]any)
		cwd, _ := content["cwd"].(string)
		return cwd
	}
	return ""
}

// Ports apps/p4/plugins/mcp/test/server.test.ts.
func TestServerHttpAndStdioLifecycleAndPermissions(t *testing.T) {
	ctx := context.Background()
	router := newFakeFetchRouter()
	httpSrv := newFakeHTTPMCPServer(t, fakeHTTPMCPOpts{
		Router:       router,
		Instructions: "HTTP test instructions.",
	})
	promptsSrv := newFakeHTTPMCPServer(t, fakeHTTPMCPOpts{
		Router:       router,
		PromptsOnly:  true,
		Instructions: "Prompts only instructions.",
	})

	fallbackCwd := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(fallbackCwd); err == nil {
		fallbackCwd = resolved
	}

	env := newMcpFullTestEnv(t, ServerFacetOptions{
		ConnectionOptions: ConnectionOptions{
			HTTPFetch: router,
			Home:      func() string { return fallbackCwd },
		},
		SignInFlowOptions: SignInFlowOptions{Fetch: router},
	})
	ownerP := env.ownerPrincipal()
	shortTimeout := 3 * time.Second

	// 1. HTTP MCP server: connect, list tools + schemas + instructions, call echo, grow -> list_changed adds extra.
	httpID := env.makeMCPServerAsOwner(t, "http-one", map[string]any{"kind": "http", "url": httpSrv.URL()})
	mainAgentID := "sess-main-agent"
	if err := env.world.PutIn(things.PersonCaller(env.ownerID), env.piWS, things.AgentParty(mainAgentID), things.ManualSource()); err != nil {
		t.Fatalf("PutIn mainAgent: %v", err)
	}
	if err := env.world.SetTick(things.PersonCaller(env.ownerID), things.TickInput{
		Workspace: env.piWS,
		Thing:     httpID,
		Party:     things.AgentParty(mainAgentID),
		Tick:      "use",
		Gives:     boolPtr(true),
	}); err != nil {
		t.Fatalf("grant mainAgent use on httpID: %v", err)
	}
	mainAgentP := base.WorkerPrincipal(base.SessionId(mainAgentID))

	// Owner reads status + tools (edit/read ticks).
	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(httpID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, fmt.Errorf("Get HTTP McpServer: %w", err)
		}
		defer ref.Release()

		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(ref) == "connected" && slices.Contains(readToolNames(ref), "echo")
		}, "HTTP server not connected"); err != nil {
			return nil, fmt.Errorf("%w: %s", err, readMemberStatusDebug(ref))
		}
		// Owner (person) has no `use` tick -> cannot call `instructions`.
		if _, err := ref.Member("instructions").Value(); err == nil {
			return nil, errors.New("expected owner (person without use tick) to be denied instructions")
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ownerP}); err != nil {
		t.Fatal(err)
	}

	// Session agent with `use` tick reads instructions/schemas and calls echo + grow -> list_changed adds extra.
	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(httpID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, fmt.Errorf("agent Get HTTP McpServer: %w", err)
		}
		defer ref.Release()

		var lastInstr any
		var lastInstrErr error
		if err := waitUntilErr(3*time.Second, func() bool {
			lastInstr, lastInstrErr = ref.Member("instructions").Value()
			return lastInstrErr == nil && lastInstr == "HTTP test instructions."
		}, "instructions did not arrive"); err != nil {
			return nil, fmt.Errorf("instructions = (%v, %v)", lastInstr, lastInstrErr)
		}
		schemasRaw, err := ref.Member("inputSchemas").Value()
		if err != nil {
			return nil, err
		}
		schemasObj, _ := schemasRaw.(*delta.JsonObject)
		if schemasObj == nil || schemasObj.Value("echo") == nil {
			return nil, fmt.Errorf("missing echo inputSchema: %+v", schemasRaw)
		}
		outSchemasRaw, err := ref.Member("outputSchemas").Value()
		if err != nil {
			return nil, err
		}
		if outObj, _ := outSchemasRaw.(*delta.JsonObject); outObj == nil || outObj.Value("echo") == nil {
			return nil, fmt.Errorf("missing echo outputSchema: %+v", outSchemasRaw)
		}

		echoAns, err := ref.Call("call", delta.JsonObjectOf("tool", "echo", "arguments", delta.JsonObjectOf("text", "hi-http")), ctx)
		if err != nil {
			return nil, fmt.Errorf("call echo: %w", err)
		}
		if !strings.Contains(mustMarshalJSON(echoAns), "hi-http") {
			return nil, fmt.Errorf("echo output = %v", echoAns)
		}

		if _, err := ref.Call("call", delta.JsonObjectOf("tool", "grow", "arguments", delta.NewJsonObject(0)), ctx); err != nil {
			return nil, fmt.Errorf("call grow: %w", err)
		}
		if err := waitUntilErr(5*time.Second, func() bool {
			return slices.Contains(readToolNames(ref), "extra")
		}, "expected tools/list_changed to add 'extra'"); err != nil {
			return nil, fmt.Errorf("%w, tools=%v", err, readToolNames(ref))
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: mainAgentP}); err != nil {
		t.Fatal(err)
	}

	// 2. Prompts-only HTTP MCP server connects cleanly with 0 tools.
	promptsID := env.makeMCPServerAsOwner(t, "prompts-only", map[string]any{"kind": "http", "url": promptsSrv.URL()})
	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(promptsID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer ref.Release()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if readMemberStatusKind(ref) == "connected" {
				if tools := readToolNames(ref); len(tools) != 0 {
					return nil, fmt.Errorf("expected 0 tools on prompts-only, got %v", tools)
				}
				return nil, nil
			}
			time.Sleep(15 * time.Millisecond)
		}
		return nil, errors.New("prompts-only did not connect")
	}, ctx, host.RootOptions{Principal: ownerP}); err != nil {
		t.Fatal(err)
	}

	// 3. Stdio MCP server with explicit folder & empty/missing fallback folder.
	stdioCwd := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(stdioCwd); err == nil {
		stdioCwd = resolved
	}
	exe, stdioArgs := fakeStdioCommand(t)
	stdioID := env.makeMCPServerAsOwner(t, "stdio-one", map[string]any{
		"kind":    "stdio",
		"command": exe,
		"args":    stdioArgs,
		"folder":  stdioCwd,
	})
	stdioFallbackID := env.makeMCPServerAsOwner(t, "stdio-fallback", map[string]any{
		"kind":    "stdio",
		"command": exe,
		"args":    stdioArgs,
	})
	missingFolder := filepath.Join(t.TempDir(), "does-not-exist")
	stdioMissingID := env.makeMCPServerAsOwner(t, "stdio-missing", map[string]any{
		"kind":    "stdio",
		"command": exe,
		"args":    stdioArgs,
		"folder":  missingFolder,
	})

	for _, sid := range []string{stdioID, stdioFallbackID, stdioMissingID} {
		if err := env.world.SetTick(things.PersonCaller(env.ownerID), things.TickInput{
			Workspace: env.piWS,
			Thing:     sid,
			Party:     things.AgentParty(mainAgentID),
			Tick:      "use",
			Gives:     boolPtr(true),
		}); err != nil {
			t.Fatalf("grant use on %s: %v", sid, err)
		}
	}

	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(stdioID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer ref.Release()
		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(ref) == "connected"
		}, "stdio-one did not connect"); err != nil {
			return nil, fmt.Errorf("%w: %s", err, readMemberStatusDebug(ref))
		}
		whereAns, err := ref.Call("call", delta.JsonObjectOf("tool", "where", "arguments", delta.NewJsonObject(0)), ctx)
		if err != nil || whereCWD(whereAns) != stdioCwd {
			return nil, fmt.Errorf("where output = (%v, %v), want %q", whereAns, err, stdioCwd)
		}

		// Omitted folder runs cleanly in home fallback cwd.
		fbRef, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(stdioFallbackID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer fbRef.Release()
		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(fbRef) == "connected"
		}, "stdio-fallback did not connect"); err != nil {
			return nil, fmt.Errorf("%w: %s", err, readMemberStatusDebug(fbRef))
		}
		fbWhere, err := fbRef.Call("call", delta.JsonObjectOf("tool", "where", "arguments", delta.NewJsonObject(0)), ctx)
		if err != nil || whereCWD(fbWhere) != fallbackCwd {
			return nil, fmt.Errorf("fallback where output = (%v, %v), want %q", fbWhere, err, fallbackCwd)
		}

		// Non-existent folder fails cleanly without crashing host.
		missRef, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(stdioMissingID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer missRef.Release()
		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(missRef) == "failed"
		}, "stdio-missing did not fail cleanly"); err != nil {
			return nil, fmt.Errorf("%w: %s", err, readMemberStatusDebug(missRef))
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: mainAgentP}); err != nil {
		t.Fatal(err)
	}

	// 4. Failure status, reconnect recovery, call fails when disconnected, and transport switch clears old tools.
	flakySrv := newFakeHTTPMCPServer(t, fakeHTTPMCPOpts{Router: router, RefuseStatus: 500})
	flakyID := env.makeMCPServerAsOwner(t, "flaky-http", map[string]any{"kind": "http", "url": flakySrv.URL()})
	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(flakyID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer ref.Release()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && readMemberStatusKind(ref) != "failed" {
			time.Sleep(15 * time.Millisecond)
		}
		if readMemberStatusKind(ref) != "failed" {
			return nil, errors.New("expected flaky-http to fail on HTTP 500")
		}
		if _, err := ref.Call("call", delta.JsonObjectOf("tool", "echo", "arguments", delta.JsonObjectOf("text", "x")), ctx); err == nil {
			return nil, errors.New("expected call on disconnected server to fail")
		}

		flakySrv.SetRefuseStatus(0)
		if _, err := ref.Call("reconnect", nil, ctx); err != nil {
			return nil, fmt.Errorf("reconnect: %w", err)
		}
		deadline = time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && readMemberStatusKind(ref) != "connected" {
			time.Sleep(15 * time.Millisecond)
		}
		if readMemberStatusKind(ref) != "connected" {
			return nil, errors.New("expected reconnect after HTTP 200 to connect")
		}

		// Switch transport from HTTP -> failing stdio `--fail bad-stderr-srv` and verify old HTTP tools are cleared.
		if _, err := ref.Call("setTransport", delta.JsonObjectOf(
			"transport", delta.JsonObjectOf(
				"kind", "stdio",
				"command", exe,
				"args", []any{"--pig-roam-test-mcp-stdio", "--fail", "bad-stderr-srv\n"},
			),
		), ctx); err != nil {
			return nil, fmt.Errorf("setTransport to failing stdio: %w", err)
		}
		deadline = time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			stRaw, _ := ref.Member("status").Value()
			if obj, _ := stRaw.(*delta.JsonObject); jsonStringValue(obj, "kind") == "failed" {
				if prob, _ := obj.Value("problem").(*delta.JsonObject); prob != nil && strings.Contains(jsonStringValue(prob, "details"), "bad-stderr-srv") {
					if tools := readToolNames(ref); len(tools) != 0 {
						return nil, fmt.Errorf("expected old HTTP tools cleared on transport switch, got %v", tools)
					}
					return nil, nil
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		return nil, errors.New("expected failed stdio status with bad-stderr-srv detail and cleared tools")
	}, ctx, host.RootOptions{Principal: ownerP}); err != nil {
		t.Fatal(err)
	}

	// 5. Permissions: agent `use` vs `edit` vs guest `read` vs `ThisDevice` check on stdio Making and setTransport.
	agentID := "sess-agent-1"
	if err := env.world.PutIn(things.PersonCaller(env.ownerID), env.piWS, things.AgentParty(agentID), things.ManualSource()); err != nil {
		t.Fatalf("PutIn agent: %v", err)
	}
	// Grant agent `use` on httpID.
	if err := env.world.SetTick(things.PersonCaller(env.ownerID), things.TickInput{
		Workspace: eString(env.piWS),
		Thing:     httpID,
		Party:     things.AgentParty(agentID),
		Tick:      "use",
		Gives:     boolPtr(true),
	}); err != nil {
		t.Fatalf("SetTick use on httpID: %v", err)
	}

	agentP := base.WorkerPrincipal(base.SessionId(agentID))
	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(httpID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, fmt.Errorf("agent Get httpID (use): %w", err)
		}
		defer ref.Release()
		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(ref) == "connected"
		}, "httpID did not connect for agent"); err != nil {
			return nil, fmt.Errorf("%w: %s", err, readMemberStatusDebug(ref))
		}
		if _, err := ref.Call("call", delta.JsonObjectOf("tool", "echo", "arguments", delta.JsonObjectOf("text", "agent")), ctx); err != nil {
			return nil, fmt.Errorf("agent use call echo: %w", err)
		}
		if _, err := ref.Call("reconnect", nil, ctx); err == nil {
			return nil, errors.New("agent with only 'use' must be refused reconnect ('edit' tick)")
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: agentP}); err != nil {
		t.Fatal(err)
	}

	guestID, err := env.world.CreatePerson("Guest", things.ManualSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson: %v", err)
	}
	if err := env.world.PutIn(things.PersonCaller(env.ownerID), env.piWS, things.PersonParty(guestID), things.ManualSource()); err != nil {
		t.Fatalf("PutIn guest: %v", err)
	}
	if err := env.world.SetTick(things.PersonCaller(env.ownerID), things.TickInput{
		Workspace: env.piWS,
		Thing:     httpID,
		Party:     things.PersonParty(guestID),
		Tick:      "read",
		Gives:     boolPtr(true),
	}); err != nil {
		t.Fatalf("grant read tick: %v", err)
	}
	guestP := base.PersonPrincipal(base.PersonId(guestID), "Guest", "signin-guest")
	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(httpID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, fmt.Errorf("guest Get httpID (read): %w", err)
		}
		defer ref.Release()
		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(ref) == "connected"
		}, "guest with read must read status"); err != nil {
			return nil, fmt.Errorf("%w: %s", err, readMemberStatusDebug(ref))
		}
		if _, err := ref.Call("call", delta.JsonObjectOf("tool", "echo", "arguments", delta.JsonObjectOf("text", "no")), ctx); err == nil {
			return nil, errors.New("guest with read-only must be refused call")
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: guestP}); err != nil {
		t.Fatal(err)
	}

	// Revoke guest's default `use` on ThisDevice -> stdio is refused (`stdioNeedsDevice`).
	if err := env.world.SetTick(things.PersonCaller(env.ownerID), things.TickInput{
		Workspace: env.piWS,
		Thing:     env.thisDeviceID,
		Party:     things.PersonParty(guestID),
		Tick:      "use",
		Gives:     boolPtr(false),
	}); err != nil {
		t.Fatalf("revoke guest ThisDevice use: %v", err)
	}
	if err := checkTransport(env.world, base.WorkspaceId(env.piWS), McpTransport{Kind: "stdio", Command: exe, Args: stdioArgs}, things.PersonCaller(guestID)); err == nil {
		t.Fatalf("expected non-owner without ThisDevice 'use' to be refused stdio transport")
	}

	// Guest with `edit` on an HTTP server but without `use` on ThisDevice is refused switching to stdio.
	guestHTTPID := env.makeMCPServerAsOwner(t, "guest-http", map[string]any{"kind": "http", "url": httpSrv.URL()})
	if err := env.world.SetTick(things.PersonCaller(env.ownerID), things.TickInput{
		Workspace: env.piWS,
		Thing:     guestHTTPID,
		Party:     things.PersonParty(guestID),
		Tick:      "edit",
		Gives:     boolPtr(true),
	}); err != nil {
		t.Fatalf("grant guest edit on guestHTTPID: %v", err)
	}
	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(guestHTTPID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer ref.Release()
		if _, setErr := ref.Call("setTransport", delta.JsonObjectOf(
			"transport", delta.JsonObjectOf("kind", "stdio", "command", exe, "args", stringsToAny(stdioArgs)),
		), ctx); setErr == nil {
			return nil, errors.New("expected guest without ThisDevice 'use' to be refused setTransport to stdio")
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: guestP}); err != nil {
		t.Fatal(err)
	}

	// Grant guest `use` on ThisDevice -> switching to stdio now succeeds!
	if err := env.world.SetTick(things.PersonCaller(env.ownerID), things.TickInput{
		Workspace: env.piWS,
		Thing:     env.thisDeviceID,
		Party:     things.PersonParty(guestID),
		Tick:      "use",
		Gives:     boolPtr(true),
	}); err != nil {
		t.Fatalf("grant ThisDevice use: %v", err)
	}
	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(guestHTTPID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer ref.Release()
		if _, setErr := ref.Call("setTransport", delta.JsonObjectOf(
			"transport", delta.JsonObjectOf("kind", "stdio", "command", exe, "args", []any{"--pig-roam-test-mcp-stdio"}),
		), ctx); setErr != nil {
			return nil, fmt.Errorf("expected guest WITH ThisDevice 'use' to succeed setTransport to stdio: %w", setErr)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: guestP}); err != nil {
		t.Fatal(err)
	}

	// 6. Last-holder cleanup (UnlinkThing + JobRunner.RunPending clears McpStore).
	if _, err := env.world.UnlinkThing(things.PersonCaller(env.ownerID), env.piWS, flakyID, ""); err != nil {
		t.Fatalf("UnlinkThing(flakyID): %v", err)
	}
	if err := env.runner.RunPending(ctx); err != nil {
		t.Fatalf("RunPending: %v", err)
	}
	storeRef, err := env.host.Get(ctx, McpStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	idsRaw, err := storeRef.Call("ids", delta.NewJsonObject(0), ctx)
	storeRef.Release()
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(asStringSlice(idsRaw), flakyID) {
		t.Fatalf("expected retired thing %q to be deleted from McpStore ids=%v", flakyID, idsRaw)
	}

	// 7. Server reload keeps persisted httpID and reconnects automatically.
	env.reload(t)
	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(httpID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer ref.Release()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && readMemberStatusKind(ref) != "connected" {
			time.Sleep(15 * time.Millisecond)
		}
		if readMemberStatusKind(ref) != "connected" {
			return nil, errors.New("expected persisted httpID to reconnect after reload")
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ownerP}); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(missingFolder)
}

func eString(s string) string { return s }

type testSourceWatcher struct {
	mu      sync.Mutex
	val     any
	nextID  int
	watches map[int]func(any)
}

func newTestSourceWatcher(initial any) *testSourceWatcher {
	return &testSourceWatcher{
		val:     initial,
		watches: make(map[int]func(any)),
	}
}

func (w *testSourceWatcher) Value() any {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.val
}

func (w *testSourceWatcher) Watch(_ context.Context, onChange func(any)) (func(), error) {
	w.mu.Lock()
	w.nextID++
	id := w.nextID
	w.watches[id] = onChange
	w.mu.Unlock()
	return func() {
		w.mu.Lock()
		delete(w.watches, id)
		w.mu.Unlock()
	}, nil
}

func (w *testSourceWatcher) Set(v any) {
	w.mu.Lock()
	w.val = v
	cbs := make([]func(any), 0, len(w.watches))
	for _, cb := range w.watches {
		cbs = append(cbs, cb)
	}
	w.mu.Unlock()
	for _, cb := range cbs {
		cb(v)
	}
}

// Ports apps/p4/plugins/mcp/test/source.test.ts.
func TestMcpSignInSourcesIntegration(t *testing.T) {
	ctx := context.Background()
	router := newFakeFetchRouter()
	srvA := newFakeHTTPMCPServer(t, fakeHTTPMCPOpts{
		Router:        router,
		ExpectedToken: "src-tok-1",
	})
	srvB := newFakeHTTPMCPServer(t, fakeHTTPMCPOpts{
		Router:        router,
		ExpectedToken: "src-tok-2",
	})

	var stateMu sync.Mutex
	curTokenA := "src-tok-1"
	curURLA := srvA.URL()
	curTokenB := ""
	curURLB := srvB.URL()
	changesA := newTestSourceWatcher(0)
	changesB := newTestSourceWatcher(0)

	// Dynamically controlled contribution table so we can remove source-a later.
	var srcFacetMu sync.Mutex
	includeA := true

	sourcePluginAFacet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		srcFacetMu.Lock()
		withA := includeA
		srcFacetMu.Unlock()
		var entries []McpSignInSource
		if withA {
			entries = append(entries, McpSignInSource{
				Source:    "plugin.a.cloud",
				Maker:     "plugin.a",
				Label:     contracts.MessageData{Namespace: "plugin.a", Key: "cloudLabel"},
				SignedOut: contracts.MessageData{Namespace: "plugin.a", Key: "signedOut"},
				URL: func() (string, bool) {
					stateMu.Lock()
					defer stateMu.Unlock()
					return curURLA, curURLA != ""
				},
				Token: func(_ context.Context) (string, bool, error) {
					stateMu.Lock()
					defer stateMu.Unlock()
					return curTokenA, curTokenA != "", nil
				},
				Changes: changesA,
			})
		}
		entries = append(entries, McpSignInSource{
			Source:    "plugin.a.other",
			Maker:     "plugin.a",
			Label:     contracts.MessageData{Namespace: "plugin.a", Key: "otherLabel"},
			SignedOut: contracts.MessageData{Namespace: "plugin.a", Key: "signedOut"},
			URL: func() (string, bool) {
				stateMu.Lock()
				defer stateMu.Unlock()
				return curURLB, curURLB != ""
			},
			Token: func(_ context.Context) (string, bool, error) {
				stateMu.Lock()
				defer stateMu.Unlock()
				return curTokenB, curTokenB != "", nil
			},
			Changes: changesB,
		})
		return self.Contribute(base.EraseRegistry(McpSignInSourcesRegistry), entries)
	})

	env := newMcpFullTestEnv(t, ServerFacetOptions{
		ConnectionOptions: ConnectionOptions{HTTPFetch: router},
		SignInFlowOptions: SignInFlowOptions{Fetch: router},
	}, host.HostFacet{
		Name:  "plugin.a",
		Facet: sourcePluginAFacet,
	})
	ownerP := env.ownerPrincipal()
	shortTimeout := 3 * time.Second

	// Non-plugin maker (person) refused making sourced server.
	if _, err := env.world.MakeThing(things.PersonCaller(env.ownerID), env.piWS, McpServerKind.Name, "bad-sourced", map[string]any{
		"transport": map[string]any{"kind": "http", "url": srvA.URL()},
		"source":    "plugin.a.cloud",
		"byPerson":  env.ownerID,
	}, things.Without{}, false); err == nil {
		t.Fatalf("expected person maker for sourced MCP server to be refused")
	}

	// Non-matching plugin name refused (`plugin.other` cannot make `plugin.a.cloud`).
	if _, err := env.world.MakeThing(things.ServerCaller(), env.piWS, McpServerKind.Name, "wrong-plugin-sourced", map[string]any{
		"transport": map[string]any{"kind": "http", "url": srvA.URL()},
		"source":    "plugin.a.cloud",
		"by":        map[string]any{"kind": "plugin", "plugin": "plugin.other"},
	}, things.Without{}, false); err == nil {
		t.Fatalf("expected wrong plugin maker for sourced MCP server to be refused")
	}

	// Correct maker plugin (`plugin.a`) makes sourced server.
	sourcedID, err := env.world.MakeThing(things.ServerCaller(), env.piWS, McpServerKind.Name, "cloud-mcp", map[string]any{
		"transport": map[string]any{"kind": "http", "url": srvA.URL()},
		"source":    "plugin.a.cloud",
		"by":        map[string]any{"kind": "plugin", "plugin": "plugin.a"},
	}, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing sourced: %v", err)
	}
	if err := env.world.SetTick(things.PersonCaller(env.ownerID), things.TickInput{
		Workspace: env.piWS,
		Thing:     sourcedID,
		Party:     things.PersonParty(env.ownerID),
		Tick:      "edit",
		Gives:     boolPtr(true),
	}); err != nil {
		t.Fatalf("grant edit on sourcedID: %v", err)
	}

	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		ref, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(sourcedID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, fmt.Errorf("Get sourcedID: %w", err)
		}
		defer ref.Release()

		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(ref) == "connected"
		}, "expected sourced MCP server to connect with tokenA"); err != nil {
			return nil, fmt.Errorf("%w (%s)", err, readMemberStatusDebug(ref))
		}
		if !slices.Contains(srvA.AuthHeaders(), "Bearer src-tok-1") {
			return nil, fmt.Errorf("expected Bearer src-tok-1, got %v", srvA.AuthHeaders())
		}

		// Owner cannot call setTransport/startSignIn/keep/dropSignIn on sourced server (`sourceFixed`).
		if _, err := ref.Call("setTransport", delta.JsonObjectOf(
			"transport", delta.JsonObjectOf("kind", "http", "url", srvB.URL()),
		), ctx); err == nil {
			return nil, errors.New("expected setTransport on sourced server to be refused")
		}
		if _, err := ref.Call("startSignIn", delta.JsonObjectOf("browserOrigin", "https://app.example"), ctx); err == nil {
			return nil, errors.New("expected startSignIn on sourced server to be refused")
		}
		if _, err := ref.Call("dropSignIn", nil, ctx); err == nil {
			return nil, errors.New("expected dropSignIn on sourced server to be refused")
		}

		// Sign out via empty token -> drops connected state; restore new token -> reconnects with new bearer.
		stateMu.Lock()
		curTokenA = ""
		stateMu.Unlock()
		changesA.Set(1)
		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(ref) == "signIn"
		}, "expected signed-out source to put status in signIn"); err != nil {
			return nil, fmt.Errorf("%w (%s)", err, readMemberStatusDebug(ref))
		}

		srvA.SetExpectedToken("src-tok-rotated")
		stateMu.Lock()
		curTokenA = "src-tok-rotated"
		stateMu.Unlock()
		changesA.Set(2)
		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(ref) == "connected"
		}, "expected rotated source token to reconnect"); err != nil {
			return nil, fmt.Errorf("%w (%s)", err, readMemberStatusDebug(ref))
		}
		if !slices.Contains(srvA.AuthHeaders(), "Bearer src-tok-rotated") {
			return nil, fmt.Errorf("expected Bearer src-tok-rotated, got %v", srvA.AuthHeaders())
		}

		// Move address from srvA -> srvB while signed out (curTokenA="") BEFORE issuing srvB's token:
		// srvB must NOT receive srvA's old token ("Bearer src-tok-rotated")!
		stateMu.Lock()
		curURLA = srvB.URL()
		curTokenA = ""
		stateMu.Unlock()
		changesA.Set(3)
		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(ref) == "signIn"
		}, "expected moved address with empty token to land in signIn without leaking old token"); err != nil {
			return nil, fmt.Errorf("%w (%s)", err, readMemberStatusDebug(ref))
		}
		for _, hdr := range srvB.AuthHeaders() {
			if strings.Contains(hdr, "src-tok-rotated") {
				return nil, fmt.Errorf("SECURITY BUG: old URL token leaked to new URL srvB: %q", hdr)
			}
		}

		// Update token to srvB's expected token -> connects cleanly!
		stateMu.Lock()
		curTokenA = "src-tok-2"
		stateMu.Unlock()
		changesA.Set(4)
		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(ref) == "connected"
		}, "expected sourced server to connect to moved URL after fresh token"); err != nil {
			return nil, fmt.Errorf("%w (%s)", err, readMemberStatusDebug(ref))
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ownerP}); err != nil {
		t.Fatal(err)
	}
}
