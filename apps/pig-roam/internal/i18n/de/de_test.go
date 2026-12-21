package de

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Expected key counts from upstream apps/p4/plugins/translations-de/catalogs/*.ts (29 catalogs, 1,565 keys total).
var expectedCatalogKeyCounts = map[string]int{
	"pi.auth":         53,
	"pi.backup":       51,
	"pi.chrome":       80,
	"pi.coding":       90,
	"pi.control":      9,
	"pi.environments": 10,
	"pi.files":        58,
	"pi.harness":      16,
	"pi.home":         5,
	"pi.layout":       11,
	"pi.login-import": 16,
	"pi.mcp":          70,
	"pi.mentions":     10,
	"pi.notes":        21,
	"pi.ports":        44,
	"pi.preferences":  1,
	"pi.prompt":       58,
	"pi.providers":    46,
	"pi.radius":       118,
	"pi.secrets":      5,
	"pi.sessions":     65,
	"pi.sign-in":      17,
	"pi.ssh":          87,
	"pi.subagents":    35,
	"pi.terminals":    71,
	"pi.things":       52,
	"pi.things.page":  271,
	"pi.tools":        45,
	"pi.transcript":   150,
}

func TestCatalogCountsAndCompleteness(t *testing.T) {
	if len(Catalogs) != len(expectedCatalogKeyCounts) {
		t.Fatalf("len(Catalogs) = %d, want %d", len(Catalogs), len(expectedCatalogKeyCounts))
	}

	seen := make(map[string]bool, len(Catalogs))
	total := 0
	for _, cat := range Catalogs {
		if cat.Locale != "de" {
			t.Fatalf("%s locale = %q, want de", cat.Namespace, cat.Locale)
		}
		if seen[cat.Namespace] {
			t.Fatalf("duplicate namespace %s", cat.Namespace)
		}
		seen[cat.Namespace] = true

		wantCount, ok := expectedCatalogKeyCounts[cat.Namespace]
		if !ok {
			t.Fatalf("unexpected namespace %s", cat.Namespace)
		}
		if len(cat.Messages) != wantCount {
			t.Fatalf("%s has %d keys, want %d", cat.Namespace, len(cat.Messages), wantCount)
		}
		for k, v := range cat.Messages {
			total++
			switch typed := v.(type) {
			case string:
				if typed == "" {
					t.Fatalf("%s.%s is empty string", cat.Namespace, k)
				}
			case surfaces.MessageFunc:
				if typed == nil {
					t.Fatalf("%s.%s is nil MessageFunc", cat.Namespace, k)
				}
			default:
				t.Fatalf("%s.%s has unexpected type %T", cat.Namespace, k, v)
			}
		}
	}
	if total != 1565 {
		t.Fatalf("total keys = %d, want 1565", total)
	}
}

func TestChordTranslationsIntegration(t *testing.T) {
	ctx := context.Background()
	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: data.Principal(delta.JsonObjectOf("kind", "server")),
		OnError:   func(e host.HostError) { t.Errorf("host error: %+v", e) },
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() { _ = h.Close(ctx) }()

	chromeEn, err := surfaces.DefineMessages("pi.chrome", surfaces.LocaleCatalog{
		Locale: "en",
		Catalog: surfaces.Catalog{
			"language": "Language",
		},
	})
	if err != nil {
		t.Fatalf("DefineMessages chrome: %v", err)
	}
	thingsPageEn, err := surfaces.DefineMessages("pi.things.page", surfaces.LocaleCatalog{
		Locale: "en",
		Catalog: surfaces.Catalog{
			"days": surfaces.MessageFunc(func(_ *surfaces.Language, args ...any) (string, error) {
				n := argInt(args, 0)
				if n == 1 {
					return "1 day", nil
				}
				return "", nil
			}),
		},
	})
	if err != nil {
		t.Fatalf("DefineMessages things.page: %v", err)
	}
	notesEn, err := surfaces.DefineMessages("pi.notes", surfaces.LocaleCatalog{
		Locale: "en",
		Catalog: surfaces.Catalog{
			"written": surfaces.MessageFunc(func(_ *surfaces.Language, _ ...any) (string, error) {
				return "", nil
			}),
		},
	})
	if err != nil {
		t.Fatalf("DefineMessages notes: %v", err)
	}

	englishFacet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		var trs []surfaces.Translation
		trs = append(trs, chromeEn.Translations...)
		trs = append(trs, thingsPageEn.Translations...)
		trs = append(trs, notesEn.Translations...)
		return self.Contribute(base.EraseRegistry(surfaces.Translations), trs)
	})

	report, err := h.Load([]host.HostFacet{
		{Name: "chord.translations", Facet: surfaces.TranslationsFacet()},
		{Name: "translations-de", Facet: Facet()},
		{Name: "english", Facet: englishFacet},
	}, ctx)
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}

	regSrc, err := h.Registry(ctx, base.EraseRegistry(surfaces.Translations), host.GetOptions{})
	if err != nil {
		t.Fatalf("Registry: %v", err)
	}
	index, ok := regSrc.Value().(*surfaces.TranslationIndex)
	if !ok || index == nil {
		t.Fatalf("TranslationIndex = %T", regSrc.Value())
	}
	if !slices.Equal(index.Locales, []string{"de", "en"}) {
		t.Fatalf("locales = %+v, want [de en]", index.Locales)
	}

	lang, err := surfaces.CreateLanguage("de", index, func(r surfaces.MessagesReport) {
		t.Errorf("unexpected messages report: %+v", r)
	})
	if err != nil {
		t.Fatalf("CreateLanguage: %v", err)
	}

	if got, err := chromeEn.In(lang).T("language"); err != nil || got != "Sprache" {
		t.Fatalf("chrome.language = %q, err=%v", got, err)
	}
	if got, err := thingsPageEn.In(lang).T("days", 1); err != nil || got != "1 Tag" {
		t.Fatalf("thingsPage.days(1) = %q, err=%v", got, err)
	}
	if got, err := thingsPageEn.In(lang).T("days", 3); err != nil || got != "3 Tage" {
		t.Fatalf("thingsPage.days(3) = %q, err=%v", got, err)
	}
	at := time.Date(2026, 11, 3, 14, 5, 0, 0, time.Local).UnixMilli()
	if got, err := notesEn.In(lang).T("written", "Ada", at); err != nil || got != "Ada · 03.11.2026, 14:05" {
		t.Fatalf("notes.written = %q, err=%v", got, err)
	}
}

func TestSamplesAndInterpolationsAcrossAll29Domains(t *testing.T) {
	at := float64(time.Date(2026, 11, 3, 14, 5, 0, 0, time.Local).UnixMilli())

	cases := []struct {
		ns   string
		key  string
		args []any
		want string
	}{
		{"pi.auth", "openProvider", []any{"OpenAI"}, "OpenAI zur Anmeldung öffnen"},
		{"pi.backup", "since", []any{at}, "Seit 03.11.2026, 14:05"},
		{"pi.chrome", "pluginsChanged", []any{2}, "2 Plugins geändert"},
		{"pi.coding", "hereNamed", []any{"Ada", 1}, "Ada ist hier"},
		{"pi.control", "cardApplies", []any{3}, "Plugin-Änderungen 3-mal angewendet"},
		{"pi.environments", "thisDevice", nil, "Dieses Gerät"},
		{"pi.files", "sentOf", []any{"1 MB", "4 MB"}, "1 MB von 4 MB"},
		{"pi.harness", "cardShowedThings", []any{1}, "Ein Ding angezeigt"},
		{"pi.home", "aboutRadius", nil, "Über Radius"},
		{"pi.layout", "hiddenTabs", []any{2}, "2 weitere Tabs"},
		{"pi.login-import", "imported", []any{1}, "1 Anmeldung importiert."},
		{"pi.mcp", "connectedTools", []any{4}, "Verbunden · 4 Werkzeuge"},
		{"pi.mentions", "mentionedPerson", []any{"Leo"}, "Leo · Person"},
		{"pi.notes", "written", []any{"Ada", at}, "Ada · 03.11.2026, 14:05"},
		{"pi.ports", "cardRuns", []any{1}, "Einen Port weitergeleitet"},
		{"pi.preferences", "saveFailed", nil, "Deine Einstellung konnte nicht gespeichert werden. Versuche es erneut."},
		{"pi.prompt", "nameTaken", []any{"foo"}, "Der Name ist schon vergeben an foo."},
		{"pi.providers", "pickedModel", []any{"Claude", "Anthropic"}, "Modell: Claude (Anthropic)"},
		{"pi.radius", "userIn", []any{"Ada", "Acme"}, "Ada in Acme"},
		{"pi.secrets", "itemMissing", nil, "Der gespeicherte Wert ist nicht mehr verfügbar."},
		{"pi.sessions", "tooManyMentions", []any{5}, "Eine Nachricht kann höchstens 5 Personen und Dinge erwähnen."},
		{"pi.sign-in", "stillSignedIn", []any{"Pat"}, "Du bist bereits als Pat angemeldet."},
		{"pi.ssh", "nameFrom", []any{"pi", "host"}, "pi@host"},
		{"pi.subagents", "calls", []any{2}, "2 Subagenten-Aufrufe"},
		{"pi.terminals", "numbered", []any{"bash", 2}, "bash · 2"},
		{"pi.things", "renameFailed", []any{"gesperrt"}, "Das hat nicht funktioniert: gesperrt"},
		{"pi.things.page", "rolesCount", []any{"Admin", 3}, "Admin · +2"},
		{"pi.tools", "readLines", []any{10, 20}, "Zeilen 10–20"},
		{"pi.transcript", "stepTime", []any{1500}, "1,5 s"},
		// p4.* alias lookup
		{"p4.preferences", "saveFailed", nil, "Deine Einstellung konnte nicht gespeichert werden. Versuche es erneut."},
		{"p4.login-import", "imported", []any{2}, "2 Anmeldungen importiert."},
	}

	for _, tc := range cases {
		got, err := Translate(nil, tc.ns, tc.key, nil, tc.args...)
		if err != nil {
			t.Fatalf("Translate(%s, %s): %v", tc.ns, tc.key, err)
		}
		if got != tc.want {
			t.Fatalf("Translate(%s, %s) = %q, want %q", tc.ns, tc.key, got, tc.want)
		}
	}

	// Custom transcript functions
	if got, err := Translate(nil, "pi.transcript", "elapsed", nil, 125); err != nil || got != "2 min 05 s" {
		t.Fatalf("elapsed = %q, err=%v", got, err)
	}
	if got, err := Translate(nil, "pi.transcript", "joined", nil, []string{"Eine Datei", "Ein Terminal"}); err != nil || got != "Eine Datei, ein Terminal" {
		t.Fatalf("joined = %q, err=%v", got, err)
	}
	if got, err := Translate(nil, "pi.transcript", "didntUpload", nil, []map[string]any{{"name": "a.txt", "why": "zu groß"}}); err != nil || got != "a.txt wurde nicht hochgeladen: zu groß." {
		t.Fatalf("didntUpload = %q, err=%v", got, err)
	}
	if got, err := Translate(nil, "pi.transcript", "leftOut", nil, []string{"a.bin", "b.bin"}, "10 MB"); err != nil || got != "2 Dateien wurden nicht angehängt: a.bin ist größer als 10 MB, und b.bin ist größer als 10 MB." {
		t.Fatalf("leftOut = %q, err=%v", got, err)
	}
	if got, err := Translate(nil, "pi.transcript", "contextSize", nil, nil); err != nil || got != "/–" {
		t.Fatalf("contextSize(nil) = %q, err=%v", got, err)
	}
	if got, err := Translate(nil, "pi.transcript", "contextSize", nil, 12000); err != nil || got != "/12 Tsd." {
		t.Fatalf("contextSize(12000) = %q, err=%v", got, err)
	}
	if got, err := Translate(nil, "pi.transcript", "cacheFigure", nil, 0.5); err != nil || got != "CH 50 %" {
		t.Fatalf("cacheFigure(0.5) = %q, err=%v", got, err)
	}
	if got, err := Translate(nil, "pi.transcript", "costFigure", nil, 0.42); err != nil || got != "<1 $" {
		t.Fatalf("costFigure(0.42) = %q, err=%v", got, err)
	}
	if got, err := Translate(nil, "pi.transcript", "money", nil, 12.4); err != nil || got != "12,40 $" {
		t.Fatalf("money(12.4) = %q, err=%v", got, err)
	}

	// Fallback catalog works when key is not in German catalog.
	fb := surfaces.Catalog{"extra": "Fallback text"}
	if got, err := Translate(nil, "pi.chrome", "extra", fb); err != nil || got != "Fallback text" {
		t.Fatalf("fallback = %q, err=%v", got, err)
	}
	if _, err := Translate(nil, "pi.chrome", "nonexistent", nil); err == nil {
		t.Fatalf("expected error for missing key")
	}

	// P4Catalogs & Namespaces sanity.
	if len(Namespaces()) != 29 || len(P4Catalogs()) != 29 {
		t.Fatalf("Namespaces=%d P4Catalogs=%d", len(Namespaces()), len(P4Catalogs()))
	}
	if _, ok := CatalogByNamespace("p4.notes"); !ok {
		t.Fatalf("CatalogByNamespace(p4.notes) failed")
	}
}

func TestPiGRoamRebrandNoStrayPi(t *testing.T) {
	forbidden := []*regexp.Regexp{
		regexp.MustCompile(`\bDieses Pi\b`),
		regexp.MustCompile(`\bdieses Pi\b`),
		regexp.MustCompile(`\bdiesem Pi\b`),
		regexp.MustCompile(`\bDein Pi\b`),
		regexp.MustCompile(`\bdein Pi\b`),
		regexp.MustCompile(`\bEin Pi\b`),
		regexp.MustCompile(`\beines Pi\b`),
		regexp.MustCompile(`\bvon Pi\b`),
		regexp.MustCompile(`\bin Pi\b`),
		regexp.MustCompile(`\bzu Pi\b`),
		regexp.MustCompile(`\bmit Pi\b`),
		regexp.MustCompile(`\bfür Pi\b`),
		regexp.MustCompile(`\bPi startet\b`),
		regexp.MustCompile(`\bPi hat\b`),
		regexp.MustCompile(`\bPi kann\b`),
		regexp.MustCompile(`\bPi konnte\b`),
		regexp.MustCompile(`\bPi meldet\b`),
		regexp.MustCompile(`\bPi vertraut\b`),
		regexp.MustCompile(`\bPi versucht\b`),
		regexp.MustCompile(`\bPi darf\b`),
		regexp.MustCompile(`\bPis\b`),
	}

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", f, err)
		}
		content := string(data)
		for _, re := range forbidden {
			if re.MatchString(content) {
				t.Errorf("%s still contains stray %s", f, re.String())
			}
		}
	}

	why, err := Translate(nil, "pi.login-import", "why", nil)
	if err != nil || !strings.Contains(why, "dein bestehendes Pi oder PiG") {
		t.Fatalf("pi.login-import.why = %q, err=%v", why, err)
	}
	fromPi, err := Translate(nil, "pi.login-import", "fromPi", nil)
	if err != nil || fromPi != "Pi-/PiG-auth.json" {
		t.Fatalf("pi.login-import.fromPi = %q, err=%v", fromPi, err)
	}

	// Spot-check rebranded strings across static and formatted entries.
	checks := []struct {
		ns, key string
		args    []any
		want    string
	}{
		{"pi.backup", "enabled", nil, "Dieses PiG Roam sichern"},
		{"pi.backup", "insidePiData", nil, "Eine Sicherung darf nicht in PiG Roams eigenem Datenordner liegen."},
		{"pi.home", "aboutRadiusText", nil, "Radius verbindet dieses PiG Roam mit dem Internet: Du erreichst es von überall, meldest dich mit deinem Konto an und teilst Arbeitsbereiche mit anderen."},
		{"pi.mcp", "stdioLine", nil, "PiG Roam startet das Programm auf „Dieses Gerät“, unter dem Konto, unter dem PiG Roam läuft, und spricht über seine Ein- und Ausgabe mit ihm."},
		{"pi.notes", "byPi", nil, "PiG Roam"},
		{"pi.sign-in", "continueToPi", nil, "Weiter zu PiG Roam"},
		{"pi.ssh", "signInManaged", nil, "PiG Roams Schlüssel"},
		{"pi.things.page", "thisPi", nil, "Dieses PiG Roam"},
		{"pi.transcript", "unavailable", nil, "PiG Roam kann dies nicht lesen"},
		{"pi.radius", "ownPort", []any{8080}, "Port 8080 gehört diesem PiG Roam selbst: Er wird nie weitergeleitet."},
		{"pi.providers", "fromVariableNotFollowed", []any{"OPENAI_API_KEY"}, "Aus Umgebungsvariable OPENAI_API_KEY · Änderungen werden erst nach einem Neustart von PiG Roam übernommen"},
	}
	for _, tc := range checks {
		got, err := Translate(nil, tc.ns, tc.key, nil, tc.args...)
		if err != nil || got != tc.want {
			t.Errorf("Translate(%s, %s) = %q (err=%v), want %q", tc.ns, tc.key, got, err, tc.want)
		}
	}
}
