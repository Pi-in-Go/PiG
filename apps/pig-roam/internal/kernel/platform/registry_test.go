// SPDX-License-Identifier: MIT

package platform_test

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/platform"
)

func TestRelayRegistryValidationAndResolution(t *testing.T) {
	reg := platform.NewRelayRegistry(platform.RelayPolicy{PolicyLocked: false})

	invalidCases := []struct {
		name  string
		relay platform.Relay
	}{
		{
			name:  "missing id",
			relay: platform.Relay{Kind: "iroh", BaseURL: "https://relay.example.net"},
		},
		{
			name:  "missing kind",
			relay: platform.Relay{ID: "r1", BaseURL: "https://relay.example.net"},
		},
		{
			name:  "missing base url",
			relay: platform.Relay{ID: "r1", Kind: "iroh"},
		},
		{
			name:  "non-http scheme",
			relay: platform.Relay{ID: "r1", Kind: "iroh", BaseURL: "ws://relay.example.net"},
		},
		{
			name:  "userinfo in url",
			relay: platform.Relay{ID: "r1", Kind: "iroh", BaseURL: "https://user:pass@relay.example.net"},
		},
		{
			name:  "query in url",
			relay: platform.Relay{ID: "r1", Kind: "iroh", BaseURL: "https://relay.example.net?a=1"},
		},
		{
			name:  "fragment in url",
			relay: platform.Relay{ID: "r1", Kind: "iroh", BaseURL: "https://relay.example.net#frag"},
		},
		{
			name:  "invalid status",
			relay: platform.Relay{ID: "r1", Kind: "iroh", BaseURL: "https://relay.example.net", Status: "broken"},
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := reg.Register(tc.relay)
			if !errors.Is(err, platform.ErrInvalidEntry) {
				t.Fatalf("Register(%s) err = %v, want ErrInvalidEntry", tc.name, err)
			}
			var rerr *platform.RegistryError
			if !errors.As(err, &rerr) || rerr.Code != platform.CodeInvalidEntry {
				t.Fatalf("Register(%s) error code = %v, want %s", tc.name, err, platform.CodeInvalidEntry)
			}
		})
	}

	meta := map[string]string{"region": "eu-west"}
	if err := reg.Register(platform.Relay{
		ID:             "relay-b",
		Name:           "Relay B",
		Kind:           "IROH",
		BaseURL:        "https://relay-b.example.net/",
		Priority:       10,
		ProviderPlugin: "plugin-a",
		Status:         platform.RelayStatusActive,
		Metadata:       meta,
	}); err != nil {
		t.Fatalf("Register relay-b: %v", err)
	}
	// Mutating caller's metadata map must not mutate stored relay.
	meta["region"] = "mutated"

	if err := reg.Register(platform.Relay{
		ID:             "relay-a",
		Name:           "Relay A",
		Kind:           "tsnet",
		BaseURL:        "https://relay-a.example.net",
		Priority:       10,
		ProviderPlugin: "plugin-a",
		Status:         platform.RelayStatusDegraded,
	}); err != nil {
		t.Fatalf("Register relay-a: %v", err)
	}
	if err := reg.Register(platform.Relay{
		ID:             "relay-top",
		Name:           "Relay Top",
		Kind:           "custom",
		BaseURL:        "https://relay-top.example.net",
		Priority:       50,
		ProviderPlugin: "plugin-b",
	}); err != nil {
		t.Fatalf("Register relay-top: %v", err)
	}

	// Priority descending, then ID ascending.
	all := reg.List()
	if len(all) != 3 {
		t.Fatalf("List len = %d, want 3", len(all))
	}
	if all[0].ID != "relay-top" || all[1].ID != "relay-a" || all[2].ID != "relay-b" {
		t.Fatalf("unexpected List order: %+v", all)
	}
	if all[2].Kind != "iroh" || all[2].BaseURL != "https://relay-b.example.net" {
		t.Fatalf("unexpected normalized relay-b: %+v", all[2])
	}
	if all[2].Metadata["region"] != "eu-west" {
		t.Fatalf("metadata was mutated by caller: %+v", all[2].Metadata)
	}

	// Resolve returns only active relays; Get returns degraded relays too.
	if _, ok := reg.Resolve("relay-a"); ok {
		t.Fatalf("Resolve(degraded relay-a) = true, want false")
	}
	if _, ok := reg.Get("relay-a"); !ok {
		t.Fatalf("Get(degraded relay-a) = false, want true")
	}
	if got, ok := reg.Resolve("relay-top"); !ok || got.Status != platform.RelayStatusActive {
		t.Fatalf("Resolve(relay-top) = (%+v, %v), want active", got, ok)
	}

	active := reg.ResolveActive()
	if len(active) != 2 || active[0].ID != "relay-top" || active[1].ID != "relay-b" {
		t.Fatalf("ResolveActive = %+v, want [relay-top, relay-b]", active)
	}

	if !reg.Unregister("relay-a") {
		t.Fatalf("Unregister(relay-a) = false, want true")
	}
	if reg.Unregister("relay-a") {
		t.Fatalf("second Unregister(relay-a) = true, want false")
	}
}

func TestRelayRegistryPolicyLockedFailClosed(t *testing.T) {
	t.Run("locked with empty allowlists rejects all relays", func(t *testing.T) {
		reg := platform.NewRelayRegistry(platform.RelayPolicy{PolicyLocked: true})
		if !reg.PolicyLocked() {
			t.Fatalf("PolicyLocked() = false, want true")
		}
		err := reg.Register(platform.Relay{
			ID:             "r1",
			Kind:           "iroh",
			BaseURL:        "https://relay.example.net",
			ProviderPlugin: "custom-plugin",
		})
		if !errors.Is(err, platform.ErrPolicyLocked) {
			t.Fatalf("Register err = %v, want ErrPolicyLocked", err)
		}
		var rerr *platform.RegistryError
		if !errors.As(err, &rerr) || rerr.Code != platform.CodePolicyLocked {
			t.Fatalf("RegistryError = %v, want code %s", err, platform.CodePolicyLocked)
		}
	})

	t.Run("locked with kind and provider allowlists", func(t *testing.T) {
		reg := platform.NewRelayRegistry(platform.RelayPolicy{
			PolicyLocked:     true,
			AllowedKinds:     map[string]bool{"iroh": true, "tsnet": true},
			AllowedProviders: map[string]bool{"sovereign-relay": true},
		})

		// Allowed kind + allowed provider succeeds.
		if err := reg.Register(platform.Relay{
			ID:             "r-ok",
			Kind:           "iroh",
			BaseURL:        "https://relay.internal.example",
			ProviderPlugin: "sovereign-relay",
		}); err != nil {
			t.Fatalf("expected allowlisted relay to succeed, got: %v", err)
		}

		// Disallowed kind rejected fail-closed.
		err := reg.Register(platform.Relay{
			ID:             "r-bad-kind",
			Kind:           "portal",
			BaseURL:        "https://portal.example.net",
			ProviderPlugin: "sovereign-relay",
		})
		if !errors.Is(err, platform.ErrPolicyLocked) {
			t.Fatalf("disallowed kind err = %v, want ErrPolicyLocked", err)
		}

		// Disallowed provider rejected fail-closed.
		err = reg.Register(platform.Relay{
			ID:             "r-bad-provider",
			Kind:           "iroh",
			BaseURL:        "https://relay2.internal.example",
			ProviderPlugin: "untrusted-plugin",
		})
		if !errors.Is(err, platform.ErrPolicyLocked) {
			t.Fatalf("disallowed provider err = %v, want ErrPolicyLocked", err)
		}

		if got := len(reg.List()); got != 1 {
			t.Fatalf("List len = %d, want 1", got)
		}
	})
}

func TestRolePersonRegistryValidationLookupAndLocking(t *testing.T) {
	reg := platform.NewRolePersonRegistry()

	for _, tc := range []struct {
		name   string
		person platform.RolePerson
	}{
		{"empty id", platform.RolePerson{Subject: "sub-1", Role: "admin"}},
		{"empty subject", platform.RolePerson{ID: "p1", Role: "admin"}},
		{"empty role", platform.RolePerson{ID: "p1", Subject: "sub-1"}},
		{"whitespace only", platform.RolePerson{ID: " ", Subject: "sub-1", Role: "editor"}},
	} {
		if err := reg.Register(tc.person); !errors.Is(err, platform.ErrInvalidEntry) {
			t.Fatalf("Register(%s) err = %v, want ErrInvalidEntry", tc.name, err)
		}
	}

	if err := reg.Register(platform.RolePerson{
		ID:             "person-b",
		Subject:        "oidc:alice",
		DisplayName:    "Alice",
		Email:          "alice@example.net",
		Role:           "admin",
		Source:         "directory",
		ProviderPlugin: "gov-plugin",
		Locked:         true,
	}); err != nil {
		t.Fatalf("Register person-b: %v", err)
	}
	if err := reg.Register(platform.RolePerson{
		ID:             "person-a",
		Subject:        "oidc:bob",
		DisplayName:    "Bob",
		Role:           "viewer",
		ProviderPlugin: "gov-plugin",
	}); err != nil {
		t.Fatalf("Register person-a: %v", err)
	}

	// Locked person cannot be overwritten by a different provider plugin.
	err := reg.Register(platform.RolePerson{
		ID:             "person-b",
		Subject:        "oidc:alice",
		Role:           "viewer",
		ProviderPlugin: "other-plugin",
	})
	if !errors.Is(err, platform.ErrPolicyLocked) {
		t.Fatalf("overwrite locked person by different provider err = %v, want ErrPolicyLocked", err)
	}

	// Same provider plugin can update its own locked person.
	if err := reg.Register(platform.RolePerson{
		ID:             "person-b",
		Subject:        "oidc:alice",
		DisplayName:    "Alice Updated",
		Role:           "admin",
		ProviderPlugin: "gov-plugin",
		Locked:         true,
	}); err != nil {
		t.Fatalf("same provider update locked person err = %v", err)
	}

	list := reg.List()
	if len(list) != 2 || list[0].ID != "person-a" || list[1].ID != "person-b" {
		t.Fatalf("unexpected sorted List: %+v", list)
	}

	got, ok := reg.LookupBySubject("oidc:alice")
	if !ok || got.ID != "person-b" || got.DisplayName != "Alice Updated" {
		t.Fatalf("LookupBySubject = (%+v, %v)", got, ok)
	}
	if gotID, ok := reg.Lookup("person-a"); !ok || gotID.Role != "viewer" {
		t.Fatalf("Lookup(person-a) = (%+v, %v)", gotID, ok)
	}
	if !reg.Unregister("person-a") || reg.Unregister("person-a") {
		t.Fatalf("unexpected Unregister(person-a) results")
	}
}

func TestRelayedIdentityRegistryExpiryAndRelayBinding(t *testing.T) {
	var now atomic.Int64
	now.Store(1_000_000)

	regs := platform.NewRegistries(platform.Config{
		NowMs: func() int64 { return now.Load() },
	})

	// Unregistered RelayID is rejected fail-closed.
	err := regs.RelayedIdentities.Register(platform.RelayedIdentity{
		ID:            "rid-1",
		RelayID:       "missing-relay",
		RemoteSubject: "peer-1",
		VerifiedAt:    1_000_000,
		ExpiresAt:     1_060_000,
	})
	if !errors.Is(err, platform.ErrUnknownRelay) {
		t.Fatalf("Register with unknown relay err = %v, want ErrUnknownRelay", err)
	}

	// Register backing relay.
	if err := regs.Relays.Register(platform.Relay{
		ID:      "relay-1",
		Kind:    "iroh",
		BaseURL: "https://relay-1.example.net",
	}); err != nil {
		t.Fatalf("Register relay-1: %v", err)
	}

	// Expired identity is rejected fail-closed.
	err = regs.RelayedIdentities.Register(platform.RelayedIdentity{
		ID:            "rid-expired",
		RelayID:       "relay-1",
		RemoteSubject: "peer-expired",
		VerifiedAt:    900_000,
		ExpiresAt:     999_999,
	})
	if !errors.Is(err, platform.ErrIdentityExpired) {
		t.Fatalf("Register expired identity err = %v, want ErrIdentityExpired", err)
	}

	// Valid identity registers and resolves.
	if err := regs.RelayedIdentities.Register(platform.RelayedIdentity{
		ID:             "rid-valid",
		RelayID:        "relay-1",
		RemoteSubject:  "peer-ok",
		LocalPersonID:  "person-1",
		Audience:       "workspace:main",
		VerifiedAt:     1_000_000,
		ExpiresAt:      1_050_000,
		ProviderPlugin: "relay-auth",
	}); err != nil {
		t.Fatalf("Register valid identity: %v", err)
	}

	if got, ok := regs.RelayedIdentities.Resolve("rid-valid"); !ok || got.RemoteSubject != "peer-ok" {
		t.Fatalf("Resolve(rid-valid) = (%+v, %v), want ok", got, ok)
	}
	if got, ok := regs.RelayedIdentities.ResolveByRemoteSubject("relay-1", "peer-ok"); !ok || got.ID != "rid-valid" {
		t.Fatalf("ResolveByRemoteSubject = (%+v, %v), want rid-valid", got, ok)
	}

	// Advance clock past expiry: entry is automatically hidden from Resolve, List, and Snapshot.
	now.Store(1_050_000)
	if _, ok := regs.RelayedIdentities.Resolve("rid-valid"); ok {
		t.Fatalf("expected expired identity to fail Resolve")
	}
	if len(regs.RelayedIdentities.List()) != 0 {
		t.Fatalf("expected List() to omit expired identity")
	}
	if pruned := regs.RelayedIdentities.PruneExpired(); pruned != 1 {
		t.Fatalf("PruneExpired() = %d, want 1", pruned)
	}

	// Register a fresh identity and then unregister the backing relay: identity must not resolve.
	if err := regs.RelayedIdentities.Register(platform.RelayedIdentity{
		ID:            "rid-orphan",
		RelayID:       "relay-1",
		RemoteSubject: "peer-orphan",
		VerifiedAt:    1_050_000,
		ExpiresAt:     2_000_000,
	}); err != nil {
		t.Fatalf("Register rid-orphan: %v", err)
	}
	regs.Relays.Unregister("relay-1")
	if _, ok := regs.RelayedIdentities.Resolve("rid-orphan"); ok {
		t.Fatalf("expected identity on unregistered relay to fail Resolve")
	}
	if len(regs.Snapshot().RelayedIdentities) != 0 {
		t.Fatalf("expected Snapshot() to omit identity on unregistered relay")
	}
}

func TestPlatformRegistriesSnapshotImmutabilityAndDeterminism(t *testing.T) {
	regs := platform.NewRegistries(platform.Config{
		NowMs: func() int64 { return 1_000 },
	})
	if err := regs.Relays.Register(platform.Relay{
		ID:       "r1",
		Kind:     "iroh",
		BaseURL:  "https://r1.example.net",
		Metadata: map[string]string{"k": "v1"},
	}); err != nil {
		t.Fatalf("Register relay: %v", err)
	}
	if err := regs.RolePersons.Register(platform.RolePerson{
		ID:      "p1",
		Subject: "sub-1",
		Role:    "editor",
	}); err != nil {
		t.Fatalf("Register person: %v", err)
	}
	if err := regs.RelayedIdentities.Register(platform.RelayedIdentity{
		ID:            "id1",
		RelayID:       "r1",
		RemoteSubject: "remote-1",
		VerifiedAt:    1_000,
		ExpiresAt:     5_000,
	}); err != nil {
		t.Fatalf("Register identity: %v", err)
	}

	snap1 := regs.Snapshot()
	snap1.Relays[0].Metadata["k"] = "tampered"
	snap1.Relays[0].ID = "tampered"
	snap1.RolePersons[0].Role = "tampered"
	snap1.RelayedIdentities[0].RemoteSubject = "tampered"

	snap2 := regs.Snapshot()
	if snap2.Relays[0].ID != "r1" || snap2.Relays[0].Metadata["k"] != "v1" {
		t.Fatalf("snapshot mutation leaked into RelayRegistry: %+v", snap2.Relays[0])
	}
	if snap2.RolePersons[0].Role != "editor" {
		t.Fatalf("snapshot mutation leaked into RolePersonRegistry: %+v", snap2.RolePersons[0])
	}
	if snap2.RelayedIdentities[0].RemoteSubject != "remote-1" {
		t.Fatalf("snapshot mutation leaked into RelayedIdentityRegistry: %+v", snap2.RelayedIdentities[0])
	}

	summary := regs.Summary()
	if summary.Relays != 1 || summary.RolePersons != 1 || summary.RelayedIdentities != 1 || summary.PolicyLocked {
		t.Fatalf("unexpected Summary: %+v", summary)
	}
}

func TestPlatformRegistriesConcurrentRace(t *testing.T) {
	var now atomic.Int64
	now.Store(10_000)

	regs := platform.NewRegistries(platform.Config{
		NowMs: func() int64 { return now.Load() },
	})

	if err := regs.Relays.Register(platform.Relay{
		ID:      "anchor-relay",
		Kind:    "iroh",
		BaseURL: "https://anchor.example.net",
	}); err != nil {
		t.Fatalf("Register anchor-relay: %v", err)
	}

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range 32 {
				rid := fmt.Sprintf("relay-%d-%d", worker, i%4)
				_ = regs.Relays.Register(platform.Relay{
					ID:       rid,
					Kind:     "iroh",
					BaseURL:  fmt.Sprintf("https://%s.example.net", rid),
					Priority: i,
					Metadata: map[string]string{"worker": fmt.Sprintf("%d", worker)},
				})
				pid := fmt.Sprintf("person-%d-%d", worker, i%4)
				_ = regs.RolePersons.Register(platform.RolePerson{
					ID:             pid,
					Subject:        "sub-" + pid,
					Role:           "editor",
					ProviderPlugin: "race-plugin",
				})
				iid := fmt.Sprintf("ident-%d-%d", worker, i%4)
				_ = regs.RelayedIdentities.Register(platform.RelayedIdentity{
					ID:            iid,
					RelayID:       "anchor-relay",
					RemoteSubject: "remote-" + iid,
					VerifiedAt:    10_000,
					ExpiresAt:     100_000,
				})
				snap := regs.Snapshot()
				if len(snap.Relays) > 0 && snap.Relays[0].Metadata != nil {
					snap.Relays[0].Metadata["mutated"] = "yes"
				}
				_, _ = regs.Relays.Resolve(rid)
				_, _ = regs.RolePersons.LookupBySubject("sub-" + pid)
				_, _ = regs.RelayedIdentities.Resolve(iid)
				if i%3 == 0 {
					regs.Relays.Unregister(rid)
					regs.RolePersons.Unregister(pid)
					regs.RelayedIdentities.Unregister(iid)
				}
				if i%7 == 0 {
					regs.RelayedIdentities.PruneExpired()
				}
			}
		}(g)
	}
	wg.Wait()
}
