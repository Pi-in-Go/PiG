//go:build !ios && !android

package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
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

func TestResolveDesktopNetworkConfig(t *testing.T) {
	t.Setenv("PIG_ROAM_LANE", "")
	port := 9090
	allowTrue := true
	allowFalse := false

	t.Run("empty config uses secure loopback defaults", func(t *testing.T) {
		cfg, err := parseDesktopConfig(nil)
		if err != nil {
			t.Fatal(err)
		}
		netCfg, err := resolveDesktopNetworkConfig(cfg, nil)
		if err != nil {
			t.Fatalf("resolveDesktopNetworkConfig: %v", err)
		}
		if netCfg.Host != "127.0.0.1" || netCfg.Port != 0 ||
			netCfg.AllowRemote || netCfg.AllowRemoteTerminal || netCfg.AllowUserCLIExtensions ||
			netCfg.Lane != transport.LanePersonal {
			t.Fatalf("unexpected default netCfg: %+v", netCfg)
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
		netCfg, err := resolveDesktopNetworkConfig(cfg, piCfg)
		if err != nil {
			t.Fatalf("resolveDesktopNetworkConfig: %v", err)
		}
		if netCfg.Host != "0.0.0.0" || netCfg.Port != 9090 || !netCfg.AllowRemote || netCfg.AllowRemoteTerminal || !netCfg.AllowUserCLIExtensions || netCfg.Lane != transport.LaneSandbox {
			t.Fatalf("unexpected netCfg: %+v", netCfg)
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
		envNet, err := resolveDesktopNetworkConfig(envCfg, piCfg)
		if err != nil {
			t.Fatalf("resolveDesktopNetworkConfig env: %v", err)
		}
		if envNet.Lane != transport.LaneSandbox {
			t.Fatalf("env Lane = %q, want sandbox", envNet.Lane)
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
		netCfg, err := resolveDesktopNetworkConfig(cfg, piCfg)
		if err != nil {
			t.Fatalf("resolveDesktopNetworkConfig: %v", err)
		}
		if netCfg.Host != "127.0.0.1" || netCfg.Port != 8799 ||
			netCfg.AllowRemote || netCfg.AllowRemoteTerminal ||
			netCfg.Lane != transport.LaneEnterprise {
			t.Fatalf("unexpected overridden netCfg: %+v", netCfg)
		}
	})

	t.Run("conflicts and invalid inputs are rejected", func(t *testing.T) {
		cfg, err := parseDesktopConfig([]string{"--host", "0.0.0.0"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resolveDesktopNetworkConfig(cfg, nil); err == nil {
			t.Fatalf("expected non-loopback host without --allow-remote to be rejected")
		}

		// Explicit --allow-remote=false conflicts with pi.json non-loopback host.
		conflictCfg, err := parseDesktopConfig([]string{"--allow-remote=false"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resolveDesktopNetworkConfig(conflictCfg, &base.PiConfig{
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
		if _, err := resolveDesktopNetworkConfig(emptyCfg, &base.PiConfig{Lane: "bogus"}); err == nil || !strings.Contains(err.Error(), "invalid lane") {
			t.Fatalf("expected invalid pi.json lane error, got %v", err)
		}

		// Invalid PIG_ROAM_LANE fails closed when --lane is unset.
		t.Setenv("PIG_ROAM_LANE", "bogus")
		if _, err := resolveDesktopNetworkConfig(emptyCfg, nil); err == nil || !strings.Contains(err.Error(), "invalid lane") {
			t.Fatalf("expected invalid PIG_ROAM_LANE error, got %v", err)
		}
	})

	t.Run("locked sovereign lane enforces PolicyLocked on loopback and rejects non-loopback bind", func(t *testing.T) {
		t.Setenv("PIG_ROAM_LANE", "")
		cfg, err := parseDesktopConfig(nil)
		if err != nil {
			t.Fatal(err)
		}
		netCfg, err := resolveDesktopNetworkConfig(cfg, &base.PiConfig{
			Lane: "sovereign",
		})
		if err != nil {
			t.Fatalf("resolveDesktopNetworkConfig sovereign loopback: %v", err)
		}
		if netCfg.Host != "127.0.0.1" || netCfg.Lane != transport.LaneSovereign {
			t.Fatalf("unexpected sovereign netCfg: %+v", netCfg)
		}

		srv, err := server.New(server.Config{
			Host:                   netCfg.Host,
			Port:                   netCfg.Port,
			AllowRemote:            netCfg.AllowRemote,
			AllowRemoteTerminal:    netCfg.AllowRemoteTerminal,
			AllowUserCLIExtensions: netCfg.AllowUserCLIExtensions,
			Lane:                   netCfg.Lane,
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
		if _, err := resolveDesktopNetworkConfig(cfg, &base.PiConfig{
			Host:        "0.0.0.0",
			AllowRemote: &allowTrue,
			Lane:        "sovereign",
		}); err == nil || !strings.Contains(err.Error(), `rejected by lane "sovereign"`) {
			t.Fatalf("expected sovereign non-loopback rejection, got %v", err)
		}

		// PIG_ROAM_LANE=sovereign also locks and rejects non-loopback pi.json bind.
		t.Setenv("PIG_ROAM_LANE", "sovereign")
		if _, err := resolveDesktopNetworkConfig(cfg, &base.PiConfig{
			Host:        "0.0.0.0",
			AllowRemote: &allowTrue,
		}); err == nil || !strings.Contains(err.Error(), `rejected by lane "sovereign"`) {
			t.Fatalf("expected PIG_ROAM_LANE=sovereign non-loopback rejection, got %v", err)
		}

		// Locked sovereign lane from pi.json rejects downgrade via PIG_ROAM_LANE or --lane.
		t.Setenv("PIG_ROAM_LANE", "personal")
		if _, err := resolveDesktopNetworkConfig(cfg, &base.PiConfig{Lane: "sovereign"}); err == nil || !strings.Contains(err.Error(), `cannot override locked lane "sovereign" from pi.json`) {
			t.Fatalf("expected locked lane env downgrade rejection, got %v", err)
		}
		t.Setenv("PIG_ROAM_LANE", "")
		downgradeCfg, err := parseDesktopConfig([]string{"--lane", "enterprise"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resolveDesktopNetworkConfig(downgradeCfg, &base.PiConfig{Lane: "sovereign"}); err == nil || !strings.Contains(err.Error(), `cannot override locked lane "sovereign" from pi.json`) {
			t.Fatalf("expected locked lane CLI downgrade rejection, got %v", err)
		}
	})

	t.Run("keeps WebView on 127.0.0.1 while advertising LAN origin", func(t *testing.T) {
		wv, adv := resolveDesktopURLs("http://127.0.0.1:8799", "0.0.0.0", true, func() (net.IP, error) {
			return net.ParseIP("100.88.12.34"), nil
		})
		if wv != "http://127.0.0.1:8799" {
			t.Fatalf("webviewURL = %q, want http://127.0.0.1:8799", wv)
		}
		if adv != "http://100.88.12.34:8799" {
			t.Fatalf("advertisedURL = %q, want http://100.88.12.34:8799", adv)
		}

		// Explicit non-loopback host is advertised directly while WebView stays on 127.0.0.1.
		wv2, adv2 := resolveDesktopURLs("http://192.168.1.50:8799", "192.168.1.50", true, nil)
		if wv2 != "http://127.0.0.1:8799" || adv2 != "http://192.168.1.50:8799" {
			t.Fatalf("explicit host URLs = (%q, %q)", wv2, adv2)
		}

		// Loopback without allowRemote advertises loopback.
		wv3, adv3 := resolveDesktopURLs("http://127.0.0.1:8799", "127.0.0.1", false, nil)
		if wv3 != "http://127.0.0.1:8799" || adv3 != "http://127.0.0.1:8799" {
			t.Fatalf("loopback URLs = (%q, %q)", wv3, adv3)
		}
	})
}
