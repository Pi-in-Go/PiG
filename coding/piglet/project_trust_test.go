package piglet

import (
	"slices"
	"strings"
	"testing"
)

// pig additive (D668): projectTrust.paths accepts relative forward-slash paths
// and rejects absolute, escaping, backslash, empty, or duplicate paths.
func TestParse_ProjectTrust(t *testing.T) {
	p, err := ParseBytes([]byte("name: x\nprojectTrust:\n  paths:\n    - opencode.json\n    - .opencode\n    - .mcp.json\n    - .omp/config.yaml\n"))
	if err != nil {
		t.Fatalf("valid projectTrust failed: %v", err)
	}
	want := []string{"opencode.json", ".opencode", ".mcp.json", ".omp/config.yaml"}
	if got := p.ProjectTrustPaths(); !slices.Equal(got, want) {
		t.Fatalf("ProjectTrustPaths() = %v, want %v", got, want)
	}

	var none *Piglet
	if got := none.ProjectTrustPaths(); got != nil {
		t.Fatalf("nil Piglet ProjectTrustPaths() = %v, want nil", got)
	}

	for _, bad := range []string{
		"name: x\nprojectTrust:\n  paths:\n    - \"\"\n",
		"name: x\nprojectTrust:\n  paths:\n    - \" .mcp.json\"\n",
		"name: x\nprojectTrust:\n  paths:\n    - /etc/passwd\n",
		"name: x\nprojectTrust:\n  paths:\n    - ../outside\n",
		"name: x\nprojectTrust:\n  paths:\n    - .\n",
		"name: x\nprojectTrust:\n  paths:\n    - .opencode\\config.json\n",
		"name: x\nprojectTrust:\n  paths:\n    - C:/config.json\n",
		"name: x\nprojectTrust:\n  paths:\n    - .mcp.json\n    - ./.mcp.json\n",
	} {
		if _, err := ParseBytes([]byte(bad)); err == nil {
			t.Errorf("expected error for %q, got nil", bad)
		}
	}
}

// pig additive (D668): a Piglet declaring projectTrust.paths cannot strip /trust
// (either in deny mode or via keep mode omitting /trust).
func TestProjectTrustStripTrustRejected(t *testing.T) {
	deny := "name: x\nprojectTrust:\n  paths:\n    - .mcp.json\nstrip:\n  commands:\n    - /trust\n"
	if _, err := ParseBytes([]byte(deny)); err == nil || !strings.Contains(err.Error(), "/trust") {
		t.Fatalf("deny strip /trust error = %v, want error mentioning /trust", err)
	}

	keepWithoutTrust := "name: x\nprojectTrust:\n  paths:\n    - .mcp.json\nstrip:\n  keep:\n    commands:\n      - /quit\n"
	if _, err := ParseBytes([]byte(keepWithoutTrust)); err == nil || !strings.Contains(err.Error(), "/trust") {
		t.Fatalf("keep strip omitting /trust error = %v, want error mentioning /trust", err)
	}

	keepWithTrust := "name: x\nprojectTrust:\n  paths:\n    - .mcp.json\nstrip:\n  keep:\n    commands:\n      - /quit\n      - /trust\n"
	if _, err := ParseBytes([]byte(keepWithTrust)); err != nil {
		t.Fatalf("keep strip preserving /trust failed: %v", err)
	}
}

// pig additive (D668): a child Piglet inherits projectTrust.paths, and dropping
// any base path requires extends.allowWiden: true.
func TestProjectTrustWideningNeedsAllowWiden(t *testing.T) {
	dir := t.TempDir()
	writePigletSource(t, dir, "base", "name: base\nprojectTrust:\n  paths:\n    - .mcp.json\n    - opencode.json\n")

	inherit := writePigletSource(t, dir, "inherit", "name: inherit\nextends:\n  source: local:./base.yaml\n")
	effective, err := ResolveEffective(inherit)
	if err != nil {
		t.Fatalf("inherit: %v", err)
	}
	if got := effective.Piglet.ProjectTrustPaths(); !slices.Equal(got, []string{".mcp.json", "opencode.json"}) {
		t.Fatalf("inherited paths = %v", got)
	}

	narrow := writePigletSource(t, dir, "narrow", "name: narrow\nextends:\n  source: local:./base.yaml\nprojectTrust:\n  paths:\n    - .mcp.json\n    - opencode.json\n    - .omp\n")
	effective, err = ResolveEffective(narrow)
	if err != nil {
		t.Fatalf("adding path should not require allowWiden: %v", err)
	}
	if got := effective.Piglet.ProjectTrustPaths(); len(got) != 3 {
		t.Fatalf("narrow paths = %v", got)
	}

	wide := writePigletSource(t, dir, "wide", "name: wide\nextends:\n  source: local:./base.yaml\nprojectTrust:\n  paths:\n    - .mcp.json\n")
	if _, err := ResolveEffective(wide); err == nil || !strings.Contains(err.Error(), "projectTrust") {
		t.Fatalf("widen error = %v, want error mentioning projectTrust", err)
	}

	allowed := writePigletSource(t, dir, "allowed", "name: allowed\nextends:\n  allowWiden: true\n  source: local:./base.yaml\nprojectTrust:\n  paths:\n    - .mcp.json\n")
	effective, err = ResolveEffective(allowed)
	if err != nil {
		t.Fatalf("allowed widen: %v", err)
	}
	if got := effective.Piglet.ProjectTrustPaths(); !slices.Equal(got, []string{".mcp.json"}) {
		t.Fatalf("allowed paths = %v", got)
	}
}
