// This file ports upstream apps/p4/plugins/notes/messages.ts: the notes
// plugin's English message catalog ("pi.notes"), including locale-aware
// formatting of `written(author, at)`.
package roamcore

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// NotesMessageKeys lists every message key of pi.notes in upstream order.
var NotesMessageKeys = []string{
	"plugin",
	"kindTitle",
	"view",
	"tickRead",
	"tickWrite",
	"newest",
	"oldest",
	"order",
	"loading",
	"empty",
	"more",
	"newNote",
	"add",
	"edit",
	"remove",
	"save",
	"cancel",
	"byPi",
	"noNote",
	"orderChanged",
	"written",
}

var notesMessages = mustDefineMessages(NotesPluginName, surfaces.LocaleCatalog{
	Locale: "en",
	Catalog: surfaces.Catalog{
		"plugin":       "Notes",
		"kindTitle":    "Notebook",
		"view":         "Notes",
		"tickRead":     "Read",
		"tickWrite":    "Write",
		"newest":       "Newest first",
		"oldest":       "Oldest first",
		"order":        "Order",
		"loading":      "Loading…",
		"empty":        "No notes yet.",
		"more":         "More notes",
		"newNote":      "A new note",
		"add":          "Add",
		"edit":         "Edit",
		"remove":       "Delete",
		"save":         "Save",
		"cancel":       "Cancel",
		"byPi":         "PiG Roam",
		"noNote":       "This note is not here any more.",
		"orderChanged": "The notebook's order changed; read it again from the start.",
		"written": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) != 2 {
				return "", fmt.Errorf("pi.notes.written: expected 2 arguments, got %d", len(args))
			}
			author, ok := args[0].(string)
			if !ok {
				return "", fmt.Errorf("pi.notes.written: author must be string")
			}
			atMs, ok := numericArg(args[1])
			if !ok {
				return "", fmt.Errorf("pi.notes.written: timestamp must be numeric")
			}
			locale := surfaces.PlatformLocale()
			if lang != nil && lang.Locale != "" {
				locale = lang.Locale
			}
			return fmt.Sprintf("%s · %s", author, FormatMediumDateShortTime(locale, atMs)), nil
		}),
	},
})

// NotesMessages returns the notes plugin's message catalog ("pi.notes").
func NotesMessages() *surfaces.Messages {
	return notesMessages
}

// FormatMediumDateShortTime formats an epoch-ms timestamp in local time using
// Intl.DateTimeFormat({dateStyle: "medium", timeStyle: "short"}) conventions
// for locale (matching upstream apps/p4/plugins/notes/messages.ts:9,35).
func FormatMediumDateShortTime(locale string, atMs float64) string {
	ms := int64(math.Trunc(atMs))
	t := time.UnixMilli(ms).In(time.Local)
	baseLang := strings.ToLower(locale)
	if idx := strings.IndexAny(baseLang, "-_"); idx >= 0 {
		baseLang = baseLang[:idx]
	}
	switch baseLang {
	case "de":
		// German medium date + short time: "03.11.2026, 14:05"
		return t.Format("02.01.2006, 15:04")
	default:
		// Check en-GB / en-AU vs en-US.
		norm := strings.ToLower(strings.ReplaceAll(locale, "_", "-"))
		if norm == "en-gb" || norm == "en-au" {
			return t.Format("2 Jan 2006, 15:04")
		}
		// Default en-US medium date + short time: "Nov 3, 2026, 2:05 PM"
		return t.Format("Jan 2, 2006, 3:04 PM")
	}
}

func numericArg(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	default:
		return 0, false
	}
}
