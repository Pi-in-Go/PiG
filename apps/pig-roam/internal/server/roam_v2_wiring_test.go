package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/platform"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/webui"
)

type stubTransportBackend struct {
	kind   transport.BackendKind
	status transport.Status
}

func (b *stubTransportBackend) Kind() transport.BackendKind { return b.kind }
func (b *stubTransportBackend) Start(context.Context, transport.BackendConfig, *transport.LoopbackBridge) error {
	return nil
}
func (b *stubTransportBackend) Stop(context.Context) error { return nil }
func (b *stubTransportBackend) Status() transport.Status   { return b.status }
func (b *stubTransportBackend) Pair(context.Context, transport.PairOptions) (transport.PairArtifact, error) {
	return transport.PairArtifact{}, nil
}
func (b *stubTransportBackend) Revoke(context.Context, string) error { return nil }

const (
	v2ForbiddenInlineStyle  = "style" + "="
	v2ForbiddenUnsafeInline = "'unsafe-" + "inline'"
)

var v2CSPNonceRe = regexp.MustCompile(`'nonce-([A-Za-z0-9_-]+)'`)

func TestRoamV2WebUIServesWithStrictCSPAndNoInlineStyles(t *testing.T) {
	srv, err := New(Config{
		Host: "127.0.0.1",
		CWD:  t.TempDir(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := srv.Handler()

	seenNonces := make(map[string]struct{}, 4)
	for i := range 4 {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/_v2/", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: GET /_v2/ status = %d, want 200 (body=%s)", i, rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Fatalf("request %d: Content-Type = %q, want text/html; charset=utf-8", i, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("request %d: Cache-Control = %q, want no-store", i, cc)
		}
		if xfo := rec.Header().Get("X-Frame-Options"); xfo != "DENY" {
			t.Fatalf("request %d: X-Frame-Options = %q, want DENY", i, xfo)
		}
		if xcto := rec.Header().Get("X-Content-Type-Options"); xcto != "nosniff" {
			t.Fatalf("request %d: X-Content-Type-Options = %q, want nosniff", i, xcto)
		}

		csp := rec.Header().Get("Content-Security-Policy")
		if err := webui.ValidateCSP(csp); err != nil {
			t.Fatalf("request %d: ValidateCSP(%q): %v", i, csp, err)
		}
		m := v2CSPNonceRe.FindStringSubmatch(csp)
		if len(m) != 2 {
			t.Fatalf("request %d: could not extract nonce from CSP %q", i, csp)
		}
		nonce := m[1]
		if _, dup := seenNonces[nonce]; dup {
			t.Fatalf("request %d: duplicate CSP nonce %q", i, nonce)
		}
		seenNonces[nonce] = struct{}{}

		body := rec.Body.String()
		if strings.Contains(body, "{{CSP_NONCE}}") {
			t.Fatalf("request %d: unreplaced CSP nonce placeholder in HTML", i)
		}
		if !strings.Contains(body, `nonce="`+nonce+`"`) {
			t.Fatalf("request %d: HTML missing script nonce %q", i, nonce)
		}
		if strings.Contains(body, v2ForbiddenInlineStyle) {
			t.Fatalf("request %d: HTML contains forbidden inline style attribute", i)
		}
	}

	// Verify embedded JS and CSS bundles are served under /_v2/.
	for _, tc := range []struct {
		path string
		ct   string
	}{
		{"/_v2/app.js", "application/javascript; charset=utf-8"},
		{"/_v2/app.css", "text/css; charset=utf-8"},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799"+tc.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); got != tc.ct {
			t.Fatalf("GET %s Content-Type = %q, want %q", tc.path, got, tc.ct)
		}
		if rec.Header().Get("ETag") == "" {
			t.Fatalf("GET %s missing ETag header", tc.path)
		}
		if strings.Contains(rec.Body.String(), v2ForbiddenInlineStyle) {
			t.Fatalf("GET %s contains forbidden inline style attribute", tc.path)
		}
	}
}

func TestNoInlineStyleInRoamV2WebUI(t *testing.T) {
	srv, err := New(Config{
		Host: "127.0.0.1",
		CWD:  t.TempDir(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := srv.Handler()

	for _, p := range []string{"/_v2/", "/_v2/app.js", "/_v2/app.css"} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799"+p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}
		body := rec.Body.String()
		if strings.Contains(body, v2ForbiddenInlineStyle) {
			t.Fatalf("GET %s contains forbidden inline style attribute", p)
		}
		if strings.Contains(strings.ToLower(rec.Header().Get("Content-Security-Policy")), v2ForbiddenUnsafeInline) {
			t.Fatalf("GET %s CSP contains forbidden unsafe-inline directive", p)
		}
	}
}

func startTestTransportRuntime(t *testing.T, disableChord bool) (*runtime.Runtime, string, string) {
	t.Helper()
	iso := t.TempDir()
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "roam-v2-transport-test",
		IsolatedRoot: iso,
		CWD:          work,
		Minimal:      true,
		DisableChord: disableChord,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	})
	return rt, iso, work
}

func waitForBackendStatus(t *testing.T, b transport.Backend, want transport.StatusKind) transport.Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st := b.Status()
		if st.Kind == want {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for backend %q status %q (got %+v)", b.Kind(), want, b.Status())
	return transport.Status{}
}

func TestRoamV2TransportStatusAndPairing(t *testing.T) {
	rt, iso, work := startTestTransportRuntime(t, false)

	lanStub := &stubTransportBackend{
		kind: transport.BackendLAN,
		status: transport.Status{
			Kind:      transport.StatusOnline,
			PublicURL: "https://roam.lan.internal:8799",
			RelayKind: transport.PublicAddressKindHost,
		},
	}
	irohBackend := transport.NewIrohBackend(transport.NewLoopbackIrohDriver())

	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          work,
		IsolatedRoot: iso,
		Runtime:      rt,
		Transport:    lanStub,
		TransportSpecs: []TransportBackendSpec{
			{
				Kind:    transport.BackendIroh,
				Backend: irohBackend,
				Config: transport.BackendConfig{
					RelayMode: transport.RelayModeCustom,
					RelayURLs: []string{"https://relay.example.internal"},
					Discovery: transport.DiscoveryNone,
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ln, _, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()
	t.Cleanup(func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		_ = srv.Shutdown(shutCtx)
		<-serveErrCh
	})
	irohStatus := waitForBackendStatus(t, irohBackend, transport.StatusOnline)
	h := srv.Handler()

	// Iroh identifies its endpoint, but a browser needs the LAN origin.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/v2/transport/status", nil)
	req.RemoteAddr = "" // trusted in-process caller
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v2/transport/status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	var statusResp v2TransportStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("decode status response: %v", err)
	}
	if statusResp.Lane != transport.LanePersonal {
		t.Fatalf("lane = %q, want %q", statusResp.Lane, transport.LanePersonal)
	}
	if statusResp.LanePolicy.Locked {
		t.Fatalf("personal lane policy should not be locked")
	}
	if len(statusResp.Rank) != 2 || statusResp.Rank[0] != "relay" || statusResp.Rank[1] != "host" {
		t.Fatalf("rank = %v, want [relay host]", statusResp.Rank)
	}
	var foundIroh bool
	for _, backend := range statusResp.Backends {
		if backend.Kind == transport.BackendIroh {
			foundIroh = backend.Status == transport.StatusOnline && backend.PublicURL == irohStatus.PublicURL
		}
	}
	if !foundIroh {
		t.Fatalf("missing live Iroh endpoint %q in %+v", irohStatus.PublicURL, statusResp.Backends)
	}
	if addrs := statusResp.PublicAddresses; len(addrs) != 1 || addrs[0].Kind != transport.PublicAddressKindHost || addrs[0].Origin != lanStub.status.PublicURL {
		t.Fatalf("browser origins = %+v, want only %q", addrs, lanStub.status.PublicURL)
	}
	if base := statusResp.PublicBase; base.Base != lanStub.status.PublicURL || base.Host != lanStub.status.PublicURL || base.Relay != "" {
		t.Fatalf("publicBase = %+v, want LAN host without a browser relay", base)
	}

	// 2. POST /api/v2/transport/pair mints a real single-use pairing token via the selected backend.Pair.
	pairReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8799/api/v2/transport/pair", strings.NewReader(`{"role":"editor","ttlSeconds":120}`))
	pairReq.RemoteAddr = ""
	pairReq.Header.Set("Content-Type", "application/json")
	pairRec := httptest.NewRecorder()
	h.ServeHTTP(pairRec, pairReq)
	if pairRec.Code != http.StatusOK {
		t.Fatalf("POST /api/v2/transport/pair = %d, want 200 (body=%s)", pairRec.Code, pairRec.Body.String())
	}

	var pairResp v2PairResponse
	if err := json.Unmarshal(pairRec.Body.Bytes(), &pairResp); err != nil {
		t.Fatalf("decode pair response: %v", err)
	}
	if pairResp.Backend != transport.BackendIroh {
		t.Fatalf("backend = %q, want %q", pairResp.Backend, transport.BackendIroh)
	}
	if pairResp.Ticket == "" || pairResp.Token == "" {
		t.Fatalf("expected non-empty ticket and token, got %+v", pairResp)
	}
	if pairResp.Role != "editor" {
		t.Fatalf("role = %q, want editor", pairResp.Role)
	}
	if pairResp.URL != irohStatus.PublicURL {
		t.Fatalf("pair url = %q, want live iroh endpoint URL %q", pairResp.URL, irohStatus.PublicURL)
	}

	// Single-use redemption succeeds once on the real Iroh backend and rejects replay.
	peer, err := irohBackend.CompletePair(pairResp.Token, "peer-ed25519-1")
	if err != nil {
		t.Fatalf("CompletePair first attempt: %v", err)
	}
	if peer.RoleHint != "editor" || peer.EndpointID != "peer-ed25519-1" {
		t.Fatalf("unexpected authorized peer: %+v", peer)
	}
	if _, err := srv.PairingManager().Redeem(pairResp.Token, "peer-ed25519-2"); err == nil {
		t.Fatalf("expected replay of single-use pairing token to fail")
	}

	// TTL > 5 minutes, negative TTL, and integer overflow TTL are all refused with 400.
	for _, body := range []string{
		`{"role":"viewer","ttlSeconds":600}`,
		`{"role":"viewer","ttlSeconds":-1}`,
		`{"role":"viewer","ttlSeconds":9223372036854775807}`,
	} {
		badTTLReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8799/api/v2/transport/pair", strings.NewReader(body))
		badTTLReq.RemoteAddr = ""
		badTTLReq.Header.Set("Content-Type", "application/json")
		badTTLRec := httptest.NewRecorder()
		h.ServeHTTP(badTTLRec, badTTLReq)
		if badTTLRec.Code != http.StatusBadRequest {
			t.Fatalf("POST /api/v2/transport/pair body=%s status = %d, want 400", body, badTTLRec.Code)
		}
	}

	// Spoofed X-PiG-Transport-* header without valid RemoteMark fails closed with 403.
	spoofReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/_v2/", nil)
	spoofReq.Header.Set(transport.HeaderProvider, "iroh")
	spoofReq.Header.Set(transport.HeaderSubject, "forged-owner")
	spoofRec := httptest.NewRecorder()
	h.ServeHTTP(spoofRec, spoofReq)
	if spoofRec.Code != http.StatusForbidden {
		t.Fatalf("spoofed transport header status = %d, want 403", spoofRec.Code)
	}

	// Concurrent -race safety check across status, pair, and /_v2/.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(3)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/_v2/", nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Errorf("concurrent GET /_v2/ = %d", w.Code)
			}
		}()
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/v2/transport/status", nil)
			r.RemoteAddr = ""
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Errorf("concurrent GET /api/v2/transport/status = %d", w.Code)
			}
		}()
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8799/api/v2/transport/pair", strings.NewReader(`{"role":"viewer","ttlSeconds":60}`))
			r.RemoteAddr = ""
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Errorf("concurrent POST /api/v2/transport/pair = %d", w.Code)
			}
		}()
	}
	wg.Wait()
}

func TestRoamV2SovereignRejectsDisallowedRelayAndPortal(t *testing.T) {
	disallowed := []struct {
		name string
		spec TransportBackendSpec
	}{
		{
			name: "portal backend hard-blocked",
			spec: TransportBackendSpec{
				Kind: transport.BackendPortal,
				Config: transport.BackendConfig{
					AuthEnabled: true,
					HasOwner:    true,
					GatewayURL:  "https://portal.enterprise.example",
				},
			},
		},
		{
			name: "iroh public default relay hard-blocked",
			spec: TransportBackendSpec{
				Kind: transport.BackendIroh,
				Config: transport.BackendConfig{
					AuthEnabled: true,
					HasOwner:    true,
					RelayMode:   transport.RelayModeDefault,
					Discovery:   transport.DiscoveryNone,
				},
			},
		},
		{
			name: "iroh public pkarr discovery hard-blocked",
			spec: TransportBackendSpec{
				Kind: transport.BackendIroh,
				Config: transport.BackendConfig{
					AuthEnabled: true,
					HasOwner:    true,
					RelayMode:   transport.RelayModeCustom,
					RelayURLs:   []string{"https://relay.sovereign.internal"},
					Discovery:   transport.DiscoveryPkarr,
				},
			},
		},
		{
			name: "plaintext trusted_lan hard-blocked",
			spec: TransportBackendSpec{
				Kind: transport.BackendLAN,
				Config: transport.BackendConfig{
					AuthEnabled: true,
					HasOwner:    true,
					BindHost:    "10.0.0.5",
					TrustedLAN:  true,
					TLSRequired: false,
				},
			},
		},
		{
			name: "tsnet without Headscale control_url hard-blocked",
			spec: TransportBackendSpec{
				Kind: transport.BackendTSNet,
				Config: transport.BackendConfig{
					AuthEnabled: true,
					HasOwner:    true,
					ControlURL:  "",
				},
			},
		},
	}

	for _, tc := range disallowed {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(Config{
				Host:           "127.0.0.1",
				CWD:            t.TempDir(),
				Lane:           transport.LaneSovereign,
				TransportSpecs: []TransportBackendSpec{tc.spec},
			})
			if err == nil {
				t.Fatalf("expected server.New in sovereign lane to reject %s", tc.name)
			}
		})
	}

	// Even a compliant sovereign remote spec is rejected without a live runtime owner/sign-in,
	// regardless of caller-supplied AuthEnabled/HasOwner flags.
	if _, err := New(Config{
		Host: "127.0.0.1",
		CWD:  t.TempDir(),
		Lane: transport.LaneSovereign,
		TransportSpecs: []TransportBackendSpec{
			{
				Kind:    transport.BackendIroh,
				Backend: transport.NewIrohBackend(transport.NewLoopbackIrohDriver()),
				Config: transport.BackendConfig{
					AuthEnabled: true,
					HasOwner:    true,
					RelayMode:   transport.RelayModeCustom,
					RelayURLs:   []string{"https://relay.sovereign.internal"},
					Discovery:   transport.DiscoveryNone,
				},
			},
		},
	}); err == nil {
		t.Fatalf("expected compliant sovereign remote spec without runtime owner to be rejected")
	}

	// Compliant self-hosted custom relay config is accepted in sovereign lane when runtime auth + world owner exist.
	rt, iso, work := startTestTransportRuntime(t, false)
	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          work,
		IsolatedRoot: iso,
		Runtime:      rt,
		Lane:         transport.LaneSovereign,
		TransportSpecs: []TransportBackendSpec{
			{
				Kind:    transport.BackendIroh,
				Backend: transport.NewIrohBackend(transport.NewLoopbackIrohDriver()),
				Config: transport.BackendConfig{
					RelayMode: transport.RelayModeCustom,
					RelayURLs: []string{"https://relay.sovereign.internal"},
					Discovery: transport.DiscoveryNone,
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("compliant sovereign config rejected: %v", err)
	}

	// Wired status endpoint reports locked sovereign policy.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/v2/transport/status", nil)
	req.RemoteAddr = ""
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v2/transport/status = %d, want 200", rec.Code)
	}
	var st v2TransportStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if st.Lane != transport.LaneSovereign || !st.LanePolicy.Locked || st.LanePolicy.AllowPortal || st.LanePolicy.AllowPublicRelays {
		t.Fatalf("unexpected sovereign policy: %+v", st.LanePolicy)
	}

	// Wired pair endpoint rejects portal backend in sovereign lane with 403.
	pairReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8799/api/v2/transport/pair", strings.NewReader(`{"role":"viewer","backend":"portal"}`))
	pairReq.RemoteAddr = ""
	pairReq.Header.Set("Content-Type", "application/json")
	pairRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(pairRec, pairReq)
	if pairRec.Code != http.StatusForbidden {
		t.Fatalf("POST /api/v2/transport/pair with portal in sovereign = %d, want 403 (body=%s)", pairRec.Code, pairRec.Body.String())
	}

	// Dynamic ValidateTransportBackend also rejects public relay in sovereign.
	if err := srv.ValidateTransportBackend(transport.BackendIroh, transport.BackendConfig{
		AuthEnabled: true,
		HasOwner:    true,
		RelayMode:   transport.RelayModeDefault,
	}); err == nil {
		t.Fatalf("expected ValidateTransportBackend to reject default public relay in sovereign")
	}
}

func TestLockedLanePlatformRelayPolicyEnforcement(t *testing.T) {
	newRelay := func(id, kind, provider string) platform.Relay {
		return platform.Relay{
			ID:             id,
			Name:           id,
			Kind:           kind,
			BaseURL:        "https://" + id + ".sovereign.internal",
			ProviderPlugin: provider,
			Status:         platform.RelayStatusActive,
		}
	}

	t.Run("no custom PlatformRelayPolicy enforces lane allowed kinds", func(t *testing.T) {
		srv, err := New(Config{
			Host: "127.0.0.1",
			CWD:  t.TempDir(),
			Lane: transport.LaneSovereign,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if err := srv.PlatformRegistries().Relays.Register(newRelay("r-portal", "portal", "portal-plugin")); !errors.Is(err, platform.ErrPolicyLocked) {
			t.Fatalf("portal relay err = %v, want ErrPolicyLocked", err)
		}
		if err := srv.PlatformRegistries().Relays.Register(newRelay("r-iroh", "iroh", "iroh-plugin")); err != nil {
			t.Fatalf("iroh relay err = %v, want nil", err)
		}
	})

	t.Run("AllowedProviders alone still enforces lane allowed kinds", func(t *testing.T) {
		srv, err := New(Config{
			Host: "127.0.0.1",
			CWD:  t.TempDir(),
			Lane: transport.LaneSovereign,
			PlatformRelayPolicy: platform.RelayPolicy{
				AllowedProviders: map[string]bool{"corp-relay": true},
			},
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if err := srv.PlatformRegistries().Relays.Register(newRelay("r-portal", "portal", "corp-relay")); !errors.Is(err, platform.ErrPolicyLocked) {
			t.Fatalf("portal relay from approved provider err = %v, want ErrPolicyLocked", err)
		}
		if err := srv.PlatformRegistries().Relays.Register(newRelay("r-iroh-ok", "iroh", "corp-relay")); err != nil {
			t.Fatalf("iroh relay from approved provider err = %v, want nil", err)
		}
		if err := srv.PlatformRegistries().Relays.Register(newRelay("r-iroh-bad", "iroh", "unapproved-provider")); !errors.Is(err, platform.ErrPolicyLocked) {
			t.Fatalf("iroh relay from unapproved provider err = %v, want ErrPolicyLocked", err)
		}
	})

	t.Run("narrower AllowedKinds restricts further within lane policy", func(t *testing.T) {
		srv, err := New(Config{
			Host: "127.0.0.1",
			CWD:  t.TempDir(),
			Lane: transport.LaneSovereign,
			PlatformRelayPolicy: platform.RelayPolicy{
				AllowedKinds: map[string]bool{"iroh": true},
			},
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if err := srv.PlatformRegistries().Relays.Register(newRelay("r-portal", "portal", "corp-relay")); !errors.Is(err, platform.ErrPolicyLocked) {
			t.Fatalf("portal relay err = %v, want ErrPolicyLocked", err)
		}
		if err := srv.PlatformRegistries().Relays.Register(newRelay("r-lan", "lan", "corp-relay")); !errors.Is(err, platform.ErrPolicyLocked) {
			t.Fatalf("lan relay err = %v, want ErrPolicyLocked", err)
		}
		if err := srv.PlatformRegistries().Relays.Register(newRelay("r-iroh", "iroh", "corp-relay")); err != nil {
			t.Fatalf("iroh relay err = %v, want nil", err)
		}
	})

	t.Run("disallowed AllowedKinds intersects with lane policy and denies all on empty intersection", func(t *testing.T) {
		srvPartial, err := New(Config{
			Host: "127.0.0.1",
			CWD:  t.TempDir(),
			Lane: transport.LaneSovereign,
			PlatformRelayPolicy: platform.RelayPolicy{
				AllowedKinds: map[string]bool{"portal": true, "iroh": true},
			},
		})
		if err != nil {
			t.Fatalf("New(partial): %v", err)
		}
		if err := srvPartial.PlatformRegistries().Relays.Register(newRelay("r-portal", "portal", "corp-relay")); !errors.Is(err, platform.ErrPolicyLocked) {
			t.Fatalf("partial: portal relay err = %v, want ErrPolicyLocked", err)
		}
		if err := srvPartial.PlatformRegistries().Relays.Register(newRelay("r-iroh", "iroh", "corp-relay")); err != nil {
			t.Fatalf("partial: iroh relay err = %v, want nil", err)
		}

		srvEmpty, err := New(Config{
			Host: "127.0.0.1",
			CWD:  t.TempDir(),
			Lane: transport.LaneSovereign,
			PlatformRelayPolicy: platform.RelayPolicy{
				AllowedKinds:     map[string]bool{"portal": true},
				AllowedProviders: map[string]bool{"corp-relay": true},
			},
		})
		if err != nil {
			t.Fatalf("New(empty): %v", err)
		}
		if err := srvEmpty.PlatformRegistries().Relays.Register(newRelay("r-portal", "portal", "corp-relay")); !errors.Is(err, platform.ErrPolicyLocked) {
			t.Fatalf("empty intersection: portal relay err = %v, want ErrPolicyLocked", err)
		}
		if err := srvEmpty.PlatformRegistries().Relays.Register(newRelay("r-iroh", "iroh", "corp-relay")); !errors.Is(err, platform.ErrPolicyLocked) {
			t.Fatalf("empty intersection: iroh relay err = %v, want ErrPolicyLocked", err)
		}
	})
}

func TestOwnerLinkNonLoopbackResolvesLANOrigin(t *testing.T) {
	t.Setenv("PIG_ROAM_PUBLIC_URL", "")
	fakeTailscaleIP := func() (net.IP, error) {
		return net.ParseIP("100.64.22.9"), nil
	}

	t.Run("wildcard 0.0.0.0 resolves owner-link and invite URL to advertised LAN/Tailscale origin", func(t *testing.T) {
		srv, err := New(Config{
			Host:          "0.0.0.0",
			Port:          0,
			AllowRemote:   true,
			CWD:           t.TempDir(),
			DiscoverLANIP: fakeTailscaleIP,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		ln, origin, err := srv.Listen()
		if err != nil {
			t.Fatalf("Listen: %v", err)
		}
		defer ln.Close()

		if strings.Contains(origin, "127.0.0.1") {
			t.Fatalf("Listen origin = %q, must not resolve to 127.0.0.1 for 0.0.0.0 bind", origin)
		}
		if !strings.HasPrefix(origin, "http://100.64.22.9:") {
			t.Fatalf("Listen origin = %q, want http://100.64.22.9:<port>", origin)
		}

		// Owner-link minted from Listen() origin carries the advertised Tailscale origin.
		ol := signin.NewOwnerLink(nil)
		ownerLink, err := ol.Renew(origin)
		if err != nil {
			t.Fatalf("OwnerLink.Renew: %v", err)
		}
		if !strings.HasPrefix(ownerLink, origin+"/") {
			t.Fatalf("ownerLink = %q, want prefix %q", ownerLink, origin+"/")
		}

		// Invite URL resolves to the same advertised origin with isLoopback=false.
		req := httptest.NewRequest(http.MethodPost, origin+"/api/things/invites", nil)
		inviteURL, isLoopback := srv.resolveInviteURL(req, "/_p4/sign-in/invite/#secret.tok")
		if isLoopback {
			t.Fatalf("expected isLoopback=false for non-loopback origin, got true (%q)", inviteURL)
		}
		if inviteURL != origin+"/_p4/sign-in/invite/#secret.tok" {
			t.Fatalf("inviteURL = %q, want %q", inviteURL, origin+"/_p4/sign-in/invite/#secret.tok")
		}
	})

	t.Run("explicit non-loopback Host resolves directly without discovery", func(t *testing.T) {
		srv, err := New(Config{
			Host:        "192.168.10.25",
			Port:        8799,
			AllowRemote: true,
			CWD:         t.TempDir(),
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		origin := srv.ExternalOrigin(8799)
		if origin != "http://192.168.10.25:8799" {
			t.Fatalf("ExternalOrigin = %q, want http://192.168.10.25:8799", origin)
		}
		req := httptest.NewRequest(http.MethodPost, "http://192.168.10.25:8799/api/things/invites", nil)
		inviteURL, isLoopback := srv.resolveInviteURL(req, "/_p4/sign-in/invite/#tok")
		if isLoopback || inviteURL != "http://192.168.10.25:8799/_p4/sign-in/invite/#tok" {
			t.Fatalf("resolveInviteURL = (%q, %v), want (http://192.168.10.25:8799/_p4/sign-in/invite/#tok, false)", inviteURL, isLoopback)
		}
	})

	t.Run("loopback default remains unchanged for local-only runs", func(t *testing.T) {
		srv, err := New(Config{
			Host:          "127.0.0.1",
			Port:          0,
			AllowRemote:   false,
			CWD:           t.TempDir(),
			DiscoverLANIP: fakeTailscaleIP,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		ln, origin, err := srv.Listen()
		if err != nil {
			t.Fatalf("Listen: %v", err)
		}
		defer ln.Close()

		if !strings.HasPrefix(origin, "http://127.0.0.1:") {
			t.Fatalf("local-only Listen origin = %q, want http://127.0.0.1:<port>", origin)
		}
		req := httptest.NewRequest(http.MethodPost, origin+"/api/things/invites", nil)
		inviteURL, isLoopback := srv.resolveInviteURL(req, "/_p4/sign-in/invite/#tok")
		if !isLoopback || inviteURL != "/_p4/sign-in/invite/#tok" {
			t.Fatalf("local-only resolveInviteURL = (%q, %v), want relative path + loopback=true", inviteURL, isLoopback)
		}
	})
}

func TestFablePreV1SecuritySovereignRejectsPlaintextNonLoopbackBind(t *testing.T) {
	for _, host := range []string{"0.0.0.0", "192.168.10.25"} {
		t.Run("rejects "+host, func(t *testing.T) {
			_, err := New(Config{
				Host:        host,
				AllowRemote: true,
				Lane:        transport.LaneSovereign,
				CWD:         t.TempDir(),
			})
			if err == nil {
				t.Fatalf("expected server.New to reject plaintext non-loopback bind %q in sovereign lane", host)
			}
			if !strings.Contains(err.Error(), "sovereign") {
				t.Fatalf("expected error to mention sovereign, got: %v", err)
			}
		})
	}

	t.Run("allows loopback bind in sovereign", func(t *testing.T) {
		srv, err := New(Config{
			Host: "127.0.0.1",
			Lane: transport.LaneSovereign,
			CWD:  t.TempDir(),
		})
		if err != nil {
			t.Fatalf("expected loopback bind in sovereign to succeed, got: %v", err)
		}
		if srv.lane != transport.LaneSovereign {
			t.Fatalf("lane = %q, want %q", srv.lane, transport.LaneSovereign)
		}
	})
}

func TestFablePreV1SecurityLoopbackBridgeViewerCannotBecomeOwnerAndStripsMark(t *testing.T) {
	requireSignIn(t)

	srv, err := New(Config{
		Host: "127.0.0.1",
		CWD:  t.TempDir(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	srv.transportBridge.SetAllowedHosts([]string{"roam.example"})

	viewerID := transport.VerifiedIdentity{
		Provider: "iroh",
		Subject:  "viewer-peer-1",
		RoleHint: "viewer",
		Origin:   "https://roam.example",
	}

	// 1. Bridge-forwarded viewer with empty RemoteAddr cannot access owner/terminal routes.
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/fleet", ""},
		{http.MethodGet, "/api/terminals", ""},
		{http.MethodPost, "/api/terminals", `{}`},
	} {
		req := httptest.NewRequest(tc.method, "https://roam.example"+tc.path, strings.NewReader(tc.body))
		req.Host = "roam.example"
		req.RemoteAddr = ""
		rec := httptest.NewRecorder()
		srv.transportBridge.Forward(rec, req, viewerID)
		if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
			t.Fatalf("bridge-forwarded viewer %s %s = %d, want 401 or 403 (body=%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// 2. Downstream handler observes verified identity, non-empty non-loopback RemoteAddr,
	//    trustedCaller(r) == false, and NO raw X-PiG-Transport-Mark header.
	var (
		probed        bool
		gotMark       string
		gotRemoteAddr string
		gotTrusted    bool
		gotID         transport.VerifiedIdentity
		gotHasID      bool
	)
	srv.mux.HandleFunc("GET /_test/bridge-probe", func(w http.ResponseWriter, r *http.Request) {
		probed = true
		gotMark = r.Header.Get(transport.HeaderRemoteMark)
		gotRemoteAddr = r.RemoteAddr
		gotTrusted = trustedCaller(r)
		gotID, gotHasID = transport.IdentityFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	probeReq := httptest.NewRequest(http.MethodGet, "https://roam.example/_test/bridge-probe", nil)
	probeReq.Host = "roam.example"
	probeReq.RemoteAddr = ""
	probeRec := httptest.NewRecorder()
	srv.transportBridge.Forward(probeRec, probeReq, viewerID)

	if probeRec.Code != http.StatusOK || !probed {
		t.Fatalf("bridge probe status = %d probed=%v (body=%s)", probeRec.Code, probed, probeRec.Body.String())
	}
	if gotMark != "" {
		t.Fatalf("raw %s header leaked to downstream handler: %q", transport.HeaderRemoteMark, gotMark)
	}
	if gotRemoteAddr == "" || isLoopbackRemoteAddr(gotRemoteAddr) {
		t.Fatalf("expected non-empty non-loopback RemoteAddr sentinel, got %q", gotRemoteAddr)
	}
	if gotTrusted {
		t.Fatalf("bridge-forwarded request must not be treated as trustedCaller")
	}
	if !gotHasID || gotID.Provider != "iroh" || gotID.Subject != "viewer-peer-1" || gotID.RoleHint != "viewer" {
		t.Fatalf("unexpected verified identity in context: has=%v id=%+v", gotHasID, gotID)
	}
}
