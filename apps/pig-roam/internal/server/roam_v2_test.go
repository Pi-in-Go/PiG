// SPDX-License-Identifier: MIT

package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/platform"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

func TestV2PlatformRegistriesHTTPAuthAndSnapshot(t *testing.T) {
	relayStub := &stubTransportBackend{
		kind: transport.BackendIroh,
		status: transport.Status{
			Kind:      transport.StatusOnline,
			PublicURL: "https://relay-edge.example.net",
			RelayKind: transport.PublicAddressKindRelay,
		},
	}

	srv, err := New(Config{
		Host:      "127.0.0.1",
		CWD:       t.TempDir(),
		Transport: relayStub,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := srv.Handler()

	// 1. Unauthenticated remote request must fail closed with 401.
	unauthReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/_v2/api/platform/registries", nil)
	unauthReq.RemoteAddr = "10.9.8.7:54321"
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /_v2/api/platform/registries = %d, want 401 (body=%s)", unauthRec.Code, unauthRec.Body.String())
	}

	// 2. Non-GET/HEAD method on authenticated owner request returns 405.
	postReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8799/_v2/api/platform/registries", nil)
	postReq.RemoteAddr = ""
	postRec := httptest.NewRecorder()
	h.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /_v2/api/platform/registries = %d, want 405", postRec.Code)
	}

	// 3. Populate platform registries via the in-process accessor.
	regs := srv.PlatformRegistries()
	if regs == nil {
		t.Fatalf("PlatformRegistries() returned nil")
	}
	nowMs := time.Now().UnixMilli()
	if err := regs.Relays.Register(platform.Relay{
		ID:             "relay-primary",
		Name:           "Primary Relay",
		Kind:           "iroh",
		BaseURL:        "https://relay-primary.example.net",
		Priority:       100,
		ProviderPlugin: "custom-relay-plugin",
		Metadata:       map[string]string{"tier": "primary"},
	}); err != nil {
		t.Fatalf("Register relay: %v", err)
	}
	if err := regs.RolePersons.Register(platform.RolePerson{
		ID:             "person-admin",
		Subject:        "oidc:admin@example.net",
		DisplayName:    "Site Admin",
		Email:          "admin@example.net",
		Role:           "admin",
		Source:         "directory",
		ProviderPlugin: "identity-plugin",
		Locked:         true,
	}); err != nil {
		t.Fatalf("Register role person: %v", err)
	}
	if err := regs.RelayedIdentities.Register(platform.RelayedIdentity{
		ID:             "ident-1",
		RelayID:        "relay-primary",
		RemoteSubject:  "peer:ed25519:abc",
		LocalPersonID:  "person-admin",
		Audience:       "workspace:default",
		VerifiedAt:     nowMs - 1_000,
		ExpiresAt:      nowMs + 60_000,
		ProviderPlugin: "relay-auth-plugin",
	}); err != nil {
		t.Fatalf("Register relayed identity: %v", err)
	}

	// 4. Authenticated owner GET returns 200 with all 4 registries + policy state.
	authReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/_v2/api/platform/registries", nil)
	authReq.RemoteAddr = ""
	authRec := httptest.NewRecorder()
	h.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusOK {
		t.Fatalf("authenticated GET /_v2/api/platform/registries = %d, want 200 (body=%s)", authRec.Code, authRec.Body.String())
	}

	var resp v2PlatformRegistriesResponse
	if err := json.Unmarshal(authRec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode platform registries response: %v", err)
	}
	if resp.Lane != transport.LanePersonal || resp.PolicyLocked {
		t.Fatalf("unexpected lane/policyLocked: lane=%q locked=%v", resp.Lane, resp.PolicyLocked)
	}
	if len(resp.PublicAddresses) != 1 || resp.PublicAddresses[0].Origin != "https://relay-edge.example.net" {
		t.Fatalf("unexpected publicAddresses: %+v", resp.PublicAddresses)
	}
	if len(resp.Relays) != 1 || resp.Relays[0].ID != "relay-primary" || resp.Relays[0].Metadata["tier"] != "primary" {
		t.Fatalf("unexpected relays: %+v", resp.Relays)
	}
	if len(resp.RolePersons) != 1 || resp.RolePersons[0].ID != "person-admin" || !resp.RolePersons[0].Locked {
		t.Fatalf("unexpected rolePersons: %+v", resp.RolePersons)
	}
	if len(resp.RelayedIdentities) != 1 || resp.RelayedIdentities[0].ID != "ident-1" {
		t.Fatalf("unexpected relayedIdentities: %+v", resp.RelayedIdentities)
	}

	// 5. /api/v2/transport/status includes backwards-compatible platformRegistries summary counts.
	statusReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/v2/transport/status", nil)
	statusReq.RemoteAddr = ""
	statusRec := httptest.NewRecorder()
	h.ServeHTTP(statusRec, statusReq)
	if statusRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v2/transport/status = %d, want 200", statusRec.Code)
	}
	var statusResp v2TransportStatusResponse
	if err := json.Unmarshal(statusRec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("decode transport status response: %v", err)
	}
	if statusResp.PlatformRegistries.Relays != 1 ||
		statusResp.PlatformRegistries.RolePersons != 1 ||
		statusResp.PlatformRegistries.RelayedIdentities != 1 {
		t.Fatalf("unexpected platformRegistries summary: %+v", statusResp.PlatformRegistries)
	}

	// 6. Concurrent HTTP reads + in-process writes under -race.
	var wg sync.WaitGroup
	for g := range 6 {
		wg.Add(2)
		go func(worker int) {
			defer wg.Done()
			for i := range 16 {
				id := fmt.Sprintf("relay-race-%d-%d", worker, i%3)
				_ = regs.Relays.Register(platform.Relay{
					ID:      id,
					Kind:    "iroh",
					BaseURL: fmt.Sprintf("https://%s.example.net", id),
				})
				if i%2 == 0 {
					regs.Relays.Unregister(id)
				}
			}
		}(g)
		go func() {
			defer wg.Done()
			for range 16 {
				r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/_v2/api/platform/registries", nil)
				r.RemoteAddr = ""
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != http.StatusOK {
					t.Errorf("concurrent GET /_v2/api/platform/registries = %d", w.Code)
				}
			}
		}()
	}
	wg.Wait()
}

func TestV2PlatformRegistriesPolicyLockedServer(t *testing.T) {
	srv, err := New(Config{
		Host: "127.0.0.1",
		CWD:  t.TempDir(),
		PlatformRelayPolicy: platform.RelayPolicy{
			PolicyLocked:     true,
			AllowedKinds:     map[string]bool{"iroh": true},
			AllowedProviders: map[string]bool{"approved-plugin": true},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	regs := srv.PlatformRegistries()
	if !regs.Relays.PolicyLocked() {
		t.Fatalf("expected PolicyLocked() == true")
	}

	if err := regs.Relays.Register(platform.Relay{
		ID:             "disallowed",
		Kind:           "portal",
		BaseURL:        "https://portal.example.net",
		ProviderPlugin: "approved-plugin",
	}); !errors.Is(err, platform.ErrPolicyLocked) {
		t.Fatalf("expected disallowed relay kind to fail with ErrPolicyLocked, got: %v", err)
	}

	if err := regs.Relays.Register(platform.Relay{
		ID:             "allowed",
		Kind:           "iroh",
		BaseURL:        "https://relay.internal.example",
		ProviderPlugin: "approved-plugin",
	}); err != nil {
		t.Fatalf("expected allowlisted relay to succeed, got: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/_v2/api/platform/registries", nil)
	req.RemoteAddr = ""
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /_v2/api/platform/registries = %d, want 200", rec.Code)
	}
	var resp v2PlatformRegistriesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !resp.PolicyLocked {
		t.Fatalf("expected response policyLocked=true")
	}
	if len(resp.Relays) != 1 || resp.Relays[0].ID != "allowed" {
		t.Fatalf("unexpected relays in policy-locked response: %+v", resp.Relays)
	}
}
