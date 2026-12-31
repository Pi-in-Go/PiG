// SPDX-License-Identifier: MIT

package base_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/server"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

func TestResolveStartupConfig(t *testing.T) {
	t.Run("empty defaults are secure and loopback-only with no active transports", func(t *testing.T) {
		for _, piCfg := range []*base.PiConfig{nil, {}} {
			got, err := base.ResolveStartupConfig(base.StartupConfigInput{DefaultPort: base.DefaultPort, PiConfig: piCfg})
			if err != nil {
				t.Fatalf("ResolveStartupConfig(%+v): %v", piCfg, err)
			}
			if got.Host != base.DefaultHost || got.Port != base.DefaultPort ||
				got.AllowRemote || got.AllowRemoteTerminal || got.AllowUserCLIExtensions ||
				got.Lane != transport.LanePersonal || len(got.ActiveTransports) != 0 {
				t.Fatalf("unexpected defaults: %+v", got)
			}
		}
	})

	t.Run("honors pi.json and PIG_ROAM_LANE precedence", func(t *testing.T) {
		got, err := base.ResolveStartupConfig(base.StartupConfigInput{
			PiConfig: &base.PiConfig{
				Host:                   "0.0.0.0",
				Port:                   new(9123),
				AllowRemote:            new(true),
				AllowRemoteTerminal:    new(true),
				AllowUserCLIExtensions: new(true),
				Lane:                   "sandbox",
				Transport:              json.RawMessage(`{"active":["LAN"," tsnet "]}`),
			},
		})
		if err != nil {
			t.Fatalf("ResolveStartupConfig: %v", err)
		}
		if got.Host != "0.0.0.0" || got.Port != 9123 ||
			!got.AllowRemote || !got.AllowRemoteTerminal || !got.AllowUserCLIExtensions ||
			got.Lane != transport.LaneSandbox ||
			!slices.Equal(got.ActiveTransports, []transport.BackendKind{transport.BackendLAN, transport.BackendTSNet}) {
			t.Fatalf("unexpected file config: %+v", got)
		}

		gotEnv, err := base.ResolveStartupConfig(base.StartupConfigInput{
			PiConfig: &base.PiConfig{Lane: "sandbox"},
			EnvLane:  "enterprise",
		})
		if err != nil || gotEnv.Lane != transport.LaneEnterprise {
			t.Fatalf("env override = (%+v, %v), want enterprise", gotEnv, err)
		}
	})

	t.Run("explicit false and CLI overrides win over pi.json and env", func(t *testing.T) {
		got, err := base.ResolveStartupConfig(base.StartupConfigInput{
			DefaultPort: base.DefaultPort,
			PiConfig: &base.PiConfig{
				Host:                   "0.0.0.0",
				Port:                   new(9123),
				AllowRemote:            new(true),
				AllowRemoteTerminal:    new(true),
				AllowUserCLIExtensions: new(true),
				Lane:                   "sandbox",
			},
			EnvLane: "bogus-overridden-by-flag",
			Overrides: base.StartupConfigOverrides{
				Host:                   "",
				HostSet:                true,
				Port:                   0,
				PortSet:                true,
				AllowRemote:            false,
				AllowRemoteSet:         true,
				AllowRemoteTerminal:    false,
				AllowRemoteTerminalSet: true,
				Lane:                   transport.LaneEnterprise,
				LaneSet:                true,
			},
		})
		if err != nil {
			t.Fatalf("ResolveStartupConfig: %v", err)
		}
		if got.Host != base.DefaultHost || got.Port != 0 ||
			got.AllowRemote || got.AllowRemoteTerminal || !got.AllowUserCLIExtensions ||
			got.Lane != transport.LaneEnterprise {
			t.Fatalf("unexpected overridden config: %+v", got)
		}
	})

	t.Run("empty and null transport forms leave active transports empty", func(t *testing.T) {
		for _, raw := range []string{``, `null`, `{}`, `{"active":null}`, `{"active":[]}`} {
			got, err := base.ResolveStartupConfig(base.StartupConfigInput{
				DefaultPort: base.DefaultPort,
				PiConfig:    &base.PiConfig{Transport: json.RawMessage(raw)},
			})
			if err != nil {
				t.Fatalf("ResolveStartupConfig(transport=%s): %v", raw, err)
			}
			if len(got.ActiveTransports) != 0 {
				t.Fatalf("transport=%s: ActiveTransports = %v, want empty", raw, got.ActiveTransports)
			}
		}
	})

	t.Run("invalid inputs, malformed transport.active, and locked sovereign non-loopback binds fail closed", func(t *testing.T) {
		cases := []struct {
			name    string
			in      base.StartupConfigInput
			wantErr string
		}{
			{
				name: "invalid pi.json lane fails closed even when --lane is set",
				in: base.StartupConfigInput{
					PiConfig:  &base.PiConfig{Lane: "bogus"},
					Overrides: base.StartupConfigOverrides{Lane: transport.LaneEnterprise, LaneSet: true},
				},
				wantErr: "invalid lane",
			},
			{
				name:    "invalid env lane fails when --lane unset",
				in:      base.StartupConfigInput{EnvLane: "bogus"},
				wantErr: "invalid lane",
			},
			{
				name:    "out-of-range port fails",
				in:      base.StartupConfigInput{Overrides: base.StartupConfigOverrides{Port: 70000, PortSet: true}},
				wantErr: "invalid port",
			},
			{
				name: "sovereign rejects non-loopback plaintext bind",
				in: base.StartupConfigInput{
					PiConfig: &base.PiConfig{Host: "0.0.0.0", AllowRemote: new(true), Lane: "sovereign"},
				},
				wantErr: `rejected by lane "sovereign"`,
			},
			{
				name: "locked pi.json lane rejects env downgrade",
				in: base.StartupConfigInput{
					PiConfig: &base.PiConfig{Lane: "sovereign"},
					EnvLane:  "personal",
				},
				wantErr: `cannot override locked lane "sovereign" from pi.json`,
			},
			{
				name: "locked pi.json lane rejects CLI override downgrade",
				in: base.StartupConfigInput{
					PiConfig:  &base.PiConfig{Lane: "sovereign"},
					Overrides: base.StartupConfigOverrides{Lane: transport.LaneEnterprise, LaneSet: true},
				},
				wantErr: `cannot override locked lane "sovereign" from pi.json`,
			},
			{
				name:    "non-object transport fails",
				in:      base.StartupConfigInput{PiConfig: &base.PiConfig{Transport: json.RawMessage(`["lan"]`)}},
				wantErr: `must be a JSON object`,
			},
			{
				name:    "malformed transport JSON fails",
				in:      base.StartupConfigInput{PiConfig: &base.PiConfig{Transport: json.RawMessage(`{bad`)}},
				wantErr: `must be a JSON object`,
			},
			{
				name:    "non-array transport.active fails",
				in:      base.StartupConfigInput{PiConfig: &base.PiConfig{Transport: json.RawMessage(`{"active":"lan"}`)}},
				wantErr: `must be an array of transport names`,
			},
			{
				name:    "null transport.active entry fails",
				in:      base.StartupConfigInput{PiConfig: &base.PiConfig{Transport: json.RawMessage(`{"active":[null]}`)}},
				wantErr: `must be a non-empty transport name`,
			},
			{
				name:    "non-string transport.active entry fails",
				in:      base.StartupConfigInput{PiConfig: &base.PiConfig{Transport: json.RawMessage(`{"active":[123]}`)}},
				wantErr: `must be a string`,
			},
			{
				name:    "empty transport.active entry fails",
				in:      base.StartupConfigInput{PiConfig: &base.PiConfig{Transport: json.RawMessage(`{"active":["  "]}`)}},
				wantErr: `transport name must not be empty`,
			},
			{
				name:    "unknown transport.active entry fails",
				in:      base.StartupConfigInput{PiConfig: &base.PiConfig{Transport: json.RawMessage(`{"active":["ngrok"]}`)}},
				wantErr: `unknown transport "ngrok"`,
			},
			{
				name:    "duplicate transport.active entry fails case-insensitively",
				in:      base.StartupConfigInput{PiConfig: &base.PiConfig{Transport: json.RawMessage(`{"active":["lan","LAN"]}`)}},
				wantErr: `duplicate transport "lan"`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := base.ResolveStartupConfig(tc.in); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
				}
			})
		}

		// Locked sovereign on loopback succeeds from pi.json, env, and matching override.
		for _, in := range []base.StartupConfigInput{
			{PiConfig: &base.PiConfig{Lane: "sovereign"}},
			{PiConfig: &base.PiConfig{Lane: "sovereign"}, Overrides: base.StartupConfigOverrides{Lane: transport.LaneSovereign, LaneSet: true}},
			{EnvLane: "sovereign"},
			{Overrides: base.StartupConfigOverrides{Host: "::1", HostSet: true, Lane: transport.LaneSovereign, LaneSet: true}},
		} {
			got, err := base.ResolveStartupConfig(in)
			if err != nil || got.Lane != transport.LaneSovereign {
				t.Fatalf("ResolveStartupConfig(%+v) = (%+v, %v), want sovereign", in, got, err)
			}
		}
	})
}

func TestResolveTransportSpecsAndStartupEffects(t *testing.T) {
	t.Run("default config produces no transport specs and starts server with no active backends", func(t *testing.T) {
		cfg, err := base.ResolveStartupConfig(base.StartupConfigInput{DefaultPort: base.DefaultPort})
		if err != nil {
			t.Fatalf("ResolveStartupConfig: %v", err)
		}
		specs, err := server.ResolveTransportSpecs(cfg)
		if err != nil {
			t.Fatalf("ResolveTransportSpecs: %v", err)
		}
		if len(specs) != 0 {
			t.Fatalf("expected no transport specs by default, got %+v", specs)
		}

		srv, err := server.New(server.Config{
			Host:           cfg.Host,
			Port:           cfg.Port,
			AllowRemote:    cfg.AllowRemote,
			Lane:           cfg.Lane,
			TransportSpecs: specs,
			CWD:            t.TempDir(),
		})
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/v2/transport/status", nil)
		req.RemoteAddr = ""
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var st struct {
			Backends []any `json:"backends"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
			t.Fatalf("decode status: %v", err)
		}
		if len(st.Backends) != 0 {
			t.Fatalf("expected no active backends by default, got %+v", st.Backends)
		}
	})

	t.Run("accepted lan and tsnet forms derive plaintext LAN only when permitted and never synthesize identity", func(t *testing.T) {
		cfg, err := base.ResolveStartupConfig(base.StartupConfigInput{
			PiConfig: &base.PiConfig{
				Host:        "0.0.0.0",
				Port:        new(9123),
				AllowRemote: new(true),
				Lane:        "enterprise",
				Transport:   json.RawMessage(`{"active":["lan","tsnet"]}`),
			},
		})
		if err != nil {
			t.Fatalf("ResolveStartupConfig: %v", err)
		}
		specs, err := server.ResolveTransportSpecs(cfg)
		if err != nil {
			t.Fatalf("ResolveTransportSpecs: %v", err)
		}
		if len(specs) != 2 {
			t.Fatalf("len(specs) = %d, want 2", len(specs))
		}

		lan := specs[0]
		if lan.Kind != transport.BackendLAN || lan.Backend != nil ||
			lan.Config.Lane != transport.LaneEnterprise ||
			lan.Config.BindHost != "0.0.0.0" || lan.Config.ListenPort != 9123 ||
			!lan.Config.TrustedLAN || lan.Config.TLSRequired ||
			lan.Config.AuthEnabled || lan.Config.HasOwner {
			t.Fatalf("unexpected lan spec: %+v", lan)
		}

		ts := specs[1]
		if ts.Kind != transport.BackendTSNet || ts.Backend != nil ||
			ts.Config.Lane != transport.LaneEnterprise ||
			ts.Config.BindHost != "" || ts.Config.ListenPort != 9123 ||
			ts.Config.ControlURL != "" ||
			ts.Config.TrustedLAN || ts.Config.TLSRequired ||
			ts.Config.AuthEnabled || ts.Config.HasOwner {
			t.Fatalf("unexpected tsnet spec: %+v", ts)
		}

		// Wiring into server.New without runtime auth/owner must fail closed (no synthesized auth/owner).
		for _, spec := range specs {
			_, err := server.New(server.Config{
				Host:           cfg.Host,
				Port:           cfg.Port,
				AllowRemote:    cfg.AllowRemote,
				Lane:           cfg.Lane,
				TransportSpecs: []server.TransportBackendSpec{spec},
				CWD:            t.TempDir(),
			})
			if err == nil || !strings.Contains(err.Error(), "requires auth and an owner") {
				t.Fatalf("server.New(%q) without runtime auth = %v, want auth/owner rejection", spec.Kind, err)
			}
		}
	})

	t.Run("live LAN backend advertises plain HTTP PublicURL with configured port and rejects disallowed profile", func(t *testing.T) {
		cfg, err := base.ResolveStartupConfig(base.StartupConfigInput{
			PiConfig: &base.PiConfig{
				Host:        "192.0.2.10",
				Port:        new(9123),
				AllowRemote: new(true),
				Lane:        "personal",
				Transport:   json.RawMessage(`{"active":["lan"]}`),
			},
		})
		if err != nil {
			t.Fatalf("ResolveStartupConfig: %v", err)
		}
		specs, err := server.ResolveTransportSpecs(cfg)
		if err != nil {
			t.Fatalf("ResolveTransportSpecs: %v", err)
		}
		if len(specs) != 1 || specs[0].Kind != transport.BackendLAN {
			t.Fatalf("unexpected specs: %+v", specs)
		}

		startCfg := specs[0].Config
		startCfg.AuthEnabled = true
		startCfg.HasOwner = true

		lan := transport.NewLANBackend()
		if err := lan.Start(t.Context(), startCfg, nil); err != nil {
			t.Fatalf("LANBackend.Start: %v", err)
		}
		defer func() { _ = lan.Stop(t.Context()) }()

		st := lan.Status()
		if st.Kind != transport.StatusOnline {
			t.Fatalf("LANBackend status kind = %q, want %q", st.Kind, transport.StatusOnline)
		}
		if wantURL := "http://192.0.2.10:9123"; st.PublicURL != wantURL {
			t.Fatalf("LANBackend PublicURL = %q, want %q (must not fabricate https://)", st.PublicURL, wantURL)
		}

		// Disallowed sovereign profile forbids plaintext LAN both at spec resolution and live start.
		disallowed := cfg
		disallowed.Lane = transport.LaneSovereign
		if _, err := server.ResolveTransportSpecs(disallowed); err == nil || !strings.Contains(err.Error(), `rejected by lane "sovereign"`) {
			t.Fatalf("ResolveTransportSpecs(sovereign lan) = %v, want sovereign rejection", err)
		}
		disallowedStart := startCfg
		disallowedStart.Lane = transport.LaneSovereign
		sovereignLAN := transport.NewLANBackend()
		if err := sovereignLAN.Start(t.Context(), disallowedStart, nil); err == nil || !strings.Contains(err.Error(), `forbids plaintext trusted_lan`) {
			t.Fatalf("LANBackend.Start(sovereign lan) = %v, want plaintext LAN rejection", err)
		}
		if st := sovereignLAN.Status(); st.Kind != transport.StatusOff || st.PublicURL != "" {
			t.Fatalf("disallowed sovereign LANBackend status = %+v, want off with empty PublicURL", st)
		}
	})

	t.Run("tsnet works on loopback without requiring remote HTTP bind", func(t *testing.T) {
		cfg, err := base.ResolveStartupConfig(base.StartupConfigInput{
			DefaultPort: base.DefaultPort,
			PiConfig:    &base.PiConfig{Transport: json.RawMessage(`{"active":["tsnet"]}`)},
		})
		if err != nil {
			t.Fatalf("ResolveStartupConfig: %v", err)
		}
		specs, err := server.ResolveTransportSpecs(cfg)
		if err != nil {
			t.Fatalf("ResolveTransportSpecs: %v", err)
		}
		if len(specs) != 1 || specs[0].Kind != transport.BackendTSNet || specs[0].Config.ListenPort != base.DefaultPort {
			t.Fatalf("unexpected tsnet loopback specs: %+v", specs)
		}
	})

	t.Run("rejects unsupported, unknown, and policy-violating selections", func(t *testing.T) {
		cases := []struct {
			name    string
			cfg     base.ResolvedStartupConfig
			wantErr string
		}{
			{
				name: "lan rejected on loopback",
				cfg: base.ResolvedStartupConfig{
					Host:             base.DefaultHost,
					AllowRemote:      true,
					Lane:             transport.LanePersonal,
					ActiveTransports: []transport.BackendKind{transport.BackendLAN},
				},
				wantErr: `requires explicit non-loopback host and allowRemote`,
			},
			{
				name: "lan rejected without allowRemote",
				cfg: base.ResolvedStartupConfig{
					Host:             "0.0.0.0",
					AllowRemote:      false,
					Lane:             transport.LanePersonal,
					ActiveTransports: []transport.BackendKind{transport.BackendLAN},
				},
				wantErr: `refusing to bind to non-loopback host`,
			},
			{
				name: "lan rejected with empty host",
				cfg: base.ResolvedStartupConfig{
					Host:             "",
					AllowRemote:      true,
					Lane:             transport.LanePersonal,
					ActiveTransports: []transport.BackendKind{transport.BackendLAN},
				},
				wantErr: `requires explicit non-loopback host and allowRemote`,
			},
			{
				name: "lan rejected in sovereign lane",
				cfg: base.ResolvedStartupConfig{
					Host:             "0.0.0.0",
					AllowRemote:      true,
					Lane:             transport.LaneSovereign,
					ActiveTransports: []transport.BackendKind{transport.BackendLAN},
				},
				wantErr: `rejected by lane "sovereign"`,
			},
			{
				name: "tsnet rejected in sovereign lane without Headscale control_url",
				cfg: base.ResolvedStartupConfig{
					Host:             base.DefaultHost,
					Lane:             transport.LaneSovereign,
					ActiveTransports: []transport.BackendKind{transport.BackendTSNet},
				},
				wantErr: `rejected by lane "sovereign"`,
			},
			{
				name: "proxy rejected as unsupported via transport.active",
				cfg: base.ResolvedStartupConfig{
					Host:             base.DefaultHost,
					Lane:             transport.LanePersonal,
					ActiveTransports: []transport.BackendKind{transport.BackendProxy},
				},
				wantErr: `unsupported via pi.json transport.active`,
			},
			{
				name: "iroh rejected as unsupported via transport.active",
				cfg: base.ResolvedStartupConfig{
					Host:             base.DefaultHost,
					Lane:             transport.LanePersonal,
					ActiveTransports: []transport.BackendKind{transport.BackendIroh},
				},
				wantErr: `unsupported via pi.json transport.active`,
			},
			{
				name: "portal rejected as unsupported via transport.active",
				cfg: base.ResolvedStartupConfig{
					Host:             base.DefaultHost,
					Lane:             transport.LanePersonal,
					ActiveTransports: []transport.BackendKind{transport.BackendPortal},
				},
				wantErr: `unsupported via pi.json transport.active`,
			},
			{
				name: "unknown transport rejected",
				cfg: base.ResolvedStartupConfig{
					Host:             base.DefaultHost,
					Lane:             transport.LanePersonal,
					ActiveTransports: []transport.BackendKind{"bogus"},
				},
				wantErr: `unknown transport "bogus"`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := server.ResolveTransportSpecs(tc.cfg); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("ResolveTransportSpecs(%+v) = %v, want substring %q", tc.cfg, err, tc.wantErr)
				}
			})
		}
	})
}
