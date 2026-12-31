//go:build !ios && !android

package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/server"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

func TestParseDesktopConfig(t *testing.T) {
	t.Setenv("PIG_ROAM_ISOLATED_ROOT", "")
	t.Setenv("PIG_ROAM_LANE", "")

	t.Run("defaults", func(t *testing.T) {
		cfg, err := parseDesktopConfig(nil)
		if err != nil {
			t.Fatalf("parseDesktopConfig: %v", err)
		}
		if cfg.Name != "default" || cfg.DataDir != "" || cfg.ExplicitDataDir || cfg.IsolatedRoot != "" || cfg.CWD != "." || cfg.DevTools {
			t.Fatalf("unexpected defaults: %+v", cfg)
		}
		if !shouldRequestSingleInstanceLock(cfg) {
			t.Fatalf("expected default config to request single instance lock")
		}
	})

	t.Run("pi and isolated root flags", func(t *testing.T) {
		tmp := t.TempDir()
		cfg, err := parseDesktopConfig([]string{
			"--pi", "preview",
			"--isolated-root", tmp,
			"--cwd", "/tmp/ws",
			"--devtools",
		})
		if err != nil {
			t.Fatalf("parseDesktopConfig: %v", err)
		}
		cleanRoot := filepath.Clean(tmp)
		wantDataDir := filepath.Join(cleanRoot, "data", "preview")
		wantHome := filepath.Join(cleanRoot, "home")
		wantBins := []string{filepath.Join(wantHome, ".local", "bin")}
		if cfg.Name != "preview" || cfg.ExplicitDataDir || cfg.IsolatedRoot != cleanRoot || cfg.DataDir != wantDataDir || cfg.HomeDir != wantHome || !reflect.DeepEqual(cfg.BinDirs, wantBins) || cfg.CWD != "/tmp/ws" || !cfg.DevTools {
			t.Fatalf("unexpected cfg: %+v", cfg)
		}
		if shouldRequestSingleInstanceLock(cfg) {
			t.Fatalf("expected isolated-root / named config to skip single instance lock")
		}
	})

	t.Run("legacy data-dir and env isolated root", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("PIG_ROAM_ISOLATED_ROOT", tmp)
		dir := filepath.Join(t.TempDir(), "custom-dir")
		cfg, err := parseDesktopConfig([]string{"--data-dir", dir})
		if err != nil {
			t.Fatalf("parseDesktopConfig: %v", err)
		}
		if cfg.Name != "custom-dir" || cfg.DataDir != dir || !cfg.ExplicitDataDir || cfg.IsolatedRoot != filepath.Clean(tmp) {
			t.Fatalf("unexpected cfg: %+v", cfg)
		}
		if shouldRequestSingleInstanceLock(cfg) {
			t.Fatalf("expected explicit data-dir to skip single instance lock")
		}
	})

	t.Run("explicit dir skips single-instance lock even when named default", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "default")
		cfg, err := parseDesktopConfig([]string{"--dir", dir})
		if err != nil {
			t.Fatalf("parseDesktopConfig: %v", err)
		}
		if !cfg.ExplicitDataDir || cfg.DataDir != dir || cfg.Name != "default" {
			t.Fatalf("unexpected cfg: %+v", cfg)
		}
		if shouldRequestSingleInstanceLock(cfg) {
			t.Fatalf("expected explicit --dir to skip single-instance lock")
		}
	})

	t.Run("rejects invalid pi name", func(t *testing.T) {
		for _, args := range [][]string{
			{"--pi", "../../escape"},
			{"--name", "../bad"},
			{"--pi", "UpperCase"},
			{"--pi", "-leading-dash"},
		} {
			if _, err := parseDesktopConfig(args); err == nil {
				t.Fatalf("expected parseDesktopConfig(%v) to fail", args)
			}
		}
	})

	t.Run("rejects pi and dir simultaneously", func(t *testing.T) {
		for _, args := range [][]string{
			{"--pi", "work", "--dir", "/tmp/custom-dir"},
			{"--name", "work", "--data-dir", "/tmp/custom-dir"},
			{"--pi", "work", "--data-dir", "/tmp/custom-dir"},
		} {
			if _, err := parseDesktopConfig(args); err == nil {
				t.Fatalf("expected parseDesktopConfig(%v) to reject simultaneous pi and dir", args)
			}
		}
	})

	t.Run("parses network and lane flags", func(t *testing.T) {
		cfg, err := parseDesktopConfig([]string{
			"--host", "0.0.0.0",
			"--port", "8799",
			"--allow-remote",
			"--allow-remote-terminal",
			"--lane", "sandbox",
		})
		if err != nil {
			t.Fatalf("parseDesktopConfig: %v", err)
		}
		if cfg.Host != "0.0.0.0" || !cfg.HostSet ||
			cfg.Port != 8799 || !cfg.PortSet ||
			!cfg.AllowRemote || !cfg.AllowRemoteSet ||
			!cfg.AllowRemoteTerminal || !cfg.AllowRemoteTerminalSet ||
			cfg.Lane != "sandbox" || !cfg.LaneSet {
			t.Fatalf("unexpected network flags: %+v", cfg)
		}
	})

	t.Run("rejects invalid port and lane", func(t *testing.T) {
		if _, err := parseDesktopConfig([]string{"--port", "70000"}); err == nil {
			t.Fatalf("expected invalid --port to fail")
		}
		if _, err := parseDesktopConfig([]string{"--lane", "bogus"}); err == nil {
			t.Fatalf("expected invalid --lane to fail")
		}
	})
}

func TestResolveDesktopStartup(t *testing.T) {
	t.Setenv("PIG_ROAM_LANE", "")
	port := 9090
	allowTrue := true
	allowFalse := false

	t.Run("empty config uses secure loopback defaults", func(t *testing.T) {
		cfg, err := parseDesktopConfig(nil)
		if err != nil {
			t.Fatal(err)
		}
		startup, err := resolveDesktopStartup(cfg, nil)
		if err != nil {
			t.Fatalf("resolveDesktopStartup: %v", err)
		}
		netCfg := startup.Config
		if netCfg.Host != "127.0.0.1" || netCfg.Port != 0 ||
			netCfg.AllowRemote || netCfg.AllowRemoteTerminal || netCfg.AllowUserCLIExtensions ||
			netCfg.Lane != transport.LanePersonal || len(startup.TransportSpecs) != 0 {
			t.Fatalf("unexpected default startup: %+v", startup)
		}
	})

	t.Run("reads defaults from pi.json", func(t *testing.T) {
		cfg, err := parseDesktopConfig(nil)
		if err != nil {
			t.Fatal(err)
		}
		piCfg := &base.PiConfig{
			Host:                   "0.0.0.0",
			Port:                   &port,
			AllowRemote:            &allowTrue,
			AllowRemoteTerminal:    &allowFalse,
			AllowUserCLIExtensions: &allowTrue,
			Lane:                   "sandbox",
		}
		startup, err := resolveDesktopStartup(cfg, piCfg)
		if err != nil {
			t.Fatalf("resolveDesktopStartup: %v", err)
		}
		netCfg := startup.Config
		if netCfg.Host != "0.0.0.0" || netCfg.Port != 9090 || !netCfg.AllowRemote || netCfg.AllowRemoteTerminal ||
			!netCfg.AllowUserCLIExtensions || netCfg.Lane != transport.LaneSandbox || len(startup.TransportSpecs) != 0 {
			t.Fatalf("unexpected startup: %+v", startup)
		}
	})

	t.Run("CLI flags and explicit false override pi.json and PIG_ROAM_LANE", func(t *testing.T) {
		t.Setenv("PIG_ROAM_LANE", "sandbox")
		piCfg := &base.PiConfig{
			Host:                "0.0.0.0",
			Port:                &port,
			AllowRemote:         &allowTrue,
			AllowRemoteTerminal: &allowTrue,
			Lane:                "personal",
		}

		// Without --lane, PIG_ROAM_LANE overrides pi.json.
		envCfg, err := parseDesktopConfig(nil)
		if err != nil {
			t.Fatal(err)
		}
		envStartup, err := resolveDesktopStartup(envCfg, piCfg)
		if err != nil {
			t.Fatalf("resolveDesktopStartup env: %v", err)
		}
		if envStartup.Config.Lane != transport.LaneSandbox {
			t.Fatalf("env Lane = %q, want sandbox", envStartup.Config.Lane)
		}

		// Explicit CLI flags including explicit false override pi.json and PIG_ROAM_LANE.
		cfg, err := parseDesktopConfig([]string{
			"--host", "127.0.0.1",
			"--port", "8799",
			"--allow-remote=false",
			"--allow-remote-terminal=false",
			"--lane", "enterprise",
		})
		if err != nil {
			t.Fatal(err)
		}
		startup, err := resolveDesktopStartup(cfg, piCfg)
		if err != nil {
			t.Fatalf("resolveDesktopStartup: %v", err)
		}
		netCfg := startup.Config
		if netCfg.Host != "127.0.0.1" || netCfg.Port != 8799 ||
			netCfg.AllowRemote || netCfg.AllowRemoteTerminal ||
			netCfg.Lane != transport.LaneEnterprise || len(startup.TransportSpecs) != 0 {
			t.Fatalf("unexpected overridden startup: %+v", startup)
		}
	})

	t.Run("conflicts and invalid inputs are rejected", func(t *testing.T) {
		cfg, err := parseDesktopConfig([]string{"--host", "0.0.0.0"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resolveDesktopStartup(cfg, nil); err == nil {
			t.Fatalf("expected non-loopback host without --allow-remote to be rejected")
		}

		// Explicit --allow-remote=false conflicts with pi.json non-loopback host.
		conflictCfg, err := parseDesktopConfig([]string{"--allow-remote=false"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resolveDesktopStartup(conflictCfg, &base.PiConfig{
			Host:        "0.0.0.0",
			AllowRemote: &allowTrue,
		}); err == nil || !strings.Contains(err.Error(), "refusing to bind to non-loopback host") {
			t.Fatalf("expected explicit false conflict error, got %v", err)
		}

		// Invalid pi.json lane fails closed.
		emptyCfg, err := parseDesktopConfig(nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resolveDesktopStartup(emptyCfg, &base.PiConfig{Lane: "bogus"}); err == nil || !strings.Contains(err.Error(), "invalid lane") {
			t.Fatalf("expected invalid pi.json lane error, got %v", err)
		}

		// Invalid PIG_ROAM_LANE fails closed when --lane is unset.
		t.Setenv("PIG_ROAM_LANE", "bogus")
		if _, err := resolveDesktopStartup(emptyCfg, nil); err == nil || !strings.Contains(err.Error(), "invalid lane") {
			t.Fatalf("expected invalid PIG_ROAM_LANE error, got %v", err)
		}
	})

	t.Run("locked sovereign lane enforces PolicyLocked on loopback and rejects non-loopback bind", func(t *testing.T) {
		t.Setenv("PIG_ROAM_LANE", "")
		cfg, err := parseDesktopConfig(nil)
		if err != nil {
			t.Fatal(err)
		}
		startup, err := resolveDesktopStartup(cfg, &base.PiConfig{
			Lane: "sovereign",
		})
		if err != nil {
			t.Fatalf("resolveDesktopStartup sovereign loopback: %v", err)
		}
		netCfg := startup.Config
		if netCfg.Host != "127.0.0.1" || netCfg.Lane != transport.LaneSovereign || len(startup.TransportSpecs) != 0 {
			t.Fatalf("unexpected sovereign startup: %+v", startup)
		}

		srv, err := server.New(server.Config{
			Host:                   netCfg.Host,
			Port:                   netCfg.Port,
			AllowRemote:            netCfg.AllowRemote,
			AllowRemoteTerminal:    netCfg.AllowRemoteTerminal,
			AllowUserCLIExtensions: netCfg.AllowUserCLIExtensions,
			Lane:                   netCfg.Lane,
			TransportSpecs:         startup.TransportSpecs,
			CWD:                    t.TempDir(),
		})
		if err != nil {
			t.Fatalf("server.New sovereign: %v", err)
		}
		if !srv.PlatformRegistries().Relays.PolicyLocked() {
			t.Fatalf("expected PolicyLocked() == true in sovereign lane")
		}
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/v2/transport/status", nil)
		req.RemoteAddr = ""
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var st struct {
			Lane       transport.Lane `json:"lane"`
			LanePolicy struct {
				Locked          bool `json:"locked"`
				AllowPortal     bool `json:"allowPortal"`
				AllowTrustedLAN bool `json:"allowTrustedLAN"`
			} `json:"lanePolicy"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
			t.Fatalf("decode status: %v", err)
		}
		if st.Lane != transport.LaneSovereign || !st.LanePolicy.Locked || st.LanePolicy.AllowPortal || st.LanePolicy.AllowTrustedLAN {
			t.Fatalf("unexpected sovereign status: %+v", st)
		}

		// Non-loopback bind in sovereign lane is rejected.
		if _, err := resolveDesktopStartup(cfg, &base.PiConfig{
			Host:        "0.0.0.0",
			AllowRemote: &allowTrue,
			Lane:        "sovereign",
		}); err == nil || !strings.Contains(err.Error(), `rejected by lane "sovereign"`) {
			t.Fatalf("expected sovereign non-loopback rejection, got %v", err)
		}

		// PIG_ROAM_LANE=sovereign also locks and rejects non-loopback pi.json bind.
		t.Setenv("PIG_ROAM_LANE", "sovereign")
		if _, err := resolveDesktopStartup(cfg, &base.PiConfig{
			Host:        "0.0.0.0",
			AllowRemote: &allowTrue,
		}); err == nil || !strings.Contains(err.Error(), `rejected by lane "sovereign"`) {
			t.Fatalf("expected PIG_ROAM_LANE=sovereign non-loopback rejection, got %v", err)
		}

		// Locked sovereign lane from pi.json rejects downgrade via PIG_ROAM_LANE or --lane.
		t.Setenv("PIG_ROAM_LANE", "personal")
		if _, err := resolveDesktopStartup(cfg, &base.PiConfig{Lane: "sovereign"}); err == nil || !strings.Contains(err.Error(), `cannot override locked lane "sovereign" from pi.json`) {
			t.Fatalf("expected locked lane env downgrade rejection, got %v", err)
		}
		t.Setenv("PIG_ROAM_LANE", "")
		downgradeCfg, err := parseDesktopConfig([]string{"--lane", "enterprise"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resolveDesktopStartup(downgradeCfg, &base.PiConfig{Lane: "sovereign"}); err == nil || !strings.Contains(err.Error(), `cannot override locked lane "sovereign" from pi.json`) {
			t.Fatalf("expected locked lane CLI downgrade rejection, got %v", err)
		}
	})

	t.Run("resolves transport specs from saved active profiles", func(t *testing.T) {
		t.Setenv("PIG_ROAM_LANE", "")
		cfg, err := parseDesktopConfig(nil)
		if err != nil {
			t.Fatal(err)
		}

		t.Run("explicit saved LAN active profile", func(t *testing.T) {
			startup, err := resolveDesktopStartup(cfg, &base.PiConfig{
				Host:        "0.0.0.0",
				Port:        &port,
				AllowRemote: &allowTrue,
				Lane:        "personal",
				Transport:   json.RawMessage(`{"active":["lan"]}`),
			})
			if err != nil {
				t.Fatalf("resolveDesktopStartup: %v", err)
			}
			want := []server.TransportBackendSpec{{
				Kind: transport.BackendLAN,
				Config: transport.BackendConfig{
					Lane:        transport.LanePersonal,
					BindHost:    "0.0.0.0",
					ListenPort:  9090,
					TrustedLAN:  true,
					TLSRequired: false,
				},
			}}
			if !reflect.DeepEqual(startup.TransportSpecs, want) {
				t.Fatalf("TransportSpecs = %+v, want %+v", startup.TransportSpecs, want)
			}
		})

		t.Run("explicit saved LAN active profile with zero port", func(t *testing.T) {
			want := []server.TransportBackendSpec{{
				Kind: transport.BackendLAN,
				Config: transport.BackendConfig{
					Lane:        transport.LanePersonal,
					BindHost:    "0.0.0.0",
					ListenPort:  0,
					TrustedLAN:  true,
					TLSRequired: false,
				},
			}}

			t.Run("deliberate ephemeral desktop default when pi.json omits port", func(t *testing.T) {
				startup, err := resolveDesktopStartup(cfg, &base.PiConfig{
					Host:        "0.0.0.0",
					AllowRemote: &allowTrue,
					Transport:   json.RawMessage(`{"active":["lan"]}`),
				})
				if err != nil {
					t.Fatalf("resolveDesktopStartup: %v", err)
				}
				if startup.Config.Port != 0 {
					t.Fatalf("Port = %d, want 0", startup.Config.Port)
				}
				if !reflect.DeepEqual(startup.TransportSpecs, want) {
					t.Fatalf("TransportSpecs = %+v, want %+v", startup.TransportSpecs, want)
				}
			})

			t.Run("explicit --port 0 overrides valid saved pi.json port", func(t *testing.T) {
				dir := t.TempDir()
				if err := os.WriteFile(filepath.Join(dir, "pi.json"), []byte(`{"host":"0.0.0.0","port":9090,"allowRemote":true,"transport":{"active":["lan"]}}`), 0o600); err != nil {
					t.Fatalf("write pi.json: %v", err)
				}
				savedCfg, err := base.ReadConfig(dir)
				if err != nil {
					t.Fatalf("ReadConfig: %v", err)
				}
				flagCfg, err := parseDesktopConfig([]string{"--port", "0"})
				if err != nil {
					t.Fatalf("parseDesktopConfig: %v", err)
				}
				if flagCfg.Port != 0 || !flagCfg.PortSet {
					t.Fatalf("unexpected --port 0 parse: Port=%d PortSet=%v", flagCfg.Port, flagCfg.PortSet)
				}
				startup, err := resolveDesktopStartup(flagCfg, savedCfg)
				if err != nil {
					t.Fatalf("resolveDesktopStartup: %v", err)
				}
				if startup.Config.Port != 0 {
					t.Fatalf("Port = %d, want 0", startup.Config.Port)
				}
				if !reflect.DeepEqual(startup.TransportSpecs, want) {
					t.Fatalf("TransportSpecs = %+v, want %+v", startup.TransportSpecs, want)
				}
			})

			t.Run("ReadConfig rejects persisted port 0 in pi.json", func(t *testing.T) {
				dir := t.TempDir()
				if err := os.WriteFile(filepath.Join(dir, "pi.json"), []byte(`{"host":"0.0.0.0","port":0,"allowRemote":true,"transport":{"active":["lan"]}}`), 0o600); err != nil {
					t.Fatalf("write pi.json: %v", err)
				}
				if _, err := base.ReadConfig(dir); err == nil || !strings.Contains(err.Error(), `"port" must be a port number`) {
					t.Fatalf("ReadConfig err = %v, want invalid port number error", err)
				}
			})
		})

		t.Run("absent profiles produce no transport specs", func(t *testing.T) {
			for _, tc := range []struct {
				name      string
				transport json.RawMessage
			}{
				{"nil transport", nil},
				{"empty transport object", json.RawMessage(`{}`)},
				{"empty active list", json.RawMessage(`{"active":[]}`)},
			} {
				t.Run(tc.name, func(t *testing.T) {
					startup, err := resolveDesktopStartup(cfg, &base.PiConfig{
						Host:        "0.0.0.0",
						Port:        &port,
						AllowRemote: &allowTrue,
						Transport:   tc.transport,
					})
					if err != nil {
						t.Fatalf("resolveDesktopStartup: %v", err)
					}
					if len(startup.TransportSpecs) != 0 {
						t.Fatalf("TransportSpecs = %+v, want empty", startup.TransportSpecs)
					}
				})
			}
		})

		t.Run("zero host, no allowRemote, and disallowed profiles are rejected", func(t *testing.T) {
			cases := []struct {
				name    string
				piCfg   *base.PiConfig
				wantErr string
			}{
				{
					name: "LAN with zero host defaults to loopback",
					piCfg: &base.PiConfig{
						Host:        "",
						Port:        &port,
						AllowRemote: &allowTrue,
						Transport:   json.RawMessage(`{"active":["lan"]}`),
					},
					wantErr: `transport "lan" requires explicit non-loopback host and allowRemote`,
				},
				{
					name: "LAN with non-loopback host and no allowRemote",
					piCfg: &base.PiConfig{
						Host:      "0.0.0.0",
						Port:      &port,
						Transport: json.RawMessage(`{"active":["lan"]}`),
					},
					wantErr: "refusing to bind to non-loopback host",
				},
				{
					name: "LAN with zero host and no allowRemote",
					piCfg: &base.PiConfig{
						Port:      &port,
						Transport: json.RawMessage(`{"active":["lan"]}`),
					},
					wantErr: `transport "lan" requires explicit non-loopback host and allowRemote`,
				},
				{
					name: "disallowed LAN in sovereign lane",
					piCfg: &base.PiConfig{
						Host:        "0.0.0.0",
						Port:        &port,
						AllowRemote: &allowTrue,
						Lane:        "sovereign",
						Transport:   json.RawMessage(`{"active":["lan"]}`),
					},
					wantErr: `rejected by lane "sovereign"`,
				},
				{
					name: "disallowed tsnet in sovereign lane",
					piCfg: &base.PiConfig{
						Lane:      "sovereign",
						Transport: json.RawMessage(`{"active":["tsnet"]}`),
					},
					wantErr: `transport "tsnet" rejected by lane "sovereign"`,
				},
				{
					name: "disallowed portal profile",
					piCfg: &base.PiConfig{
						Transport: json.RawMessage(`{"active":["portal"]}`),
					},
					wantErr: `transport "portal" is unsupported via pi.json transport.active`,
				},
				{
					name: "disallowed proxy profile",
					piCfg: &base.PiConfig{
						Transport: json.RawMessage(`{"active":["proxy"]}`),
					},
					wantErr: `transport "proxy" is unsupported via pi.json transport.active`,
				},
				{
					name: "unknown profile",
					piCfg: &base.PiConfig{
						Transport: json.RawMessage(`{"active":["bogus"]}`),
					},
					wantErr: `unknown transport "bogus"`,
				},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					if _, err := resolveDesktopStartup(cfg, tc.piCfg); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
						t.Fatalf("resolveDesktopStartup err = %v, want substring %q", err, tc.wantErr)
					}
				})
			}
		})
	})

	t.Run("derives WebView URL from actual listener independently of advertised external origin", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")

		// IPv4 wildcard listener uses 127.0.0.1 for WebView while advertising server LAN origin.
		lanSrv, err := server.New(server.Config{
			Host:        "0.0.0.0",
			AllowRemote: true,
			CWD:         t.TempDir(),
			DiscoverLANIP: func() (net.IP, error) {
				return net.ParseIP("100.88.12.34"), nil
			},
		})
		if err != nil {
			t.Fatalf("server.New lan: %v", err)
		}
		wv, adv, err := resolveDesktopURLs(&net.TCPAddr{IP: net.IPv4zero, Port: 8799}, lanSrv)
		if err != nil {
			t.Fatalf("resolveDesktopURLs wildcard v4: %v", err)
		}
		if wv != "http://127.0.0.1:8799" {
			t.Fatalf("webviewURL = %q, want http://127.0.0.1:8799", wv)
		}
		if adv != "http://100.88.12.34:8799" {
			t.Fatalf("advertisedURL = %q, want http://100.88.12.34:8799", adv)
		}

		// Actual listener bind uses its real ephemeral TCP port and http:// scheme,
		// never adopting the external URL's scheme or :8443 port.
		publicSrv, err := server.New(server.Config{
			Host:      "127.0.0.1",
			PublicURL: "https://roam.example.ts.net:8443",
			CWD:       t.TempDir(),
		})
		if err != nil {
			t.Fatalf("server.New public: %v", err)
		}
		ln, _, err := publicSrv.Listen()
		if err != nil {
			t.Fatalf("publicSrv.Listen: %v", err)
		}
		defer ln.Close()
		boundAddr := ln.Addr().(*net.TCPAddr)
		wvBound, advBound, err := resolveDesktopURLs(boundAddr, publicSrv)
		if err != nil {
			t.Fatalf("resolveDesktopURLs actual bind: %v", err)
		}
		wantBound := fmt.Sprintf("http://127.0.0.1:%d", boundAddr.Port)
		if wvBound != wantBound || advBound != "https://roam.example.ts.net:8443" {
			t.Fatalf("actual bind URLs = (%q, %q), want (%q, https://roam.example.ts.net:8443)", wvBound, advBound, wantBound)
		}

		// IPv6 wildcard listener uses [::1] and never adopts the external URL's scheme or port.
		wv6, adv6, err := resolveDesktopURLs(&net.TCPAddr{IP: net.IPv6unspecified, Port: 54321}, publicSrv)
		if err != nil {
			t.Fatalf("resolveDesktopURLs wildcard v6: %v", err)
		}
		if wv6 != "http://[::1]:54321" || adv6 != "https://roam.example.ts.net:8443" {
			t.Fatalf("wildcard v6 URLs = (%q, %q), want (http://[::1]:54321, https://roam.example.ts.net:8443)", wv6, adv6)
		}

		// Address-specific IPv4 bind uses the bound address directly (never invents 127.0.0.1)
		// and keeps http:// and actual TCP port even when external origin is https on another port.
		wvSpec4, advSpec4, err := resolveDesktopURLs(&net.TCPAddr{IP: net.ParseIP("192.168.1.50"), Port: 8799}, publicSrv)
		if err != nil {
			t.Fatalf("resolveDesktopURLs specific v4: %v", err)
		}
		if wvSpec4 != "http://192.168.1.50:8799" || advSpec4 != "https://roam.example.ts.net:8443" {
			t.Fatalf("specific v4 URLs = (%q, %q), want (http://192.168.1.50:8799, https://roam.example.ts.net:8443)", wvSpec4, advSpec4)
		}

		// Address-specific IPv6 bind uses the bound IPv6 address directly.
		spec6Srv, err := server.New(server.Config{
			Host:        "fd00::5",
			AllowRemote: true,
			PublicURL:   "https://roam.example.com",
			CWD:         t.TempDir(),
		})
		if err != nil {
			t.Fatalf("server.New specific v6: %v", err)
		}
		wvSpec6, advSpec6, err := resolveDesktopURLs(&net.TCPAddr{IP: net.ParseIP("fd00::5"), Port: 8799}, spec6Srv)
		if err != nil {
			t.Fatalf("resolveDesktopURLs specific v6: %v", err)
		}
		if wvSpec6 != "http://[fd00::5]:8799" || advSpec6 != "https://roam.example.com" {
			t.Fatalf("specific v6 URLs = (%q, %q), want (http://[fd00::5]:8799, https://roam.example.com)", wvSpec6, advSpec6)
		}

		// IPv6 link-local bind percent-encodes its zone identifier per RFC 6874.
		wvZone, advZone, err := resolveDesktopURLs(&net.TCPAddr{IP: net.ParseIP("fe80::1"), Port: 8799, Zone: "en0"}, publicSrv)
		if err != nil {
			t.Fatalf("resolveDesktopURLs zoned v6: %v", err)
		}
		if wvZone != "http://[fe80::1%25en0]:8799" || advZone != "https://roam.example.ts.net:8443" {
			t.Fatalf("zoned v6 URLs = (%q, %q), want (http://[fe80::1%%25en0]:8799, https://roam.example.ts.net:8443)", wvZone, advZone)
		}
		if originOf(wvZone) == "" {
			t.Fatalf("originOf(%q) returned empty origin", wvZone)
		}

		// Loopback IPv4 and IPv6 binds preserve their respective loopback addresses.
		lbSrv, err := server.New(server.Config{
			Host: "127.0.0.1",
			CWD:  t.TempDir(),
		})
		if err != nil {
			t.Fatalf("server.New loopback: %v", err)
		}
		wvLB4, advLB4, err := resolveDesktopURLs(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8799}, lbSrv)
		if err != nil {
			t.Fatalf("resolveDesktopURLs loopback v4: %v", err)
		}
		if wvLB4 != "http://127.0.0.1:8799" || advLB4 != "http://127.0.0.1:8799" {
			t.Fatalf("loopback v4 URLs = (%q, %q)", wvLB4, advLB4)
		}

		lb6Srv, err := server.New(server.Config{
			Host: "::1",
			CWD:  t.TempDir(),
		})
		if err != nil {
			t.Fatalf("server.New loopback v6: %v", err)
		}
		wvLB6, advLB6, err := resolveDesktopURLs(&net.TCPAddr{IP: net.IPv6loopback, Port: 8799}, lb6Srv)
		if err != nil {
			t.Fatalf("resolveDesktopURLs loopback v6: %v", err)
		}
		if wvLB6 != "http://[::1]:8799" || advLB6 != "http://[::1]:8799" {
			t.Fatalf("loopback v6 URLs = (%q, %q)", wvLB6, advLB6)
		}

		// Nil listener address or invalid port fails closed.
		if _, _, err := resolveDesktopURLs(nil, lbSrv); err == nil {
			t.Fatalf("expected error for nil listenAddr")
		}
		if _, _, err := resolveDesktopURLs(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0}, lbSrv); err == nil {
			t.Fatalf("expected error for zero port")
		}
	})
}
