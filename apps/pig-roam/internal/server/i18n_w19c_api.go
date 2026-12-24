package server

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/i18n"
)

// TranslationLanguageInfo describes one UI language supported by PiG Roam's unified translations plugin (upstream 0db47acda).
type TranslationLanguageInfo struct {
	Locale       string `json:"locale"`
	Name         string `json:"name"`
	NativeName   string `json:"nativeName"`
	Script       string `json:"script,omitempty"`
	CatalogCount int    `json:"catalogCount"`
	EntryCount   int    `json:"entryCount"`
	Available    bool   `json:"available"`
}

var supportedTranslationLanguages = []struct {
	Locale     string
	Name       string
	NativeName string
	Script     string
}{
	{Locale: "en", Name: "English", NativeName: "English", Script: "Latn"},
	{Locale: "de", Name: "German", NativeName: "Deutsch", Script: "Latn"},
	{Locale: "ja", Name: "Japanese", NativeName: "日本語", Script: "Jpan"},
	{Locale: "zh-Hans", Name: "Simplified Chinese", NativeName: "简体中文", Script: "Hans"},
	{Locale: "zh-Hant", Name: "Traditional Chinese", NativeName: "繁體中文", Script: "Hant"},
	{Locale: "ko", Name: "Korean", NativeName: "한국어", Script: "Kore"},
	{Locale: "es", Name: "Spanish", NativeName: "Español", Script: "Latn"},
	{Locale: "fr", Name: "French", NativeName: "Français", Script: "Latn"},
}

// normalizePreferenceLocale validates and canonicalizes /api/preferences locale values
// across all 8 UI choices (system, en, de, ja, zh-Hans, zh-Hant, ko, es, fr).
func normalizePreferenceLocale(raw string) (string, bool) {
	lower := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), "_", "-"))
	switch lower {
	case "system", "en", "de", "ja", "ko", "es", "fr":
		return lower, true
	case "zh", "zh-hans":
		return "zh-Hans", true
	case "zh-hant":
		return "zh-Hant", true
	default:
		return "", false
	}
}

// resolveUILocale matches a BCP-47 tag to one of PiG Roam's supported UI locales,
// preserving script boundaries (upstream 35f43d8d2: zh-Hans vs zh-Hant never cross-match).
func resolveUILocale(raw string) string {
	tag := strings.ReplaceAll(strings.TrimSpace(raw), "_", "-")
	if tag == "" {
		return "en"
	}
	lower := strings.ToLower(tag)
	parts := strings.Split(lower, "-")
	lang := parts[0]

	if lang == "zh" {
		for _, p := range parts[1:] {
			switch p {
			case "hant", "tw", "hk", "mo":
				return "zh-Hant"
			case "hans", "cn", "sg":
				return "zh-Hans"
			}
		}
		return "zh-Hans"
	}

	switch lang {
	case "de", "ja", "ko", "es", "fr", "en":
		return lang
	default:
		return "en"
	}
}

// handleI18nLanguages serves GET /api/i18n/languages (AudienceSignedIn).
func (s *Server) handleI18nLanguages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	langs := make([]TranslationLanguageInfo, 0, len(supportedTranslationLanguages))
	for _, item := range supportedTranslationLanguages {
		info := TranslationLanguageInfo{
			Locale:     item.Locale,
			Name:       item.Name,
			NativeName: item.NativeName,
			Script:     item.Script,
		}
		if item.Locale == "en" {
			info.Available = true
		} else if cats, ok := i18n.CatalogsFor(item.Locale); ok {
			total := 0
			for _, cat := range cats {
				total += len(cat.Messages)
			}
			info.Available = true
			info.CatalogCount = len(cats)
			info.EntryCount = total
		}
		langs = append(langs, info)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":    "pi.translations",
		"default":   "en",
		"languages": langs,
	})
}

// handleI18nLocale serves GET /api/i18n/<locale> for all unified non-English UI locales
// (de, ja, zh-Hans, zh-Hant, ko, es, fr; accepting BCP-47 tags like zh-TW or de-AT).
func (s *Server) handleI18nLocale(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	locRaw := strings.TrimPrefix(r.URL.Path, "/api/i18n/")
	locRaw = strings.Trim(strings.TrimSpace(locRaw), "/")
	if locRaw == "" || strings.Contains(locRaw, "/") {
		writeJSONError(w, http.StatusNotFound, "unknown translation locale")
		return
	}
	resolved, ok := i18n.ResolveLocale(locRaw)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "unknown translation locale")
		return
	}

	q := r.URL.Query()
	ns := strings.TrimSpace(q.Get("namespace"))
	if ns == "" {
		ns = strings.TrimSpace(q.Get("ns"))
	}
	key := strings.TrimSpace(q.Get("key"))

	if key != "" {
		if ns == "" {
			writeJSONError(w, http.StatusBadRequest, "namespace query parameter is required when key is specified")
			return
		}
		var args []any
		if rawArgs := strings.TrimSpace(q.Get("args")); rawArgs != "" {
			if len(rawArgs) > maxI18nArgsJSONBytes {
				writeJSONError(w, http.StatusBadRequest, "args parameter exceeds limit")
				return
			}
			if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
				writeJSONError(w, http.StatusBadRequest, "invalid args JSON array")
				return
			}
		} else {
			for _, a := range q["arg"] {
				args = append(args, a)
			}
		}
		val, err := i18n.Translate(nil, resolved, ns, key, nil, args...)
		if err != nil {
			writeJSONError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"locale":    resolved,
			"namespace": ns,
			"key":       key,
			"value":     val,
		})
		return
	}

	if ns != "" {
		cat, ok := i18n.CatalogByNamespace(resolved, ns)
		if !ok {
			writeJSONError(w, http.StatusNotFound, "unknown translation namespace")
			return
		}
		staticMessages := make(map[string]string)
		var paramKeys []string
		for k, v := range cat.Messages {
			if str, isStr := v.(string); isStr {
				staticMessages[k] = str
			} else {
				paramKeys = append(paramKeys, k)
			}
		}
		sort.Strings(paramKeys)
		writeJSON(w, http.StatusOK, map[string]any{
			"locale":            resolved,
			"namespace":         cat.Namespace,
			"keyCount":          len(cat.Messages),
			"messages":          staticMessages,
			"parameterizedKeys": paramKeys,
		})
		return
	}

	cats, _ := i18n.CatalogsFor(resolved)
	pluginTexts, _ := i18n.PluginTextsFor(resolved)
	summaries := make([]map[string]any, 0, len(cats))
	total := 0
	for _, cat := range cats {
		total += len(cat.Messages)
		summaries = append(summaries, map[string]any{
			"namespace":    cat.Namespace,
			"messageCount": len(cat.Messages),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"locale":       resolved,
		"catalogCount": len(cats),
		"totalEntries": total,
		"catalogs":     summaries,
		"plugins":      pluginTexts.Plugins,
	})
}

// handleI18nResolve serves GET /api/i18n/resolve?locale=<tag> (AudienceSignedIn).
func (s *Server) handleI18nResolve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("locale"))
	resolved := resolveUILocale(raw)
	writeJSON(w, http.StatusOK, map[string]any{
		"requested": raw,
		"resolved":  resolved,
	})
}

// handleI18nPage serves GET /api/i18n/page?locale=<tag> (AudienceSignedIn): what the page shows for its English words.
func (s *Server) handleI18nPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	resolved, ok := i18n.ResolveLocale(r.URL.Query().Get("locale"))
	if !ok {
		writeJSONError(w, http.StatusNotFound, "unknown translation locale")
		return
	}
	words, _ := i18n.PageWords(resolved)
	writeJSON(w, http.StatusOK, map[string]any{"locale": resolved, "words": words})
}
