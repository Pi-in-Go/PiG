// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

type blockingStartBackend struct {
	kind      transport.BackendKind
	startedCh chan struct{}
	startErr  error
	instant   bool
	onStop    func()
	stopCount atomic.Int32
	startCnt  atomic.Int32
	mu        sync.RWMutex
	status    transport.Status
}

func newBlockingStartBackend(kind transport.BackendKind, startErr error) *blockingStartBackend {
	return &blockingStartBackend{
		kind:      kind,
		startedCh: make(chan struct{}),
		startErr:  startErr,
		status:    transport.Status{Kind: transport.StatusOff, RelayKind: transport.PublicAddressKindRelay},
	}
}

func (b *blockingStartBackend) Kind() transport.BackendKind { return b.kind }

func (b *blockingStartBackend) Start(ctx context.Context, _ transport.BackendConfig, _ *transport.LoopbackBridge) error {
	b.startCnt.Add(1)
	b.mu.Lock()
	b.status = transport.Status{Kind: transport.StatusConnecting, RelayKind: transport.PublicAddressKindRelay}
	b.mu.Unlock()

	if b.startErr != nil {
		b.mu.Lock()
		b.status = transport.Status{Kind: transport.StatusOffline, RelayKind: transport.PublicAddressKindRelay, Problem: b.startErr.Error()}
		b.mu.Unlock()
		return b.startErr
	}

	select {
	case <-b.startedCh:
	default:
		close(b.startedCh)
	}

	if b.instant {
		b.mu.Lock()
		b.status = transport.Status{Kind: transport.StatusOnline, RelayKind: transport.PublicAddressKindRelay}
		b.mu.Unlock()
		return nil
	}

	<-ctx.Done()
	b.mu.Lock()
	b.status = transport.Status{Kind: transport.StatusOffline, RelayKind: transport.PublicAddressKindRelay, Problem: ctx.Err().Error()}
	b.mu.Unlock()
	return ctx.Err()
}

func (b *blockingStartBackend) Stop(_ context.Context) error {
	b.stopCount.Add(1)
	b.mu.Lock()
	b.status = transport.Status{Kind: transport.StatusOff, RelayKind: transport.PublicAddressKindRelay}
	b.mu.Unlock()
	if b.onStop != nil {
		b.onStop()
	}
	return nil
}

func (b *blockingStartBackend) Status() transport.Status {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.status
}

func (b *blockingStartBackend) Pair(_ context.Context, _ transport.PairOptions) (transport.PairArtifact, error) {
	return transport.PairArtifact{}, fmt.Errorf("blocking test backend: %w", transport.ErrPairingUnsupported)
}

func (b *blockingStartBackend) Revoke(_ context.Context, _ string) error { return nil }

func doTrustedStatus(t *testing.T, h http.Handler) v2TransportStatusResponse {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/v2/transport/status", nil)
	req.RemoteAddr = ""
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v2/transport/status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	var resp v2TransportStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode transport status: %v", err)
	}
	return resp
}

func doTrustedPair(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8799/api/v2/transport/pair", strings.NewReader(body))
	req.RemoteAddr = ""
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTransportDefaultLoopbackOnlyAndUnconfiguredPairing(t *testing.T) {
	srv, err := New(Config{
		Host: "127.0.0.1",
		CWD:  t.TempDir(),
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
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		<-serveErrCh
	})

	status := doTrustedStatus(t, srv.Handler())
	if len(status.Backends) != 0 {
		t.Fatalf("default loopback server must not activate remote transports, got backends=%+v", status.Backends)
	}
	if srv.PairingManager() != nil {
		t.Fatalf("expected nil PairingManager when no iroh backend is configured")
	}

	pairRec := doTrustedPair(srv.Handler(), `{"role":"viewer","ttlSeconds":60}`)
	if pairRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST /api/v2/transport/pair with no backend = %d, want 503 (body=%s)", pairRec.Code, pairRec.Body.String())
	}
	if !strings.Contains(strings.ToLower(pairRec.Body.String()), "no transport backend") {
		t.Fatalf("expected actionable error for unconfigured backend, got: %s", pairRec.Body.String())
	}
}

func TestTransportOwnerAndAuthResolvedFromRuntimeWorld(t *testing.T) {
	t.Run("rejects remote spec when runtime is nil even if caller passes AuthEnabled and HasOwner", func(t *testing.T) {
		_, err := New(Config{
			Host: "127.0.0.1",
			CWD:  t.TempDir(),
			TransportSpecs: []TransportBackendSpec{
				{
					Kind:    transport.BackendIroh,
					Backend: transport.NewIrohBackend(transport.NewLoopbackIrohDriver()),
					Config: transport.BackendConfig{
						AuthEnabled: true,
						HasOwner:    true,
						RelayMode:   transport.RelayModeCustom,
						RelayURLs:   []string{"https://relay.example.internal"},
						Discovery:   transport.DiscoveryNone,
					},
				},
			},
		})
		if err == nil {
			t.Fatalf("expected remote transport spec without runtime/world owner to be rejected")
		}
	})

	t.Run("rejects remote spec when sign-in controller is unavailable even if world has owner and caller passes true", func(t *testing.T) {
		rt, iso, work := startTestTransportRuntime(t, true)
		if rt.ThingsWorld() == nil || rt.ThingsWorld().MachineOwner() == "" {
			t.Fatalf("expected runtime with DisableChord=true to still initialize ThingsWorld owner")
		}
		if rt.SignInController() != nil {
			t.Fatalf("expected DisableChord=true to have nil SignInController")
		}

		_, err := New(Config{
			Host:         "127.0.0.1",
			CWD:          work,
			IsolatedRoot: iso,
			Runtime:      rt,
			TransportSpecs: []TransportBackendSpec{
				{
					Kind:    transport.BackendIroh,
					Backend: transport.NewIrohBackend(transport.NewLoopbackIrohDriver()),
					Config: transport.BackendConfig{
						AuthEnabled: true,
						HasOwner:    true,
						RelayMode:   transport.RelayModeCustom,
						RelayURLs:   []string{"https://relay.example.internal"},
						Discovery:   transport.DiscoveryNone,
					},
				},
			},
		})
		if err == nil {
			t.Fatalf("expected remote transport spec without active sign-in controller to be rejected")
		}
	})

	t.Run("rejects iroh spec without explicit backend provider", func(t *testing.T) {
		rt, iso, work := startTestTransportRuntime(t, false)
		_, err := New(Config{
			Host:         "127.0.0.1",
			CWD:          work,
			IsolatedRoot: iso,
			Runtime:      rt,
			TransportSpecs: []TransportBackendSpec{
				{
					Kind: transport.BackendIroh,
					Config: transport.BackendConfig{
						RelayMode: transport.RelayModeCustom,
						RelayURLs: []string{"https://relay.example.internal"},
						Discovery: transport.DiscoveryNone,
					},
				},
			},
		})
		if err == nil {
			t.Fatalf("expected iroh spec without explicit Backend provider to be rejected")
		}
		if !strings.Contains(err.Error(), "TransportBackendSpec.Backend") {
			t.Fatalf("expected actionable provider error, got: %v", err)
		}
	})

	t.Run("accepts remote spec with explicit backend when runtime sign-in and ThingsWorld owner are active", func(t *testing.T) {
		rt, iso, work := startTestTransportRuntime(t, false)
		srv, err := New(Config{
			Host:         "127.0.0.1",
			CWD:          work,
			IsolatedRoot: iso,
			Runtime:      rt,
			TransportSpecs: []TransportBackendSpec{
				{
					Kind:    transport.BackendIroh,
					Backend: transport.NewIrohBackend(transport.NewLoopbackIrohDriver()),
					Config: transport.BackendConfig{
						RelayMode: transport.RelayModeCustom,
						RelayURLs: []string{"https://relay.example.internal"},
						Discovery: transport.DiscoveryNone,
					},
				},
			},
		})
		if err != nil {
			t.Fatalf("expected remote transport spec with live runtime world owner to succeed, got: %v", err)
		}
		if srv.PairingManager() == nil {
			t.Fatalf("expected explicitly provided iroh backend to be retained")
		}
	})
}

func TestTransportRealBackendLifecyclePairingAndRedemption(t *testing.T) {
	rt, iso, work := startTestTransportRuntime(t, false)
	irohBackend := transport.NewIrohBackend(transport.NewLoopbackIrohDriver())

	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          work,
		IsolatedRoot: iso,
		Runtime:      rt,
		TransportSpecs: []TransportBackendSpec{
			{
				Kind:    transport.BackendIroh,
				Backend: irohBackend,
				Config: transport.BackendConfig{
					RelayMode: transport.RelayModeCustom,
					RelayURLs: []string{"https://relay.live.internal"},
					Discovery: transport.DiscoveryNone,
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Before Serve: retained backend is reported off and pairing fails cleanly with 503.
	before := doTrustedStatus(t, srv.Handler())
	if len(before.Backends) != 1 || before.Backends[0].Kind != transport.BackendIroh || before.Backends[0].Status != transport.StatusOff {
		t.Fatalf("before Serve backends = %+v, want single iroh off", before.Backends)
	}
	if rec := doTrustedPair(srv.Handler(), `{"backend":"iroh","role":"editor","ttlSeconds":60}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("pair before Serve = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
	}

	// Start via Listen + Serve: backend transitions to online.
	ln, _, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()

	liveStatus := waitForBackendStatus(t, irohBackend, transport.StatusOnline)
	during := doTrustedStatus(t, srv.Handler())
	if len(during.Backends) != 1 || during.Backends[0].Status != transport.StatusOnline || during.Backends[0].PublicURL != liveStatus.PublicURL {
		t.Fatalf("during Serve backends = %+v, want online %q", during.Backends, liveStatus.PublicURL)
	}
	if !strings.HasPrefix(liveStatus.PublicURL, "iroh://") {
		t.Fatalf("expected iroh:// public URL, got %q", liveStatus.PublicURL)
	}

	// Pairing goes through real IrohBackend.Pair and returns a decodable endpoint ticket.
	pairRec := doTrustedPair(srv.Handler(), `{"backend":"iroh","role":"editor","ttlSeconds":120,"label":"laptop"}`)
	if pairRec.Code != http.StatusOK {
		t.Fatalf("POST /api/v2/transport/pair = %d, want 200 (body=%s)", pairRec.Code, pairRec.Body.String())
	}
	var pairResp v2PairResponse
	if err := json.Unmarshal(pairRec.Body.Bytes(), &pairResp); err != nil {
		t.Fatalf("decode pair response: %v", err)
	}
	if pairResp.Backend != transport.BackendIroh || pairResp.URL != liveStatus.PublicURL {
		t.Fatalf("unexpected pair response backend/url: %+v", pairResp)
	}
	ticketRaw, err := base64.RawURLEncoding.DecodeString(pairResp.Ticket)
	if err != nil {
		t.Fatalf("decode ticket base64: %v", err)
	}
	var info transport.IrohEndpointInfo
	if err := json.Unmarshal(ticketRaw, &info); err != nil {
		t.Fatalf("decode ticket JSON: %v", err)
	}
	if info.EndpointID == "" || "iroh://"+info.EndpointID != liveStatus.PublicURL {
		t.Fatalf("ticket endpoint info %+v does not match live backend URL %q", info, liveStatus.PublicURL)
	}

	// Pairing via a real backend must not duplicate token state into transportKernel.
	srv.transportKernelMu.Lock()
	kernelTokenCount := len(srv.transportKernel.PairingTokens)
	srv.transportKernelMu.Unlock()
	if kernelTokenCount != 0 {
		t.Fatalf("expected no duplicated kernel pairing tokens when pairing via real backend, got %d", kernelTokenCount)
	}

	// Redeem on the live Iroh backend and verify peer authorization + single-use replay rejection.
	peer, err := irohBackend.CompletePair(pairResp.Token, "peer-ed25519-live")
	if err != nil {
		t.Fatalf("CompletePair: %v", err)
	}
	if peer.EndpointID != "peer-ed25519-live" || peer.RoleHint != "editor" {
		t.Fatalf("unexpected peer: %+v", peer)
	}
	if _, err := irohBackend.CompletePair(pairResp.Token, "peer-ed25519-replay"); err == nil {
		t.Fatalf("expected replay redemption to fail")
	}

	// Redeemed peer can reach public /api/health over the real IrohBackend -> LoopbackBridge path,
	// while an unpaired peer is rejected fail-closed with 403.
	healthReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/health", nil)
	healthRec := httptest.NewRecorder()
	irohBackend.HandleHTTPStream(healthRec, healthReq, "peer-ed25519-live")
	if healthRec.Code != http.StatusOK {
		t.Fatalf("authorized iroh peer GET /api/health = %d, want 200 (body=%s)", healthRec.Code, healthRec.Body.String())
	}
	unauthRec := httptest.NewRecorder()
	irohBackend.HandleHTTPStream(unauthRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/health", nil), "peer-unpaired")
	if unauthRec.Code != http.StatusForbidden {
		t.Fatalf("unpaired iroh peer GET /api/health = %d, want 403", unauthRec.Code)
	}

	// Shutdown stops the backend cleanly and is idempotent.
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutCancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		t.Fatalf("first Shutdown: %v", err)
	}
	if err := <-serveErrCh; err != nil {
		t.Fatalf("Serve after Shutdown returned: %v", err)
	}
	if st := irohBackend.Status(); st.Kind != transport.StatusOff {
		t.Fatalf("iroh status after Shutdown = %+v, want off", st)
	}
	if err := srv.Shutdown(shutCtx); err != nil {
		t.Fatalf("second Shutdown (idempotent): %v", err)
	}
	after := doTrustedStatus(t, srv.Handler())
	if len(after.Backends) != 1 || after.Backends[0].Status != transport.StatusOff {
		t.Fatalf("after Shutdown backends = %+v, want off", after.Backends)
	}
	if rec := doTrustedPair(srv.Handler(), `{"backend":"iroh","role":"viewer"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("pair after Shutdown = %d, want 503", rec.Code)
	}
}

func TestTransportProxyLifecycleAndUnsupportedPairing(t *testing.T) {
	rt, iso, work := startTestTransportRuntime(t, false)
	proxyBackend := transport.NewProxyBackend()

	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          work,
		IsolatedRoot: iso,
		Runtime:      rt,
		TransportSpecs: []TransportBackendSpec{
			{
				Kind:    transport.BackendProxy,
				Backend: proxyBackend,
				Config: transport.BackendConfig{
					Hosts: []string{"roam.proxy.internal"},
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
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		<-serveErrCh
	})

	waitForBackendStatus(t, proxyBackend, transport.StatusOnline)
	status := doTrustedStatus(t, srv.Handler())
	if len(status.Backends) != 1 || status.Backends[0].PublicURL != "https://roam.proxy.internal" {
		t.Fatalf("unexpected proxy status: %+v", status.Backends)
	}

	if _, err := proxyBackend.Pair(context.Background(), transport.PairOptions{RoleHint: "viewer"}); !errors.Is(err, transport.ErrPairingUnsupported) || !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("ProxyBackend.Pair err = %v, want ErrPairingUnsupported/ErrUnsupported", err)
	}

	for _, body := range []string{`{"backend":"proxy","role":"viewer"}`, `{"role":"viewer"}`} {
		rec := doTrustedPair(srv.Handler(), body)
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("POST /api/v2/transport/pair body=%s = %d, want 501 (body=%s)", body, rec.Code, rec.Body.String())
		}
		if !strings.Contains(strings.ToLower(rec.Body.String()), "proxy") {
			t.Fatalf("expected actionable proxy error message, got: %s", rec.Body.String())
		}
	}
}

func TestTransportPartialStartupRollbackAndServeFailureCleanup(t *testing.T) {
	t.Run("partial startup stops already-started backends in reverse order and closes owned listener", func(t *testing.T) {
		rt, iso, work := startTestTransportRuntime(t, false)
		var stopOrder []string
		first := newBlockingStartBackend(transport.BackendProxy, nil)
		first.instant = true
		first.onStop = func() { stopOrder = append(stopOrder, "first") }
		second := newBlockingStartBackend(transport.BackendIroh, nil)
		second.instant = true
		second.onStop = func() { stopOrder = append(stopOrder, "second") }
		missingSocket := filepath.Join(t.TempDir(), "nonexistent-tailscaled.sock")
		third := transport.NewTailscaleBackend(transport.NewTailscaleSocketClient(missingSocket, "https://headscale.internal"))

		srv, err := New(Config{
			Host:         "127.0.0.1",
			CWD:          work,
			IsolatedRoot: iso,
			Runtime:      rt,
			TransportSpecs: []TransportBackendSpec{
				{
					Kind:    transport.BackendProxy,
					Backend: first,
					Config: transport.BackendConfig{
						Hosts: []string{"roam.rollback.internal"},
					},
				},
				{
					Kind:    transport.BackendIroh,
					Backend: second,
					Config: transport.BackendConfig{
						RelayMode: transport.RelayModeCustom,
						RelayURLs: []string{"https://relay.example.internal"},
						Discovery: transport.DiscoveryNone,
					},
				},
				{
					Kind:    transport.BackendTSNet,
					Backend: third,
					Config: transport.BackendConfig{
						ControlURL:          "https://headscale.internal",
						TailscaleSocketPath: missingSocket,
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

		if err := srv.Serve(ln); err == nil {
			t.Fatalf("expected Serve to fail when third backend fails to start")
		}
		if !slices.Equal(stopOrder, []string{"second", "first"}) {
			t.Fatalf("rollback stop order = %v, want [second first]", stopOrder)
		}
		if st := first.Status(); st.Kind != transport.StatusOff {
			t.Fatalf("first backend was not rolled back on partial startup failure: %+v", st)
		}
		if st := second.Status(); st.Kind != transport.StatusOff {
			t.Fatalf("second backend was not rolled back on partial startup failure: %+v", st)
		}
		if st := third.Status(); st.Kind != transport.StatusOffline {
			t.Fatalf("expected third backend offline after failed start, got %+v", st)
		}
		if _, acceptErr := ln.Accept(); !errors.Is(acceptErr, net.ErrClosed) {
			t.Fatalf("expected Serve to close owned listener on startup failure, Accept err = %v", acceptErr)
		}
	})

	t.Run("serve failure stops started backends before returning", func(t *testing.T) {
		rt, iso, work := startTestTransportRuntime(t, false)
		irohBackend := transport.NewIrohBackend(transport.NewLoopbackIrohDriver())

		srv, err := New(Config{
			Host:         "127.0.0.1",
			CWD:          work,
			IsolatedRoot: iso,
			Runtime:      rt,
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
		// Close listener before Serve so http.Serve fails immediately after backends start.
		_ = ln.Close()

		if err := srv.Serve(ln); err == nil {
			t.Fatalf("expected Serve on closed listener to return error")
		}
		if st := irohBackend.Status(); st.Kind != transport.StatusOff {
			t.Fatalf("iroh backend was not stopped after Serve failure: %+v", st)
		}
	})
}

func TestTransportStartupCancellationOnShutdown(t *testing.T) {
	rt, iso, work := startTestTransportRuntime(t, false)
	first := transport.NewIrohBackend(transport.NewLoopbackIrohDriver())
	blocker := newBlockingStartBackend(transport.BackendTSNet, nil)

	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          work,
		IsolatedRoot: iso,
		Runtime:      rt,
		TransportSpecs: []TransportBackendSpec{
			{
				Kind:    transport.BackendIroh,
				Backend: first,
				Config: transport.BackendConfig{
					RelayMode: transport.RelayModeCustom,
					RelayURLs: []string{"https://relay.example.internal"},
					Discovery: transport.DiscoveryNone,
				},
			},
			{
				Kind:    transport.BackendTSNet,
				Backend: blocker,
				Config: transport.BackendConfig{
					ControlURL: "https://headscale.internal",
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
	defer ln.Close()

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()

	select {
	case <-blocker.startedCh:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for blocking backend Start")
	}

	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutCancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		t.Fatalf("Shutdown during startup: %v", err)
	}

	select {
	case err := <-serveErrCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Serve err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("Serve did not unblock after Shutdown cancelled startup")
	}

	if st := first.Status(); st.Kind != transport.StatusOff {
		t.Fatalf("first backend not rolled back after startup cancellation: %+v", st)
	}
	if _, acceptErr := ln.Accept(); !errors.Is(acceptErr, net.ErrClosed) {
		t.Fatalf("expected Serve to close owned listener on startup cancellation, Accept err = %v", acceptErr)
	}
}

func TestTransportPairingValidationOverflowAndLockedLane(t *testing.T) {
	rt, iso, work := startTestTransportRuntime(t, false)
	irohBackend := transport.NewIrohBackend(transport.NewLoopbackIrohDriver())

	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          work,
		IsolatedRoot: iso,
		Runtime:      rt,
		Lane:         transport.LaneSovereign,
		TransportSpecs: []TransportBackendSpec{
			{
				Kind:    transport.BackendIroh,
				Backend: irohBackend,
				Config: transport.BackendConfig{
					RelayMode: transport.RelayModeCustom,
					RelayURLs: []string{"https://relay.sovereign.internal"},
					Discovery: transport.DiscoveryNone,
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("New sovereign: %v", err)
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
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		<-serveErrCh
	})
	waitForBackendStatus(t, irohBackend, transport.StatusOnline)

	// Locked sovereign lane rejects portal backend with 403.
	if rec := doTrustedPair(srv.Handler(), `{"backend":"portal","role":"viewer"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("sovereign portal pair = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}

	// Non-configured allowed backend returns 503 with actionable message.
	if rec := doTrustedPair(srv.Handler(), `{"backend":"lan","role":"viewer"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured lan pair = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
	}

	// Invalid roles and TTLs (including negative, >300s, and int64*time.Second overflow) return 400.
	for _, tc := range []struct {
		name string
		body string
	}{
		{"invalid role", `{"role":"superadmin","ttlSeconds":60}`},
		{"negative ttl", `{"role":"viewer","ttlSeconds":-5}`},
		{"ttl over 300s", `{"role":"viewer","ttlSeconds":301}`},
		{"duration overflow 1e12", `{"role":"viewer","ttlSeconds":1000000000000}`},
		{"duration overflow MaxInt64", `{"role":"viewer","ttlSeconds":9223372036854775807}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doTrustedPair(srv.Handler(), tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s: status = %d, want 400 (body=%s)", tc.name, rec.Code, rec.Body.String())
			}
		})
	}

	// Compliant sovereign pairing + redemption succeeds through live Iroh backend.
	okRec := doTrustedPair(srv.Handler(), `{"backend":"iroh","role":"peer","ttlSeconds":90}`)
	if okRec.Code != http.StatusOK {
		t.Fatalf("sovereign iroh pair = %d, want 200 (body=%s)", okRec.Code, okRec.Body.String())
	}
	var resp v2PairResponse
	if err := json.Unmarshal(okRec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode sovereign pair response: %v", err)
	}
	if resp.Lane != transport.LaneSovereign || resp.Backend != transport.BackendIroh {
		t.Fatalf("unexpected sovereign pair response: %+v", resp)
	}
	if _, err := irohBackend.CompletePair(resp.Token, "sovereign-peer-1"); err != nil {
		t.Fatalf("sovereign CompletePair: %v", err)
	}
}

func TestTransportPublicAddressValidationAndPrecedence(t *testing.T) {
	t.Run("non-browser iroh origin stays visible in backends but excluded from publicAddresses publicBase and ExternalOrigin", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")
		rt, iso, work := startTestTransportRuntime(t, false)
		irohBackend := transport.NewIrohBackend(transport.NewLoopbackIrohDriver())
		lanBackend := transport.NewLANBackend()

		srv, err := New(Config{
			Host:         "127.0.0.1",
			CWD:          work,
			IsolatedRoot: iso,
			Runtime:      rt,
			TransportSpecs: []TransportBackendSpec{
				{
					Kind:    transport.BackendIroh,
					Backend: irohBackend,
					Config: transport.BackendConfig{
						RelayMode: transport.RelayModeCustom,
						RelayURLs: []string{"https://relay.live.internal"},
						Discovery: transport.DiscoveryNone,
					},
				},
				{
					Kind:    transport.BackendLAN,
					Backend: lanBackend,
					Config: transport.BackendConfig{
						BindHost:    "192.0.2.10",
						TrustedLAN:  true,
						TLSRequired: false,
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
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(ctx)
			<-serveErrCh
		})

		irohSt := waitForBackendStatus(t, irohBackend, transport.StatusOnline)
		lanSt := waitForBackendStatus(t, lanBackend, transport.StatusOnline)
		if !strings.HasPrefix(irohSt.PublicURL, "iroh://") {
			t.Fatalf("expected iroh:// backend URL, got %q", irohSt.PublicURL)
		}

		status := doTrustedStatus(t, srv.Handler())
		if len(status.Backends) != 2 {
			t.Fatalf("backends len = %d, want 2 (%+v)", len(status.Backends), status.Backends)
		}
		var sawIroh bool
		for _, b := range status.Backends {
			if b.Kind == transport.BackendIroh && b.Status == transport.StatusOnline && b.PublicURL == irohSt.PublicURL {
				sawIroh = true
			}
		}
		if !sawIroh {
			t.Fatalf("expected live iroh:// provider identity preserved in status.Backends: %+v", status.Backends)
		}
		if len(status.PublicAddresses) != 1 || status.PublicAddresses[0].Origin != lanSt.PublicURL || status.PublicAddresses[0].Source != "lan" {
			t.Fatalf("publicAddresses = %+v, want single validated browser LAN origin %q", status.PublicAddresses, lanSt.PublicURL)
		}
		if status.PublicBase.Base != lanSt.PublicURL || status.PublicBase.Host != lanSt.PublicURL || status.PublicBase.Relay != "" {
			t.Fatalf("publicBase = %+v, want browser LAN origin %q with no non-browser relay", status.PublicBase, lanSt.PublicURL)
		}
		if got := srv.ExternalOrigin(srv.currentListenPort()); got != lanSt.PublicURL {
			t.Fatalf("ExternalOrigin = %q, want %q", got, lanSt.PublicURL)
		}

		regReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/_v2/api/platform/registries", nil)
		regReq.RemoteAddr = ""
		regRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(regRec, regReq)
		if regRec.Code != http.StatusOK {
			t.Fatalf("GET /_v2/api/platform/registries = %d, want 200 (body=%s)", regRec.Code, regRec.Body.String())
		}
		var regResp v2PlatformRegistriesResponse
		if err := json.Unmarshal(regRec.Body.Bytes(), &regResp); err != nil {
			t.Fatalf("decode platform registries: %v", err)
		}
		if len(regResp.PublicAddresses) != 1 || regResp.PublicAddresses[0].Origin != lanSt.PublicURL || regResp.PublicBase.Base != lanSt.PublicURL {
			t.Fatalf("platform registries public addresses mismatch: addrs=%+v base=%+v", regResp.PublicAddresses, regResp.PublicBase)
		}
	})

	t.Run("shared validated list preserves precedence and avoids fresh LAN discovery when higher source exists", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")
		discoverCalls := 0
		discover := func() (net.IP, error) {
			discoverCalls++
			return net.ParseIP("192.0.2.44"), nil
		}

		sConfigured := &Server{
			cfg: Config{
				Host:          "0.0.0.0",
				Port:          8799,
				PublicURL:     "https://configured.example.internal/",
				DiscoverLANIP: discover,
			},
			transportBackends: []transport.Backend{
				&stubTransportBackend{
					kind: transport.BackendIroh,
					status: transport.Status{
						Kind:      transport.StatusOnline,
						PublicURL: "iroh://non-browser-peer",
						RelayKind: transport.PublicAddressKindRelay,
					},
				},
				&stubTransportBackend{
					kind: transport.BackendTSNet,
					status: transport.Status{
						Kind:      transport.StatusOnline,
						PublicURL: "https://relay.tailnet.internal/",
						RelayKind: transport.PublicAddressKindRelay,
					},
				},
				&stubTransportBackend{
					kind: transport.BackendLAN,
					status: transport.Status{
						Kind:      transport.StatusOnline,
						PublicURL: "http://192.0.2.20:8799/",
						RelayKind: transport.PublicAddressKindHost,
					},
				},
			},
		}

		addrs := sConfigured.collectPublicAddresses(8799)
		if len(addrs) != 3 {
			t.Fatalf("collectPublicAddresses len = %d, want 3 validated browser origins (%+v)", len(addrs), addrs)
		}
		if addrs[0].Source != "tsnet" || addrs[0].Origin != "https://relay.tailnet.internal" {
			t.Fatalf("addrs[0] = %+v, want tsnet relay", addrs[0])
		}
		if addrs[1].Source != "public-url" || addrs[1].Origin != "https://configured.example.internal" {
			t.Fatalf("addrs[1] = %+v, want explicit public-url ahead of lan host", addrs[1])
		}
		if addrs[2].Source != "lan" || addrs[2].Origin != "http://192.0.2.20:8799" {
			t.Fatalf("addrs[2] = %+v, want lan host", addrs[2])
		}
		if base := advertisedBase(addrs); base.Base != "https://configured.example.internal" || base.Relay != "https://relay.tailnet.internal" {
			t.Fatalf("configured origin and live relay should both survive: %+v", base)
		}
		if got := sConfigured.ExternalOrigin(8799); got != "https://configured.example.internal" {
			t.Fatalf("ExternalOrigin = %q, want configured PublicURL", got)
		}
		if discoverCalls != 0 {
			t.Fatalf("DiscoverLANIP called %d times when configured/online origins exist, want 0", discoverCalls)
		}

		// When only a non-browser iroh:// backend is online and Host is wildcard,
		// both paths fall back to ResolveLANOrigin.
		sIrohOnly := &Server{
			cfg: Config{
				Host:          "0.0.0.0",
				Port:          8799,
				DiscoverLANIP: discover,
			},
			transportBackends: []transport.Backend{
				&stubTransportBackend{
					kind: transport.BackendIroh,
					status: transport.Status{
						Kind:      transport.StatusOnline,
						PublicURL: "iroh://non-browser-only",
						RelayKind: transport.PublicAddressKindRelay,
					},
				},
			},
		}
		fallbackAddrs := sIrohOnly.collectPublicAddresses(8799)
		if len(fallbackAddrs) != 1 || fallbackAddrs[0].Source != "lan" || fallbackAddrs[0].Origin != "http://192.0.2.44:8799" {
			t.Fatalf("fallback collectPublicAddresses = %+v, want lan http://192.0.2.44:8799", fallbackAddrs)
		}
		if got := sIrohOnly.ExternalOrigin(8799); got != "http://192.0.2.44:8799" {
			t.Fatalf("fallback ExternalOrigin = %q, want http://192.0.2.44:8799", got)
		}
	})
}

func TestTransportLANPairingURLNavigationAndSignInBoundary(t *testing.T) {
	t.Setenv("PIG_ROAM_PUBLIC_URL", "")
	rt, iso, work := startTestTransportRuntime(t, false)
	lanBackend := transport.NewLANBackend()

	srv, err := New(Config{
		Host:         "127.0.0.1",
		AllowRemote:  true,
		CWD:          work,
		IsolatedRoot: iso,
		Runtime:      rt,
		TransportSpecs: []TransportBackendSpec{
			{
				Kind:    transport.BackendLAN,
				Backend: lanBackend,
				Config: transport.BackendConfig{
					BindHost:    "192.0.2.10",
					TrustedLAN:  true,
					TLSRequired: false,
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
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		<-serveErrCh
	})

	lanSt := waitForBackendStatus(t, lanBackend, transport.StatusOnline)
	wantURL := strings.TrimRight(lanSt.PublicURL, "/") + "/"

	pairRec := doTrustedPair(srv.Handler(), `{"backend":"lan","role":"admin","ttlSeconds":120}`)
	if pairRec.Code != http.StatusOK {
		t.Fatalf("POST /api/v2/transport/pair (lan) = %d, want 200 (body=%s)", pairRec.Code, pairRec.Body.String())
	}

	var pairResp v2PairResponse
	if err := json.Unmarshal(pairRec.Body.Bytes(), &pairResp); err != nil {
		t.Fatalf("decode lan pair response: %v", err)
	}
	if pairResp.Backend != transport.BackendLAN || pairResp.Provider != string(transport.BackendLAN) {
		t.Fatalf("unexpected lan pair backend/provider: %+v", pairResp)
	}
	if pairResp.URL != wantURL {
		t.Fatalf("lan pair url = %q, want %q", pairResp.URL, wantURL)
	}
	var raw map[string]any
	if err := json.Unmarshal(pairRec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw lan pair JSON: %v", err)
	}
	for _, forbidden := range []string{"token", "ticket", "role", "expiresAt"} {
		if _, exists := raw[forbidden]; exists {
			t.Fatalf("lan pair JSON must omit %q when no grant is issued: %v", forbidden, raw)
		}
	}
	if raw["signInRequired"] != true {
		t.Fatalf("lan pair JSON signInRequired = %#v, want true", raw["signInRequired"])
	}

	// Returned LAN URL navigates directly to a real served web route on the server.
	navReq := httptest.NewRequest(http.MethodGet, pairResp.URL, nil)
	navReq.RemoteAddr = "192.0.2.50:54321"
	navRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(navRec, navReq)
	if navRec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200 (body=%s)", pairResp.URL, navRec.Code, navRec.Body.String())
	}
	if ct := navRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("GET %s Content-Type = %q, want text/html", pairResp.URL, ct)
	}

	// Ordinary sign-in remains required for authenticated routes from the LAN peer,
	// and the sign-in page itself is served on the same LAN origin.
	apiReq := httptest.NewRequest(http.MethodGet, strings.TrimRight(pairResp.URL, "/")+"/api/v2/transport/status", nil)
	apiReq.RemoteAddr = "192.0.2.50:54321"
	apiRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(apiRec, apiReq)
	if apiRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated remote LAN GET /api/v2/transport/status = %d, want 401", apiRec.Code)
	}

	signInReq := httptest.NewRequest(http.MethodGet, strings.TrimRight(pairResp.URL, "/")+"/_p4/sign-in/owner/", nil)
	signInReq.RemoteAddr = "192.0.2.50:54321"
	signInRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(signInRec, signInReq)
	if signInRec.Code != http.StatusOK {
		t.Fatalf("remote LAN GET /_p4/sign-in/owner/ = %d, want 200 (body=%s)", signInRec.Code, signInRec.Body.String())
	}
}

type gatedStartBackend struct {
	transport.Backend
	entered chan struct{}
	release chan struct{}
}

func (g *gatedStartBackend) Start(ctx context.Context, cfg transport.BackendConfig, bridge *transport.LoopbackBridge) error {
	close(g.entered)
	select {
	case <-g.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return g.Backend.Start(ctx, cfg, bridge)
}

func TestStartServingReadinessBoundary(t *testing.T) {
	t.Run("failed provider rolls back started backends closes listener and returns nil channel", func(t *testing.T) {
		rt, iso, work := startTestTransportRuntime(t, false)
		first := transport.NewIrohBackend(transport.NewLoopbackIrohDriver())
		missingSocket := filepath.Join(t.TempDir(), "nonexistent-tailscaled.sock")
		failing := transport.NewTailscaleBackend(transport.NewTailscaleSocketClient(missingSocket, "https://headscale.internal"))

		srv, err := New(Config{
			Host:         "127.0.0.1",
			CWD:          work,
			IsolatedRoot: iso,
			Runtime:      rt,
			TransportSpecs: []TransportBackendSpec{
				{
					Kind:    transport.BackendIroh,
					Backend: first,
					Config: transport.BackendConfig{
						RelayMode: transport.RelayModeCustom,
						RelayURLs: []string{"https://relay.example.internal"},
						Discovery: transport.DiscoveryNone,
					},
				},
				{
					Kind:    transport.BackendTSNet,
					Backend: failing,
					Config: transport.BackendConfig{
						ControlURL:          "https://headscale.internal",
						TailscaleSocketPath: missingSocket,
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

		serveDone, err := srv.StartServing(context.Background(), ln)
		if err == nil {
			t.Fatalf("expected StartServing to fail when tailscale provider fails to start")
		}
		if serveDone != nil {
			t.Fatalf("expected nil result channel on failed StartServing")
		}
		if st := first.Status(); st.Kind != transport.StatusOff {
			t.Fatalf("first backend not rolled back on StartServing failure: %+v", st)
		}
		if st := failing.Status(); st.Kind != transport.StatusOffline {
			t.Fatalf("failing backend status = %+v, want offline", st)
		}
		if _, acceptErr := ln.Accept(); !errors.Is(acceptErr, net.ErrClosed) {
			t.Fatalf("expected StartServing to close owned listener on failure, Accept err = %v", acceptErr)
		}
	})

	t.Run("cancellation while provider Start is blocked rolls back closes listener and returns nil channel", func(t *testing.T) {
		rt, iso, work := startTestTransportRuntime(t, false)
		first := transport.NewIrohBackend(transport.NewLoopbackIrohDriver())
		blocker := newBlockingStartBackend(transport.BackendTSNet, nil)

		srv, err := New(Config{
			Host:         "127.0.0.1",
			CWD:          work,
			IsolatedRoot: iso,
			Runtime:      rt,
			TransportSpecs: []TransportBackendSpec{
				{
					Kind:    transport.BackendIroh,
					Backend: first,
					Config: transport.BackendConfig{
						RelayMode: transport.RelayModeCustom,
						RelayURLs: []string{"https://relay.example.internal"},
						Discovery: transport.DiscoveryNone,
					},
				},
				{
					Kind:    transport.BackendTSNet,
					Backend: blocker,
					Config: transport.BackendConfig{
						ControlURL: "https://headscale.internal",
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

		startCtx, cancelStart := context.WithCancel(context.Background())
		type startResult struct {
			done <-chan error
			err  error
		}
		resCh := make(chan startResult, 1)
		go func() {
			done, err := srv.StartServing(startCtx, ln)
			resCh <- startResult{done: done, err: err}
		}()

		select {
		case <-blocker.startedCh:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for blocking backend Start")
		}

		select {
		case res := <-resCh:
			t.Fatalf("StartServing returned before blocked provider completed: %+v", res)
		default:
		}

		cancelStart()

		var res startResult
		select {
		case res = <-resCh:
		case <-time.After(5 * time.Second):
			t.Fatalf("StartServing did not return after context cancellation")
		}

		if res.done != nil {
			t.Fatalf("expected nil result channel on cancelled StartServing")
		}
		if !errors.Is(res.err, context.Canceled) {
			t.Fatalf("StartServing err = %v, want context.Canceled", res.err)
		}
		if st := blocker.Status(); st.Kind != transport.StatusOffline {
			t.Fatalf("blocking backend did not unwind before StartServing returned: %+v", st)
		}
		if st := first.Status(); st.Kind != transport.StatusOff {
			t.Fatalf("first backend not rolled back before StartServing returned: %+v", st)
		}
		if _, acceptErr := ln.Accept(); !errors.Is(acceptErr, net.ErrClosed) {
			t.Fatalf("expected StartServing to close owned listener on cancellation, Accept err = %v", acceptErr)
		}
	})

	t.Run("waits for provider readiness then serves HTTP on assigned port with ExternalOrigin and joins on shutdown", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")
		rt, iso, work := startTestTransportRuntime(t, false)
		lanBackend := transport.NewLANBackend()
		gate := &gatedStartBackend{
			Backend: lanBackend,
			entered: make(chan struct{}),
			release: make(chan struct{}),
		}

		srv, err := New(Config{
			Host:         "127.0.0.1",
			Port:         0,
			AllowRemote:  true,
			CWD:          work,
			IsolatedRoot: iso,
			Runtime:      rt,
			TransportSpecs: []TransportBackendSpec{
				{
					Kind:    transport.BackendLAN,
					Backend: gate,
					Config: transport.BackendConfig{
						BindHost:    "192.0.2.10",
						TrustedLAN:  true,
						TLSRequired: false,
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
		tcpAddr, ok := ln.Addr().(*net.TCPAddr)
		if !ok || tcpAddr.Port <= 0 {
			t.Fatalf("expected assigned TCP port, got %v", ln.Addr())
		}

		startCtx, cancelStart := context.WithCancel(context.Background())
		defer cancelStart()

		type startResult struct {
			done <-chan error
			err  error
		}
		resCh := make(chan startResult, 1)
		go func() {
			done, err := srv.StartServing(startCtx, ln)
			resCh <- startResult{done: done, err: err}
		}()

		select {
		case <-gate.entered:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for gated provider Start")
		}

		select {
		case res := <-resCh:
			t.Fatalf("StartServing returned before provider Start completed: %+v", res)
		default:
		}

		close(gate.release)

		var res startResult
		select {
		case res = <-resCh:
		case <-time.After(5 * time.Second):
			t.Fatalf("StartServing did not return after provider Start released")
		}
		if res.err != nil {
			t.Fatalf("StartServing: %v", res.err)
		}
		if res.done == nil {
			t.Fatalf("expected non-nil Serve result channel on success")
		}

		// Cancelling the startup context after readiness must not affect the running server.
		cancelStart()

		wantOrigin := fmt.Sprintf("http://192.0.2.10:%d", tcpAddr.Port)
		if st := lanBackend.Status(); st.Kind != transport.StatusOnline || st.PublicURL != wantOrigin {
			t.Fatalf("lan backend status after StartServing = %+v, want online %q", st, wantOrigin)
		}
		if got := srv.ExternalOrigin(tcpAddr.Port); got != wantOrigin {
			t.Fatalf("ExternalOrigin(%d) = %q, want %q", tcpAddr.Port, got, wantOrigin)
		}

		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/", tcpAddr.Port))
		if err != nil {
			t.Fatalf("GET live server on assigned port %d: %v", tcpAddr.Port, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET / status = %d, want 200", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("GET / Content-Type = %q, want text/html", ct)
		}

		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}

		select {
		case serveErr := <-res.done:
			if serveErr != nil {
				t.Fatalf("Serve result after Shutdown = %v, want nil", serveErr)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out joining Serve result after Shutdown")
		}

		if st := lanBackend.Status(); st.Kind != transport.StatusOff {
			t.Fatalf("lan backend status after Shutdown = %+v, want off", st)
		}
	})

	t.Run("already-canceled startup context skips provider start closes listener and returns nil channel", func(t *testing.T) {
		rt, iso, work := startTestTransportRuntime(t, false)
		provider := newBlockingStartBackend(transport.BackendTSNet, nil)

		srv, err := New(Config{
			Host:         "127.0.0.1",
			CWD:          work,
			IsolatedRoot: iso,
			Runtime:      rt,
			TransportSpecs: []TransportBackendSpec{
				{
					Kind:    transport.BackendTSNet,
					Backend: provider,
					Config: transport.BackendConfig{
						ControlURL: "https://headscale.internal",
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

		startCtx, cancelStart := context.WithCancel(context.Background())
		cancelStart()

		serveDone, err := srv.StartServing(startCtx, ln)
		if serveDone != nil {
			t.Fatalf("expected nil result channel on already-canceled StartServing")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("StartServing err = %v, want context.Canceled", err)
		}
		if got := provider.startCnt.Load(); got != 0 {
			t.Fatalf("provider Start called %d times, want 0", got)
		}
		if got := provider.stopCount.Load(); got != 0 {
			t.Fatalf("provider Stop called %d times, want 0", got)
		}
		if st := provider.Status(); st.Kind != transport.StatusOff {
			t.Fatalf("provider status = %+v, want off", st)
		}
		if _, acceptErr := ln.Accept(); !errors.Is(acceptErr, net.ErrClosed) {
			t.Fatalf("expected StartServing to close owned listener on already-canceled context, Accept err = %v", acceptErr)
		}
		if srv.life.Err() != nil {
			t.Fatalf("already-canceled startup should not cancel server lifetime: %v", srv.life.Err())
		}

		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			t.Fatalf("Shutdown after canceled StartServing: %v", err)
		}
		if !errors.Is(srv.life.Err(), context.Canceled) {
			t.Fatalf("expected server lifetime canceled after Shutdown, got %v", srv.life.Err())
		}
	})
}
