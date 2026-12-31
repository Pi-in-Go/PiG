// SPDX-License-Identifier: MIT

package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

func TestV2TransportStatusJSONContract(t *testing.T) {
	t.Run("camelCase publicBase and publicAddresses with duplicate origins and omitted empty fields", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")

		relayPrimary := &stubTransportBackend{
			kind: transport.BackendIroh,
			status: transport.Status{
				Kind:      transport.StatusOnline,
				PublicURL: "https://relay-primary.tailnet.ts.net",
				RelayKind: transport.PublicAddressKindRelay,
			},
		}
		relayDuplicate := &stubTransportBackend{
			kind: transport.BackendTSNet,
			status: transport.Status{
				Kind:      transport.StatusOnline,
				PublicURL: "https://relay-secondary.tailnet.ts.net",
				RelayKind: transport.PublicAddressKindRelay,
			},
		}
		hostPrimary := &stubTransportBackend{
			kind: transport.BackendLAN,
			status: transport.Status{
				Kind:      transport.StatusOnline,
				PublicURL: "https://roam.lan.internal:8799",
				RelayKind: transport.PublicAddressKindHost,
			},
		}
		hostDuplicate := &stubTransportBackend{
			kind: transport.BackendProxy,
			status: transport.Status{
				Kind:      transport.StatusOnline,
				PublicURL: "https://roam-dup.lan.internal:8799",
				RelayKind: transport.PublicAddressKindHost,
			},
		}

		srv, err := New(Config{
			Host:      "127.0.0.1",
			CWD:       t.TempDir(),
			Transport: relayPrimary,
			TransportBackends: []transport.Backend{
				relayDuplicate,
				hostPrimary,
				hostDuplicate,
			},
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/v2/transport/status", nil)
		req.RemoteAddr = ""
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v2/transport/status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(status): %v", err)
		}

		pubBase, ok := payload["publicBase"].(map[string]any)
		if !ok {
			t.Fatalf("publicBase = %T (%v), want JSON object", payload["publicBase"], payload["publicBase"])
		}
		assertExactMapKeys(t, "publicBase", pubBase, "base", "host", "relay", "duplicates")
		if pubBase["base"] != "https://relay-primary.tailnet.ts.net" {
			t.Errorf("publicBase.base = %#v, want relay primary origin", pubBase["base"])
		}
		if pubBase["relay"] != "https://relay-primary.tailnet.ts.net" {
			t.Errorf("publicBase.relay = %#v, want relay primary origin", pubBase["relay"])
		}
		if pubBase["host"] != "https://roam.lan.internal:8799" {
			t.Errorf("publicBase.host = %#v, want host primary origin", pubBase["host"])
		}
		dups, ok := pubBase["duplicates"].([]any)
		if !ok {
			t.Fatalf("publicBase.duplicates = %T (%v), want JSON array", pubBase["duplicates"], pubBase["duplicates"])
		}
		wantDups := []string{
			"relay:https://relay-secondary.tailnet.ts.net (kept https://relay-primary.tailnet.ts.net)",
			"host:https://roam-dup.lan.internal:8799 (kept https://roam.lan.internal:8799)",
		}
		if len(dups) != len(wantDups) {
			t.Fatalf("publicBase.duplicates = %v, want %v", dups, wantDups)
		}
		for i, want := range wantDups {
			if dups[i] != want {
				t.Errorf("publicBase.duplicates[%d] = %#v, want %q", i, dups[i], want)
			}
		}

		rawAddrs, ok := payload["publicAddresses"].([]any)
		if !ok {
			t.Fatalf("publicAddresses = %T (%v), want JSON array", payload["publicAddresses"], payload["publicAddresses"])
		}
		wantAddrs := []map[string]string{
			{"kind": "relay", "origin": "https://relay-primary.tailnet.ts.net", "source": "iroh"},
			{"kind": "relay", "origin": "https://relay-secondary.tailnet.ts.net", "source": "tsnet"},
			{"kind": "host", "origin": "https://roam.lan.internal:8799", "source": "lan"},
			{"kind": "host", "origin": "https://roam-dup.lan.internal:8799", "source": "proxy"},
		}
		if len(rawAddrs) != len(wantAddrs) {
			t.Fatalf("len(publicAddresses) = %d, want %d (%v)", len(rawAddrs), len(wantAddrs), rawAddrs)
		}
		for i, want := range wantAddrs {
			addr, ok := rawAddrs[i].(map[string]any)
			if !ok {
				t.Fatalf("publicAddresses[%d] = %T, want JSON object", i, rawAddrs[i])
			}
			assertExactMapKeys(t, "publicAddresses[i]", addr, "kind", "origin", "source")
			for k, v := range want {
				if addr[k] != v {
					t.Errorf("publicAddresses[%d][%q] = %#v, want %q", i, k, addr[k], v)
				}
			}
		}
	})

	t.Run("empty status omits empty publicBase fields", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")

		srv, err := New(Config{
			Host: "127.0.0.1",
			CWD:  t.TempDir(),
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/v2/transport/status", nil)
		req.RemoteAddr = ""
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v2/transport/status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(status): %v", err)
		}

		pubBase, ok := payload["publicBase"].(map[string]any)
		if !ok {
			t.Fatalf("publicBase = %T (%v), want JSON object", payload["publicBase"], payload["publicBase"])
		}
		assertExactMapKeys(t, "empty publicBase", pubBase)

		if rawAddrs := payload["publicAddresses"]; rawAddrs != nil {
			addrs, ok := rawAddrs.([]any)
			if !ok || len(addrs) != 0 {
				t.Fatalf("publicAddresses = %#v, want empty", rawAddrs)
			}
		}
	})

	t.Run("single host omits empty relay joinUrl and duplicates", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")

		hostStub := &stubTransportBackend{
			kind: transport.BackendLAN,
			status: transport.Status{
				Kind:      transport.StatusOnline,
				PublicURL: "https://roam.lan.internal:8799",
				RelayKind: transport.PublicAddressKindHost,
			},
		}

		srv, err := New(Config{
			Host:      "127.0.0.1",
			CWD:       t.TempDir(),
			Transport: hostStub,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/v2/transport/status", nil)
		req.RemoteAddr = ""
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v2/transport/status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}

		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(status): %v", err)
		}

		pubBase, ok := payload["publicBase"].(map[string]any)
		if !ok {
			t.Fatalf("publicBase = %T (%v), want JSON object", payload["publicBase"], payload["publicBase"])
		}
		assertExactMapKeys(t, "single-host publicBase", pubBase, "base", "host")
		if pubBase["base"] != "https://roam.lan.internal:8799" || pubBase["host"] != "https://roam.lan.internal:8799" {
			t.Errorf("single-host publicBase = %v, want base and host set to LAN origin", pubBase)
		}

		rawAddrs, ok := payload["publicAddresses"].([]any)
		if !ok || len(rawAddrs) != 1 {
			t.Fatalf("publicAddresses = %#v, want 1 entry", payload["publicAddresses"])
		}
		addr, ok := rawAddrs[0].(map[string]any)
		if !ok {
			t.Fatalf("publicAddresses[0] = %T, want JSON object", rawAddrs[0])
		}
		assertExactMapKeys(t, "single-host publicAddresses[0]", addr, "kind", "origin", "source")
		if addr["kind"] != "host" || addr["origin"] != "https://roam.lan.internal:8799" || addr["source"] != "lan" {
			t.Errorf("publicAddresses[0] = %v, want kind=host origin=https://roam.lan.internal:8799 source=lan", addr)
		}
	})
}

func assertExactMapKeys(t *testing.T, label string, m map[string]any, wantKeys ...string) {
	t.Helper()
	wantSet := make(map[string]struct{}, len(wantKeys))
	for _, k := range wantKeys {
		wantSet[k] = struct{}{}
		if _, ok := m[k]; !ok {
			t.Errorf("%s missing expected key %q (got %v)", label, k, m)
		}
	}
	for k := range m {
		if _, ok := wantSet[k]; !ok {
			t.Errorf("%s has unexpected key %q (got %v, want keys %v)", label, k, m, wantKeys)
		}
	}
}
