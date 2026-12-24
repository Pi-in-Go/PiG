// SPDX-License-Identifier: MIT

package server

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestFontsAreServedWithTheirStylesheetAndLicences(t *testing.T) {
	get := func(p string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		(&Server{}).handleFont(rec, httptest.NewRequest(http.MethodGet, p, nil))
		return rec
	}
	css := get("/fonts/niphra.css")
	files := regexp.MustCompile(`url\('([^']+)'\)`).FindAllStringSubmatch(css.Body.String(), -1)
	if css.Code != http.StatusOK || len(files) != 6 {
		t.Fatalf("stylesheet: %d with %d files", css.Code, len(files))
	}
	for _, file := range files {
		if rec := get("/fonts/" + file[1]); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "font/woff2" || !strings.HasPrefix(rec.Body.String(), "wOF2") {
			t.Errorf("%s: %d %s", file[1], rec.Code, rec.Header().Get("Content-Type"))
		}
	}
	for _, name := range []string{"LICENSE-niphra-sans.txt", "LICENSE-niphra-mono.txt", "LICENSE-niphra-serif.txt"} {
		if rec := get("/fonts/" + name); !strings.Contains(rec.Body.String(), "SIL Open Font License") {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	for _, p := range []string{"/fonts/", "/fonts/none.woff2", "/fonts/x/niphra.css", "/fonts/../logo.png"} {
		if rec := get(p); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
}
