//go:build !ios && !android

package main

import (
	"net"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

func TestParseDesktopConfig(t *testing.T) {
	t.Setenv("PIG_ROAM_ISOLATED_ROOT", "")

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
			"--lane", "game-ade",
		})
		if err != nil {
			t.Fatalf("parseDesktopConfig: %v", err)
		}
		if cfg.Host != "0.0.0.0" || !cfg.HostSet ||
			cfg.Port != 8799 || !cfg.PortSet ||
			!cfg.AllowRemote || !cfg.AllowRemoteSet ||
			!cfg.AllowRemoteTerminal || !cfg.AllowRemoteTerminalSet ||
			cfg.Lane != "game-ade" || !cfg.LaneSet {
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
	port := 9090
	allowTrue := true
	allowFalse := false

	t.Run("reads defaults from pi.json", func(t *testing.T) {
		cfg, err := parseDesktopConfig(nil)
		if err != nil {
			t.Fatal(err)
		}
		piCfg := &base.PiConfig{
			Host:                "0.0.0.0",
			Port:                &port,
			AllowRemote:         &allowTrue,
			AllowRemoteTerminal: &allowFalse,
			Lane:                "secure-micro",
		}
		netCfg, err := resolveDesktopNetworkConfig(cfg, piCfg)
		if err != nil {
			t.Fatalf("resolveDesktopNetworkConfig: %v", err)
		}
		if netCfg.Host != "0.0.0.0" || netCfg.Port != 9090 || !netCfg.AllowRemote || netCfg.AllowRemoteTerminal || netCfg.Lane != transport.LaneSecureMicro {
			t.Fatalf("unexpected netCfg: %+v", netCfg)
		}
	})

	t.Run("CLI flags override pi.json", func(t *testing.T) {
		cfg, err := parseDesktopConfig([]string{
			"--host", "127.0.0.1",
			"--port", "8799",
			"--allow-remote=false",
			"--lane", "mainstai",
		})
		if err != nil {
			t.Fatal(err)
		}
		piCfg := &base.PiConfig{
			Host:        "0.0.0.0",
			Port:        &port,
			AllowRemote: &allowTrue,
			Lane:        "game-ade",
		}
		netCfg, err := resolveDesktopNetworkConfig(cfg, piCfg)
		if err != nil {
			t.Fatalf("resolveDesktopNetworkConfig: %v", err)
		}
		if netCfg.Host != "127.0.0.1" || netCfg.Port != 8799 || netCfg.AllowRemote || netCfg.Lane != transport.LaneMainstAI {
			t.Fatalf("unexpected overridden netCfg: %+v", netCfg)
		}
	})

	t.Run("refuses non-loopback host without allow-remote", func(t *testing.T) {
		cfg, err := parseDesktopConfig([]string{"--host", "0.0.0.0"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resolveDesktopNetworkConfig(cfg, nil); err == nil {
			t.Fatalf("expected non-loopback host without --allow-remote to be rejected")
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
