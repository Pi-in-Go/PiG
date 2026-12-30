package testingkit

import (
	"context"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Contract test kit for a ModelProviderV1 kind
// (apps/p4/src/api/v1/testing/model-provider-kit.ts).

// ModelProviderUnderTest configures ModelProviderCases.
type ModelProviderUnderTest struct {
	Host      host.Host
	Contract  *contracts.Contract
	Workspace roamapi.WorkspaceID
	Provider  roamapi.ThingID
	Maker     roamapi.P4Principal // Admin (Manage)
	Reader    roamapi.P4Principal // Read only
	Agent     roamapi.P4Principal // worker (Use)
}

// ModelProviderCases runs the ModelProviderV1 contract test suite against setup.
func ModelProviderCases(t *testing.T, name string, setup func(t *testing.T) ModelProviderUnderTest) {
	t.Helper()
	ctx := context.Background()

	holding := func(t *testing.T, under ModelProviderUnderTest, principal roamapi.P4Principal, fn func(ref *host.Reference)) {
		t.Helper()
		_, err := under.Host.Root(func(c host.Ctx) (any, error) {
			ref, err := c.Get(under.Contract, delta.JsonObjectOf(
				"workspace", string(under.Workspace),
				"thing", string(under.Provider),
			), host.GetOptions{})
			if err != nil {
				return nil, err
			}
			fn(ref)
			return nil, nil
		}, ctx, host.RootOptions{Principal: principalToChord(principal)})
		if err != nil {
			t.Fatalf("holding(%s): %v", principal.Kind, err)
		}
	}

	t.Run(name+": ModelProviderV1's contract", func(t *testing.T) {
		t.Run("shows everyone let in its info: its pi-ai provider, signed in, each model once", func(t *testing.T) {
			under := setup(t)
			holding(t, under, under.Reader, func(ref *host.Reference) {
				raw, err := ref.Member("info").Value()
				if err != nil {
					t.Fatalf("read info: %v", err)
				}
				obj, ok := raw.(*delta.JsonObject)
				if !ok || obj == nil {
					t.Fatalf("expected info object, got %T", raw)
				}
				providerType, _ := obj.Value("providerType").(string)
				providerName, _ := obj.Value("providerName").(string)
				status, _ := obj.Value("status").(string)
				if providerType == "" || providerName == "" {
					t.Fatalf("expected non-empty providerType and providerName, got %q / %q", providerType, providerName)
				}
				if status != "signedIn" {
					t.Fatalf("status = %q, want signedIn", status)
				}
				models, _ := obj.Value("models").([]any)
				seen := make(map[string]bool, len(models))
				for _, item := range models {
					mObj, _ := item.(*delta.JsonObject)
					id, _ := mObj.Value("model").(string)
					if seen[id] {
						t.Fatalf("duplicate model %q in info.models", id)
					}
					seen[id] = true
				}
			})
		})

		t.Run("gives the agents one request's auth (Use), and a person none", func(t *testing.T) {
			under := setup(t)
			holding(t, under, under.Agent, func(ref *host.Reference) {
				res, err := ref.Call("authorize", delta.JsonObjectOf(), ctx)
				if err != nil {
					t.Fatalf("agent authorize failed: %v", err)
				}
				ansObj, ok := res.(*delta.JsonObject)
				if !ok || ansObj == nil {
					t.Fatalf("expected authorize object, got %T", res)
				}
				authObj, _ := ansObj.Value("auth").(*delta.JsonObject)
				hasAuth := authObj != nil && (authObj.Value("apiKey") != nil || authObj.Value("headers") != nil || authObj.Value("baseUrl") != nil)
				hasEnv := ansObj.Value("env") != nil
				if !hasAuth && !hasEnv {
					t.Fatalf("authorize returned no auth or env payload")
				}
			})
			holding(t, under, under.Reader, func(ref *host.Reference) {
				granted, err := ref.Granted()
				if err != nil {
					t.Fatalf("reader granted: %v", err)
				}
				if granted["authorize"] {
					t.Fatalf("reader should not be granted authorize")
				}
			})
		})

		t.Run("gives signInAgain to Manage only, refusing an attempt that is no finished sign-in", func(t *testing.T) {
			under := setup(t)
			holding(t, under, under.Reader, func(ref *host.Reference) {
				granted, err := ref.Granted()
				if err != nil {
					t.Fatalf("reader granted: %v", err)
				}
				if granted["signInAgain"] {
					t.Fatalf("reader should not be granted signInAgain")
				}
			})
			holding(t, under, under.Maker, func(ref *host.Reference) {
				_, err := ref.Call("signInAgain", delta.JsonObjectOf("attempt", "no-such-attempt"), ctx)
				if err == nil {
					t.Fatalf("expected signInAgain with unknown attempt to fail")
				}
				if ce, ok := data.IsChordError(err); ok && ce.Code == data.CodeForbidden {
					t.Fatalf("maker should have Manage access to signInAgain, got forbidden: %v", err)
				}
				rawInfo, _ := ref.Member("info").Value()
				infoObj, _ := rawInfo.(*delta.JsonObject)
				if status, _ := infoObj.Value("status").(string); status != "signedIn" {
					t.Fatalf("status after failed signInAgain = %q, want signedIn", status)
				}
			})
		})
	})
}
