package transport

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoopbackBridgeMarkAndHeaderScrubbing(t *testing.T) {
	var (
		gotID      VerifiedIdentity
		gotHasID   bool
		gotHeaders http.Header
		gotHost    string
	)
	downstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID, gotHasID = IdentityFromContext(r.Context())
		gotHeaders = r.Header.Clone()
		gotHost = r.Host
		w.WriteHeader(http.StatusOK)
	})

	var bridge *LoopbackBridge
	var err error
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bridge.Middleware(downstream).ServeHTTP(w, r)
	})
	bridge, err = NewLoopbackBridge(mux, "roam.studio.internal")
	if err != nil {
		t.Fatalf("NewLoopbackBridge: %v", err)
	}

	t.Run("strips spoofed headers and forwards verified identity", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "https://roam.studio.internal/api/status", nil)
		req.Host = "roam.studio.internal"
		req.Header.Set("Cookie", "session=spoofed")
		req.Header.Set("Forwarded", "for=1.2.3.4;host=evil.example")
		req.Header.Set("X-Forwarded-For", "1.2.3.4")
		req.Header.Set("X-Forwarded-Host", "evil.example")
		req.Header.Set("X-Forwarded-Proto", "http")
		req.Header.Set("X-Pi-Radius-Subject", "spoofed-owner")
		req.Header.Set("X-PiG-Transport-Mark", "forged-mark")
		req.Header.Set("X-PiG-Transport-Subject", "spoofed-subject")
		req.Header.Set("X-PiG-Transport-Role", "owner")
		req.Header.Set("Connection", "X-Custom-Hop")
		req.Header.Set("X-Custom-Hop", "should-be-dropped")
		req.Header.Set("Keep-Alive", "timeout=5")
		req.Header.Set("Accept", "application/json")

		rec := httptest.NewRecorder()
		bridge.Forward(rec, req, VerifiedIdentity{
			Provider: "iroh",
			Subject:  "peer-ed25519-abc",
			RoleHint: "peer",
			Origin:   "https://roam.studio.internal",
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("Forward status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if !gotHasID {
			t.Fatalf("expected VerifiedIdentity in context")
		}
		if gotID.Provider != "iroh" || gotID.Subject != "peer-ed25519-abc" || gotID.RoleHint != "peer" {
			t.Fatalf("unexpected identity: %+v", gotID)
		}
		if gotHost != "127.0.0.1" {
			t.Fatalf("expected loopback host 127.0.0.1, got %q", gotHost)
		}
		if gotHeaders.Get(HeaderRemoteMark) != "" {
			t.Fatalf("raw RemoteMark secret leaked to downstream handler")
		}
		for _, forbidden := range []string{
			"Cookie", "Forwarded", "X-Forwarded-For", "X-Forwarded-Proto",
			"X-Pi-Radius-Subject", "Connection", "X-Custom-Hop", "Keep-Alive",
		} {
			if gotHeaders.Get(forbidden) != "" {
				t.Errorf("untrusted header %q was not scrubbed: %q", forbidden, gotHeaders.Get(forbidden))
			}
		}
		if gotHeaders.Get(HeaderForwardedHost) != "roam.studio.internal" {
			t.Errorf("X-Forwarded-Host = %q, want roam.studio.internal", gotHeaders.Get(HeaderForwardedHost))
		}
		if gotHeaders.Get("Accept") != "application/json" {
			t.Errorf("safe header Accept was unexpectedly dropped")
		}
	})

	t.Run("rejects forged or missing RemoteMark with 403", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			mark string
		}{
			{"missing", ""},
			{"short", base64.RawURLEncoding.EncodeToString([]byte("short"))},
			{"wrong-32-bytes", base64.RawURLEncoding.EncodeToString(make([]byte, RemoteMarkBytes))},
		} {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/status", nil)
			req.Header.Set(HeaderProvider, "iroh")
			req.Header.Set(HeaderSubject, "attacker")
			if tc.mark != "" {
				req.Header.Set(HeaderRemoteMark, tc.mark)
			}
			rec := httptest.NewRecorder()
			bridge.Middleware(downstream).ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s: status = %d, want 403", tc.name, rec.Code)
			}
		}
	})

	t.Run("rejects DNS-rebinding disallowed Host with 421", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://evil.rebind.example/api/status", nil)
		req.Host = "evil.rebind.example"
		rec := httptest.NewRecorder()
		bridge.Forward(rec, req, VerifiedIdentity{
			Provider: "iroh",
			Subject:  "peer-1",
			RoleHint: "peer",
		})
		if rec.Code != http.StatusMisdirectedRequest {
			t.Fatalf("DNS-rebinding host status = %d, want 421", rec.Code)
		}

		// Also verify HostGuardMiddleware directly.
		guard := HostGuardMiddleware(bridge.AllowedHosts, downstream)
		rec2 := httptest.NewRecorder()
		guard.ServeHTTP(rec2, req)
		if rec2.Code != http.StatusMisdirectedRequest {
			t.Fatalf("HostGuardMiddleware status = %d, want 421", rec2.Code)
		}
	})

	t.Run("passes unmarked local loopback requests without identity", func(t *testing.T) {
		gotHasID = true
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/status", nil)
		rec := httptest.NewRecorder()
		bridge.Middleware(downstream).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("local loopback status = %d, want 200", rec.Code)
		}
		if gotHasID {
			t.Fatalf("local unmarked request must not receive a VerifiedIdentity")
		}
	})

	t.Run("concurrent Forward calls are race-safe", func(t *testing.T) {
		var wg sync.WaitGroup
		var okCount atomic.Int64
		concurrentTarget := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if id, ok := IdentityFromContext(r.Context()); ok && id.Provider == "iroh" {
				okCount.Add(1)
			}
			w.WriteHeader(http.StatusOK)
		})
		var b2 *LoopbackBridge
		h2 := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b2.Middleware(concurrentTarget).ServeHTTP(w, r)
		})
		b2, err := NewLoopbackBridge(h2, "roam.local")
		if err != nil {
			t.Fatal(err)
		}
		for i := range 24 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				req := httptest.NewRequest(http.MethodGet, "http://roam.local/ping", nil)
				req.Host = "roam.local"
				req.Header.Set("Cookie", "spoof=1")
				rec := httptest.NewRecorder()
				b2.Forward(rec, req, VerifiedIdentity{
					Provider: "iroh",
					Subject:  fmt.Sprintf("peer-%d", idx),
					RoleHint: "peer",
				})
				if rec.Code != http.StatusOK {
					t.Errorf("worker %d status = %d, want 200", idx, rec.Code)
				}
			}(i)
		}
		wg.Wait()
		if okCount.Load() != 24 {
			t.Fatalf("okCount = %d, want 24", okCount.Load())
		}
	})

	t.Run("preserves canonical verified browser origin across Forward and Middleware", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "https://roam.studio.internal/api/workspace/select", nil)
		req.Host = "roam.studio.internal"
		req.RemoteAddr = "127.0.0.1:54321"
		req.Header.Set("Origin", "https://roam.studio.internal")
		req.Header.Set("X-Forwarded-Host", "evil.example")
		req.Header.Set("X-PiG-Transport-Origin", "https://evil.example")

		rec := httptest.NewRecorder()
		bridge.Forward(rec, req, VerifiedIdentity{
			Provider: "iroh",
			Subject:  "peer-ed25519-nav",
			RoleHint: "owner",
			Origin:   "HTTPS://Roam.Studio.Internal:443/",
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("Forward status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if !gotHasID {
			t.Fatalf("expected VerifiedIdentity in context")
		}
		if gotID.Origin != "https://roam.studio.internal" {
			t.Fatalf("gotID.Origin = %q, want https://roam.studio.internal", gotID.Origin)
		}
		if gotHeaders.Get("Origin") != "https://roam.studio.internal" {
			t.Fatalf("downstream Origin header = %q, want https://roam.studio.internal", gotHeaders.Get("Origin"))
		}
		if !MatchesVerifiedOrigin(gotHeaders.Get("Origin"), gotID.Origin) {
			t.Fatalf("expected MatchesVerifiedOrigin to accept same-origin navigation")
		}
		if MatchesVerifiedOrigin("https://evil.example", gotID.Origin) {
			t.Fatalf("expected MatchesVerifiedOrigin to reject cross-origin host")
		}
		if MatchesVerifiedOrigin("http://roam.studio.internal", gotID.Origin) {
			t.Fatalf("expected MatchesVerifiedOrigin to reject downgraded scheme")
		}
		if MatchesVerifiedOrigin("http://127.0.0.1", gotID.Origin) {
			t.Fatalf("expected MatchesVerifiedOrigin to reject loopback origin when configured origin is remote")
		}
		if MatchesVerifiedOrigin("https://roam.studio.internal/path", gotID.Origin) {
			t.Fatalf("expected MatchesVerifiedOrigin to reject path in Origin header")
		}
	})
}

func TestFourLanePolicyEnforcement(t *testing.T) {
	// Verify all four canonical lanes parse cleanly.
	for _, raw := range []string{"personal", "enterprise", "sandbox", "sovereign"} {
		lane, err := ParseLane(raw)
		if err != nil || string(lane) != raw {
			t.Fatalf("ParseLane(%q) = (%q, %v)", raw, lane, err)
		}
	}
	if _, err := ParseLane("unknown-lane"); err == nil {
		t.Fatalf("expected invalid lane to fail")
	}

	// Sovereign hard locks.
	sm := DefaultLanePolicy(LaneSovereign)
	if !sm.Locked {
		t.Fatalf("sovereign policy must be locked by default")
	}
	if err := sm.ValidateBackend(BackendPortal, BackendConfig{Lane: LaneSovereign}); err == nil {
		t.Fatalf("sovereign must hard-block portal backend")
	}
	if err := sm.ValidateBackend(BackendIroh, BackendConfig{
		Lane:      LaneSovereign,
		RelayMode: RelayModeDefault,
	}); err == nil {
		t.Fatalf("sovereign must hard-block iroh public default relays")
	}
	if err := sm.ValidateBackend(BackendIroh, BackendConfig{
		Lane:      LaneSovereign,
		RelayMode: RelayModeCustom,
		RelayURLs: []string{"https://use1-1.relay.iroh.network"},
		Discovery: DiscoveryNone,
	}); err == nil {
		t.Fatalf("sovereign must hard-block public n0 relay hostnames even in custom mode")
	}
	if err := sm.ValidateBackend(BackendIroh, BackendConfig{
		Lane:      LaneSovereign,
		RelayMode: RelayModeNone,
		Discovery: DiscoveryPkarr,
	}); err == nil {
		t.Fatalf("sovereign must hard-block public pkarr discovery")
	}
	if err := sm.ValidateBackend(BackendIroh, BackendConfig{
		Lane:      LaneSovereign,
		RelayMode: RelayModeCustom,
		RelayURLs: []string{"https://relay.sovereign.internal"},
		Discovery: DiscoveryMDNS,
	}); err != nil {
		t.Fatalf("sovereign should allow internal custom relay + mdns: %v", err)
	}
	if err := sm.ValidateBackend(BackendIroh, BackendConfig{
		Lane:      LaneSovereign,
		RelayMode: RelayModeNone,
		Discovery: DiscoveryNone,
	}); err != nil {
		t.Fatalf("sovereign should allow relay_mode=none + discovery=none: %v", err)
	}
	if err := sm.ValidateBackend(BackendLAN, BackendConfig{
		Lane:        LaneSovereign,
		TrustedLAN:  true,
		TLSRequired: false,
	}); err == nil {
		t.Fatalf("sovereign must refuse plaintext trusted_lan")
	}
	if err := sm.ValidateBackend(BackendLAN, BackendConfig{
		Lane:        LaneSovereign,
		TLSRequired: true,
	}); err != nil {
		t.Fatalf("sovereign should allow TLS LAN: %v", err)
	}
	if err := sm.ValidateBackend(BackendTSNet, BackendConfig{
		Lane:       LaneSovereign,
		ControlURL: "",
	}); err == nil {
		t.Fatalf("sovereign must refuse tsnet without Headscale control_url")
	}
	if err := sm.ValidateBackend(BackendTSNet, BackendConfig{
		Lane:       LaneSovereign,
		ControlURL: "https://controlplane.tailscale.com",
	}); err == nil {
		t.Fatalf("sovereign must refuse public tailscale.com control plane")
	}
	if err := sm.ValidateBackend(BackendTSNet, BackendConfig{
		Lane:       LaneSovereign,
		ControlURL: "https://headscale.sovereign.internal",
	}); err != nil {
		t.Fatalf("sovereign should allow self-hosted Headscale control_url: %v", err)
	}
	if err := sm.ValidateBackend(BackendProxy, BackendConfig{
		Lane: LaneSovereign,
	}); err != nil {
		t.Fatalf("sovereign should allow proxy backend: %v", err)
	}

	// Non-sovereign lanes allow public relays and portal.
	for _, lane := range []Lane{LanePersonal, LaneEnterprise, LaneSandbox} {
		p := DefaultLanePolicy(lane)
		if err := p.ValidateBackend(BackendPortal, BackendConfig{Lane: lane}); err != nil {
			t.Errorf("lane %q should allow portal: %v", lane, err)
		}
		if err := p.ValidateBackend(BackendIroh, BackendConfig{
			Lane:      lane,
			RelayMode: RelayModeDefault,
			Discovery: DiscoveryPkarr,
		}); err != nil {
			t.Errorf("lane %q should allow default iroh relay + pkarr: %v", lane, err)
		}
	}
}

func TestPublicAddressesRankingAndHostsMax(t *testing.T) {
	resolved := ResolvePublicAddresses([]PublicAddress{
		{Kind: PublicAddressKindHost, Origin: "https://roam.lan.internal"},
		{Kind: PublicAddressKindRelay, Origin: "https://node.tailnet.ts.net", JoinURL: "https://node.tailnet.ts.net/join"},
		{Kind: PublicAddressKindHost, Origin: "https://duplicate.lan.internal"},
	})
	if resolved.Base != "https://node.tailnet.ts.net" {
		t.Fatalf("Base = %q, want relay origin", resolved.Base)
	}
	if resolved.Host != "https://roam.lan.internal" {
		t.Fatalf("Host = %q, want first host origin", resolved.Host)
	}
	if resolved.Relay != "https://node.tailnet.ts.net" {
		t.Fatalf("Relay = %q, want relay origin", resolved.Relay)
	}
	if len(resolved.Duplicates) != 1 {
		t.Fatalf("expected 1 duplicate reported, got %v", resolved.Duplicates)
	}

	// HOSTS_MAX = 32 enforcement.
	if HostsMax != 32 {
		t.Fatalf("HostsMax = %d, want 32", HostsMax)
	}
	thirtyTwo := make([]string, 0, HostsMax)
	for i := range HostsMax {
		thirtyTwo = append(thirtyTwo, fmt.Sprintf("host-%02d.studio.internal", i))
	}
	hosts, err := ApplyHostsChange(nil, thirtyTwo, nil)
	if err != nil {
		t.Fatalf("ApplyHostsChange(32 hosts): %v", err)
	}
	if len(hosts) != HostsMax {
		t.Fatalf("len(hosts) = %d, want %d", len(hosts), HostsMax)
	}
	if _, err := ApplyHostsChange(hosts, []string{"host-32.studio.internal"}, nil); err == nil {
		t.Fatalf("expected 33rd host to fail HOSTS_MAX")
	}
	// Atomic remove + add at boundary succeeds.
	swapped, err := ApplyHostsChange(hosts, []string{"host-32.studio.internal"}, []string{"host-00.studio.internal"})
	if err != nil || len(swapped) != HostsMax {
		t.Fatalf("atomic swap at HOSTS_MAX failed: len=%d err=%v", len(swapped), err)
	}

	// Invalid hostnames rejected.
	for _, bad := range []string{"UPPER.example", "https://roam.example", "roam.example/path", "roam.example:99999", "-bad.example"} {
		if _, err := ValidateHost(bad); err == nil {
			t.Errorf("ValidateHost(%q) should fail", bad)
		}
	}
}

func TestPublicAddressAndPublicBaseJSON(t *testing.T) {
	t.Run("PublicAddress full camelCase keys including joinUrl", func(t *testing.T) {
		raw, err := json.Marshal(PublicAddress{
			Kind:    PublicAddressKindRelay,
			Origin:  "https://node.tailnet.ts.net",
			Base:    "https://node.tailnet.ts.net",
			JoinURL: "https://node.tailnet.ts.net/join",
			Source:  "iroh",
		})
		if err != nil {
			t.Fatalf("json.Marshal(PublicAddress): %v", err)
		}
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("json.Unmarshal: %v", err)
		}
		want := map[string]string{
			"kind":    "relay",
			"origin":  "https://node.tailnet.ts.net",
			"base":    "https://node.tailnet.ts.net",
			"joinUrl": "https://node.tailnet.ts.net/join",
			"source":  "iroh",
		}
		if len(got) != len(want) {
			t.Fatalf("PublicAddress JSON keys = %v, want exact keys %v", got, want)
		}
		for k, w := range want {
			if got[k] != w {
				t.Errorf("PublicAddress[%q] = %#v, want %q", k, got[k], w)
			}
		}
	})

	t.Run("PublicAddress omits empty optional fields", func(t *testing.T) {
		raw, err := json.Marshal(PublicAddress{
			Kind:   PublicAddressKindHost,
			Origin: "https://roam.lan.internal",
		})
		if err != nil {
			t.Fatalf("json.Marshal(PublicAddress): %v", err)
		}
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("json.Unmarshal: %v", err)
		}
		if len(got) != 2 || got["kind"] != "host" || got["origin"] != "https://roam.lan.internal" {
			t.Fatalf("PublicAddress with empty optionals = %v, want only kind and origin", got)
		}
		for _, omitted := range []string{"base", "joinUrl", "source", "Kind", "Origin", "Base", "JoinURL", "Source"} {
			if _, ok := got[omitted]; ok {
				t.Errorf("unexpected key %q in PublicAddress JSON: %v", omitted, got)
			}
		}
	})

	t.Run("PublicBase full camelCase keys with duplicates and joinUrl", func(t *testing.T) {
		resolved := ResolvePublicAddresses([]PublicAddress{
			{Kind: PublicAddressKindHost, Origin: "https://roam.lan.internal"},
			{Kind: PublicAddressKindRelay, Origin: "https://node.tailnet.ts.net", JoinURL: "https://node.tailnet.ts.net/join"},
			{Kind: PublicAddressKindHost, Origin: "https://duplicate.lan.internal"},
		})
		raw, err := json.Marshal(resolved)
		if err != nil {
			t.Fatalf("json.Marshal(PublicBase): %v", err)
		}
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("json.Unmarshal: %v", err)
		}
		if len(got) != 5 {
			t.Fatalf("PublicBase JSON = %v, want 5 camelCase keys", got)
		}
		if got["base"] != "https://node.tailnet.ts.net" {
			t.Errorf("base = %#v, want relay origin", got["base"])
		}
		if got["host"] != "https://roam.lan.internal" {
			t.Errorf("host = %#v, want host origin", got["host"])
		}
		if got["relay"] != "https://node.tailnet.ts.net" {
			t.Errorf("relay = %#v, want relay origin", got["relay"])
		}
		if got["joinUrl"] != "https://node.tailnet.ts.net/join" {
			t.Errorf("joinUrl = %#v, want join URL", got["joinUrl"])
		}
		dups, ok := got["duplicates"].([]any)
		if !ok || len(dups) != 1 || dups[0] != "host:https://duplicate.lan.internal (kept https://roam.lan.internal)" {
			t.Errorf("duplicates = %#v, want 1 host duplicate entry", got["duplicates"])
		}
		for _, forbidden := range []string{"Base", "Host", "Relay", "JoinURL", "joinURL", "Duplicates"} {
			if _, ok := got[forbidden]; ok {
				t.Errorf("unexpected key %q in PublicBase JSON: %v", forbidden, got)
			}
		}
	})

	t.Run("PublicBase omits empty fields and nil duplicates", func(t *testing.T) {
		raw, err := json.Marshal(ResolvePublicAddresses(nil))
		if err != nil {
			t.Fatalf("json.Marshal(empty PublicBase): %v", err)
		}
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("json.Unmarshal: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("empty PublicBase JSON = %v, want {}", got)
		}

		hostOnlyRaw, err := json.Marshal(ResolvePublicAddresses([]PublicAddress{
			{Kind: PublicAddressKindHost, Origin: "https://roam.lan.internal"},
		}))
		if err != nil {
			t.Fatalf("json.Marshal(host-only PublicBase): %v", err)
		}
		var hostOnly map[string]any
		if err := json.Unmarshal(hostOnlyRaw, &hostOnly); err != nil {
			t.Fatalf("json.Unmarshal: %v", err)
		}
		if len(hostOnly) != 2 || hostOnly["base"] != "https://roam.lan.internal" || hostOnly["host"] != "https://roam.lan.internal" {
			t.Fatalf("host-only PublicBase JSON = %v, want only base and host", hostOnly)
		}
	})
}

func TestLANIPSelectionPriority(t *testing.T) {
	t.Run("prefers Tailscale CGNAT over RFC1918 and global", func(t *testing.T) {
		got := SelectPrimaryLANIPv4([]net.IP{
			net.ParseIP("127.0.0.1"),
			net.ParseIP("169.254.10.20"),
			net.ParseIP("203.0.113.5"),
			net.ParseIP("192.168.1.42"),
			net.ParseIP("10.0.0.8"),
			net.ParseIP("100.100.55.12"),
			net.ParseIP("fe80::1"),
		})
		if got == nil || got.String() != "100.100.55.12" {
			t.Fatalf("SelectPrimaryLANIPv4 = %v, want 100.100.55.12", got)
		}
	})

	t.Run("prefers RFC1918 over global IPv4", func(t *testing.T) {
		got := SelectPrimaryLANIPv4([]net.IP{
			net.ParseIP("198.51.100.9"),
			net.ParseIP("172.20.10.4"),
			net.ParseIP("224.0.0.251"),
		})
		if got == nil || got.String() != "172.20.10.4" {
			t.Fatalf("SelectPrimaryLANIPv4 = %v, want 172.20.10.4", got)
		}
	})

	t.Run("falls back to global unicast IPv4", func(t *testing.T) {
		got := SelectPrimaryLANIPv4([]net.IP{
			net.ParseIP("127.0.0.1"),
			net.ParseIP("0.0.0.0"),
			net.ParseIP("198.51.100.9"),
		})
		if got == nil || got.String() != "198.51.100.9" {
			t.Fatalf("SelectPrimaryLANIPv4 = %v, want 198.51.100.9", got)
		}
	})

	t.Run("explicit non-loopback host overrides discovery", func(t *testing.T) {
		host, err := ResolveAdvertisedHost("192.168.50.10", func() (net.IP, error) {
			return nil, errors.New("should not be called")
		})
		if err != nil || host != "192.168.50.10" {
			t.Fatalf("ResolveAdvertisedHost = (%q, %v), want (192.168.50.10, nil)", host, err)
		}
	})

	t.Run("LANBackend enforces auth and advertises selected IP", func(t *testing.T) {
		b := NewLANBackend()
		b.discoverIP = func() (net.IP, error) { return net.ParseIP("100.77.1.2"), nil }

		// Missing auth must fail closed.
		if err := b.Start(context.Background(), BackendConfig{
			Lane:        LanePersonal,
			BindHost:    "0.0.0.0",
			ListenPort:  8799,
			TLSRequired: true,
			AuthEnabled: false,
			HasOwner:    true,
		}, nil); err == nil {
			t.Fatalf("expected LANBackend.Start to refuse AuthEnabled=false")
		}

		if err := b.Start(context.Background(), BackendConfig{
			Lane:        LanePersonal,
			BindHost:    "0.0.0.0",
			ListenPort:  8799,
			TLSRequired: true,
			AuthEnabled: true,
			HasOwner:    true,
		}, nil); err != nil {
			t.Fatalf("LANBackend.Start: %v", err)
		}
		st := b.Status()
		if st.Kind != StatusOnline || st.PublicURL != "https://100.77.1.2:8799" || st.RelayKind != PublicAddressKindHost {
			t.Fatalf("unexpected LAN status: %+v", st)
		}

		// Pair returns the reachable LAN URL for ordinary sign-in with no faux token or role grant.
		art, err := b.Pair(context.Background(), PairOptions{RoleHint: "admin", TTL: time.Minute})
		if err != nil {
			t.Fatalf("LANBackend.Pair: %v", err)
		}
		if art.Provider != string(BackendLAN) || art.URL != "https://100.77.1.2:8799/" {
			t.Fatalf("unexpected LAN pair artifact provider/url: %+v", art)
		}
		if art.Token != "" || art.Ticket != "" || art.RoleHint != "" || !art.ExpiresAt.IsZero() {
			t.Fatalf("LANBackend.Pair must not mint faux tokens, tickets, roles, or expiry: %+v", art)
		}

		if err := b.Stop(context.Background()); err != nil {
			t.Fatalf("LANBackend.Stop: %v", err)
		}
		if _, err := b.Pair(context.Background(), PairOptions{RoleHint: "viewer"}); err == nil {
			t.Fatalf("expected offline LANBackend.Pair to fail")
		}
	})
}

func TestProxyBackendValidationAndLock(t *testing.T) {
	p := NewProxyBackend()
	if err := p.Start(context.Background(), BackendConfig{
		Lane:              LaneSovereign,
		AuthEnabled:       true,
		HasOwner:          true,
		Hosts:             []string{"roam.sovereign.internal"},
		TrustedProxyCIDRs: []string{"10.10.0.0/24", "127.0.0.1/32"},
	}, nil); err != nil {
		t.Fatalf("ProxyBackend.Start: %v", err)
	}

	// Sovereign locks host mutations.
	if _, err := p.UpdateHosts([]string{"other.sovereign.internal"}, nil); err == nil {
		t.Fatalf("expected locked ProxyBackend to refuse UpdateHosts")
	}

	// Trusted proxy + allowed host + matching HTTPS origin succeeds.
	okReq := httptest.NewRequest(http.MethodPost, "https://roam.sovereign.internal/api/chat", nil)
	okReq.RemoteAddr = "10.10.0.5:44321"
	okReq.Header.Set(HeaderForwardedHost, "roam.sovereign.internal")
	okReq.Header.Set("Origin", "https://roam.sovereign.internal")
	if err := p.ValidateRequest(okReq); err != nil {
		t.Fatalf("ValidateRequest(valid) = %v, want nil", err)
	}

	// Untrusted proxy peer rejected.
	badPeer := okReq.Clone(context.Background())
	badPeer.RemoteAddr = "192.168.1.99:5555"
	if err := p.ValidateRequest(badPeer); err == nil {
		t.Fatalf("expected untrusted proxy peer to be rejected")
	}

	// Disallowed host rejected.
	badHost := okReq.Clone(context.Background())
	badHost.Header.Set(HeaderForwardedHost, "evil.example")
	if err := p.ValidateRequest(badHost); err == nil {
		t.Fatalf("expected disallowed host to be rejected")
	}

	// HTTP (non-HTTPS) origin rejected.
	badOrigin := okReq.Clone(context.Background())
	badOrigin.Header.Set("Origin", "http://roam.sovereign.internal")
	if err := p.ValidateRequest(badOrigin); err == nil {
		t.Fatalf("expected non-HTTPS origin to be rejected")
	}
}

func TestTailscaleExternalLocalAPIClient(t *testing.T) {
	tsAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/localapi/v0/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"BackendState":   "Running",
				"MagicDNSSuffix": "sovereign.internal",
				"Self": map[string]any{
					"DNSName":      "roam-node.sovereign.internal.",
					"TailscaleIPs": []string{"100.64.0.10"},
				},
			})
		case "/localapi/v0/whois":
			if r.URL.Query().Get("addr") == "100.64.0.42:51234" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Node":        map[string]any{"ID": 7, "Name": "laptop.sovereign.internal."},
					"UserProfile": map[string]any{"LoginName": "alice@sovereign.internal", "DisplayName": "Alice"},
				})
				return
			}
			http.Error(w, "unknown peer", http.StatusNotFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer tsAPI.Close()

	var forwardedID VerifiedIdentity
	var bridge *LoopbackBridge
	target := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bridge.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			forwardedID, _ = IdentityFromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(w, r)
	})
	var err error
	bridge, err = NewLoopbackBridge(target, "roam-node.sovereign.internal")
	if err != nil {
		t.Fatal(err)
	}

	client := NewTailscaleHTTPClient(tsAPI.URL, "https://headscale.sovereign.internal", tsAPI.Client())
	tb := NewTailscaleBackend(client)
	if err := tb.Start(context.Background(), BackendConfig{
		Lane:        LaneSovereign,
		AuthEnabled: true,
		HasOwner:    true,
		ControlURL:  "https://headscale.sovereign.internal",
	}, bridge); err != nil {
		t.Fatalf("TailscaleBackend.Start: %v", err)
	}
	st := tb.Status()
	if st.Kind != StatusOnline || st.PublicURL != "https://roam-node.sovereign.internal" || st.RelayKind != PublicAddressKindRelay {
		t.Fatalf("unexpected tailscale status: %+v", st)
	}
	link, err := tb.Pair(t.Context(), PairOptions{RoleHint: "admin", TTL: time.Minute})
	if err != nil || link.URL != st.PublicURL || link.RoleHint != "" || link.Token != "" || link.Ticket != "" || !link.ExpiresAt.IsZero() {
		t.Fatalf("tailnet sharing should provide the sign-in URL without a grant: %+v, %v", link, err)
	}
	if tb.ControlURL() != "https://headscale.sovereign.internal" {
		t.Fatalf("ControlURL = %q, want headscale URL", tb.ControlURL())
	}

	// Authorized WhoIs peer succeeds.
	req := httptest.NewRequest(http.MethodGet, "https://roam-node.sovereign.internal/api/ping", nil)
	req.Host = "roam-node.sovereign.internal"
	req.RemoteAddr = "100.64.0.42:51234"
	rec := httptest.NewRecorder()
	tb.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || forwardedID.Subject != "alice@sovereign.internal" {
		t.Fatalf("ServeHTTP authorized = (%d, %+v), want (200, alice@sovereign.internal)", rec.Code, forwardedID)
	}

	// Revoke immediately blocks subsequent requests.
	if err := tb.Revoke(context.Background(), "alice@sovereign.internal"); err != nil {
		t.Fatal(err)
	}
	rec2 := httptest.NewRecorder()
	tb.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("ServeHTTP after Revoke = %d, want 403", rec2.Code)
	}
}

func TestIrohPairingSingleUseAndImmediateRevocation(t *testing.T) {
	if ALPNIrohHTTP != "pig-roam/http/1" || ALPNIrohPair != "pig-roam/pair/1" || ALPNIrohSync != "pig-roam/sync/1" {
		t.Fatalf("unexpected ALPN constants: %q %q %q", ALPNIrohHTTP, ALPNIrohPair, ALPNIrohSync)
	}

	var bridge *LoopbackBridge
	var gotID VerifiedIdentity
	target := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bridge.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotID, _ = IdentityFromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(w, r)
	})
	var err error
	bridge, err = NewLoopbackBridge(target)
	if err != nil {
		t.Fatal(err)
	}

	driver := NewLoopbackIrohDriver()
	ib := NewIrohBackend(driver)

	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	var nowMu sync.Mutex
	ib.Pairing().now = func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}

	if err := ib.Start(context.Background(), BackendConfig{
		Lane:        LaneSandbox,
		AuthEnabled: true,
		HasOwner:    true,
		RelayMode:   RelayModeCustom,
		RelayURLs:   []string{"https://relay.studio.internal"},
		Discovery:   DiscoveryMDNS,
	}, bridge); err != nil {
		t.Fatalf("IrohBackend.Start: %v", err)
	}
	if st := ib.Status(); st.Kind != StatusOnline || !strings.HasPrefix(st.PublicURL, "iroh://") {
		t.Fatalf("unexpected iroh status: %+v", st)
	}

	// Mint 256-bit single-use token.
	art, err := ib.Pair(context.Background(), PairOptions{
		RoleHint: "editor",
		TTL:      10 * time.Minute, // must clamp to MaxPairingTTL (5m)
		Label:    "coop-guest",
	})
	if err != nil {
		t.Fatalf("Pair: %v", err)
	}
	rawTok, err := base64.RawURLEncoding.DecodeString(art.Token)
	if err != nil || len(rawTok) != PairingTokenBytes {
		t.Fatalf("pairing token must be 256-bit (32 bytes), got len=%d err=%v", len(rawTok), err)
	}
	if art.ExpiresAt.Sub(now) != MaxPairingTTL {
		t.Fatalf("TTL = %v, want clamped %v", art.ExpiresAt.Sub(now), MaxPairingTTL)
	}

	// First redeem succeeds.
	peerID := "peer-ed25519-001122334455"
	peer, err := ib.CompletePair(art.Token, peerID)
	if err != nil {
		t.Fatalf("CompletePair: %v", err)
	}
	if peer.EndpointID != peerID || peer.RoleHint != "editor" {
		t.Fatalf("unexpected AuthorizedPeer: %+v", peer)
	}

	// Second redeem of the same token MUST fail (single-use).
	if _, err := ib.CompletePair(art.Token, "peer-attacker"); err == nil {
		t.Fatalf("expected second redeem of single-use token to fail")
	}

	// Expired token MUST fail.
	art2, err := ib.Pair(context.Background(), PairOptions{RoleHint: "viewer", TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	nowMu.Lock()
	now = now.Add(2 * time.Minute)
	nowMu.Unlock()
	if _, err := ib.CompletePair(art2.Token, "peer-late"); err == nil {
		t.Fatalf("expected expired pairing token to fail")
	}

	// Track an active peer session and verify authorized HTTP stream works.
	var tornDown atomic.Bool
	driver.RegisterPeerSession(peerID, func() { tornDown.Store(true) })

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/session", nil)
	rec := httptest.NewRecorder()
	ib.HandleHTTPStream(rec, req, peerID)
	if rec.Code != http.StatusOK || gotID.Subject != peerID || gotID.RoleHint != "editor" {
		t.Fatalf("HandleHTTPStream(authorized) = (%d, %+v)", rec.Code, gotID)
	}

	// Immediate revocation: tears down active connection AND blocks new streams.
	if err := ib.Revoke(context.Background(), peerID); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if !tornDown.Load() || driver.ClosedCount(peerID) != 1 {
		t.Fatalf("expected active peer session torn down immediately (tornDown=%v, closed=%d)", tornDown.Load(), driver.ClosedCount(peerID))
	}
	rec2 := httptest.NewRecorder()
	ib.HandleHTTPStream(rec2, req, peerID)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("HandleHTTPStream after Revoke = %d, want 403", rec2.Code)
	}

	if err := ib.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}
