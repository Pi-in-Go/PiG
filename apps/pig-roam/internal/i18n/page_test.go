// SPDX-License-Identifier: MIT

package i18n

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestMarkWordsMarksWhatThePageShows(t *testing.T) {
	for _, c := range []struct{ name, source, want string }{
		{"a label", `{ label: "Archive" }`, `{ label: roamWord("Archive") }`},
		{"a message table", `  cancel: "Cancel",`, `  cancel: roamWord("Cancel"),`},
		{"an attribute", `"aria-label": "Model"`, `"aria-label": roamWord("Model")`},
		{"a value filled in", "(name: string) => `Remove ${name}`", `(name: string) => roamWord("Remove {0}", name)`},
		{"two to choose from", `text: on ? "Enable" : "Disable"`, `text: on ? roamWord("Enable") : roamWord("Disable")`},
		{"a button", `btn("Refresh", "x")`, `btn(roamWord("Refresh"), "x")`},
		{"text set", `b.textContent = "Retry";`, `b.textContent = roamWord("Retry");`},
		{"a text with two translations", `  new: "New",`, `  new: roamWordOf("pi.coding.new", "New"),`},

		{"a key of the keyboard", `if (ev.key === "Home") go();`, ""},
		{"a case", `case "Home":`, ""},
		{"a type", `type T = "Model" | "Provider";`, ""},
		{"a member of a type", `readonly label: "Model";`, ""},
		{"a name", `{ name: "Global" }`, ""},
		{"a small value", `{ autocomplete: "off", view: "session" }`, ""},
		{"words no catalog has", `{ label: "Not a word of any catalog" }`, ""},
		{"a comment", `// "New session" makes one`, ""},
		{"an address", "`/api/things/${id}`", ""},
	} {
		want := c.want
		if want == "" {
			want = c.source
		}
		if got := MarkWords("coding", c.source); got != want {
			t.Errorf("%s: %s, want %s", c.name, got, want)
		}
	}
}

func TestPageWordsAreTheCatalogsOwn(t *testing.T) {
	words, ok := PageWords("ja")
	if !ok {
		t.Fatal("no Japanese")
	}
	for english, want := range map[string]string{
		"Cancel":                 "キャンセル",
		"Open {0} to sign in":    "{0}を開いてサインイン",
		"Preferences":            "環境設定",
		"no words of the page's": "",
	} {
		if words[english] != want {
			t.Errorf("%q is %q, want %q", english, words[english], want)
		}
	}
	if _, ok := PageWords("tlh"); ok {
		t.Error("a language without catalogs has words")
	}
}

// Two entries with one English text and two translations say nothing of which a place of the page means.
func TestPageWordsLeaveOutWhatTheCatalogsTranslateTwoWays(t *testing.T) {
	for _, locale := range SupportedLocales {
		words, _ := PageWords(locale)
		left := 0
		for text, entries := range englishTexts().words {
			seen := map[string]bool{}
			for _, e := range entries {
				if v := e.translated(locale); v != "" {
					seen[v] = true
				}
			}
			if len(seen) > 1 {
				left++
				if words[text] != "" {
					t.Errorf("%s: %q is %q of %d", locale, text, words[text], len(seen))
				}
				for _, e := range entries {
					if want := e.translated(locale); words[e.id()] != want {
						t.Errorf("%s: %s is %q, want %q", locale, e.id(), words[e.id()], want)
					}
				}
			}
		}
		if left == 0 {
			t.Errorf("%s: no text with two translations; the check checks nothing", locale)
		}
	}
}

// The page's own sources: every marked text is one the catalogs know, and most show in each language.
func TestThePageShowsItsWordsInEachLanguage(t *testing.T) {
	files, err := filepath.Glob("../runtime/roamgui/*/*.ts")
	if err != nil || len(files) == 0 {
		t.Fatal("no page sources", err)
	}
	call := regexp.MustCompile(`roamWord(?:Of)?\(("(?:[^"\\]|\\.)*")`)
	marked := map[string]bool{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		source := MarkWords(filepath.Base(filepath.Dir(file)), string(raw))
		if strings.Count(source, "\n") != strings.Count(string(raw), "\n") {
			t.Errorf("%s: lines moved", file)
		}
		for _, m := range call.FindAllStringSubmatch(source, -1) {
			text, err := strconv.Unquote(m[1])
			if err != nil {
				t.Fatal(err)
			}
			marked[text] = true
		}
	}
	if len(marked) < 500 {
		t.Fatalf("only %d texts of the page are marked", len(marked))
	}
	for _, locale := range SupportedLocales {
		words, _ := PageWords(locale)
		have := 0
		for text := range marked {
			if words[text] != "" {
				have++
			}
		}
		if have*10 < len(marked)*9 {
			t.Errorf("%s: %d of the page's %d texts", locale, have, len(marked))
		}
	}
}

// The names of keys are the browser's in every language: a shortcut of the translated one would never be pressed.
func TestTheNamesOfKeysAreNotTranslated(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "runtime", "roamgui", "commands_search", "keybindings.ts"))
	if err != nil {
		t.Fatal(err)
	}
	marked := MarkWords("commands_search", string(raw))
	from := strings.Index(marked, "MOD_ORDER =")
	to := strings.Index(marked, "export function normalizeKeyCombo")
	if from < 0 || to < from {
		t.Fatal("the table of keys moved")
	}
	if strings.Contains(marked[from:to], "roamWord") {
		t.Error(marked[from:to])
	}
}
