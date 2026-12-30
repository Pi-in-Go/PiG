package roamapi

import (
	"net/url"
	"strings"
)

// Page links and link-base resolution (apps/p4/src/api/v1/web/links.ts).

// LinkBaseRegistry is the checked link base given by the page's framing host
// (no trailing "/"); nil when none is given.
var LinkBaseRegistry = mustRegistry[*string, *string]("pi.link-base", 1)

// LinkHref rewrites an internal path under base (when non-empty), returning base
// itself for "/".
func LinkHref(base, path string) string {
	if base == "" {
		return path
	}
	if path == "/" {
		return base
	}
	return base + path
}

// OwnAddress returns the internal address named by rawURL when the page can show it:
// an http(s) URL on origin (path + query), or one under base at a segment boundary
// (nothing is "/"), dropping fragments and decoding nothing. Returns ("", false)
// for any other URL, unparseable URL, non-http(s) scheme, protocol-relative path
// ("//..."), or route unknown to RouteOf.
func OwnAddress(rawURL, origin, base string) (string, bool) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed == nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	var address string
	var ok bool
	if urlOrigin(parsed) == origin {
		address = rawPathAndQuery(parsed)
		ok = true
	} else if base != "" {
		address, ok = underBase(parsed, base)
	}
	if !ok || strings.HasPrefix(address, "//") {
		return "", false
	}
	if RouteOf(address).Kind == RouteUnknown {
		return "", false
	}
	return address, true
}

func urlOrigin(u *url.URL) string {
	return strings.ToLower(u.Scheme) + "://" + u.Host
}

func rawPathAndQuery(u *url.URL) string {
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		return path + "?" + u.RawQuery
	}
	return path
}

func underBase(u *url.URL, base string) (string, bool) {
	at, err := url.Parse(base)
	if err != nil || at == nil || at.Scheme == "" || at.Host == "" {
		return "", false
	}
	if urlOrigin(u) != urlOrigin(at) {
		return "", false
	}
	basePath := at.EscapedPath()
	if basePath == "/" || basePath == "" {
		basePath = ""
	}
	uPath := u.EscapedPath()
	if uPath == "" {
		uPath = "/"
	}
	if basePath == "" {
		// Bare-origin base: every path on this origin is under it.
		return rawPathAndQuery(u), true
	}
	if uPath != basePath && !strings.HasPrefix(uPath, basePath+"/") {
		return "", false
	}
	suffix := uPath[len(basePath):]
	if suffix == "" {
		suffix = "/"
	}
	if u.RawQuery != "" {
		return suffix + "?" + u.RawQuery, true
	}
	return suffix, true
}

// SameDocument reports whether href is a same-document fragment link relative to current.
func SameDocument(href, current string) bool {
	at := strings.IndexByte(href, '#')
	if at == -1 {
		return false
	}
	curBase, _, _ := strings.Cut(current, "#")
	return href[:at] == curBase
}
