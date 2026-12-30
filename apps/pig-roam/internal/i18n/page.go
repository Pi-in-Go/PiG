// SPDX-License-Identifier: MIT

package i18n

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// The page's code writes its words in English where it draws them. MarkWords marks those the catalogs translate when
// the code is given to the bundler, and PageWords is what the page then shows for them. A name someone chose is no word
// of the code, so it is never taken for one, even when it reads the same.
//
// english.json is what upstream's `npm run translations:english` prints, with PiG Roam's name in it: every text by
// namespace and key, and with {name} for the values of the ones that only fill them in.

//go:embed english.json
var englishJSON []byte

type englishCatalog struct {
	Namespace string            `json:"namespace"`
	Static    map[string]string `json:"static"`
	Filled    map[string]string `json:"filled"`
}

type pageTexts struct {
	// words maps a text to its catalog entries; a filled one has {0}, {1} for its values.
	words map[string][]pageText
	// twoWays are the texts that some language translates in more than one way.
	twoWays map[string]bool
}

type pageText struct {
	namespace, key string
	// fills are the names of the values, in the order the English text has them.
	fills []string
}

var (
	fillName = regexp.MustCompile(`\{(\w+)\}`)
	// The product by the shorter names the page also has for it.
	shortNames = []string{"PiG", "Pi"}
)

var englishTexts = sync.OnceValue(func() pageTexts {
	var doc struct {
		Catalogs []englishCatalog `json:"catalogs"`
	}
	if err := json.Unmarshal(englishJSON, &doc); err != nil {
		panic(fmt.Sprintf("i18n: decode english.json: %v", err))
	}
	texts := pageTexts{words: map[string][]pageText{}, twoWays: map[string]bool{}}
	add := func(text string, entry pageText) {
		texts.words[text] = append(texts.words[text], entry)
		if strings.Contains(text, "PiG Roam") {
			for _, name := range shortNames {
				short := strings.ReplaceAll(text, "PiG Roam", name)
				texts.words[short] = append(texts.words[short], entry)
			}
		}
	}
	for _, c := range doc.Catalogs {
		for key, text := range c.Static {
			add(text, pageText{namespace: c.Namespace, key: key})
		}
		for key, text := range c.Filled {
			entry := pageText{namespace: c.Namespace, key: key}
			text = fillName.ReplaceAllStringFunc(text, func(hole string) string {
				entry.fills = append(entry.fills, strings.Trim(hole, "{}"))
				return fmt.Sprintf("{%d}", len(entry.fills)-1)
			})
			// Values with no words between them say nothing of what they are.
			if strings.ContainsFunc(fillName.ReplaceAllString(text, ""), unicode.IsLetter) {
				add(text, entry)
			}
		}
	}
	for text, entries := range texts.words {
		slices.SortFunc(entries, func(a, b pageText) int { return cmp.Compare(a.id(), b.id()) })
		for _, locale := range SupportedLocales {
			if _, one := translationOf(locale, entries); !one {
				texts.twoWays[text] = true
				break
			}
		}
	}
	return texts
})

func (e pageText) id() string { return e.namespace + "." + e.key }

// translated is the entry's text in the language, "" without one.
func (e pageText) translated(locale string) string {
	if len(e.fills) > 0 {
		words, _ := filledText(locale, e)
		return words
	}
	value, _ := Lookup(locale, e.namespace, e.key)
	words, _ := value.(string)
	return words
}

// translationOf is what the entries have in the language, and whether they have only one.
func translationOf(locale string, entries []pageText) (string, bool) {
	words := ""
	for _, entry := range entries {
		next := entry.translated(locale)
		if words != "" && next != "" && next != words {
			return "", false
		}
		if next != "" {
			words = next
		}
	}
	return words, true
}

// pluginNamespaces are the catalogs of the upstream plugins whose page parts a directory of roamgui holds, the closest
// first. A text the catalogs translate two ways is the one of its own plugin.
var pluginNamespaces = map[string][]string{
	"agent_to_agent":       {"pi.agent-to-agent"},
	"auth_providers":       {"pi.providers", "pi.auth", "pi.sign-in", "pi.chrome"},
	"chrome_shell":         {"pi.chrome", "pi.layout"},
	"coding":               {"pi.coding", "pi.sessions"},
	"commands_search":      {"pi.commands", "pi.search"},
	"debug_context":        {"pi.debug", "pi.context", "pi.model-tools"},
	"docs_canvas":          {"pi.canvas", "pi.markdown-documents", "pi.html-widgets", "pi.docs"},
	"files_prompt":         {"pi.files", "pi.prompt", "pi.mentions"},
	"mcp_ssh_backup":       {"pi.mcp", "pi.ssh", "pi.backup", "pi.secrets"},
	"onboarding":           {"pi.onboarding", "pi.home"},
	"ports_addr":           {"pi.ports", "pi.public-address"},
	"sessions_notes_tools": {"pi.sessions"},
	"subagents_ops":        {"pi.subagents", "pi.control", "pi.environments", "pi.harness"},
	"terminals_ui":         {"pi.terminals"},
	"things":               {"pi.things.page", "pi.things"},
	"transcript":           {"pi.transcript"},
	"vcs_git":              {"pi.vcs", "pi.git"},
}

// ownEntry is the entry a plugin means by a text that is translated two ways: the one with the key the code has for it,
// or any of its closest catalog when they agree in every language.
func ownEntry(plugin, key string, entries []pageText) (string, bool) {
	for _, namespace := range pluginNamespaces[plugin] {
		var own []pageText
		for _, entry := range entries {
			if entry.namespace != namespace {
				continue
			}
			if entry.key == key {
				return entry.id(), true
			}
			own = append(own, entry)
		}
		if len(own) == 0 {
			continue
		}
		for _, locale := range SupportedLocales {
			if _, one := translationOf(locale, own); !one {
				return "", false
			}
		}
		return own[0].id(), true
	}
	return "", false
}

// PageWords maps each English text of the page to its translation. One that the catalogs translate in more than one way
// is there by its entries only ("pi.coding.new"), and one they do not translate is left out: the page shows the English.
func PageWords(locale string) (map[string]string, bool) {
	resolved, ok := ResolveLocale(locale)
	if !ok {
		return nil, false
	}
	out := map[string]string{}
	texts := englishTexts()
	for text, entries := range texts.words {
		if texts.twoWays[text] {
			for _, entry := range entries {
				if words := entry.translated(resolved); words != "" {
					out[entry.id()] = words
				}
			}
			continue
		}
		if words, _ := translationOf(resolved, entries); words != "" && words != text {
			out[text] = words
		}
	}
	return out, true
}

// filledText is the translation of a text that only fills values in, with {0}, {1} for them.
func filledText(locale string, entry pageText) (string, bool) {
	fm, ok := filledMessages[locale][entry.namespace][entry.key]
	if !ok || fm.Expr == nil {
		return "", false
	}
	parts := []*exprNode{fm.Expr}
	if fm.Expr.T == "cat" {
		parts = fm.Expr.A
	}
	var b strings.Builder
	for _, part := range parts {
		switch part.T {
		case "lit":
			words, ok := part.V.(string)
			if !ok {
				return "", false
			}
			b.WriteString(words)
		case "var":
			at := -1
			for i, name := range entry.fills {
				if name == part.N {
					at = i
				}
			}
			if at < 0 {
				return "", false
			}
			fmt.Fprintf(&b, "{%d}", at)
		default:
			return "", false
		}
	}
	return b.String(), true
}

var (
	quotedWords = regexp.MustCompile(`"(?:[^"\\\n]|\\.)+"`)
	filledWords = regexp.MustCompile("`[^`\\\\\n]*\\$\\{[^`\\\\\n]*`")
	fillExpr    = regexp.MustCompile(`\$\{([^{}"]*)\}`)
	// What the words are the value of, or an argument to.
	wordsKey = regexp.MustCompile(`(?:^|[^\w$])["']?([\w$-]+)["']?\s*:\s*$`)
	// A message with values: name: (value: string) => ...
	functionKey = regexp.MustCompile(`([\w$]+)\s*:\s*\([^()]*\)\s*=>\s*$`)
	wordsCall   = regexp.MustCompile(`([\w$]+)\(\s*(?:"[\w:.-]+",\s*)?$`)
	wordsPick   = regexp.MustCompile(`(?:\?\s*|\?\s*"(?:[^"\\\n]|\\.)*"\s*:\s*)$`)
	wordsSet    = regexp.MustCompile(`(?:\.textContent|\w*(?i:text|label|line|title|message|placeholder))\s*=\s*$`)
	wordsLine   = regexp.MustCompile(`\b(?:text|label|title|placeholder|hint|line|textContent|ariaLabel)\b|"aria-label"`)
	buttonFn    = regexp.MustCompile(`(?i)^(?:\w*(?:btn|button|heading|tab|note)|t|notice)$`)
)

// Keys whose value names a thing to the code: it is compared, sent or looked up, not only shown.
var namesToTheCode = map[string]bool{
	"id": true, "kind": true, "type": true, "code": true, "name": true, "group": true, "category": true, "key": true,
	"slot": true, "role": true, "rootName": true, "state": true, "status": true, "value": true,
}

// MarkWords makes a plugin's words that the catalogs know go through roamWord, or roamWordOf with the entry it means,
// which the page defines before its plugins load. The plugin is its directory in roamgui. Words that are compared, are types, or name something to the code stay as they are.
func MarkWords(plugin, source string) string {
	texts := englishTexts()
	known := texts.words
	// marked is the call for a text, or "" for one that says nothing of which translation it wants.
	marked := func(text, before string, args ...string) string {
		call := "roamWord("
		if texts.twoWays[text] {
			key := ""
			if m := wordsKey.FindStringSubmatch(before); m != nil {
				key = m[1]
			} else if m := functionKey.FindStringSubmatch(before); m != nil {
				key = m[1]
			}
			entry, ok := ownEntry(plugin, key, known[text])
			if !ok {
				return ""
			}
			call = "roamWordOf(" + strconv.Quote(entry) + ", "
		}
		return call + strings.Join(args, ", ") + ")"
	}
	source = replaceWords(source, quotedWords, func(quoted, before, after string) (string, bool) {
		text, err := strconv.Unquote(quoted)
		if err != nil || known[text] == nil || !showsWords(text, before, after) {
			return "", false
		}
		call := marked(text, before, quoted)
		return call, call != ""
	})
	return replaceWords(source, filledWords, func(template, before, after string) (string, bool) {
		var values []string
		text := fillExpr.ReplaceAllStringFunc(template[1:len(template)-1], func(hole string) string {
			values = append(values, strings.TrimSpace(hole[2:len(hole)-1]))
			return fmt.Sprintf("{%d}", len(values)-1)
		})
		if known[text] == nil || len(known[text][0].fills) != len(values) || strings.Contains(text, "${") || comparedOrType(before, after) {
			return "", false
		}
		call := marked(text, before, append([]string{strconv.Quote(text)}, values...)...)
		return call, call != ""
	})
}

func replaceWords(source string, words *regexp.Regexp, mark func(words, before, after string) (string, bool)) string {
	var b strings.Builder
	last := 0
	for _, at := range words.FindAllStringIndex(source, -1) {
		before, after := source[max(0, at[0]-160):at[0]], source[at[1]:min(len(source), at[1]+16)]
		marked, ok := mark(source[at[0]:at[1]], before, after)
		if !ok {
			continue
		}
		b.WriteString(source[last:at[0]])
		b.WriteString(marked)
		last = at[1]
	}
	b.WriteString(source[last:])
	return b.String()
}

var (
	comparedBefore = regexp.MustCompile(`(?:[=!]==?|\bcase|\bin|\btypeof|[^|]\||\[)\s*$`)
	comparedAfter  = regexp.MustCompile(`^\s*(?:[=!]==?|\|(?:[^|]|$)|\]|:)`)
)

func comparedOrType(before, after string) bool {
	line := before[strings.LastIndexByte(before, '\n')+1:]
	trimmed := strings.TrimSpace(line)
	return comparedBefore.MatchString(before) || comparedAfter.MatchString(after) ||
		strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "*") || strings.HasPrefix(trimmed, "/*")
}

func showsWords(text, before, after string) bool {
	if comparedOrType(before, after) {
		// The first of two words to choose from has the other after it.
		if !strings.HasPrefix(strings.TrimSpace(after), ":") || !wordsPick.MatchString(before) {
			return false
		}
	}
	line := before[strings.LastIndexByte(before, '\n')+1:]
	picked := wordsPick.MatchString(before)
	capital := strings.IndexFunc(text, unicode.IsUpper) == 0
	several := strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) })
	sentence := capital && several
	key := wordsKey.FindStringSubmatch(before)
	switch {
	case picked:
		return sentence || capital && wordsLine.MatchString(line)
	case key != nil:
		if namesToTheCode[key[1]] {
			return false
		}
		// A type's member ends with a semicolon. A small word alone may be a value: "off", "session".
		return (capital || several) && !strings.HasPrefix(strings.TrimSpace(after), ";")
	case sentence:
		return true
	case !capital:
		return false
	case wordsSet.MatchString(before):
		return true
	}
	call := wordsCall.FindStringSubmatch(before)
	return call != nil && buttonFn.MatchString(call[1])
}
