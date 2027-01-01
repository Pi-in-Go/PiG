package surfaces

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// pi: packages/chord/test/surfaces/translations.test.ts

func fr(word string, override bool) Translation {
	return Translation{Namespace: "notes", Locale: "fr", Messages: Catalog{"newNote": word}, Override: override}
}

type contribution struct {
	plugin string
	value  []Translation
}

// compose is the index of contributions (in plugin-name order) and its reported conflicts.
func compose(t testing.TB, contributions ...contribution) (*TranslationIndex, []registries.RegistryConflict, func(namespace, locale string) any) {
	t.Helper()
	var conflicts []registries.RegistryConflict
	var table registries.RegistryTable[[]Translation]
	for _, c := range contributions {
		table = append(table, registries.RegistryEntry[[]Translation]{Plugin: c.plugin, Version: 1, Value: c.value})
	}
	index, err := ComposeTranslations(table, registries.ComposeContext{Report: func(c registries.RegistryConflict) { conflicts = append(conflicts, c) }})
	if err != nil {
		t.Fatal(err)
	}
	word := func(namespace, locale string) any {
		return index.Catalogs[namespace][locale].Value.Messages["newNote"]
	}
	return index, conflicts, word
}

func TestComposeKeepsTheFirstByPluginNameReportingTheOther(t *testing.T) {
	_, conflicts, word := compose(t,
		contribution{"@a/fr", []Translation{fr("Nouvelle note", false)}},
		contribution{"@b/fr", []Translation{fr("Note neuve", false)}})
	if got := word("notes", "fr"); got != "Nouvelle note" {
		t.Errorf("word = %v", got)
	}
	want := []registries.RegistryConflict{{Message: "notes in fr is contributed twice", Plugins: []string{"@a/fr", "@b/fr"}}}
	if !reflect.DeepEqual(conflicts, want) {
		t.Errorf("conflicts = %v, want %v", conflicts, want)
	}
}

func TestComposeLetsOverrideWinOverACatalogWithoutIt(t *testing.T) {
	_, conflicts, word := compose(t,
		contribution{"@a/notes", []Translation{fr("Note", false)}},
		contribution{"@b/better", []Translation{fr("Nouvelle note", true)}})
	if got := word("notes", "fr"); got != "Nouvelle note" || len(conflicts) != 0 {
		t.Errorf("word = %v, conflicts = %v", got, conflicts)
	}
}

func TestComposeReportsTwoOverridesTheFirstByPluginNameWinning(t *testing.T) {
	_, conflicts, word := compose(t,
		contribution{"@a/x", []Translation{fr("A", true)}},
		contribution{"@b/y", []Translation{fr("B", true)}})
	if got := word("notes", "fr"); got != "A" {
		t.Errorf("word = %v", got)
	}
	if len(conflicts) != 1 || !reflect.DeepEqual(conflicts[0].Plugins, []string{"@a/x", "@b/y"}) {
		t.Errorf("conflicts = %v", conflicts)
	}
}

func TestComposeKeysCatalogsByCanonicalLocaleLeavesInvalidOnesOutAndListsTheLocalesOffered(t *testing.T) {
	notes, err := DefineMessages("notes", LocaleCatalog{"en", Catalog{"newNote": "New note"}}, LocaleCatalog{"pt-br", Catalog{"newNote": "Nova nota"}})
	if err != nil {
		t.Fatal(err)
	}
	index, conflicts, word := compose(t,
		contribution{"@a/notes", notes.Translations},
		contribution{"@b/bad", []Translation{{Namespace: "notes", Locale: "not a tag", Messages: Catalog{}}}})
	if got := word("notes", "pt-BR"); got != "Nova nota" {
		t.Errorf("word = %v", got)
	}
	if want := []string{"en", "pt-BR"}; !reflect.DeepEqual(index.Locales, want) {
		t.Errorf("locales = %v, want %v", index.Locales, want)
	}
	want := []registries.RegistryConflict{{Message: `"not a tag" is no locale (notes)`, Plugins: []string{"@b/bad"}}}
	if !reflect.DeepEqual(conflicts, want) {
		t.Errorf("conflicts = %v, want %v", conflicts, want)
	}
}

func TestTranslationsFacetServesTheRegistryComposingItsPluginsContributions(t *testing.T) {
	h, err := host.CreateHost(host.HostOptions{OnError: func(host.HostError) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { closed(t, h.Close(context.Background())) }()
	ctx := context.Background()
	report, err := h.Load([]host.HostFacet{
		{Name: "chord.translations", Facet: TranslationsFacet()},
		{Name: "@test/fr", Facet: host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
			return self.Contribute(registries.Registry[any, any](Translations), []Translation{fr("Nouvelle note", false)})
		})},
	}, ctx)
	if err != nil || len(report.Failed) != 0 {
		t.Fatalf("load: %v, %v", err, report.Failed)
	}
	value, err := h.Registry(ctx, registries.Registry[any, any](Translations), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	index := value.Value().(*TranslationIndex)
	if want := []string{"fr"}; !reflect.DeepEqual(index.Locales, want) {
		t.Errorf("locales = %v, want %v", index.Locales, want)
	}
}

func notesEnFr(t testing.TB) *Messages {
	t.Helper()
	return mustMessages(t, "notes",
		LocaleCatalog{"en", Catalog{"newNote": "New note"}},
		LocaleCatalog{"fr", Catalog{"newNote": "Nouvelle note"}})
}

func TestDeclarationRidesOnFirstEntryAndIsKeptWhateverPluginSortsFirst(t *testing.T) {
	notes := notesEnFr(t)
	declaration := notes.Translations[0].Declaration
	if notes.Translations[0].Locale != "en" || declaration == nil || notes.Translations[1].Locale != "fr" || notes.Translations[1].Declaration != nil {
		t.Fatalf("declarations = (%s:%v, %s:%v), want (en:set, fr:nil)",
			notes.Translations[0].Locale, declaration != nil, notes.Translations[1].Locale, notes.Translations[1].Declaration != nil)
	}
	if !sameCatalog(declaration.Own["fr"], notes.Translations[1].Messages) {
		t.Fatal("declaration.Own[fr] does not reference the fr catalog")
	}
	index, conflicts, _ := compose(t,
		contribution{"@a/pack", []Translation{fr("Note", false)}},
		contribution{"@b/notes", notes.Translations})
	if got := index.Own["notes"]; got.Value != declaration || got.Plugin != "@b/notes" {
		t.Fatalf("own[notes] = %+v, want declaration from @b/notes", got)
	}
	if got := index.Catalogs["notes"]["fr"].Plugin; got != "@a/pack" {
		t.Errorf("catalogs[notes][fr].Plugin = %q, want @a/pack", got)
	}
	if len(conflicts) != 1 || conflicts[0].Message != "notes in fr is contributed twice" {
		t.Errorf("conflicts = %v, want one duplicate fr conflict", conflicts)
	}
}

func TestDeclarationIsMarkedOnceWhenOneCatalogServesTwoLocales(t *testing.T) {
	english := Catalog{"newNote": "New note"}
	shared := mustMessages(t, "notes",
		LocaleCatalog{"en", english},
		LocaleCatalog{"en-GB", english},
		LocaleCatalog{"de", Catalog{"newNote": "Neue Notiz"}})
	index, conflicts, _ := compose(t, contribution{"@a/notes", shared.Translations})
	var declared []string
	for _, entry := range shared.Translations {
		if entry.Declaration != nil {
			declared = append(declared, entry.Locale)
		}
	}
	if !reflect.DeepEqual(declared, []string{"en"}) || !sameCatalog(index.Own["notes"].Value.Own["en-GB"], english) || len(conflicts) != 0 {
		t.Fatalf("declared=%v same=%v conflicts=%v", declared, sameCatalog(index.Own["notes"].Value.Own["en-GB"], english), conflicts)
	}
}

func TestDeclarationStaysThePluginsUnderAnOverrideIncludingInItsOwnContribution(t *testing.T) {
	notes := notesEnFr(t)
	declaration := notes.Translations[0].Declaration
	better := Translation{Namespace: "notes", Locale: "en", Messages: Catalog{"newNote": "A note"}, Override: true}
	betterFr := better
	betterFr.Locale = "fr"
	index, _, _ := compose(t,
		contribution{"@a/better", []Translation{better}},
		contribution{"@b/notes", append(append([]Translation(nil), notes.Translations...), betterFr)})
	if got := index.Catalogs["notes"]["en"]; got.Plugin != "@a/better" || got.Value.Messages["newNote"] != "A note" {
		t.Errorf("catalogs[notes][en] = %+v, want @a/better override", got)
	}
	if got := index.Own["notes"]; got.Value != declaration || got.Plugin != "@b/notes" || !sameCatalog(declaration.Own["fr"], notes.Translations[1].Messages) {
		t.Errorf("own[notes] = %+v, want unchanged @b/notes declaration", got)
	}
}

func TestDeclarationTakesFirstByPluginNameAndReportsDuplicate(t *testing.T) {
	notes := notesEnFr(t)
	again := mustMessages(t, "notes", LocaleCatalog{"de", Catalog{"newNote": "Neue Notiz"}})
	index, conflicts, _ := compose(t,
		contribution{"@a/notes", notes.Translations},
		contribution{"@b/copy", again.Translations})
	if got := index.Own["notes"]; got.Plugin != "@a/notes" || got.Value != notes.Translations[0].Declaration {
		t.Errorf("own[notes] = %+v, want @a/notes declaration", got)
	}
	want := []registries.RegistryConflict{{Message: "notes's declaration is contributed twice", Plugins: []string{"@a/notes", "@b/copy"}}}
	if !reflect.DeepEqual(conflicts, want) {
		t.Errorf("conflicts = %v, want %v", conflicts, want)
	}
}

func TestDeclarationIsAbsentWithoutDefineMessagesAndKeptAcrossManyNamespaces(t *testing.T) {
	pack, _, _ := compose(t, contribution{"@a/pack", []Translation{fr("Note", false)}})
	if _, has := pack.Own["notes"]; has {
		t.Fatal("own[notes] should be absent when only translations cover the namespace")
	}
	rows := make([]Translation, 64)
	for n := range rows {
		m := mustMessages(t, fmt.Sprintf("bundle.%d", n), LocaleCatalog{"en", Catalog{"hi": "hi"}})
		rows[n] = m.Translations[0]
	}
	many, conflicts, _ := compose(t, contribution{"@a/bundle", rows})
	if len(many.Own) != len(rows) || len(conflicts) != 0 {
		t.Fatalf("own = %d, conflicts = %v; want %d and none", len(many.Own), conflicts, len(rows))
	}
	for _, row := range rows {
		if many.Own[row.Namespace].Value != row.Declaration {
			t.Errorf("wrong declaration for %s", row.Namespace)
		}
	}
}
