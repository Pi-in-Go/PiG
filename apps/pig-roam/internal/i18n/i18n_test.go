package i18n

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

func TestAllSevenLocalesCompletenessAndParity(t *testing.T) {
	langs := Languages()
	if len(langs) != 7 {
		t.Fatalf("len(Languages()) = %d, want 7", len(langs))
	}
	wantLocales := []string{"de", "ja", "zh-Hans", "zh-Hant", "ko", "es", "fr"}
	var gotLocales []string
	for _, l := range langs {
		gotLocales = append(gotLocales, l.Locale)
	}
	if !slices.Equal(gotLocales, wantLocales) {
		t.Fatalf("locales = %v, want %v", gotLocales, wantLocales)
	}

	ref := langs[0]
	if len(ref.Catalogs) != 41 {
		t.Fatalf("de catalog count = %d, want 41", len(ref.Catalogs))
	}
	if len(Namespaces()) != 41 {
		t.Fatalf("len(Namespaces()) = %d, want 41", len(Namespaces()))
	}
	if len(ref.PluginTexts.Plugins) != 44 {
		t.Fatalf("de plugin texts count = %d, want 44", len(ref.PluginTexts.Plugins))
	}

	refKeysByNS := make(map[string]map[string]string, len(ref.Catalogs))
	totalRefKeys := 0
	for _, c := range ref.Catalogs {
		km := make(map[string]string, len(c.Messages))
		for k, v := range c.Messages {
			totalRefKeys++
			switch v.(type) {
			case string:
				km[k] = "string"
			case surfaces.MessageFunc:
				km[k] = "func"
			default:
				t.Fatalf("de %s.%s unexpected type %T", c.Namespace, k, v)
			}
		}
		refKeysByNS[c.Namespace] = km
	}
	if totalRefKeys != 3409 {
		t.Fatalf("de total keys = %d, want 3409", totalRefKeys)
	}

	for _, lt := range langs {
		if len(lt.Catalogs) != len(ref.Catalogs) {
			t.Fatalf("%s catalog count = %d, want %d", lt.Locale, len(lt.Catalogs), len(ref.Catalogs))
		}
		if len(lt.PluginTexts.Plugins) != len(ref.PluginTexts.Plugins) {
			t.Fatalf("%s plugin texts count = %d, want %d", lt.Locale, len(lt.PluginTexts.Plugins), len(ref.PluginTexts.Plugins))
		}
		for pName, pt := range lt.PluginTexts.Plugins {
			if pt.Title == "" || pt.Description == "" {
				t.Fatalf("%s plugin %s has empty title or description", lt.Locale, pName)
			}
		}
		for _, c := range lt.Catalogs {
			if c.Locale != lt.Locale {
				t.Fatalf("%s/%s locale = %q", lt.Locale, c.Namespace, c.Locale)
			}
			refKeys, ok := refKeysByNS[c.Namespace]
			if !ok {
				t.Fatalf("%s unexpected namespace %s", lt.Locale, c.Namespace)
			}
			if len(c.Messages) != len(refKeys) {
				t.Fatalf("%s/%s has %d keys, want %d", lt.Locale, c.Namespace, len(c.Messages), len(refKeys))
			}
			for k, wantKind := range refKeys {
				val, ok := c.Messages[k]
				if !ok {
					t.Fatalf("%s/%s missing key %s", lt.Locale, c.Namespace, k)
				}
				switch typed := val.(type) {
				case string:
					if typed == "" {
						t.Fatalf("%s/%s.%s is empty string", lt.Locale, c.Namespace, k)
					}
					if wantKind != "string" {
						t.Fatalf("%s/%s.%s is string, want %s", lt.Locale, c.Namespace, k, wantKind)
					}
				case surfaces.MessageFunc:
					if typed == nil {
						t.Fatalf("%s/%s.%s is nil MessageFunc", lt.Locale, c.Namespace, k)
					}
					if wantKind != "func" {
						t.Fatalf("%s/%s.%s is func, want %s", lt.Locale, c.Namespace, k, wantKind)
					}
				default:
					t.Fatalf("%s/%s.%s unexpected type %T", lt.Locale, c.Namespace, k, val)
				}
			}
		}
	}
}

func TestResolveLocale(t *testing.T) {
	cases := []struct {
		tag    string
		want   string
		wantOK bool
	}{
		{"de", "de", true},
		{"de-AT", "de", true},
		{"de_CH", "de", true},
		{"ja", "ja", true},
		{"ja-JP", "ja", true},
		{"zh", "zh-Hans", true},
		{"zh-CN", "zh-Hans", true},
		{"zh-SG", "zh-Hans", true},
		{"zh-Hans", "zh-Hans", true},
		{"zh-Hans-CN", "zh-Hans", true},
		{"zh-TW", "zh-Hant", true},
		{"zh-HK", "zh-Hant", true},
		{"zh-MO", "zh-Hant", true},
		{"zh-Hant", "zh-Hant", true},
		{"zh-Hant-TW", "zh-Hant", true},
		{"ko", "ko", true},
		{"ko-KR", "ko", true},
		{"es", "es", true},
		{"es-MX", "es", true},
		{"fr", "fr", true},
		{"fr-CA", "fr", true},
		{"en", "", false},
		{"en-US", "", false},
		{"", "", false},
		{"pt-BR", "", false},
	}
	for _, tc := range cases {
		got, ok := ResolveLocale(tc.tag)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("ResolveLocale(%q) = (%q, %v), want (%q, %v)", tc.tag, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestSentenceAndSlot(t *testing.T) {
	parts := SentenceParts("Work on " + Slot(0) + " in " + Slot(1))
	if len(parts) != 4 {
		t.Fatalf("len(parts) = %d, want 4: %+v", len(parts), parts)
	}
	if parts[0].Kind != SentencePartText || parts[0].Text != "Work on " ||
		parts[1].Kind != SentencePartSlot || parts[1].Index != 0 ||
		parts[2].Kind != SentencePartText || parts[2].Text != " in " ||
		parts[3].Kind != SentencePartSlot || parts[3].Index != 1 {
		t.Fatalf("unexpected parts: %+v", parts)
	}

	if got := FormatSentence(Slot(1)+" then "+Slot(0), "A", "B"); got != "B then A" {
		t.Fatalf("FormatSentence reorder = %q, want %q", got, "B then A")
	}
	if got := FormatSentence(Slot(0)+"-"+Slot(0), "X"); got != "X-X" {
		t.Fatalf("FormatSentence repeat = %q, want %q", got, "X-X")
	}
	if got := SentenceParts(""); got != nil {
		t.Fatalf("SentenceParts(\"\") = %+v, want nil", got)
	}
	if got := FormatSentence("hello "+Slot(2), "a"); got != "hello " {
		t.Fatalf("FormatSentence oob = %q, want %q", got, "hello ")
	}

	// Whole-message slot reordering across all 7 locales for pi.coding.workOnIn.
	expected := map[string]string{
		"de":      "Arbeite an [APP] in [DIR]",
		"ja":      "[APP]で[DIR]を使って作業",
		"zh-Hans": "在[APP]中工作，使用[DIR]",
		"zh-Hant": "在[APP]中工作，使用[DIR]",
		"ko":      "[DIR]에서 [APP] 작업",
		"es":      "Trabajar en [APP] desde [DIR]",
		"fr":      "Travailler sur [APP] dans [DIR]",
	}
	for loc, want := range expected {
		raw, err := Translate(nil, loc, "pi.coding", "workOnIn", nil, Slot(0), Slot(1))
		if err != nil {
			t.Fatalf("%s workOnIn: %v", loc, err)
		}
		got := FormatSentence(raw, "[APP]", "[DIR]")
		if got != want {
			t.Errorf("%s workOnIn = %q, want %q", loc, got, want)
		}
	}
}

func TestEveryParameterizedMessageEvaluatesCleanly(t *testing.T) {
	nowMs := float64(time.Date(2026, 11, 3, 14, 5, 30, 0, time.Local).UnixMilli())

	for _, loc := range SupportedLocales {
		lt, ok := Language(loc)
		if !ok {
			t.Fatalf("Language(%s) missing", loc)
		}
		for _, cat := range lt.Catalogs {
			for key, val := range cat.Messages {
				fn, isFn := val.(surfaces.MessageFunc)
				if !isFn {
					continue
				}
				// Provide rich dummy args matching the shape each helper expects.
				args := make([]any, 8)
				switch cat.Namespace + "." + key {
				case "pi.transcript.didntUpload":
					args[0] = []map[string]any{{"name": "a.txt", "why": "too large"}}
				case "pi.transcript.leftOut", "pi.transcript.joined", "pi.chrome.policyLocked",
					"pi.chrome.refusedAlso", "pi.chrome.alsoOffRow", "pi.chrome.alsoOnRow",
					"pi.chrome.alsoFrom", "pi.chrome.removeWhat", "pi.chrome.groupNames",
					"pi.commands.editorAlso", "pi.chrome.refusals", "pi.providers.keyMissing",
					"pi.things-page.roles":
					args[0] = []string{"alpha", "beta"}
					args[1] = "10 MB"
				case "pi.chrome.policyChanged":
					args[0] = []string{"model", "tools"}
					args[1] = []string{"org", "device"}
				case "pi.providers.headerMissing":
					args[0] = "Authorization"
					args[1] = []string{"TOKEN_A", "TOKEN_B"}
				case "pi.home.heroLine", "pi.home.tagline":
					args[0] = []string{"one", "two"}
				case "pi.debug.bytes", "pi.files.size", "pi.transcript.fileSize":
					args[0] = float64(4200)
				case "pi.debug.heapOf", "pi.files.sentOf":
					args[0] = float64(2048)
					args[1] = float64(8192)
				case "pi.backup.since", "pi.radius.moment", "pi.sign-in.until", "pi.coding.elevatedUntil",
					"pi.transcript.sentToday", "pi.transcript.sentYesterday", "pi.transcript.sentThisWeek",
					"pi.transcript.sentThisYear", "pi.transcript.sentBefore":
					args[0] = nowMs
				case "pi.commands.resultWhen":
					args[0] = "time"
					args[1] = nowMs
				case "pi.subagents.elapsed":
					args[0] = 125
				case "pi.subagents.calls", "pi.subagents.steps", "pi.things-page.requestElevationLastedFor":
					args[0] = 90
				case "pi.providers.lifetime":
					args[0] = 3600
				case "pi.transcript.stepTime":
					args[0] = 1500
				case "pi.transcript.elapsed":
					args[0] = 125
				default:
					// Check if key likely expects a list or number by trying strings first, then numbers if needed.
					args = []any{"alpha", "beta", "gamma", "delta", "epsilon", "zeta"}
				}
				if _, err := fn(nil, args...); err != nil {
					t.Errorf("%s %s.%s failed: %v", loc, cat.Namespace, key, err)
				}
			}
		}
	}
}

func TestSpotCheckFormattingAndHelpers(t *testing.T) {
	cases := []struct {
		loc  string
		ns   string
		key  string
		args []any
		want string
	}{
		{"de", "pi.auth", "openProvider", []any{"OpenAI"}, "OpenAI zur Anmeldung öffnen"},
		{"ja", "pi.backup", "enabled", nil, "このPiG Roamをバックアップ"},
		{"zh-Hans", "pi.backup", "enabled", nil, "备份此 PiG Roam"},
		{"zh-Hant", "pi.backup", "enabled", nil, "備份此 PiG Roam"},
		{"ko", "pi.backup", "enabled", nil, "이 PiG Roam 백업"},
		{"es", "pi.backup", "enabled", nil, "Hacer copia de seguridad de este PiG Roam"},
		{"fr", "pi.backup", "enabled", nil, "Sauvegarder ce PiG Roam"},
		{"de", "pi.chrome", "policyLocked", []any{[]string{"a", "b", "c"}}, "Gesperrt: a, b und c"},
		{"zh-Hans", "pi.chrome", "policyLocked", []any{[]string{"a", "b", "c"}}, "已锁定：a、b、c"},
		{"zh-Hant", "pi.chrome", "policyLocked", []any{[]string{"a", "b", "c"}}, "已鎖定：a、b、c"},
		{"de", "pi.providers", "keyMissing", []any{[]string{"FOO", "BAR"}}, "Sein Schlüssel liest FOO und BAR: in der Login-Shell nicht gesetzt."},
		{"de", "pi.providers", "lifetime", []any{3600}, "1 Stunde"},
		{"de", "pi.providers", "lifetime", []any{300}, "5 Minuten"},
		{"de", "pi.files", "sentOf", []any{1500, 4000}, "1,5 kB von 4 kB"},
		{"fr", "pi.files", "sentOf", []any{1500, 4000}, "1,5\u00a0ko sur 4\u00a0ko"},
		{"de", "pi.transcript", "stepTime", []any{1500}, "1,5 s"},
		{"de", "pi.transcript", "elapsed", []any{125}, "2 min 05 s"},
		{"de", "pi.transcript", "contextSize", []any{nil}, "/–"},
		{"de", "pi.transcript", "contextSize", []any{12000}, "/12\u00a0Tsd."},
		{"de", "pi.transcript", "money", []any{12.4}, "12,40\u00a0$"},
		{"ja", "pi.transcript", "money", []any{12.4}, "$12.40"},
		{"de", "p4.chrome", "policyCheck", nil, "Mehr dazu zeigt pig-roam config check."},
		{"zh-TW", "pi.docs", "toolsNote", nil, "代理可以查閱 PiG Roam 及其外掛程式的說明文件。"},
	}
	for _, tc := range cases {
		got, err := Translate(nil, tc.loc, tc.ns, tc.key, nil, tc.args...)
		if err != nil {
			t.Errorf("Translate(%s, %s, %s): %v", tc.loc, tc.ns, tc.key, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Translate(%s, %s, %s) = %q, want %q", tc.loc, tc.ns, tc.key, got, tc.want)
		}
	}

	// Han spacing helpers.
	if got := afterHan("PiG"); got != " PiG" {
		t.Fatalf("afterHan(PiG) = %q", got)
	}
	if got := afterHan("中文"); got != "中文" {
		t.Fatalf("afterHan(中文) = %q", got)
	}
	if got := beforeHan("abc"); got != "abc " {
		t.Fatalf("beforeHan(abc) = %q", got)
	}
	if got := spaced("API"); got != " API " {
		t.Fatalf("spaced(API) = %q", got)
	}

	// Fallback and missing key.
	fb := surfaces.Catalog{"onlyFallback": "OK"}
	if got, err := Translate(nil, "de", "pi.chrome", "onlyFallback", fb); err != nil || got != "OK" {
		t.Fatalf("fallback = %q, err=%v", got, err)
	}
	if _, err := Translate(nil, "de", "pi.chrome", "doesNotExist", nil); err == nil {
		t.Fatalf("expected error for missing key")
	}
	if _, ok := CatalogByNamespace("de", "p4.chrome"); !ok {
		t.Fatalf("CatalogByNamespace(de, p4.chrome) failed")
	}
	if _, ok := CatalogByNamespace("zh-CN", "pi.docs"); !ok {
		t.Fatalf("CatalogByNamespace(zh-CN, pi.docs) failed")
	}
}

func TestNoBrandingLeaksInCatalogJSON(t *testing.T) {
	forbidden := regexp.MustCompile(`Pi Roam|Piggy|piggy|pi-roam|~/\.pi/p4|~/\.piggy|\bPis\b`)
	barePi := regexp.MustCompile(`(^|[^A-Za-z0-9_])Pi([^A-Za-z0-9_]|$)`)
	allowTech := regexp.MustCompile(`pi-env|pi-ai|pi-coding-agent|pi\.json|pi@host|\.pi/(?:mcp\.json|skills|agent)|pi\.[a-z0-9.-]+`)

	files, err := filepath.Glob("catalogs/*.json")
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	if len(files) != 7 {
		t.Fatalf("len(catalogs/*.json) = %d, want 7", len(files))
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", f, err)
		}
		text := string(raw)
		if m := forbidden.FindString(text); m != "" {
			t.Errorf("%s contains forbidden brand token %q", f, m)
		}
		stripped := allowTech.ReplaceAllString(text, "")
		if m := barePi.FindString(stripped); m != "" {
			t.Errorf("%s contains bare unbranded Pi token %q", f, m)
		}
	}
}

func TestChordTranslationsHostIntegration(t *testing.T) {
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

	docsEn, err := surfaces.DefineMessages("pi.docs", surfaces.LocaleCatalog{
		Locale: "en",
		Catalog: surfaces.Catalog{
			"toolsNote": "Agents can look up docs.",
		},
	})
	if err != nil {
		t.Fatalf("DefineMessages docs: %v", err)
	}
	enFacet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(base.EraseRegistry(surfaces.Translations), docsEn.Translations)
	})

	report, err := h.Load([]host.HostFacet{
		{Name: "chord.translations", Facet: surfaces.TranslationsFacet()},
		{Name: "translations", Facet: Facet()},
		{Name: "english", Facet: enFacet},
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
	for _, loc := range SupportedLocales {
		if !slices.Contains(index.Locales, loc) {
			t.Errorf("TranslationIndex missing locale %s (got %v)", loc, index.Locales)
		}
		lang, err := surfaces.CreateLanguage(loc, index, func(r surfaces.MessagesReport) {
			t.Errorf("messages report (%s): %+v", loc, r)
		})
		if err != nil {
			t.Fatalf("CreateLanguage(%s): %v", loc, err)
		}
		got, err := docsEn.In(lang).T("toolsNote")
		if err != nil || !strings.Contains(got, "PiG Roam") {
			t.Errorf("%s docs.toolsNote = %q (err=%v), want string containing PiG Roam", loc, got, err)
		}
	}
}
