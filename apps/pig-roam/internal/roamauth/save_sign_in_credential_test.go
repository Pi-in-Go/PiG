package roamauth

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

type authTestEnv struct {
	t        *testing.T
	dataDir  string
	store    store.Store
	host     host.Host
	vaultID  string
	errorsMu sync.Mutex
	errors   []string
}

func newAuthTestEnv(t *testing.T, extraFacets []host.HostFacet, signInOpts ...SignInOptions) *authTestEnv {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	dataDir := filepath.Join(dir, "data")
	dbPath := filepath.Join(dir, "chord.sqlite")

	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	env := &authTestEnv{
		t:       t,
		dataDir: dataDir,
		store:   cs,
		vaultID: "vault-1",
	}

	if err := secrets.ProvisionFileVaultKey(dataDir, env.vaultID); err != nil {
		_ = cs.Close(ctx)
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
		t.Fatalf("CreateHost: %v", err)
	}
	env.host = h

	rt := &base.ServerRuntime{
		Host:    h,
		DataDir: dataDir,
	}

	infraFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return secrets.ServeLocalSecretRecords(fh, secrets.LocalSecretRecordsOptions{})
	})
	secretsFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return secrets.ServeServerFacet(fh, secrets.ServerFacetOptions{
			DataDir:     func() string { return dataDir },
			FileVaultID: func() secrets.ThingID { return env.vaultID },
		})
	})

	facets := []host.HostFacet{
		{Name: "p4.server", Facet: base.ServerCoreFacet(rt, nil)},
		{Name: "test.infra", Facet: infraFacet},
		{Name: secrets.PluginName, Facet: secretsFacet},
		{Name: PluginName, Facet: ServerFacet(signInOpts...)},
	}
	facets = append(facets, extraFacets...)
	report, err := h.Load(facets, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}
	return env
}

func (e *authTestEnv) close() {
	ctx := context.Background()
	_ = e.host.Close(ctx)
	_ = e.store.Close(ctx)
}

func secretBindings(t *testing.T, ctx host.Ctx, thing ThingID) []string {
	t.Helper()
	recRef, err := ctx.Get(secrets.SecretRecords, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get(SecretRecords): %v", err)
	}
	ofThing := recRef.Queries("secrets")["ofThing"]
	if ofThing == nil {
		t.Fatal("SecretRecords missing secrets.ofThing query")
	}
	page, err := ofThing.Page(delta.JsonObjectOf("thing", thing), 10, ctx, contracts.QueryPageOptions{})
	if err != nil {
		t.Fatalf("ofThing.Page: %v", err)
	}
	out := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		if obj, ok := item.(*delta.JsonObject); ok {
			if tok, ok := obj.Value("tokenHash").(string); ok {
				out = append(out, tok)
			}
		}
	}
	return out
}

func assertRefusedInvalid(t *testing.T, err error, wantKey string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with key %q, got nil", wantKey)
	}
	var ce *data.ChordError
	if !errors.As(err, &ce) {
		t.Fatalf("expected *data.ChordError, got %T: %v", err, err)
	}
	if ce.Code != data.CodeInvalid {
		t.Fatalf("ChordError.Code = %q, want %q (%v)", ce.Code, data.CodeInvalid, err)
	}
	detailsObj, _ := ce.Details.(*delta.JsonObject)
	if detailsObj == nil {
		t.Fatalf("ChordError.Details is not a JsonObject: %T (%v)", ce.Details, err)
	}
	msgObj, _ := detailsObj.Value("message").(*delta.JsonObject)
	if msgObj == nil || jsonStr(msgObj, "key") != wantKey {
		t.Fatalf("ChordError message = %+v, want key %q", msgObj, wantKey)
	}
}

// Ports apps/p4/plugins/auth/test/save-sign-in-credential.test.ts.
func TestSaveSignInCredential(t *testing.T) {
	ctx := context.Background()
	testFlowName := FlowOf("test.target")
	grant := delta.JsonObjectOf("access", "offline-é", "account", "acct-1")
	source := LoginSource{Kind: "env", Variable: "TEST_TOKEN"}

	flow := &CredentialFlow{
		Flow:    testFlowName,
		Methods: []CredentialMethod{{Method: "test", Label: Message("done")}},
		Run: func(context.Context, CredentialInteraction, CredentialFlowRunOptions) (delta.JsonValue, error) {
			return grant, nil
		},
	}
	flowFacet := host.HostFacet{
		Name: "test-flow",
		Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
			return self.Contribute(base.EraseRegistry(CredentialFlows), []*CredentialFlow{flow})
		}),
	}

	env := newAuthTestEnv(t, []host.HostFacet{flowFacet})
	defer env.close()

	const (
		thing       ThingID  = "thing-1"
		otherThing  ThingID  = "thing-2"
		person      PersonID = "person-ann"
		otherPerson PersonID = "person-leo"
	)

	unexpected := func(delta.JsonValue) (PreparedCredential[any], error) {
		t.Fatal("a refused attempt must not reach preparation")
		return PreparedCredential[any]{}, nil
	}

	t.Run("leaves a bound attempt for its own person, flow and Thing, then spends it once", func(t *testing.T) {
		if _, err := env.host.Root(func(rctx host.Ctx) (any, error) {
			signIns, err := rctx.Get(CredentialSignIns, delta.JsonObjectOf("person", person), host.GetOptions{})
			if err != nil {
				return nil, err
			}
			attRaw, err := signIns.Call("start", delta.JsonObjectOf("flow", string(testFlowName), "method", "test", "thing", thing), rctx)
			if err != nil {
				return nil, err
			}
			attempt := AttemptID(attRaw.(string))

			// Wait until attempt reaches status == "done".
			deadline := time.Now().Add(3 * time.Second)
			done := false
			for time.Now().Before(deadline) {
				if raw, _ := signIns.Member("attempt").Value(); raw != nil {
					if attObj, _ := raw.(*delta.JsonObject); attObj != nil &&
						AttemptID(jsonStr(attObj, "attempt")) == attempt &&
						jsonStr(attObj, "status") == "done" {
						done = true
						break
					}
				}
				time.Sleep(10 * time.Millisecond)
			}
			if !done {
				return nil, errors.New("attempt did not reach done")
			}

			dest := SignInDestination{Person: person, Attempt: attempt, Flow: testFlowName, Thing: thing, Binding: BindingThing}
			wrongs := []SignInDestination{
				{Person: otherPerson, Attempt: attempt, Flow: testFlowName, Thing: thing, Binding: BindingThing},
				{Person: person, Attempt: attempt, Flow: FlowOf("test.badge"), Thing: thing, Binding: BindingThing},
				{Person: person, Attempt: attempt, Flow: testFlowName, Thing: otherThing, Binding: BindingThing},
				{Person: person, Attempt: attempt, Flow: testFlowName, Thing: thing, Binding: BindingUnbound},
			}
			for i, w := range wrongs {
				_, err := SaveSignInCredential(rctx, w, unexpected)
				if err == nil {
					t.Fatalf("wrong[%d] succeeded unexpectedly", i)
				}
				assertRefusedInvalid(t, err, "noAttempt")
			}
			if got := secretBindings(t, rctx, thing); len(got) != 0 {
				t.Fatalf("bindings(thing) = %v, want empty", got)
			}
			if got := secretBindings(t, rctx, otherThing); len(got) != 0 {
				t.Fatalf("bindings(otherThing) = %v, want empty", got)
			}

			saved, err := SaveSignInCredential(rctx, dest, func(cred delta.JsonValue) (PreparedCredential[any], error) {
				return PreparedCredential[any]{Value: cred, Metadata: nil}, nil
			})
			if err != nil {
				return nil, err
			}
			if saved.Token == "" || saved.Source != nil {
				t.Fatalf("saved = %+v", saved)
			}
			_, err = SaveSignInCredential(rctx, dest, unexpected)
			assertRefusedInvalid(t, err, "noAttempt")
			if got := secretBindings(t, rctx, thing); !reflect.DeepEqual(got, []string{secrets.HashToken(saved.Token)}) {
				t.Fatalf("bindings(thing) = %v, want [%s]", got, secrets.HashToken(saved.Token))
			}
			return nil, nil
		}, ctx, host.RootOptions{}); err != nil {
			t.Fatalf("Root: %v", err)
		}
	})

	t.Run("requires unbound mode for a server hold and preserves bytes, source and metadata", func(t *testing.T) {
		const holdThing ThingID = "thing-hold"
		if _, err := env.host.Root(func(rctx host.Ctx) (any, error) {
			signIns, err := rctx.Get(CredentialSignIns, delta.JsonObjectOf("person", person), host.GetOptions{})
			if err != nil {
				return nil, err
			}
			attRaw, err := signIns.Call("hold", delta.JsonObjectOf(
				"flow", string(testFlowName),
				"credential", grant,
				"source", delta.JsonObjectOf("kind", source.Kind, "variable", source.Variable),
			), rctx)
			if err != nil {
				return nil, err
			}
			attempt := AttemptID(attRaw.(string))
			dest := SignInDestination{Person: person, Attempt: attempt, Flow: testFlowName, Thing: holdThing, Binding: BindingThing}
			_, err = SaveSignInCredential(rctx, dest, unexpected)
			assertRefusedInvalid(t, err, "noAttempt")
			if got := secretBindings(t, rctx, holdThing); len(got) != 0 {
				t.Fatalf("bindings(holdThing) = %v, want empty", got)
			}

			type meta struct{ Account string }
			dest.Binding = BindingUnbound
			saved, err := SaveSignInCredential(rctx, dest, func(cred delta.JsonValue) (PreparedCredential[meta], error) {
				credObj := cred.(*delta.JsonObject)
				return PreparedCredential[meta]{
					Value:    delta.JsonObjectOf("access", jsonStr(credObj, "access")),
					Metadata: meta{Account: jsonStr(credObj, "account")},
				}, nil
			})
			if err != nil {
				return nil, err
			}
			if saved.Metadata.Account != "acct-1" || saved.Source == nil || *saved.Source != source {
				t.Fatalf("saved = %+v", saved)
			}

			secRef, err := rctx.Get(secrets.Secrets, delta.NewJsonObject(0), host.GetOptions{})
			if err != nil {
				return nil, err
			}
			text, err := secrets.WithSecret(rctx, secrets.NewSecretsClient(secRef), holdThing, saved.Token, func(b []byte, _ string) (string, error) {
				return string(b), nil
			})
			if err != nil {
				return nil, err
			}
			if text != `{"access":"offline-é"}` {
				t.Fatalf("WithSecret = %q, want {\"access\":\"offline-é\"}", text)
			}
			if got := secretBindings(t, rctx, holdThing); !reflect.DeepEqual(got, []string{secrets.HashToken(saved.Token)}) {
				t.Fatalf("bindings(holdThing) = %v, want [%s]", got, secrets.HashToken(saved.Token))
			}
			return nil, nil
		}, ctx, host.RootOptions{}); err != nil {
			t.Fatalf("Root: %v", err)
		}
	})

	t.Run("rejects oversized UTF-8 before writing and does not restore adopted attempt", func(t *testing.T) {
		const bigThing ThingID = "thing-big"
		if _, err := env.host.Root(func(rctx host.Ctx) (any, error) {
			signIns, err := rctx.Get(CredentialSignIns, delta.JsonObjectOf("person", person), host.GetOptions{})
			if err != nil {
				return nil, err
			}
			attRaw, err := signIns.Call("hold", delta.JsonObjectOf(
				"flow", string(testFlowName),
				"credential", grant,
			), rctx)
			if err != nil {
				return nil, err
			}
			attempt := AttemptID(attRaw.(string))
			dest := SignInDestination{Person: person, Attempt: attempt, Flow: testFlowName, Thing: bigThing, Binding: BindingUnbound}
			// Each é is 2 bytes; JSON quotes push this value past MaxSecretValueBytes.
			oversized := strings.Repeat("é", secrets.MaxSecretValueBytes/2)
			_, err = SaveSignInCredential(rctx, dest, func(delta.JsonValue) (PreparedCredential[any], error) {
				return PreparedCredential[any]{Value: oversized, Metadata: nil}, nil
			})
			var ce *data.ChordError
			if !errors.As(err, &ce) || ce.Code != data.CodeInvalid || !strings.Contains(ce.Message, "credential is too large") {
				t.Fatalf("err = %v, want invalid credential is too large", err)
			}
			if got := secretBindings(t, rctx, bigThing); len(got) != 0 {
				t.Fatalf("bindings(bigThing) = %v, want empty", got)
			}
			_, err = SaveSignInCredential(rctx, dest, unexpected)
			assertRefusedInvalid(t, err, "noAttempt")
			return nil, nil
		}, ctx, host.RootOptions{}); err != nil {
			t.Fatalf("Root: %v", err)
		}
	})
}

func TestCredentialSignInsLifecyclePoliciesAndReload(t *testing.T) {
	ctx := context.Background()
	var errLogs []string
	var errMu sync.Mutex

	interactiveFlow := &CredentialFlow{
		Flow:    FlowOf("test.interactive"),
		Methods: []CredentialMethod{{Method: "oauth", Label: Message("withBrowser")}},
		Run: func(rctx context.Context, inter CredentialInteraction, opts CredentialFlowRunOptions) (delta.JsonValue, error) {
			if opts.BrowserOrigin != "https://pi.test" {
				return nil, fmt.Errorf("unexpected browserOrigin: %s", opts.BrowserOrigin)
			}
			inter.Notify(ai.AuthURLEvent{URL: "https://example.test/auth", Instructions: "Continue in your browser."})
			sel, err := inter.Prompt(rctx, ai.AuthSelectPrompt{
				Message: "Pick one",
				Options: []ai.AuthSelectOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}},
			})
			if err != nil {
				return nil, err
			}
			return delta.JsonObjectOf("picked", sel), nil
		},
	}
	piAiFailFlow := &CredentialFlow{
		Flow:     FlowOf("test.piai-fail"),
		Methods:  []CredentialMethod{{Method: "oauth", Label: Message("withBrowser")}},
		Failures: FailuresPiAI,
		Run: func(context.Context, CredentialInteraction, CredentialFlowRunOptions) (delta.JsonValue, error) {
			return nil, errors.New("Something failed (HTTP 503): tok-SECRET-DO-NOT-LEAK")
		},
	}
	ownFailFlow := &CredentialFlow{
		Flow:     FlowOf("test.own-fail"),
		Methods:  []CredentialMethod{{Method: "token", Label: Message("submit")}},
		Failures: FailuresOwn,
		Run: func(context.Context, CredentialInteraction, CredentialFlowRunOptions) (delta.JsonValue, error) {
			return nil, errors.New("MCP server rejected credentials")
		},
	}
	dupFlowA := &CredentialFlow{
		Flow:    FlowOf("test.dup"),
		Methods: []CredentialMethod{{Method: "m", Label: Message("done")}},
		Run: func(context.Context, CredentialInteraction, CredentialFlowRunOptions) (delta.JsonValue, error) {
			return nil, nil
		},
	}
	dupFlowB := &CredentialFlow{
		Flow:    FlowOf("test.dup"),
		Methods: []CredentialMethod{{Method: "m", Label: Message("done")}},
		Run: func(context.Context, CredentialInteraction, CredentialFlowRunOptions) (delta.JsonValue, error) {
			return nil, nil
		},
	}
	waitForeverFlow := &CredentialFlow{
		Flow:    FlowOf("test.wait"),
		Methods: []CredentialMethod{{Method: "m", Label: Message("done")}},
		Run: func(rctx context.Context, _ CredentialInteraction, _ CredentialFlowRunOptions) (delta.JsonValue, error) {
			<-rctx.Done()
			return nil, rctx.Err()
		},
	}

	extra := []host.HostFacet{
		{
			Name: "flows-a",
			Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
				return self.Contribute(base.EraseRegistry(CredentialFlows), []*CredentialFlow{
					interactiveFlow,
					piAiFailFlow,
					ownFailFlow,
					dupFlowA,
					waitForeverFlow,
				})
			}),
		},
		{
			Name: "flows-b",
			Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
				return self.Contribute(base.EraseRegistry(CredentialFlows), []*CredentialFlow{dupFlowB})
			}),
		},
	}

	env := newAuthTestEnv(t, extra, SignInOptions{
		Deadline: 200 * time.Millisecond,
		OnError: func(label, detail string) {
			errMu.Lock()
			errLogs = append(errLogs, label+"|"+detail)
			errMu.Unlock()
		},
	})
	defer env.close()

	// 1. Duplicate flow conflict reported; flows-a won.
	regVal, err := env.host.Registry(ctx, base.EraseRegistry(CredentialFlows), host.GetOptions{})
	if err != nil {
		t.Fatalf("Registry(CredentialFlows): %v", err)
	}
	flowsMap := regVal.Value().(*OrderedMap[FlowName, TableItem[*CredentialFlow]])
	if item, ok := flowsMap.Get(FlowOf("test.dup")); !ok || item.Plugin != "flows-a" {
		t.Fatalf("test.dup = (%+v, %v), want flows-a", item, ok)
	}
	env.errorsMu.Lock()
	hasDup := slices.ContainsFunc(env.errors, func(s string) bool { return strings.Contains(s, "registry_conflict") })
	env.errorsMu.Unlock()
	if !hasDup {
		t.Fatalf("expected registry_conflict error, got %v", env.errors)
	}

	// 2. Non-person principal denied CredentialSignIn.
	if _, err := env.host.Get(ctx, CredentialSignIn, delta.NewJsonObject(0), host.GetOptions{}); err == nil {
		t.Fatal("expected server principal to be denied CredentialSignIn")
	}

	ann := base.PersonPrincipal("person-ann", "Ann", "signin-1")
	if _, err := env.host.Root(func(rctx host.Ctx) (any, error) {
		signRef, err := rctx.Get(CredentialSignIn, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("Get(CredentialSignIn): %w", err)
		}
		ownRef, err := rctx.Get(CredentialSignIns, delta.JsonObjectOf("person", "person-ann"), host.GetOptions{})
		if err != nil {
			return nil, fmt.Errorf("Get(CredentialSignIns): %w", err)
		}

		// Interactive prompt/select validation + answer + adopt.
		attRaw, err := ownRef.Call("start", delta.JsonObjectOf(
			"flow", "test.interactive",
			"method", "oauth",
			"browserOrigin", "https://pi.test",
		), rctx)
		if err != nil {
			return nil, err
		}
		attID := attRaw.(string)

		var promptID string
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if raw, _ := signRef.Member("attempt").Value(); raw != nil {
				if attObj, _ := raw.(*delta.JsonObject); attObj != nil && jsonStr(attObj, "status") == "working" {
					if pObj, _ := attObj.Value("prompt").(*delta.JsonObject); pObj != nil {
						promptID = jsonStr(pObj, "prompt")
						break
					}
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if promptID == "" {
			return nil, errors.New("expected select prompt")
		}
		// Reject invalid select option.
		if _, err := signRef.Call("answer", delta.JsonObjectOf("prompt", promptID, "value", "invalid-opt"), rctx); err == nil {
			return nil, errors.New("expected invalid select option to fail")
		}
		if _, err := signRef.Call("answer", delta.JsonObjectOf("prompt", promptID, "value", "b"), rctx); err != nil {
			return nil, err
		}
		// Wait for done.
		done := false
		for time.Now().Before(time.Now().Add(2 * time.Second)) {
			if raw, _ := signRef.Member("attempt").Value(); raw != nil {
				if attObj, _ := raw.(*delta.JsonObject); attObj != nil && jsonStr(attObj, "status") == "done" {
					done = true
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !done {
			return nil, errors.New("expected done")
		}
		adopted, err := ownRef.Call("adopt", delta.JsonObjectOf("attempt", attID), rctx)
		if err != nil {
			return nil, err
		}
		if cred := adopted.(*delta.JsonObject).Value("credential").(*delta.JsonObject); jsonStr(cred, "picked") != "b" {
			return nil, fmt.Errorf("adopted credential = %+v", cred)
		}

		// FailuresPiAI scrubs secret via PublicText -> failedPiAi("HTTP 503").
		if _, err := signRef.Call("start", delta.JsonObjectOf("flow", "test.piai-fail", "method", "oauth"), rctx); err != nil {
			return nil, err
		}
		var piAiEnded *delta.JsonObject
		for i := 0; i < 100; i++ {
			if raw, _ := signRef.Member("attempt").Value(); raw != nil {
				if attObj, _ := raw.(*delta.JsonObject); attObj != nil && jsonStr(attObj, "flow") == "test.piai-fail" && jsonStr(attObj, "status") == "ended" {
					piAiEnded = attObj
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if piAiEnded == nil {
			return nil, errors.New("expected test.piai-fail to end")
		}
		msgObj := piAiEnded.Value("message").(*delta.JsonObject)
		params, _ := msgObj.Value("params").([]any)
		if jsonStr(msgObj, "key") != "failedPiAi" || !reflect.DeepEqual(params, []any{"HTTP 503"}) {
			return nil, fmt.Errorf("piAiEnded message = %+v, want failedPiAi(HTTP 503)", msgObj)
		}

		// FailuresOwn forwards flow's own message verbatim -> failedWith.
		if _, err := signRef.Call("start", delta.JsonObjectOf("flow", "test.own-fail", "method", "token"), rctx); err != nil {
			return nil, err
		}
		var ownEnded *delta.JsonObject
		for i := 0; i < 100; i++ {
			if raw, _ := signRef.Member("attempt").Value(); raw != nil {
				if attObj, _ := raw.(*delta.JsonObject); attObj != nil && jsonStr(attObj, "flow") == "test.own-fail" && jsonStr(attObj, "status") == "ended" {
					ownEnded = attObj
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if ownEnded == nil {
			return nil, errors.New("expected test.own-fail to end")
		}
		msgObj = ownEnded.Value("message").(*delta.JsonObject)
		params, _ = msgObj.Value("params").([]any)
		if jsonStr(msgObj, "key") != "failedWith" || !reflect.DeepEqual(params, []any{"MCP server rejected credentials"}) {
			return nil, fmt.Errorf("ownEnded message = %+v, want failedWith", msgObj)
		}

		// Expired deadline ends attempt with key "expired".
		if _, err := signRef.Call("start", delta.JsonObjectOf("flow", "test.wait", "method", "m"), rctx); err != nil {
			return nil, err
		}
		var expiredEnded *delta.JsonObject
		for i := 0; i < 100; i++ {
			if raw, _ := signRef.Member("attempt").Value(); raw != nil {
				if attObj, _ := raw.(*delta.JsonObject); attObj != nil && jsonStr(attObj, "flow") == "test.wait" && jsonStr(attObj, "status") == "ended" {
					expiredEnded = attObj
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if expiredEnded == nil {
			return nil, errors.New("expected test.wait to expire")
		}
		if key := jsonStr(expiredEnded.Value("message").(*delta.JsonObject), "key"); key != "expired" {
			return nil, fmt.Errorf("expired key = %q, want expired", key)
		}

		// Cancel clears attempt.
		att2, err := signRef.Call("start", delta.JsonObjectOf("flow", "test.wait", "method", "m"), rctx)
		if err != nil {
			return nil, err
		}
		if _, err := signRef.Call("cancel", delta.JsonObjectOf("attempt", att2.(string)), rctx); err != nil {
			return nil, err
		}
		cleared := false
		for i := 0; i < 100; i++ {
			if raw, _ := signRef.Member("attempt").Value(); raw == nil {
				cleared = true
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !cleared {
			return nil, errors.New("expected attempt to clear after cancel")
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ann}); err != nil {
		t.Fatalf("Root(ann): %v", err)
	}

	errMu.Lock()
	logs := slices.Clone(errLogs)
	errMu.Unlock()
	if len(logs) < 2 {
		t.Fatalf("expected error logs for failed flows, got %v", logs)
	}
	for _, entry := range logs {
		if strings.Contains(entry, "tok-SECRET-DO-NOT-LEAK") {
			t.Fatalf("log leaked secret: %s", entry)
		}
	}
}

func TestFlowReloadInterruptsAndWithdraws(t *testing.T) {
	ctx := context.Background()
	quickFlow := &CredentialFlow{
		Flow:    FlowOf("test.quick"),
		Methods: []CredentialMethod{{Method: "m", Label: Message("done")}},
		Run: func(context.Context, CredentialInteraction, CredentialFlowRunOptions) (delta.JsonValue, error) {
			return delta.JsonObjectOf("ok", true), nil
		},
	}
	waitFlow := &CredentialFlow{
		Flow:    FlowOf("test.slow"),
		Methods: []CredentialMethod{{Method: "m", Label: Message("done")}},
		Run: func(rctx context.Context, _ CredentialInteraction, _ CredentialFlowRunOptions) (delta.JsonValue, error) {
			<-rctx.Done()
			return nil, rctx.Err()
		},
	}

	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	dbPath := filepath.Join(dir, "chord.sqlite")
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer cs.Close(ctx)
	if err := secrets.ProvisionFileVaultKey(dataDir, "vault-1"); err != nil {
		t.Fatalf("ProvisionFileVaultKey: %v", err)
	}
	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		Store:        cs,
		OnError:      func(host.HostError) {},
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer h.Close(ctx)

	rt := &base.ServerRuntime{Host: h, DataDir: dataDir}
	core := host.HostFacet{Name: "p4.server", Facet: base.ServerCoreFacet(rt, nil)}
	auth := host.HostFacet{Name: PluginName, Facet: ServerFacet()}
	flowsFacet1 := host.HostFacet{
		Name: "test-flows",
		Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
			return self.Contribute(base.EraseRegistry(CredentialFlows), []*CredentialFlow{quickFlow, waitFlow})
		}),
	}
	flowsFacet2 := host.HostFacet{
		Name: "test-flows",
		Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
			return self.Contribute(base.EraseRegistry(CredentialFlows), []*CredentialFlow{})
		}),
	}

	if rep, err := h.Load([]host.HostFacet{core, auth, flowsFacet1}, ctx); err != nil || len(rep.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%+v", err, rep.Failed)
	}

	ann := base.PersonPrincipal("person-ann", "Ann", "signin-1")
	var attID string
	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		signRef, err := rctx.Get(CredentialSignIn, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		attRaw, err := signRef.Call("start", delta.JsonObjectOf("flow", "test.quick", "method", "m"), rctx)
		if err != nil {
			return nil, err
		}
		attID = attRaw.(string)
		for i := 0; i < 100; i++ {
			if raw, _ := signRef.Member("attempt").Value(); raw != nil {
				if attObj, _ := raw.(*delta.JsonObject); attObj != nil && jsonStr(attObj, "status") == "done" {
					return nil, nil
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		return nil, errors.New("quickFlow did not finish")
	}, ctx, host.RootOptions{Principal: ann}); err != nil {
		t.Fatalf("Root(ann quickFlow): %v", err)
	}

	if _, err := h.Reload([]host.HostFacet{core, auth, flowsFacet2}, ctx, host.ReloadOptions{}); err != nil {
		t.Fatalf("Reload remove quickFlow: %v", err)
	}

	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		signRef, err := rctx.Get(CredentialSignIn, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		ownRef, err := rctx.Get(CredentialSignIns, delta.JsonObjectOf("person", "person-ann"), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		stopped := false
		for i := 0; i < 100; i++ {
			if raw, _ := signRef.Member("attempt").Value(); raw != nil {
				if attObj, _ := raw.(*delta.JsonObject); attObj != nil && jsonStr(attObj, "status") == "ended" {
					if msg, _ := attObj.Value("message").(*delta.JsonObject); msg != nil && jsonStr(msg, "key") == "stopped" {
						stopped = true
						break
					}
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !stopped {
			return nil, errors.New("expected done attempt to become ended/stopped after flow removal")
		}
		_, err = ownRef.Call("adopt", delta.JsonObjectOf("attempt", attID), rctx)
		assertRefusedInvalid(t, err, "noAttempt")
		return nil, nil
	}, ctx, host.RootOptions{Principal: ann}); err != nil {
		t.Fatalf("Root(ann check withdrawn): %v", err)
	}

	if _, err := h.Reload([]host.HostFacet{core, auth, flowsFacet1}, ctx, host.ReloadOptions{}); err != nil {
		t.Fatalf("Reload restore: %v", err)
	}
	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		signRef, err := rctx.Get(CredentialSignIn, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		if _, err := signRef.Call("start", delta.JsonObjectOf("flow", "test.slow", "method", "m"), rctx); err != nil {
			return nil, err
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ann}); err != nil {
		t.Fatalf("Root(ann start slow): %v", err)
	}
	if _, err := h.Reload([]host.HostFacet{core, auth, flowsFacet2}, ctx, host.ReloadOptions{}); err != nil {
		t.Fatalf("Reload remove running: %v", err)
	}
	if _, err := h.Root(func(rctx host.Ctx) (any, error) {
		signRef, err := rctx.Get(CredentialSignIn, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		for i := 0; i < 100; i++ {
			if raw, _ := signRef.Member("attempt").Value(); raw != nil {
				if attObj, _ := raw.(*delta.JsonObject); attObj != nil &&
					jsonStr(attObj, "flow") == "test.slow" &&
					jsonStr(attObj, "status") == "ended" {
					if msg, _ := attObj.Value("message").(*delta.JsonObject); msg != nil && jsonStr(msg, "key") == "stopped" {
						return nil, nil
					}
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		return nil, errors.New("expected running attempt to become ended/stopped after flow removal")
	}, ctx, host.RootOptions{Principal: ann}); err != nil {
		t.Fatalf("Root(ann check interrupted): %v", err)
	}
}

func TestMessagesAndContracts(t *testing.T) {
	if got := PluginID("credential-sign-in"); got != "pi.auth.credential-sign-in" {
		t.Fatalf("PluginID = %q", got)
	}
	if got := FlowOf("pi.mcp.server"); got != FlowName("pi.mcp.server") {
		t.Fatalf("FlowOf = %q", got)
	}
	rendered := Messages.Render(Message("openProvider", "Anthropic"))
	if rendered != "Open Anthropic to sign in" {
		t.Fatalf("Render(openProvider) = %q", rendered)
	}
	if got := Messages.Render(Message("failedWith", "custom error")); got != "custom error" {
		t.Fatalf("Render(failedWith) = %q", got)
	}
}
