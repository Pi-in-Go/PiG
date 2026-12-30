// This file ports upstream apps/p4/src/installable.ts: the installable web
// app's public files (manifest, icons, service worker), page head tags, and
// CSP directives.
package roamcore

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// ADay is the Cache-Control header value for stable page files (upstream A_DAY).
const ADay = "public, max-age=86400"

// AssetDisposition controls how a stable page asset is served ("inline" or "attachment").
type AssetDisposition string

const (
	DispositionInline     AssetDisposition = "inline"
	DispositionAttachment AssetDisposition = "attachment"
)

// PageAsset is a stable public file served by the base server (upstream server.ts PageAsset).
type PageAsset struct {
	Mime         string
	Bytes        []byte
	CacheControl string
	Disposition  AssetDisposition
}

// InstallableFileSpec describes one installable app file under src/web/public/.
type InstallableFileSpec struct {
	Path         string
	File         string
	Mime         string
	CacheControl string
	Disposition  AssetDisposition
}

func shownSpec(urlPath, relFile, mime string) InstallableFileSpec {
	return InstallableFileSpec{
		Path:         urlPath,
		File:         relFile,
		Mime:         mime,
		CacheControl: ADay,
		Disposition:  DispositionInline,
	}
}

// InstallableFileSpecs lists the 8 installable app files served by the base
// (upstream apps/p4/src/installable.ts:34-50).
var InstallableFileSpecs = []InstallableFileSpec{
	shownSpec("/manifest.webmanifest", "manifest.webmanifest", "application/manifest+json"),
	shownSpec("/icons/favicon.svg", "icons/favicon.svg", "image/svg+xml"),
	shownSpec("/icons/apple-touch-icon.png", "icons/apple-touch-icon.png", "image/png"),
	shownSpec("/icons/icon-192.png", "icons/icon-192.png", "image/png"),
	shownSpec("/icons/icon-512.png", "icons/icon-512.png", "image/png"),
	// iOS requests these at the root when a page names no touch icon.
	shownSpec("/apple-touch-icon.png", "icons/apple-touch-icon.png", "image/png"),
	shownSpec("/apple-touch-icon-precomposed.png", "icons/apple-touch-icon.png", "image/png"),
	// Service worker: always checked for changes, served as attachment (never sandboxed inline).
	{
		Path:         "/sw.js",
		File:         "sw.js",
		Mime:         "text/javascript; charset=utf-8",
		CacheControl: "no-cache",
		Disposition:  DispositionAttachment,
	},
}

// InstallableFiles reads all installable app files from publicDir and returns
// them keyed by URL path (upstream installableFiles()).
func InstallableFiles(publicDir string) (map[string]PageAsset, error) {
	files := make(map[string]PageAsset, len(InstallableFileSpecs))
	for _, spec := range InstallableFileSpecs {
		full := filepath.Join(publicDir, filepath.FromSlash(spec.File))
		data, err := os.ReadFile(full)
		if err != nil {
			return nil, fmt.Errorf("pig-roam: read installable asset %s: %w", spec.Path, err)
		}
		files[spec.Path] = PageAsset{
			Mime:         spec.Mime,
			Bytes:        data,
			CacheControl: spec.CacheControl,
			Disposition:  spec.Disposition,
		}
	}
	return files, nil
}

// InstallableFilesFromRoot reads all installable app files from <root>/src/web/public.
func InstallableFilesFromRoot(root string) (map[string]PageAsset, error) {
	return InstallableFiles(filepath.Join(root, "src", "web", "public"))
}

// InstallableHead is the page head's tags for the installable app
// (upstream apps/p4/src/installable.ts:64-73).
var InstallableHead = []string{
	`<link rel="manifest" href="/manifest.webmanifest">`,
	`<link rel="icon" href="/icons/favicon.svg" type="image/svg+xml">`,
	`<link rel="apple-touch-icon" href="/icons/apple-touch-icon.png">`,
	`<meta name="theme-color" media="(prefers-color-scheme: light)" content="#f8f8f8">`,
	`<meta name="theme-color" media="(prefers-color-scheme: dark)" content="#161616">`,
	`<meta name="apple-mobile-web-app-title" content="PiG Roam">`,
	`<meta name="mobile-web-app-capable" content="yes">`,
	`<meta name="apple-mobile-web-app-capable" content="yes">`,
}

// InstallableCSP returns a fresh map of the CSP directives the installable app
// needs on the page (upstream apps/p4/src/installable.ts:81-84).
func InstallableCSP() map[string][]string {
	return map[string][]string{
		"manifest-src": {"'self'"},
		"worker-src":   {"'self'"},
	}
}

// CloneInstallableHead returns a copy of InstallableHead.
func CloneInstallableHead() []string {
	return slices.Clone(InstallableHead)
}
