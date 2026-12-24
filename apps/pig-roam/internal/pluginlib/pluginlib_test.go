// SPDX-License-Identifier: MIT

package pluginlib

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func get(t *testing.T, path string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for name, value := range header {
		r.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	Serve(w, r)
	return w
}

func TestServe(t *testing.T) {
	for name, kind := range map[string]string{"library.js": "text/javascript", "style.css": "text/css", "licenses.txt": "text/plain"} {
		plain := get(t, "/_p4/plugin-library/"+name, nil)
		if plain.Code != http.StatusOK || !strings.HasPrefix(plain.Header().Get("Content-Type"), kind) {
			t.Fatalf("%s: %d %s", name, plain.Code, plain.Header().Get("Content-Type"))
		}
		packed := get(t, "/_p4/plugin-library/"+name, map[string]string{"Accept-Encoding": "gzip"})
		r, err := gzip.NewReader(packed.Body)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if body, err := io.ReadAll(r); err != nil || string(body) != plain.Body.String() {
			t.Errorf("%s: packed and plain differ (%v)", name, err)
		}
		if again := get(t, "/_p4/plugin-library/"+name, map[string]string{"If-None-Match": plain.Header().Get("ETag")}); again.Code != http.StatusNotModified {
			t.Errorf("%s: asked again answers %d", name, again.Code)
		}
	}
	if w := get(t, "/_p4/plugin-library/imports.json", nil); w.Code != http.StatusNotFound {
		t.Errorf("imports.json answers %d", w.Code)
	}
}

// The page's rule (script-src 'self') refuses code made from text, so the library must need none.
func TestLibraryMakesNoCodeFromText(t *testing.T) {
	code := get(t, "/library.js", nil).Body.String()
	for _, bad := range []string{"eval(", "new Function("} {
		if strings.Contains(code, bad) {
			t.Errorf("the library has %q", bad)
		}
	}
}

func TestImportsNameBothPackages(t *testing.T) {
	names := Imports()
	for _, want := range []string{"react", "react-dom/client", "@earendil-works/pi-roam/v1/web", "@earendil-works/p4/v1/web", "@earendil-works/elanor-react"} {
		if !slices.Contains(names, want) {
			t.Errorf("%s is not answered", want)
		}
	}
	if slices.ContainsFunc(names, func(name string) bool { return strings.HasPrefix(name, "@pig-roam/") }) {
		t.Error("the library answers one of the page's own imports")
	}
}
