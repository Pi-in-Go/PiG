package de

import (
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Facet returns the host.Facet contributing all 29 canonical German catalogs
// (`pi.*` namespaces) to Chord's `Translations` registry.
// Upstream: apps/p4/plugins/translations-de/web.ts:6-8.
func Facet() host.Facet {
	return host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(base.EraseRegistry(surfaces.Translations), Catalogs)
	})
}

// P4Catalogs returns copies of all 29 German catalogs with `pi.` prefixes
// mapped to `p4.` for Go-side PiG Roam plugins that declare `p4.*` namespaces.
func P4Catalogs() []surfaces.Translation {
	out := make([]surfaces.Translation, len(Catalogs))
	for i, c := range Catalogs {
		cp := c
		cp.Namespace = toP4Namespace(c.Namespace)
		out[i] = cp
	}
	return out
}

// P4Facet returns a host.Facet contributing both canonical `pi.*` and PiG Roam `p4.*`
// German catalogs to `surfaces.Translations`.
func P4Facet() host.Facet {
	return host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		combined := make([]surfaces.Translation, 0, len(Catalogs)*2)
		combined = append(combined, Catalogs...)
		combined = append(combined, P4Catalogs()...)
		return self.Contribute(base.EraseRegistry(surfaces.Translations), combined)
	})
}

var byNamespace = func() map[string]surfaces.Translation {
	m := make(map[string]surfaces.Translation, len(Catalogs)*2)
	for _, c := range Catalogs {
		m[c.Namespace] = c
		m[toP4Namespace(c.Namespace)] = surfaces.Translation{
			Namespace:   toP4Namespace(c.Namespace),
			Locale:      c.Locale,
			Messages:    c.Messages,
			Override:    c.Override,
			Declaration: c.Declaration,
		}
	}
	return m
}()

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

// Namespaces returns the 29 canonical German catalog namespaces in catalog order.
func Namespaces() []string {
	out := make([]string, len(Catalogs))
	for i, c := range Catalogs {
		out[i] = c.Namespace
	}
	return out
}

// CatalogByNamespace looks up the German catalog for namespace (accepting either
// canonical `pi.*` or PiG Roam `p4.*` namespace names).
func CatalogByNamespace(namespace string) (surfaces.Translation, bool) {
	c, ok := byNamespace[namespace]
	return c, ok
}

// Lookup looks up key in the German catalog for namespace (supporting `pi.*`
// and `p4.*` namespaces).
func Lookup(namespace, key string) (surfaces.MessageValue, bool) {
	c, ok := byNamespace[namespace]
	if !ok {
		c, ok = byNamespace[canonicalNamespace(namespace)]
	}
	if !ok {
		return nil, false
	}
	val, exists := c.Messages[key]
	return val, exists
}

// Translate renders key from namespace in German (or falls back to fallbackCatalog
// if provided, then to key name), interpolating any MessageFunc arguments.
func Translate(lang *surfaces.Language, namespace, key string, fallbackCatalog surfaces.Catalog, args ...any) (string, error) {
	if val, ok := Lookup(namespace, key); ok {
		return renderValue(lang, val, args...)
	}
	if fallbackCatalog != nil {
		if val, ok := fallbackCatalog[key]; ok {
			return renderValue(lang, val, args...)
		}
	}
	return "", fmt.Errorf("i18n/de: missing key %s.%s", namespace, key)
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
