package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

//go:embed catalogs/*.json
var embeddedCatalogs embed.FS

// PluginText is a built-in plugin's localized title and description.
type PluginText struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// PluginTextsEntry holds all built-in plugin texts for one locale.
type PluginTextsEntry struct {
	Locale  string                `json:"locale"`
	Plugins map[string]PluginText `json:"plugins"`
}

// LanguageTexts holds one language's full translation bundle: its locale tag,
// English name, one catalog per namespace, and its built-in plugin texts.
// Upstream: apps/p4/plugins/translations/languages.ts:14-21.
type LanguageTexts struct {
	Locale      string
	Name        string
	Catalogs    []surfaces.Translation
	PluginTexts PluginTextsEntry
}

// SupportedLocales lists every non-English locale offered in upstream order:
// German, Japanese, Simplified Chinese, Traditional Chinese, Korean, Spanish, French.
// Upstream: apps/p4/plugins/translations/languages.ts:24-32.
var SupportedLocales = []string{
	"de",
	"ja",
	"zh-Hans",
	"zh-Hant",
	"ko",
	"es",
	"fr",
}

type rawCatalog struct {
	Namespace string                 `json:"namespace"`
	Static    map[string]string      `json:"static"`
	Funcs     map[string]funcMessage `json:"funcs"`
}

type rawLanguageBundle struct {
	Locale   string                `json:"locale"`
	Name     string                `json:"name"`
	Catalogs []rawCatalog          `json:"catalogs"`
	Plugins  map[string]PluginText `json:"plugins"`
}

var (
	allLanguages    []LanguageTexts
	langByLocale    map[string]LanguageTexts
	catalogByKey    map[string]map[string]surfaces.Translation
	canonicalNSList []string
	// filledMessages holds the messages with values as they are written, by locale, namespace and key.
	filledMessages map[string]map[string]map[string]funcMessage
)

func init() {
	allLanguages = make([]LanguageTexts, 0, len(SupportedLocales))
	langByLocale = make(map[string]LanguageTexts, len(SupportedLocales))
	catalogByKey = make(map[string]map[string]surfaces.Translation, len(SupportedLocales))
	filledMessages = make(map[string]map[string]map[string]funcMessage, len(SupportedLocales))

	for i, loc := range SupportedLocales {
		data, err := embeddedCatalogs.ReadFile("catalogs/" + loc + ".json")
		if err != nil {
			panic(fmt.Sprintf("i18n: read catalogs/%s.json: %v", loc, err))
		}
		var raw rawLanguageBundle
		if err := json.Unmarshal(data, &raw); err != nil {
			panic(fmt.Sprintf("i18n: decode catalogs/%s.json: %v", loc, err))
		}

		cats := make([]surfaces.Translation, 0, len(raw.Catalogs))
		nsMap := make(map[string]surfaces.Translation, len(raw.Catalogs)*2)
		filledMessages[loc] = make(map[string]map[string]funcMessage, len(raw.Catalogs))
		for _, rc := range raw.Catalogs {
			filledMessages[loc][rc.Namespace] = rc.Funcs
			msgs := make(surfaces.Catalog, len(rc.Static)+len(rc.Funcs))
			for k, v := range rc.Static {
				msgs[k] = v
			}
			for k, fm := range rc.Funcs {
				fmCopy := fm
				msgs[k] = fmCopy.compile(loc, rc.Namespace, k)
			}
			tr := surfaces.Translation{
				Namespace: rc.Namespace,
				Locale:    loc,
				Messages:  msgs,
			}
			cats = append(cats, tr)
			nsMap[rc.Namespace] = tr
			if p4NS := toP4Namespace(rc.Namespace); p4NS != rc.Namespace {
				nsMap[p4NS] = surfaces.Translation{
					Namespace: p4NS,
					Locale:    loc,
					Messages:  msgs,
				}
			}
			if i == 0 {
				canonicalNSList = append(canonicalNSList, rc.Namespace)
			}
		}

		lt := LanguageTexts{
			Locale:   loc,
			Name:     raw.Name,
			Catalogs: cats,
			PluginTexts: PluginTextsEntry{
				Locale:  loc,
				Plugins: raw.Plugins,
			},
		}
		allLanguages = append(allLanguages, lt)
		langByLocale[loc] = lt
		catalogByKey[loc] = nsMap
	}
}

func toP4Namespace(ns string) string {
	if strings.HasPrefix(ns, "pi.") {
		return "p4." + strings.TrimPrefix(ns, "pi.")
	}
	return ns
}

func canonicalNamespace(ns string) string {
	if strings.HasPrefix(ns, "p4.") {
		return "pi." + strings.TrimPrefix(ns, "p4.")
	}
	return ns
}

// ResolveLocale maps a BCP-47 language tag (or short alias such as "zh", "zh-CN",
// "zh-TW", "de-AT", "ja-JP", "ko-KR", "es-MX", "fr-CA") to one of SupportedLocales.
// Returns ("", false) for English or unsupported tags.
func ResolveLocale(tag string) (string, bool) {
	norm := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(tag, "_", "-")))
	if norm == "" {
		return "", false
	}
	// Exact case-insensitive match first.
	for _, loc := range SupportedLocales {
		if strings.ToLower(loc) == norm {
			return loc, true
		}
	}
	parts := strings.Split(norm, "-")
	switch parts[0] {
	case "de":
		return "de", true
	case "ja":
		return "ja", true
	case "ko":
		return "ko", true
	case "es":
		return "es", true
	case "fr":
		return "fr", true
	case "zh":
		for _, sub := range parts[1:] {
			switch sub {
			case "hant", "tw", "hk", "mo":
				return "zh-Hant", true
			case "hans", "cn", "sg", "my":
				return "zh-Hans", true
			}
		}
		return "zh-Hans", true
	default:
		return "", false
	}
}

// Languages returns all 7 supported non-English language bundles.
func Languages() []LanguageTexts {
	out := make([]LanguageTexts, len(allLanguages))
	copy(out, allLanguages)
	return out
}

// Language returns the LanguageTexts bundle for locale (or resolved BCP-47 tag).
func Language(locale string) (LanguageTexts, bool) {
	if lt, ok := langByLocale[locale]; ok {
		return lt, true
	}
	if resolved, ok := ResolveLocale(locale); ok {
		lt, ok := langByLocale[resolved]
		return lt, ok
	}
	return LanguageTexts{}, false
}

// Namespaces returns all 41 canonical catalog namespaces in upstream order.
func Namespaces() []string {
	out := make([]string, len(canonicalNSList))
	copy(out, canonicalNSList)
	return out
}

// CatalogsFor returns all 41 canonical catalogs for locale (accepting BCP-47 tags).
func CatalogsFor(locale string) ([]surfaces.Translation, bool) {
	lt, ok := Language(locale)
	if !ok {
		return nil, false
	}
	out := make([]surfaces.Translation, len(lt.Catalogs))
	copy(out, lt.Catalogs)
	return out, true
}

// CatalogByNamespace returns the catalog for locale and namespace (accepting either
// canonical pi.* or PiG Roam p4.* namespace names).
func CatalogByNamespace(locale, namespace string) (surfaces.Translation, bool) {
	resolved, ok := ResolveLocale(locale)
	if !ok {
		return surfaces.Translation{}, false
	}
	nsMap, ok := catalogByKey[resolved]
	if !ok {
		return surfaces.Translation{}, false
	}
	c, ok := nsMap[namespace]
	return c, ok
}

// PluginTextsFor returns the localized built-in plugin titles and descriptions
// for locale (accepting BCP-47 tags).
func PluginTextsFor(locale string) (PluginTextsEntry, bool) {
	lt, ok := Language(locale)
	if !ok {
		return PluginTextsEntry{}, false
	}
	return lt.PluginTexts, true
}

// Lookup looks up key in locale's catalog for namespace (supporting pi.* and p4.*).
func Lookup(locale, namespace, key string) (surfaces.MessageValue, bool) {
	resolved, ok := ResolveLocale(locale)
	if !ok {
		return nil, false
	}
	nsMap := catalogByKey[resolved]
	c, ok := nsMap[namespace]
	if !ok {
		c, ok = nsMap[canonicalNamespace(namespace)]
	}
	if !ok {
		return nil, false
	}
	val, exists := c.Messages[key]
	return val, exists
}

// Translate renders key from namespace in locale (or falls back to fallbackCatalog).
func Translate(lang *surfaces.Language, locale, namespace, key string, fallbackCatalog surfaces.Catalog, args ...any) (string, error) {
	if val, ok := Lookup(locale, namespace, key); ok {
		return renderValue(lang, val, args...)
	}
	if fallbackCatalog != nil {
		if val, ok := fallbackCatalog[key]; ok {
			return renderValue(lang, val, args...)
		}
	}
	return "", fmt.Errorf("i18n: missing key %s/%s.%s", locale, namespace, key)
}

func renderValue(lang *surfaces.Language, val surfaces.MessageValue, args ...any) (string, error) {
	switch v := val.(type) {
	case string:
		return v, nil
	case surfaces.MessageFunc:
		return v(lang, args...)
	case func(lang *surfaces.Language, args ...any) (string, error):
		return v(lang, args...)
	default:
		return fmt.Sprint(val), nil
	}
}

// Facet returns a host.Facet contributing all 7 locales' canonical pi.* catalogs
// to Chord's Translations registry.
// Upstream: apps/p4/plugins/translations/web.ts.
func Facet() host.Facet {
	return host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		total := 0
		for _, lt := range allLanguages {
			total += len(lt.Catalogs)
		}
		combined := make([]surfaces.Translation, 0, total)
		for _, lt := range allLanguages {
			combined = append(combined, lt.Catalogs...)
		}
		return self.Contribute(base.EraseRegistry(surfaces.Translations), combined)
	})
}

// P4Facet returns a host.Facet contributing both canonical pi.* and p4.* alias
// catalogs for all 7 locales to Chord's Translations registry.
func P4Facet() host.Facet {
	return host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		total := 0
		for _, lt := range allLanguages {
			total += len(lt.Catalogs) * 2
		}
		combined := make([]surfaces.Translation, 0, total)
		for _, lt := range allLanguages {
			combined = append(combined, lt.Catalogs...)
			for _, c := range lt.Catalogs {
				cp := c
				cp.Namespace = toP4Namespace(c.Namespace)
				combined = append(combined, cp)
			}
		}
		return self.Contribute(base.EraseRegistry(surfaces.Translations), combined)
	})
}
