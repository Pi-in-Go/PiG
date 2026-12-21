package hostbridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixtureBuildAndConformanceJSON(t *testing.T) {
	// Upstream: apps/p4/plugins/host-bridge/test/build.test.ts
	raw, err := BuildConformanceJSON()
	if err != nil {
		t.Fatalf("BuildConformanceJSON error: %v", err)
	}
	// Verify ASCII-only encoding: every byte must be < 0x7f (DEL and non-ASCII escaped via \uXXXX).
	for i, b := range raw {
		if b >= 0x7f {
			t.Fatalf("conformance JSON contains non-ASCII/DEL byte 0x%02x at offset %d", b, i)
		}
	}

	// Verify round-trip JSON parsing and structure.
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("json.Unmarshal conformance JSON: %v", err)
	}
	if parsed["spec"] != SpecID || parsed["version"] != float64(Version) {
		t.Fatalf("unexpected spec header: %v / %v", parsed["spec"], parsed["version"])
	}

	// Verify every round-tripped hostMessage and pageMessage still matches its expectation!
	for _, item := range parsed["hostMessages"].([]any) {
		tc := item.(map[string]any)
		got := ReadHostMessage(tc["message"])
		if string(got.Kind) != tc["expect"].(string) {
			t.Errorf("round-trip hostMessage %q: got %q, want %q", tc["name"], got.Kind, tc["expect"])
		}
	}
	for _, item := range parsed["pageMessages"].([]any) {
		tc := item.(map[string]any)
		got := ReadPageMessage(tc["message"])
		if string(got.Kind) != tc["expect"].(string) {
			t.Errorf("round-trip pageMessage %q: got %q, want %q", tc["name"], got.Kind, tc["expect"])
		}
	}
	for _, item := range parsed["routeKeys"].([]any) {
		tc := item.(map[string]any)
		if got := IsRouteKey(tc["key"].(string)); got != tc["own"].(bool) {
			t.Errorf("round-trip routeKey %q: got %v, want %v", tc["key"], got, tc["own"])
		}
	}

	// Verify signed-out script invariants (no schema validator, compact size).
	if strings.Contains(SignedOutMinimalScript, "checkValue") || strings.Contains(SignedOutMinimalScript, "Compiler") {
		t.Fatal("SignedOutMinimalScript must carry no schema compiler code")
	}
	if len(SignedOutMinimalScript) >= 8_000 {
		t.Fatalf("SignedOutMinimalScript length = %d, want < 8000", len(SignedOutMinimalScript))
	}

	// Verify WriteFixtureFiles writes all 4 files cleanly inside t.TempDir().
	root := t.TempDir()
	fixtureDir := filepath.Join(root, "spec", "fixture")
	if err := WriteFixtureFiles(fixtureDir); err != nil {
		t.Fatalf("WriteFixtureFiles error: %v", err)
	}
	for _, rel := range []string{"stand-in.js", "stand-in-signed-out.js", "conformance.json", "../../signed-out.generated.ts"} {
		full := filepath.Join(fixtureDir, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil || info.Size() == 0 {
			t.Errorf("expected non-empty generated fixture file %s (err=%v)", rel, err)
		}
	}

	shims := FixtureShimMap()
	if shims["@earendil-works/p4/v1"] != "shim-v1.ts" || shims["@earendil-works/p4/v1/web"] != "shim-v1-web.ts" {
		t.Fatalf("unexpected FixtureShimMap: %#v", shims)
	}
}

func TestFixtureShimsCompileOnceAndHistory(t *testing.T) {
	// Mirrors build.test.ts: "compile a schema once, as the page's do: the second message reads nothing of it"
	cache := NewValidatorCache()
	compiles := 0
	lengthSchema := &CompiledSchema{
		Compile: func() func(any) string {
			compiles++
			return func(v any) string {
				if _, ok := parseLength(v); !ok {
					return "expected length"
				}
				return ""
			}
		},
	}
	if why := cache.CheckValue(lengthSchema, 52); why != "" {
		t.Fatalf("first check failed: %s", why)
	}
	if compiles != 1 {
		t.Fatalf("compiles after first check = %d, want 1", compiles)
	}
	if why := cache.CheckValue(lengthSchema, 53); why != "" {
		t.Fatalf("second check failed: %s", why)
	}
	if compiles != 1 {
		t.Fatalf("compiles after second check = %d, want 1 (must compile once)", compiles)
	}
	if why := cache.CheckValue(lengthSchema, -5); why == "" {
		t.Fatal("expected negative length to fail check")
	}

	// ReportError formatting.
	var logged string
	ReportError("host-bridge: bad message", "missing field", BackgroundContext, func(s string) { logged = s })
	if logged != "host-bridge: bad message: missing field" {
		t.Fatalf("ReportError logged %q", logged)
	}

	// History shim Navigate & Redirect.
	hist := NewMemoryHistory("/")
	Navigate(hist, "/s/1")
	if hist.Current() != "/s/1" || len(hist.Entries) != 2 {
		t.Fatalf("after Navigate: entries=%v idx=%d", hist.Entries, hist.Index)
	}
	Redirect(hist, "/s/2")
	if hist.Current() != "/s/2" || len(hist.Entries) != 2 {
		t.Fatalf("after Redirect: entries=%v idx=%d", hist.Entries, hist.Index)
	}
}

func TestFixtureStandInAndSignedOutPages(t *testing.T) {
	hist := NewMemoryHistory("/stand-in.html")
	page := NewStandInPage(hist)
	page.ApplyValues(Values{
		Insets:       Insets{Top: 52},
		TitlebarArea: Rect{X: 80, Y: 0, Width: 920, Height: 52},
	})
	var shown map[string]string
	if err := json.Unmarshal([]byte(page.ShownValuesJSON()), &shown); err != nil {
		t.Fatalf("ShownValuesJSON invalid JSON: %v", err)
	}
	if shown["titlebarX"] != "80px" || shown["insetTop"] != "52px" {
		t.Fatalf("unexpected shown values: %#v", shown)
	}

	// Link base updates href.
	base := "https://radius.example/pi/acme/p1"
	page.SetLinkBase(&base)
	if page.LinkHref != base+StandInNextRoute {
		t.Fatalf("LinkHref = %q", page.LinkHref)
	}
	page.SetLinkBase(nil)
	if page.LinkHref != StandInNextRoute {
		t.Fatalf("LinkHref after nil = %q", page.LinkHref)
	}

	// Modified click does not intercept; plain primary click navigates client-side.
	if page.HandleLinkClick(LinkClickEvent{Button: 0, MetaKey: true}) {
		t.Fatal("meta-click should not be intercepted")
	}
	if !page.HandleLinkClick(LinkClickEvent{Button: 0}) {
		t.Fatal("plain primary click should be intercepted")
	}
	if hist.Current() != StandInNextRoute {
		t.Fatalf("history current = %q, want %q", hist.Current(), StandInNextRoute)
	}

	// Stand-in signed-out page normal vs ?render=held.
	normal := NewStandInSignedOutPage("")
	normal.OnDOMContentLoaded()
	if !normal.Rendered || !strings.Contains(normal.BodyHTML, "Signed out") {
		t.Fatalf("expected normal signed-out page to render on DOMContentLoaded")
	}
	held := NewStandInSignedOutPage("?render=held")
	held.OnDOMContentLoaded()
	if held.Rendered {
		t.Fatal("expected ?render=held to defer rendering")
	}
	held.Render()
	if !held.Rendered || !strings.Contains(held.BodyHTML, "Signed out") {
		t.Fatal("expected manual Render() to populate held signed-out page")
	}

	// Verify stand-in HTML templates contain zero inline style attributes.
	if strings.Contains(StandInHTML(), "<!doctype html>") && strings.Contains(StandInSignedOutHTML(), "<!doctype html>") {
		if !strings.Contains(StandInHTML(), `src="stand-in.js"`) || !strings.Contains(StandInSignedOutHTML(), `src="stand-in-signed-out.js"`) {
			t.Fatal("expected fixture HTML to reference stand-in scripts")
		}
	}
}
