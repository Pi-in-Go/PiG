package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestI18nLanguagesAndScriptAwareResolve(t *testing.T) {
	srv, err := New(Config{Host: "127.0.0.1", CWD: t.TempDir()})
	if err != nil {
		t.Fatalf("New server: %v", err)
	}
	h := srv.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/i18n/languages", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/i18n/languages = %d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Plugin    string                    `json:"plugin"`
		Default   string                    `json:"default"`
		Languages []TranslationLanguageInfo `json:"languages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal languages: %v", err)
	}
	if payload.Plugin != "pi.translations" || payload.Default != "en" || len(payload.Languages) != 8 {
		t.Fatalf("unexpected languages payload: %+v", payload)
	}
	seen := map[string]bool{}
	for _, l := range payload.Languages {
		seen[l.Locale] = true
		if l.Locale != "en" && (!l.Available || l.CatalogCount == 0 || l.EntryCount == 0) {
			t.Fatalf("expected non-en catalog %q available, got %+v", l.Locale, l)
		}
	}
	for _, want := range []string{"en", "de", "ja", "zh-Hans", "zh-Hant", "ko", "es", "fr"} {
		if !seen[want] {
			t.Fatalf("missing locale %q in /api/i18n/languages", want)
		}
	}

	cases := []struct {
		req  string
		want string
	}{
		{"", "en"},
		{"de-AT", "de"},
		{"ja-JP", "ja"},
		{"ko_KR", "ko"},
		{"es-MX", "es"},
		{"fr-CA", "fr"},
		{"zh-CN", "zh-Hans"},
		{"zh-SG", "zh-Hans"},
		{"zh-TW", "zh-Hant"},
		{"zh-HK", "zh-Hant"},
		{"zh-Hant-US", "zh-Hant"},
		{"pt-BR", "en"},
	}
	for _, tc := range cases {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/i18n/resolve?locale="+tc.req, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET resolve %q = %d", tc.req, rec.Code)
		}
		var out struct {
			Resolved string `json:"resolved"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal resolve %q: %v", tc.req, err)
		}
		if out.Resolved != tc.want {
			t.Fatalf("resolve(%q) = %q, want %q", tc.req, out.Resolved, tc.want)
		}
	}

	for _, tc := range []struct {
		path       string
		wantLocale string
	}{
		{"/api/i18n/ja", "ja"},
		{"/api/i18n/zh-TW", "zh-Hant"},
		{"/api/i18n/zh-CN", "zh-Hans"},
		{"/api/i18n/ko", "ko"},
		{"/api/i18n/es", "es"},
		{"/api/i18n/fr", "fr"},
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d body=%s", tc.path, rec.Code, rec.Body.String())
		}
		var catResp struct {
			Locale       string `json:"locale"`
			CatalogCount int    `json:"catalogCount"`
			TotalEntries int    `json:"totalEntries"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &catResp); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.path, err)
		}
		if catResp.Locale != tc.wantLocale || catResp.CatalogCount == 0 || catResp.TotalEntries == 0 {
			t.Fatalf("unexpected %s payload: %+v", tc.path, catResp)
		}
	}

	// Namespace endpoint matches /api/i18n/de contract (`messages` + `parameterizedKeys` + `keyCount`).
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/i18n/ja?namespace=pi.chrome", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/i18n/ja?namespace=pi.chrome = %d body=%s", rec.Code, rec.Body.String())
	}
	var nsResp struct {
		Locale            string            `json:"locale"`
		Messages          map[string]string `json:"messages"`
		ParameterizedKeys []string          `json:"parameterizedKeys"`
		KeyCount          int               `json:"keyCount"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &nsResp); err != nil {
		t.Fatalf("unmarshal namespace resp: %v", err)
	}
	if nsResp.Locale != "ja" || len(nsResp.Messages) == 0 || nsResp.KeyCount == 0 {
		t.Fatalf("unexpected namespace contract: %+v", nsResp)
	}

	// normalizePreferenceLocale accepts all 9 UI choices and rejects invalid values.
	for _, tc := range []struct {
		put  string
		want string
		ok   bool
	}{
		{"system", "system", true},
		{"en", "en", true},
		{"de", "de", true},
		{"ja", "ja", true},
		{"zh", "zh-Hans", true},
		{"zh-Hans", "zh-Hans", true},
		{"zh-Hant", "zh-Hant", true},
		{"ko", "ko", true},
		{"es", "es", true},
		{"fr", "fr", true},
		{"pt-BR", "", false},
	} {
		got, ok := normalizePreferenceLocale(tc.put)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("normalizePreferenceLocale(%q) = (%q, %v), want (%q, %v)", tc.put, got, ok, tc.want, tc.ok)
		}
	}
}

// A person can pick every language the page has words in.
func TestPreferencesOfferEachLanguageThePageHas(t *testing.T) {
	srv, err := New(Config{Host: "127.0.0.1", CWD: t.TempDir()})
	if err != nil {
		t.Fatalf("New server: %v", err)
	}
	h := srv.Handler()
	get := func(path string, into any) int {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, path, nil))
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		}
		return rec.Code
	}
	var offered struct {
		Views []struct {
			Name    string   `json:"name"`
			Options []string `json:"options"`
		} `json:"views"`
	}
	if code := get("/api/preferences/views", &offered); code != http.StatusOK {
		t.Fatalf("GET /api/preferences/views = %d", code)
	}
	var languages []string
	for _, view := range offered.Views {
		if view.Name == "locale" {
			languages = view.Options
		}
	}
	for _, want := range supportedTranslationLanguages {
		if !slices.Contains(languages, want.Locale) {
			t.Errorf("%s is not offered: %v", want.Locale, languages)
		}
		if want.Locale == "en" {
			continue
		}
		var page struct {
			Locale string            `json:"locale"`
			Words  map[string]string `json:"words"`
		}
		if code := get("/api/i18n/page?locale="+want.Locale, &page); code != http.StatusOK || page.Locale != want.Locale || page.Words["Cancel"] == "" {
			t.Errorf("the page's words in %s: %d, %q, %d words", want.Locale, code, page.Locale, len(page.Words))
		}
	}
	if code := get("/api/i18n/page?locale=tlh", nil); code != http.StatusNotFound {
		t.Errorf("a language without catalogs = %d", code)
	}
}
