// SPDX-License-Identifier: MIT

package runtime

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The part of the page that keeps and reads its language, run on its own against a browser with only what it asks for.
func TestPageFollowsThePersonsLanguage(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	_, rest, ok := strings.Cut(roamWebEntryTS, "const LANGUAGE_KEY")
	block, _, ok2 := strings.Cut(rest, "const shell = createPiGRoamShell()")
	if !ok || !ok2 {
		t.Fatal("the page has no part for its language")
	}
	script := `
const stored = (map) => ({ getItem: (k) => map.get(k) ?? null, setItem: (k, v) => { if (!map.full) map.set(k, v); }, removeItem: (k) => map.delete(k) });
const kept = new Map(), once = new Map();
let loads = 0, asked = [], told = [];
Object.defineProperty(globalThis, "navigator", { value: { language: "fr-CA" }, configurable: true });
Object.assign(globalThis, {
  localStorage: stored(kept), sessionStorage: stored(once),
  document: { documentElement: { lang: "en" } },
  window: { dispatchEvent: (ev) => { told.push([ev.type, loads]); }, location: { reload: () => { loads++; } } },
  fetch: async (path) => { asked.push(path); return globalThis.answer; },
});
const roamWebAPI = { resolveUILocale: (tag) => String(tag).split("-")[0] };
const is = (got, want, what) => { if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(what + ": " + JSON.stringify(got) + ", want " + JSON.stringify(want)); };
const LANGUAGE_KEY` + block + `
const word = (...a) => (globalThis as any).roamWord(...a), wordOf = (...a) => (globalThis as any).roamWordOf(...a);

await loadPageWords();
is(asked, [], "English asks for nothing");
is([word("Cancel"), word("Open {0}", "a"), wordOf("pi.coding.new", "New")], ["Cancel", "Open a", "New"], "English");
followLocale("en");
is([loads, kept.size], [0, 0], "the language shown");

followLocale("ja", "preferences");
is([loads, kept.get(LANGUAGE_KEY), once.get(LANGUAGE_SECTION_KEY)], [1, "ja", "preferences"], "a change");

globalThis.answer = undefined;
await loadPageWords();
followLocale("ja");
is([loads, word("Cancel")], [1, "Cancel"], "no words: the page stays as it is, and does not load again and again");

globalThis.answer = { ok: true, json: async () => ({ words: { "Cancel": "JA", "Open {0} in {1}": "{1}:{0}", "pi.coding.new": "NEW" } }) };
await loadPageWords();
is(asked.at(-1), "/api/i18n/page?locale=ja", "its words");
is([word("Cancel"), word("Open {0} in {1}", "a", "b"), wordOf("pi.coding.new", "New"), word("Unknown")], ["JA", "b:a", "NEW", "Unknown"], "Japanese");
is((globalThis as any).document.documentElement.lang, "ja", "the document's language");
followLocale("ja");
is(loads, 1, "the language shown");

followLocale("system");
is([loads, kept.get(LANGUAGE_KEY)], [2, "fr"], "the browser's language");
(kept as any).full = true;
followLocale("de");
is(loads, 2, "nothing kept: the page would load forever");
is(told, [["pig-roam:reload", 0], ["pig-roam:reload", 1]], "told before each load, to keep what is not sent");
`
	file := filepath.Join(t.TempDir(), "language.mts")
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "--experimental-strip-types", "--no-warnings", file).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(roamWebEntryTS, "await loadPageWords();\n  drainQueuedFacets();") {
		t.Error("the plugins load before the page's words")
	}
}

// Every plugin of the page is given to the bundler with its words marked.
func TestPagePluginsHaveTheirWordsMarked(t *testing.T) {
	for _, spec := range P4GUIPlugins() {
		source := spec.EntryTS
		for _, file := range spec.Files {
			source += file
		}
		if !strings.Contains(source, "roamWord(") && !strings.Contains(source, "roamWordOf(") {
			t.Errorf("%s has no words in the person's language", spec.ID)
		}
	}
}
