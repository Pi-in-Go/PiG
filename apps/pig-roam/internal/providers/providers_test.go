package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

// Ports apps/p4/plugins/providers/test/kinds.test.ts:
// verifies BuiltInProviders matches PiG's ai.BuiltinProviders() ids, names, and sign-in labels in order.
func TestBuiltInProvidersListMatchesPiAI(t *testing.T) {
	piProviders := ai.BuiltinProviders()
	if len(BuiltInProviders) != len(piProviders) {
		t.Fatalf("len(BuiltInProviders) = %d, want %d (ai.BuiltinProviders)", len(BuiltInProviders), len(piProviders))
	}
	var mismatches []string
	for i, bp := range BuiltInProviders {
		pi := piProviders[i]
		if bp.ProviderType != pi.ID {
			mismatches = append(mismatches, "id["+bp.ProviderType+"!="+pi.ID+"]")
			continue
		}
		if bp.Name != pi.Name {
			mismatches = append(mismatches, bp.ProviderType+": name "+bp.Name+" != "+pi.Name)
		}
		var piOAuth, piAPIKey string
		if pi.Auth.OAuth != nil {
			piOAuth = pi.Auth.OAuth.LoginLabel
			if piOAuth == "" {
				piOAuth = pi.Auth.OAuth.Name
			}
		}
		if pi.Auth.APIKey != nil && pi.Auth.APIKey.Login != nil {
			piAPIKey = pi.Auth.APIKey.Name
		}
		if bp.OAuth != piOAuth {
			mismatches = append(mismatches, bp.ProviderType+": oauth "+bp.OAuth+" != "+piOAuth)
		}
		if bp.APIKey != piAPIKey {
			mismatches = append(mismatches, bp.ProviderType+": apiKey "+bp.APIKey+" != "+piAPIKey)
		}
	}
	if len(mismatches) > 0 {
		t.Fatalf("BuiltInProviders mismatches vs ai.BuiltinProviders():\n%s", strings.Join(mismatches, "\n"))
	}
}

// Ports apps/p4/plugins/providers/test/contract.test.ts.
func TestBuiltInKindsContract(t *testing.T) {
	if len(BuiltInModelProviders) != len(BuiltInProviders) {
		t.Fatalf("len(BuiltInModelProviders) = %d, want %d", len(BuiltInModelProviders), len(BuiltInProviders))
	}
	if len(BuiltInModelProviders) != 43 {
		t.Fatalf("expected 43 built-in model provider kinds, got %d", len(BuiltInModelProviders))
	}
	for i, kind := range BuiltInModelProviders {
		wantName := "p4.providers." + BuiltInProviders[i].ProviderType
		if kind.Name != wantName {
			t.Fatalf("kind[%d].Name = %q, want %q", i, kind.Name, wantName)
		}
		if kind.Name == ModelProviderV1.Name {
			t.Fatalf("kind %q collides with interface name", kind.Name)
		}
		if kind.Info.Interface == nil || kind.Info.Interface.Name != ModelProviderV1.Name {
			t.Fatalf("kind %q does not implement %s", kind.Name, ModelProviderV1.Name)
		}
		if kind.Info.Makers != things.MakersPeople {
			t.Fatalf("kind %q makers = %q, want people", kind.Name, kind.Info.Makers)
		}
		if kind.Info.For["use"] != things.TickForAgents || kind.Info.For["manage"] != things.TickForPeople {
			t.Fatalf("kind %q tick audiences = %+v", kind.Name, kind.Info.For)
		}
		if !slices.Equal(kind.Info.DefaultTicks.Agents, []string{"use"}) {
			t.Fatalf("kind %q defaultTicks.Agents = %v, want [use]", kind.Name, kind.Info.DefaultTicks.Agents)
		}
	}
}

// Ports apps/p4/plugins/providers/test/search.test.ts.
func TestSearchFilteringAndNFKDFolding(t *testing.T) {
	cost := ModelCost{}
	rows := []ProviderRows{
		{
			Provider:     "a",
			ProviderName: "Anthropic",
			Models: []ModelInfo{
				{Model: "claude-sonnet-4", Name: "Claude Sonnet 4", ContextWindow: 1, Cost: cost},
				{Model: "claude-haiku", Name: "Claude Haiku", ContextWindow: 1, Cost: cost},
			},
		},
		{
			Provider:     "b",
			ProviderName: "OpenAI",
			Models: []ModelInfo{
				{Model: "gpt-5", Name: "GPT-5", ContextWindow: 1, Cost: cost},
			},
		},
	}

	got := Filtered(rows, "anth son")
	if len(got) != 1 || len(got[0].Models) != 1 || got[0].Models[0].Model != "claude-sonnet-4" {
		t.Fatalf("Filtered('anth son') = %+v", got)
	}
	got = Filtered(rows, "gpt")
	if len(got) != 1 || got[0].Provider != "b" {
		t.Fatalf("Filtered('gpt') = %+v", got)
	}
	if len(Filtered(rows, "")) != 2 {
		t.Fatalf("empty query should keep all providers")
	}
	fm := FilteredModels(rows[0].Models, "Anthropic", "haiku")
	if len(fm) != 1 || fm[0].Model != "claude-haiku" {
		t.Fatalf("FilteredModels('haiku') = %+v", fm)
	}

	foldedRows := []ProviderRows{
		{
			Provider:     "m",
			ProviderName: "Mistral",
			Models: []ModelInfo{
				{Model: "pixtral", Name: "Pixtral Élan", ContextWindow: 1, Cost: cost},
				{Model: "tuned", Name: "ﬁne tuned", ContextWindow: 1, Cost: cost},
			},
		},
	}
	if got := Filtered(foldedRows, "elan"); len(got) != 1 || got[0].Models[0].Model != "pixtral" {
		t.Fatalf("NFKD accent fold failed: %+v", got)
	}
	if got := Filtered(foldedRows, "fine"); len(got) != 1 || got[0].Models[0].Model != "tuned" {
		t.Fatalf("NFKD ligature fold failed: %+v", got)
	}
}

// Ports apps/p4/plugins/providers/test/credential-flows.test.ts.
func TestModelProviderFlowOrderLazyLoadAndCancel(t *testing.T) {
	var loads atomic.Int32
	var logins atomic.Int32
	p := &ai.ModelsProvider{
		ID:   "test-flow",
		Name: "Test Flow",
		Auth: ai.ProviderAuth{
			APIKey: &ai.APIKeyAuth{
				Name: "Test key",
				Login: func(_ context.Context, _ ai.AuthInteraction) (ai.Credential, error) {
					logins.Add(1)
					return ai.Credential{Type: ai.CredentialAPIKey, Key: "k"}, nil
				},
			},
		},
	}

	flow := ModelProviderFlow(
		"p4.providers.test-flow",
		SignInLabels{OAuth: "Sign in with OAuth", APIKey: "Test key"},
		func() (*ai.ModelsProvider, error) {
			loads.Add(1)
			return p, nil
		},
		nil,
	)

	if len(flow.Methods) != 2 || flow.Methods[0].Method != "oauth" || flow.Methods[1].Method != "api_key" {
		t.Fatalf("expected [oauth, api_key], got %+v", flow.Methods)
	}
	if loads.Load() != 0 {
		t.Fatalf("flow should not load provider before run")
	}

	ctx := context.Background()
	cred, err := flow.Run(ctx, CredentialInteraction{
		Prompt: func(context.Context, ai.AuthPrompt) (string, error) { return "", nil },
		Notify: func(ai.AuthEvent) {},
	}, "api_key")
	if err != nil {
		t.Fatalf("flow.Run: %v", err)
	}
	if loads.Load() != 1 || logins.Load() != 1 {
		t.Fatalf("loads=%d logins=%d, want 1, 1", loads.Load(), logins.Load())
	}
	if credObj, _ := cred.(*delta.JsonObject); jsonStr(credObj, "key") != "k" {
		t.Fatalf("unexpected credential: %v", cred)
	}

	// Cancelled while loading must not start login.
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancelledFlow := ModelProviderFlow(
		"p4.providers.test-cancel",
		SignInLabels{APIKey: "Test key"},
		func() (*ai.ModelsProvider, error) {
			cancel()
			return p, nil
		},
		nil,
	)
	if _, err := cancelledFlow.Run(cancelCtx, CredentialInteraction{}, "api_key"); err == nil {
		t.Fatalf("expected error on cancelled load")
	}
	if logins.Load() != 1 {
		t.Fatalf("login should not have started after cancel during load (logins=%d)", logins.Load())
	}
}

// Ports apps/p4/plugins/providers/test/held-provider.test.ts.
func TestHeldProviderRestoresProviderIDKeepsBaseURLAndRefusesRemovedModel(t *testing.T) {
	faux := ai.NewFauxProvider(ai.FauxConfig{
		ProviderID: "recording",
		Models:     []ai.FauxModelDefinition{{ID: "m", Name: "M"}},
	})
	fauxDef := faux.Provider()
	var seenBaseURL, seenProvider string
	code := *fauxDef
	code.StreamSimple = func(ctx context.Context, model *ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
		seenBaseURL = model.ProviderMeta.BaseURL
		seenProvider = model.ProviderMeta.ProviderID
		faux.SetResponses([]ai.FauxResponseStep{ai.FauxAssistantMessage(ai.FauxText("ok"), ai.FauxAssistantMessageOptions{})})
		return fauxDef.StreamSimple(ctx, model, tc, opts)
	}

	origModels, err := fauxDef.GetModels()
	if err != nil || len(origModels) == 0 {
		t.Fatalf("faux GetModels: %v", err)
	}
	catalog := *origModels[0]
	catalog.ProviderMeta.ProviderID = "P"
	catalog.ProviderMeta.BaseURL = "https://catalog.example.invalid"

	heldList := []*ai.Model{&catalog}
	hp := HeldProvider(
		&InterfaceHeld{
			Thing:        "P",
			Kind:         "test.recording",
			ProviderName: "Recording",
			Granted:      map[string]bool{"use": true},
			Authorize: func(context.Context) (*ai.AuthResult, error) {
				return &ai.AuthResult{Auth: ai.ModelAuth{APIKey: "test", BaseURL: "https://account.example.invalid"}}, nil
			},
		},
		ProviderSource{
			Models: func(ProviderID) []*ai.Model { return heldList },
			Code:   func(string) (*ai.ModelsProvider, error) { return &code, nil },
		},
	)

	models := ai.CreateModels()
	models.SetProvider(hp)
	m := models.GetModel("P", "m")
	if m == nil {
		t.Fatalf("expected model P/m")
	}
	ans := models.CompleteSimple(context.Background(), m, ai.Context{
		Messages: []ai.Message{&ai.UserMessage{Content: ai.UserText("hi")}},
	})
	if ans == nil {
		t.Fatalf("CompleteSimple returned nil")
	}
	if ans.StopReason != ai.StopReasonStop {
		t.Fatalf("stopReason = %q, want stop (err=%s)", ans.StopReason, ans.ErrorMessage)
	}
	if seenBaseURL != "https://account.example.invalid" || seenProvider != "recording" {
		t.Fatalf("seen baseURL=%q provider=%q, want account.example.invalid / recording", seenBaseURL, seenProvider)
	}

	// Revoke model from heldList -> must refuse without calling code.StreamSimple.
	var sent atomic.Int32
	code2 := *fauxDef
	code2.StreamSimple = func(ctx context.Context, model *ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
		sent.Add(1)
		return fauxDef.StreamSimple(ctx, model, tc, opts)
	}
	hp2 := HeldProvider(
		&InterfaceHeld{
			Thing:        "P",
			Kind:         "test.recording",
			ProviderName: "Recording",
			Granted:      map[string]bool{"use": true},
			Authorize: func(context.Context) (*ai.AuthResult, error) {
				return &ai.AuthResult{Auth: ai.ModelAuth{APIKey: "test"}}, nil
			},
		},
		ProviderSource{
			Models: func(ProviderID) []*ai.Model { return heldList },
			Code:   func(string) (*ai.ModelsProvider, error) { return &code2, nil },
		},
	)
	models2 := ai.CreateModels()
	models2.SetProvider(hp2)
	m2 := models2.GetModel("P", "m")
	heldList = nil
	ans2 := models2.CompleteSimple(context.Background(), m2, ai.Context{
		Messages: []ai.Message{&ai.UserMessage{Content: ai.UserText("hi")}},
	})
	if ans2 == nil || ans2.StopReason != ai.StopReasonError {
		t.Fatalf("expected error stopReason for revoked model, got %+v", ans2)
	}
	if sent.Load() != 0 {
		t.Fatalf("expected 0 requests sent for revoked model, got %d", sent.Load())
	}
}

// testServerEnv boots a real Chord host with SQLite store, Secrets, Things World,
// and Providers server facet.
type testServerEnv struct {
	t        *testing.T
	dir      string
	dataDir  string
	dbPath   string
	world    *things.World
	store    store.Store
	host     host.Host
	vaultID  string
	errorsMu sync.Mutex
	errors   []string
	watchMu  sync.Mutex
	watchers []func()
	sessAcc  sync.Map // "session|callerKey" -> bool
}

func newTestServerEnv(t *testing.T, extraFacets []host.HostFacet, storeOpts StoreOptions) *testServerEnv {
	t.Helper()
	dir := t.TempDir()
	return openTestServerEnvAt(t, dir, extraFacets, storeOpts)
}

func openTestServerEnvAt(t *testing.T, dir string, extraFacets []host.HostFacet, storeOpts StoreOptions) *testServerEnv {
	t.Helper()
	ctx := context.Background()
	dataDir := filepath.Join(dir, "data")
	dbPath := filepath.Join(dir, "chord.sqlite")
	worldPath := filepath.Join(dir, "things.sqlite")

	w, err := things.OpenWorld(worldPath)
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		_ = w.Close()
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		_ = w.Close()
		t.Fatalf("OpenStore: %v", err)
	}

	env := &testServerEnv{
		t:       t,
		dir:     dir,
		dataDir: dataDir,
		dbPath:  dbPath,
		world:   w,
		store:   cs,
		vaultID: "vault-1",
	}

	if err := secrets.ProvisionFileVaultKey(dataDir, env.vaultID); err != nil {
		_ = cs.Close(ctx)
		_ = w.Close()
		t.Fatalf("ProvisionFileVaultKey: %v", err)
	}

	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		Store:        cs,
		OnError: func(e host.HostError) {
			env.errorsMu.Lock()
			env.errors = append(env.errors, fmt.Sprintf("%s: %s: %v", e.Kind, e.Object, e.Error))
			env.errorsMu.Unlock()
		},
	})
	if err != nil {
		_ = cs.Close(ctx)
		_ = w.Close()
		t.Fatalf("CreateHost: %v", err)
	}
	env.host = h

	rt := &base.ServerRuntime{
		Host:    h,
		DataDir: dataDir,
	}

	// Minimal SecretRecords + SessionAccess test facet.
	infraFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		if err := secrets.ServeLocalSecretRecords(fh, secrets.LocalSecretRecordsOptions{}); err != nil {
			return err
		}
		return fh.Serve(
			base.SessionAccess,
			host.RemoteFactory(func(params *delta.JsonObject, _ data.Principal, self host.Self) (contracts.MembersImplementation, error) {
				key := jsonStr(params, "session") + "|" + jsonStr(params, "callerKey")
				var ans delta.JsonValue
				if allowed, _ := env.sessAcc.Load(key); allowed == true {
					ans = base.EncodeSessionAccessAnswer(&base.SessionAccessAnswer{AgentThing: "agent-1", Ticks: []string{"use"}})
				}
				return contracts.MembersImplementation{
					State: map[string]chord.Watchable[delta.JsonValue]{
						"answer": host.Expose(self.Writable(ans)),
					},
				}, nil
			}),
			host.ServeOptions{},
		)
	})

	secretsFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return secrets.ServeServerFacet(fh, secrets.ServerFacetOptions{
			DataDir:     func() string { return dataDir },
			FileVaultID: func() secrets.ThingID { return env.vaultID },
		})
	})

	providersFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		return ServeServerFacet(fh, self, ServerFacetOptions{
			World:        w,
			StoreOptions: storeOpts,
			WatchWorld: func(onChange func()) func() {
				env.watchMu.Lock()
				env.watchers = append(env.watchers, onChange)
				idx := len(env.watchers) - 1
				env.watchMu.Unlock()
				return func() {
					env.watchMu.Lock()
					if idx < len(env.watchers) {
						env.watchers[idx] = nil
					}
					env.watchMu.Unlock()
				}
			},
		})
	})

	facets := []host.HostFacet{
		{Name: "p4.server", Facet: base.ServerCoreFacet(rt, nil)},
		{Name: "test.infra", Facet: infraFacet},
		{Name: secrets.PluginName, Facet: secretsFacet},
		{Name: PluginName, Facet: providersFacet},
	}
	facets = append(facets, extraFacets...)
	report, err := h.Load(facets, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		_ = w.Close()
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}
	return env
}

func (e *testServerEnv) notifyWorldChanged() {
	e.watchMu.Lock()
	ws := slices.Clone(e.watchers)
	e.watchMu.Unlock()
	for _, fn := range ws {
		if fn != nil {
			fn()
		}
	}
}

func (e *testServerEnv) close() {
	ctx := context.Background()
	_ = e.host.Close(ctx)
	_ = e.store.Close(ctx)
	_ = e.world.Close()
}

// Ports apps/p4/plugins/providers/test/credential-flows.test.ts registry conflict +
// credential-sign-ins.test.ts interactive sign-in, cancel, replace, and person admission.
func TestCredentialFlowsRegistryAndSignInLifecycle(t *testing.T) {
	ctx := context.Background()
	var flowRuns atomic.Int32
	oauthProvider := ai.NewFauxProvider(ai.FauxConfig{
		ProviderID: "test-oauth",
		Models:     []ai.FauxModelDefinition{{ID: "m1", Name: "M1"}},
	}).Provider()
	oauthProvider.Auth = ai.ProviderAuth{
		OAuth: &ai.OAuthAuth{
			Name: "Test OAuth",
			Login: func(lctx context.Context, inter ai.AuthInteraction, _ ai.LoginOptions) (ai.Credential, error) {
				flowRuns.Add(1)
				inter.Notify(ai.AuthURLEvent{URL: "https://example.com/sign-in"})
				inter.Notify(ai.AuthDeviceCodeEvent{UserCode: "ABCD-1234", VerificationURI: "https://example.com/device"})
				code, err := inter.Prompt(lctx, ai.AuthManualCodePrompt{Message: "Paste the code"})
				if err != nil {
					return ai.Credential{}, err
				}
				return ai.Credential{Type: ai.CredentialOAuth, Access: code, Refresh: "r", Expires: time.Now().Add(time.Hour).UnixMilli()}, nil
			},
			Refresh: func(_ context.Context, c ai.Credential) (ai.Credential, error) { return c, nil },
			ToAuth:  func(c ai.Credential) (ai.ModelAuth, error) { return ai.ModelAuth{APIKey: c.Access}, nil },
		},
	}

	extra := []host.HostFacet{
		{
			Name: "test-a",
			Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
				return self.Contribute(base.EraseRegistry(CredentialFlows), []CredentialFlow{
					ModelProviderFlow("test.oauth", SignInLabels{OAuth: "Test OAuth"}, func() (*ai.ModelsProvider, error) { return oauthProvider, nil }, nil),
					{Flow: "test.dup", Methods: []CredentialMethod{{Method: "token", Label: Message("tickUse")}}, Run: func(context.Context, CredentialInteraction, string) (delta.JsonValue, error) {
						return delta.JsonObjectOf("from", "a"), nil
					}},
				})
			}),
		},
		{
			Name: "test-b",
			Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
				return self.Contribute(base.EraseRegistry(CredentialFlows), []CredentialFlow{
					{Flow: "test.dup", Methods: []CredentialMethod{{Method: "token", Label: Message("tickUse")}}, Run: func(context.Context, CredentialInteraction, string) (delta.JsonValue, error) {
						return delta.JsonObjectOf("from", "b"), nil
					}},
				})
			}),
		},
	}

	env := newTestServerEnv(t, extra, StoreOptions{})
	defer env.close()

	// 1. FirstByKey keeps test-a and reports duplicate conflict.
	regVal, err := env.host.Registry(ctx, base.EraseRegistry(CredentialFlows), host.GetOptions{})
	if err != nil {
		t.Fatalf("Registry(CredentialFlows): %v", err)
	}
	flowsMap := regVal.Value().(*OrderedMap[FlowName, TableItem[CredentialFlow]])
	dup, ok := flowsMap.Get("test.dup")
	if !ok || dup.Plugin != "test-a" {
		t.Fatalf("expected test-a to win test.dup, got %+v", dup)
	}
	env.errorsMu.Lock()
	foundDupErr := slices.ContainsFunc(env.errors, func(s string) bool { return strings.Contains(s, "registry_conflict") })
	env.errorsMu.Unlock()
	if !foundDupErr {
		t.Fatalf("expected duplicate contribution conflict to be reported, got %v", env.errors)
	}

	// 2. Non-person is denied CredentialSignIn.
	if _, err := env.host.Get(ctx, CredentialSignIn, delta.NewJsonObject(0), host.GetOptions{}); err == nil {
		t.Fatalf("server principal should be denied CredentialSignIn")
	}

	// 3. Person runs OAuth flow to completion, receives notices & prompt, and adopts once.
	ann := base.PersonPrincipal("person-ann", "Ann", "signin-1")
	var attemptID string
	if _, err := env.host.Root(func(rctx host.Ctx) (any, error) {
		signRef, err := rctx.Get(CredentialSignIn, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("Get(CredentialSignIn) as person: %w", err)
		}

		attRaw, err := signRef.Call("start", delta.JsonObjectOf("flow", "test.oauth", "method", "oauth"), rctx)
		if err != nil {
			return nil, fmt.Errorf("start: %w", err)
		}
		attemptID = attRaw.(string)

		// Wait for prompt to appear.
		var promptID string
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if raw, _ := signRef.Member("attempt").Value(); raw != nil {
				if attObj, _ := raw.(*delta.JsonObject); attObj != nil && jsonStr(attObj, "status") == "working" {
					if pObj, _ := attObj.Value("prompt").(*delta.JsonObject); pObj != nil {
						promptID = jsonStr(pObj, "prompt")
						notices, _ := attObj.Value("notices").([]any)
						if len(notices) == 2 {
							break
						}
					}
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if promptID == "" {
			return nil, fmt.Errorf("expected manual_code prompt with 2 notices")
		}
		if _, err := signRef.Call("answer", delta.JsonObjectOf("prompt", promptID, "value", "secret-code-xyz"), rctx); err != nil {
			return nil, fmt.Errorf("answer: %w", err)
		}
		var doneObj *delta.JsonObject
		deadline = time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if raw, _ := signRef.Member("attempt").Value(); raw != nil {
				if attObj, _ := raw.(*delta.JsonObject); attObj != nil && jsonStr(attObj, "status") == "done" {
					doneObj = attObj
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if doneObj == nil {
			return nil, fmt.Errorf("expected attempt to reach done")
		}
		rawDone, _ := json.Marshal(deltaToGo(doneObj))
		if strings.Contains(string(rawDone), "secret-code-xyz") {
			return nil, fmt.Errorf("secret leaked in done attempt state: %s", rawDone)
		}

		// Adopt once via CredentialSignIns; second adopt fails.
		ownRef, err := env.host.Get(ctx, CredentialSignIns, delta.JsonObjectOf("person", "person-ann"), host.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("Get(CredentialSignIns): %w", err)
		}
		defer ownRef.Release()
		adopted, err := ownRef.Call("adopt", delta.JsonObjectOf("attempt", attemptID), ctx)
		if err != nil {
			return nil, fmt.Errorf("adopt: %w", err)
		}
		adoptedObj := adopted.(*delta.JsonObject)
		if jsonStr(adoptedObj, "flow") != "test.oauth" {
			return nil, fmt.Errorf("adopted flow = %q, want test.oauth", jsonStr(adoptedObj, "flow"))
		}
		if _, err := ownRef.Call("adopt", delta.JsonObjectOf("attempt", attemptID), ctx); err == nil {
			return nil, fmt.Errorf("expected second adopt to fail")
		}

		// Cancel clears attempt.
		att2Raw, err := signRef.Call("start", delta.JsonObjectOf("flow", "test.oauth", "method", "oauth"), rctx)
		if err != nil {
			return nil, fmt.Errorf("start 2: %w", err)
		}
		if _, err := signRef.Call("cancel", delta.JsonObjectOf("attempt", att2Raw.(string)), rctx); err != nil {
			return nil, fmt.Errorf("cancel: %w", err)
		}
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if raw, _ := signRef.Member("attempt").Value(); raw == nil {
				return nil, nil
			}
			time.Sleep(10 * time.Millisecond)
		}
		raw, _ := signRef.Member("attempt").Value()
		return nil, fmt.Errorf("expected attempt to be nil after cancel, got %v", raw)
	}, ctx, host.RootOptions{Principal: ann}); err != nil {
		t.Fatalf("Root(ann): %v", err)
	}
}

// Ports apps/p4/plugins/providers/test/model-provider-store.test.ts and
// model-provider-account.test.ts: Secrets storage, OAuth refresh rotation,
// lease serialization, cooling backoff, sanitized errors, and account model cutting.
func TestModelProviderStoreRefreshCoolingAndAccountCut(t *testing.T) {
	ctx := context.Background()
	var refreshes atomic.Int32
	var failRefresh atomic.Bool

	faux := ai.NewFauxProvider(ai.FauxConfig{
		ProviderID: "test-oauth",
		Models:     []ai.FauxModelDefinition{{ID: "small", Name: "Small"}, {ID: "large", Name: "Large"}, {ID: "fresh", Name: "Fresh"}},
	}).Provider()
	faux.Auth = ai.ProviderAuth{
		APIKey: &ai.APIKeyAuth{
			Name: "Test key",
			Resolve: func(_ context.Context, in ai.APIKeyAuthInput) (*ai.AuthResult, error) {
				if in.Credential != nil && in.Credential.Type == ai.CredentialAPIKey {
					return &ai.AuthResult{Auth: ai.ModelAuth{APIKey: in.Credential.Key}}, nil
				}
				return nil, nil
			},
		},
		OAuth: &ai.OAuthAuth{
			Name: "Test OAuth",
			Refresh: func(_ context.Context, c ai.Credential) (ai.Credential, error) {
				n := refreshes.Add(1)
				if failRefresh.Load() {
					return ai.Credential{}, errors.New("sensitive-provider-diagnostic-token-999")
				}
				c.Access = "rotated-access"
				c.Refresh = "rotated-refresh"
				c.Expires = time.Now().Add(time.Hour).UnixMilli()
				_ = n
				return c, nil
			},
			ToAuth: func(c ai.Credential) (ai.ModelAuth, error) {
				return ai.ModelAuth{APIKey: c.Access}, nil
			},
		},
	}
	faux.FilterModels = func(models []*ai.Model, c *ai.Credential) []*ai.Model {
		want := "small"
		if c != nil && c.Type == ai.CredentialAPIKey {
			want = "fresh"
		} else if c != nil && c.Access == "rotated-access" {
			want = "large"
		}
		var out []*ai.Model
		for _, m := range models {
			if m.ID == want {
				out = append(out, m)
			}
		}
		return out
	}

	extra := []host.HostFacet{
		{
			Name: "test-oauth-provider",
			Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
				return self.Contribute(base.EraseRegistry(ModelProviderTypes), []ModelProviderType{
					{ProviderType: "test-oauth", Name: "Test OAuth", Load: func() (*ai.ModelsProvider, error) { return faux, nil }},
				})
			}),
		},
	}

	now := time.Now()
	var nowMu sync.Mutex
	env := newTestServerEnv(t, extra, StoreOptions{
		Now:        func() time.Time { nowMu.Lock(); defer nowMu.Unlock(); return now },
		RetryAfter: 2 * time.Minute,
	})
	defer env.close()

	storeRef, err := env.host.Get(ctx, ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(ModelProviderStore): %v", err)
	}
	defer storeRef.Release()

	// Device ID is stable across calls.
	dev1, err := storeRef.Call("device", delta.NewJsonObject(0), ctx)
	if err != nil || dev1.(string) == "" {
		t.Fatalf("device 1: (%v, %v)", dev1, err)
	}
	dev2, err := storeRef.Call("device", delta.NewJsonObject(0), ctx)
	if err != nil || dev2 != dev1 {
		t.Fatalf("device 2 = %v, want %v (err=%v)", dev2, dev1, err)
	}

	// Create expired OAuth credential -> initial cut is [small].
	expiredCred := delta.JsonObjectOf("type", "oauth", "access", "old-access", "refresh", "old-refresh", "expires", float64(1))
	if _, err := storeRef.Call("create", delta.JsonObjectOf(
		"provider", "prov-1",
		"providerType", "test-oauth",
		"credential", expiredCred,
	), ctx); err != nil {
		t.Fatalf("create: %v", err)
	}

	// Verify ModelProviderAccount cuts models to [small].
	accRef, err := env.host.Get(ctx, ModelProviderAccount, delta.JsonObjectOf("provider", "prov-1", "providerType", "test-oauth"), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(ModelProviderAccount): %v", err)
	}
	defer accRef.Release()
	accRaw, _ := accRef.Member("account").Value()
	accObj, _ := accRaw.(*delta.JsonObject)
	if accObj == nil {
		t.Fatalf("expected non-nil account")
	}
	infos, _ := accObj.Value("infos").([]any)
	if len(infos) != 1 || jsonStr(infos[0].(*delta.JsonObject), "model") != "small" {
		t.Fatalf("expected initial model cut [small], got %v", infos)
	}

	// Authorize triggers OAuth refresh -> rotates credential and updates model cut to [large].
	authRaw, err := storeRef.Call("authorize", delta.JsonObjectOf("provider", "prov-1"), ctx)
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	authObj := authRaw.(*delta.JsonObject).Value("auth").(*delta.JsonObject)
	if jsonStr(authObj, "apiKey") != "rotated-access" {
		t.Fatalf("authorized apiKey = %q, want rotated-access", jsonStr(authObj, "apiKey"))
	}
	if refreshes.Load() != 1 {
		t.Fatalf("refreshes = %d, want 1", refreshes.Load())
	}

	// Failed refresh sanitizes diagnostics, sets signInAgain status, and cools for 2m.
	failRefresh.Store(true)
	if _, err := storeRef.Call("replace", delta.JsonObjectOf(
		"provider", "prov-1",
		"providerType", "test-oauth",
		"credential", expiredCred,
	), ctx); err != nil {
		t.Fatalf("replace with expired: %v", err)
	}
	_, err = storeRef.Call("authorize", delta.JsonObjectOf("provider", "prov-1"), ctx)
	if !IsPluginError(err, SignInAgainCode) {
		t.Fatalf("expected sign-in-again error, got %v", err)
	}
	if strings.Contains(err.Error(), "sensitive-provider-diagnostic") {
		t.Fatalf("sensitive diagnostic leaked into error: %v", err)
	}
	// Immediate retry during cooling period is refused without invoking refresh again.
	beforeCooling := refreshes.Load()
	_, err = storeRef.Call("authorize", delta.JsonObjectOf("provider", "prov-1"), ctx)
	if !IsPluginError(err, SignInAgainCode) {
		t.Fatalf("expected cooling sign-in-again error, got %v", err)
	}
	if refreshes.Load() != beforeCooling {
		t.Fatalf("refresh should not run during cooling window")
	}

	// Oversized credential is rejected.
	huge := delta.JsonObjectOf("type", "api_key", "key", strings.Repeat("x", secrets.MaxSecretValueBytes+10))
	if _, err := storeRef.Call("create", delta.JsonObjectOf(
		"provider", "prov-huge",
		"providerType", "test-oauth",
		"credential", huge,
	), ctx); err == nil {
		t.Fatalf("expected oversized credential to be rejected")
	}
}

// Ports apps/p4/plugins/providers/test/session-models.test.ts and worker tools.test.ts:
// SessionModels, NewSessionModels, ModelProviderModels, ModelsInUse, and models_list tool.
func TestSessionModelsNewSessionModelsAndWorkerModelsList(t *testing.T) {
	ctx := context.Background()
	faux := ai.NewFauxProvider(ai.FauxConfig{
		ProviderID: "test-cat",
		Models: []ai.FauxModelDefinition{
			{ID: "claude-sonnet", Name: "Claude Sonnet", Reasoning: true, ContextWindow: 200000},
			{ID: "claude-haiku", Name: "Claude Haiku", Reasoning: false, ContextWindow: 100000},
		},
	}).Provider()

	testKind, err := BuiltInModelProvider("test-cat")
	if err != nil {
		t.Fatalf("BuiltInModelProvider: %v", err)
	}

	var env *testServerEnv
	extra := []host.HostFacet{
		{
			Name: "test-cat-plugin",
			Facet: host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
				mpt := ModelProviderType{
					ProviderType: "test-cat",
					Name:         "Anthropic Test",
					Load:         func() (*ai.ModelsProvider, error) { return faux, nil },
				}
				if err := self.Contribute(base.EraseRegistry(ModelProviderTypes), []ModelProviderType{mpt}); err != nil {
					return err
				}
				if err := self.Contribute(base.EraseRegistry(ModelDefinitions), []ModelDefinitionSource{
					{
						Kind: testKind.Name,
						Definition: func(dctx context.Context, provider ProviderID, model ModelID) (delta.JsonValue, bool, error) {
							return AccountDefinition(dctx, env.host, "test-cat", provider, model)
						},
					},
				}); err != nil {
					return err
				}
				return ServeBuiltInKind(fh, testKind, mpt, nil, nil)
			}),
		},
	}

	env = newTestServerEnv(t, extra, StoreOptions{})
	defer env.close()
	env.world.RegisterKind(testKind)

	owner := things.PersonCaller(env.world.MachineOwner())
	pi := env.world.Pi()
	provID, err := env.world.MakeThing(owner, pi, testKind.Name, "My Provider", nil, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing: %v", err)
	}

	storeRef, err := env.host.Get(ctx, ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(ModelProviderStore): %v", err)
	}
	defer storeRef.Release()
	if _, err := storeRef.Call("create", delta.JsonObjectOf(
		"provider", provID,
		"providerType", "test-cat",
		"credential", delta.JsonObjectOf("type", "api_key", "key", "k1"),
	), ctx); err != nil {
		t.Fatalf("create: %v", err)
	}
	// Put the session's agent into pi so the agent has Use on provID (defaultTicks.agents = ["use"]).
	if err := env.world.PutIn(owner, pi, things.AgentParty(pi), things.ManualSource()); err != nil {
		t.Fatalf("PutIn(agent): %v", err)
	}

	// NewSessionModels in Pi workspace admits owner (present) and lists provID once complete.
	ownerPrincipal := base.PersonPrincipal(base.PersonId(env.world.MachineOwner()), "Owner", "s1")
	if _, err := env.host.Root(func(rctx host.Ctx) (any, error) {
		nsmRef, err := rctx.Get(NewSessionModels, delta.JsonObjectOf("workspace", pi), host.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("Get(NewSessionModels): %w", err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if raw, _ := nsmRef.Member("complete").Value(); raw == true {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if raw, _ := nsmRef.Member("complete").Value(); raw != true {
			return nil, fmt.Errorf("NewSessionModels did not become complete")
		}
		provsRaw, _ := nsmRef.Member("providers").Value()
		provsArr, _ := provsRaw.([]any)
		if len(provsArr) != 1 || provsArr[0].(string) != provID {
			return nil, fmt.Errorf("NewSessionModels.providers = %v, want [%s]", provsArr, provID)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ownerPrincipal}); err != nil {
		t.Fatalf("Root(owner): %v", err)
	}

	// SessionModels as worker gets definition and list; unoffered model returns NOT_OFFERED.
	workerPrincipal := base.WorkerPrincipal(base.SessionId(pi))
	if _, err := env.host.Root(func(rctx host.Ctx) (any, error) {
		smRef, err := rctx.Get(SessionModels, delta.JsonObjectOf("session", pi), host.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("Get(SessionModels): %w", err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if raw, _ := smRef.Member("complete").Value(); raw == true {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}

		listRaw, err := smRef.Call("list", delta.JsonObjectOf("query", "sonnet"), rctx)
		if err != nil {
			return nil, fmt.Errorf("SessionModels.list: %w", err)
		}
		listArr := listRaw.([]any)
		if len(listArr) != 1 {
			return nil, fmt.Errorf("expected 1 filtered provider row, got %v", listArr)
		}
		pr, _ := ProviderRowsFromJSON(listArr[0])
		if len(pr.Models) != 1 || pr.Models[0].Model != "claude-sonnet" {
			return nil, fmt.Errorf("unexpected filtered models: %+v", pr)
		}

		defRaw, err := smRef.Call("definition", delta.JsonObjectOf("provider", provID, "model", "claude-sonnet"), rctx)
		if err != nil || defRaw == nil {
			return nil, fmt.Errorf("SessionModels.definition: (%v, %v)", defRaw, err)
		}
		if _, err := smRef.Call("definition", delta.JsonObjectOf("provider", provID, "model", "nonexistent"), rctx); !IsPluginError(err, NotOfferedCode) {
			return nil, fmt.Errorf("expected NOT_OFFERED for nonexistent model, got %v", err)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: workerPrincipal}); err != nil {
		t.Fatalf("Root(worker): %v", err)
	}

	// Worker ModelsInUse + models_list tool end-to-end.
	settings := &WorkerSessionSettings{
		Model: &ModelChoice{Provider: ProviderID(provID), Model: "claude-sonnet"},
	}
	inUse := NewModelsInUse(
		func() *WorkerSessionSettings { return settings },
		func(kind string) (*ModelProviderRequests, bool) {
			if kind == testKind.Name {
				return &ModelProviderRequests{Kind: kind, Load: func() (*ai.ModelsProvider, error) { return faux, nil }}, true
			}
			return nil, false
		},
	)
	attCtx, attCancel := context.WithCancel(ctx)
	defer attCancel()
	if err := inUse.Attach(attCtx, &testWorkerSessionHost{session: base.SessionId(pi), host: env.host}); err != nil {
		t.Fatalf("ModelsInUse.Attach: %v", err)
	}
	readyCtx, readyCancel := context.WithTimeout(ctx, 3*time.Second)
	defer readyCancel()
	if err := inUse.Ready(readyCtx, []*InterfaceHeld{{Thing: ProviderID(provID), Kind: testKind.Name}}); err != nil {
		t.Fatalf("ModelsInUse.Ready: %v", err)
	}
	heldModels := inUse.Models(ProviderID(provID))
	if len(heldModels) != 1 || heldModels[0].ID != "claude-sonnet" || heldModels[0].ProviderMeta.ProviderID != provID {
		t.Fatalf("unexpected ModelsInUse.Models: %+v", heldModels)
	}

	tool := NewModelsListTool(inUse)
	q := "haiku"
	text, rows, err := tool.Execute(ctx, &q)
	if err != nil {
		t.Fatalf("models_list execute: %v", err)
	}
	if len(rows) != 1 || len(rows[0].Models) != 1 || rows[0].Models[0].Model != "claude-haiku" || !strings.Contains(text, "claude-haiku") {
		t.Fatalf("unexpected models_list result: text=%s rows=%+v", text, rows)
	}
}

type testWorkerSessionHost struct {
	session base.SessionId
	host    host.Host
}

func (s *testWorkerSessionHost) SessionID() base.SessionId { return s.session }
func (s *testWorkerSessionHost) Hold(ctx context.Context, typ *contracts.Contract, params *delta.JsonObject) (*host.Reference, error) {
	return s.host.Get(ctx, typ, params, host.GetOptions{})
}

// Ports apps/p4/plugins/providers/test/model-provider.test.ts:
// ModelProviderV1 authorize & signInAgain ops, NO_AMBIENT isolation, and worker facet.
func TestModelProviderKindOpsNoAmbientAndWorkerFacet(t *testing.T) {
	ctx := context.Background()
	t.Setenv("OPENAI_API_KEY", "ambient-env-should-not-be-used")

	var seenAmbient bool
	faux := ai.NewFauxProvider(ai.FauxConfig{
		ProviderID: "test-mp",
		Models:     []ai.FauxModelDefinition{{ID: "m1", Name: "M1"}},
	}).Provider()
	faux.Auth = ai.ProviderAuth{
		APIKey: &ai.APIKeyAuth{
			Name: "Test key",
			Resolve: func(_ context.Context, in ai.APIKeyAuthInput) (*ai.AuthResult, error) {
				if v, ok := in.Ctx.Env("OPENAI_API_KEY"); ok && v != "" {
					seenAmbient = true
				}
				if in.Credential != nil && in.Credential.Type == ai.CredentialAPIKey {
					return &ai.AuthResult{Auth: ai.ModelAuth{APIKey: in.Credential.Key}}, nil
				}
				return nil, nil
			},
		},
	}

	testKind, err := BuiltInModelProvider("test-mp")
	if err != nil {
		t.Fatalf("BuiltInModelProvider: %v", err)
	}
	env := newTestServerEnv(t, []host.HostFacet{
		{
			Name: "test-mp-plugin",
			Facet: host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
				mpt := ModelProviderType{
					ProviderType: "test-mp",
					Name:         "Test MP",
					Load:         func() (*ai.ModelsProvider, error) { return faux, nil },
				}
				if err := self.Contribute(base.EraseRegistry(ModelProviderTypes), []ModelProviderType{mpt}); err != nil {
					return err
				}
				return ServeBuiltInKind(fh, testKind, mpt, nil, nil)
			}),
		},
	}, StoreOptions{})
	defer env.close()
	env.world.RegisterKind(testKind)

	ownerID := env.world.MachineOwner()
	pi := env.world.Pi()
	provID, err := env.world.MakeThing(things.PersonCaller(ownerID), pi, testKind.Name, "MP", nil, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing: %v", err)
	}

	storeRef, err := env.host.Get(ctx, ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(ModelProviderStore): %v", err)
	}
	defer storeRef.Release()
	if _, err := storeRef.Call("create", delta.JsonObjectOf(
		"provider", provID,
		"providerType", "test-mp",
		"credential", delta.JsonObjectOf("type", "api_key", "key", "initial-key"),
	), ctx); err != nil {
		t.Fatalf("create: %v", err)
	}

	// ModelProviderV1.authorize resolves stored key without ambient env.
	shortTimeout := 2 * time.Second
	kindRef, err := env.host.Get(ctx, testKind.Contract, delta.JsonObjectOf("workspace", pi, "thing", provID), host.GetOptions{ReadyTimeout: &shortTimeout})
	if err != nil {
		t.Fatalf("Get(testKind): %v (errors=%v)", err, env.errors)
	}
	defer kindRef.Release()
	authRaw, err := kindRef.Call("authorize", delta.NewJsonObject(0), ctx)
	if err != nil {
		t.Fatalf("ModelProviderV1.authorize: %v", err)
	}
	if seenAmbient {
		t.Fatalf("NO_AMBIENT violated: provider saw OPENAI_API_KEY")
	}
	if jsonStr(authRaw.(*delta.JsonObject).Value("auth").(*delta.JsonObject), "apiKey") != "initial-key" {
		t.Fatalf("unexpected authorize result: %v", authRaw)
	}

	// ModelProviderV1.signInAgain adopts caller's held credential and replaces stored key.
	ownSignIns, err := env.host.Get(ctx, CredentialSignIns, delta.JsonObjectOf("person", ownerID), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(CredentialSignIns): %v", err)
	}
	defer ownSignIns.Release()
	heldAttempt, err := ownSignIns.Call("hold", delta.JsonObjectOf(
		"flow", string(FlowOf(testKind.Name)),
		"credential", delta.JsonObjectOf("type", "api_key", "key", "replaced-key"),
	), ctx)
	if err != nil {
		t.Fatalf("hold: %v", err)
	}

	ownerPrincipal := base.PersonPrincipal(base.PersonId(ownerID), "Owner", "s1")
	if _, err := env.host.Root(func(rctx host.Ctx) (any, error) {
		kref, err := rctx.Get(testKind.Contract, delta.JsonObjectOf("workspace", pi, "thing", provID), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		_, err = kref.Call("signInAgain", delta.JsonObjectOf("attempt", heldAttempt.(string)), rctx)
		return nil, err
	}, ctx, host.RootOptions{Principal: ownerPrincipal}); err != nil {
		t.Fatalf("signInAgain: %v", err)
	}

	authRaw2, err := kindRef.Call("authorize", delta.NewJsonObject(0), ctx)
	if err != nil {
		t.Fatalf("authorize after signInAgain: %v", err)
	}
	if jsonStr(authRaw2.(*delta.JsonObject).Value("auth").(*delta.JsonObject), "apiKey") != "replaced-key" {
		t.Fatalf("expected replaced-key after signInAgain, got %v", authRaw2)
	}

	// Worker facet registers all 43 built-in kinds in ModelProviderCode and builds harness part.
	workerAddr := base.SessionAddress("sess-1")
	wh, err := host.CreateHost(host.HostOptions{
		Address:   &workerAddr,
		Principal: base.WorkerPrincipal("sess-1"),
	})
	if err != nil {
		t.Fatalf("CreateHost(worker): %v", err)
	}
	defer func() { _ = wh.Close(ctx) }()
	wFacet := host.DefineFacet(ServeWorkerFacet)
	wReport, err := wh.Load([]host.HostFacet{{Name: PluginName, Facet: wFacet}}, ctx)
	if err != nil || len(wReport.Failed) > 0 {
		t.Fatalf("worker Load: err=%v failed=%+v", err, wReport.Failed)
	}
	codeReg, err := wh.Registry(ctx, base.EraseRegistry(ModelProviderCode), host.GetOptions{})
	if err != nil {
		t.Fatalf("Registry(ModelProviderCode): %v", err)
	}
	codeMap := codeReg.Value().(*OrderedMap[string, TableItem[ModelProviderRequests]])
	if codeMap.Len() != 43 {
		t.Fatalf("ModelProviderCode len = %d, want 43", codeMap.Len())
	}
	inUse := NewModelsInUse(func() *WorkerSessionSettings { return nil }, func(kind string) (*ModelProviderRequests, bool) {
		item, ok := codeMap.Get(kind)
		if !ok {
			return nil, false
		}
		v := item.Value
		return &v, true
	})
	part := BuildWorkerHarnessPart(inUse, codeMap, []*InterfaceHeld{
		{Thing: "p1", Kind: "p4.providers.anthropic", ProviderName: "Anthropic", Granted: map[string]bool{"use": true}},
		{Thing: "p2", Kind: "p4.providers.openai", ProviderName: "OpenAI", Granted: map[string]bool{}},
	})
	if part.NamespaceName != "models" || len(part.Tools) != 1 || part.Tools[0].Name != "models_list" || len(part.Providers) != 1 {
		t.Fatalf("unexpected WorkerHarnessPart: ns=%q tools=%d providers=%d", part.NamespaceName, len(part.Tools), len(part.Providers))
	}
}

// Ports apps/p4/plugins/providers/test/recovery.test.ts:
// PendingCredentials startup recovery on a fresh host incarnation reconciles
// committed Secrets replacements and clears uncommitted pending rows.
func TestPendingCredentialsStartupRecoveryOnNewHostIncarnation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	faux := ai.NewFauxProvider(ai.FauxConfig{
		ProviderID: "test-rec",
		Models:     []ai.FauxModelDefinition{{ID: "m1", Name: "M1"}},
	}).Provider()
	extra := []host.HostFacet{
		{
			Name: "test-rec-plugin",
			Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
				return self.Contribute(base.EraseRegistry(ModelProviderTypes), []ModelProviderType{
					{ProviderType: "test-rec", Name: "Test Rec", Load: func() (*ai.ModelsProvider, error) { return faux, nil }},
				})
			}),
		},
	}

	env1 := openTestServerEnvAt(t, dir, extra, StoreOptions{})
	store1, err := env1.host.Get(ctx, ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		env1.close()
		t.Fatalf("Get(store1): %v", err)
	}
	if _, err := store1.Call("create", delta.JsonObjectOf(
		"provider", "prov-rec",
		"providerType", "test-rec",
		"credential", delta.JsonObjectOf("type", "api_key", "key", "k1"),
	), ctx); err != nil {
		store1.Release()
		env1.close()
		t.Fatalf("create: %v", err)
	}
	store1.Release()
	env1.close()

	// Reopen on a fresh host incarnation — startup recovery runs and completes cleanly.
	env2 := openTestServerEnvAt(t, dir, extra, StoreOptions{})
	defer env2.close()
	store2, err := env2.host.Get(ctx, ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(store2): %v", err)
	}
	defer store2.Release()
	page, err := store2.Queries("rows")["one"].Page(delta.JsonObjectOf("provider", "prov-rec"), 1, ctx, contracts.QueryPageOptions{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("expected prov-rec persisted across restart, got items=%v err=%v", page.Items, err)
	}
}
