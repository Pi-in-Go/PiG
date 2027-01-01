package docsdrift

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/pioracle"
)

// upstreamDocsDir is the pinned upstream Pi documentation in the local mirror.
const upstreamDocsDir = "../../.upstream/current/packages/coding-agent/docs"

// upstreamPageName maps a site page whose file name differs from its Pi page.
var upstreamPageName = map[string]string{"how-pig-works.md": "how-pi-works.md"}

var markdownHeading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)

// normalizeHeading folds the PiG/Pi name difference and formatting so only the wording is compared.
func normalizeHeading(h string) string {
	h = strings.NewReplacer("`", "", "*", "", "PiG", "Pi", "Pig", "Pi", "pig", "pi").Replace(h)
	return strings.ToLower(strings.Join(strings.Fields(h), " "))
}

func pageHeadings(body string) []string {
	var out []string
	fence := ""
	for line := range strings.SplitSeq(body, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			marker := trim[:3]
			switch fence {
			case "":
				fence = marker
			case marker:
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		if m := markdownHeading.FindStringSubmatch(line); m != nil && len(m[1]) == 2 {
			out = append(out, m[2])
		}
	}
	return out
}

// Compare the site and its shipped counterparts independently. Some offline topics combine more than one site page.
func TestAdaptedPiPagesKeepUpstreamHeadings(t *testing.T) {
	if _, err := os.Stat(upstreamDocsDir); err != nil {
		pioracle.Missing(t, "the Pi source mirror ("+upstreamDocsDir+")", err)
	}
	manifest := readSiteDocsManifest(t)
	pages := readSiteDocPages(t)
	bundle := readBundleManifest(t)
	topics := bundle.SlugMap
	for _, page := range bundle.Pages {
		topics[page.Site] = page.Bundle
	}
	for _, name := range bundle.DeferredPairs {
		topics[name] = name
	}
	check := func(path, body string, want []string) {
		t.Helper()
		have := map[string]bool{}
		for _, h := range pageHeadings(body) {
			have[normalizeHeading(h)] = true
		}
		for _, h := range want {
			if !have[normalizeHeading(h)] {
				t.Errorf("%s lacks the upstream Pi section %q", path, h)
			}
		}
	}
	for name, class := range manifest.Provenance {
		if class != "adapted-pi" {
			continue
		}
		upName := name
		if mapped, ok := upstreamPageName[name]; ok {
			upName = mapped
		}
		upstream, err := os.ReadFile(filepath.Join(upstreamDocsDir, upName))
		if err != nil {
			t.Errorf("%s is adapted-pi but the pinned Pi has no docs/%s (%v); reclassify it as pig-authored or map its upstream name", name, upName, err)
			continue
		}
		want := pageHeadings(string(upstream))
		check(filepath.Join(siteDocsDir, name), pages[name], want)
		topic, shipped := topics[name]
		if !shipped {
			continue
		}
		path := filepath.Join(repoRoot, bundleDirRel, topic)
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		check(path, string(body), want)
	}
}
