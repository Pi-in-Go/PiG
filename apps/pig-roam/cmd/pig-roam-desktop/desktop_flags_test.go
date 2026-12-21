//go:build !ios && !android

package main

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseDesktopConfig(t *testing.T) {
	t.Setenv("PIG_ROAM_ISOLATED_ROOT", "")
	t.Setenv("PIGGY_ISOLATED_ROOT", "")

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

	t.Run("legacy PIGGY_ISOLATED_ROOT fallback", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("PIG_ROAM_ISOLATED_ROOT", "")
		t.Setenv("PIGGY_ISOLATED_ROOT", tmp)
		cfg, err := parseDesktopConfig(nil)
		if err != nil {
			t.Fatalf("parseDesktopConfig: %v", err)
		}
		if cfg.IsolatedRoot != filepath.Clean(tmp) {
			t.Fatalf("got IsolatedRoot %q, want %q", cfg.IsolatedRoot, filepath.Clean(tmp))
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
}
