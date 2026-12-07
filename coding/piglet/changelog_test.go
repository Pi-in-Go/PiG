package piglet

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPigletReleaseChangelogBakeAndStartupChangelogMode(t *testing.T) {
	dir := t.TempDir()
	changelogBody := "# Changelog\n\n## [0.1.0]\n\n### Added\n- First feature\n\n### Fixed\n- First fix\n"
	if err := os.WriteFile(filepath.Join(dir, "CHANGELOG.md"), []byte(changelogBody), 0o600); err != nil {
		t.Fatal(err)
	}

	raw := `name: omp-changelog-test
release:
  version: 0.1.0
  changelog: ./CHANGELOG.md
settings:
  startupNoticeStyle: framed
  startupChangelogMode: summary
  showHardwareCursor: true
`
	pigletPath := filepath.Join(dir, "piglet.yaml")
	if err := os.WriteFile(pigletPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	p, err := Parse(pigletPath)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if p.Release == nil || p.Release.Changelog != "./CHANGELOG.md" {
		t.Fatalf("Release = %+v", p.Release)
	}
	if p.Settings == nil || p.Settings.StartupChangelogMode != "summary" || p.Settings.ShowHardwareCursor == nil || !*p.Settings.ShowHardwareCursor {
		t.Fatalf("Settings = %+v", p.Settings)
	}

	bakedBytes, err := Bake(p, dir)
	if err != nil {
		t.Fatalf("Bake: %v", err)
	}
	baked, err := ParseBytes(bakedBytes)
	if err != nil {
		t.Fatalf("ParseBytes(baked): %v", err)
	}
	if baked.Release == nil || baked.Release.ChangelogContent != changelogBody || baked.Release.Changelog != "" || baked.Release.Version != "" {
		t.Fatalf("baked.Release = %+v", baked.Release)
	}
	if baked.Settings == nil || baked.Settings.StartupChangelogMode != "summary" || baked.Settings.ShowHardwareCursor == nil || !*baked.Settings.ShowHardwareCursor {
		t.Fatalf("baked.Settings = %+v", baked.Settings)
	}

	// Extends merges startupChangelogMode cleanly.
	childYAML := `name: omp-changelog-child
extends:
  source: local:./piglet.yaml
settings:
  startupNoticeStyle: plain
`
	childPath := filepath.Join(dir, "child.yaml")
	if err := os.WriteFile(childPath, []byte(childYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	eff, err := ResolveEffective(childPath)
	if err != nil {
		t.Fatalf("ResolveEffective: %v", err)
	}
	if eff.Piglet.Settings == nil || eff.Piglet.Settings.StartupChangelogMode != "summary" || eff.Piglet.Settings.StartupNoticeStyle != "plain" || eff.Piglet.Settings.ShowHardwareCursor == nil || !*eff.Piglet.Settings.ShowHardwareCursor {
		t.Fatalf("merged settings = %+v", eff.Piglet.Settings)
	}
}

func TestPigletInvalidStartupChangelogModeRejected(t *testing.T) {
	_, err := ParseBytes([]byte("name: bad\nsettings:\n  startupChangelogMode: bogus\n"))
	if err == nil {
		t.Fatal("expected error for invalid startupChangelogMode")
	}
}
